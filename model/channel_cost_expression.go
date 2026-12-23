package model

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/expr-lang/expr/ast"
)

const (
	CostTaskExpression  = "task_expr"
	CostRelayExpression = "tiered_expr"
)

type ChannelCostSchema struct {
	Mode     string                               `json:"mode"`
	Usage    map[string]jsplugin.UsageFieldSchema `json:"usage_schema,omitempty"`
	Examples []jsplugin.UsageExample              `json:"usage_examples,omitempty"`
}

// ChannelCostSchema resolves the provider on this channel, not the first
// provider serving the same public model elsewhere.
func (channel *Channel) ChannelCostSchema(name string) (ChannelCostSchema, error) {
	if !slices.Contains(normalizeChannelModels(channel), name) {
		return ChannelCostSchema{}, errors.New("unsupported channel model")
	}
	upstream, plugins, err := channel.costPlugins(name)
	if err != nil {
		return ChannelCostSchema{}, err
	}
	if len(plugins) == 0 {
		return ChannelCostSchema{Mode: CostRelayExpression}, nil
	}
	plugin := plugins[0]
	schema, examples := plugin.Meta.UsageForModels(upstream, name)
	// Some video vendors report tokens for the retail price and separately
	// report output duration. Expose the same seconds used for per-second cost.
	if _, hasSeconds := schema["seconds"]; !hasSeconds && schema["tokens"].Unit == "token" && len(schema["resolution"].Enum) > 0 && schema["image_count"].Unit == "" {
		schema = jsplugin.CloneUsageSchema(schema)
		schema["seconds"] = jsplugin.UsageFieldSchema{Type: "number", Unit: "second", Description: jsplugin.LocalizedText{"en": "Video generation unit price", "zh": "视频生成单价", "zh-TW": "影片生成單價"}}
		examples = nil
	}
	return ChannelCostSchema{Mode: CostTaskExpression, Usage: schema, Examples: examples}, nil
}

// A gateway channel may run several plugins depending on the request protocol.
// Resolve mapped names first, as in the channel editor.
func (channel *Channel) costPlugins(name string) (string, []*jsplugin.LoadedPlugin, error) {
	upstream, _, err := channel.ResolveUpstreamModelName(name)
	if err != nil {
		return "", nil, err
	}
	generation := jsplugin.DefaultRegistry.Generation()
	var settings dto.ChannelSettings
	if channel.Setting != nil && *channel.Setting != "" {
		if err := common.UnmarshalJsonStr(*channel.Setting, &settings); err != nil {
			return "", nil, errors.New("invalid channel settings")
		}
	}
	var plugins []*jsplugin.LoadedPlugin
	for _, candidate := range []string{upstream, name} {
		for _, provider := range generation.PluginsByModel(candidate) {
			if channel.Type == constant.ChannelTypeNewAPI || channel.Type == constant.ChannelTypeTaskPlugin {
				if !settings.BindsTaskPlugin(provider.Meta.Key) {
					continue
				}
			} else if !slices.Contains(provider.Meta.ChannelTypes, channel.Type) {
				continue
			}
			if !slices.Contains(plugins, provider) {
				plugins = append(plugins, provider)
			}
		}
		if upstream == name {
			break
		}
	}
	if len(plugins) == 0 && channel.Type == constant.ChannelTypeTaskPlugin {
		plugin, _ := generation.Get(settings.TaskPluginKey)
		if plugin == nil {
			return "", nil, errors.New("task plugin unavailable")
		}
		plugins = append(plugins, plugin)
	}
	return upstream, plugins, nil
}

func (channel *Channel) validateCostExpression(patch ChannelModelOverridePatch) error {
	expression := patch.CostExpression
	if len(expression) > 65535 {
		return errors.New("upstream cost expression is too long")
	}
	schema, err := channel.ChannelCostSchema(patch.Model)
	if err != nil {
		return err
	}
	if schema.Mode != patch.CostUnit {
		return errors.New("upstream cost expression does not match the channel model")
	}
	program, err := billingexpr.CompileFromCache(expression)
	if err != nil {
		return err
	}
	vars := billingexpr.UsedVars(expression)
	if schema.Mode == CostRelayExpression {
		if vars["u"] {
			return errors.New("task usage is unavailable for ordinary relay pricing")
		}
		return billing_setting.SmokeTestExpr(expression)
	}
	for _, name := range []string{"p", "c", "len", "cr", "cc", "cc1h", "cc12h", "img", "img_cr", "img_o", "ai", "ao", "image_count"} {
		if vars[name] {
			return fmt.Errorf("task expression must use u() for usage instead of %s", name)
		}
	}
	// Freeze only explicitly named usage facts and scalar request parameters.
	// Channel editors cannot request credentials or whole request bodies.
	if vars["header"] {
		return errors.New("upstream task cost cannot read request headers")
	}
	var invalid bool
	ast.Find(program.Node(), func(node ast.Node) bool {
		call, ok := node.(*ast.CallNode)
		if !ok {
			return false
		}
		fn, ok := call.Callee.(*ast.IdentifierNode)
		if !ok || (fn.Value != "param" && fn.Value != "u") {
			return false
		}
		if len(call.Arguments) != 1 {
			invalid = true
			return true
		}
		key, ok := call.Arguments[0].(*ast.StringNode)
		if !ok || strings.TrimSpace(key.Value) == "" {
			invalid = true
			return true
		}
		return false
	})
	if invalid {
		return errors.New("use literal usage and parameter names for upstream costs")
	}
	return billing_setting.SmokeTestTaskExpr(expression, schema.Usage)
}
