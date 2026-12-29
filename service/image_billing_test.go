package service

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/groupdiscount"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	hosttypes "github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestImageQuantityReserveKeepsMonthlyOriginalQuota(t *testing.T) {
	for _, expression := range []bool{false, true} {
		name := "legacy"
		if expression {
			name = "expression"
		}
		t.Run(name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			billing := &wssRecordingBillingSettler{}
			info := &relaycommon.RelayInfo{
				ChannelMeta:                &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeAli},
				Billing:                    billing,
				GroupModelDiscountSnapshot: &groupdiscount.Snapshot{},
				PriceData:                  hosttypes.PriceData{UsePrice: true, ModelPrice: 0.02, GroupRatioInfo: hosttypes.GroupRatioInfo{GroupRatio: 0.5}},
			}
			if expression {
				info.TieredBillingSnapshot = &billingexpr.BillingSnapshot{BillingMode: "tiered_expr", ExprString: "image_count * 20000", QuotaPerUnit: common.QuotaPerUnit, EstimatedImageCount: common.GetPointer(1)}
			}
			require.Nil(t, PrepareImageBillingForRequest(ctx, info, 4))
			assert.Equal(t, 40000, info.PriceData.OriginalQuotaToPreConsume)
			assert.Equal(t, 40000, info.PriceData.QuotaToPreConsume)
			assert.Equal(t, 40000, billing.GetPreConsumedQuota())
		})
	}
}

func TestMultiKeyImageReservationUsesOverriddenQuantityBeforeGroupDiscount(t *testing.T) {
	channel, wallets := managedPrefixPool(t)
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", channel.Id).Update("cost_discount", 0.5).Error)
	require.NoError(t, model.DB.Model(&wallets[0]).Updates(map[string]any{
		"balance_enabled": true, "balance_nano": 20_000_000, "discount_bps": 8000,
	}).Error)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	_, _, apiErr := AcquirePinnedMultiKey(c, channel, "prefix-model", "first")
	require.Nil(t, apiErr)
	defer ReleaseRequestMultiKey(c)
	info := &relaycommon.RelayInfo{
		Request: &dto.ImageRequest{}, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: channel.Id},
		Billing:   &wssRecordingBillingSettler{},
		PriceData: hosttypes.PriceData{UsePrice: true, ModelPrice: 0.02, GroupRatioInfo: hosttypes.GroupRatioInfo{GroupRatio: 0.1}},
	}
	require.Nil(t, PrepareImageBillingForRequest(c, info, 1))
	require.NoError(t, ReserveRelayMultiKey(c, info))
	lease, err := model.LoadMultiKeyLease(model.GetMultiKeyLease(c).ID)
	require.NoError(t, err)
	assert.Equal(t, int64(8_000_000), lease.ReservedNano)
	require.Nil(t, PrepareImageBillingForRequest(c, info, 4))
	require.ErrorIs(t, ReserveRelayMultiKey(c, info), model.ErrMultiKeyUnavailable)
}
