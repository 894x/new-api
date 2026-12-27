package common

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"golang.org/x/net/http/httpguts"
)

func policyAuditOperation(mode, path, to string) string {
	if mode == "move" || mode == "copy" {
		path = to
	}
	// Neither user-provided wildcard keys nor configuration values belong in
	// the logs. Keep named policy fields only, even with debug logging enabled.
	root, _, _ := strings.Cut(path, ".")
	switch root {
	case "temperature", "top_p", "top_k", "reasoning", "reasoning_effort",
		"service_tier", "model", "messages", "input", "contents", "tools",
		"system", "instructions", "generationConfig", "max_tokens", "max_output_tokens":
		return mode + " " + root
	}
	return mode
}

func policyChannelVariable(root string) bool {
	switch root {
	case "upstream_model", "channel", "channel_id", "channel_type", "channel_name", "is_channel_test",
		"retry", "retry_index", "is_retry":
		return true
	}
	return strings.HasPrefix(root, "last_error")
}

func policyContextPath(path string) bool {
	root, _, _ := strings.Cut(path, ".")
	switch root {
	case "user_id", "user_group", "token_group", "using_group", "original_model", "model",
		"request_path", paramOverrideContextRequestHeaders:
		return true
	}
	return policyChannelVariable(root)
}

func policyContext(info *RelayInfo, channel bool) map[string]any {
	if info == nil {
		return make(map[string]any)
	}
	ctx := BuildParamOverrideContext(info)
	model := info.PublicModelName
	if model == "" {
		model = info.OriginModelName
	}
	ctx["original_model"] = model
	ctx["model"] = model
	if !channel {
		for name := range ctx {
			if policyChannelVariable(name) || name == paramOverrideContextHeaderOverride {
				delete(ctx, name)
			}
		}
	} else if info.ChannelMeta != nil {
		ctx["channel_id"] = info.ChannelId
		ctx["channel_type"] = info.ChannelType
		ctx["channel"] = map[string]int{"id": info.ChannelId, "type": info.ChannelType}
		if upstream := info.ParameterPolicyModelName(); upstream != "" {
			ctx["model"], ctx["upstream_model"] = upstream, upstream
		}
	}
	headers, _ := ctx[paramOverrideContextRequestHeaders].(map[string]any)
	for name := range headers {
		if !PolicyReadableHeaderV2(name) && !(channel && policyPassthroughHeader(name)) {
			delete(headers, name)
		}
	}
	return ctx
}

func validatePolicyConditions(conditions []ConditionOperation, logic string, channel bool) error {
	if !strings.EqualFold(logic, "or") && !strings.EqualFold(logic, "and") && logic != "" {
		return fmt.Errorf("condition logic must be AND or OR")
	}
	for i := range conditions {
		cond := &conditions[i]
		cond.scoped = true
		for _, path := range []string{cond.Path, cond.ValuePath} {
			if path == "" {
				continue
			}
			root, tail, _ := strings.Cut(path, ".")
			if path != strings.TrimSpace(path) || root == "" || root == paramOverrideContextHeaderOverride || root == "channel_name" ||
				root == paramOverrideContextAuditRecorder || !channel && policyChannelVariable(root) {
				return fmt.Errorf("condition path %q is unavailable at this stage", path)
			}
			if policyChannelVariable(root) {
				switch path {
				case "upstream_model", "channel.id", "channel.type", "channel_id", "channel_type", "is_channel_test",
					"retry_index", "is_retry", "retry.index", "retry.is_retry",
					"last_error.status_code", "last_error.message", "last_error.code", "last_error.error_code",
					"last_error.type", "last_error.error_type", "last_error.skip_retry", "last_error_status_code",
					"last_error_message", "last_error_code", "last_error_type":
				default:
					return fmt.Errorf("unknown channel condition path %q", path)
				}
			}
			if root == paramOverrideContextRequestHeaders && (!PolicyReadableHeaderV2(tail) || normalizeHeaderContextKey(tail) != tail) {
				return fmt.Errorf("condition requires a permitted lowercase request header")
			}
		}
		switch strings.ToLower(cond.Mode) {
		case "full", "prefix", "suffix", "contains":
		case "gt", "gte", "lt", "lte", "in", "subset":
			if cond.ValuePath != "" {
				break
			}
			encoded, err := common.Marshal(cond.Value)
			if err != nil {
				return err
			}
			operand := ojson.ParseBytes(encoded)
			if strings.EqualFold(cond.Mode, "in") || strings.EqualFold(cond.Mode, "subset") {
				if _, err = compareSetValues(ojson.Result{}, operand, "in"); err != nil {
					return err
				}
			} else if operand.Type != ojson.Number {
				return fmt.Errorf("comparison requires a numeric operand")
			}
		case "regex":
			if cond.ValuePath != "" {
				break
			}
			pattern, ok := cond.Value.(string)
			if !ok {
				return fmt.Errorf("regex requires a string")
			}
			compiled, err := getParamOverrideRegex(pattern)
			if err != nil {
				return err
			}
			cond.regex = compiled
		default:
			return fmt.Errorf("unknown condition mode %q", cond.Mode)
		}
	}
	return nil
}

