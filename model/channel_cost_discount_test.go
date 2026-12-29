package model

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestChannelCostDiscountValidation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value *float64
		valid bool
	}{
		{"unknown", nil, true},
		{"free", common.GetPointer(0.0), true},
		{"discounted", common.GetPointer(0.003125), true},
		{"reference price", common.GetPointer(1.0), true},
		{"negative", common.GetPointer(-0.01), false},
		{"above one", common.GetPointer(1.01), false},
		{"nan", common.GetPointer(math.NaN()), false},
		{"infinite", common.GetPointer(math.Inf(1)), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateChannelCostDiscount(tc.value)
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestMultiKeyEstimatesUseProviderQuantitiesBeforeDiscount(t *testing.T) {
	tokens := billingexpr.TokenParams{P: 1200, CR: 300, C: 400}
	for _, tc := range []struct {
		name  string
		cost  consumeGrossProfit
		input billingexpr.RequestInput
		want  string
	}{
		{"cache hits", consumeGrossProfit{CostUnit: CostRelayExpression, Expression: `tier("text", p * 3 + cr * 0.5 + c * 6)`}, billingexpr.RequestInput{}, "0.00615"},
		{"per image", consumeGrossProfit{CostUnit: CostPerImage, UnitPrice: common.GetPointer(0.125), Expression: `u("image_count") * 0.125`}, billingexpr.RequestInput{ImageCount: common.GetPointer(3)}, "0.375"},
		{"unsupported image count", consumeGrossProfit{CostUnit: CostPerImage, UnitPrice: common.GetPointer(0.125), Expression: `u("image_count") * 0.125`}, billingexpr.RequestInput{ImageCount: common.GetPointer(129)}, ""},
		{"missing seconds", consumeGrossProfit{CostUnit: CostTaskExpression, Expression: `u("seconds") * 0.125`}, billingexpr.RequestInput{}, ""},
		{"negative duration", consumeGrossProfit{CostUnit: CostTaskExpression, Expression: `u("seconds") * 0.125`}, billingexpr.RequestInput{Usage: map[string]any{"seconds": -1.0}}, ""},
		{"explicitly zero", consumeGrossProfit{ChannelDiscount: common.GetPointer(0.0), QuotaPerUnit: 500000}, billingexpr.RequestInput{}, "0"},
		{"unknown", consumeGrossProfit{}, billingexpr.RequestInput{}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := TaskCostSnapshot{consumeGrossProfit: tc.cost}
			cost, err := snapshot.EstimateMultiKeyUSD(tokens, tc.input, decimal.NewFromInt(500000))
			if tc.want == "" {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, cost.String())
		})
	}
}

func TestMultiKeyTaskProfitUsesMeasuredOriginalQuotaForFreeGroup(t *testing.T) {
	task := Task{Status: TaskStatusSuccess}
	task.PrivateData.MultiKeyLeaseID = common.GetUUID()
	task.PrivateData.MultiKeyDiscountBPS = 7500
	task.PrivateData.MultiKeyOriginalQuota = common.GetPointer(200000)
	task.PrivateData.BillingContext = &TaskBillingContext{GroupRatio: 0, OriginalQuota: 500000}
	task.PrivateData.GrossProfit = &TaskCostSnapshot{consumeGrossProfit: consumeGrossProfit{
		ChannelDiscount: common.GetPointer(0.5), QuotaPerUnit: 500000,
	}}
	params := task.completedTaskCostParams()
	recordConsumeGrossProfit(params)
	assert.Equal(t, common.GetPointer("0.15"), params.Other.rootInfo["gross_profit"].(consumeGrossProfit).CostUSD)
	assert.Zero(t, task.Quota)
}

// The fork's pre-feature override schema. The public rc.47 release did not yet
// have this table; exercise both the released schema and the fork's upgrade.
type preCostDiscountOverride struct {
	ChannelId int    `gorm:"primaryKey;autoIncrement:false;index"`
	Model     string `gorm:"type:varchar(255);primaryKey;autoIncrement:false;index"`
	Priority  *int64 `gorm:"bigint"`
	Weight    *uint
	RPM       *int64 `gorm:"bigint"`
	TPM       *int64 `gorm:"bigint"`
}

func (preCostDiscountOverride) TableName() string { return "channel_model_overrides" }

type discountOnlyOverride struct {
	ChannelId    int    `gorm:"primaryKey;autoIncrement:false;index"`
	Model        string `gorm:"type:varchar(255);primaryKey;autoIncrement:false;index"`
	Priority     *int64 `gorm:"bigint"`
	Weight       *uint
	RPM          *int64 `gorm:"bigint"`
	TPM          *int64 `gorm:"bigint"`
	CostDiscount *float64
}

func (discountOnlyOverride) TableName() string { return "channel_model_overrides" }

func TestChannelCostDiscountDatabaseMatrix(t *testing.T) {
	source := pricingUsagePluginSource("1.0.0", `{
        seconds:{type:"number",unit:"second",description:"Video generation unit price"},
        resolution:{enum:["720p","1080p"],description:"Output video resolution"},
        generate_audio:{type:"boolean",description:"Whether audio is generated"}
    }`)
	_, err := jsplugin.DefaultRegistry.Register(source, jsplugin.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, jsplugin.DefaultRegistry.Unregister("pricing-usage-probe")) })
	for _, engine := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			var driver gorm.Dialector
			databaseType := common.DatabaseTypeSQLite
			switch engine {
			case "sqlite":
				driver = sqlite.Open(filepath.Join(t.TempDir(), "cost-discount.db"))
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN is not configured")
				}
				driver = mysql.Open(dsn)
				databaseType = common.DatabaseTypeMySQL
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN is not configured")
				}
				// Each layout recreates the same tables; do not reuse prepared plans
				// from a previous layout's different SELECT * result type.
				driver = postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true})
				databaseType = common.DatabaseTypePostgreSQL
			}
			db, err := gorm.Open(driver, &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			previousDB := DB
			previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
			DB = db
			common.SetDatabaseTypes(databaseType, previousLog)
			initCol()
			t.Cleanup(func() { DB = previousDB; common.SetDatabaseTypes(previousMain, previousLog); initCol() })
			var version string
			query := "select version()"
			if engine == "sqlite" {
				query = "select sqlite_version()"
			}
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Logf("%s version: %s", engine, version)

			t.Cleanup(func() {
				require.NoError(t, db.Migrator().DropTable(&Ability{}, &ChannelModelOverride{}, &Channel{}))
			})
			require.NoError(t, db.AutoMigrate(&Option{}))
			for _, layout := range []string{"fresh", "released-rc47", "fork-before-discount", "discount-only"} {
				t.Run(layout, func(t *testing.T) {
					require.NoError(t, db.Migrator().DropTable(&Ability{}, &ChannelModelOverride{}, &Channel{}))
					if layout != "fresh" {
						require.NoError(t, db.AutoMigrate(&releasedCostDiscountChannel{}))
						require.NoError(t, db.Create(&releasedCostDiscountChannel{Type: 1, Key: "fixture", Name: "Existing channel", Status: common.ChannelStatusEnabled, Models: "model-a,model-b", Group: "default", Priority: common.GetPointer(int64(10))}).Error)
						if layout == "discount-only" {
							require.NoError(t, db.AutoMigrate(&discountOnlyOverride{}))
							require.NoError(t, db.Create(&discountOnlyOverride{ChannelId: 1, Model: "model-a", CostDiscount: common.GetPointer(0.4)}).Error)
						}
						if layout == "fork-before-discount" {
							require.NoError(t, db.AutoMigrate(&preCostDiscountOverride{}))
							require.NoError(t, db.Create(&preCostDiscountOverride{ChannelId: 1, Model: "model-a", Priority: common.GetPointer(int64(20))}).Error)
						}
					}
					// Reproduce the released layout with a saved supplier rate and
					// a disabled channel. It must keep its cost when enabled later.
					const legacyRule = `u("resolution") == "1080p" ? tier("hd", u("seconds") * 0.21) : tier("base", u("seconds") * 0)`
					legacyChannel := releasedCostDiscountChannel{
						Type: constant.ChannelTypeTaskPlugin, Name: "Retired pricing", Key: "fixture",
						Status: common.ChannelStatusManuallyDisabled, Models: "pricing-usage-model",
						Setting: common.GetPointer(`{"task_plugin_key":"pricing-usage-probe"}`),
					}
					if layout == "released-rc47" {
						require.NoError(t, db.Create(&legacyChannel).Error)
						rates, err := common.Marshal(map[string]string{"pricing-usage-probe::pricing-usage-model": legacyRule})
						require.NoError(t, err)
						require.NoError(t, db.Create(&Option{Key: billing_setting.PluginBillingExprOption, Value: string(rates)}).Error)
						t.Cleanup(func() {
							require.NoError(t, db.Where(commonKeyCol+" IN ?", []string{billing_setting.PluginBillingExprOption, channelCostsMigratedKey}).Delete(&Option{}).Error)
						})
					}
					loads := 0
					for range 2 {
						require.NoError(t, db.AutoMigrate(&Channel{}, &ChannelModelOverride{}, &Ability{}))
						require.NoError(t, MigrateLegacyPluginCosts(func() error {
							loads++
							return nil
						}))
					}
					if layout == "released-rc47" {
						assert.Equal(t, 1, loads)
						migrated, err := ListChannelModelRoutings(legacyChannel.Id)
						require.NoError(t, err)
						require.Len(t, migrated, 1)
						assert.Equal(t, CostTaskExpression, migrated[0].CostUnit)
						assert.Equal(t, legacyRule, migrated[0].CostExpression)
						assert.Equal(t, legacyChannel.Status, migrated[0].ChannelStatus)
					} else {
						assert.Zero(t, loads)
					}
					var channel Channel
					if layout == "fresh" {
						channel = Channel{Type: 1, Key: "fixture", Name: "Existing channel", Status: common.ChannelStatusEnabled, Models: "model-a,model-b", Group: "default", Priority: common.GetPointer(int64(10))}
						require.NoError(t, db.Create(&channel).Error)
					} else {
						require.NoError(t, db.First(&channel, 1).Error)
						assert.Equal(t, "Existing channel", channel.Name)
						assert.Equal(t, "fixture", channel.Key)
						assert.True(t, db.Migrator().HasIndex(&Channel{}, "idx_channels_name"))
					}
					require.NoError(t, channel.UpdateAbilities(nil))
					routes, err := ListChannelModelRoutings(channel.Id)
					require.NoError(t, err)
					require.Len(t, routes, 2)
					if layout == "discount-only" {
						assert.Equal(t, common.GetPointer(0.4), routes[0].EffectiveCostDiscount)
						assert.Nil(t, routes[0].CostPrice)
						assert.True(t, db.Migrator().HasIndex(&ChannelModelOverride{}, "idx_channel_model_overrides_model"))
					} else {
						assert.Nil(t, routes[0].EffectiveCostDiscount)
						assert.Equal(t, "unknown", routes[0].CostDiscountSource)
					}
					if layout == "fork-before-discount" {
						assert.EqualValues(t, 20, routes[0].EffectivePriority)
					}

					channel.CostDiscount = common.GetPointer(0.3)
					require.NoError(t, channel.Update("cost_discount"))
					patch := ChannelModelOverridePatch{ChannelId: channel.Id, Model: "model-a", CostDiscount: common.GetPointer(0.0)}
					require.NoError(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{patch}))
					var previousClient ChannelModelOverridePatch
					require.NoError(t, common.UnmarshalJsonStr(fmt.Sprintf(`{"channel_id":%d,"model":"model-a","priority_override":15}`, channel.Id), &previousClient))
					require.NoError(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{previousClient}))
					routes, err = ListChannelModelRoutings(channel.Id)
					require.NoError(t, err)
					require.NotNil(t, routes[0].EffectiveCostDiscount)
					assert.Equal(t, 0.0, *routes[0].EffectiveCostDiscount)
					assert.Equal(t, "model", routes[0].CostDiscountSource)
					require.NotNil(t, routes[1].EffectiveCostDiscount)
					assert.Equal(t, 0.3, *routes[1].EffectiveCostDiscount)
					assert.Equal(t, "channel", routes[1].CostDiscountSource)
					matrix, err := ListChannelModelMatrix(ChannelModelMatrixFilter{ModelPageSize: 20, ChannelPageSize: 20})
					require.NoError(t, err)
					require.Len(t, matrix.Cells, 2)
					assert.Equal(t, routes[1].EffectiveCostDiscount, matrix.Cells[1].EffectiveCostDiscount)

					duplicate := ChannelModelOverride{ChannelId: channel.Id, Model: "model-a"}
					require.Error(t, db.Create(&duplicate).Error, "composite uniqueness survives migration")
					require.Error(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{
						{ChannelId: channel.Id, Model: "model-b", CostDiscount: common.GetPointer(0.1)},
						{ChannelId: channel.Id, Model: "model-a", CostDiscount: common.GetPointer(1.1)},
					}))
					unchanged, err := ListChannelModelRoutings(channel.Id)
					require.NoError(t, err)
					assert.Equal(t, routes, unchanged, "invalid batches are atomic")

					clone, err := CloneChannelWithModelOverrides(channel.Id, " copy", false)
					require.NoError(t, err)
					cloned, err := ListChannelModelRoutings(clone.Id)
					require.NoError(t, err)
					assert.Equal(t, routes[0].EffectiveCostDiscount, cloned[0].EffectiveCostDiscount)
					assert.Equal(t, routes[1].EffectiveCostDiscount, cloned[1].EffectiveCostDiscount)

					var reset ChannelModelOverridePatch
					require.NoError(t, common.UnmarshalJsonStr(fmt.Sprintf(`{"channel_id":%d,"model":"model-a","cost_discount_override":null}`, channel.Id), &reset))
					require.NoError(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{reset}))
					routes, err = ListChannelModelRoutings(channel.Id)
					require.NoError(t, err)
					assert.Equal(t, common.GetPointer(0.3), routes[0].EffectiveCostDiscount)
					assert.Equal(t, "channel", routes[0].CostDiscountSource)
					var remaining int64
					require.NoError(t, db.Model(&ChannelModelOverride{}).Where("channel_id = ?", channel.Id).Count(&remaining).Error)
					assert.Zero(t, remaining, "clearing the last override prunes the row")

					t.Run("unit price overrides and settled profit", func(t *testing.T) {
						testUpstreamCost(t, db, channel.Id)
					})
					sparseUpdate := Channel{Id: channel.Id, Name: "Renamed"}
					require.NoError(t, sparseUpdate.Update())
					assert.Equal(t, common.GetPointer(0.3), sparseUpdate.CostDiscount, "omitted defaults are preserved")
					sparseUpdate.CostDiscount = common.GetPointer(0.0)
					require.NoError(t, sparseUpdate.Update("cost_discount"))
					assert.Equal(t, common.GetPointer(0.0), sparseUpdate.CostDiscount)
					sparseUpdate.CostDiscount = nil
					require.NoError(t, sparseUpdate.Update("cost_discount"))
					routes, err = ListChannelModelRoutings(channel.Id)
					require.NoError(t, err)
					assert.Nil(t, routes[0].EffectiveCostDiscount)
					assert.Equal(t, "unknown", routes[0].CostDiscountSource)
				})
			}
		})
	}
}

