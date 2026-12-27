package relayparam

import (
	"testing"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func TestResolveJSONPathsLiteralObjectKeys(t *testing.T) {
	data := []byte(`{"items":{"a.b":{"value":1},"*":{"value":2},"a\\b":{"value":3},"a(b":{"value":4},"a\"b":{"value":5},"#":{"value":6},"|":{"value":7},"@this":{"value":8}}}`)
	paths, err := ResolveJSONPaths(data, "items.*.value", false)
	require.NoError(t, err)
	require.Len(t, paths, 8)
	for _, path := range paths {
		original := gjson.GetBytes(data, path)
		require.True(t, original.Exists(), path)
		changed, err := sjson.SetBytes(data, path, original.Int()+10)
		require.NoError(t, err)
		assert.Equal(t, original.Int()+10, gjson.GetBytes(changed, path).Int(), path)
		assert.Len(t, gjson.GetBytes(changed, "items").Map(), 8, "must not create accidental nested keys")
	}
}

func TestResolveJSONPathsMissingAndNegativeIndices(t *testing.T) {
	data := []byte(`{"groups":[[{"value":1},{}],[{"value":2}],[],"text"]}`)
	existing, err := ResolveJSONPaths(data, "groups.*.-1.value", false)
	require.NoError(t, err)
	assert.Equal(t, []string{"groups.1.0.value"}, existing)
	creatable, err := ResolveJSONPaths(data, "groups.*.-1.value", true)
	require.NoError(t, err)
	assert.Equal(t, []string{"groups.0.1.value", "groups.1.0.value"}, creatable)
}

func TestResolverKeepsMatchesSeparateAcrossSequentialRules(t *testing.T) {
	input := []byte(` {"items":[{"a":1},{"b":2},{"a":3}],"other":[{"b":4},{"a":5},{"b":6}]} `)
	resolver := NewJSONPathResolver(input)
	for _, tc := range []struct {
		path           string
		includeMissing bool
		want           []string
	}{
		{"items.*.a", false, []string{"items.0.a", "items.2.a"}},
		{"items.*.a", true, []string{"items.0.a", "items.1.a", "items.2.a"}},
		{"other.*.a", false, []string{"other.1.a"}},
		{"items.*.b", false, []string{"items.1.b"}},
		{"items.*.a", false, []string{"items.0.a", "items.2.a"}},
	} {
		got, err := resolver.Resolve(tc.path, tc.includeMissing)
		require.NoError(t, err)
		assert.Equal(t, tc.want, got)
	}
}

func TestCapabilityValueV2KeepsLegacyJSONInputs(t *testing.T) {
	required, zero := true, 0.0
	rule := dto.ParameterCapability{Required: &required, NonEmpty: &required}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"", false}, {"null", false}, {"false", true}, {"true", true}, {"0", true},
		{`" "`, false}, {`"value"`, true}, {"[]", false}, {"[0]", true}, {"{}", false}, {`{"v":false}`, true},
	} {
		assert.Equal(t, tc.want, CheckCapabilityValueV2(gjson.Parse(tc.input), rule), tc.input)
	}
	rule.Min = &zero
	assert.True(t, CheckCapabilityValueV2(gjson.Parse("0"), rule))
	assert.False(t, CheckCapabilityValueV2(gjson.Parse("-1"), rule))
	assert.False(t, CheckCapabilityValueV2(gjson.Parse(`"0"`), rule))
}
