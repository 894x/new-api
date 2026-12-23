/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/clause"
)

func TestUserGroupConfigOffersOnlyPublishedKeyGroupsUsableByTarget(t *testing.T) {
	db := setupManageUserTestDB(t)
	user := model.User{Username: "discount-groups", Group: "企业客户-demo", Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(&user).Error)

	originalGroups := setting.UserUsableGroups2JSONString()
	originalRatios := ratio_setting.GroupRatio2JSONString()
	special := ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup
	originalSpecial := special.MarshalJSONString()
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(originalGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(originalRatios))
		require.NoError(t, types.LoadFromJsonString(special, originalSpecial))
	})
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"public":"Public","restricted":"Restricted","unpriced":"Unpriced","auto":"Auto"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"public":0.25,"restricted":1,"auto":1,"private-pool":1,"企业客户-demo":1,"企业客户-other":1}`))
	require.NoError(t, types.LoadFromJsonString(special, `{"企业客户-demo":{"-:restricted":"","+:private-pool":"Private"}}`))

	config, err := buildUserGroupConfig(user.Id)
	require.NoError(t, err)
	assert.Equal(t, map[string]float64{"public": 0.25}, config.AvailableGroupRatios)
}

func TestUpdateUserGroupConfigReplacesOnlyTheSelectedUserGroup(t *testing.T) {
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Option{}, &model.Ability{}))
	previousMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = previousMemoryCacheEnabled })

	originalDiscounts := ratio_setting.GroupGroupRatio2JSONString()
	originalModelDiscounts := ratio_setting.GroupGroupModelRatio2JSONString()
	originalRateLimits := setting.ModelRequestRateLimitGroup2JSONString()
	originalSpecialGroups := ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup.MarshalJSONString()
	common.OptionMapRWMutex.Lock()
	originalOptionMap := common.OptionMap
	common.OptionMap = make(map[string]string)
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(originalDiscounts))
		require.NoError(t, ratio_setting.UpdateGroupGroupModelRatioByJSONString(originalModelDiscounts))
		require.NoError(t, setting.UpdateModelRequestRateLimitGroupByJSONString(originalRateLimits))
		require.NoError(t, types.LoadFromJsonString(ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup, originalSpecialGroups))
		common.OptionMapRWMutex.Lock()
		common.OptionMap = originalOptionMap
		common.OptionMapRWMutex.Unlock()
	})

	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{"other":{"default":0.95},"customer":{"old":0.8}}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupModelRatioByJSONString(`{"other":{"default":{"gpt-5":0.9}},"customer":{"old":{"public-old":0.8}}}`))
	require.NoError(t, setting.UpdateModelRequestRateLimitGroupByJSONString(`{"other":[1,1,1],"customer":[2,2,2]}`))
	require.NoError(t, types.LoadFromJsonString(ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup, `{"customer":{"+:vip":"VIP"}}`))

	root := model.User{Username: "root-config-test", Role: common.RoleRootUser, Group: "default", Status: common.UserStatusEnabled, AffCode: "root-config-aff"}
	target := model.User{Username: "customer-config-test", Role: common.RoleCommonUser, Group: "customer", Status: common.UserStatusEnabled, AuthVersion: 1, AffCode: "customer-config-aff"}
	require.NoError(t, db.Create(&root).Error)
	require.NoError(t, db.Create(&target).Error)
	now := time.Now().Unix()
	require.NoError(t, db.Create(&model.UserSession{
		SID: "customer-config-session", UserID: target.Id, Version: 1, UserAuthVersion: 1,
		Status: model.UserSessionStatusActive, RefreshHash: "refresh-hash", LoginMethod: "password",
		LastActiveAt: now, ExpiresAt: now + 3600,
	}).Error)

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(target.Id)}}
	initial, err := buildUserGroupConfig(target.Id)
	require.NoError(t, err)
	assert.Equal(t, "企业客户-"+target.Username, initial.DedicatedGroupName)
	assert.False(t, initial.IsDedicatedGroup)
	ctx.Request = httptest.NewRequest(http.MethodPut, "/api/user/group-config", strings.NewReader(fmt.Sprintf(`{
  "group":"customer",
  "revision":%q,
  "discounts":{"default":0.7,"vip":0.6},
  "model_discounts":{"default":{"public-a":0.25,"public-free":0},"vip":{"public-a":0.75}},
  "rate_limit_enabled":true,
  "rate_limit":{"limits":[10,8,5000],"models":{"gpt-5":{"rpm":3,"tpm":1000}}}
}`, initial.Revision)))
	ctx.Set("id", root.Id)
	ctx.Set("role", common.RoleRootUser)

	UpdateUserGroupConfig(ctx)

	assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.JSONEq(t, `{"other":{"default":0.95},"customer":{"default":0.7,"vip":0.6}}`, ratio_setting.GroupGroupRatio2JSONString())
	assert.JSONEq(t, `{"other":[1,1,1],"customer":{"limits":[10,8,5000],"models":{"gpt-5":{"rpm":3,"tpm":1000}}}}`, setting.ModelRequestRateLimitGroup2JSONString())

	var options []model.Option
	require.NoError(t, db.Where(clause.IN{Column: clause.Column{Name: "key"}, Values: []any{"GroupGroupRatio", "ModelRequestRateLimitGroup", ratio_setting.GroupGroupModelRatioOptionKey}}).Find(&options).Error)
	require.Len(t, options, 3)
	stored := make(map[string]string, len(options))
	for _, option := range options {
		stored[option.Key] = option.Value
	}
	assert.JSONEq(t, ratio_setting.GroupGroupRatio2JSONString(), stored["GroupGroupRatio"])
	assert.JSONEq(t, setting.ModelRequestRateLimitGroup2JSONString(), stored["ModelRequestRateLimitGroup"])
	assert.JSONEq(t, `{"other":{"default":{"gpt-5":0.9}},"customer":{"default":{"public-a":0.25,"public-free":0},"vip":{"public-a":0.75}}}`, stored[ratio_setting.GroupGroupModelRatioOptionKey])

	configured, err := buildUserGroupConfig(target.Id)
	require.NoError(t, err)
	stalePolicyRecorder := httptest.NewRecorder()
	stalePolicyContext, _ := gin.CreateTestContext(stalePolicyRecorder)
	stalePolicyContext.Params = gin.Params{{Key: "id", Value: strconv.Itoa(target.Id)}}
	stalePolicyContext.Request = httptest.NewRequest(http.MethodPut, "/api/user/group-config", strings.NewReader(fmt.Sprintf(`{"group":"customer","revision":%q,"discounts":{},"rate_limit_enabled":false,"rate_limit":{"limits":[0,1,0]}}`, initial.Revision)))
	UpdateUserGroupConfig(stalePolicyContext)
	assert.Equal(t, http.StatusConflict, stalePolicyRecorder.Code)
	assert.JSONEq(t, `{"other":{"default":0.95},"customer":{"default":0.7,"vip":0.6}}`, ratio_setting.GroupGroupRatio2JSONString())

	previousAuthVersion := target.AuthVersion
	createdRecorder := httptest.NewRecorder()
	createdContext, _ := gin.CreateTestContext(createdRecorder)
	createdContext.Params = gin.Params{{Key: "id", Value: strconv.Itoa(target.Id)}}
	createdContext.Request = httptest.NewRequest(http.MethodPost, "/api/user/group-config/dedicated", strings.NewReader(fmt.Sprintf(`{"group":"customer","revision":%q}`, configured.Revision)))
	createdContext.Set("id", root.Id)
	createdContext.Set("role", common.RoleRootUser)

	CreateDedicatedUserGroup(createdContext)

	assert.Equal(t, http.StatusOK, createdRecorder.Code, createdRecorder.Body.String())
	updatedUser, err := model.GetUserById(target.Id, false)
	require.NoError(t, err)
	assert.Equal(t, "企业客户-"+target.Username, updatedUser.Group)
	createdConfig, err := buildUserGroupConfig(target.Id)
	require.NoError(t, err)
	assert.True(t, createdConfig.IsDedicatedGroup)
	assert.Equal(t, configured.ModelDiscounts, createdConfig.ModelDiscounts)
	assert.Equal(t, map[string]map[string]float64{"default": {"public-a": 0.25, "public-free": 0}, "vip": {"public-a": 0.75}}, createdConfig.ModelDiscounts)
	cloned := ratio_setting.GetUserGroupModelRatios(updatedUser.Group)
	cloned["default"]["public-a"] = 9
	assert.Equal(t, 0.25, ratio_setting.GetUserGroupModelRatios(updatedUser.Group)["default"]["public-a"], "returned maps must not mutate persisted contracts")
	assert.Equal(t, 0.25, ratio_setting.GetUserGroupModelRatios("customer")["default"]["public-a"])
	assert.Greater(t, updatedUser.AuthVersion, previousAuthVersion)
	var session model.UserSession
	require.NoError(t, db.First(&session, "sid = ?", "customer-config-session").Error)
	assert.Equal(t, model.UserSessionStatusRevoked, session.Status)
	assert.JSONEq(t, `{"other":{"default":0.95},"customer":{"default":0.7,"vip":0.6},"企业客户-customer-config-test":{"default":0.7,"vip":0.6}}`, ratio_setting.GroupGroupRatio2JSONString())
	assert.JSONEq(t, `{"other":[1,1,1],"customer":{"limits":[10,8,5000],"models":{"gpt-5":{"rpm":3,"tpm":1000}}},"企业客户-customer-config-test":{"limits":[10,8,5000],"models":{"gpt-5":{"rpm":3,"tpm":1000}}}}`, setting.ModelRequestRateLimitGroup2JSONString())
	assert.JSONEq(t, `{"customer":{"+:vip":"VIP"},"企业客户-customer-config-test":{"+:vip":"VIP"}}`, ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup.MarshalJSONString())
	assert.False(t, ratio_setting.ContainsGroupRatio(updatedUser.Group))
	assert.Equal(t, 0.7, service.GetUserGroupRatio(updatedUser.Group, "default"))
	rpm, success, tpm, windowSeconds := setting.ResolveGroupModelRateLimit(updatedUser.Group, "gpt-5")
	assert.Equal(t, 3, rpm)
	assert.Zero(t, success)
	assert.Equal(t, 1000, tpm)
	assert.Equal(t, int64(60), windowSeconds)

	staleRecorder := httptest.NewRecorder()
	staleContext, _ := gin.CreateTestContext(staleRecorder)
	staleContext.Params = gin.Params{{Key: "id", Value: strconv.Itoa(target.Id)}}
	staleContext.Request = httptest.NewRequest(http.MethodPut, "/api/user/group-config", strings.NewReader(fmt.Sprintf(`{"group":"customer","revision":%q,"discounts":{},"rate_limit_enabled":false,"rate_limit":{"limits":[0,1,0]}}`, configured.Revision)))
	UpdateUserGroupConfig(staleContext)
	assert.Equal(t, http.StatusConflict, staleRecorder.Code)

	rootConfig, err := buildUserGroupConfig(root.Id)
	require.NoError(t, err)
	rootRecorder := httptest.NewRecorder()
	rootContext, _ := gin.CreateTestContext(rootRecorder)
	rootContext.Params = gin.Params{{Key: "id", Value: strconv.Itoa(root.Id)}}
	rootContext.Request = httptest.NewRequest(http.MethodPost, "/api/user/group-config/dedicated", strings.NewReader(fmt.Sprintf(`{"group":"default","revision":%q}`, rootConfig.Revision)))
	CreateDedicatedUserGroup(rootContext)
	assert.Equal(t, http.StatusBadRequest, rootRecorder.Code)
}

func TestUserGroupModelDiscountConfigurationContracts(t *testing.T) {
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Option{}, &model.Ability{}))
	oldDiscounts := ratio_setting.GroupGroupRatio2JSONString()
	oldModels := ratio_setting.GroupGroupModelRatio2JSONString()
	oldRates := setting.ModelRequestRateLimitGroup2JSONString()
	common.OptionMapRWMutex.Lock()
	oldOptions := common.OptionMap
	common.OptionMap = map[string]string{}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(oldDiscounts))
		require.NoError(t, ratio_setting.UpdateGroupGroupModelRatioByJSONString(oldModels))
		require.NoError(t, setting.UpdateModelRequestRateLimitGroupByJSONString(oldRates))
		common.OptionMapRWMutex.Lock()
		common.OptionMap = oldOptions
		common.OptionMapRWMutex.Unlock()
	})
	baseline := `{"customer":{"default":{"public-a":0.123456789,"public-free":0}},"other":{"default":{"public-a":0.9}}}`
	require.NoError(t, model.UpdateOption(ratio_setting.GroupGroupModelRatioOptionKey, baseline))
	user := model.User{Username: "discount-contract", Group: "customer", Status: common.UserStatusEnabled, Quota: 1_000}
	require.NoError(t, db.Create(&user).Error)
	initial, err := buildUserGroupConfig(user.Id)
	require.NoError(t, err)
	for _, invalid := range []string{
		`{"default":{"public-a":-0.1}}`, `{"default":{"public-a":null}}`, `{"default":null}`,
		`{"":{"public-a":0.2}}`, `{"default":{" public-a":0.2}}`, `{"default":{"__proto__":0.2}}`,
		`{"default":{"public-a":1e309}}`, fmt.Sprintf(`{"default":{%q:0.2}}`, strings.Repeat("m", 256)),
	} {
		t.Run("reject-"+invalid, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(user.Id)}}
			ctx.Request = httptest.NewRequest(http.MethodPut, "/api/user/group-config", strings.NewReader(fmt.Sprintf(`{"group":"customer","revision":%q,"discounts":{},"model_discounts":%s,"rate_limit_enabled":false}`, initial.Revision, invalid)))
			UpdateUserGroupConfig(ctx)
			assert.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
			assert.JSONEq(t, baseline, ratio_setting.GroupGroupModelRatio2JSONString())
			var stored model.Option
			require.NoError(t, db.Where(&model.Option{Key: ratio_setting.GroupGroupModelRatioOptionKey}).First(&stored).Error)
			assert.JSONEq(t, baseline, stored.Value)
			assert.JSONEq(t, oldDiscounts, ratio_setting.GroupGroupRatio2JSONString(), "invalid model policy must not partially save other discounts")
		})
	}
	for _, raw := range []string{`null`, `{"customer":null}`, `{"customer":{"default":null}}`, `{"customer":{"default":{"public-a":null}}}`} {
		require.Error(t, model.UpdateOption(ratio_setting.GroupGroupModelRatioOptionKey, raw))
		assert.JSONEq(t, baseline, ratio_setting.GroupGroupModelRatio2JSONString())
	}
	// An older client may omit model_discounts. Only an explicit empty object
	// clears this user's group; unrelated groups remain untouched.
	for _, step := range []struct{ name, modelField, want string }{
		{"old-client", "", baseline},
		{"replace", `,"model_discounts":{"default":{"public-a":0.25,"public-free":0},"vip":{"public-a":0.75}}`, `{"customer":{"default":{"public-a":0.25,"public-free":0},"vip":{"public-a":0.75}},"other":{"default":{"public-a":0.9}}}`},
		{"clear", `,"model_discounts":{}`, `{"other":{"default":{"public-a":0.9}}}`},
	} {
		t.Run(step.name, func(t *testing.T) {
			current, err := buildUserGroupConfig(user.Id)
			require.NoError(t, err)
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(user.Id)}}
			ctx.Request = httptest.NewRequest(http.MethodPut, "/api/user/group-config", strings.NewReader(fmt.Sprintf(`{"group":"customer","revision":%q,"discounts":{},"rate_limit_enabled":false%s}`, current.Revision, step.modelField)))
			UpdateUserGroupConfig(ctx)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			assert.JSONEq(t, step.want, ratio_setting.GroupGroupModelRatio2JSONString())
			var stored model.Option
			require.NoError(t, db.Where(&model.Option{Key: ratio_setting.GroupGroupModelRatioOptionKey}).First(&stored).Error)
			assert.JSONEq(t, step.want, stored.Value)
			var response struct {
				Success bool                    `json:"success"`
				Data    userGroupConfigResponse `json:"data"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			assert.True(t, response.Success)
			expected, err := ratio_setting.ParseGroupGroupModelRatios(step.want)
			require.NoError(t, err)
			if step.name == "clear" {
				assert.Empty(t, response.Data.ModelDiscounts)
			} else {
				assert.Equal(t, expected["customer"], response.Data.ModelDiscounts)
			}
			if step.name == "replace" {
				assert.NotEqual(t, current.Revision, response.Data.Revision, "model policy must participate in optimistic concurrency")
			}
		})
	}
}