// Channel schema verified against the latest public release v1.0.0-rc.47.
type releasedCostDiscountChannel struct {
	Id                 int     `json:"id"`
	Type               int     `json:"type" gorm:"default:0"`
	Key                string  `json:"key" gorm:"not null"`
	OpenAIOrganization *string `json:"openai_organization"`
	TestModel          *string `json:"test_model"`
	Status             int     `json:"status" gorm:"default:1"`
	Name               string  `json:"name" gorm:"index"`
	Weight             *uint   `json:"weight" gorm:"default:0"`
	CreatedTime        int64   `json:"created_time" gorm:"bigint"`
	TestTime           int64   `json:"test_time" gorm:"bigint"`
	ResponseTime       int     `json:"response_time"` // in milliseconds
	BaseURL            *string `json:"base_url" gorm:"column:base_url;default:''"`
	Other              string  `json:"other"`
	Balance            float64 `json:"balance"` // in USD
	BalanceUpdatedTime int64   `json:"balance_updated_time" gorm:"bigint"`
	Models             string  `json:"models"`
	Group              string  `json:"group" gorm:"type:varchar(64);default:'default'"`
	UsedQuota          int64   `json:"used_quota" gorm:"bigint;default:0"`
	ModelMapping       *string `json:"model_mapping" gorm:"type:text"`
	//MaxInputTokens     *int    `json:"max_input_tokens" gorm:"default:0"`
	StatusCodeMapping *string `json:"status_code_mapping" gorm:"type:varchar(1024);default:''"`
	Priority          *int64  `json:"priority" gorm:"bigint;default:0"`
	AutoBan           *int    `json:"auto_ban" gorm:"default:1"`
	OtherInfo         string  `json:"other_info"`
	Tag               *string `json:"tag" gorm:"index"`
	Setting           *string `json:"setting" gorm:"type:text"` // 渠道额外设置
	ParamOverride     *string `json:"param_override" gorm:"type:text"`
	HeaderOverride    *string `json:"header_override" gorm:"type:text"`
	Remark            *string `json:"remark" gorm:"type:varchar(255)" validate:"max=255"`
	// add after v0.8.5
	ChannelInfo ChannelInfo `json:"channel_info" gorm:"type:json"`

	OtherSettings string `json:"settings" gorm:"column:settings"` // 其他设置，存储azure版本等不需要检索的信息，详见dto.ChannelOtherSettings

	// cache info
	Keys []string `json:"-" gorm:"-"`
}

