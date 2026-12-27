package model

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
)

// Policies belong to public model names, independently of catalog metadata and
// upstream aliases. Existing option replication also distributes these settings.
const ModelRequestPolicyOptionPrefix = "ModelRequestPolicy."

type ModelRequestPolicy struct {
	PolicyVersion          int                            `json:"policy_version,omitempty"`
	Model                  string                         `json:"model"`
	ParameterCapabilities  *dto.ParameterCapabilityConfig `json:"parameter_capabilities,omitempty"`
	ParamOverride          map[string]any                 `json:"param_override,omitempty"`
	HeaderOverride         map[string]any                 `json:"header_override,omitempty"`
	ResponseHeaderOverride map[string]any                 `json:"response_header_override,omitempty"`
	ResponseBodyOverride   map[string]any                 `json:"response_body_override,omitempty"`
}

var modelRequestPolicyCache sync.Map

type cachedModelRequestPolicy struct {
	value  string
	policy *ModelRequestPolicy
}

func modelRequestPolicyKey(model string) string {
	return fmt.Sprintf("%s%x", ModelRequestPolicyOptionPrefix, sha256.Sum256([]byte(model)))
}

func ParseModelRequestPolicy(value string) (*ModelRequestPolicy, error) {
	var policy ModelRequestPolicy
	if err := common.UnmarshalJsonStr(value, &policy); err != nil {
		return nil, err
	}
	if err := policy.Validate(); err != nil {
		return nil, err
	}
	return &policy, nil
}

func isLegacyParameterPolicy(version int) bool {
	return version == 0 || version == 1
}

func (policy *ModelRequestPolicy) Validate() error {
	// This entry point writes the live V1 option. A V2 document is only valid
	// inside a complete release; validating its old-format projection is unsafe.
	if !isLegacyParameterPolicy(policy.PolicyVersion) {
		return fmt.Errorf("Invalid parameters")
	}
	if !validPolicyModelName(policy.Model) {
		return fmt.Errorf("invalid model name")
	}
	if err := policy.ParameterCapabilities.Validate(); err != nil {
		return err
	}
	if err := relaycommon.ValidateRequestHeaderOverride(policy.HeaderOverride); err != nil {
		return err
	}
	if value, exists := policy.ParamOverride["operations"]; exists {
		operations, ok := value.([]any)
		if !ok {
			return fmt.Errorf("parameter override operations must be an array")
		}
		for _, value := range operations {
			operation, ok := value.(map[string]any)
			if !ok {
				return fmt.Errorf("parameter override operation must be an object")
			}
			mode, ok := operation["mode"].(string)
			if !ok || strings.TrimSpace(mode) == "" {
				return fmt.Errorf("parameter override operation mode is required")
			}
		}
	}
	_, err := relaycommon.CompileResponseOverride(dto.ChannelSettings{
		ResponseHeaderOverride: policy.ResponseHeaderOverride,
		ResponseBodyOverride:   policy.ResponseBodyOverride,
	})
	return err
}

func validPolicyModelName(name string) bool {
	return name != "" && len(name) <= 255 && strings.TrimSpace(name) == name && !strings.ContainsAny(name, "\x00\r\n")
}

// GetModelRequestPolicy reads an immutable snapshot. Matching uses the public
// request model first, then its base name for request modifiers.
func GetModelRequestPolicy(model string) *ModelRequestPolicy {
	names := []string{model}
	if base := hostreasoning.BaseModelName(model); base != model && base != "" {
		names = append(names, base)
	}
	for _, name := range names {
		key := modelRequestPolicyKey(name)
		common.OptionMapRWMutex.RLock()
		value := common.OptionMap[key]
		common.OptionMapRWMutex.RUnlock()
		if value == "" {
			continue
		}
		if cached, ok := modelRequestPolicyCache.Load(key); ok && cached.(cachedModelRequestPolicy).value == value {
			return cached.(cachedModelRequestPolicy).policy
		}
		policy, err := ParseModelRequestPolicy(value)
		if err != nil || policy.Model != name {
			common.SysError("invalid model request policy: " + name)
			return nil
		}
		modelRequestPolicyCache.Store(key, cachedModelRequestPolicy{value: value, policy: policy})
		return policy
	}
	return nil
}

