package middleware

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
)

type ModelRequest struct {
	Model           string `json:"model"`
	Group           string `json:"group,omitempty"`
	RequestBody     []byte `json:"-"`
	RequestBodySize *int64 `json:"-"`
	Stream          bool   `json:"stream,omitempty"`
}

func Distribute() func(c *gin.Context) {
	return func(c *gin.Context) {
		var channel *model.Channel
		defer service.ReleaseRequestMultiKey(c)
		defer func() {
			if c.Writer.Status() >= 400 {
				service.RecordRequestPolicyTermination(c, types.NewErrorWithStatusCode(errors.New("request rejected"), types.ErrorCodeInvalidRequest, c.Writer.Status(), types.ErrOptionWithSkipRetry()))
			}
		}()
		constraints := service.GetChannelConstraints(c)
		constraints.AddFilter(taskdto.ChannelFilter{
			Kind:        taskdto.FilterRequestPath,
			RequestPath: c.Request.URL.Path,
		})
		service.AppendTaskPluginIdentityFilter(c, c.GetString("expected_task_plugin_key"))
		modelRequest, shouldSelectChannel, err := getModelRequest(c)
		if err != nil {
			abortWithOpenAiMessage(c, invalidRequestStatus(err), i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
			return
		}
		// Responses can submit video, image or text work. A video action may
		// become known only after the shared endpoint has been decoded.
		needsVideoSelection := shouldSelectChannel && c.Request.Method == http.MethodPost && !service.HasVideoRouting(c) && isVideoSubmission(c, modelRequest.Model)
		if needsVideoSelection {
			if err := prepareVideoSelection(c, modelRequest); err != nil {
				abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
				return
			}
		}
		if len(modelRequest.RequestBody) > 0 {
			common.SetContextKey(c, constant.ContextKeySelectionRequestBody, modelRequest.RequestBody)
		}
		if modelRequest.RequestBodySize != nil {
			common.SetContextKey(c, constant.ContextKeySelectionBodySize, *modelRequest.RequestBodySize)
		}
		dynamicRoutingEligible := shouldSelectChannel && isDynamicRoutingRequestEligible(c.Request.URL.Path, modelRequest.Stream)
		common.SetContextKey(c, constant.ContextKeyDynamicRoutingEligible, dynamicRoutingEligible)
		_, pinned, _ := constraints.ResolvedPin()
		bound := common.GetContextKeyInt(c, constant.ContextKeyTokenBoundChannelId) > 0
		if !pinned || bound {
			// Persistent bindings still require model authorization.
			modelLimitEnable := common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled)
			if modelLimitEnable {
				s, ok := common.GetContextKey(c, constant.ContextKeyTokenModelLimit)
				if !ok {
					// token model limit is empty, all models are not allowed
					abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorTokenNoModelAccess))
					return
				}
				var tokenModelLimit map[string]bool
				tokenModelLimit, ok = s.(map[string]bool)
				if !ok {
					tokenModelLimit = map[string]bool{}
				}
				if !TokenModelLimitAllows(tokenModelLimit, modelRequest.Model) {
					abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorTokenModelForbidden, map[string]any{"Model": modelRequest.Model}))
					return
				}
			}

			if shouldSelectChannel && modelRequest.Model == "" {
				abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorModelNameRequired))
				return
			}
		}
		usingGroup := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
		selection := &service.RetryParam{
			Ctx: c, ModelName: modelRequest.Model, TokenGroup: usingGroup,
			RequestPath: c.Request.URL.Path, RequestBody: modelRequest.RequestBody,
			RequestBodySize: modelRequest.RequestBodySize, DynamicRoutingEligible: dynamicRoutingEligible,
			Retry: common.GetPointer(0),
		}
		if shouldSelectChannel || (pinned && !bound) {
			var selectErr *service.ChannelSelectError
			if shouldSelectChannel && c.Request.Method == http.MethodPost && service.ParameterPolicy(c) == nil {
				if release := requestParameterRelease(c, modelRequest.Model); release != nil {
					policy, err := service.StartParameterPolicy(c, release, modelRequest.Model, modelRequest.RequestBody, ValidatePolicyRequest)
					if err != nil {
						abortWithOpenAiMessage(c, invalidRequestStatus(err), i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
						return
					}
					defer policy.Close(c)
				}
			}
			if value, exists := c.Get(contextKeyTaskPluginEndpointSelection); exists && service.ParameterPolicy(c) == nil && usingGroup != "auto" && !pinned && !needsVideoSelection {
				if selected, ok := value.(taskPluginEndpointSelection); ok && selected.Model == modelRequest.Model && selected.Channel != nil && selected.Channel.Status == common.ChannelStatusEnabled {
					if matches, _ := model.ChannelSatisfiesFilters(selected.Channel, modelRequest.Model, constraints.Filters); matches {
						channel = selected.Channel
					}
				}
			}
			if channel == nil {
				channel, _, selectErr = service.SelectChannelForRequest(c, modelRequest.Model, selection)
			}
			if selectErr != nil {
				abortChannelSelection(c, usingGroup, modelRequest.Model, selectErr)
				return
			}
		}
		common.SetContextKey(c, constant.ContextKeyRequestStartTime, time.Now())
		if !shouldSelectChannel && channel == nil {
			c.Next()
			return
		}
		for {
			setupErr := SetupContextForSelectedChannel(c, channel, modelRequest.Model)
			if setupErr == nil {
				break
			}
			if !errors.Is(setupErr, model.ErrMultiKeyUnavailable) || !selection.SkipMultiKeyChannel(channel.Id) {
				abortWithOpenAiMessage(c, setupErr.StatusCode, setupErr.Error(), setupErr.GetErrorCode())
				return
			}
			var selectErr *service.ChannelSelectError
			channel, _, selectErr = service.SelectChannelForRequest(c, modelRequest.Model, selection)
			if selectErr != nil {
				abortWithOpenAiMessage(c, setupErr.StatusCode, setupErr.Error(), setupErr.GetErrorCode())
				return
			}
		}
		if policy := service.ParameterPolicy(c); policy != nil && c.GetString("resolved_task_model") != "" {
			group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
			if group == "auto" {
				group = common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
			}
			if err := PrepareParameterPolicyTaskAttempt(c, &service.RetryParam{Ctx: c, ModelName: modelRequest.Model}, group, channel); err != nil {
				abortTaskPluginValidation(c, http.StatusBadRequest, "Invalid task protocol request")
				return
			}
		}
		c.Next()
		if !bound && channel != nil && c.Writer != nil && c.Writer.Status() < http.StatusBadRequest {
			channelID := channel.Id
			if service.ParameterPolicy(c) != nil {
				channelID = common.GetContextKeyInt(c, constant.ContextKeyChannelId)
			}
			service.RecordChannelAffinity(c, channelID)
		}
	}
}

