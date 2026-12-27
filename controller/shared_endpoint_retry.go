package controller

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const endpointRetryKey = "shared_endpoint_retry"

// The HTTP request owns the retry cursor. A handler may yield only at channel
// selection, before starting its next attempt or persisting a task.
type endpointRetry struct {
	client        context.Context
	endpoint      jsplugin.PinnedEndpoint
	shared        []dto.ChannelFilter
	endpointIndex int
	plugin        bool
	param         *service.RetryParam
	next          *model.Channel
	nextGroup     string
	previous      *relaycommon.RelayInfo
	tpmReserved   bool
}

func sharedRetry(c *gin.Context) *endpointRetry {
	state, _ := common.GetContextKeyType[*endpointRetry](c, endpointRetryKey)
	return state
}

func (r *endpointRetry) switching() bool { return r != nil && r.next != nil }

// RelayTaskPluginEndpoint dispatches one shared protocol request, returning
// here only when a retry needs a different handler.
func RelayTaskPluginEndpoint(c *gin.Context, fallback gin.HandlerFunc) {
	endpoint, plugin := common.GetContextKeyType[jsplugin.PinnedEndpoint](c, jsplugin.ContextKeyPinnedEndpoint)
	if !plugin {
		endpoint, _ = common.GetContextKeyType[jsplugin.PinnedEndpoint](c, jsplugin.ContextKeyRelayEndpoint)
	}
	constraints := service.GetChannelConstraints(c)
	if endpoint.Generation == nil || endpoint.Plugin == nil || len(constraints.Pins) > 0 || common.GetContextKeyInt(c, constant.ContextKeyTokenBoundChannelId) > 0 {
		dispatchTaskPluginEndpoint(c, fallback)
		return
	}
	r := &endpointRetry{endpoint: endpoint, plugin: plugin}
	// Preserve all other filters. Only the initial handler's identity and
	// relay-only flag are local to an attempt.
	r.endpointIndex = -1
	for _, filter := range constraints.Filters {
		if filter.Kind == dto.FilterTaskPluginEndpoint {
			r.endpointIndex = len(r.shared)
			filter.TaskPluginRelayOnly = false
		}
		if r.endpointIndex >= 0 && filter.Kind == dto.FilterTaskPluginIdentity {
			if filter.TaskPluginKey != "" {
				r.shared[r.endpointIndex].AcceptedPluginIdentity = &filter
			}
			continue
		}
		r.shared = append(r.shared, filter)
	}
	if r.endpointIndex < 0 || c.Request == nil {
		dispatchTaskPluginEndpoint(c, fallback)
		return
	}
	r.client = c.Request.Context()
	if c.GetString(common.RequestIdKey) == "" {
		c.Set(common.RequestIdKey, common.NewRequestId())
	}
	c.Set(endpointRetryKey, r)
	defer func() {
		// There is no handler to refund if validation, binding, or admission fails
		// between handlers. Once resumed, the destination owns finalization.
		if r.previous != nil && r.previous.Billing != nil {
			r.previous.Billing.Refund(c)
		}
	}()
	for {
		if r.plugin {
			dispatchTaskPluginEndpoint(c, fallback)
		} else {
			fallback(c)
		}
		if !r.switching() || r.client.Err() != nil || c.Writer.Written() || c.IsAborted() {
			return
		}
		if !r.prepare(c) || r.client.Err() != nil {
			return
		}
	}
}

