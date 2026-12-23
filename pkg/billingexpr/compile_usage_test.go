package billingexpr_test

import (
	"testing"

	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/stretchr/testify/assert"
)

func TestUsedUsageKeysExtractsLiteralCallsAndSkipsDynamicArguments(t *testing.T) {
	expression := `tier("base", u(" seconds ") * 0.4 + (u("clips") > 0 ? u("clips") * 0.1 : 0)) + (u(header("usage-key")) == nil ? 0 : 0)`

	keys := billingexpr.UsedUsageKeys(expression)

	assert.Equal(t, map[string]bool{"seconds": true, "clips": true}, keys)
}

func TestUsedUsageKeysReturnsNilForEmptyOrInvalidExpressions(t *testing.T) {
	assert.Nil(t, billingexpr.UsedUsageKeys(""))
	assert.Nil(t, billingexpr.UsedUsageKeys(`tier("broken",`))
}

func TestZeroPricedUsageKeysRequireEveryReferenceToBeNeutral(t *testing.T) {
	for _, tc := range []struct {
		name, expr string
		neutral    bool
	}{
		{"both sides", `u("ref") * 0 + 0.0 * u("ref") + u("count") * 2`, true},
		{"condition", `u("ref") > 0 ? u("ref") * 0 : 1`, false},
		{"computed rate", `u("ref") * (1 - 1)`, false},
		{"dynamic lookup", `u("ref") * 0 + u(header("key"))`, false},
		{"optimized branch", `true ? u("ref") * 0 : u("ref") * 2`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keys := billingexpr.ZeroPricedUsageKeys(tc.expr)
			assert.Equal(t, tc.neutral, keys["ref"])
			assert.NotContains(t, keys, "count")
			assert.True(t, billingexpr.UsedUsageKeys(tc.expr)["ref"])
		})
	}
}
