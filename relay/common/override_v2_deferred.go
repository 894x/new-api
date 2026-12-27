package common

import (
	"fmt"
	"maps"
	"strings"
)

// ValidateDeferredMediaOverridesV2 checks a support-only Seedance SLS policy
// against the mapped model before a release or durable receipt is accepted.
func ValidateDeferredMediaOverridesV2(override map[string]any, model string) error {
	_, err := deferredMediaStart(override, model, true)
	return err
}

// SplitDeferredMediaOverridesV2 preserves the scalar operations and literals
// in the foreground. Only a trailing sequence of model-scoped conversions can
// run later without retaining request headers, credentials or retry state.
func SplitDeferredMediaOverridesV2(override map[string]any, model string, supportOnly bool) (map[string]any, map[string]any, error) {
	start, err := deferredMediaStart(override, model, supportOnly)
	if err != nil {
		return nil, nil, err
	}
	if start < 0 {
		return override, nil, nil
	}
	ops, _ := overrideOperationMaps(override["operations"])
	before := maps.Clone(override)
	before["operations"] = ops[:start]
	return before, map[string]any{"operations": ops[start:]}, nil
}

func deferredMediaStart(override map[string]any, model string, supportOnly bool) (int, error) {
	ops, err := compilePolicyOperations(override, true)
	if err != nil {
		return -1, err
	}
	if err := validateMediaMode(ops, true, supportOnly); err != nil {
		return -1, err
	}
	start := -1
	for i, op := range ops {
		if op.Mode != "convert_media" {
			if start >= 0 || strings.Contains(op.Mode, "header") || op.Mode == "sync_fields" {
				return -1, fmt.Errorf("deferred media must follow all scalar overrides and cannot use header or sync operations")
			}
			continue
		}
		if start < 0 {
			start = i
		}
		for _, cond := range op.Conditions {
			if cond.ValuePath != "" || cond.Path != "model" && cond.Path != "upstream_model" {
				return -1, fmt.Errorf("deferred media conditions must depend on the model alone")
			}
		}
		if !supportOnly || op.action.videoTarget != "auto" {
			continue
		}
		// SLS normalizes content media to URLs after running the archived
		// overrides. A Base64-only delivery could never pass the wire check.
		if supported := op.action.rule.Media.Formats["url"].Supported; supported != nil && *supported {
			continue
		}
		context, err := marshalContextJSON(map[string]any{"model": model, "upstream_model": model})
		if err != nil {
			return -1, err
		}
		matched, err := checkConditions(nil, context, op.Conditions, op.Logic)
		if err != nil {
			return -1, err
		}
		if matched {
			return -1, fmt.Errorf("Seedance SLS video delivery must support URL output")
		}
	}
	return start, nil
}