func abortChannelSelection(c *gin.Context, usingGroup, modelName string, selectErr *service.ChannelSelectError) {
	if selectErr.FilterKind == taskdto.FilterTaskPluginIdentity {
		logTaskPluginChannelDecision(c, selectErr.Channel, modelName, "channel_rejected", "identity_mismatch")
	}
	message := selectErr.Message
	if selectErr.NoAvailableChannel {
		if selectErr.Channel == nil && abortIfModelMissing(c, usingGroup, modelName) {
			return
		}
		message = noAvailableChannelMessage(c, usingGroup, modelName)
	} else if selectErr.MessageID != "" {
		message = i18n.T(c, selectErr.MessageID, selectErr.Params)
	}
	if _, shared := c.Get(contextKeyTaskPluginEndpointSelection); shared || service.HasVideoRouting(c) || c.GetString("expected_task_plugin_key") != "" {
		c.Set("original_model", modelName)
		code := selectErr.Code
		if code == "" {
			code = types.ErrorCodeGetChannelFailed
		}
		apiErr := types.NewErrorWithStatusCode(errors.New(message), code, selectErr.StatusCode, types.ErrOptionWithSkipRetry())
		service.RecordTaskValidationError(c, 0, apiErr, nil, "select_channel")
	}
	abortWithOpenAiMessage(c, selectErr.StatusCode, message, selectErr.Code)
}

// Only a normal selection miss can become a protocol-specific client error.
// A task plugin may claim a model even when it has no channel abilities.
func abortIfModelMissing(c *gin.Context, group, modelName string) bool {
	if c.Request.Method != http.MethodPost {
		return false
	}
	path := c.Request.URL.Path
	switch path {
	case "/v1/chat/completions", "/v1/responses", "/v1/messages":
	default:
		return false
	}
	if _, pinned := c.Get(jsplugin.ContextKeyPinnedPlugin); pinned {
		return false
	}
	groups := []string{group}
	if group == "auto" {
		groups = service.GetRequestAutoGroups(c, common.GetContextKeyString(c, constant.ContextKeyUserGroup))
	}
	missing, err := model.IsModelMissingForGroups(groups, modelName)
	if err != nil {
		logger.LogError(c, common.LogText("failed to check model availability: %v", err))
		return false
	}
	if !missing {
		return false
	}

	requestID := c.GetString(common.RequestIdKey)
	message := i18n.T(c, i18n.MsgDistributorModelNotFound, map[string]any{"Model": modelName})
	publicMessage := common.MessageWithRequestId(message, requestID)
	if service.ShouldHideErrorDetails(c) {
		publicMessage = service.PublicErrorMessage(requestID)
	}
	status := http.StatusNotFound
	detail := gin.H{"message": publicMessage, "type": "resource_not_found_error"}
	body := gin.H{"error": detail}
	switch path {
	case "/v1/responses":
		status = http.StatusBadRequest
		detail["type"] = "invalid_request_error"
		detail["code"] = types.ErrorCodeModelNotFound
	case "/v1/messages":
		body["type"] = "error"
	}
	c.AbortWithStatusJSON(status, body)
	logger.LogError(c, common.LogText("user %d | %s", c.GetInt("id"), message))
	return true
}

// noAvailableChannelMessage explains a 503 for a task-plugin-claimed model.
// The response tells the caller the model is plugin-claimed without naming the
// plugin; the candidate plugin keys go to the server log under the request id.
func noAvailableChannelMessage(c *gin.Context, group, modelName string) string {
	value, exists := c.Get(jsplugin.ContextKeyPinnedPlugin)
	pinned, ok := value.(jsplugin.PinnedPlugin)
	if exists && ok && pinned.Plugin != nil {
		keys := []string{pinned.Plugin.Meta.Key}
		if _, candidates := pinnedCandidatePlugins(c); len(candidates) > 0 {
			keys = nil
			for _, candidate := range candidates {
				if candidate != nil {
					keys = append(keys, candidate.Meta.Key)
				}
			}
		}
		logger.LogWarn(c, common.LogText("task_plugin subsystem=distribution event=no_available_channel group=%q model=%q plugins=%q reason=no_eligible_channel", group, modelName, strings.Join(keys, ",")))
		return i18n.T(c, i18n.MsgDistributorNoAvailableChannelTaskPlugin, map[string]any{"Group": group, "Model": modelName})
	}
	return i18n.T(c, i18n.MsgDistributorNoAvailableChannel, map[string]any{"Group": group, "Model": modelName})
}

