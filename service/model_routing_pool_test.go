package service

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupGroupModelChannelPolicyTest(t *testing.T) *gorm.DB {
	t.Helper()
	// Initialize the dialect-specific columns through the normal DB entry point.
	originalDB, originalPath, originalMaster := model.DB, common.SQLitePath, common.IsMasterNode
	originalMainType, originalLogType := common.MainDatabaseType(), common.LogDatabaseType()
	t.Setenv("SQL_DSN", "local")
	t.Setenv("LOG_SQL_DSN", "")
	common.SQLitePath, common.IsMasterNode = filepath.Join(t.TempDir(), "policy.db"), false
	require.NoError(t, model.InitDB())
	bootstrapDB, err := model.DB.DB()
	require.NoError(t, err)
	common.SQLitePath, common.IsMasterNode = originalPath, originalMaster
	t.Cleanup(func() {
		require.NoError(t, bootstrapDB.Close())
		model.DB = originalDB
		common.SetDatabaseTypes(originalMainType, originalLogType)
	})
	db := setupChannelSelectAutoGroupsTest(t)
	createChannelSelectAutoGroupsChannel(t, db, 4101, "vip", "model-a")
	createChannelSelectAutoGroupsChannel(t, db, 4102, "vip", "model-a")
	createChannelSelectAutoGroupsChannel(t, db, 4103, "pool", "model-a")
	createChannelSelectAutoGroupsChannel(t, db, 4104, "vip", "denied")
	// A disallowed high-priority channel must not prevent X from being selected.
	require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 4102).Update("priority", 100).Error)
	require.NoError(t, db.Model(&model.Ability{}).Where("channel_id = ?", 4102).Update("priority", 100).Error)
	pool := model.ModelRoutingPool{RoutingGroup: "vip", Model: "model-a", Mode: model.RoutingModePriority, Channels: []model.ModelRoutingPoolChannel{{ChannelID: 4101, Priority: 0, Weight: 100, Enabled: true}}}
	require.NoError(t, model.SaveModelRoutingPool(&pool, ""))
	model.InitChannelCache()
	return db
}

func TestRoutingPoolEnforcesPublicGroupMembership(t *testing.T) {
	for _, cache := range []bool{true, false} {
		for _, dynamic := range []bool{true, false} {
			t.Run(fmt.Sprintf("cache=%t/dynamic=%t", cache, dynamic), func(t *testing.T) {
				setupGroupModelChannelPolicyTest(t)
				common.MemoryCacheEnabled = cache
				configureDynamicRoutingForTest(t, dynamic)
				ctx := newChannelSelectContext()
				common.SetContextKey(ctx, constant.ContextKeyUsingGroup, "vip")
				param := &RetryParam{Ctx: ctx, TokenGroup: "vip", ModelName: "model-a", RequestPath: "/v1/chat/completions", DynamicRoutingEligible: dynamic}
				channel, group, err := CacheGetRandomSatisfiedChannel(param)
				require.NoError(t, err)
				require.NotNil(t, channel)
				assert.Equal(t, 4101, channel.Id)
				assert.Equal(t, "vip", group, "billing group remains the token group")
				assert.NoError(t, ValidateSelectedChannelGroupPolicy(ctx, 4101, "model-a"))
				assert.ErrorIs(t, ValidateSelectedChannelGroupPolicy(ctx, 4102, "model-a"), ErrGroupModelChannelDenied)
				assert.ErrorIs(t, ValidateSelectedChannelGroupPolicy(ctx, 4103, "model-a"), ErrGroupModelChannelDenied)
				models, err := GetUserGroupsEnabledModels("default", []string{"vip"})
				require.NoError(t, err)
				assert.ElementsMatch(t, []string{"model-a", "denied"}, models, "pool membership does not change public model visibility")
			})
		}
	}
}

func TestRoutingPoolComposesAssetsAutoAndCapacitySpillover(t *testing.T) {
	setupGroupModelChannelPolicyTest(t)
	ctx := newChannelSelectContext()
	common.SetContextKey(ctx, constant.ContextKeyUsingGroup, "auto")
	common.SetContextKey(ctx, constant.ContextKeyTokenAutoGroups, []string{"default", "vip"})
	param := &RetryParam{Ctx: ctx, TokenGroup: "auto", ModelName: "model-a", RequestPath: "/v1/chat/completions", AllowedChannelIds: map[int]struct{}{4101: {}, 4102: {}}}
	channel, group, err := CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Equal(t, 4101, channel.Id)
	assert.Equal(t, "vip", group)
	assert.Len(t, param.AllowedChannelIds, 2, "policy intersection must not mutate the asset constraint")

	param.TokenGroup = "vip"
	param.Capacity = &ChannelCapacityState{blocked: map[int]struct{}{4101: {}}, eligible: map[int]struct{}{}}
	channel, _, err = CacheGetRandomSatisfiedChannel(param)
	assert.Nil(t, channel, "spillover must not escape to channel 4102")
	var capacityErr *ChannelModelCapacityError
	assert.ErrorAs(t, err, &capacityErr)

	param.Capacity = nil
	param.AllowedChannelIds = map[int]struct{}{4102: {}}
	channel, _, err = CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	assert.Nil(t, channel, "an empty intersection must not fall back to unrestricted routing")
}

