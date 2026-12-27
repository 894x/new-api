package model

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
	"gorm.io/gorm"
)

// Store each customer's rules independently in the replicated options. Routing
// and customer-group pricing changes must never change these user-specific rules.
const UserRequestPolicyOptionPrefix = "UserRequestPolicy."

type UserRequestPolicy struct {
	ModelRequestPolicy
	RoutingGroup string `json:"routing_group"`
	Revision     string `json:"revision"`
}

type userPolicyScope struct {
	group, model string
}

type userPolicySnapshot struct {
	value   string
	byScope map[userPolicyScope]*ModelRequestPolicy
}

var userRequestPolicyCache sync.Map
var ErrUserRequestPolicyConflict = errors.New("User overrides changed. Reload and try again.")

func (p *UserRequestPolicy) Validate() error {
	if !validPolicyRoutingGroup(p.RoutingGroup) {
		return errors.New("Invalid parameters")
	}
	if err := p.ModelRequestPolicy.Validate(); err != nil {
		return err
	}
	if p.ParameterCapabilities == nil {
		return nil
	}
	if err := validateUserCapabilityRestrictions(p.ParameterCapabilities.Defaults); err != nil {
		return err
	}
	if len(p.ParameterCapabilities.Rules) == 0 {
		return nil
	}
	for _, rule := range p.ParameterCapabilities.Rules {
		if err := validateUserCapabilityRestrictions(rule.Parameters); err != nil {
			return err
		}
	}
	// Rules and defaults can be valid separately but contradict one another.
	resolved := p.ResolvedCapabilities()
	if err := validateUserCapabilityRestrictions(resolved); err != nil {
		return err
	}
	return (&dto.ParameterCapabilityConfig{Defaults: resolved}).Validate()
}

func validPolicyRoutingGroup(group string) bool {
	return group != "" && group != "auto" && len(group) <= 64 && strings.TrimSpace(group) == group && !strings.ContainsAny(group, ",\x00\r\n")
}

func (p *UserRequestPolicy) Empty() bool {
	return (p.ParameterCapabilities == nil || len(p.ParameterCapabilities.Defaults)+len(p.ParameterCapabilities.Rules) == 0) &&
		len(p.ParamOverride) == 0 && len(p.HeaderOverride) == 0 && len(p.ResponseHeaderOverride) == 0 && len(p.ResponseBodyOverride) == 0
}

// Lookup uses the authorized API group for this attempt, never the account
// group or the upstream alias. No database read is needed on the relay path.
func GetUserRequestPolicy(userID int, group, name string) *ModelRequestPolicy {
	if userID <= 0 || group == "" || group == "auto" || name == "" {
		return nil
	}
	key := UserRequestPolicyOptionPrefix + strconv.Itoa(userID)
	common.OptionMapRWMutex.RLock()
	value := common.OptionMap[key]
	common.OptionMapRWMutex.RUnlock()
	if value == "" || value == "[]" {
		return nil
	}
	cached, _ := userRequestPolicyCache.Load(userID)
	snapshot, _ := cached.(*userPolicySnapshot)
	if snapshot == nil || snapshot.value != value {
		var rules []UserRequestPolicy
		if err := common.UnmarshalJsonStr(value, &rules); err != nil {
			common.SysError(fmt.Sprintf("invalid request policies for user %d", userID))
			return nil
		}
		snapshot = &userPolicySnapshot{value: value, byScope: make(map[userPolicyScope]*ModelRequestPolicy, len(rules))}
		for i := range rules {
			rule := &rules[i]
			if err := rule.Validate(); err != nil {
				common.SysError(fmt.Sprintf("invalid request policy for user %d", userID))
				continue
			}
			snapshot.byScope[userPolicyScope{rule.RoutingGroup, rule.Model}] = &rule.ModelRequestPolicy
		}
		userRequestPolicyCache.Store(userID, snapshot)
	}
	if rule := snapshot.byScope[userPolicyScope{group, name}]; rule != nil {
		return rule
	}
	base := hostreasoning.BaseModelName(name)
	if rule := snapshot.byScope[userPolicyScope{group, base}]; rule != nil {
		return rule
	}
	// The group/model catalog also contains canonical names for families
	// whose public variants share one routing entry.
	return snapshot.byScope[userPolicyScope{group, ratio_setting.FormatMatchingModelName(base)}]
}

func loadUserRequestPolicies(tx *gorm.DB, key string) ([]UserRequestPolicy, []common.RawMessage, error) {
	var option Option
	if err := tx.Where(&Option{Key: key}).Limit(1).Find(&option).Error; err != nil {
		return nil, nil, err
	}
	// Keep unrelated tuples in their original form, including fields that
	// were added by other versions. Never rewrite an unknown format as V1.
	var records []common.RawMessage
	if option.Value != "" {
		if err := common.UnmarshalJsonStr(option.Value, &records); err != nil {
			return nil, nil, err
		}
	}
	rules := make([]UserRequestPolicy, len(records))
	for i, record := range records {
		if err := common.Unmarshal(record, &rules[i]); err != nil {
			return nil, nil, err
		}
		if !isLegacyParameterPolicy(rules[i].PolicyVersion) {
			return nil, nil, errors.New("Invalid parameters")
		}
	}
	return rules, records, nil
}

func ListUserRequestPolicies(userID int) ([]UserRequestPolicy, error) {
	rules, _, err := loadUserRequestPolicies(DB, UserRequestPolicyOptionPrefix+strconv.Itoa(userID))
	return rules, err
}

// SaveUserRequestPolicy replaces only one tuple. Check its revision against the
// locked database value so edits to different models cannot overwrite each other.
func SaveUserRequestPolicy(userID int, policy UserRequestPolicy) error {
	if userID <= 0 {
		return errors.New("invalid user id")
	}
	if err := policy.Validate(); err != nil {
		return err
	}
	requestPolicyOptionMutex.Lock()
	defer requestPolicyOptionMutex.Unlock()
	option := Option{Key: UserRequestPolicyOptionPrefix + strconv.Itoa(userID)}
	err := DB.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := lockForUpdate(tx).Select("id").First(&user, userID).Error; err != nil {
			return err
		}
		rules, records, err := loadUserRequestPolicies(tx, option.Key)
		if err != nil {
			return err
		}
		index := slices.IndexFunc(rules, func(rule UserRequestPolicy) bool {
			return rule.Model == policy.Model && rule.RoutingGroup == policy.RoutingGroup
		})
		var currentRevision string
		if index >= 0 {
			currentRevision = rules[index].Revision
		}
		if currentRevision != policy.Revision || (index < 0 && policy.Empty()) {
			return ErrUserRequestPolicyConflict
		}
		if policy.Empty() {
			records = slices.Delete(records, index, index+1)
		} else {
			policy.Revision = common.GetUUID()
			record, err := common.Marshal(policy)
			if err != nil {
				return err
			}
			if index < 0 {
				records = append(records, record)
			} else {
				records[index] = record
			}
		}
		encoded, err := common.Marshal(records)
		if err != nil {
			return err
		}
		option.Value = string(encoded)
		return tx.Save(&option).Error
	})
	if err != nil {
		return err
	}
	userRequestPolicyCache.Delete(userID)
	return updateOptionMap(option.Key, option.Value)
}
