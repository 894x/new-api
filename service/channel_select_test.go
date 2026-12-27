package service

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	hostdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/dynamicrouting"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	kitdto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/dynamic_routing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestParameterPolicyGroupStorage(t *testing.T) {
	saved := common.GetDiskCacheConfig()
	t.Cleanup(func() { common.SetDiskCacheConfig(saved) })
	common.SetDiskCacheConfig(common.DiskCacheConfig{Enabled: true, Path: t.TempDir(), ThresholdMB: 1, MaxSizeMB: 64})
	initial := common.GetDiskCacheStats()
	t.Cleanup(func() {
		assert.Equal(t, initial.ActiveDiskFiles, common.GetDiskCacheStats().ActiveDiskFiles)
	})
	const name = "test-storage"
	original := []byte(`{"model":"test-storage","input":"start","payload":"` + strings.Repeat("a", 1<<20) + `"}`)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", bytes.NewReader(original))
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyUserId, 7)
	defer common.CleanupBodyStorage(c)
	policy := &model.ParameterPolicyRelease{Model: model.ModelRequestPolicy{Model: name, PolicyVersion: 2}, Users: map[int][]model.UserRequestPolicy{}, Channels: map[int]model.ChannelParameterPolicy{
		3: {PolicyVersion: 2, UpstreamModel: name, ParameterCapabilities: &kitdto.ParameterCapabilityConfig{Defaults: map[string]kitdto.ParameterCapability{
			kitdto.ParameterCapabilityRequestBodySizeBytes: {Max: new(float64(len(original))), ParticipateInSelection: new(true)},
		}}},
	}}
	for _, group := range []string{"one", "two", "three"} {
		policy.Users[7] = append(policy.Users[7], model.UserRequestPolicy{RoutingGroup: group, ModelRequestPolicy: model.ModelRequestPolicy{
			Model: name, PolicyVersion: 2, ParamOverride: map[string]any{"operations": []any{map[string]any{"mode": "append", "path": "input", "value": group}}},
		}})
	}
	validations := 0
	state, err := StartParameterPolicy(c, policy, name, original, func(c *gin.Context) error { validations++; return nil })
	require.NoError(t, err)
	defer state.Close(c)
	for _, group := range []string{"one", "two", "three", "one", "three"} {
		require.NoError(t, state.BindSelected(c, group, &model.Channel{Id: 3}, name))
		data, err := io.ReadAll(c.Request.Body)
		require.NoError(t, err)
		assert.Equal(t, "start"+group, gjson.GetBytes(data, "input").String())
		assert.Equal(t, int64(len(data)), c.Request.ContentLength)
		observed, _ := common.GetContextKeyType[[]byte](c, constant.ContextKeySelectionRequestBody)
		assert.True(t, bytes.Equal(data, observed))
		var decoded struct {
			Input string `json:"input"`
		}
		require.NoError(t, common.UnmarshalBodyReusable(c, &decoded))
		assert.Equal(t, "start"+group, decoded.Input)
	}
	assert.Equal(t, 4, validations, "validate the original and each normalized group only once")
	assert.Equal(t, "start", gjson.GetBytes(original, "input").String())
	assert.Equal(t, initial.ActiveDiskFiles+4, common.GetDiskCacheStats().ActiveDiskFiles)
}