func SaveModelRequestPolicy(policy ModelRequestPolicy) error {
	value, err := common.Marshal(policy)
	if err != nil {
		return err
	}
	return UpdateOption(modelRequestPolicyKey(policy.Model), string(value))
}

// EffectiveModelParameterCapabilities is the model/channel view used by the catalog.
func EffectiveModelParameterCapabilities(requestModel, upstreamModel string, channel *dto.ParameterCapabilityConfig) *dto.ParameterCapabilityConfig {
	return EffectiveParameterCapabilities(requestModel, upstreamModel, channel, nil)
}

// EffectiveModelParamOverride is the model/channel view used by the catalog.
func EffectiveModelParamOverride(requestModel string, channel map[string]any) map[string]any {
	policy := GetModelRequestPolicy(requestModel)
	if policy == nil {
		return channel
	}
	return MergeOverrideLayers(policy.ParamOverride, channel)
}

// RequestHeaderPolicies holds immutable snapshots. A batch may share one
// upstream request only when every task uses the same pair of snapshots.
type RequestHeaderPolicies struct {
	defaults, user *ModelRequestPolicy
}

func (task *Task) RequestHeaderPolicies() RequestHeaderPolicies {
	if task == nil || task.Properties.OriginModelName == "" {
		return RequestHeaderPolicies{}
	}
	name := task.Properties.OriginModelName
	defaults := GetModelRequestPolicy(name)
	user := GetUserRequestPolicy(task.UserId, task.Group, name)
	// Body-only configuration does not split polling batches.
	if defaults != nil && len(defaults.HeaderOverride) == 0 {
		defaults = nil
	}
	if user != nil && len(user.HeaderOverride) == 0 {
		user = nil
	}
	return RequestHeaderPolicies{defaults, user}
}

func (p RequestHeaderPolicies) Merge(channel map[string]any) map[string]any {
	var defaults, user map[string]any
	if p.defaults != nil {
		defaults = p.defaults.HeaderOverride
	}
	if p.user != nil {
		user = p.user.HeaderOverride
	}
	if len(defaults) == 0 && len(user) == 0 {
		return channel
	}
	headers := make(map[string]any, len(defaults)+len(channel)+len(user))
	for _, layer := range []map[string]any{defaults, channel, user} {
		for _, name := range slices.Sorted(maps.Keys(layer)) {
			headers[relaycommon.HeaderOverrideKey(name)] = layer[name]
		}
	}
	return headers
}

// EffectiveRequestOverrides resolves static headers and body/header operations
// together. Static headers also apply on routes that replay the original body.
func (channel *Channel) EffectiveRequestOverrides(defaults, user *ModelRequestPolicy) (map[string]any, map[string]any) {
	return relaycommon.MergeOverrideLayers(
		defaults.requestOverrideLayer(),
		relaycommon.OverrideLayer{Body: channel.GetParamOverride(), Headers: channel.GetHeaderOverride()},
		user.requestOverrideLayer(),
	)
}

func (policy *ModelRequestPolicy) requestOverrideLayer() relaycommon.OverrideLayer {
	if policy == nil {
		return relaycommon.OverrideLayer{}
	}
	return relaycommon.OverrideLayer{Body: policy.ParamOverride, Headers: policy.HeaderOverride}
}

// MergeOverrideLayers applies the same destination precedence to body-only
// policies, including response operations that copy from an original header.
func MergeOverrideLayers(layers ...map[string]any) map[string]any {
	scopes := make([]relaycommon.OverrideLayer, len(layers))
	for i, body := range layers {
		scopes[i].Body = body
	}
	body, _ := relaycommon.MergeOverrideLayers(scopes...)
	return body
}