func TestVideoRoutingRequestTiers(t *testing.T) {
	for _, tc := range []struct{ name, model, body, want string }{
		{"hailuo native small", "MiniMax-Hailuo-02", `{"resolution":"512P"}`, "512p"},
		{"hailuo mapped size", "MiniMax-Hailuo-2.3", `{"size":"1280x720"}`, "768p"},
		{"hailuo mapped tier", "MiniMax-Hailuo-02", `{"resolution":"720P"}`, "768p"},
		{"minimax h3 default", "MiniMax-H3", `{}`, "768p"},
		{"vidu default", "vidu2.0", `{}`, "360p"},
		{"vidu fixed tier", "viduq1", `{"size":"720x1280"}`, "1080p"},
		{"veo wide", "veo-3.1-generate-preview", `{"size":"2560x1440"}`, "1080p"},
		{"scenora dimensions", "pixverse-v7", `{"width":1440,"height":2560}`, "2k"},
		{"scenora resolution SKU", "seedance-2.5-max-2160p", `{}`, "4k"},
		{"happywan square", "happywan", `{"size":"1440x1440"}`, "1080p"},
		{"happywan wide", "happywan", `{"size":"992*432"}`, "480p"},
		{"happywan portrait", "happywan", `{"size":"834x1112"}`, "720p"},
		{"explicit dimensions", "custom-video", `{"width":1080,"height":1920}`, "1080p"},
		{"conflicting dimensions", "custom-video", `{"resolution":"720p","width":1920,"height":1080}`, ""},
		{"portrait", "sora-2", `{"size":"720x1280"}`, "720p"},
		{"sora pro", "sora-2-pro", `{"size":"1024x1792"}`, "1024p"},
		{"legacy wan", "wan2.6-t2v", `{"parameters":{"size":"1440*1440"}}`, "1080p"},
		{"nested wan", "wan2.7-t2v", `{"metadata":{"parameters":{"size":"832*1104"}}}`, "720p"},
		{"form metadata", "seedance", `{"metadata":"{\"resolution\":\"1080P\"}"}`, "1080p"},
		{"tier and ratio", "huahuo", `{"resolution":"720p","size":"16:9"}`, "720p"},
		{"equivalent aliases", "seedance", `{"resolution":"1080P","metadata":{"size":"1080x1920"}}`, "1080p"},
		{"fixed model default", "wan3.0-video", `{}`, "1080p"},
		{"automatic tier has no known output default", "doubao-seedance-2-5-260628", `{"duration":-1}`, "unspecified"},
		{"conflicting tiers", "seedance", `{"resolution":"720p","metadata":{"resolution":"1080p"}}`, ""},
		{"duplicate tiers", "seedance", `{"resolution":"720p","resolution":"480p"}`, ""},
		{"malformed tier", "seedance", `{"resolution":["720p","480p"]}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := newChannelSelectContext()
			err := PrepareVideoRouting(ctx, tc.model, []byte(tc.body))
			if tc.want == "" {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, videoRequestFor(ctx).resolution)
		})
	}
}

func TestHappyWanRoutingDefaults(t *testing.T) {
	for path, tier := range map[string]string{
		"/v1/videos":            "720p",
		"/v1/video/generations": "720p",
		"/v1/responses":         "1080p",
		"/api/v1/services/aigc/video-generation/video-synthesis":     "1080p",
		"/ali/api/v1/services/aigc/video-generation/video-synthesis": "1080p",
	} {
		ctx := newChannelSelectContext()
		ctx.Request = httptest.NewRequest("POST", path, nil)
		require.NoError(t, PrepareVideoRouting(ctx, "happywan", []byte(`{}`)))
		assert.Equal(t, tier, videoRequestFor(ctx).resolution, path)
	}
}

func TestVideoRoutingUsesOnlyValidOutputDurations(t *testing.T) {
	for _, tc := range []struct {
		name, data      string
		requested, want float64
		estimated       bool
	}{
		{"upstream output before requested", `{"usage":{"input_video_duration":6,"output_video_duration":4.5,"total":10.5}}`, 10, 4.5, false},
		{"nested task", `{"data":{"duration":"3"}}`, 8, 3, false},
		{"no actual length", `{"usage":{"input_video_duration":10,"total":10}}`, 5, 5, true},
		{"auto duration", `{}`, -1, 0, false},
		{"not a positive duration", `{"seconds":0}`, 8, 0, false},
		{"invalid duration", `{"duration":"NaN"}`, 8, 0, false},
		{"above bound", `{"duration":3601}`, 8, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := model.Task{Data: []byte(tc.data), PrivateData: model.TaskPrivateData{VideoRouting: &model.VideoRouteSnapshot{RequestedSeconds: tc.requested}}}
			seconds, estimated := task.VideoOutputSeconds()
			assert.Equal(t, tc.want, seconds)
			assert.Equal(t, tc.estimated, estimated)
		})
	}
}

func TestVideoAutoGroupUsesResolvedPoolForObservation(t *testing.T) {
	db := setupGroupModelChannelPolicyTest(t)
	require.NoError(t, db.AutoMigrate(&model.VideoRoutingPool{}, &model.VideoRouteAttempt{}, &model.Task{}))
	scope := model.VideoPoolScope{Model: "model-a", RoutingGroup: "vip"}
	pool := model.VideoRoutingPool{VideoPoolScope: scope, Mode: model.RoutingModePriority, Resolution: "720p", WindowMinutes: 30, MinSamples: 1, Channels: []model.ModelRoutingPoolChannel{{ChannelID: 4102, Enabled: true}}}
	require.NoError(t, model.SaveVideoRoutingPools([]model.VideoRoutingPool{pool}))
	ctx := newChannelSelectContext()
	common.SetContextKey(ctx, constant.ContextKeyUsingGroup, "auto")
	common.SetContextKey(ctx, constant.ContextKeyTokenAutoGroups, []string{"default", "vip"})
	body := []byte(`{"resolution":"720p","duration":-1}`)
	require.NoError(t, PrepareVideoRouting(ctx, scope.Model, body))
	param := RetryParam{Ctx: ctx, ModelName: scope.Model, TokenGroup: "auto", RequestBody: body}
	channel, group, err := CacheGetRandomSatisfiedChannel(&param)
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Equal(t, "vip", group)
	assert.Equal(t, 4102, channel.Id)
	snapshot, err := param.BeginVideoSubmission(channel.Id)
	require.NoError(t, err)
	require.NotNil(t, snapshot)
	defer FinishVideoSubmission(snapshot, false)
	assert.Equal(t, scope, snapshot.Scope)
	require.NoError(t, CheckPreparedVideoResolution(ctx, scope.Model, map[string]any{"duration": 15}))
	assert.Zero(t, snapshot.RequestedSeconds, "auto duration cannot become a fixed request estimate")
}

func TestVideoPoolSmartTargetAndIsolation(t *testing.T) {
	db := setupGroupModelChannelPolicyTest(t)
	require.NoError(t, db.AutoMigrate(&model.VideoRoutingPool{}, &model.VideoRouteAttempt{}, &model.Task{}))
	scope := model.VideoPoolScope{Model: "model-a", RoutingGroup: "vip"}
	pool := model.VideoRoutingPool{VideoPoolScope: scope, Mode: model.RoutingModeSmart, Resolution: "720p", WindowMinutes: 15, MinSamples: 1, Channels: []model.ModelRoutingPoolChannel{{ChannelID: 4101, Priority: 50, Enabled: true}, {ChannelID: 4102, Priority: 1, Enabled: true}}}
	rows := []model.VideoRoutingPool{pool}
	require.NoError(t, model.SaveVideoRoutingPools(rows))
	pool = rows[0]
	v := VideoRoute{Pool: &pool, Scope: scope, Resolution: "720p"}
	key := scope.MetricKey("720p")
	const now int64 = 2_000_000
	samples := []model.VideoRouteAttempt{
		{PoolKey: key, ChannelID: 4101, StartedMS: now - 40010, FinishedMS: now - 10, OutputSeconds: 10, Success: true},
		{PoolKey: key, ChannelID: 4101, StartedMS: now - 1000, FinishedMS: now - 1},
		{PoolKey: key, ChannelID: 4102, StartedMS: now - 30020, FinishedMS: now - 20, OutputSeconds: 5, Success: true},
		{PoolKey: key, ChannelID: 4102, StartedMS: now - 5000, FinishedMS: now - 1000, OutputSeconds: 2, Success: true, Estimated: true},
	}
	require.NoError(t, db.Create(&samples).Error)
	candidates := []model.Ability{{ChannelId: 4101}, {ChannelId: 4102}}
	view, err := v.Preview(candidates, now)
	require.NoError(t, err)
	require.Len(t, view.Candidates, 2)
	assert.Equal(t, 4102, view.Candidates[0].ChannelID, "6 seconds at 100% beats 4 seconds at 50%")
	assert.Equal(t, 6.0, view.Candidates[0].Score)
	assert.Equal(t, 8.0, view.Candidates[1].Score)
	pool.TargetSecondsPerSecond = 5
	view, err = v.Preview(candidates, now)
	require.NoError(t, err)
	assert.Equal(t, 4101, view.Candidates[0].ChannelID, "the configured raw speed target takes precedence")
	assert.Equal(t, "slow", view.Candidates[1].State)
	// A new channel must not displace one with sufficient real history,
	// even when the known channel is above the preferred target.
	withNew, err := v.Preview([]model.Ability{{ChannelId: 4102}, {ChannelId: 4105, Priority: common.GetPointer(int64(999))}}, now)
	require.NoError(t, err)
	require.Len(t, withNew.Candidates, 3)
	assert.Equal(t, 4102, withNew.Candidates[0].ChannelID)
	assert.Equal(t, "learning", withNew.Candidates[1].State)
	pool.AllowEstimates = true
	view, err = v.Preview(candidates, now)
	require.NoError(t, err)
	assert.Equal(t, 4102, view.Candidates[0].ChannelID)
	assert.Equal(t, 4.0, view.Candidates[0].SecondsPerSecond)
	assert.Equal(t, 1, view.Candidates[0].EstimatedSamples)
	pool.FailureThreshold, pool.CooldownSeconds = 1, 30
	view, err = v.Preview(candidates, now)
	require.NoError(t, err)
	assert.Equal(t, "cooldown", view.Candidates[1].State)
	assert.Zero(t, view.Candidates[1].Rank)
	view, err = v.Preview(candidates, now+30000)
	require.NoError(t, err)
	assert.Equal(t, "measured", view.Candidates[1].State)
	pool.MinSamples = 3
	view, err = v.Preview(candidates, now+30000)
	require.NoError(t, err)
	assert.Equal(t, "learning", view.Candidates[0].State)
	ctx := newChannelSelectContext()
	common.SetContextKey(ctx, constant.ContextKeyUsingGroup, "vip")
	require.NoError(t, PrepareVideoRouting(ctx, scope.Model, []byte(`{"resolution":"720p"}`)))
	param := RetryParam{Ctx: ctx, TokenGroup: "vip", ModelName: scope.Model}
	first, err := param.ModelRoutingPool("vip")
	require.NoError(t, err)
	require.NotNil(t, first)
	require.NoError(t, model.DeleteVideoRoutingPool(scope, pool.Resolution, pool.Revision))
	retry := RetryParam{Ctx: ctx, TokenGroup: "vip", ModelName: scope.Model}
	same, err := retry.ModelRoutingPool("vip")
	require.NoError(t, err)
	require.Equal(t, first, same, "the endpoint and retry must share the frozen pool")
	snapshot, err := retry.BeginVideoSubmission(4101)
	require.NoError(t, err)
	defer FinishVideoSubmission(snapshot, false)
	assert.Error(t, CheckPreparedVideoResolution(ctx, scope.Model, map[string]any{"resolution": "1080p"}), "a channel override cannot escape a frozen tier")
}

func TestRoutingPoolReloadsMembership(t *testing.T) {
	setupGroupModelChannelPolicyTest(t)
	ctx := newChannelSelectContext()
	param := &RetryParam{Ctx: ctx, TokenGroup: "vip", ModelName: "model-a"}
	channel, _, err := CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Equal(t, 4101, channel.Id, "the routing pool selects its explicit member")
	pool, err := model.GetModelRoutingPool("vip", "model-a")
	require.NoError(t, err)
	require.NotNil(t, pool)
	revision := pool.Revision
	pool.Channels = []model.ModelRoutingPoolChannel{}
	require.NoError(t, model.SaveModelRoutingPool(pool, revision))
	param = &RetryParam{Ctx: ctx, TokenGroup: "vip", ModelName: "model-a"}
	channel, _, err = CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	assert.Nil(t, channel)

	revision = pool.Revision
	pool.Channels = []model.ModelRoutingPoolChannel{{ChannelID: 4102, Priority: 100, Weight: 10, Enabled: true}}
	require.NoError(t, model.SaveModelRoutingPool(pool, revision))
	param = &RetryParam{Ctx: ctx, TokenGroup: "vip", ModelName: "model-a"}
	channel, _, err = CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Equal(t, 4102, channel.Id, "a new request sees the edited pool")

	param.ModelName = "denied"
	param = &RetryParam{Ctx: ctx, TokenGroup: "vip", ModelName: "denied"}
	channel, _, err = CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Equal(t, 4104, channel.Id, "missing policy preserves existing behavior")
}