var policyFieldPattern = regexp.MustCompile(`^[A-Za-z_](?:[A-Za-z0-9_-]|\\[.*?\\])*$`)
var policyKeySeparators = strings.NewReplacer("_", "", "-", "")

func validatePolicyWritePath(path string, channel bool) error {
	parts := relayparam.JSONPathSegments(path)
	root := strings.ToLower(parts[0])
	if !policyFieldPattern.MatchString(root) || policyContextPath(root) ||
		root == "group" || root == "routing_group" || root == "token_id" || root == paramOverrideContextHeaderOverride {
		return fmt.Errorf("invalid or protected override target %q", path)
	}
	for _, part := range parts {
		if part == "" || strings.TrimSpace(part) != part {
			return fmt.Errorf("invalid override path %q", path)
		}
		key := policyKeySeparators.Replace(strings.ToLower(part))
		switch key {
		case "apikey", "tokenkey", "accesstoken", "refreshtoken", "authorization", "cookie", "password", "secret":
			return fmt.Errorf("credential fields cannot be override targets")
		}
		if channel && policyBillingField(key) {
			return fmt.Errorf("channel overrides cannot change a billing parameter")
		}
	}
	return nil
}

func policyBillingField(key string) bool {
	switch key {
	case "n", "maxtokens", "maxcompletiontokens", "maxoutputtokens", "maxtokenstosample",
		"seconds", "duration", "durationseconds", "resolution", "quality", "size",
		"batchsize", "batchcount", "imagecount", "numimages", "samplecount":
		return true
	}
	return false
}

// PolicyReadableHeaderV2 limits V2 condition and body reads to non-secret
// client metadata. Same-name affinity passthrough has a separate allowlist.
func PolicyReadableHeaderV2(name string) bool {
	switch normalizeHeaderContextKey(name) {
	case "accept", "accept-language", "content-type", "user-agent", "anthropic-beta", "anthropic-version",
		"openai-beta", "x-request-id", "x-client-version", "x-stainless-lang", "x-stainless-package-version":
		return true
	}
	return false
}

// The built-in Codex and Claude affinity templates pass client metadata to
// the same upstream header only. Session/turn metadata must never become a
// condition operand, body field or a source for arbitrary header copies.
func policyPassthroughHeader(name string) bool {
	switch normalizeHeaderContextKey(name) {
	case "originator", "session_id", "thread_id", "session-id", "thread-id", "x-client-request-id",
		"x-codex-beta-features", "x-codex-turn-state", "x-codex-turn-metadata", "x-codex-window-id",
		"x-codex-parent-thread-id", "x-openai-subagent", "x-openai-memgen-request",
		"x-responsesapi-include-timing-metrics", "x-openai-internal-codex-responses-lite",
		"x-stainless-arch", "x-stainless-os", "x-stainless-retry-count", "x-stainless-runtime",
		"x-stainless-runtime-version", "x-stainless-timeout", "x-app", "anthropic-dangerous-direct-browser-access":
		return true
	}
	return PolicyReadableHeaderV2(name) && dto.CanForwardStreamResponseHeader(name)
}

func validPolicyHeaderValue(value string) bool {
	return httpguts.ValidHeaderFieldValue(value) && !strings.Contains(value, "{api_key}") &&
		!strings.Contains(value, "{client_header:")
}

func validateChannelHeaderOperation(op ParamOperation) error {
	name := op.Path
	switch op.Mode {
	case "sync_fields":
		for _, spec := range []string{op.From, op.To} {
			target, err := parseSyncTarget(spec)
			if err != nil || target.kind != "json" || relayparam.HasJSONPathWildcard(target.key) {
				return fmt.Errorf("V2 sync_fields requires two concrete body paths")
			}
			if err := validatePolicyWritePath(target.key, true); err != nil {
				return err
			}
		}
		return nil
	case "pass_headers":
		names, err := parseHeaderPassThroughNames(op.Value)
		if err != nil {
			return err
		}
		for _, header := range names {
			if !policyPassthroughHeader(header) {
				return fmt.Errorf("header passthrough is not permitted")
			}
		}
		return nil
	case "copy_header", "move_header":
		source := op.From
		if source == "" {
			source = op.Path
		}
		if !PolicyReadableHeaderV2(source) {
			return fmt.Errorf("source header is not permitted")
		}
		if op.To != "" {
			name = op.To
		}
	case "set_header":
		value, _, err := resolveHeaderOverrideValue(make(map[string]any), op.Path, op.Value)
		if err != nil || !validPolicyHeaderValue(value) {
			return fmt.Errorf("invalid dynamic header value")
		}
	}
	key := normalizeHeaderContextKey(name)
	if !dto.CanForwardStreamResponseHeader(key) || isHeaderPassthroughRuleKeyForOverride(key) ||
		key == "host" || strings.Contains(key, "token") || strings.Contains(key, "key") || strings.Contains(key, "secret") {
		return fmt.Errorf("invalid dynamic header name")
	}
	return nil
}