func TestParameterPolicyAutoVideoEvaluatesGroupsInOrder(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	require.NoError(t, db.AutoMigrate(&model.UserGroupChannelRoutingOverride{}, &model.UserRoutingStrategy{}, &model.VideoRoutingPool{}, &model.Option{}))
	const name = "auto-video"
	createChannelSelectAutoGroupsChannel(t, db, 71, "default", name)
	createChannelSelectAutoGroupsChannel(t, db, 72, "vip", name)
	model.InitChannelCache()
	release := &model.ParameterPolicyRelease{
		Model: model.ModelRequestPolicy{Model: name, PolicyVersion: 2},
		Channels: map[int]model.ChannelParameterPolicy{
			71: {PolicyVersion: 2, UpstreamModel: name}, 72: {PolicyVersion: 2, UpstreamModel: name},
		},
		Users: map[int][]model.UserRequestPolicy{42: {{RoutingGroup: "vip", ModelRequestPolicy: model.ModelRequestPolicy{
			Model: name, PolicyVersion: 2, ParamOverride: map[string]any{"operations": []any{
				map[string]any{"mode": "return_error", "value": map[string]any{"message": "VIP rule", "status_code": 422}},
			}},
		}}}},
	}
	require.NoError(t, release.Validate())
	saved := common.OptionMap
	common.OptionMap = make(map[string]string)
	_, revision, err := model.GetGroupModelAccess()
	require.NoError(t, err)
	t.Cleanup(func() {
		value := saved[model.GroupModelAccessOptionKey]
		if value == "" {
			value = "{}"
		}
		config, err := model.ParseGroupModelAccess(value)
		assert.NoError(t, err)
		_, err = model.SaveGroupModelAccess(config, revision)
		assert.NoError(t, err)
		common.OptionMap = saved
	})
	for _, tc := range []struct {
		name, token, matrix string
		groups              []string
		wantError           int
	}{
		{"first group succeeds", "auto", `{}`, []string{"default", "vip"}, 0},
		{"first group explicitly rejects", "auto", `{}`, []string{"vip", "default"}, 422},
		{"unauthorized first group", "auto", `{"vip":[]}`, []string{"vip", "default"}, 0},
		{"fixed group denied", "vip", `{"vip":[]}`, nil, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config, err := model.ParseGroupModelAccess(tc.matrix)
			require.NoError(t, err)
			revision, err = model.SaveGroupModelAccess(config, revision)
			require.NoError(t, err)
			body := []byte(`{"model":"auto-video","resolution":"720p","prompt":"sample"}`)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", bytes.NewReader(body))
			c.Request.Header.Set("Content-Type", gin.MIMEJSON)
			common.SetContextKey(c, constant.ContextKeyUserId, 42)
			common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
			common.SetContextKey(c, constant.ContextKeyUsingGroup, tc.token)
			common.SetContextKey(c, constant.ContextKeyTokenGroup, tc.token)
			common.SetContextKey(c, constant.ContextKeyTokenAutoGroups, tc.groups)
			defer common.CleanupBodyStorage(c)
			require.NoError(t, PrepareVideoRouting(c, name, body))
			state, err := StartParameterPolicy(c, release, name, body, nil)
			require.NoError(t, err)
			defer state.Close(c)
			channel, group, failure := SelectChannelForRequest(c, name, &RetryParam{Ctx: c, ModelName: name, TokenGroup: tc.token, RequestPath: "/v1/videos"})
			if tc.wantError != 0 {
				require.NotNil(t, failure)
				assert.Equal(t, tc.wantError, failure.StatusCode)
				assert.Nil(t, channel)
				return
			}
			require.Nil(t, failure)
			require.NotNil(t, channel)
			assert.Equal(t, "default", group)
			assert.Equal(t, 71, channel.Id)
		})
	}
}

func TestParameterPolicyMultipartGroupIsolation(t *testing.T) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	require.NoError(t, writer.WriteField("model", "upload"))
	require.NoError(t, writer.WriteField("tag", "red"))
	require.NoError(t, writer.WriteField("tag", "blue"))
	part, err := writer.CreateFormFile("image", "image.png")
	require.NoError(t, err)
	_, err = part.Write([]byte{0, 1, 2, 3})
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	original := bytes.Clone(buffer.Bytes())
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/images/edits", bytes.NewReader(original))
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())
	common.SetContextKey(c, constant.ContextKeyUserId, 7)
	storage, err := common.GetBodyStorage(c)
	require.NoError(t, err)
	defer common.CleanupBodyStorage(c)
	fields, err := FormPolicyFields(storage, writer.FormDataContentType())
	require.NoError(t, err)
	release := &model.ParameterPolicyRelease{Model: model.ModelRequestPolicy{Model: "upload", PolicyVersion: 2}, Channels: map[int]model.ChannelParameterPolicy{4: {PolicyVersion: 2, UpstreamModel: "upload"}}, Users: map[int][]model.UserRequestPolicy{7: {
		{RoutingGroup: "a", ModelRequestPolicy: model.ModelRequestPolicy{Model: "upload", PolicyVersion: 2, ParamOverride: map[string]any{"n": 2.0}}},
		{RoutingGroup: "invalid", ModelRequestPolicy: model.ModelRequestPolicy{Model: "upload", PolicyVersion: 2, ParamOverride: map[string]any{"image": "not-a-file"}}},
	}}}
	state, err := StartParameterPolicy(c, release, "upload", fields, nil)
	require.NoError(t, err)
	defer state.Close(c)
	for _, group := range []string{"a", "b", "a"} {
		require.NoError(t, state.BindSelected(c, group, &model.Channel{Id: 4}, "upload"))
		form, err := common.ParseMultipartFormReusable(c)
		require.NoError(t, err)
		require.Len(t, form.File["image"], 1)
		r, err := form.File["image"][0].Open()
		require.NoError(t, err)
		data, err := io.ReadAll(r)
		require.NoError(t, err)
		require.NoError(t, r.Close())
		require.NoError(t, form.RemoveAll())
		assert.Equal(t, []byte{0, 1, 2, 3}, data)
		assert.Equal(t, []string{"red", "blue"}, form.Value["tag"])
		if group == "a" {
			assert.Equal(t, []string{"2"}, form.Value["n"])
		} else {
			assert.Empty(t, form.Value["n"])
			unchanged, err := io.ReadAll(c.Request.Body)
			require.NoError(t, err)
			assert.Equal(t, original, unchanged)
		}
		c.Request.Header.Set("Content-Type", "multipart/form-data; boundary=previous-channel")
	}
	_, err = state.Group(c, "invalid")
	require.ErrorIs(t, err, ErrParameterPolicyConfiguration)
}

