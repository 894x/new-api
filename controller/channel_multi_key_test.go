package controller

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupMultiKeyManagement(t *testing.T) *model.User {
	t.Helper()
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	previousMaster, previousCache, previousRedis, previousSQLite := common.IsMasterNode, common.MemoryCacheEnabled, common.RedisEnabled, common.SQLitePath
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousType, previousLogType)
		common.IsMasterNode, common.MemoryCacheEnabled, common.RedisEnabled, common.SQLitePath = previousMaster, previousCache, previousRedis, previousSQLite
	})
	t.Setenv("SQL_DSN", os.Getenv("TEST_CHANNEL_SQL_DSN"))
	t.Setenv("LOG_SQL_DSN", "")
	common.IsMasterNode, common.MemoryCacheEnabled, common.RedisEnabled = false, false, false
	common.SQLitePath = filepath.Join(t.TempDir(), "channel.db")
	require.NoError(t, model.InitDB())
	database := model.DB
	sqlDB, err := database.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	model.LOG_DB = database
	common.SetLogDatabaseType(common.MainDatabaseType())
	require.NoError(t, database.AutoMigrate(&model.Channel{}, &model.Ability{}, &model.ChannelModelOverride{}, &model.User{}, &model.Log{}, &model.AuditLog{}))
	root := &model.User{Username: "multi-key-review-root", Role: common.RoleRootUser, Status: common.UserStatusEnabled}
	require.NoError(t, database.Create(root).Error)
	t.Cleanup(func() { require.NoError(t, database.Unscoped().Delete(root).Error) })
	versionQuery := "SELECT VERSION()"
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		versionQuery = "SELECT sqlite_version()"
	}
	var version string
	require.NoError(t, database.Raw(versionQuery).Scan(&version).Error)
	t.Logf("database=%s version=%s", common.MainDatabaseType(), version)
	return root
}

func TestMultiKeyEnableRestoresOnlyExhaustedChannels(t *testing.T) {
	root := setupMultiKeyManagement(t)
	database := model.DB

	for _, cacheEnabled := range []bool{false, true} {
		for _, action := range []string{"enable_key", "enable_all_keys"} {
			for _, tc := range []struct {
				name           string
				initialStatus  int
				manualOverride string
				wantStatus     int
			}{
				{name: "key exhaustion restores", initialStatus: common.ChannelStatusEnabled, wantStatus: common.ChannelStatusEnabled},
				{name: "manual disable is preserved", initialStatus: common.ChannelStatusManuallyDisabled, wantStatus: common.ChannelStatusManuallyDisabled},
				{name: "manual disable after exhaustion is preserved", initialStatus: common.ChannelStatusEnabled, manualOverride: "status", wantStatus: common.ChannelStatusManuallyDisabled},
				{name: "tag disable after exhaustion is preserved", initialStatus: common.ChannelStatusEnabled, manualOverride: "tag", wantStatus: common.ChannelStatusManuallyDisabled},
			} {
				t.Run(fmt.Sprintf("cache=%t/%s/%s", cacheEnabled, action, tc.name), func(t *testing.T) {
					common.MemoryCacheEnabled = cacheEnabled
					tag := t.Name()
					channel := &model.Channel{Name: t.Name(), Type: 1, Key: "key-one\nkey-two", Status: tc.initialStatus, Models: "test-model", Group: "default", Tag: &tag,
						ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeySize: 2, MultiKeyStatusList: map[int]int{1: common.ChannelStatusManuallyDisabled}},
					}
					require.NoError(t, channel.Insert())
					t.Cleanup(func() {
						require.NoError(t, channel.Delete())
						model.InitChannelCache()
					})
					for _, operation := range []string{"disable_key", action} {
						if operation == action {
							if tc.manualOverride == "status" {
								model.UpdateChannelStatus(channel.Id, "", common.ChannelStatusManuallyDisabled, "manual operation")
							} else if tc.manualOverride == "tag" {
								require.NoError(t, model.DisableChannelByTag(tag))
							}
						}
						payload, err := common.Marshal(MultiKeyManageRequest{ChannelId: channel.Id, Action: operation, KeyIndex: common.GetPointer(0)})
						require.NoError(t, err)
						recorder := httptest.NewRecorder()
						c, _ := gin.CreateTestContext(recorder)
						c.Set("id", root.Id)
						c.Set("role", common.RoleRootUser)
						c.Request = httptest.NewRequest(http.MethodPost, "/api/channel/multi_key", bytes.NewReader(payload))
						c.Request.Header.Set("Content-Type", "application/json")
						ManageMultiKeys(c)
						var result struct {
							Success bool `json:"success"`
						}
						require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &result))
						require.True(t, result.Success, recorder.Body.String())
					}
					loaded, err := model.GetChannelById(channel.Id, true)
					require.NoError(t, err)
					assert.Equal(t, tc.wantStatus, loaded.Status)
					assert.NotContains(t, loaded.ChannelInfo.MultiKeyStatusList, 0)
					assert.NotContains(t, loaded.ChannelInfo.MultiKeyDisabledReason, 0)
					assert.NotContains(t, loaded.ChannelInfo.MultiKeyDisabledTime, 0)
					var ability model.Ability
					require.NoError(t, database.Where("channel_id = ?", channel.Id).First(&ability).Error)
					assert.Equal(t, tc.wantStatus == common.ChannelStatusEnabled, ability.Enabled)
				})
			}
		}
	}
}