func channelMatchesExpectedTaskPlugin(c *gin.Context, channel *model.Channel, expected string) bool {
	if channel == nil {
		return false
	}
	if c != nil {
		if _, matched := pinnedEndpointCandidateForChannel(c, channel, expected); matched {
			return true
		}
	}
	if expected == "" {
		return channel.Type != constant.ChannelTypeTaskPlugin
	}
	if channel.Type == constant.ChannelTypeTaskPlugin || channel.Type == constant.ChannelTypeNewAPI {
		return channel.GetSetting().BindsTaskPlugin(expected)
	}

	if c == nil {
		return false
	}
	value, exists := c.Get(jsplugin.ContextKeyPinnedPlugin)
	pinned, ok := value.(jsplugin.PinnedPlugin)
	if !exists || !ok || pinned.Generation == nil || pinned.Plugin == nil || pinned.Plugin.Meta.Key != expected {
		return false
	}
	plugin, ok := pinned.Generation.GetByChannelType(channel.Type)
	return ok && plugin == pinned.Plugin
}

// pinnedCandidatePlugins returns the plugins a pinned shared host endpoint, or
// a native route several plugins declare, may execute, in ascending key order.
func pinnedCandidatePlugins(c *gin.Context) (*jsplugin.RoutingGeneration, []*jsplugin.LoadedPlugin) {
	if value, exists := c.Get(jsplugin.ContextKeyPinnedEndpoint); exists {
		pinned, ok := value.(jsplugin.PinnedEndpoint)
		if !ok || pinned.Generation == nil || pinned.Plugin == nil {
			return nil, nil
		}
		if len(pinned.Candidates) == 0 {
			return pinned.Generation, []*jsplugin.LoadedPlugin{pinned.Plugin}
		}
		plugins := make([]*jsplugin.LoadedPlugin, 0, len(pinned.Candidates))
		for _, candidate := range pinned.Candidates {
			plugins = append(plugins, candidate.Plugin)
		}
		return pinned.Generation, plugins
	}
	if value, exists := c.Get(jsplugin.ContextKeyPinnedRoute); exists {
		pinned, ok := value.(jsplugin.PinnedRoute)
		if !ok || pinned.Generation == nil || len(pinned.Candidates) < 2 {
			return nil, nil
		}
		plugins := make([]*jsplugin.LoadedPlugin, 0, len(pinned.Candidates))
		for _, candidate := range pinned.Candidates {
			plugins = append(plugins, candidate.Plugin)
		}
		return pinned.Generation, plugins
	}
	return nil, nil
}

// pinnedEndpointCandidateForChannel returns the index, among
// pinnedCandidatePlugins, of the candidate that executes on channel.
func pinnedEndpointCandidateForChannel(c *gin.Context, channel *model.Channel, expected string) (int, bool) {
	if c == nil || channel == nil || expected == "" {
		return -1, false
	}
	generation, candidates := pinnedCandidatePlugins(c)
	if generation == nil {
		return -1, false
	}
	expectedOwned := false
	selected := -1
	setting := channel.GetSetting()
	for index, candidate := range candidates {
		if candidate == nil {
			continue
		}
		if candidate.Meta.Key == expected {
			expectedOwned = true
		}
		if channel.Type == constant.ChannelTypeTaskPlugin || channel.Type == constant.ChannelTypeNewAPI {
			// A New API channel may bind several candidates. The first bound
			// candidate in generation order executes, so the billing provider
			// depends only on the channel and the request, never on which
			// channels an earlier retry attempt happened to try.
			if selected < 0 && setting.BindsTaskPlugin(candidate.Meta.Key) {
				selected = index
			}
			continue
		}
		plugin, indexed := generation.GetByChannelType(channel.Type)
		if indexed && plugin == candidate {
			selected = index
		}
	}
	return selected, expectedOwned && selected >= 0
}

// Shared plugin middleware also handles images and text. Only video submissions
// participate in resolution routing, including native vendor video routes.
func isVideoSubmission(c *gin.Context, name string) bool {
	path := strings.ToLower(c.Request.URL.Path)
	if path == "/v1/videos" || path == "/v1/video/generations" || path == "/api/v1/services/aigc/video-generation/video-synthesis" {
		return true
	}
	switch common.GetContextKeyString(c, constant.ContextKeyTaskResponseFormat) {
	case constant.TaskResponseFormatDoubaoVideo, constant.TaskResponseFormatMiniMaxVideoV2, constant.TaskResponseFormatAliVideo:
		return true
	}
	if c.GetString("resolved_task_model") == "" {
		return false
	}
	action := strings.ToLower(c.GetString("task_action"))
	if strings.Contains(path, "/responses") {
		return strings.HasSuffix(action, "_to_video") || action == "video_generation"
	}
	if strings.Contains(path, "/images/") {
		return false
	}
	if strings.Contains(action, "image") && !strings.Contains(action, "video") {
		return false
	}
	name = strings.ToLower(name)
	return strings.Contains(action, "video") || strings.Contains(path, "video") || strings.Contains(path, "contents/generations") ||
		strings.Contains(name, "seedance") || strings.Contains(name, "video") || strings.HasPrefix(name, "sora-") || strings.HasPrefix(name, "veo") ||
		strings.HasPrefix(name, "kling") || strings.HasPrefix(name, "hailuo") || strings.Contains(name, "-t2v") || strings.Contains(name, "-i2v")
}

