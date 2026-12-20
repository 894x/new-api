package jsplugin

import (
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
)

func cloneTemplateValue[T any](p *T) *T {
	if p == nil {
		return nil
	}
	return new(*p)
}

// Check the JS objects before decoding. The normal channel decoder tolerates
// unknown fields, which would silently discard misspelled plugin constraints.
func decodeParameterCapabilityTemplates(value any) ([]types.ParameterCapabilityTemplate, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("expected an array")
	}
	for i, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("entry %d must be an object", i)
		}
		for key, field := range object {
			switch key {
			case "name", "model", "documentation", "version":
				if _, ok := field.(string); !ok {
					return nil, fmt.Errorf("entry %d field %q must be a string", i, key)
				}
				if key == "documentation" && field == "" {
					return nil, fmt.Errorf("entry %d documentation must not be empty", i)
				}
			case "parameters":
			default:
				return nil, fmt.Errorf("entry %d has unknown field %q", i, key)
			}
		}
		params, ok := object["parameters"].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("entry %d parameters must be an object", i)
		}
		for path, raw := range params {
			rule, ok := raw.(map[string]any)
			if !ok || len(rule) == 0 {
				return nil, fmt.Errorf("entry %d parameter %q must be a non-empty object", i, path)
			}
			for key, field := range rule {
				switch key {
				case "supported", "required", "non_empty", "min", "max", "participate_in_selection":
					if field == nil {
						return nil, fmt.Errorf("entry %d parameter %q field %q cannot be null", i, path, key)
					}
				case "allowed_values":
					values, err := strictStringSlice(rule, key)
					if err != nil || len(values) == 0 {
						return nil, fmt.Errorf("entry %d parameter %q requires a non-empty array of strings", i, path)
					}
				case "on_violation":
					if field == nil || field == "" {
						return nil, fmt.Errorf("entry %d parameter %q requires a violation action", i, path)
					}
				default:
					return nil, fmt.Errorf("entry %d parameter %q has unknown field %q", i, path, key)
				}
			}
		}
	}
	encoded, err := common.Marshal(items)
	if err != nil {
		return nil, err
	}
	var templates []types.ParameterCapabilityTemplate
	if err := common.Unmarshal(encoded, &templates); err != nil {
		return nil, err
	}
	return templates, nil
}