func TestCustomerFixedPriceDatabaseMatrix(t *testing.T) {
	const source = `
export const meta = {apiVersion:1,key:"fixed-price-test",name:"Fixed price test",version:"1.0.0",author:{name:"Test"},models:["movie","photo"],fetchMode:"per_task",usageSchema:{
  seconds:{type:"number",unit:"second",description:"Video generation unit price"},
  resolution:{enum:["720P","1080P"]},audio:{type:"boolean"}
},usageProfiles:[{models:["photo"],schema:{
  image_count:{type:"number",unit:"count",description:"Image generation unit price"},
  output_image_type:{enum:["qima_output_1k","qima_output_2k"]}
}}]};
export function buildSubmitRequest(){return {}}
export function parseSubmitResponse(){return {}}
export function buildQueryRequest(){return {}}
export function parseTaskResult(){return {}}
`
	_, err := jsplugin.DefaultRegistry.Register(source, jsplugin.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, jsplugin.DefaultRegistry.Unregister("fixed-price-test")) })
	movie := model.CustomerPriceSchema("movie")
	require.Len(t, movie, 2)
	assert.Equal(t, []string{"false", "true"}, movie["audio"].Enum)
	assert.Equal(t, []string{"720P", "1080P"}, movie["resolution"].Enum)
	photo := model.CustomerPriceSchema("photo")
	require.Len(t, photo, 1)
	assert.Equal(t, []string{"qima_output_1k", "qima_output_2k"}, photo["output_image_type"].Enum)
	for _, dialect := range []struct{ kind, env string }{{"sqlite", ""}, {"mysql", "TEST_MYSQL_DSN"}, {"postgres", "TEST_POSTGRES_DSN"}} {
		t.Run(dialect.kind, func(t *testing.T) {
			if dialect.env != "" && os.Getenv(dialect.env) == "" {
				t.Skip("set " + dialect.env + " to run this database")
			}
			db := modelManagementDB(t, dialect.kind, os.Getenv(dialect.env))
			prev, err := common.Marshal(ratio_setting.CustomerModelPricesCopy())
			require.NoError(t, err)
			rates := setting.ModelRequestRateLimitGroup2JSONString()
			t.Cleanup(func() {
				require.NoError(t, ratio_setting.UpdateCustomerModelPrices(string(prev)))
				require.NoError(t, setting.UpdateModelRequestRateLimitGroupByJSONString(rates))
			})
			require.NoError(t, model.UpdateOption(ratio_setting.CustomerPricesOptionKey, `{"other":{"default":{"movie":{"price":8,"unit":"second"}}}}`))
			user := model.User{Username: "fixed-price-test", Group: "customer", Status: common.UserStatusEnabled}
			require.NoError(t, db.Create(&user).Error)
			initial, err := buildUserGroupConfig(user.Id)
			require.NoError(t, err)
			save := func(revision, ratioModel, prices string) *httptest.ResponseRecorder {
				rec := httptest.NewRecorder()
				ctx, _ := gin.CreateTestContext(rec)
				ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(user.Id)}}
				payload := fmt.Sprintf(`{"group":"customer","revision":%q,"discounts":{"default":0.8},"model_discounts":{"default":{%q:0.3}}%s}`, revision, ratioModel, prices)
				ctx.Request = httptest.NewRequest(http.MethodPut, "/api/user/group-config", strings.NewReader(payload))
				UpdateUserGroupConfig(ctx)
				return rec
			}
			for _, invalid := range []string{
				`{"default":{"movie":{"unit":"second","price":0.2,"tiers":[{"when":{"resolution":"1080P","audio":"true","mode":"pro"},"price":1}]}}}`,
				`null`, `{"default":{"movie":{"unit":"second"}}}`,
				`{"default":{"movie":{"unit":"second","tiers":[]}}}`,
				`{"default":{"movie":{"unit":"second","tiers":[{"when":{"resolution":"720P","audio":"true"},"unit":"request","price":0.1}]}}}`,
				`{"default":{"movie":{"unit":"second","price":-1}}}`,
				`{"default":{"movie":{"unit":"token","price":0.2}}}`,
				`{"default":{"text":{"unit":"request","price":0.1}}}`,
				`{"default":{"movie":{"unit":"second","price":0.2,"tiers":[{"when":{"resolution":"720P"},"price":0}]}}}`,
				`{"default":{"movie":{"unit":"second","price":0.2,"tiers":[{"when":{"resolution":"360P","audio":"true"},"price":1}]}}}`,
				`{"default":{"movie":{"unit":"second","price":0.2,"tiers":[{"when":{"resolution":"720P","audio":"true"},"price":1},{"when":{"audio":"true","resolution":"720P"},"price":0}]}}}`,
			} {
				rec := save(initial.Revision, "text", `,"model_prices":`+invalid)
				require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			}
			const valid = `,"model_prices":{"default":{"movie":{"price":0.2,"unit":"second","tiers":[{"when":{"resolution":"1080P","audio":"true"},"price":0.6},{"when":{"resolution":"720P","audio":"false"},"price":0}]},"photo":{"price":1.25,"unit":"image","tiers":[{"when":{"output_image_type":"qima_output_2k"},"price":2}]}}}`
			rec := save(initial.Revision, "text", valid)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			var response struct {
				Success bool                    `json:"success"`
				Data    userGroupConfigResponse `json:"data"`
			}
			require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &response))
			require.True(t, response.Success, rec.Body.String())
			assert.NotEqual(t, initial.Revision, response.Data.Revision)
			require.Len(t, response.Data.ModelPrices["default"]["movie"].Tiers, 2)
			var stored model.Option
			require.NoError(t, db.Where(&model.Option{Key: ratio_setting.CustomerPricesOptionKey}).First(&stored).Error)
			require.NoError(t, ratio_setting.UpdateCustomerModelPrices(stored.Value))
			quote := ratio_setting.CaptureCustomerModelPrices("customer", "movie")["default"][""]
			image := ratio_setting.CaptureCustomerModelPrices("customer", "photo")["default"][""]
			for _, tc := range []struct {
				row   ratio_setting.GroupModelPrice
				facts map[string]any
				want  float64
			}{
				{quote, map[string]any{"resolution": "1080p", "audio": true}, 0.6},
				{quote, map[string]any{"resolution": "1080p", "audio": false}, 0.2},
				{quote, map[string]any{"resolution": "720p", "audio": false}, 0},
				{image, map[string]any{"output_image_type": "qima_output_2k", "image_count": 3.0}, 2},
			} {
				price, matched := tc.row.ResolveTier(tc.facts)
				require.True(t, matched)
				assert.Equal(t, tc.want, price.Price)
			}
			assert.Equal(t, http.StatusConflict, save(initial.Revision, "text", `,"model_prices":{}`).Code)
			assert.Equal(t, http.StatusBadRequest, save(response.Data.Revision, "movie", "").Code)
			assert.Equal(t, http.StatusOK, save(response.Data.Revision, "text", "").Code)
			assert.Equal(t, quote, ratio_setting.CaptureCustomerModelPrices("customer", "movie")["default"][""])
			// Clearing only the base must survive a database round trip without
			// turning other combinations into an implicit zero-price contract.
			rec = save(response.Data.Revision, "text", `,"model_prices":{"default":{"movie":{"unit":"second","tiers":[{"when":{"resolution":"720P","audio":"true"},"price":0}]}}}`)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.NoError(t, db.Where(&model.Option{Key: ratio_setting.CustomerPricesOptionKey}).First(&stored).Error)
			require.NoError(t, ratio_setting.UpdateCustomerModelPrices(stored.Value))
			partial, err := buildUserGroupConfig(user.Id)
			require.NoError(t, err)
			assert.Nil(t, partial.ModelPrices["default"]["movie"].Price)
			row := ratio_setting.CaptureCustomerModelPrices("customer", "movie")["default"][""]
			free, matched := row.ResolveTier(map[string]any{"resolution": "720p", "audio": true})
			require.True(t, matched)
			assert.Zero(t, free.Price)
			_, matched = row.ResolveTier(map[string]any{"resolution": "1080p", "audio": true})
			assert.False(t, matched)
			assert.Equal(t, http.StatusOK, save(partial.Revision, "text", `,"model_prices":{}`).Code)
			assert.Empty(t, ratio_setting.GetCustomerGroupPrices("customer"))
			assert.Equal(t, 8.0, ratio_setting.CaptureCustomerModelPrices("other", "movie")["default"][""].Price)
		})
	}
}