func prepareVideoSelection(c *gin.Context, request *ModelRequest) error {
	if len(request.RequestBody) == 0 {
		var fields map[string]any
		if err := common.UnmarshalBodyReusable(c, &fields); err != nil {
			return err
		}
		data, err := common.Marshal(fields)
		if err != nil {
			return err
		}
		request.RequestBody = data
	}
	if err := service.PrepareVideoRouting(c, request.Model, request.RequestBody); err != nil {
		return errors.New(i18n.T(c, i18n.MsgVideoResolutionConflict))
	}
	return nil
}

// getModelFromRequest 从请求中读取模型信息
// 根据 Content-Type 自动处理：
// - application/json
// - application/x-www-form-urlencoded
// - multipart/form-data
func getModelFromRequest(c *gin.Context) (*ModelRequest, error) {
	if cached, exists := c.Get(contextKeyTaskPluginEndpointModel); exists {
		if modelRequest, ok := cached.(ModelRequest); ok {
			cachedRequest := modelRequest
			return &cachedRequest, nil
		}
	}
	if strings.HasPrefix(c.Request.Header.Get("Content-Type"), "application/json") {
		return getModelFromJSONBody(c)
	}

	var modelRequest ModelRequest
	err := common.UnmarshalBodyReusable(c, &modelRequest)
	if err != nil {
		return nil, err
	}
	return &modelRequest, nil
}

func getModelFromJSONBody(c *gin.Context) (*ModelRequest, error) {
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, err
	}
	requestBody, err := storage.Bytes()
	if err != nil {
		return nil, err
	}
	media := relaycommon.NewChatMedia(c, requestBody)
	if media == nil && !ojson.ValidBytes(requestBody) {
		return nil, errors.New("invalid JSON request body")
	}
	fields := media.ValidationJSON(requestBody)
	if countTopLevelJSONKey(fields, "model") > 1 {
		return nil, errors.New("model must be provided once")
	}

	values := ojson.GetManyBytes(fields, "model", "group", "stream")
	model, err := getJSONStringValue(values[0], "model")
	if err != nil {
		return nil, err
	}
	group, err := getJSONStringValue(values[1], "group")
	if err != nil {
		return nil, err
	}

	if _, seekErr := storage.Seek(0, io.SeekStart); seekErr != nil {
		return nil, seekErr
	}
	c.Request.Body = io.NopCloser(storage)
	media.Bind(c, storage)

	return &ModelRequest{
		Model:           model,
		Group:           group,
		RequestBody:     requestBody,
		RequestBodySize: common.GetPointer(storage.Size()),
		Stream:          values[2].Type == ojson.True,
	}, nil
}

func countTopLevelJSONKey(data []byte, target string) int {
	depth := 0
	inString := false
	escaped := false
	stringStart := 0
	expectingKey := false
	count := 0
	for index, current := range data {
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if current == '\\' {
				escaped = true
				continue
			}
			if current != '"' {
				continue
			}
			inString = false
			if depth == 1 && expectingKey {
				key := string(data[stringStart:index])
				var decodedKey string
				if common.Unmarshal(data[stringStart-1:index+1], &decodedKey) == nil {
					key = decodedKey
				}
				cursor := index + 1
				for cursor < len(data) && (data[cursor] == ' ' || data[cursor] == '\t' || data[cursor] == '\r' || data[cursor] == '\n') {
					cursor++
				}
				if cursor < len(data) && data[cursor] == ':' && key == target {
					count++
				}
				expectingKey = false
			}
			continue
		}
		switch current {
		case '"':
			inString = true
			stringStart = index + 1
		case '{':
			depth++
			if depth == 1 {
				expectingKey = true
			}
		case '}':
			depth--
		case ',':
			if depth == 1 {
				expectingKey = true
			}
		}
	}
	return count
}

func getJSONStringValue(result ojson.Result, field string) (string, error) {
	if !result.Exists() || result.Type == ojson.Null {
		return "", nil
	}
	if result.Type != ojson.String {
		return "", fmt.Errorf("field %s must be a string", field)
	}
	return result.String(), nil
}