func TestUserChannelRoutingOverridesAllSelectionPaths(t *testing.T) {
	for _, cacheEnabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("cache_%t", cacheEnabled), func(t *testing.T) {
			db := setupChannelSelectAutoGroupsTest(t)
			common.MemoryCacheEnabled = cacheEnabled
			configureDynamicRoutingForTest(t, true)
			require.NoError(t, db.AutoMigrate(&model.UserChannelRoutingOverride{}, &model.UserGroupChannelRoutingOverride{}, &model.UserRoutingStrategy{}))
			createPrioritizedChannelSelectFixture(t, db, 9501, "default,vip", "gpt-5", 100)
			createPrioritizedChannelSelectFixture(t, db, 9502, "default,vip", "gpt-5", 10)
			createPrioritizedChannelSelectFixture(t, db, 9503, "private", "gpt-5", 1000)
			for _, id := range []int{9501, 9502} {
				var channel model.Channel
				require.NoError(t, db.First(&channel, id).Error)
				require.NoError(t, channel.UpdateAbilities(nil))
			}
			require.NoError(t, db.Create(&[]model.UserGroupChannelRoutingOverride{
				{UserChannelRoutingOverride: model.UserChannelRoutingOverride{UserId: 42, Model: "gpt-5", ChannelId: 9501, Priority: common.GetPointer(int64(0))}, RoutingGroup: "default"},
				{UserChannelRoutingOverride: model.UserChannelRoutingOverride{UserId: 42, Model: "gpt-5", ChannelId: 9502, Priority: common.GetPointer(int64(200))}, RoutingGroup: "default"},
			}).Error)
			require.NoError(t, db.Create(&[]model.UserGroupChannelRoutingOverride{
				{UserChannelRoutingOverride: model.UserChannelRoutingOverride{UserId: 42, Model: "gpt-5", ChannelId: 9501, Priority: common.GetPointer(int64(400))}, RoutingGroup: "vip"},
				{UserChannelRoutingOverride: model.UserChannelRoutingOverride{UserId: 42, Model: "gpt-5", ChannelId: 9502, Priority: common.GetPointer(int64(300))}, RoutingGroup: "vip"},
			}).Error)
			model.InitChannelCache()
			affinity := operation_setting.GetChannelAffinitySetting()
			previous := *affinity
			t.Cleanup(func() { *affinity = previous })
			rule := operation_setting.ChannelAffinityRule{Name: t.Name(), ModelRegex: []string{"^gpt-5$"}, SessionMode: "strict",
				KeySources: []operation_setting.ChannelAffinityKeySource{{Type: "request_header", Key: "X-Affinity-Key"}}}
			affinity.Enabled, affinity.Rules = true, []operation_setting.ChannelAffinityRule{rule}
			cacheKey := buildChannelAffinityCacheKeySuffix(rule, "gpt-5", "default", t.Name())
			affinityKey := t.Name()
			require.NoError(t, getChannelAffinityCache().SetWithTTL(cacheKey, 9501, time.Minute))
			t.Cleanup(func() { _, _ = getChannelAffinityCache().DeleteMany([]string{cacheKey}) })
			for _, tc := range []struct {
				name     string
				group    string
				retry    int
				capacity bool
				blocked  bool
				allowed  map[int]struct{}
				want     int
			}{
				{name: "strict_affinity_and_dynamic", want: 9502},
				{name: "retry_next_priority", retry: 1, want: 9501},
				{name: "capacity_uses_user_priority", capacity: true, want: 9502},
				{name: "capacity_spillover", capacity: true, blocked: true, want: 9501},
				{name: "asset_filter_before_priority", allowed: map[int]struct{}{9501: {}}, want: 9501},
				{name: "deny_all_is_not_expanded", allowed: map[int]struct{}{}, want: 0},
				{name: "scoped_priority_precedes_dynamic", group: "vip", want: 9501},
				{name: "scoped_retry_priority", group: "vip", retry: 1, want: 9502},
				{name: "scoped_capacity_spillover", group: "vip", capacity: true, blocked: true, want: 9502},
			} {
				t.Run(tc.name, func(t *testing.T) {
					group := tc.group
					if group == "" {
						group = "default"
					}
					c, _ := gin.CreateTestContext(httptest.NewRecorder())
					c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
					c.Request.Header.Set("X-Affinity-Key", affinityKey)
					common.SetContextKey(c, constant.ContextKeyUserId, 42)
					common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
					common.SetContextKey(c, constant.ContextKeyUsingGroup, group)
					param := &RetryParam{Ctx: c, ModelName: "gpt-5", TokenGroup: group, DynamicRoutingEligible: true, Retry: &tc.retry, AllowedChannelIds: tc.allowed}
					if tc.capacity {
						param.Capacity = &ChannelCapacityState{eligible: map[int]struct{}{}, blocked: map[int]struct{}{}}
						if tc.blocked {
							blocked := 9502
							if group == "vip" {
								blocked = 9501
							}
							param.Capacity.blocked[blocked] = struct{}{}
						}
					}
					selected, _, selectErr := SelectChannelForRequest(c, "gpt-5", param)
					if tc.want == 0 {
						require.NotNil(t, selectErr)
						assert.Nil(t, selected)
						return
					}
					require.Nil(t, selectErr)
					require.NotNil(t, selected)
					assert.Equal(t, tc.want, selected.Id)
				})
			}
			// Pausing is also enforced on fixed channels and post-selection checks.
			require.NoError(t, db.Model(&model.UserGroupChannelRoutingOverride{}).Where("user_id = ? AND channel_id = ? AND routing_group = ?", 42, 9502, "default").Update("disabled", true).Error)
			c := newChannelSelectContext()
			common.SetContextKey(c, constant.ContextKeyUserId, 42)
			common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
			GetChannelConstraints(c).AddPin(hostdto.ChannelPin{ChannelId: 9502, Source: hostdto.PinSourceOriginTask})
			selected, _, selectErr := SelectChannelForRequest(c, "gpt-5", &RetryParam{Ctx: c, ModelName: "gpt-5", TokenGroup: "default"})
			assert.Nil(t, selected)
			require.NotNil(t, selectErr)
			assert.Equal(t, "user_channel_disabled", selectErr.Message)
			assert.ErrorIs(t, ValidateSelectedChannelGroupPolicy(c, 9502, "gpt-5"), ErrGroupModelChannelDenied)
			// The user's explicit pool remains effective for subsequent requests.
			common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
			selected, _, err := CacheGetRandomSatisfiedChannel(&RetryParam{Ctx: c, ModelName: "gpt-5", TokenGroup: "default"})
			require.NoError(t, err)
			require.NotNil(t, selected)
			assert.Equal(t, 9501, selected.Id)
		})
	}
}