func (releasedCostDiscountChannel) TableName() string { return "channels" }

func testUpstreamCost(t *testing.T, db *gorm.DB, channelID int) {
	t.Helper()
	ctx := context.Background()
	oldEnabled, oldUnit := common.LogConsumeEnabled, common.QuotaPerUnit
	common.LogConsumeEnabled, common.QuotaPerUnit = true, 500000
	t.Cleanup(func() { common.LogConsumeEnabled, common.QuotaPerUnit = oldEnabled, oldUnit })
	require.NoError(t, MigrateGrossProfit(db))
	t.Cleanup(func() {
		require.NoError(t, db.Migrator().DropTable(&GrossProfitBucket{}, &GrossProfitEvent{}, &GrossProfitRollupState{}))
	})
	require.NoError(t, db.Model(&Channel{}).Where("id = ?", channelID).Update("invoice_vat_rate", 0.06).Error)
	t.Run("multi-key provider cost", func(t *testing.T) {
		testMultiKeyProviderCost(t, db, channelID)
	})
	t.Run("provider cost is private and frozen separately from customer quota", func(t *testing.T) {
		provider := Channel{Name: "cost-provider", Models: "public", Key: "test"}
		require.NoError(t, db.Create(&provider).Error)
		task := Task{ChannelId: provider.Id, Status: TaskStatusSuccess, Quota: 1234}
		require.NoError(t, db.Create(&ChannelModelOverride{
			ChannelId: provider.Id, Model: "public", CostUnit: CostTaskExpression, CostExpression: `u("seconds") * 0.15`,
		}).Error)
		frozen := CaptureTaskCost(provider.Id, "public")
		require.NotNil(t, frozen)
		frozen.Request = &billingexpr.RequestInput{}
		frozen.SetUsage(map[string]any{"seconds": float64(5)})
		task.PrivateData.GrossProfit = frozen
		require.NoError(t, db.Where("channel_id = ?", provider.Id).Delete(&ChannelModelOverride{}).Error)
		assert.Empty(t, CaptureTaskCost(provider.Id, "public").Expression)
		task.CaptureCostQuantity(map[string]any{"seconds": float64(8)})
		other := NewLogOther()
		recordConsumeGrossProfit(RecordConsumeLogParams{Task: &task, Quota: task.Quota, Other: other})
		assert.Equal(t, common.GetPointer("1.2"), other.rootInfo["gross_profit"].(consumeGrossProfit).CostUSD)
		assert.NotContains(t, formatLogOtherJSON(other.JSONString(), logOtherVisibilityUser), "cost_expr")
		assert.Equal(t, 1234, task.Quota)
	})
	patch := ChannelModelOverridePatch{ChannelId: channelID, Model: "model-a", CostUnit: CostPerSecond, CostPrice: common.GetPointer(0.15)}
	for _, invalid := range []ChannelModelOverridePatch{
		{CostUnit: CostPerSecond}, {CostUnit: "bad", CostPrice: common.GetPointer(1.0)},
		{CostUnit: CostPerImage, CostPrice: common.GetPointer(-1.0)},
		{CostUnit: CostPerImage, CostPrice: common.GetPointer(math.Inf(1))},
		{CostUnit: CostPerRequest, CostPrice: common.GetPointer(0.1), CostDiscount: common.GetPointer(0.3)},
	} {
		invalid.ChannelId, invalid.Model = channelID, "model-a"
		require.Error(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{invalid}))
	}
	require.NoError(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{patch}))
	var legacy ChannelModelOverridePatch
	require.NoError(t, common.UnmarshalJsonStr(fmt.Sprintf(`{"channel_id":%d,"model":"model-a","priority_override":8,"cost_discount_override":null}`, channelID), &legacy))
	require.NoError(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{legacy}))
	routes, err := ListChannelModelRoutings(channelID)
	require.NoError(t, err)
	require.Len(t, routes, 2)
	assert.Nil(t, routes[0].EffectiveCostDiscount)
	assert.Equal(t, CostPerSecond, routes[0].CostUnit)
	assert.Equal(t, common.GetPointer(0.15), routes[0].CostPrice)
	at := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC).Unix()
	task := Task{ID: 42, Status: TaskStatusSubmitted, ChannelId: channelID, Quota: 1000000, FinishTime: at}
	task.PrivateData.BillingContext = &TaskBillingContext{OriginModelName: "model-a", ChargeState: TaskChargeStateCharged, OtherRatios: map[string]float64{"seconds": 10}, GroupRatio: 0.5}
	task.FreezeTaskGrossProfit(nil)
	submission := NewLogOther()
	recordConsumeGrossProfit(RecordConsumeLogParams{Task: &task, Quota: task.Quota, Other: submission})
	keys, err := QueueGrossProfitLogs(ctx, []Log{{Type: LogTypeConsume, CreatedAt: at, ChannelId: channelID, Quota: task.Quota, Other: submission.JSONString()}})
	require.NoError(t, err)
	assert.Empty(t, keys)
	encoded, err := task.PrivateData.Value()
	require.NoError(t, err)
	task.PrivateData = TaskPrivateData{}
	require.NoError(t, task.PrivateData.Scan(encoded))
	require.NotNil(t, task.PrivateData.GrossProfit)
	patch.CostUnit, patch.CostPrice = CostPerRequest, common.GetPointer(1.25)
	require.NoError(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{patch}))
	task.Status, task.Quota = TaskStatusSuccess, 530000
	task.PrivateData.Usage = &types.TaskUsage{Kind: types.TaskUsageKindVideoDuration, Unit: types.TaskUsageUnitSecond, Input: 2, Output: 4, Total: 6}
	task.CaptureCostQuantity(nil)
	// A lost completion event is recoverable from the submission log plus
	// the durable terminal state, even after the channel price has changed.
	if !db.Migrator().HasTable(&Task{}) {
		require.NoError(t, db.AutoMigrate(&Task{}))
		t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(&Task{})) })
	}
	require.NoError(t, db.Create(&task).Error)
	t.Cleanup(func() { require.NoError(t, db.Delete(&Task{}, task.ID).Error) })
	require.NoError(t, reconcileTaskGrossProfit(ctx, []Log{{Other: submission.JSONString()}}, time.Unix(at+3600, 0)))
	recovered, err := GetGrossProfitReport(ctx, "2026-11-12", "2026-11-13", "UTC")
	require.NoError(t, err)
	assert.EqualValues(t, 1, recovered.Summary.KnownRequests)
	for range 2 {
		require.NoError(t, task.RecordCompletedTaskProfit(ctx))
	}
	task.PrivateData.GrossProfit = CaptureTaskCost(channelID, "model-a")
	task.Status = TaskStatusFailure
	require.NoError(t, task.RecordCompletedTaskProfit(ctx))
	report, err := GetGrossProfitReport(ctx, "2026-11-12", "2026-11-13", "UTC")
	require.NoError(t, err)
	assert.EqualValues(t, 1, report.Summary.KnownRequests)
	assert.Zero(t, report.Summary.UnknownRequests)
	assert.InDelta(t, 1.06, report.Summary.KnownRevenueUSD, 1e-12)
	assert.InDelta(t, 0.60, report.Summary.CostUSD, 1e-12)
	assert.InDelta(t, 1-0.6/1.06, report.Summary.ProfitUSD, 1e-12)
	for _, tc := range []struct {
		unit  string
		price float64
		count int
		want  string
	}{
		{CostPerRequest, 1.25, 3, "1.25"}, {CostPerRequest, 2, 0, "2"}, {CostPerImage, 0.025, 4, "0.1"}, {CostPerImage, 0, 0, "0"},
		{CostPerImage, 0.1, 0, ""}, {CostPerImage, 0.1, 999, ""}, {CostPerSecond, 0.1, 4, ""},
	} {
		patch.CostUnit, patch.CostPrice = tc.unit, &tc.price
		require.NoError(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{patch}))
		other := NewLogOther()
		recordConsumeGrossProfit(RecordConsumeLogParams{ChannelId: channelID, ModelName: "model-a", Other: other, ImageCount: tc.count})
		snapshot := other.rootInfo["gross_profit"].(consumeGrossProfit)
		assert.Nil(t, snapshot.ChannelDiscount)
		if tc.want == "" {
			assert.Equal(t, "cost_quantity_missing", snapshot.Reason)
			assert.Nil(t, snapshot.CostUSD)
		} else {
			assert.Equal(t, common.GetPointer(tc.want), snapshot.CostUSD)
		}
	}
	patch.CostUnit, patch.CostPrice = CostPerImage, common.GetPointer(0.25)
	require.NoError(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{patch}))
	task.Status = TaskStatusSuccess
	task.PrivateData.GrossProfit = CaptureTaskCost(channelID, "model-a")
	task.FreezeTaskGrossProfit(&relaycommon.TaskInfo{Status: TaskStatusSuccess, UsageFacts: map[string]any{"image_count": float64(3)}})
	other := NewLogOther()
	recordConsumeGrossProfit(RecordConsumeLogParams{Task: &task, Quota: task.Quota, Other: other})
	assert.Equal(t, common.GetPointer("0.75"), other.rootInfo["gross_profit"].(consumeGrossProfit).CostUSD)
	patch.CostUnit, patch.CostPrice, patch.CostExpression = CostRelayExpression, nil, `tier("image", fixed(0.125)) * image_count`
	require.NoError(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{patch}))
	relayLog := NewLogOther()
	recordConsumeGrossProfit(RecordConsumeLogParams{ChannelId: channelID, ModelName: "model-a", Other: relayLog, CostInput: func(_ map[string]bool) (billingexpr.TokenParams, billingexpr.RequestInput, error) {
		return billingexpr.TokenParams{}, billingexpr.RequestInput{ImageCount: common.GetPointer(3)}, nil
	}})
	assert.Equal(t, common.GetPointer("0.375"), relayLog.rootInfo["gross_profit"].(consumeGrossProfit).CostUSD)
	patch.CostExpression = `tier("tokens",p * 2 + c * 8 + cr * 0.5)`
	require.NoError(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{patch}))
	tokens := NewLogOther()
	recordConsumeGrossProfit(RecordConsumeLogParams{ChannelId: channelID, ModelName: "model-a", Other: tokens, CostInput: func(vars map[string]bool) (billingexpr.TokenParams, billingexpr.RequestInput, error) {
		require.True(t, vars["cr"])
		return billingexpr.TokenParams{P: 1000, C: 500, CR: 200}, billingexpr.RequestInput{}, nil
	}})
	assert.Equal(t, common.GetPointer("0.0061"), tokens.rootInfo["gross_profit"].(consumeGrossProfit).CostUSD)

	require.NoError(t, db.Model(&Channel{}).Where("id = ?", channelID).Updates(map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "setting": `{"task_plugin_key":"pricing-usage-probe"}`,
		"model_mapping": `{"model-a":"pricing-usage-model"}`,
	}).Error)
	patch.CostUnit = CostTaskExpression
	for _, invalid := range []string{"", `tier("x",p * 3)`, `tier("x", u("duration") * 2)`, `tier("x",u("seconds") * -1)`, `tier("x",fixed(1))`, `tier("x",u(param("field")))`, `tier("x",1`} {
		patch.CostExpression = invalid
		require.Error(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{patch}), invalid)
	}
	patch.CostExpression = `u("resolution") == "1080p" && u("generate_audio") == true ? tier("hd-audio",u("seconds") * 0.3) : tier("base",u("seconds") * 0.1)`
	require.NoError(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{patch}))
	require.NoError(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{legacy}))
	matrix, err := ListChannelModelMatrix(ChannelModelMatrixFilter{ChannelPageSize: 20, ModelPageSize: 20})
	require.NoError(t, err)
	require.NotEmpty(t, matrix.Cells)
	assert.Equal(t, patch.CostExpression, matrix.Cells[0].CostExpression)
	assert.Nil(t, matrix.Cells[0].EffectiveCostDiscount)
	missing := Task{Status: TaskStatusSuccess, ChannelId: channelID}
	missing.PrivateData.GrossProfit = CaptureTaskCost(channelID, "model-a")
	missing.PrivateData.GrossProfit.Request = &billingexpr.RequestInput{}
	missing.PrivateData.GrossProfit.SetUsage(map[string]any{"seconds": float64(3), "resolution": "720p"})
	incomplete := NewLogOther()
	recordConsumeGrossProfit(RecordConsumeLogParams{Task: &missing, Other: incomplete})
	assert.Equal(t, "cost_quantity_missing", incomplete.rootInfo["gross_profit"].(consumeGrossProfit).Reason)
	for _, tc := range []struct {
		resolution string
		audio      bool
		cost       string
	}{
		{"1080p", true, "1.5"}, {"1080p", false, "0.5"}, {"720p", true, "0.5"},
	} {
		job := Task{Status: TaskStatusSuccess, ChannelId: channelID, Quota: 100}
		job.PrivateData.BillingContext = &TaskBillingContext{OriginModelName: "model-a", ChargeState: TaskChargeStateCharged}
		frozen := CaptureTaskCost(channelID, "model-a")
		frozen.Request = &billingexpr.RequestInput{}
		frozen.SetUsage(map[string]any{"resolution": tc.resolution, "generate_audio": tc.audio, "seconds": float64(10), "ignored": "not stored"})
		job.PrivateData.GrossProfit = frozen
		encoded, err := job.PrivateData.Value()
		require.NoError(t, err)
		job.PrivateData = TaskPrivateData{}
		require.NoError(t, job.PrivateData.Scan(encoded))
		job.CaptureCostQuantity(map[string]any{"seconds": float64(5)})
		log := NewLogOther()
		recordConsumeGrossProfit(RecordConsumeLogParams{Task: &job, Quota: job.Quota, Other: log})
		assert.Equal(t, common.GetPointer(tc.cost), log.rootInfo["gross_profit"].(consumeGrossProfit).CostUSD)
		assert.Equal(t, 100, job.Quota)
		assert.NotContains(t, log.public, "gross_profit")
	}
	// The inline editor stores a per-request tier without a usage multiplier.
	// An explicit zero must not fall back to the base cost or a channel discount.
	patch.CostExpression = `u("generate_audio") == false && u("resolution") == "720p" ? tier("false·720p", 0) : tier("base", 0.12)`
	patch.PreserveRouting = true
	require.NoError(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{patch}))
	for _, tc := range []struct {
		audio bool
		want  string
	}{{false, "0"}, {true, "0.12"}} {
		job := Task{Status: TaskStatusSuccess, ChannelId: channelID, Quota: 100}
		cost := CaptureTaskCost(channelID, "model-a")
		require.NotNil(t, cost)
		cost.Request = &billingexpr.RequestInput{}
		cost.SetUsage(map[string]any{"resolution": "720p", "generate_audio": tc.audio, "seconds": float64(5)})
		job.PrivateData.GrossProfit = cost
		other := NewLogOther()
		recordConsumeGrossProfit(RecordConsumeLogParams{Task: &job, Quota: job.Quota, Other: other})
		assert.Equal(t, common.GetPointer(tc.want), other.rootInfo["gross_profit"].(consumeGrossProfit).CostUSD)
		assert.Equal(t, 100, job.Quota)
	}
	var reset ChannelModelOverridePatch
	require.NoError(t, common.UnmarshalJsonStr(fmt.Sprintf(`{"channel_id":%d,"model":"model-a","cost_unit_override":null,"cost_price_override":null,"cost_discount_override":null}`, channelID), &reset))
	require.NoError(t, PatchChannelModelOverrides([]ChannelModelOverridePatch{reset}))
	routes, err = ListChannelModelRoutings(channelID)
	require.NoError(t, err)
	assert.Equal(t, common.GetPointer(0.3), routes[0].EffectiveCostDiscount)
}