func getModelRequest(c *gin.Context) (*ModelRequest, bool, error) {
	var modelRequest ModelRequest
	shouldSelectChannel := true
	var err error
	nativeFormat := common.GetContextKeyString(c, constant.ContextKeyTaskResponseFormat)
	if c.Request.Method == http.MethodGet && (nativeFormat == constant.TaskResponseFormatDoubaoVideo || nativeFormat == constant.TaskResponseFormatAliVideo || nativeFormat == constant.TaskResponseFormatMiniMaxVideoV2) {
		c.Set("relay_mode", relayconstant.RelayModeVideoFetchByID)
		modelRequest.Model = getTaskOriginModelName(c)
		return &modelRequest, false, nil
	}
	if modelName := c.GetString("resolved_task_model"); modelName != "" {
		modelRequest.Model = modelName
	} else if strings.Contains(c.Request.URL.Path, "/mj/") {
		relayMode := relayconstant.Path2RelayModeMidjourney(c.Request.URL.Path)
		if relayMode == relayconstant.RelayModeMidjourneyTaskFetch ||
			relayMode == relayconstant.RelayModeMidjourneyTaskFetchByCondition ||
			relayMode == relayconstant.RelayModeMidjourneyNotify ||
			relayMode == relayconstant.RelayModeMidjourneyTaskImageSeed {
			shouldSelectChannel = false
		} else {
			midjourneyRequest := taskdto.MidjourneyRequest{}
			err = common.UnmarshalBodyReusable(c, &midjourneyRequest)
			if err != nil {
				return nil, false, err
			}
			midjourneyModel, mjErr, success := service.GetMjRequestModel(relayMode, &midjourneyRequest)
			if mjErr != nil {
				return nil, false, fmt.Errorf("%s", mjErr.Description)
			}
			if midjourneyModel == "" {
				if !success {
					return nil, false, fmt.Errorf("%s", i18n.T(c, i18n.MsgDistributorInvalidParseModel))
				} else {
					// task fetch, task fetch by condition, notify
					shouldSelectChannel = false
				}
			}
			modelRequest.Model = midjourneyModel
		}
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/v1/videos/") && strings.HasSuffix(c.Request.URL.Path, "/remix") {
		relayMode := relayconstant.RelayModeVideoSubmit
		c.Set("relay_mode", relayMode)
		shouldSelectChannel = false
		if common.GetContextKeyInt(c, constant.ContextKeyTokenBoundChannelId) > 0 {
			modelRequest.Model = getTaskOriginModelName(c)
		}
	} else if strings.Contains(c.Request.URL.Path, "/v1/videos") {
		//curl https://api.openai.com/v1/videos \
		//  -H "Authorization: Bearer $OPENAI_API_KEY" \
		//  -F "model=sora-2" \
		//  -F "prompt=A calico cat playing a piano on stage"
		//	-F input_reference="@image.jpg"
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			relayMode = relayconstant.RelayModeVideoSubmit
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			if req != nil {
				modelRequest.Model = req.Model
				modelRequest.RequestBody = req.RequestBody
			}
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/v1/video/generations") {
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			modelRequest.Model = req.Model
			modelRequest.RequestBody = req.RequestBody
			relayMode = relayconstant.RelayModeVideoSubmit
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		if _, ok := c.Get("relay_mode"); !ok {
			c.Set("relay_mode", relayMode)
		}
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1beta/models/") || strings.HasPrefix(c.Request.URL.Path, "/v1/models/") {
		// Gemini API 路径处理: /v1beta/models/gemini-2.0-flash:generateContent
		relayMode := relayconstant.RelayModeGemini
		modelName := extractModelNameFromGeminiPath(c.Request.URL.Path)
		if modelName != "" {
			modelRequest.Model = modelName
		}
		modelRequest.Stream = strings.Contains(c.Request.URL.Path, ":streamGenerateContent")
		c.Set("relay_mode", relayMode)
	} else if !strings.HasPrefix(c.Request.URL.Path, "/v1/audio/transcriptions") && !strings.Contains(c.Request.Header.Get("Content-Type"), "multipart/form-data") {
		req, err := getModelFromRequest(c)
		if err != nil {
			return nil, false, err
		}
		modelRequest.Model = req.Model
		modelRequest.RequestBody = req.RequestBody
		modelRequest.Stream = req.Stream
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/realtime") {
		//wss://api.openai.com/v1/realtime?model=gpt-4o-realtime-preview-2024-10-01
		modelRequest.Model = c.Query("model")
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/moderations") {
		if modelRequest.Model == "" {
			modelRequest.Model = "text-moderation-stable"
		}
	}
	if strings.HasSuffix(c.Request.URL.Path, "embeddings") {
		if modelRequest.Model == "" {
			modelRequest.Model = c.Param("model")
		}
	}
	// The routing name is also the billing name, so a model named in the body
	// must not replace it: DeepSeek ignores that field.
	if strings.HasPrefix(c.Request.URL.Path, "/v1/tools/search") {
		modelRequest.Model = constant.DeepSeekSearchModel
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1/tools/fetch") {
		modelRequest.Model = constant.DeepSeekFetchModel
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/images/generations") {
		modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "dall-e")
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1/images/edits") {
		//modelRequest.Model = common.GetStringIfEmpty(c.PostForm("model"), "gpt-image-1")
		contentType := c.ContentType()
		if slices.Contains([]string{gin.MIMEPOSTForm, gin.MIMEMultipartPOSTForm}, contentType) {
			req, err := getModelFromRequest(c)
			if err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
		}
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/audio") {
		relayMode := relayconstant.RelayModeAudioSpeech
		if strings.HasPrefix(c.Request.URL.Path, "/v1/audio/speech") {

			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "tts-1")
		} else if strings.HasPrefix(c.Request.URL.Path, "/v1/audio/translations") {
			// 先尝试从请求读取
			if req, err := getModelFromRequest(c); err == nil && req.Model != "" {
				modelRequest.Model = req.Model
				modelRequest.RequestBody = req.RequestBody
			}
			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "whisper-1")
			relayMode = relayconstant.RelayModeAudioTranslation
		} else if strings.HasPrefix(c.Request.URL.Path, "/v1/audio/transcriptions") {
			// 先尝试从请求读取
			if req, err := getModelFromRequest(c); err == nil && req.Model != "" {
				modelRequest.Model = req.Model
				modelRequest.RequestBody = req.RequestBody
			}
			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "whisper-1")
			relayMode = relayconstant.RelayModeAudioTranscription
		}
		c.Set("relay_mode", relayMode)
	}
	if c.Request.Body == nil || c.Request.Body == http.NoBody {
		emptyBodySize := int64(0)
		modelRequest.RequestBodySize = &emptyBodySize
	}
	if c.Request.Body != nil && c.Request.Body != http.NoBody {
		storage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			return nil, false, bodyErr
		}
		bodySize := storage.Size()
		modelRequest.RequestBodySize = &bodySize
		if originalSize, recorded := common.GetContextKeyType[int64](c, constant.ContextKeySelectionBodySize); recorded {
			modelRequest.RequestBodySize = &originalSize
		}
		if shouldSelectChannel && len(modelRequest.RequestBody) == 0 && strings.HasPrefix(c.Request.Header.Get("Content-Type"), "application/json") {
			modelRequest.RequestBody, bodyErr = storage.Bytes()
			if bodyErr != nil {
				return nil, false, bodyErr
			}
		}
		if shouldSelectChannel && len(modelRequest.RequestBody) == 0 && (c.ContentType() == gin.MIMEMultipartPOSTForm || c.ContentType() == gin.MIMEPOSTForm) {
			modelRequest.RequestBody, bodyErr = selectionFormParameters(c, modelRequest.Model, storage)
			if bodyErr != nil {
				return nil, false, bodyErr
			}
		}
		if _, bodyErr = storage.Seek(0, io.SeekStart); bodyErr != nil {
			return nil, false, bodyErr
		}
		c.Request.Body = io.NopCloser(storage)
	}
	return &modelRequest, shouldSelectChannel, nil
}

