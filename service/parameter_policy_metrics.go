package service

import (
	"maps"
	"strings"
	"sync/atomic"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
	"github.com/gin-gonic/gin"
)

const parameterPolicyEventSource = "parameter_policy_v2"

// Per-process counters for V2 traffic. No identifiers, parameter names, model
// names or untrusted strings become metric labels. A public evaluation is one
// uncached group, a dispatch is one actual upstream attempt.
var parameterPolicyMetrics struct {
	requests, admissions, rejected, rewrites                            atomic.Uint64
	exclusions, validationFailures, overrideFailures, localReselections atomic.Uint64
	sent, billingFailures, compared, changed                            atomic.Uint64
}

type ParameterPolicyMetrics struct {
	Requests                uint64 `json:"requests"`
	PublicEvaluations       uint64 `json:"public_evaluations"`
	PublicRejections        uint64 `json:"public_rejections"`
	PublicRewrites          uint64 `json:"public_rewrites"`
	CandidateExclusions     uint64 `json:"candidate_exclusions"`
	FinalValidationFailures uint64 `json:"final_validation_failures"`
	ChannelOverrideFailures uint64 `json:"channel_override_failures"`
	LocalReselections       uint64 `json:"local_reselections"`
	UpstreamDispatches      uint64 `json:"upstream_dispatches"`
	BillingFailures         uint64 `json:"billing_failures"`
	Compared                uint64 `json:"compared"`
	Differences             uint64 `json:"differences"`
}

func GetParameterPolicyMetrics() ParameterPolicyMetrics {
	m := &parameterPolicyMetrics
	return ParameterPolicyMetrics{
		Requests: m.requests.Load(), PublicEvaluations: m.admissions.Load(), PublicRejections: m.rejected.Load(),
		PublicRewrites: m.rewrites.Load(), CandidateExclusions: m.exclusions.Load(),
		FinalValidationFailures: m.validationFailures.Load(), ChannelOverrideFailures: m.overrideFailures.Load(),
		LocalReselections: m.localReselections.Load(), UpstreamDispatches: m.sent.Load(),
		BillingFailures: m.billingFailures.Load(), Compared: m.compared.Load(), Differences: m.changed.Load(),
	}
}

// Restrict the audit to schema names. Concrete wildcard children may contain
// arbitrary client text (e.g. a tool property name or a private identifier).
func policyAuditPath(path string) string {
	switch path {
	case dto.ParameterCapabilityRequestBodySizeBytes, dto.ParameterCapabilityImageInput, dto.ParameterCapabilityVideoInput:
		return path
	}
	root, _, _ := strings.Cut(path, ".")
	switch root {
	case "temperature", "top_p", "top_k", "reasoning", "reasoning_effort",
		"service_tier", "model", "messages", "input", "contents", "tools",
		"system", "instructions", "generationConfig", "max_tokens", "max_output_tokens",
		"max_completion_tokens", "size", "resolution", "quality", "seconds", "duration", "n", "stream":
		return root
	}
	return ""
}

func policyAuditOperations(operations []string) []string {
	var safe []string
	for _, line := range operations {
		mode, path, _ := strings.Cut(line, " ")
		switch mode {
		case "set", "delete", "copy", "move", "prepend", "append", "clamp", "drop_invalid", "convert_media",
			"replace", "regex_replace", "prune_objects", "trim_space", "trim_prefix", "trim_suffix", "ensure_prefix",
			"ensure_suffix", "to_upper", "to_lower", "set_header", "delete_header", "copy_header", "move_header",
			"copy_from_header", "pass_headers", "sync_fields", "return_error":
		default:
			continue
		}
		if key := policyAuditPath(path); key != "" {
			mode += " " + key
		}
		safe = append(safe, mode)
		if len(safe) == 32 {
			break
		}
	}
	return safe
}

func (s *RequestPolicyState) observePublicPolicy(p *ParameterPolicyRequest, group, stage, path string, operations []string, err error) {
	parameterPolicyMetrics.admissions.Add(1)
	scope := "model"
	if p.Release.UserPolicy(p.UserID, group, p.PublicModel) != nil {
		scope = "model_user"
	}
	admission := PolicyEvent{Stage: "public_admission", Group: group, Rule: scope, Health: "unchanged", Dispatched: new(false),
		Decision: PolicyDecision{Action: "pass", Reason: "public_admission", Source: parameterPolicyEventSource}}
	if err != nil && stage == "public_admission" {
		parameterPolicyMetrics.rejected.Add(1)
		admission.ErrorSource = "local"
		admission.Decision.Action = "exclude"
		admission.Parameter = policyAuditPath(path)
	}
	s.AddEvent(admission)
	if stage == "public_admission" || err == nil && len(operations) == 0 {
		return
	}
	event := PolicyEvent{Stage: "public_override", Group: group, Rule: scope, Health: "unchanged", Dispatched: new(false),
		Operations: policyAuditOperations(operations), Decision: PolicyDecision{Action: "apply", Reason: "public_override", Source: parameterPolicyEventSource}}
	if err != nil {
		event.Decision.Action = "stop"
		event.ErrorSource = "local"
	} else {
		parameterPolicyMetrics.rewrites.Add(uint64(len(operations)))
	}
	s.AddEvent(event)
}