func testMultiKeyProviderCost(t *testing.T, db *gorm.DB, channelID int) {
	t.Helper()
	require.NoError(t, db.AutoMigrate(&MultiKeyWallet{}, &MultiKeyLease{}, &MultiKeyLedgerEntry{}))
	t.Cleanup(func() {
		require.NoError(t, db.Migrator().DropTable(&MultiKeyLedgerEntry{}, &MultiKeyLease{}, &MultiKeyWallet{}))
	})
	wallet := MultiKeyWallet{
		ChannelID: channelID, KeyID: common.GetUUID(), Fingerprint: MultiKeyFingerprint("private-provider-key"),
		BalanceEnabled: true, BalanceNano: 2_000_000_000, DiscountBPS: 8000, Remark: "provider-1",
	}
	require.NoError(t, db.Create(&wallet).Error)
	previous := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() { common.LogConsumeEnabled = previous })
	// Even a zero customer charge in a free group must pay the channel's
	// configured 30% of the original $1 price, then the key's 80% factor.
	frozen := CaptureMultiKeyCost(channelID, "model-a")
	require.NotNil(t, frozen)
	estimate, err := frozen.EstimateMultiKeyUSD(billingexpr.TokenParams{}, billingexpr.RequestInput{}, decimal.NewFromInt(500000))
	require.NoError(t, err)
	assert.Equal(t, "0.3", estimate.String())
	lease, err := AcquireMultiKeyLease(&wallet)
	require.NoError(t, err)
	require.NoError(t, ReserveMultiKeyLease(lease, estimate))
	c := &gin.Context{}
	SetMultiKeyLease(c, lease)
	SetMultiKeyCost(c, frozen)
	c.Set("multi_key_route", "prefix")
	params := RecordConsumeLogParams{ChannelId: channelID, OriginalQuota: common.GetPointer(500000), Other: NewLogOther()}
	for range 2 {
		RecordConsumeLog(c, 1, params)
	}
	require.NoError(t, db.First(&wallet, wallet.ID).Error)
	assert.EqualValues(t, 1_760_000_000, wallet.BalanceNano)
	assert.EqualValues(t, 240_000_000, wallet.UsedNano)
	assert.Equal(t, common.GetPointer("0.24"), params.Other.rootInfo["gross_profit"].(consumeGrossProfit).CostUSD)
	visible := formatLogOtherJSON(params.Other.JSONString(), logOtherVisibilityUser)
	assert.NotContains(t, visible, "multi_key")
	assert.NotContains(t, visible, "provider-1")
	admin := formatLogOtherJSON(params.Other.JSONString(), logOtherVisibilityAdmin)
	assert.Contains(t, admin, "provider-1")
	assert.Contains(t, admin, "prefix")
	assert.NotContains(t, admin, "private-provider-key")
	assert.NotContains(t, admin, "gross_profit")

	lease, err = AcquireMultiKeyLease(&wallet)
	require.NoError(t, err)
	task := Task{ChannelId: channelID, Status: TaskStatusSuccess}
	task.PrivateData.MultiKeyLeaseID = lease.ID
	task.PrivateData.MultiKeyDiscountBPS = lease.DiscountBPS
	task.PrivateData.BillingContext = &TaskBillingContext{ChargeState: TaskChargeStateCharged}
	task.PrivateData.GrossProfit = &TaskCostSnapshot{
		consumeGrossProfit: consumeGrossProfit{CostUnit: CostTaskExpression, Expression: `tier("seconds", u("seconds") * 0.125)`, QuotaPerUnit: 500000},
		Request:            &billingexpr.RequestInput{},
	}
	task.PrivateData.GrossProfit.SetUsage(map[string]any{"seconds": 8.0})
	task.CaptureCostQuantity(map[string]any{"seconds": 3.0})
	for range 2 {
		require.NoError(t, SettleMultiKeyTask(&task))
	}
	require.NoError(t, db.First(&wallet, wallet.ID).Error)
	assert.EqualValues(t, 1_460_000_000, wallet.BalanceNano)
	taskParams := task.completedTaskCostParams()
	recordConsumeGrossProfit(taskParams)
	assert.Equal(t, common.GetPointer("0.3"), taskParams.Other.rootInfo["gross_profit"].(consumeGrossProfit).CostUSD)
	common.LogConsumeEnabled = true
	AppendTaskMultiKeyInfo(&task, taskParams.Other)
	assert.Equal(t, "0.3", taskParams.Other.adminInfo["multi_key"].(map[string]any)["charged_usd"])
	assert.Zero(t, task.Quota)
}
