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

func (policy *ModelRequestPolicy) Validate() error {
	if policy.Model == "" || len(policy.Model) > 255 || strings.TrimSpace(policy.Model) != policy.Model || strings.ContainsAny(policy.Model, "\x00\r\n") {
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

// EffectiveModelParameterCapabilities resolves each scope against its own model
// namespace, then applies channel fields over model defaults without mutation.
func EffectiveModelParameterCapabilities(requestModel, upstreamModel string, channel *dto.ParameterCapabilityConfig) *dto.ParameterCapabilityConfig {
	policy := GetModelRequestPolicy(requestModel)
	if policy == nil || policy.ParameterCapabilities == nil {
		return channel
	}
	upstreamModel = hostreasoning.BaseModelName(upstreamModel)
	merged := &dto.ParameterCapabilityConfig{
		Defaults: policy.ParameterCapabilities.Resolve(policy.Model),
		Rules: []dto.ModelParameterCapabilityRule{{
			Selector:   dto.ParameterCapabilitySelector{Type: dto.ParameterCapabilitySelectorExact, Value: upstreamModel},
			Parameters: channel.Resolve(upstreamModel),
		}},
	}
	return &dto.ParameterCapabilityConfig{Defaults: merged.Resolve(upstreamModel)}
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

// EffectiveRequestOverrides builds both maps for an upstream attempt. Static
// headers also apply on routes that send the request body through unchanged.
func (channel *Channel) EffectiveRequestOverrides(defaults, user *ModelRequestPolicy) (map[string]any, map[string]any) {
	channelPolicy := ModelRequestPolicy{ParamOverride: channel.GetParamOverride(), HeaderOverride: channel.GetHeaderOverride()}
	if defaults == nil && user == nil {
		return channelPolicy.ParamOverride, channelPolicy.HeaderOverride
	}
	headers := RequestHeaderPolicies{defaults, user}.Merge(channelPolicy.HeaderOverride)
	layers := make([]map[string]any, 0, 5)
	headerOperations := false
	for _, policy := range []*ModelRequestPolicy{defaults, &channelPolicy, user} {
		if policy == nil {
			continue
		}
		// An earlier set_header/delete_header must not win over this layer's
		// explicit headers. Reapply them before this layer's own operations.
		if headerOperations && len(policy.HeaderOverride) != 0 {
			var restore []any
			for _, name := range slices.Sorted(maps.Keys(policy.HeaderOverride)) {
				key := relaycommon.HeaderOverrideKey(name)
				if key != "*" && !strings.HasPrefix(key, "re:") {
					restore = append(restore, map[string]any{"mode": "set_header", "path": key, "value": policy.HeaderOverride[name]})
				}
			}
			if len(restore) > 0 {
				layers = append(layers, map[string]any{"operations": restore})
			}
		}
		layers = append(layers, policy.ParamOverride)
		ops, _ := policy.ParamOverride["operations"].([]any)
		for _, op := range ops {
			entry, _ := op.(map[string]any)
			switch entry["mode"] {
			case "set_header", "delete_header", "copy_header", "move_header", "pass_headers", "sync_fields":
				headerOperations = true
			}
		}
	}
	return MergeOverrideLayers(layers...), headers
}

// MergeOverrideLayers combines literal fields and operations in ascending
// priority. Identical operations in different layers run at the higher priority
// position. Intentional repeats within a layer are matched one-for-one.
func MergeOverrideLayers(layers ...map[string]any) map[string]any {
	var single map[string]any
	count := 0
	for _, layer := range layers {
		if len(layer) > 0 {
			single = layer
			count++
		}
	}
	if count <= 1 {
		return single
	}

	// Walk backwards to keep the highest-priority occurrence of each rule.
	var operations []any
	higher := make(map[string]int)
	escape := strings.NewReplacer("\\", "\\\\", ".", "\\.", "*", "\\*", "?", "\\?")
	for i := len(layers) - 1; i >= 0; i-- {
		layer := layers[i]
		if len(layer) == 0 {
			continue
		}
		value, hasOperations := layer["operations"]
		var ordered []any
		for _, key := range slices.Sorted(maps.Keys(layer)) {
			if hasOperations && strings.EqualFold(strings.TrimSpace(key), "operations") {
				continue
			}
			path := escape.Replace(key)
			ordered = append(ordered, map[string]any{"mode": "set", "path": path, "value": layer[key]})
		}
		if hasOperations {
			ops, ok := value.([]any)
			if !ok {
				// Preserve the existing runtime error for malformed channel configs.
				return map[string]any{"operations": value}
			}
			ordered = append(ordered, ops...)
		}
		copies := make(map[string]int)
		for j := len(ordered) - 1; j >= 0; j-- {
			op := ordered[j]
			if key, ok := parameterOverrideOperationKey(op); ok {
				copies[key]++
				if copies[key] <= higher[key] {
					continue
				}
			}
			operations = append(operations, op)
		}
		for key, n := range copies {
			higher[key] = max(higher[key], n)
		}
	}
	slices.Reverse(operations)
	return map[string]any{"operations": operations}
}

// parameterOverrideOperationKey ignores display descriptions and equivalent
// optional defaults. Values and condition order remain significant. Cloning
// avoids changing persisted configuration or snapshots shared by requests.
func parameterOverrideOperationKey(value any) (string, bool) {
	operation, ok := value.(map[string]any)
	if !ok {
		return "", false
	}
	if _, ok := operation["mode"].(string); !ok {
		return "", false
	}
	identity := maps.Clone(operation)
	delete(identity, "description")
	for _, key := range []string{"path", "from", "to", "logic"} {
		if value, ok := identity[key].(string); ok && value == "" {
			delete(identity, key)
		}
	}
	if value, ok := identity["keep_origin"].(bool); ok && !value {
		delete(identity, "keep_origin")
	}
	if identity["value"] == nil {
		delete(identity, "value")
	}
	if logic, ok := identity["logic"].(string); ok {
		switch strings.ToUpper(logic) {
		case "OR":
			delete(identity, "logic")
		case "AND":
			identity["logic"] = "AND"
		}
	}
	if conditions, ok := identity["conditions"].([]any); ok {
		if len(conditions) == 0 {
			delete(identity, "conditions")
		} else {
			normalized := make([]any, 0, len(conditions))
			for _, value := range conditions {
				condition, ok := value.(map[string]any)
				if !ok {
					return "", false
				}
				condition = maps.Clone(condition)
				for _, key := range []string{"invert", "pass_missing_key"} {
					if value, ok := condition[key].(bool); ok && !value {
						delete(condition, key)
					}
				}
				normalized = append(normalized, condition)
			}
			identity["conditions"] = normalized
		}
	}
	encoded, err := common.Marshal(identity)
	return string(encoded), err == nil
}
