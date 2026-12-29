package model

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestMultiKeyWalletDatabaseMatrix(t *testing.T) {
	for _, engine := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			var driver gorm.Dialector
			dialect := common.DatabaseTypeSQLite
			switch engine {
			case "sqlite":
				path := filepath.ToSlash(filepath.Join(t.TempDir(), "wallet.db"))
				driver = sqlite.Open("file:" + path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)")
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN is not configured")
				}
				dialect = common.DatabaseTypeMySQL
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN is not configured")
				}
				dialect = common.DatabaseTypePostgreSQL
				driver = postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true})
			}
			db, err := gorm.Open(driver, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			previousDB, previousType := DB, common.MainDatabaseType()
			DB = db
			common.SetMainDatabaseType(dialect)
			initCol()
			t.Cleanup(func() {
				DB = previousDB
				common.SetMainDatabaseType(previousType)
				initCol()
				require.NoError(t, sqlDB.Close())
			})
			require.NoError(t, db.AutoMigrate(&Channel{}, &MultiKeyWallet{}, &MultiKeyLease{}, &MultiKeyLedgerEntry{}))
			t.Run("stable identity and idempotent recharge", testWalletIdentity)
			t.Run("one slot and concurrent duplicate settlement", testWalletConcurrency)
			t.Run("reserved funds survive async submission until release", testWalletReservation)
		})
	}
}

func walletFixture(t *testing.T, maxConcurrency int) (*Channel, []MultiKeyWallet) {
	t.Helper()
	channel := &Channel{Key: "fixture-A\nfixture-B", Name: "wallet matrix", ChannelInfo: ChannelInfo{IsMultiKey: true, MultiKeySize: 2, MultiKeyManaged: true}}
	require.NoError(t, DB.Create(channel).Error)
	t.Cleanup(func() {
		for _, row := range []any{&MultiKeyLease{}, &MultiKeyLedgerEntry{}, &MultiKeyWallet{}} {
			require.NoError(t, DB.Where("channel_id = ?", channel.Id).Delete(row).Error)
		}
		require.NoError(t, DB.Delete(channel).Error)
	})
	wallets, err := ListMultiKeyWallets(DB, channel)
	require.NoError(t, err)
	require.Len(t, wallets, 2)
	_, err = applyWalletChange(channel, MultiKeyWalletChange{
		KeyIDs: []string{wallets[0].KeyID}, OperationID: common.GetUUID(), OperatorID: 42,
		BalanceEnabled: common.GetPointer(true), ExpectedBalanceNano: common.GetPointer(int64(0)),
		BalanceNano: common.GetPointer(int64(1_000_000_000)), DiscountBPS: common.GetPointer(8000), MaxConcurrency: &maxConcurrency,
	})
	require.NoError(t, err)
	wallets, err = ListMultiKeyWallets(DB, channel)
	require.NoError(t, err)
	return channel, wallets
}

func applyWalletChange(channel *Channel, change MultiKeyWalletChange) (bool, error) {
	var replay bool
	err := DB.Transaction(func(tx *gorm.DB) error {
		var locked Channel
		if err := lockForUpdate(tx).First(&locked, channel.Id).Error; err != nil {
			return err
		}
		var err error
		replay, err = UpdateMultiKeyWallets(tx, &locked, change)
		return err
	})
	return replay, err
}

func testWalletIdentity(t *testing.T) {
	channel, wallets := walletFixture(t, 1)
	change := MultiKeyWalletChange{
		KeyIDs: []string{wallets[0].KeyID, wallets[1].KeyID}, OperatorID: 42,
		OperationID: common.GetUUID(), RechargeNano: common.GetPointer(int64(125_000_000)), Note: "充值",
	}
	_, err := applyWalletChange(channel, change)
	require.ErrorIs(t, err, ErrMultiKeyBalanceDisabled)
	change.KeyIDs = change.KeyIDs[:1]
	replay, err := applyWalletChange(channel, change)
	require.NoError(t, err)
	assert.False(t, replay)
	replay, err = applyWalletChange(channel, change)
	require.NoError(t, err)
	assert.True(t, replay)
	change.RechargeNano = common.GetPointer(int64(1))
	_, err = applyWalletChange(channel, change)
	assert.ErrorIs(t, err, ErrMultiKeyConflict)
	_, err = applyWalletChange(channel, MultiKeyWalletChange{
		KeyIDs: change.KeyIDs, OperatorID: 42, OperationID: common.GetUUID(),
		BalanceNano: common.GetPointer(int64(0)), ExpectedBalanceNano: &wallets[0].BalanceNano,
	})
	assert.ErrorIs(t, err, ErrMultiKeyConflict)
	channel.Key = "fixture-B\nfixture-A\nfixture-A"
	channel.ChannelInfo.MultiKeySize = 3
	require.NoError(t, DB.Save(channel).Error)
	require.NoError(t, DB.AutoMigrate(&MultiKeyWallet{}, &MultiKeyLease{}, &MultiKeyLedgerEntry{}))
	reordered, err := ListMultiKeyWallets(DB, channel)
	require.NoError(t, err)
	require.Len(t, reordered, 3)
	assert.Equal(t, wallets[1].KeyID, reordered[0].KeyID)
	assert.Zero(t, reordered[0].BalanceNano)
	assert.Equal(t, wallets[0].KeyID, reordered[1].KeyID)
	assert.Equal(t, reordered[1].KeyID, reordered[2].KeyID)
	assert.Equal(t, int64(1_125_000_000), reordered[1].BalanceNano)
	assert.Equal(t, int64(125_000_000), reordered[1].RechargedNano)
	entries, total, err := ListMultiKeyLedger(channel.Id, wallets[0].KeyID, 0, 1)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, int64(2), total)
	assert.Equal(t, "充值", entries[0].Note)
	assert.Equal(t, 42, entries[0].OperatorID)
	assert.Equal(t, int64(1_000_000_000), entries[0].BeforeNano)
	assert.Equal(t, reordered[1].BalanceNano, entries[0].AfterNano)
}

