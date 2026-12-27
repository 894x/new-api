package service

import (
	"bytes"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/channelcapacity"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const parameterPolicyKey = "parameter_policy_request"

var ErrParameterPolicyConfiguration = errors.New("request parameter policy could not be applied")

// ParameterPolicyRequest belongs to one logical request, including its local
// reselections. The release is immutable. Routing permissions are checked live.
type ParameterPolicyRequest struct {
	Release      *model.ParameterPolicyRelease
	PublicModel  string
	UserID       int
	OriginalSize int64

	original              common.BodyStorage
	originalMedia         *relaycommon.ChatMedia
	originalFields        []byte
	contentType           string
	nativeFormat          string
	path                  string
	headers               map[string]string
	tokenGroup, userGroup string
	validate              func(*gin.Context) error
	groups                map[string]*GroupRequestSnapshot
	selected              *GroupRequestSnapshot
	lastView              *GroupRequestSnapshot
	reader                io.ReadCloser
	excluded              map[string]map[int]bool
	localFailures         int
	localDeadline         time.Time
	simulation            bool
	frozenGroup           string
	reservedTokens        int
	supplementalTPM       []*channelcapacity.Reservation
}

func (p *ParameterPolicyRequest) AdditionalTPM(estimate int) int {
	return max(0, estimate-p.reservedTokens)
}

type GroupRequestSnapshot struct {
	Group                  string
	SelectionBody          []byte
	DynamicRoutingEligible bool
	body                   common.BodyStorage
	media                  *relaycommon.ChatMedia
	contentType            string
	video                  *videoRequest
	rejection              error
	rewritesBody           bool
}

func ParameterPolicy(c *gin.Context) *ParameterPolicyRequest {
	if c == nil {
		return nil
	}
	request, _ := common.GetContextKeyType[*ParameterPolicyRequest](c, parameterPolicyKey)
	return request
}

// StartParameterPolicy pins a complete revision before evaluating any group.
// The caller owns the original storage. A normalized body is owned here until
// Close restores the caller's storage for the ordinary request cleanup.
func StartParameterPolicy(c *gin.Context, release *model.ParameterPolicyRelease, publicModel string, fields []byte, validate func(*gin.Context) error) (*ParameterPolicyRequest, error) {
	return startParameterPolicy(c, release, publicModel, fields, validate, false)
}

func startParameterPolicy(c *gin.Context, release *model.ParameterPolicyRelease, publicModel string, fields []byte, validate func(*gin.Context) error, simulation bool) (*ParameterPolicyRequest, error) {
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, err
	}
	size, recorded := common.GetContextKeyType[int64](c, constant.ContextKeySelectionBodySize)
	if !recorded {
		size = storage.Size()
	}
	nativeFormat := ""
	if raw, ok := common.GetContextKeyType[[]byte](c, constant.ContextKeyNativeParameterBody); ok {
		nativeFormat = common.GetContextKeyString(c, constant.ContextKeyTaskResponseFormat)
		fields = raw
	}
	if len(fields) == 0 && (c.ContentType() == gin.MIMEJSON || strings.HasSuffix(c.ContentType(), "+json")) {
		fields, err = storage.Bytes()
		if err != nil {
			return nil, err
		}
	}
	media := relaycommon.ChatMediaFor(c)
	if err := relayparam.ValidatePolicyJSON(media.ValidationJSON(fields)); err != nil {
		return nil, err
	}
	common.SetContextKey(c, constant.ContextKeySelectionRequestBody, fields)
	if validate != nil {
		if err := validate(c); err != nil {
			return nil, err
		}
	}
	p := &ParameterPolicyRequest{
		Release: release, PublicModel: publicModel, localDeadline: time.Now().Add(2 * time.Minute),
		simulation:   simulation,
		UserID:       common.GetContextKeyInt(c, constant.ContextKeyUserId),
		userGroup:    common.GetContextKeyString(c, constant.ContextKeyUserGroup),
		tokenGroup:   common.GetContextKeyString(c, constant.ContextKeyTokenGroup),
		OriginalSize: size, original: storage, originalFields: fields, originalMedia: media,
		contentType: c.GetHeader("Content-Type"), path: c.Request.URL.Path, nativeFormat: nativeFormat,
		headers: make(map[string]string), validate: validate,
		groups: make(map[string]*GroupRequestSnapshot), excluded: make(map[string]map[int]bool),
	}
	if p.tokenGroup == "" {
		p.tokenGroup = p.userGroup
	}
	for k := range c.Request.Header {
		if !relaycommon.PolicyReadableHeaderV2(k) {
			continue
		}
		if v := strings.TrimSpace(c.GetHeader(k)); v != "" {
			p.headers[k] = v
		}
	}
	// A shared endpoint may probe its first group using c.Copy(). Attach
	// the observer before that fork so dispatch and admission share a log.
	if !simulation {
		c.Set(relaycommon.ParameterPolicyObserverKey, RequestPolicy(c))
	}
	c.Set(parameterPolicyKey, p)
	return p, nil
}

