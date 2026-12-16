package ratio_setting

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/groupdiscount"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/types"
)

var defaultGroupRatio = map[string]float64{
	"default": 1,
	"vip":     1,
	"svip":    1,
}

var groupRatioMap = types.NewRWMap[string, float64]()

var defaultGroupGroupRatio = map[string]map[string]float64{
	"vip": {
		"edit_this": 0.9,
	},
}

var groupGroupRatioMap = types.NewRWMap[string, map[string]float64]()

var defaultGroupSpecialUsableGroup = map[string]map[string]string{}

type GroupRatioSetting struct {
	GroupRatio              *types.RWMap[string, float64]                       `json:"group_ratio"`
	GroupGroupRatio         *types.RWMap[string, map[string]float64]            `json:"group_group_ratio"`
	GroupSpecialUsableGroup *types.RWMap[string, map[string]string]             `json:"group_special_usable_group"`
	ModelTieredRatios       *groupdiscount.PolicyStore                          `json:"model_tiered_ratios"`
	GroupGroupModelRatio    *types.RWMap[string, map[string]map[string]float64] `json:"group_group_model_ratio"`
}

var groupRatioSetting GroupRatioSetting

func init() {
	groupSpecialUsableGroup := types.NewRWMap[string, map[string]string]()
	groupSpecialUsableGroup.AddAll(defaultGroupSpecialUsableGroup)
	modelTieredRatios, err := groupdiscount.NewPolicyStore(groupdiscount.PolicyMap{})
	if err != nil {
		panic(err)
	}

	groupRatioMap.AddAll(defaultGroupRatio)
	groupGroupRatioMap.AddAll(defaultGroupGroupRatio)

	groupRatioSetting = GroupRatioSetting{
		GroupSpecialUsableGroup: groupSpecialUsableGroup,
		GroupRatio:              groupRatioMap,
		GroupGroupRatio:         groupGroupRatioMap,
		ModelTieredRatios:       modelTieredRatios,
		GroupGroupModelRatio:    types.NewRWMap[string, map[string]map[string]float64](),
	}

	config.GlobalConfig.Register("group_ratio_setting", &groupRatioSetting)
}

func GetGroupRatioSetting() *GroupRatioSetting {
	if groupRatioSetting.GroupSpecialUsableGroup == nil {
		groupRatioSetting.GroupSpecialUsableGroup = types.NewRWMap[string, map[string]string]()
		groupRatioSetting.GroupSpecialUsableGroup.AddAll(defaultGroupSpecialUsableGroup)
	}
	if groupRatioSetting.ModelTieredRatios == nil {
		groupRatioSetting.ModelTieredRatios, _ = groupdiscount.NewPolicyStore(groupdiscount.PolicyMap{})
	}
	return &groupRatioSetting
}

func GetGroupRatioCopy() map[string]float64 {
	return groupRatioMap.ReadAll()
}

func ContainsGroupRatio(name string) bool {
	_, ok := groupRatioMap.Get(name)
	return ok
}

func GroupRatio2JSONString() string {
	return groupRatioMap.MarshalJSONString()
}

func UpdateGroupRatioByJSONString(jsonStr string) error {
	return types.LoadFromJsonString(groupRatioMap, jsonStr)
}

func GetGroupRatio(name string) float64 {
	ratio, ok := groupRatioMap.Get(name)
	if !ok {
		common.SysLog(common.LogText("group ratio not found: %s", name))
		return 1
	}
	return ratio
}

func GetGroupGroupRatio(userGroup, usingGroup string) (float64, bool) {
	gp, ok := groupGroupRatioMap.Get(userGroup)
	if !ok {
		return -1, false
	}
	ratio, ok := gp[usingGroup]
	if !ok {
		return -1, false
	}
	return ratio, true
}

func GroupGroupRatio2JSONString() string {
	return groupGroupRatioMap.MarshalJSONString()
}

func UpdateGroupGroupRatioByJSONString(jsonStr string) error {
	return types.LoadFromJsonString(groupGroupRatioMap, jsonStr)
}

func CheckGroupRatio(jsonStr string) error {
	return checkGroupPricingConfiguration(jsonStr, ModelTieredRatios2JSONString())
}

func parseGroupRatiosJSON(jsonStr string) (map[string]float64, error) {
	groupRatios := make(map[string]float64)
	if err := common.UnmarshalJsonStr(jsonStr, &groupRatios); err != nil {
		return nil, err
	}
	for name, ratio := range groupRatios {
		if ratio < 0 {
			return nil, errors.New("group ratio must be not less than 0: " + name)
		}
	}
	return groupRatios, nil
}
