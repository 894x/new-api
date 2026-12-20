package types

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"github.com/QuantumNous/new-api/relaykit/dto"
)

// ParameterCapabilityTemplate is a suggested exact-model rule. It never
// participates in routing until an administrator applies and saves it.
type ParameterCapabilityTemplate struct {
	Name          string                             `json:"name"`
	Model         string                             `json:"model"`
	Version       string                             `json:"version,omitempty"`
	Documentation string                             `json:"documentation,omitempty"`
	Parameters    map[string]dto.ParameterCapability `json:"parameters"`
}

func ValidateParameterCapabilityTemplates(templates []ParameterCapabilityTemplate) error {
	seen := make(map[[2]string]bool, len(templates))
	for i, template := range templates {
		if err := template.validate(); err != nil {
			return fmt.Errorf("template %d: %w", i, err)
		}
		key := [2]string{template.Model, template.Name}
		if seen[key] {
			return fmt.Errorf("duplicate template for %q and %q", template.Model, template.Name)
		}
		seen[key] = true
	}
	return nil
}

func (t ParameterCapabilityTemplate) validate() error {
	if strings.TrimSpace(t.Name) == "" || t.Model == "" || strings.TrimSpace(t.Model) != t.Model {
		return fmt.Errorf("template name and canonical model are required")
	}
	if t.Documentation != "" {
		u, err := url.Parse(t.Documentation)
		if err != nil || !strings.HasPrefix(t.Documentation, "https://") || u.Hostname() == "" || u.User != nil ||
			strings.Contains(t.Documentation, "\\") || strings.IndexFunc(t.Documentation, unicode.IsSpace) >= 0 {
			return fmt.Errorf("template documentation must be an absolute HTTPS URL without credentials")
		}
	}
	if len(t.Parameters) == 0 {
		return fmt.Errorf("template parameters must not be empty")
	}
	for path := range t.Parameters {
		if path == "__proto__" || path == "constructor" || path == "prototype" {
			return fmt.Errorf("reserved template parameter path %q", path)
		}
	}
	config := dto.ParameterCapabilityConfig{Defaults: t.Parameters}
	return config.Validate()
}