func TestVideoDeliveryPreferenceDoesNotOverrideStrictAffinity(t *testing.T) {
	for _, tc := range []struct {
		name, mode            string
		supportOnly, banVideo bool
		want                  int
	}{
		{"legacy delivery ranking", "prefer", false, false, 9402},
		{"strict binding", "strict", false, false, 9401},
		{"supported affinity survives a required upload", "prefer", true, false, 9401},
		{"unsupported affinity falls back", "prefer", true, true, 9402},
		{"unsupported strict binding cannot fall back", "strict", true, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupChannelSelectAutoGroupsTest(t)
			configureDynamicRoutingForTest(t, false)
			for _, id := range []int{9401, 9402} {
				createChannelSelectAutoGroupsChannel(t, db, id, "default", "gpt-5")
				var channel model.Channel
				require.NoError(t, db.First(&channel, id).Error)
				channel.SetOtherSettings(kitdto.ChannelOtherSettings{ParameterCapabilities: &kitdto.ParameterCapabilityConfig{
					Defaults: map[string]kitdto.ParameterCapability{"messages.*.content.*.video_url": {
						ParticipateInSelection: common.GetPointer(true),
						Media: &kitdto.MediaCapability{Kind: "video", Formats: map[string]kitdto.MediaFormatCapability{
							"url": {Supported: common.GetPointer(true)}, "base64": {Supported: common.GetPointer(id == 9402)},
						}, Conversions: kitdto.MediaConversions{Base64ToURL: common.GetPointer(true)}},
					}},
				}})
				require.NoError(t, db.Model(&channel).Update("settings", channel.OtherSettings).Error)
			}
			// Make the non-preferred channel win unambiguously if affinity
			// is skipped. Legacy routing also favors its native delivery.
			require.NoError(t, db.Model(&model.Ability{}).Where("channel_id = ?", 9402).Update("priority", 10).Error)
			require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 9402).Update("priority", 10).Error)
			model.InitChannelCache()
			affinity := operation_setting.GetChannelAffinitySetting()
			previous := *affinity
			t.Cleanup(func() { *affinity = previous })
			rule := operation_setting.ChannelAffinityRule{Name: t.Name(), ModelRegex: []string{"^gpt-5$"}, SessionMode: tc.mode,
				KeySources: []operation_setting.ChannelAffinityKeySource{{Type: "request_header", Key: "X-Affinity-Key"}}}
			affinity.Enabled, affinity.Rules = true, []operation_setting.ChannelAffinityRule{rule}
			cacheKey := buildChannelAffinityCacheKeySuffix(rule, "gpt-5", "default", t.Name())
			cache := getChannelAffinityCache()
			require.NoError(t, cache.SetWithTTL(cacheKey, 9401, time.Minute))
			t.Cleanup(func() { _, _ = cache.DeleteMany([]string{cacheKey}) })
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			body := []byte(`{"model":"gpt-5","messages":[{"content":[{"video_url":{"url":"data:video/mp4;base64,AAAA"}}]}]}`)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
			c.Request.Header.Set("Content-Type", gin.MIMEJSON)
			c.Request.Header.Set("X-Affinity-Key", t.Name())
			common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
			common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
			if tc.supportOnly {
				release := &model.ParameterPolicyRelease{
					MediaMode: model.ParameterMediaSupportOnly, Model: model.ModelRequestPolicy{PolicyVersion: 2, Model: "gpt-5"},
					Channels: map[int]model.ChannelParameterPolicy{
						9401: {PolicyVersion: 2, UpstreamModel: "gpt-5",
							ParameterCapabilities: &kitdto.ParameterCapabilityConfig{Defaults: map[string]kitdto.ParameterCapability{
								kitdto.ParameterCapabilityVideoInput: {Supported: new(!tc.banVideo)},
							}},
							ParamOverride: map[string]any{"operations": []any{map[string]any{
								"mode": "convert_media", "kind": "video", "target": "url", "path": "messages.*.content.*.video_url",
							}}},
						},
						9402: {PolicyVersion: 2, UpstreamModel: "gpt-5"},
					},
				}
				require.NoError(t, release.Validate())
				defer common.CleanupBodyStorage(c)
				policy, err := StartParameterPolicy(c, release, "gpt-5", body, nil)
				require.NoError(t, err)
				defer policy.Close(c)
			}
			selected, _, selectionErr := SelectChannelForRequest(c, "gpt-5", &RetryParam{
				Ctx: c, ModelName: "gpt-5", TokenGroup: "default", RequestPath: c.Request.URL.Path,
				RequestBody: body,
			})
			if tc.want == 0 {
				require.NotNil(t, selectionErr)
				assert.Equal(t, "strict_session_binding_unavailable", selectionErr.Message)
				assert.Nil(t, selected)
				return
			}
			require.Nil(t, selectionErr)
			require.NotNil(t, selected)
			assert.Equal(t, tc.want, selected.Id)
		})
	}
}