func (p *ParameterPolicyRequest) Close(c *gin.Context) {
	if p.reader != nil {
		_ = p.reader.Close()
	}
	if current, ok := c.Get(common.KeyBodyStorage); ok && p.selected != nil && current == p.selected.body {
		c.Set(common.KeyBodyStorage, p.original)
	}
	for _, snapshot := range p.groups {
		if snapshot.body != nil && snapshot.body != p.original {
			_ = snapshot.body.Close()
		}
	}
	c.Set(parameterPolicyKey, nil)
}

// A failed local transformation has not consumed an upstream attempt. Keep
// the candidate out of this group only and restart ranking among survivors.
// Never convert an ambiguous send or an explicit binding into failover.
func (p *RetryParam) ExcludeLocalParameterFailure(info *relaycommon.RelayInfo) bool {
	c := p.Ctx
	state := ParameterPolicy(c)
	if state == nil || state.selected == nil || !info.UsesParameterPolicyV2() || !info.ParameterPolicyFailure || info.UpstreamRequestStarted {
		return false
	}
	group := state.selected.Group
	state.localFailures++
	if state.excluded[group] == nil {
		state.excluded[group] = make(map[int]bool)
	}
	state.excluded[group][info.ChannelId] = true
	decision := PolicyDecision{Action: "exclude", Reason: "channel_parameter_policy", Source: "parameter_policy_v2"}
	_, pinned, _ := GetChannelConstraints(c).ResolvedPin()
	_, forced := c.Get("specific_channel_id")
	limit, overridden := ChannelRetryOverride(c)
	const maxLocalFailures = 16
	if forced || pinned || common.GetContextKeyInt(c, constant.ContextKeyTokenBoundChannelId) != 0 || ShouldSkipRetryAfterChannelAffinityFailure(c) || overridden && limit == 0 ||
		c.Request.Context().Err() != nil || c.Writer.Written() && !OnlyStreamKeepAlive(c) || state.localFailures >= maxLocalFailures || time.Now().After(state.localDeadline) {
		decision.Action = "stop"
	} else if !p.retryAfterLocalDenial(group) {
		decision.Action = "stop"
	}
	RequestPolicy(c).AddEvent(PolicyEvent{ChannelID: info.ChannelId, Group: group, ErrorSource: "local", Health: "unchanged", Decision: decision})
	return decision.Action != "stop"
}