// Decode form fields for V2 or a V1 user policy. The original body
// and its measured size (including file parts) stay available for retries.
func selectionFormParameters(c *gin.Context, modelName string, storage common.BodyStorage) ([]byte, error) {
	groups := []string{common.GetContextKeyString(c, constant.ContextKeyUsingGroup)}
	if groups[0] == "auto" {
		groups = service.GetRequestAutoGroups(c, common.GetContextKeyString(c, constant.ContextKeyUserGroup))
	}
	userID := common.GetContextKeyInt(c, constant.ContextKeyUserId)
	if requestParameterRelease(c, modelName) == nil && !slices.ContainsFunc(groups, func(group string) bool {
		return len(model.GetUserRequestPolicy(userID, group, modelName).ResolvedCapabilities()) > 0
	}) {
		return nil, nil
	}
	return service.FormPolicyFields(storage, c.GetHeader("Content-Type"))
}

// TokenModelLimitAllows reports whether a token model-limit map authorizes
// model. Exact name, wildcard-normalized name, and routing-normalized name
// (modifiers and legacy aliases stripped) are all accepted. The Responses
// WebSocket relay shares this rule so both transports admit the same names.
func TokenModelLimitAllows(limit map[string]bool, model string) bool {
	if limit[model] {
		return true
	}
	if formatted := ratio_setting.FormatMatchingModelName(model); limit[formatted] {
		return true
	}
	return limit[ratio_setting.RoutingMatchModelName(model)]
}

// 修复 #4834: GET /v1/video/generations/:task_id && /v1/video/:task_id 此前不解析 model，
// 当 token 启用「可用模型限制」时，下游 modelLimitEnable 校验会因
// modelRequest.Model 为空而误报 "This token has no access to model"。
// 从已存储的任务记录中回填 OriginModelName 即可让校验走在正确的模型上。
func getTaskOriginModelName(c *gin.Context) string {
	if !common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled) && common.GetContextKeyInt(c, constant.ContextKeyTokenBoundChannelId) == 0 {
		return ""
	}

	taskId := c.Param("task_id")
	if taskId == "" {
		taskId = c.Param("video_id")
	}
	if taskId == "" {
		return ""
	}

	userId := c.GetInt("id")
	if task, exist, err := model.GetByTaskId(userId, taskId); err == nil && exist && service.TokenMayAccessTask(c, task) {
		return task.Properties.OriginModelName
	}
	return ""
}

func SetupContextForSelectedChannel(c *gin.Context, channel *model.Channel, modelName string) *types.NewAPIError {
	return setupSelectedChannelContext(c, channel, modelName, true)
}

// SetupContextForChannelProbe observes an administrator-selected upstream rather
// than selecting a routable channel for a customer's request. Channel credentials,
// per-key availability, and request policies still use the ordinary setup path.
func SetupContextForChannelProbe(c *gin.Context, channel *model.Channel, modelName string) *types.NewAPIError {
	if c.GetInt("id") <= 0 || c.GetInt("role") < common.RoleAdminUser || common.GetContextKeyInt(c, constant.ContextKeyUserStatus) != common.UserStatusEnabled {
		return types.NewError(errors.New("channel probes require an active administrator"), types.ErrorCodeAccessDenied, types.ErrOptionWithStatusCode(http.StatusForbidden), types.ErrOptionWithSkipRetry())
	}
	return setupSelectedChannelContext(c, channel, modelName, false)
}