func TestSelectChannelStrictAffinityPrecedesDynamicRouting(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	resetDynamicRoutingControllerForTest()
	t.Cleanup(resetDynamicRoutingControllerForTest)
	createChannelSelectAutoGroupsChannel(t, db, 9301, "default", "gpt-5")
	createChannelSelectAutoGroupsChannel(t, db, 9302, "default", "gpt-5")
	model.InitChannelCache()
	dynamic := dynamic_routing_setting.GetSetting()
	t.Cleanup(func() { require.NoError(t, dynamic_routing_setting.ReplaceAndSync(dynamic)) })
	enabled := dynamic
	enabled.Enabled = true
	require.NoError(t, dynamic_routing_setting.ReplaceAndSync(enabled))
	affinity := operation_setting.GetChannelAffinitySetting()
	original := *affinity
	t.Cleanup(func() { *affinity = original })
	rule := operation_setting.ChannelAffinityRule{Name: t.Name(), ModelRegex: []string{"^gpt-5$"}, SessionMode: "strict",
		KeySources: []operation_setting.ChannelAffinityKeySource{{Type: "request_header", Key: "X-Affinity-Key"}}}
	affinity.Enabled, affinity.Rules = true, []operation_setting.ChannelAffinityRule{rule}
	cacheKey := buildChannelAffinityCacheKeySuffix(rule, "gpt-5", "default", t.Name())
	cache := getChannelAffinityCache()
	require.NoError(t, cache.SetWithTTL(cacheKey, 9301, time.Minute))
	t.Cleanup(func() { _, _ = cache.DeleteMany([]string{cacheKey}) })
	for _, state := range []string{"available", "recovering", "disabled"} {
		require.NoError(t, cache.SetWithTTL(cacheKey, 9301, time.Minute))
		if state == "recovering" {
			controller, enabled, err := currentDynamicRoutingController(true)
			require.NoError(t, err)
			require.True(t, enabled)
			now := time.Now()
			controller.Observe(dynamicrouting.ObservationKey{ChannelID: 9301, Model: "gpt-5"}, dynamicrouting.Sample{ObservedAt: now, HardFailure: true})
			controller.Select(dynamicrouting.RouteKey{Group: "default", Model: "gpt-5"}, []dynamicrouting.Candidate{{ChannelID: 9301}, {ChannelID: 9302}}, now)
		}
		if state == "disabled" {
			require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 9301).Update("status", common.ChannelStatusManuallyDisabled).Error)
			model.InitChannelCache()
		}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		c.Request.Header.Set("X-Affinity-Key", t.Name())
		common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		selected, _, selectErr := SelectChannelForRequest(c, "gpt-5", &RetryParam{Ctx: c, TokenGroup: "default", ModelName: "gpt-5", DynamicRoutingEligible: true})
		if state == "available" {
			require.Nil(t, selectErr)
			require.NotNil(t, selected)
			assert.Equal(t, 9301, selected.Id)
		} else {
			assert.Nil(t, selected)
			require.NotNil(t, selectErr)
			assert.Equal(t, http.StatusServiceUnavailable, selectErr.StatusCode)
			assert.Equal(t, "strict_session_binding_unavailable", selectErr.Message)
		}
		if state == "recovering" {
			GetChannelConstraints(c).AddPin(hostdto.ChannelPin{ChannelId: 9301, Source: hostdto.PinSourceOriginTask})
			selected, _, selectErr = SelectChannelForRequest(c, "gpt-5", &RetryParam{Ctx: c, TokenGroup: "default", ModelName: "gpt-5", DynamicRoutingEligible: true})
			assert.Nil(t, selected)
			require.NotNil(t, selectErr)
			assert.Equal(t, http.StatusServiceUnavailable, selectErr.StatusCode)
			assert.Equal(t, "channel_recovering", selectErr.Message, "an explicit pin cannot send customer traffic into recovery")
		}
	}
}

