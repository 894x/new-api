package model

import (
	"errors"
	"maps"
	"strings"

	"github.com/QuantumNous/new-api/relaykit/dto"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
)

// User rules are selected by the public model, independently of any upstream
// alias. Resolve returns a fresh map so an attempt never edits the policy cache.
func (p *ModelRequestPolicy) ResolvedCapabilities() map[string]dto.ParameterCapability {
	if p == nil || p.ParameterCapabilities == nil {
		return nil
	}
	return p.ParameterCapabilities.Resolve(p.Model)
}

var billingFieldSeparators = strings.NewReplacer("_", "", "-", "")

func userCapabilityRequiresRejection(path string) bool {
	leaf := path[strings.LastIndexByte(path, '.')+1:]
	switch strings.ToLower(billingFieldSeparators.Replace(leaf)) {
	case "n", "maxtokens", "maxcompletiontokens", "maxoutputtokens", "maxtokenstosample",
		"seconds", "duration", "durationseconds", "resolution", "quality", "size",
		"batchsize", "batchcount", "imagecount", "numimages", "samplecount":
		return true
	}
	return false
}

func validateUserCapabilityRestrictions(parameters map[string]dto.ParameterCapability) error {
	for path, rule := range parameters {
		if userCapabilityRequiresRejection(path) && (rule.HasMediaTransform() || rule.OnViolation != "" && rule.OnViolation != dto.ParameterCapabilityActionReject) {
			return errors.New("Billing parameters must reject invalid values.")
		}
		if rule.Required != nil && *rule.Required && rule.Supported != nil && !*rule.Supported {
			return errors.New("A required parameter cannot be unsupported.")
		}
	}
	return nil
}

// EffectiveParameterCapabilities resolves each scope in its own model namespace.
// A higher layer replaces the complete rule for each configured path, including
// omitted bounds, selection flags, actions and media settings.
func EffectiveParameterCapabilities(requestModel, upstreamModel string, channel *dto.ParameterCapabilityConfig, user map[string]dto.ParameterCapability) *dto.ParameterCapabilityConfig {
	parameters := GetModelRequestPolicy(requestModel).ResolvedCapabilities()
	if len(parameters) == 0 && len(user) == 0 {
		return channel
	}
	if parameters == nil {
		parameters = make(map[string]dto.ParameterCapability, len(user))
	}
	maps.Copy(parameters, channel.Resolve(hostreasoning.BaseModelName(upstreamModel)))
	maps.Copy(parameters, user)
	return &dto.ParameterCapabilityConfig{Defaults: parameters}
}
