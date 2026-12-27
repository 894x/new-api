package relayparam

import (
	"bytes"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/kitutil"
)

// ValidatePolicyJSON rejects ambiguous V2 requests before comparing raw JSON
// fields with typed DTOs. A first-match lookup and a last-write decoder must
// never see different values for the same key. Only decode object keys, so
// large prompts and inline media are never materialized as additional strings.
func ValidatePolicyJSON(data []byte) error {
	_, err := InspectPolicyJSON(data, nil)
	return err
}

type policyJSONScope struct {
	seen        map[string]struct{}
	key         string
	array       bool
	index       int
	valueStart  int
	fields      map[string]reflect.Type
	child       reflect.Type
	capability  bool
	mediaInput  bool
	numericKeys bool
}

type policyJSONMode uint8

const (
	policyRequest policyJSONMode = iota
	policyConfig
	supportOnlyPolicyConfig
)

// ValidatePolicyRequestJSON follows only typed protocol fields. Go decoders
// accept case-insensitive names, whereas JSON paths are case-sensitive. Reject
// aliases that would let "Temperature" bypass a rule on "temperature". Leave
// arbitrary extension objects, tool schemas and metadata keys case-sensitive.
func ValidatePolicyRequestJSON(data []byte, request any) error {
	_, err := inspectPolicyJSON(data, nil, reflect.TypeOf(request), policyRequest)
	return err
}

// ValidatePolicyConfigJSON checks the V2 management wire format before a
// permissive decoder can drop unknown keys or turn null modifiers into zero
// values. V1 configuration decoding deliberately never calls it.
func ValidatePolicyConfigJSON(data []byte, target any) error {
	_, err := inspectPolicyJSON(data, nil, reflect.TypeOf(target), policyConfig)
	return err
}

// ValidateSupportOnlyPolicyConfigJSON also rejects explicit empty modifiers
// that would become indistinguishable from omitted fields after decoding.
func ValidateSupportOnlyPolicyConfigJSON(data []byte, target any) error {
	_, err := inspectPolicyJSON(data, nil, reflect.TypeOf(target), supportOnlyPolicyConfig)
	return err
}

// Only the fixed Go DTO types are cached. No client-supplied key is retained.
var policyJSONStructFields sync.Map

func policyJSONFields(t reflect.Type) map[string]reflect.Type {
	if fields, ok := policyJSONStructFields.Load(t); ok {
		return fields.(map[string]reflect.Type)
	}
	fields := make(map[string]reflect.Type)
	for _, field := range reflect.VisibleFields(t) {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if !field.IsExported() || name == "-" || field.Anonymous && name == "" {
			continue
		}
		if name == "" {
			name = field.Name
		}
		fields[name] = field.Type
	}
	policyJSONStructFields.Store(t, fields)
	return fields
}

func (scope *policyJSONScope) fieldType(key string, mode policyJSONMode, first byte) error {
	strict := mode != policyRequest
	if scope.fields != nil {
		scope.child = scope.fields[key]
		if scope.child == nil {
			if strict {
				return errors.New("unknown parameter policy field")
			}
			for canonical := range scope.fields {
				if strings.EqualFold(canonical, key) {
					return errors.New("request field must use the protocol's exact spelling")
				}
			}
		}
	}
	if !strict {
		return nil
	}
	if mode == supportOnlyPolicyConfig && scope.child == reflect.TypeFor[dto.ParameterCapability]() && first != '{' {
		return errors.New("parameter capability must be an object")
	}
	if scope.mediaInput && (key != "supported" || (first != 't' && first != 'f')) {
		return errors.New("image and video inputs only accept an explicit supported boolean")
	}
	if scope.numericKeys {
		id, err := strconv.Atoi(key)
		if err != nil || id <= 0 || strconv.Itoa(id) != key {
			return errors.New("invalid parameter policy map key")
		}
	}
	if first == 'n' && (scope.capability || scope.child == reflect.TypeFor[*dto.ParameterCapabilityConfig]()) {
		return errors.New("null parameter capability field")
	}
	if scope.capability && scope.fields != nil {
		switch key {
		case "on_violation", "transform", "accepted_formats", "url_to_base64", "base64_to_url":
			return errors.New("V2 capabilities cannot include rewrite fields")
		case "media":
			if mode == supportOnlyPolicyConfig {
				return errors.New("media delivery belongs to parameter overrides")
			}
		}
	}
	return nil
}