func TestPinnedTaskPluginChannelTypesUsesPinnedGenerationIndex(t *testing.T) {
	registry := jsplugin.NewRegistry()
	plugin, err := registry.Register(channelSelectTaskPluginSource("legacy-select", constant.ChannelTypeKling), jsplugin.Options{})
	require.NoError(t, err)

	c, _ := gin.CreateTestContext(nil)
	c.Set(jsplugin.ContextKeyPinnedPlugin, jsplugin.PinnedPlugin{
		Generation: registry.Generation(),
		Plugin:     plugin,
	})

	types, keys := pinnedTaskPluginIdentities(c, "legacy-select")
	assert.Equal(t, []int{constant.ChannelTypeKling}, types)
	assert.Equal(t, []string{"legacy-select"}, keys)
	types, keys = pinnedTaskPluginIdentities(c, "another-plugin")
	assert.Empty(t, types)
	assert.Empty(t, keys)
	types, keys = pinnedTaskPluginIdentities(nil, "legacy-select")
	assert.Empty(t, types)
	assert.Empty(t, keys)
}

func TestPinnedTaskPluginChannelTypesLeavesGenericChannelsKeyed(t *testing.T) {
	registry := jsplugin.NewRegistry()
	plugin, err := registry.Register(channelSelectTaskPluginSource("generic-select", constant.ChannelTypeTaskPlugin), jsplugin.Options{})
	require.NoError(t, err)

	c, _ := gin.CreateTestContext(nil)
	c.Set(jsplugin.ContextKeyPinnedPlugin, jsplugin.PinnedPlugin{
		Generation: registry.Generation(),
		Plugin:     plugin,
	})

	types, keys := pinnedTaskPluginIdentities(c, "generic-select")
	assert.Empty(t, types)
	assert.Equal(t, []string{"generic-select"}, keys)
}