// Group always starts with the client's input, even when another group has
// already been bound. The validation copy never publishes a speculative group.
func (p *ParameterPolicyRequest) Group(c *gin.Context, group string) (*GroupRequestSnapshot, error) {
	if group == "" || group == "auto" || p.frozenGroup != "" && group != p.frozenGroup {
		return nil, ErrParameterPolicyConfiguration
	}
	// Permissions are live even when this logical request has a cached
	// snapshot. Never run a rewrite or media fetch for a disallowed model.
	if !model.IsGroupModelAllowed(group, p.PublicModel) {
		return nil, ErrGroupModelChannelDenied
	}
	if p.lastView != nil && p.lastView.Group == group {
		return p.lastView, nil
	}
	if cached := p.groups[group]; cached != nil {
		if cached.rejection == nil && cached.SelectionBody == nil {
			// Large normalized JSON lives on disk. Recreate only the view
			// currently being checked, never rerun a group's operations.
			data, err := cached.body.Bytes()
			if err != nil {
				return nil, ErrParameterPolicyConfiguration
			}
			view := *cached
			view.SelectionBody = data
			view.media = relaycommon.NewChatMedia(c, data)
			p.lastView = &view
			return &view, nil
		}
		return cached, cached.rejection
	}
	snapshot := &GroupRequestSnapshot{Group: group, body: p.original, media: p.originalMedia, contentType: p.contentType, SelectionBody: p.originalFields}
	p.groups[group] = snapshot
	policy := p.Release.PublicPolicy(p.UserID, group, p.PublicModel)
	info := &relaycommon.RelayInfo{
		OriginModelName: p.PublicModel, UserId: p.UserID, UserGroup: p.userGroup, TokenGroup: p.tokenGroup,
		UsingGroup: group, RequestURLPath: p.path, RequestHeaders: p.headers,
	}
	stage, path := "public_admission", ""
	supportOnly := p.Release.SupportOnlyMedia()
	publicMedia := supportOnly && relaycommon.HasMediaOverrideV2(policy.ParamOverride)
	var transformer relayparam.MediaTransformer
	if !p.simulation {
		// Restored tasks already contain their normalized group. Only
		// count the first public evaluation of a new logical request.
		if len(p.groups) == 1 {
			parameterPolicyMetrics.requests.Add(1)
		}
		defer func() {
			RequestPolicy(c).observePublicPolicy(p, group, stage, path, info.ParamOverrideAudit, snapshot.rejection)
		}()
		if !supportOnly {
			transformer = NewParameterMediaTransformer(c, info)
		} else if publicMedia {
			// Public audio transforms retain their existing behavior. Do not
			// start the video probe budget until a channel has been selected.
			transformer = NewParameterMediaTransformer(c)
		}
	}
	var err error
	if supportOnly {
		err = relayparam.CheckSupportOnlyCapabilitiesV2(p.originalFields, &p.OriginalSize, policy.ParameterCapabilities, p.PublicModel)
	} else {
		err = relayparam.CheckCapabilitiesV2WithMedia(p.originalFields, &p.OriginalSize, policy.ParameterCapabilities, p.PublicModel, info.MediaProcessor)
	}
	if err != nil {
		snapshot.rejection = model.ErrParameterCapabilityUnsupported
		if violation, ok := relaycommon.AsParameterCapabilityViolation(err); ok {
			path = violation.Parameter
		}
		return snapshot, snapshot.rejection
	}
	stage = "public_override"
	if len(policy.ParamOverride) != 0 {
		if publicMedia && relaycommon.ValidateSupportOnlyOverrideV2(policy.ParamOverride, false) != nil {
			snapshot.rejection = ErrParameterPolicyConfiguration
			return snapshot, snapshot.rejection
		}
		snapshot.rewritesBody = relaycommon.HasBodyOverrideV2(policy.ParamOverride)
		// ApplyParamOverrideV2 reads the original and materializes any edits
		// in its own document. Each group must start from the same input.
		result, err := relaycommon.ApplyParamOverrideV2(p.originalFields, policy.ParamOverride, info, false, transformer)
		if err != nil {
			snapshot.rejection = ErrParameterPolicyConfiguration
			if _, guard := relaycommon.AsParamOverrideReturnError(err); guard {
				snapshot.rejection = err
			}
			return snapshot, snapshot.rejection
		}
		if !bytes.Equal(result, p.originalFields) {
			if err := snapshot.normalize(c, p, result); err != nil {
				snapshot.rejection = ErrParameterPolicyConfiguration
				return snapshot, snapshot.rejection
			}
		}
	}
	snapshot.DynamicRoutingEligible = DynamicRoutingRequestEligible(p.path, gjson.GetBytes(snapshot.SelectionBody, "stream").Bool())
	if original := videoRequestFor(c); original != nil {
		snapshot.video = &videoRequest{routes: make(map[videoRouteKey]*VideoRoute)}
		if err := snapshot.video.read(p.PublicModel, snapshot.SelectionBody); err != nil {
			snapshot.rejection = ErrParameterPolicyConfiguration
			return snapshot, snapshot.rejection
		}
		if snapshot.video.resolution == "" {
			snapshot.video.resolution = defaultVideoResolution(p.PublicModel)
		}
	}
	if snapshot.body != p.original && snapshot.body.IsDisk() && p.nativeFormat == "" && strings.HasPrefix(snapshot.contentType, gin.MIMEJSON) {
		stored := *snapshot
		stored.SelectionBody = nil
		stored.media = nil
		p.groups[group] = &stored
		p.lastView = snapshot
	}
	return snapshot, nil
}