func setupSelectedChannelContext(c *gin.Context, channel *model.Channel, modelName string, enforceRouting bool) *types.NewAPIError {
	service.ReleaseRequestMultiKey(c)
	if _, exists := c.Get("original_model"); !exists {
		c.Set("original_model", modelName)
	} // preserve the public model across retries
	expectedPlugin := c.GetString("expected_task_plugin_key")
	if channel == nil {
		logTaskPluginChannelDecision(c, nil, modelName, "channel_rejected", "nil_channel")
		return types.NewError(errors.New("channel is nil"), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	publicModel := c.GetString("original_model")
	var userPolicy *model.ModelRequestPolicy
	var release *model.ParameterPolicyRelease
	if enforceRouting {
		group, err := service.ResolveSelectedChannelGroup(c, channel.Id, publicModel)
		if err != nil {
			return types.NewError(err, types.ErrorCodeAccessDenied, types.ErrOptionWithStatusCode(http.StatusForbidden), types.ErrOptionWithSkipRetry())
		}
		userPolicy = model.GetUserRequestPolicy(common.GetContextKeyInt(c, constant.ContextKeyUserId), group, publicModel)
		if policy := service.ParameterPolicy(c); policy != nil {
			if err := policy.BindSelected(c, group, channel, publicModel); err != nil {
				return types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithStatusCode(http.StatusServiceUnavailable), types.ErrOptionWithSkipRetry())
			}
			release = policy.Release
		}
	}
	modelPolicy := model.GetModelRequestPolicy(publicModel)
	// Optional provider settings belong to this channel, including after spillover.
	common.SetContextKey(c, constant.ContextKeyChannelOrganization, "")
	for _, key := range []string{"api_version", "region", "plugin", "bot_id"} {
		c.Set(key, "")
	}
	if expectedPlugin != "" && !channelMatchesExpectedTaskPlugin(c, channel, expectedPlugin) {
		logTaskPluginChannelDecision(c, channel, modelName, "channel_rejected", "identity_mismatch")
		return types.NewError(
			errors.New("selected channel does not match the pinned task plugin"),
			types.ErrorCodeGetChannelFailed,
			types.ErrOptionWithSkipRetry(),
		)
	}
	// Acquire before mutating plugin selection or credential-specific overrides:
	// a local capacity denial must leave the other providers eligible.
	var key string
	var index int
	var keyErr *types.NewAPIError
	managed := false
	if enforceRouting && channel.ChannelInfo.IsMultiKey {
		var err error
		managed, err = service.ManagedMultiKeyChannel(channel)
		if err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeChannelNoAvailableKey, http.StatusServiceUnavailable)
		}
	}
	if managed {
		if pinnedKey := common.GetContextKeyString(c, constant.ContextKeyMultiKeyPinnedTaskKey); pinnedKey != "" {
			key, index, keyErr = service.AcquirePinnedMultiKey(c, channel, publicModel, pinnedKey)
		} else {
			key, index, keyErr = service.AcquireMultiKey(c, channel, publicModel)
		}
		if keyErr != nil {
			return keyErr
		}
		service.KeepRequestMultiKey(c)
	}
	if index, matched := pinnedEndpointCandidateForChannel(c, channel, expectedPlugin); matched {
		previousPlugin := ""
		var selected *jsplugin.LoadedPlugin
		var generation *jsplugin.RoutingGeneration
		if value, exists := c.Get(jsplugin.ContextKeyPinnedEndpoint); exists {
			if pinned, ok := value.(jsplugin.PinnedEndpoint); ok && index < len(pinned.Candidates) && pinned.Candidates[index].Plugin != pinned.Plugin {
				candidate := pinned.Candidates[index]
				previousPlugin, selected, generation = pinned.Plugin.Meta.Key, candidate.Plugin, pinned.Generation
				pinned.Plugin = candidate.Plugin
				pinned.Protocol = candidate.Protocol
				pinned.Operation = candidate.Operation
				c.Set(jsplugin.ContextKeyPinnedEndpoint, pinned)
			}
		} else if value, exists := c.Get(jsplugin.ContextKeyPinnedRoute); exists {
			if pinned, ok := value.(jsplugin.PinnedRoute); ok && pinned.Plugin != nil && pinned.Candidates[index].Plugin != pinned.Plugin {
				candidate := pinned.Candidates[index]
				previousPlugin, selected, generation = pinned.Plugin.Meta.Key, candidate.Plugin, pinned.Generation
				pinned.Plugin = candidate.Plugin
				pinned.Route = candidate.Route
				c.Set(jsplugin.ContextKeyPinnedRoute, pinned)
			}
		}
		if selected != nil {
			c.Set(jsplugin.ContextKeyPinnedPlugin, jsplugin.PinnedPlugin{Generation: generation, Plugin: selected})
			c.Set("expected_task_plugin_key", selected.Meta.Key)
			c.Set("task_plugin_key", selected.Meta.Key)
			c.Set("platform", selected.Meta.Key)
			logger.LogDebug(
				c,
				"task_plugin subsystem=endpoint event=provider_selected generation=%d previous_plugin=%q plugin=%q model=%q channel_id=%d channel_type=%d",
				generation.Number,
				previousPlugin,
				selected.Meta.Key,
				modelName,
				channel.Id,
				channel.Type,
			)
		}
	}
	common.SetContextKey(c, constant.ContextKeyChannelId, channel.Id)
	common.SetContextKey(c, constant.ContextKeyChannelName, channel.Name)
	common.SetContextKey(c, constant.ContextKeyChannelType, channel.Type)
	common.SetContextKey(c, constant.ContextKeyChannelCreateTime, channel.CreatedTime)
	c.Set("channel_monitor_config", channel.MonitorConfig)
	c.Set("channel_monitor_models", channel.Models)
	setting := channel.GetSetting()
	common.SetContextKey(c, constant.ContextKeyChannelSetting, setting)
	otherSettings := channel.GetOtherSettings()
	// Only a complete, pinned release may opt a request into V2. Historical
	// imports can contain a standalone version marker on a channel.
	otherSettings.PolicyVersion = 0
	userCapabilities := userPolicy.ResolvedCapabilities()
	common.SetContextKey(c, constant.ContextKeyUserParameterCapabilities, len(userCapabilities) != 0)
	if release != nil {
		bodyPolicy := release.Channels[channel.Id]
		otherSettings.PolicyVersion = 2
		otherSettings.ParameterCapabilities = bodyPolicy.ParameterCapabilities
		common.SetContextKey(c, constant.ContextKeyParameterPolicyUpstream, hostreasoning.BaseModelName(bodyPolicy.UpstreamModel))
		common.SetContextKey(c, constant.ContextKeyParameterMediaSupportOnly, release.SupportOnlyMedia())
		common.SetContextKey(c, constant.ContextKeyUserParameterCapabilities, false)
		if bodyPolicy.NormalizedPassThrough {
			setting.PassThroughBodyEnabled = true
			common.SetContextKey(c, constant.ContextKeyChannelSetting, setting)
		}
	} else if upstreamModel, _, err := channel.ResolveUpstreamModelName(modelName); err == nil {
		otherSettings.ParameterCapabilities = model.EffectiveParameterCapabilities(publicModel, upstreamModel, otherSettings.ParameterCapabilities, userCapabilities)
	} else if len(userCapabilities) > 0 {
		return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}
	common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, otherSettings)
	switch channel.Type {
	case constant.ChannelTypeTaskPlugin:
		c.Set("task_plugin_key", setting.TaskPluginKey)
	case constant.ChannelTypeNewAPI:
		// The bound plugin verified above executes; ordinary requests through
		// the same gateway channel carry no pinned plugin.
		if executing := c.GetString("expected_task_plugin_key"); executing != "" {
			c.Set("task_plugin_key", executing)
		}
	}
	logTaskPluginChannelDecision(c, channel, modelName, "channel_selected", "")
	var paramOverride, headerOverride map[string]any
	if release != nil {
		paramOverride, headerOverride = release.RequestOverrides(channel, modelPolicy, userPolicy)
	} else {
		paramOverride, headerOverride = channel.EffectiveRequestOverrides(modelPolicy, userPolicy)
	}
	if mergedParam, applied := service.ApplyChannelAffinityOverrideTemplate(c, paramOverride); applied {
		paramOverride = mergedParam
	}
	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, paramOverride)
	common.SetContextKey(c, constant.ContextKeyChannelHeaderOverride, headerOverride)
	if nil != channel.OpenAIOrganization && *channel.OpenAIOrganization != "" {
		common.SetContextKey(c, constant.ContextKeyChannelOrganization, *channel.OpenAIOrganization)
	}
	common.SetContextKey(c, constant.ContextKeyChannelAutoBan, channel.GetAutoBan())
	common.SetContextKey(c, constant.ContextKeyChannelModelMapping, channel.GetModelMapping())
	common.SetContextKey(c, constant.ContextKeyChannelStatusCodeMapping, channel.GetStatusCodeMapping())

	if !managed {
		key, index, keyErr = channel.GetNextEnabledKey()
		if keyErr != nil {
			return keyErr
		}
	}
	if channel.ChannelInfo.IsMultiKey {
		common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, true)
		common.SetContextKey(c, constant.ContextKeyChannelMultiKeyIndex, index)
	} else {
		// 必须设置为 false，否则在重试到单个 key 的时候会导致日志显示错误
		common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, false)
	}
	// c.Request.Header.Set("Authorization", fmt.Sprintf("Bearer %s", key))
	common.SetContextKey(c, constant.ContextKeyChannelKey, key)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, channel.GetBaseURL())

	common.SetContextKey(c, constant.ContextKeySystemPromptOverride, false)

	// TODO: api_version统一
	switch channel.Type {
	case constant.ChannelTypeAzure:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeVertexAi:
		c.Set("region", channel.Other)
	case constant.ChannelTypeXunfei:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeGemini:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeAli:
		c.Set("plugin", channel.Other)
	case constant.ChannelCloudflare:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeMokaAI:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeCoze:
		c.Set("bot_id", channel.Other)
	}
	service.BindChatPrefixChannel(c, channel)
	if enforceRouting {
		bindResponseOverride(c, effectiveResponseSettings(c, setting, modelPolicy, userPolicy))
	}
	return nil
}

// extractModelNameFromGeminiPath 从 Gemini API URL 路径中提取模型名
// 输入格式: /v1beta/models/gemini-2.0-flash:generateContent
// 输出: gemini-2.0-flash
func extractModelNameFromGeminiPath(path string) string {
	// 查找 "/models/" 的位置
	modelsPrefix := "/models/"
	modelsIndex := strings.Index(path, modelsPrefix)
	if modelsIndex == -1 {
		return ""
	}

	// 从 "/models/" 之后开始提取
	startIndex := modelsIndex + len(modelsPrefix)
	if startIndex >= len(path) {
		return ""
	}

	// 查找 ":" 的位置，模型名在 ":" 之前
	colonIndex := strings.Index(path[startIndex:], ":")
	if colonIndex == -1 {
		// 如果没有找到 ":"，返回从 "/models/" 到路径结尾的部分
		return path[startIndex:]
	}

	// 返回模型名部分
	return path[startIndex : startIndex+colonIndex]
}

func isDynamicRoutingRequestEligible(path string, stream bool) bool {
	return service.DynamicRoutingRequestEligible(path, stream)
}