func TestPinnedTaskPluginChannelTypesIncludesSharedEndpointProviders(t *testing.T) {
	registry := jsplugin.NewRegistry()
	_, err := registry.Register(channelSelectEndpointPluginSource("gemini-select", constant.ChannelTypeGemini), jsplugin.Options{})
	require.NoError(t, err)
	_, err = registry.Register(channelSelectEndpointPluginSource("vertex-select", constant.ChannelTypeVertexAi), jsplugin.Options{})
	require.NoError(t, err)
	candidates := registry.Generation().LookupEndpointCandidates("POST", "/v1/responses", "task-model")
	require.Len(t, candidates, 2)

	c, _ := gin.CreateTestContext(nil)
	c.Set(jsplugin.ContextKeyPinnedPlugin, jsplugin.PinnedPlugin{
		Generation: registry.Generation(),
		Plugin:     candidates[0].Plugin,
	})
	c.Set(jsplugin.ContextKeyPinnedEndpoint, jsplugin.PinnedEndpoint{
		Generation: registry.Generation(),
		Plugin:     candidates[0].Plugin,
		Protocol:   candidates[0].Protocol,
		Operation:  candidates[0].Operation,
		Model:      "task-model",
		Candidates: candidates,
	})

	AppendTaskPluginIdentityFilter(c, candidates[0].Plugin.Meta.Key)
	filters := GetChannelConstraints(c).Filters
	require.Len(t, filters, 1)
	assert.Equal(t, []int{constant.ChannelTypeGemini, constant.ChannelTypeVertexAi}, filters[0].TaskPluginChannelTypes)
	assert.Equal(t, []string{"gemini-select", "vertex-select"}, filters[0].TaskPluginKeys)
}

func channelSelectTaskPluginSource(key string, channelType int) string {
	return fmt.Sprintf(`
export const meta = {
  apiVersion: 1,
  key: %q,
  name: %q,
  version: "1.0.0",
  author: {name: "Test"},
  %s
  models: ["task-model"],
  fetchMode: "per_task",
};
export function buildSubmitRequest() { return {}; }
export function parseSubmitResponse() { return {taskId: "task"}; }
export function buildQueryRequest() { return {}; }
export function parseTaskResult() { return {status: "SUCCESS"}; }
`, key, key, channelSelectChannelTypesField(channelType))
}

func channelSelectEndpointPluginSource(key string, channelType int) string {
	return fmt.Sprintf(`
export const meta = {
  apiVersion: 1,
  key: %q,
  name: %q,
  version: "1.0.0",
  author: {name: "Test"},
  %s
  models: ["task-model"],
  fetchMode: "per_task",
  protocols: [{name: "openai_responses", supports: ["stream", "sync", "background"]}],
};
export function buildSubmitRequest() { return {}; }
export function parseSubmitResponse() { return {taskId: "task"}; }
export function buildQueryRequest() { return {}; }
export function parseTaskResult() { return {status: "SUCCESS"}; }
export const protocols = {openai_responses: {
  decodeRequest: function(ctx) { return {kind: "submit", model: "task-model", requestBody: ctx.body.value}; },
  renderEvents: function() { return {events: [], state: null, done: false}; },
  renderFinal: function() { return {output: []}; },
}};
`, key, key, channelSelectChannelTypesField(channelType))
}

func channelSelectChannelTypesField(channelType int) string {
	if channelType <= 0 || channelType == constant.ChannelTypeTaskPlugin {
		return ""
	}
	return fmt.Sprintf("channelTypes: [%d],", channelType)
}