func (s *GroupRequestSnapshot) normalize(c *gin.Context, p *ParameterPolicyRequest, data []byte) error {
	limit := constant.MaxRequestBodyMB
	if limit <= 0 {
		limit = 128
	}
	maxBytes := int64(limit) << 20
	if int64(len(data)) > maxBytes {
		return common.ErrRequestBodyTooLarge
	}
	s.media = relaycommon.NewChatMedia(c, data)
	fields := s.media.ValidationJSON(data)
	originalFields := p.originalMedia.ValidationJSON(p.originalFields)
	if err := relayparam.ValidatePolicyJSON(fields); err != nil {
		return err
	}
	for _, path := range []string{"model", "group", "user_id", "user_group", "token_group", "using_group", "request_path"} {
		if gjson.GetBytes(fields, path).Raw != gjson.GetBytes(originalFields, path).Raw {
			return ErrParameterPolicyConfiguration
		}
	}
	var err error
	switch {
	case p.nativeFormat != "":
		var native map[string]any
		if err = common.Unmarshal(data, &native); err != nil {
			return err
		}
		if err = RejectAssetReferences(native); err != nil {
			return err
		}
		if p.nativeFormat == constant.TaskResponseFormatDoubaoVideo {
			// Draft identities are permission-checked before distribution.
			// They cannot be inserted, removed or changed by a body operation.
			const ids = `content.#(type=="draft_task")#.draft_task.id`
			if gjson.GetBytes(data, ids).Raw != gjson.GetBytes(p.originalFields, ids).Raw {
				return ErrParameterPolicyConfiguration
			}
		}
		envelope, wrapErr := NativeTaskEnvelope(native, p.nativeFormat)
		if wrapErr != nil {
			return wrapErr
		}
		if int64(len(envelope)) > maxBytes {
			return common.ErrRequestBodyTooLarge
		}
		s.body, err = common.CreateBodyStorage(envelope)
	case strings.HasPrefix(p.contentType, gin.MIMEJSON), strings.HasSuffix(c.ContentType(), "+json"):
		s.body, err = common.CreateBodyStorage(data)
	case strings.HasPrefix(p.contentType, gin.MIMEMultipartPOSTForm), strings.HasPrefix(p.contentType, gin.MIMEPOSTForm):
		s.body, s.contentType, err = RewritePolicyForm(p.original, p.contentType, p.originalFields, data)
	default:
		return ErrParameterPolicyConfiguration
	}
	if err != nil {
		return err
	}
	s.SelectionBody = data
	if strings.HasPrefix(p.contentType, gin.MIMEPOSTForm) || strings.HasPrefix(p.contentType, gin.MIMEMultipartPOSTForm) {
		s.SelectionBody, err = FormPolicyFields(s.body, s.contentType)
		if err != nil {
			return err
		}
	}
	if p.validate == nil {
		return nil
	}
	probe := c.Copy()
	probe.Request = c.Request.Clone(c.Request.Context())
	reader, err := s.bindBody(probe)
	if err != nil {
		return err
	}
	defer reader.Close()
	err = p.validate(probe)
	if probe.Request.MultipartForm != nil {
		_ = probe.Request.MultipartForm.RemoveAll()
	}
	return err
}

func (s *GroupRequestSnapshot) bindBody(c *gin.Context) (io.ReadCloser, error) {
	r, err := s.body.NewReader()
	if err != nil {
		return nil, err
	}
	c.Set(common.KeyBodyStorage, s.body)
	c.Set(common.KeyRequestBody, nil)
	c.Request.Body = r
	c.Request.GetBody = s.body.NewReader
	c.Request.ContentLength = s.body.Size()
	c.Request.Header.Set("Content-Type", s.contentType)
	if c.Request.Header.Get("Content-Length") != "" {
		c.Request.Header.Set("Content-Length", strconv.FormatInt(s.body.Size(), 10))
	}
	c.Request.Form, c.Request.PostForm, c.Request.MultipartForm = nil, nil, nil
	if strings.HasPrefix(s.contentType, gin.MIMEMultipartPOSTForm) {
		c.Set("_original_multipart_ct", s.contentType)
	}
	common.SetContextKey(c, constant.ContextKeySelectionRequestBody, s.SelectionBody)
	s.media.Bind(c, s.body)
	common.SetContextKey(c, constant.ContextKeyDynamicRoutingEligible, s.DynamicRoutingEligible)
	return r, nil
}

// Bind uses a fresh cursor even on retries of the same channel.
func (p *ParameterPolicyRequest) BindSelected(c *gin.Context, group string, channel *model.Channel, name string) error {
	if p.PublicModel != name || p.UserID != common.GetContextKeyInt(c, constant.ContextKeyUserId) {
		return ErrParameterPolicyConfiguration
	}
	probe := RetryParam{Ctx: c, ModelName: name, RequestPath: p.path}
	if err := probe.checkChannelParameters(group, channel); err != nil {
		return err
	}
	s, err := p.Group(c, group)
	if err != nil {
		return err
	}
	if p.reader != nil {
		_ = p.reader.Close()
	}
	if c.Request.MultipartForm != nil {
		_ = c.Request.MultipartForm.RemoveAll()
	}
	p.reader, err = s.bindBody(c)
	if err != nil {
		return err
	}
	p.selected = s
	if s.video != nil {
		c.Set(videoRequestKey, s.video)
	}
	return nil
}

func DynamicRoutingRequestEligible(path string, stream bool) bool {
	if strings.HasPrefix(path, "/v1beta/models/") || strings.HasPrefix(path, "/v1/models/") {
		return strings.Contains(path, ":streamGenerateContent")
	}
	if !stream || strings.HasPrefix(path, "/v1/responses/compact") {
		return false
	}
	return strings.HasPrefix(path, "/v1/chat/completions") || strings.HasPrefix(path, "/v1/completions") || strings.HasPrefix(path, "/v1/messages") || strings.HasPrefix(path, "/v1/responses")
}