func (r *endpointRetry) prepare(c *gin.Context) bool {
	ch := r.next
	r.next = nil
	if policy := service.ParameterPolicy(c); policy != nil {
		// The destination decoder runs before ordinary channel setup. Bind
		// its group now so it never validates the previous group's payload.
		if err := policy.BindSelected(c, r.nextGroup, ch, r.param.ModelName); err != nil {
			respondPluginProtocolError(c, http.StatusServiceUnavailable, "get_channel_failed", "Channel unavailable")
			return false
		}
		r.param.RequestBody, _ = common.GetContextKeyType[[]byte](c, constant.ContextKeySelectionRequestBody)
		r.param.RequestBodySize = &policy.OriginalSize
		r.param.DynamicRoutingEligible = common.GetContextKeyBool(c, constant.ContextKeyDynamicRoutingEligible)
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		respondPluginProtocolError(c, http.StatusBadRequest, "invalid_request_error", "Invalid request body")
		return false
	}
	c.Request.Body = io.NopCloser(storage)
	constraints := service.GetChannelConstraints(c)
	constraints.Filters = append([]dto.ChannelFilter(nil), r.shared...)
	r.plugin = !r.plugin
	if r.plugin {
		c.Set(jsplugin.ContextKeyRelayEndpoint, nil)
		middleware.PreparePluginRetry(c, r.param, r.nextGroup, ch)
		if c.IsAborted() {
			return false
		}
		for _, filter := range constraints.Filters {
			if filter.Kind == dto.FilterTaskPluginIdentity && filter.TaskPluginKey != "" {
				r.shared[r.endpointIndex].AcceptedPluginIdentity = &filter
			}
		}
	} else {
		for _, key := range []string{
			jsplugin.ContextKeyPinnedEndpoint, jsplugin.ContextKeyPinnedPlugin,
			jsplugin.ContextKeyRouteRequest, jsplugin.ContextKeyProtocolRequest, jsplugin.ContextKeyRequestBodyText,
			"task_request", "task_action", "resolved_task_model", "expected_task_plugin_key", "task_plugin_key", "platform", "relay_mode",
		} {
			c.Set(key, nil)
		}
		c.Set(jsplugin.ContextKeyRelayEndpoint, r.endpoint)
		constraints.Filters[r.endpointIndex].TaskPluginRelayOnly = true
		service.AppendTaskPluginIdentityFilter(c, "")
	}
	if _, pinned, _ := constraints.ResolvedPin(); pinned {
		respondPluginProtocolError(c, http.StatusBadRequest, "invalid_request_error", "Cannot change channels for a pinned task")
		return false
	}
	if ok, _ := model.ChannelSatisfiesFilters(ch, r.param.ModelName, constraints.Filters); !ok {
		respondPluginProtocolError(c, http.StatusBadRequest, "invalid_request_error", "Channel does not support this request")
		return false
	}
	if apiErr := middleware.SetupContextForSelectedChannel(c, ch, r.param.ModelName); apiErr != nil {
		respondPluginProtocolError(c, apiErr.StatusCode, "get_channel_failed", "Channel unavailable")
		return false
	}
	return true
}

// Reuse the exact cursor and session, including the spent retry budget.
// Retain the previous owner until the destination installs its refund guard.
func (r *endpointRetry) resume(info *relaycommon.RelayInfo) error {
	old := r.previous
	info.InheritRetryState(old)
	if old.Billing != nil {
		session, ok := old.Billing.(*service.BillingSession)
		if !ok {
			return errors.New("cannot resume billing session")
		}
		if err := session.ResumeBilling(info); err != nil {
			return err
		}
	}
	r.previous = nil
	return nil
}

func (r *endpointRetry) selectChannel(c *gin.Context, info *relaycommon.RelayInfo, p *service.RetryParam) (*model.Channel, string, error) {
	constraints := service.GetChannelConstraints(c)
	localReselection := info.UsesParameterPolicyV2() && info.ParameterPolicyFailure && !info.UpstreamRequestStarted
	if r == nil || len(p.AttemptedChannelIds) == 0 && !localReselection || len(constraints.Pins) > 0 {
		return service.CacheGetRandomSatisfiedChannel(p)
	}
	if r.client.Err() != nil {
		return nil, p.TokenGroup, nil
	}
	if c.Writer.Written() {
		return service.CacheGetRandomSatisfiedChannel(p)
	}
	original := constraints.Filters
	constraints.Filters = r.shared
	defer func() { constraints.Filters = original }()
	ch, group, err := service.CacheGetRandomSatisfiedChannel(p)
	if err != nil || ch == nil {
		return ch, group, err
	}
	// The endpoint filter includes both families. Use the same identity
	// check as first distribution for type 105, extended and legacy channels.
	filter := r.shared[r.endpointIndex]
	filter.Kind = dto.FilterTaskPluginIdentity
	filter.TaskPluginKey = r.endpoint.Plugin.Meta.Key
	plugin, _ := model.ChannelSatisfiesFilters(ch, p.ModelName, []dto.ChannelFilter{filter})
	if plugin != r.plugin {
		r.param, r.previous, r.next, r.nextGroup = p, info, ch, group
		return nil, group, nil
	}
	return ch, group, nil
}