func TestPinnedTaskPluginChannelTypesIncludesCompatibleTypes(t *testing.T) {
	registry := jsplugin.NewRegistry()
	plugin, err := registry.Register(channelSelectCompatiblePluginSource("sora-select", constant.ChannelTypeSora, constant.ChannelTypeOpenAI), jsplugin.Options{})
	require.NoError(t, err)

	c, _ := gin.CreateTestContext(nil)
	c.Set(jsplugin.ContextKeyPinnedPlugin, jsplugin.PinnedPlugin{
		Generation: registry.Generation(),
		Plugin:     plugin,
	})

	types, keys := pinnedTaskPluginIdentities(c, "sora-select")
	assert.Equal(t, []int{constant.ChannelTypeSora, constant.ChannelTypeOpenAI}, types)
	assert.Equal(t, []string{"sora-select"}, keys)
}

func channelSelectCompatiblePluginSource(key string, channelType, compatibleType int) string {
	return fmt.Sprintf(`
export const meta = {
  apiVersion: 1,
  key: %q,
  name: %q,
  version: "1.0.0",
  author: {name: "Test"},
  channelTypes: [%d, %d],
  models: ["task-model"],
  fetchMode: "per_task",
};
export function buildSubmitRequest() { return {}; }
export function parseSubmitResponse() { return {taskId: "task"}; }
export function buildQueryRequest() { return {}; }
export function parseTaskResult() { return {status: "SUCCESS"}; }
`, key, key, channelType, compatibleType)
}

func TestSharedType61IdentityFilterContainsAllCandidateKeys(t *testing.T) {
	registry := jsplugin.NewRegistry()
	for _, key := range []string{"alpha", "beta"} {
		_, err := registry.Register(channelSelectEndpointPluginSource(key, 0), jsplugin.Options{})
		require.NoError(t, err)
	}
	generation := registry.Generation()
	candidates := generation.LookupEndpointCandidates("POST", "/v1/responses", "task-model")
	require.Len(t, candidates, 2)
	c, _ := gin.CreateTestContext(nil)
	c.Set(jsplugin.ContextKeyPinnedEndpoint, jsplugin.PinnedEndpoint{Generation: generation, Plugin: candidates[0].Plugin, Candidates: candidates})
	AppendTaskPluginIdentityFilter(c, "alpha")
	filters := GetChannelConstraints(c).Filters
	require.Len(t, filters, 1)
	assert.Equal(t, "alpha", filters[0].TaskPluginKey)
	assert.Equal(t, []string{"alpha", "beta"}, filters[0].TaskPluginKeys)
	assert.Empty(t, filters[0].TaskPluginChannelTypes)
}

func TestSharedNativeRouteIdentityFilterContainsAllCandidateKeys(t *testing.T) {
	registry := jsplugin.NewRegistry()
	for _, key := range []string{"route-alpha", "route-beta"} {
		_, err := registry.Register(fmt.Sprintf(`
export const meta = {apiVersion: 1, key: %q, name: %q, version: "1.0.0", author: {name: "Test"}, models: ["task-model"], fetchMode: "per_task",
	routes: [{method: "POST", path: "/probe/v1/jobs", type: "submit", decode: "decode", render: "render"}]};
export const native = {decode() { return {}; }, render() { return {}; }};
export function buildSubmitRequest() { return {}; }
export function parseSubmitResponse() { return {}; }
export function buildQueryRequest() { return {}; }
export function parseTaskResult() { return {}; }
`, key, key), jsplugin.Options{})
		require.NoError(t, err)
	}
	generation := registry.Generation()
	candidates := generation.LookupDeclaredRoutes("POST", "/probe/v1/jobs")
	require.Len(t, candidates, 2)
	c, _ := gin.CreateTestContext(nil)
	c.Set(jsplugin.ContextKeyPinnedRoute, jsplugin.PinnedRoute{Generation: generation, Plugin: candidates[0].Plugin, Route: candidates[0].Route, Candidates: candidates})
	AppendTaskPluginIdentityFilter(c, "route-alpha")
	filters := GetChannelConstraints(c).Filters
	require.Len(t, filters, 1)
	assert.Equal(t, "route-alpha", filters[0].TaskPluginKey)
	assert.Equal(t, []string{"route-alpha", "route-beta"}, filters[0].TaskPluginKeys)
}