func TestMultiKeyWalletManagement(t *testing.T) {
	root := setupMultiKeyManagement(t)
	db := model.DB
	require.NoError(t, db.AutoMigrate(&model.MultiKeyWallet{}, &model.MultiKeyLedgerEntry{}, &model.MultiKeyLease{}))
	channel := &model.Channel{Name: t.Name(), Type: 1, Group: "default", Models: "test-model", Key: "short\nsk-long-wallet-test-1234", Status: common.ChannelStatusEnabled, ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeySize: 2}}
	require.NoError(t, channel.Insert())
	t.Cleanup(func() {
		require.NoError(t, db.Where("channel_id = ?", channel.Id).Delete(&model.MultiKeyLedgerEntry{}).Error)
		require.NoError(t, db.Where("channel_id = ?", channel.Id).Delete(&model.MultiKeyWallet{}).Error)
		require.NoError(t, channel.Delete())
	})
	call := func(role int, r MultiKeyManageRequest, wantOK bool) []byte {
		t.Helper()
		r.ChannelId = channel.Id
		body, err := common.Marshal(r)
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/multi_key/manage", bytes.NewReader(body))
		ctx.Request.Header.Set("Content-Type", "application/json")
		ctx.Set("id", root.Id)
		ctx.Set("role", role)
		ManageMultiKeys(ctx)
		var result struct {
			Success bool `json:"success"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &result))
		require.Equal(t, wantOK, result.Success, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "short")
		require.NotContains(t, rec.Body.String(), "sk-long-wallet")
		return rec.Body.Bytes()
	}
	list := func() MultiKeyStatusResponse {
		t.Helper()
		var result struct {
			Data MultiKeyStatusResponse `json:"data"`
		}
		require.NoError(t, common.Unmarshal(call(root.Role, MultiKeyManageRequest{Action: "get_key_status"}, true), &result))
		return result.Data
	}
	pool := list()
	require.Len(t, pool.Keys, 2)
	one, two := pool.Keys[0].KeyID, pool.Keys[1].KeyID
	require.NotEmpty(t, one)
	require.NotEqual(t, one, two)
	assert.Equal(t, 2, pool.AvailableCount)
	assert.Equal(t, 1.0, pool.Keys[0].Discount)
	assert.False(t, pool.BalanceTracked)
	config := MultiKeyManageRequest{Action: "configure_keys", OperationID: "setup", KeyIDs: []string{one}, BalanceEnabled: common.GetPointer(true), BalanceUSD: common.GetPointer("0"), ExpectedBalanceUSD: common.GetPointer("0"), Remark: common.GetPointer("first"), MaxConcurrency: common.GetPointer(3), Discount: common.GetPointer(0.75)}
	call(common.RoleCommonUser, config, false)
	call(root.Role, config, true)
	pool = list()
	assert.Equal(t, 1, pool.AvailableCount)
	assert.True(t, pool.BalanceTracked)
	assert.Equal(t, 0.75, pool.Keys[0].Discount)
	assert.Equal(t, 3, pool.Keys[0].MaxConcurrency)
	assert.Equal(t, "first", pool.Keys[0].Remark)
	assert.True(t, pool.Keys[0].BalanceEnabled)
	credit := MultiKeyManageRequest{Action: "recharge_keys", OperationID: "deposit", KeyIDs: []string{one, two}, AmountUSD: common.GetPointer("1.000000001"), Note: "test"}
	call(root.Role, credit, false) // an untracked second wallet rolls back the entire batch
	assert.Equal(t, "0", list().BalanceUSD)
	credit.KeyIDs = []string{one}
	for _, amount := range []string{"-1", "0", "1.0000000001", "1e99", "9007199.254740992"} {
		rejected := credit
		rejected.AmountUSD = &amount
		call(root.Role, rejected, false)
	}
	call(root.Role, credit, true)
	call(root.Role, credit, true)
	pool = list()
	assert.Equal(t, "1.000000001", pool.BalanceUSD)
	assert.Equal(t, "1.000000001", pool.Keys[0].RechargedUSD)
	assert.Equal(t, 2, pool.AvailableCount)
	config.OperationID = "stale"
	call(root.Role, config, false)
	var history struct {
		Data struct {
			Total int
			Items []struct {
				Amount   string `json:"amount_usd"`
				Operator int    `json:"operator_id"`
				Note     string
			}
		}
	}
	require.NoError(t, common.Unmarshal(call(root.Role, MultiKeyManageRequest{Action: "get_key_history", KeyIDs: []string{one}, PageSize: 1}, true), &history))
	assert.Equal(t, 2, history.Data.Total)
	require.Len(t, history.Data.Items, 1)
	assert.Equal(t, "1.000000001", history.Data.Items[0].Amount)
	assert.Equal(t, root.Id, history.Data.Items[0].Operator)
	assert.Equal(t, "test", history.Data.Items[0].Note)
	call(root.Role, MultiKeyManageRequest{
		Action: "configure_keys", OperationID: "two-limits", KeyIDs: []string{one, two},
		Discount: common.GetPointer(0.625), MaxConcurrency: common.GetPointer(4),
	}, true)
	pool = list()
	assert.Equal(t, 8, pool.MaxConcurrency)
	assert.Equal(t, 0.625, pool.Keys[1].Discount)
	assert.False(t, pool.Keys[1].BalanceEnabled)
	call(root.Role, MultiKeyManageRequest{Action: "configure_routing", Mode: "polling", PrefixEnabled: common.GetPointer(true), ReleaseOnSubmit: common.GetPointer(true)}, true)
	call(root.Role, MultiKeyManageRequest{Action: "disable_key", KeyIndex: common.GetPointer(0), KeyID: one}, true)
	// A cursor saved by a different node after an edit must not undo it.
	channel.ChannelInfo.MultiKeyPollingIndex = 1
	require.NoError(t, channel.SaveChannelInfo())
	channel.Key = "sk-long-wallet-test-1234\nshort"
	require.NoError(t, channel.Update())
	pool = list()
	assert.True(t, pool.PrefixEnabled)
	assert.True(t, pool.ReleaseOnSubmit)
	assert.Equal(t, "polling", string(pool.Mode))
	assert.Equal(t, one, pool.Keys[1].KeyID)
	assert.Equal(t, common.ChannelStatusManuallyDisabled, pool.Keys[1].Status)
	assert.Equal(t, "1.000000001", pool.Keys[1].BalanceUSD)
	call(root.Role, MultiKeyManageRequest{Action: "delete_key", KeyIndex: common.GetPointer(0), KeyID: one}, false)
	credit.OperationID = "second"
	call(root.Role, credit, true)
	assert.Equal(t, common.ChannelStatusManuallyDisabled, list().Keys[1].Status)
	view, err := model.GetChannelById(channel.Id, false)
	require.NoError(t, err)
	require.NoError(t, model.ApplyMultiKeyBalances([]*model.Channel{view}))
	assert.True(t, view.ChannelInfo.MultiKeyBalanceTracked)
	assert.Equal(t, 2.000000002, view.Balance)
	assert.Empty(t, view.Key)
	clone, err := model.CloneChannelWithModelOverrides(channel.Id, "-copy", false)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Where("channel_id = ?", clone.Id).Delete(&model.MultiKeyWallet{}).Error)
		require.NoError(t, clone.Delete())
	})
	clonedWallets, err := model.ListMultiKeyWallets(db, clone)
	require.NoError(t, err)
	require.Len(t, clonedWallets, 2)
	assert.NotEqual(t, one, clonedWallets[1].KeyID)
	assert.Zero(t, clonedWallets[1].BalanceNano)
	origin, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	call(root.Role, MultiKeyManageRequest{Action: "delete_key", KeyIndex: common.GetPointer(1), KeyID: one}, true)
	stale := *origin
	stale.Key += "\nnew-key"
	require.ErrorContains(t, stale.UpdateFromSnapshot(origin), "Key configuration has changed")
	// An unrelated group edit can still succeed against the latest key set.
	groupEdit := model.Channel{Id: origin.Id, ChannelInfo: origin.ChannelInfo, Group: "new-group"}
	require.NoError(t, groupEdit.UpdateFromSnapshot(origin))
	assert.Equal(t, "new-group", groupEdit.Group)
	assert.Equal(t, "sk-long-wallet-test-1234", groupEdit.Key)
	assert.True(t, groupEdit.ChannelInfo.MultiKeyManaged)
	assert.True(t, groupEdit.ChannelInfo.MultiKeyPrefix)
	assert.Equal(t, 1, groupEdit.ChannelInfo.MultiKeySize)
	require.NoError(t, model.ApplyMultiKeyBalances([]*model.Channel{view}))
	assert.False(t, view.ChannelInfo.MultiKeyBalanceTracked)
	assert.Zero(t, view.Balance)
	credit.OperationID = "removed"
	call(root.Role, credit, false)
}
