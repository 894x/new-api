package middleware

import (
	"bytes"
	"errors"
	"io"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Preserve the client's actual JSON for public admission, independent of the
// internal task envelope consumed by the compatibility adaptor.
func installNativeTaskEnvelope(c *gin.Context, native map[string]any) error {
	body, err := service.NativeTaskEnvelope(native, common.GetContextKeyString(c, constant.ContextKeyTaskResponseFormat))
	if err != nil {
		return err
	}
	if model.HasParameterPolicyReleases() {
		storage, err := common.GetBodyStorage(c)
		if err != nil {
			return err
		}
		raw, err := storage.Bytes()
		if err != nil {
			return err
		}
		common.SetContextKey(c, constant.ContextKeyNativeParameterBody, raw)
	} else {
		c.Set(parameterReleaseKey, nil)
	}
	common.CleanupBodyStorage(c)
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	c.Request.ContentLength = int64(len(body))
	c.Set(common.KeyRequestBody, body)
	return nil
}

// PrepareParameterPolicyTaskAttempt rebuilds the selected plugin's inputs from
// this group's normalized body. It never runs the Gin chain or a submit hook.
// A changed origin or model would invalidate the earlier permission and pin.
func PrepareParameterPolicyTaskAttempt(c *gin.Context, retry *service.RetryParam, group string, ch *model.Channel) error {
	policy := service.ParameterPolicy(c)
	if policy == nil {
		return nil
	}
	if common.GetContextKeyString(c, constant.ContextKeyTaskResponseFormat) != "" {
		// The native compatibility driver decodes the rebuilt envelope.
		return nil
	}
	pin, ok := common.GetContextKeyType[jsplugin.PinnedPlugin](c, jsplugin.ContextKeyPinnedPlugin)
	if !ok || pin.Plugin == nil {
		return nil
	}
	if group == "" || group == "auto" || retry.ModelName != policy.PublicModel || ch == nil {
		return service.ErrParameterPolicyConfiguration
	}
	fields, _ := common.GetContextKeyType[[]byte](c, constant.ContextKeySelectionRequestBody)
	retry.RequestBody, retry.RequestBodySize = fields, &policy.OriginalSize
	retry.DynamicRoutingEligible = common.GetContextKeyBool(c, constant.ContextKeyDynamicRoutingEligible)
	if err := validatePolicyQuantities(gjson.ParseBytes(fields), true, true, pin.Plugin.Meta.AcceptsAutoDuration()); err != nil {
		return err
	}
	req, err := buildTaskPluginRouteRequest(c)
	if err != nil {
		return err
	}
	body, _ := req.Body.(map[string]any)
	if err := service.RejectAssetReferences(body); err != nil {
		return err
	}
	plugin := pin.Plugin
	var result any
	var text common.RawMessage
	var action string
	if route, ok := common.GetContextKeyType[jsplugin.PinnedRoute](c, jsplugin.ContextKeyPinnedRoute); ok {
		if route.Plugin != plugin || route.Route.Decode == "" {
			return service.ErrParameterPolicyConfiguration
		}
		action = route.Route.Action
		result, text, err = plugin.Engine.CallPathWithMemberJSON(c.Request.Context(), 0, plugin.Meta.JSONTextMember("requestBody"), "native", []string{route.Route.Decode}, req.JSValueFor(plugin.Meta))
	} else if endpoint, ok := common.GetContextKeyType[jsplugin.PinnedEndpoint](c, jsplugin.ContextKeyPinnedEndpoint); ok {
		if endpoint.Plugin != plugin || endpoint.Model != policy.PublicModel {
			return service.ErrParameterPolicyConfiguration
		}
		stream, background := jsonBodyBoolFlags(c)
		if endpoint.Protocol == "openai_responses" && (stream && !plugin.Meta.ProtocolSupports(endpoint.Protocol, "stream") || background && !plugin.Meta.ProtocolSupports(endpoint.Protocol, "background") || !stream && !background && !plugin.Meta.ProtocolSupports(endpoint.Protocol, "sync")) {
			return errors.New("plugin does not support the selected request mode")
		}
		protocol := jsplugin.ProtocolRequestContext{RouteRequestContext: req, Protocol: endpoint.Protocol, Operation: endpoint.Operation.Name, Model: endpoint.Model, UpstreamModel: endpoint.MappedModel, Stream: stream}
		result, text, err = plugin.Engine.CallPathWithMemberJSON(c.Request.Context(), jsplugin.DefaultCallTimeout, plugin.Meta.JSONTextMember("requestBody"), "protocols", []string{endpoint.Protocol, "decodeRequest"}, protocol.JSValueFor(plugin.Meta))
		c.Set(jsplugin.ContextKeyProtocolRequest, protocol)
	} else {
		// Generic /v1/tasks/:key has no decoder and preserves the JSON order
		// of the normalized request for plugins with json-order@1.
		if !strings.HasPrefix(c.Request.URL.Path, "/v1/tasks/") {
			return nil
		}
		payload, ok := body["value"].(map[string]any)
		if !ok || payload["model"] != policy.PublicModel {
			return service.ErrParameterPolicyConfiguration
		}
		c.Set("task_request", payload)
		if plugin.Meta.PreservesJSONOrder() {
			c.Set(jsplugin.ContextKeyRequestBodyText, common.RawMessage(req.BodyText))
		}
		return nil
	}
	decoded, ok := result.(map[string]any)
	if err != nil || !ok || decoded["kind"] != "submit" || decoded["model"] != policy.PublicModel {
		return errors.New("normalized task request rejected")
	}
	if _, exists := decoded["renderer"]; exists {
		return errors.New("invalid task intent")
	}
	if raw, hasAction := decoded["action"]; hasAction {
		value, ok := raw.(string)
		if !ok {
			return errors.New("invalid task action")
		}
		if strings.TrimSpace(value) != "" {
			action = value
		}
	}
	original, _ := common.GetContextKeyType[[]*model.Task](c, constant.ContextKeyOriginTasks)
	if _, references := decoded["originTaskIds"]; references || len(original) > 0 {
		probe := c.Copy()
		common.SetContextKey(probe, constant.ContextKeyChannelConstraints, &dto.ChannelConstraints{})
		common.SetContextKey(probe, constant.ContextKeyOriginTasks, nil)
		if issue := applyOriginTaskIntent(probe, decoded, plugin.Meta); issue != nil {
			return errors.New("invalid task origin")
		}
		resolved, _ := common.GetContextKeyType[[]*model.Task](probe, constant.ContextKeyOriginTasks)
		if len(original) != len(resolved) {
			return errors.New("task origin changed")
		}
		for i, origin := range resolved {
			if origin.ChannelId != ch.Id || origin.TaskID != original[i].TaskID {
				return errors.New("task origin changed")
			}
		}
	}
	req.RequestBody = decoded["requestBody"]
	c.Set(jsplugin.ContextKeyRouteRequest, req)
	c.Set(jsplugin.ContextKeyRequestBodyText, text)
	c.Set("task_request", req.RequestBody)
	c.Set("task_action", action)
	return nil
}