// InspectPolicyJSON also observes selected fields during validation. The
// predicate sees a decoded member name and the first byte of its value. Each
// result points into data; callers must keep the body immutable. Paths use
// quoted object keys and unquoted indexes so distinct fields never collide.
func InspectPolicyJSON(data []byte, selectField func(string, byte) bool) (map[string][]byte, error) {
	return inspectPolicyJSON(data, selectField, nil, policyRequest)
}

func inspectPolicyJSON(data []byte, selectField func(string, byte) bool, root reflect.Type, mode policyJSONMode) (map[string][]byte, error) {
	strict := mode != policyRequest
	data = bytes.TrimLeft(data, " \t\r\n")
	if len(data) == 0 || data[0] != '{' || !utf8.Valid(data) || !kitutil.Valid(data) {
		return nil, errors.New("expected a single valid JSON request object")
	}

	// The codec already checked delimiters, escapes, and trailing content.
	// Track the active object scopes independently, bounding both nesting
	// and retained state when validating requests with many array entries.
	const maxDepth = 128
	var fields map[string][]byte
	if selectField != nil {
		fields = make(map[string][]byte)
	}
	var scopes [maxDepth]policyJSONScope
	depth := 0
	for i := 0; i < len(data); i++ {
		switch data[i] {
		case '{', '[':
			if depth == maxDepth {
				return nil, errors.New("JSON request exceeds maximum nesting depth")
			}
			scope := &scopes[depth]
			scope.array = data[i] == '['
			if root != nil {
				t := root
				if depth > 0 {
					t = scopes[depth-1].child
					scope.capability = scopes[depth-1].capability
				}
				for t != nil && t.Kind() == reflect.Pointer {
					t = t.Elem()
				}
				if t != nil {
					switch t.Kind() {
					case reflect.Struct:
						scope.fields = policyJSONFields(t)
						scope.capability = scope.capability || t == reflect.TypeFor[dto.ParameterCapabilityConfig]()
						if strict && depth > 0 && t == reflect.TypeFor[dto.ParameterCapability]() {
							path := scopes[depth-1].key
							scope.mediaInput = path == dto.ParameterCapabilityImageInput || path == dto.ParameterCapabilityVideoInput ||
								(mode == supportOnlyPolicyConfig && dto.IsParameterMediaPath(path))
						}
					case reflect.Map:
						scope.child = t.Elem()
						scope.numericKeys = t.Key().Kind() == reflect.Int
					case reflect.Slice, reflect.Array:
						scope.child = t.Elem()
					}
				}
			}
			depth++
		case 'n':
			if strict && scopes[depth-1].capability {
				return nil, errors.New("null parameter capability field")
			}
		case ',', '}', ']':
			scope := &scopes[depth-1]
			if scope.valueStart > 0 {
				var path []byte
				for _, item := range scopes[:depth] {
					path = append(path, '[')
					if item.array {
						path = strconv.AppendInt(path, int64(item.index), 10)
					} else {
						path = strconv.AppendQuote(path, item.key)
					}
					path = append(path, ']')
				}
				fields[string(path)] = bytes.TrimSpace(data[scope.valueStart:i])
				scope.valueStart = 0
			}
			if data[i] == ',' {
				scope.index++
			} else {
				if scope.mediaInput && len(scope.seen) == 0 {
					return nil, errors.New("image and video inputs require an explicit supported boolean")
				}
				depth--
				scopes[depth] = policyJSONScope{}
			}
		case '"':
			start := i
			escaped := false
			for i++; data[i] != '"'; i++ {
				if data[i] == '\\' {
					escaped = true
					i++
				}
			}
			// Only a key string can be followed by a colon.
			rest := bytes.TrimLeft(data[i+1:], " \t\r\n")
			if len(rest) == 0 || rest[0] != ':' {
				continue
			}
			var key string
			if escaped {
				if err := kitutil.Unmarshal(data[start:i+1], &key); err != nil {
					return nil, errors.New("invalid JSON object key")
				}
			} else {
				key = string(data[start+1 : i])
			}
			scope := &scopes[depth-1]
			if scope.seen == nil {
				scope.seen = make(map[string]struct{})
			}
			if _, exists := scope.seen[key]; exists {
				return nil, errors.New("duplicate JSON object key")
			}
			scope.seen[key] = struct{}{}
			if selectField != nil || root != nil {
				scope.key = key
				value := bytes.TrimLeft(rest[1:], " \t\r\n")
				if root != nil {
					if err := scope.fieldType(key, mode, value[0]); err != nil {
						return nil, err
					}
				}
				if selectField != nil && selectField(key, value[0]) {
					scope.valueStart = len(data) - len(value)
				}
			}
		}
	}
	return fields, nil
}