func testWalletConcurrency(t *testing.T) {
	channel, wallets := walletFixture(t, 1)
	var workers sync.WaitGroup
	start := make(chan struct{})
	var leases [2]*MultiKeyLease
	var errs [2]error
	for i := range leases {
		workers.Go(func() {
			<-start
			leases[i], errs[i] = AcquireMultiKeyLease(&wallets[0])
		})
	}
	close(start)
	workers.Wait()
	winner := 0
	if errs[0] != nil {
		winner = 1
	}
	require.NoError(t, errs[winner])
	require.ErrorIs(t, errs[1-winner], ErrMultiKeyUnavailable)
	lease := leases[winner]
	require.NoError(t, ReserveMultiKeyLease(lease, decimal.NewFromInt(1)))
	_, err := applyWalletChange(channel, MultiKeyWalletChange{
		KeyIDs: []string{wallets[0].KeyID}, OperatorID: 42, OperationID: common.GetUUID(), DiscountBPS: common.GetPointer(5000),
	})
	require.NoError(t, err)
	start = make(chan struct{})
	var entries [2]*MultiKeyLedgerEntry
	for i := range entries {
		workers.Go(func() {
			<-start
			entries[i], errs[i] = SettleMultiKeyLease(lease.ID, decimal.New(125, -2))
		})
	}
	close(start)
	workers.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
	assert.Equal(t, entries[0].ID, entries[1].ID)
	assert.Equal(t, int64(-1_000_000_000), entries[0].AmountNano, "use the original discount, not the edited rate")
	_, err = SettleMultiKeyLease(lease.ID, decimal.NewFromInt(2))
	assert.ErrorIs(t, err, ErrMultiKeyConflict)
	_, err = AcquireMultiKeyLease(&wallets[0])
	assert.ErrorIs(t, err, ErrMultiKeyUnavailable)
	_, err = applyWalletChange(channel, MultiKeyWalletChange{
		KeyIDs: []string{lease.KeyID}, OperatorID: 42, OperationID: common.GetUUID(), RechargeNano: common.GetPointer(int64(1)),
	})
	require.NoError(t, err)
	next, err := AcquireMultiKeyLease(&wallets[0])
	require.NoError(t, err)
	tiny, err := SettleMultiKeyLease(next.ID, decimal.New(2, -9))
	require.NoError(t, err)
	assert.Equal(t, int64(1), tiny.CostNano)
	assert.Zero(t, tiny.AfterNano)
}

func testWalletReservation(t *testing.T) {
	channel, wallets := walletFixture(t, 2)
	var workers sync.WaitGroup
	var leases [2]*MultiKeyLease
	var errs [2]error
	start := make(chan struct{})
	for i := range leases {
		leases[i], errs[i] = AcquireMultiKeyLease(&wallets[0])
		require.NoError(t, errs[i])
	}
	for i := range leases {
		workers.Go(func() {
			<-start
			errs[i] = ReserveMultiKeyLease(leases[i], decimal.NewFromInt(1))
		})
	}
	close(start)
	workers.Wait()
	winner := 0
	if errs[0] != nil {
		winner = 1
	}
	require.NoError(t, errs[winner])
	require.ErrorIs(t, errs[1-winner], ErrMultiKeyUnavailable)
	first, second := leases[winner], leases[1-winner]
	require.NoError(t, PromoteMultiKeyLease(first, false))
	require.ErrorIs(t, ReserveMultiKeyLease(second, decimal.NewFromInt(1)), ErrMultiKeyUnavailable)
	require.NoError(t, ReserveMultiKeyLease(second, decimal.New(25, -2)))
	rows, err := ListMultiKeyWallets(DB, channel)
	require.NoError(t, err)
	assert.Equal(t, 1, rows[0].InFlight)
	assert.Equal(t, int64(1_000_000_000), rows[0].ReservedNano)
	_, err = AcquireMultiKeyLease(&wallets[0])
	require.ErrorIs(t, err, ErrMultiKeyUnavailable)
	require.NoError(t, ReleaseMultiKeyLease(first))
	require.NoError(t, ReleaseMultiKeyLease(first))
	require.NoError(t, ReserveMultiKeyLease(second, decimal.NewFromInt(1)))
	require.Error(t, ReserveMultiKeyLease(second, decimal.NewFromInt(-1)))
	require.Error(t, ReserveMultiKeyLease(second, decimal.New(1, 30)))
	_, err = SettleMultiKeyLease(second.ID, decimal.NewFromInt(-1))
	require.Error(t, err)
	rows, err = ListMultiKeyWallets(DB, channel)
	require.NoError(t, err)
	assert.Equal(t, int64(800_000_000), rows[0].ReservedNano)
	require.NoError(t, DB.Model(second).Update("expires_at", common.GetTimestamp()-1).Error)
	require.NoError(t, RenewMultiKeyLease(second))
	rows, err = ListMultiKeyWallets(DB, channel)
	require.NoError(t, err)
	assert.Zero(t, rows[0].ReservedNano)
	assert.Zero(t, rows[0].InFlight)
	assert.Equal(t, wallets[0].BalanceNano, rows[0].BalanceNano)
}
