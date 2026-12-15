package model

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

var (
	ErrInvalidUserQuotaAdjustment = errors.New("invalid user quota adjustment")
	ErrUserQuotaPermission        = errors.New("cannot adjust quota for this user role")
)

// UserQuotaAdjustment is the immutable database snapshot of a committed manual
// adjustment, including this fork's durable relay reservations.
type UserQuotaAdjustment struct {
	UserID   int
	Username string
	Before   int
	After    int
}

func AdjustUserQuota(userID, operatorRole int, mode string, value int) (*UserQuotaAdjustment, error) {
	if userID <= 0 {
		return nil, ErrInvalidUserQuotaAdjustment
	}
	switch mode {
	case "credit_limit":
		if value < 0 {
			return nil, ErrInvalidUserQuotaAdjustment
		}
	case "add", "subtract":
		if value <= 0 {
			return nil, ErrInvalidUserQuotaAdjustment
		}
	case "override":
	default:
		return nil, ErrInvalidUserQuotaAdjustment
	}
	if value > common.MaxWalletQuota || value < -common.MaxWalletQuota {
		return nil, ErrWalletQuotaLimitExceeded
	}

	prepareUserQuotaCacheMutation(userID, "manual quota adjustment")
	var adjustment UserQuotaAdjustment
	err := DB.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := lockForUpdate(tx).First(&user, userID).Error; err != nil {
			return err
		}
		if operatorRole < common.RoleAdminUser || (operatorRole != common.RoleRootUser && operatorRole <= user.Role) {
			return ErrUserQuotaPermission
		}
		if user.Quota > common.MaxWalletQuota || user.Quota < -common.MaxWalletQuota {
			return ErrWalletQuotaLimitExceeded
		}
		column, before := "quota", user.Quota
		quota := decimal.NewFromInt(int64(value))
		switch mode {
		case "credit_limit":
			// Reducing the line (even to zero) never forgives outstanding debt.
			column, before = "credit_limit", user.CreditLimit
		case "add":
			quota = decimal.NewFromInt(int64(user.Quota)).Add(quota)
		case "subtract":
			quota = decimal.NewFromInt(int64(user.Quota)).Sub(quota)
		}
		after, err := common.WalletQuotaFromDecimalStrict(quota)
		if err != nil {
			return ErrWalletQuotaLimitExceeded
		}
		// An unchanged override is a successful operation, including on MySQL
		// configurations that count only changed rows in RowsAffected.
		if after != before {
			result := tx.Model(&User{}).Where("id = ?", userID).Updates(map[string]any{
				column:          after,
				"quota_version": gorm.Expr("COALESCE(quota_version, 0) + 1"),
			})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return gorm.ErrRecordNotFound
			}
		}
		adjustment = UserQuotaAdjustment{UserID: user.Id, Username: user.Username, Before: before, After: after}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Ledger-backed reservations are already durable in this fork. Fence both
	// sides of the database mutation instead of applying a delta to a possibly
	// stale Redis snapshot or allowing delayed readers to republish old quota.
	finalizeUserQuotaCacheMutation(userID, "manual quota adjustment")
	return &adjustment, nil
}