// ObserveChannelPolicy implements relaycommon.ParameterPolicyObserver. It
// receives fixed stage names and sanitized operation IDs, never request data.
func (s *RequestPolicyState) ObserveChannelPolicy(channelID int, group, stage, action, path string, operations []string) {
	switch stage {
	case "channel_validation":
		if action == "reject" {
			parameterPolicyMetrics.validationFailures.Add(1)
		}
	case "channel_override", "channel_fixed":
		if action == "reject" {
			parameterPolicyMetrics.overrideFailures.Add(1)
		}
	case "channel_billing":
		parameterPolicyMetrics.billingFailures.Add(1)
	case "dispatch":
		parameterPolicyMetrics.sent.Add(1)
	default:
		return
	}
	event := PolicyEvent{Stage: stage, Rule: "channel", Group: group, ChannelID: channelID, Parameter: policyAuditPath(path), Operations: policyAuditOperations(operations),
		Dispatched: new(stage == "dispatch"), Decision: PolicyDecision{Action: action, Reason: stage, Source: parameterPolicyEventSource}}
	if action == "reject" || action == "stop" {
		event.ErrorSource, event.Health = "local", "unchanged"
	}
	s.AddEvent(event)
}

func RecordParameterPolicyBillingFailure(c *gin.Context) {
	if p := ParameterPolicy(c); p == nil || p.simulation {
		return
	}
	parameterPolicyMetrics.billingFailures.Add(1)
	RequestPolicy(c).AddEvent(PolicyEvent{Stage: "billing_adjustment", Dispatched: new(false), Decision: PolicyDecision{Action: "stop", Reason: "billing_adjustment", Source: parameterPolicyEventSource}, ErrorSource: "local", Health: "unchanged"})
}

type parameterPolicyCandidate struct {
	group   string
	channel int
}

const (
	comparedCandidate uint8 = 1 << iota
	excludedCandidate
)

// Both ranking and the selected-channel recheck can visit the same pair.
// Bound diagnostic memory independently of the size of a routing pool.
func (s *RequestPolicyState) firstCandidateObservation(group string, channelID int, flag uint8) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := parameterPolicyCandidate{group, channelID}
	if s.parameterCandidates[key]&flag != 0 {
		return false
	}
	if s.parameterCandidates == nil {
		s.parameterCandidates = make(map[parameterPolicyCandidate]uint8)
	}
	if len(s.parameterCandidates) >= 4096 && s.parameterCandidates[key] == 0 {
		return false
	}
	s.parameterCandidates[key] |= flag
	return true
}

// Compare only deterministic eligibility checks. Capture all external inputs
// before entering the channel cache lock. The callback performs no I/O and
// does not execute either version's override or media conversion engine.
func compareParameterPolicySelection(c *gin.Context, group string) func(*model.Channel, *dto.ParameterCapabilityConfig, bool) {
	p := ParameterPolicy(c)
	if p == nil || p.simulation || p.frozenGroup != "" {
		return nil
	}
	state := RequestPolicy(c)
	defaults := model.GetModelRequestPolicy(p.PublicModel).ResolvedCapabilities()
	user := model.GetUserRequestPolicy(p.UserID, group, p.PublicModel).ResolvedCapabilities()
	checker := relayparam.NewSelectionCapabilityChecker(p.originalFields, &p.OriginalSize)
	return func(channel *model.Channel, legacy *dto.ParameterCapabilityConfig, eligible bool) {
		if channel == nil || !state.firstCandidateObservation(group, channel.Id, comparedCandidate) {
			return
		}
		upstream := hostreasoning.BaseModelName(p.Release.Channels[channel.Id].UpstreamModel)
		rules := make(map[string]dto.ParameterCapability, len(defaults)+len(user))
		maps.Copy(rules, defaults)
		maps.Copy(rules, legacy.Resolve(upstream))
		maps.Copy(rules, user)
		for _, rule := range rules {
			if rule.Media != nil {
				return
			}
		}
		err := checker.Check(&dto.ParameterCapabilityConfig{Defaults: rules}, upstream)
		parameterPolicyMetrics.compared.Add(1)
		if (err == nil) != eligible {
			parameterPolicyMetrics.changed.Add(1)
		}
	}
}

func observeParameterPolicyExclusion(c *gin.Context, group string) func(int, string) {
	if p := ParameterPolicy(c); p == nil || p.simulation {
		return nil
	}
	state := RequestPolicy(c)
	return func(channelID int, reason string) {
		if !state.firstCandidateObservation(group, channelID, excludedCandidate) {
			return
		}
		switch reason {
		case "capability", "mapping", "passthrough", "missing":
		default:
			reason = "incompatible"
		}
		parameterPolicyMetrics.exclusions.Add(1)
		state.AddEvent(PolicyEvent{Stage: "channel_selection", Rule: "channel", Dispatched: new(false), ChannelID: channelID, Group: group, Decision: PolicyDecision{Action: "exclude", Reason: reason, Source: parameterPolicyEventSource}, ErrorSource: "local", Health: "unchanged"})
	}
}
