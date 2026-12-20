package controller

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relaytypes "github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVideoDefaultTargets(t *testing.T) {
	for _, tc := range []struct {
		name, resolution string
		target           float64
	}{
		{"wan3.0-video", "480p", 45},
		{"doubao-seedance-2-5-260628", "480p", 25},
		{"doubao-seedance-2-5-260628", "720p", 30},
		{"doubao-seedance-2-5-260628", "1080p", 0},
		{"wan3.0-video", "720p", 0},
		{"custom", "480p", 0},
	} {
		pool := model.DefaultVideoRoutingPool(model.VideoPoolScope{Model: tc.name, RoutingGroup: "default"}, tc.resolution, nil)
		assert.Equal(t, tc.target, pool.TargetSecondsPerSecond, "%s %s", tc.name, tc.resolution)
	}
}

func TestImageRoutingDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			if dialect != "sqlite" && os.Getenv("TEST_"+strings.ToUpper(dialect)+"_DSN") == "" {
				t.Skip("isolated database DSN not configured")
			}
			t.Setenv("TEST_MANAGE_USER_DIALECT", dialect)
			db := setupManageUserTestDB(t)
			oldCache := common.MemoryCacheEnabled
			t.Cleanup(func() { common.MemoryCacheEnabled = oldCache })
			common.MemoryCacheEnabled = false
			require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.ChannelModelOverride{}, &model.Ability{}, &model.ModelRoutingPool{}, &model.UserGroupChannelRoutingOverride{}, &model.UserChannelRoutingOverride{}, &model.Task{}))
			const name = "gpt-image-1"
			const generate = "/v1/images/generations"
			const edit = "/v1/images/edits"
			for _, id := range []int{41, 42, 43} {
				ch := model.Channel{Id: id, Name: fmt.Sprintf("image-%d", id), Key: "test", Status: common.ChannelStatusEnabled, Type: constant.ChannelTypeOpenAI, Models: name, Group: "default"}
				require.NoError(t, db.Create(&ch).Error)
				require.NoError(t, ch.AddAbilities(nil))
			}
			pool := model.ModelRoutingPool{RoutingGroup: "default", Model: name, Mode: model.RoutingModeSmart,
				Channels: []model.ModelRoutingPoolChannel{{ChannelID: 41, Priority: 10, Enabled: true}, {ChannelID: 42, Enabled: true}}}
			require.NoError(t, model.SaveModelRoutingPool(&pool, ""))
			request := func(path string) *service.RetryParam {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodPost, path, nil)
				common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
				return &service.RetryParam{Ctx: c, TokenGroup: "default", ModelName: name, RequestPath: path}
			}
			pick := func(p *service.RetryParam) int {
				ch, _, err := service.CacheGetRandomSatisfiedChannel(p)
				require.NoError(t, err)
				if ch == nil {
					return 0
				}
				return ch.Id
			}
			require.Equal(t, 41, pick(request(generate)), "no history uses priority")
			now := time.Now().Unix()
			record := func(channel, kind, seconds int, other string) {
				t.Helper()
				log := model.Log{UserId: 7, ModelName: name, Group: "default", ChannelId: channel,
					CreatedAt: now - 20, Type: kind, UseTime: seconds, Other: other}
				require.NoError(t, model.LOG_DB.Create(&log).Error)
			}
			const direct = `{"request_path":"/v1/images/generations"}`
			record(41, model.LogTypeConsume, 4, direct)
			assert.Equal(t, 41, pick(request(generate)), "no exploration to collect missing samples")
			record(41, model.LogTypeConsume, 4, direct)
			record(41, model.LogTypeError, 1, direct)
			// 4 seconds at 2/3 success loses to 5 seconds at 100%.
			for range 3 {
				record(42, model.LogTypeConsume, 50, `{"request_path":"/v1/images/generations","admin_info":{"request_timing":{"upstream_request_started_at_ms":1000,"request_completed_at_ms":6000}}}`)
			}
			record(42, model.LogTypeError, 0, `{"request_path":"/v1/images/generations","status_code":400}`)
			record(42, model.LogTypeError, 0, `{"request_path":"/v1/images/generations","admin_info":{"failure_stage":"billing_preparation"}}`)
			record(41, model.LogTypeConsume, 1, `{"request_path":"/v1/images/edits"}`)
			record(42, model.LogTypeConsume, 0, `{"request_path":"/v1/images/generations","is_task":true,"task_id":"image-durable"}`)
			task := model.Task{TaskID: "image-durable", UserId: 7, Group: "default", ChannelId: 42, Status: model.TaskStatusSubmitted, SubmitTime: now - 20}
			require.NoError(t, task.Insert())
			for _, cache := range []bool{false, true} {
				common.MemoryCacheEnabled = cache
				if cache {
					model.InitChannelCache()
				}
				retry := request(generate)
				require.Equal(t, 42, pick(retry))
				retry.MarkAttempted(42)
				retry.IncreaseRetry()
				assert.Equal(t, 41, pick(retry))
				retry.MarkAttempted(41)
				assert.Zero(t, pick(retry), "cannot escape pool membership")
				assert.Equal(t, 41, pick(request(edit)), "edits have their own history")
				assert.Equal(t, 41, pick(request("/v1/chat/completions")))
			}
			common.MemoryCacheEnabled = false
			scope := model.ImageHistoryScope{Group: "default", Model: name, Path: generate}
			metrics, err := model.ImageMetrics(scope)
			require.NoError(t, err)
			require.NotNil(t, metrics[42])
			assert.Equal(t, 3, metrics[42].Successes, "pending tasks do not count as successes")
			assert.Equal(t, 5.0, metrics[42].AverageSeconds)
			assert.Zero(t, metrics[42].Failures)
			task.Status, task.FinishTime = model.TaskStatusFailure, now-1
			won, err := task.UpdateWithStatus(model.TaskStatusSubmitted)
			require.NoError(t, err)
			require.True(t, won)
			assert.Equal(t, 41, pick(request(generate)), "terminal failure changes the winner")
			for range 2 {
				record(41, model.LogTypeError, 0, direct)
			}
			assert.Equal(t, 42, pick(request(generate)), "consecutive failures cool down the channel")
			pool.Mode = model.RoutingModePriority
			require.NoError(t, model.SaveModelRoutingPool(&pool, pool.Revision))
			assert.Equal(t, 41, pick(request(generate)), "priority mode ignores image scores")
			var observations int64
			require.NoError(t, db.Model(&model.VideoRouteAttempt{}).Count(&observations).Error)
			assert.Zero(t, observations, "image routing never writes dedicated samples")

			// Attribute each auto-group attempt to its own group and clock.
			oldErrorLog := constant.ErrorLogEnabled
			constant.ErrorLogEnabled = true
			t.Cleanup(func() { constant.ErrorLogEnabled = oldErrorLog })
			require.NoError(t, db.Create(&model.User{Id: 7, Username: "image-user", Group: "default"}).Error)
			ctx := request(edit).Ctx
			ctx.Set("id", 7)
			ctx.Set("original_model", name)
			common.SetContextKey(ctx, constant.ContextKeyUsingGroup, "auto")
			common.SetContextKey(ctx, constant.ContextKeyAutoGroup, "vip")
			start := time.Unix(now-40, 0)
			timing := common.StartRequestTiming(ctx, start)
			timing.Mark(common.RequestTimingUpstreamRequestStarted, start)
			info := &relaycommon.RelayInfo{TokenGroup: "auto", UsingGroup: "vip", OriginModelName: name,
				RequestTiming: timing, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 41}}
			service.AppendUsedChannel(ctx, 41)
			failure := relaytypes.NewErrorWithStatusCode(errors.New("upstream failed"), relaytypes.ErrorCodeBadResponseStatusCode, http.StatusBadGateway)
			service.RecordRelayErrorLog(ctx, 41, failure, info, "relay_attempt")
			failed, err := model.ImageMetrics(model.ImageHistoryScope{Group: "vip", Model: name, Path: edit})
			require.NoError(t, err)
			if assert.NotNil(t, failed[41], "failed attempt must be visible to the selected group") {
				assert.Equal(t, 1, failed[41].Failures)
			}

			common.SetContextKey(ctx, constant.ContextKeyAutoGroup, "default")
			info.UsingGroup, info.ChannelId, info.RetryIndex = "default", 42, 1
			service.AppendUsedChannel(ctx, 42)
			timing.Mark(common.RequestTimingUpstreamRequestStarted, start.Add(30*time.Second))
			timing.Mark(common.RequestTimingCompleted, start.Add(32*time.Second))
			other := service.GenerateTextOtherInfo(ctx, info, 1, 1, 1, 0, 1, 0, 1)
			record(42, model.LogTypeConsume, 32, other.JSONString())
			assert.Equal(t, start.UnixMilli(), timing.Snapshot().UpstreamRequestStartedAtMs, "keep the request timeline intact")
			record(42, model.LogTypeConsume, 50, `{"request_path":"/v1/images/edits","admin_info":{"use_channel":["41","42"]}}`)
			record(42, model.LogTypeConsume, 60, `{"request_path":"/v1/images/edits","admin_info":{"upstream_retry_count":1}}`)
			record(43, model.LogTypeConsume, 4, `{"request_path":"/v1/images/edits","admin_info":{"upstream_retry_count":0,"use_channel":["41","43"]}}`)
			edited, err := model.ImageMetrics(model.ImageHistoryScope{Group: "default", Model: name, Path: edit})
			require.NoError(t, err)
			require.NotNil(t, edited[42])
			assert.Equal(t, 3, edited[42].Successes)
			assert.Equal(t, 1, edited[42].TimedSuccesses, "legacy retries without attempt timing count only for reliability")
			assert.Equal(t, 2.0, edited[42].AverageSeconds)
			require.NotNil(t, edited[43])
			assert.Equal(t, 4.0, edited[43].AverageSeconds, "a local capacity skip did not consume upstream time")
		})
	}
}

func TestVideoRoutingDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			if dialect != "sqlite" && os.Getenv("TEST_"+strings.ToUpper(dialect)+"_DSN") == "" {
				t.Skip("isolated database DSN not configured")
			}
			t.Setenv("TEST_MANAGE_USER_DIALECT", dialect)
			db := setupManageUserTestDB(t)
			oldCache, oldGroups, oldRatios := common.MemoryCacheEnabled, setting.UserUsableGroups2JSONString(), ratio_setting.GroupRatio2JSONString()
			t.Cleanup(func() {
				common.MemoryCacheEnabled = oldCache
				require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(oldGroups))
				require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldRatios))
			})
			common.MemoryCacheEnabled = false
			require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Standard"}`))
			require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1}`))
			require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.ChannelModelOverride{}, &model.Ability{}, &model.ModelRoutingPool{}, &model.UserGroupChannelRoutingOverride{}, &model.UserChannelRoutingOverride{}, &model.Task{}, &model.Option{}))
			scope := model.VideoPoolScope{Model: "seedance-test", RoutingGroup: "default"}
			for _, id := range []int{41, 42, 43} {
				ch := model.Channel{Id: id, Name: fmt.Sprintf("vendor-%d", id), Key: "must-not-be-exposed", Status: common.ChannelStatusEnabled, Type: constant.ChannelTypeDoubaoVideo, Models: scope.Model, Group: scope.RoutingGroup}
				require.NoError(t, db.Create(&ch).Error)
				require.NoError(t, ch.AddAbilities(nil))
			}
			parent := model.ModelRoutingPool{RoutingGroup: scope.RoutingGroup, Model: scope.Model, Mode: "priority", Channels: []model.ModelRoutingPoolChannel{{ChannelID: 43, Enabled: true}}}
			require.NoError(t, model.SaveModelRoutingPool(&parent, ""))
			user := model.User{Username: "video-user", Group: "default", Status: common.UserStatusEnabled, Role: common.RoleCommonUser}
			require.NoError(t, db.Create(&user).Error)
			tier := model.RoutingServiceType{Name: "Premium"}
			require.NoError(t, model.SaveRoutingServiceType(&tier, ""))
			high := model.VideoRoutingPool{VideoPoolScope: scope, Mode: "smart", Resolution: "1080p", MinSamples: 1, WindowMinutes: 60, MaxConcurrent: 1, TargetSecondsPerSecond: 10, FailureThreshold: 2, CooldownSeconds: 120, Channels: []model.ModelRoutingPoolChannel{{ChannelID: 41, Priority: 100, Enabled: true}, {ChannelID: 42, Priority: 1, Enabled: true, RetryTimes: common.GetPointer(1)}}}
			low := high
			low.Resolution = "720p"
			low.Channels = []model.ModelRoutingPoolChannel{}
			rows := []model.VideoRoutingPool{low, high}
			require.NoError(t, model.SaveVideoRoutingPools(rows))
			for range 2 {
				require.NoError(t, db.AutoMigrate(&model.VideoRoutingPool{}, &model.VideoRouteAttempt{}))
			}
			saved, err := model.ListVideoRoutingPools(scope)
			require.NoError(t, err)
			require.Len(t, saved, 2)
			high, low = saved[0], saved[1]
			require.Equal(t, "1080p", high.Resolution)
			assert.Equal(t, 1, high.MaxConcurrent)
			assert.Equal(t, 10.0, high.TargetSecondsPerSecond)
			original := high.Revision
			stale := low
			stale.Revision = "stale"
			changed := high
			changed.MaxConcurrent = 2
			assert.ErrorIs(t, model.SaveVideoRoutingPools([]model.VideoRoutingPool{changed, stale}), model.ErrRoutingPoolConflict)
			saved, err = model.ListVideoRoutingPools(scope)
			require.NoError(t, err)
			assert.Equal(t, original, saved[0].Revision, "stale batch rolls back earlier writes")
			for _, field := range []string{"duplicate", "unknown", "window", "limit", "cooldown", "target", "resolution"} {
				invalid := high
				switch field {
				case "duplicate":
					invalid.Channels = append(invalid.Channels, invalid.Channels[0])
				case "unknown":
					invalid.Channels = []model.ModelRoutingPoolChannel{{ChannelID: 9000, Enabled: true}}
				case "window":
					invalid.WindowMinutes = 0
				case "limit":
					invalid.MaxConcurrent = -1
				case "cooldown":
					invalid.CooldownSeconds = 3601
				case "target":
					invalid.TargetSecondsPerSecond = -0.1
				case "resolution":
					invalid.Resolution = "auto"
				}
				assert.ErrorIs(t, model.SaveVideoRoutingPools([]model.VideoRoutingPool{invalid}), model.ErrInvalidRoutingPool, field)
			}
			params := func(resolution string, userID int) *service.RetryParam {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", nil)
				common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
				common.SetContextKey(c, constant.ContextKeyUserId, userID)
				body := []byte(fmt.Sprintf(`{"resolution":%q,"seconds":12}`, resolution))
				require.NoError(t, service.PrepareVideoRouting(c, scope.Model, body))
				return &service.RetryParam{Ctx: c, ModelName: scope.Model, TokenGroup: "default", RequestBody: body}
			}
			pick := func(p *service.RetryParam) int {
				ch, _, err := service.CacheGetRandomSatisfiedChannel(p)
				require.NoError(t, err)
				if ch == nil {
					return 0
				}
				return ch.Id
			}
			assert.Zero(t, pick(params("720p", 0)), "empty pool denies rather than falling back")
			assert.Equal(t, 43, pick(params("480p", 0)), "absent pool inherits")
			assert.Equal(t, 41, pick(params("1080p", 0)), "cold pool uses priority")
			t.Run("cooldown outlives the triggering samples", func(t *testing.T) {
				pool := high
				pool.Resolution, pool.WindowMinutes, pool.CooldownSeconds, pool.FailureThreshold = "480p", 1, 60, 3
				route := service.VideoRoute{Scope: scope, Resolution: pool.Resolution, Pool: &pool}
				key := scope.MetricKey(pool.Resolution)
				for _, finish := range []int64{100000, 110000, 150000} {
					require.NoError(t, db.Create(&model.VideoRouteAttempt{PoolKey: key, ChannelID: 41, StartedMS: finish - 1000, FinishedMS: finish}).Error)
				}
				// The oldest failure for channel 42 was already outside the
				// one-minute window when its third failure arrived.
				for _, finish := range []int64{89000, 110000, 150000} {
					require.NoError(t, db.Create(&model.VideoRouteAttempt{PoolKey: key, ChannelID: 42, StartedMS: finish - 1000, FinishedMS: finish}).Error)
				}
				require.NoError(t, db.Create(&model.VideoRouteAttempt{PoolKey: key, ChannelID: 41, StartedMS: 149000, FinishedMS: 170000, Success: true}).Error)
				candidates := []model.Ability{{ChannelId: 41}, {ChannelId: 42}}
				for _, at := range []int64{150000, 161000, 209999, 210000} {
					view, err := route.Preview(candidates, at)
					require.NoError(t, err)
					require.Len(t, view.Candidates, 2)
					byID := map[int]service.VideoCandidate{}
					for _, candidate := range view.Candidates {
						byID[candidate.ChannelID] = candidate
					}
					assert.Equal(t, 1, byID[42].Rank, "stale failures must not trigger cooldown")
					candidate := byID[41]
					if at == 161000 {
						assert.Equal(t, 2, candidate.Failures, "the scoring window must stay at one minute")
					}
					if at < 210000 {
						assert.Equal(t, "cooldown", candidate.State)
						assert.EqualValues(t, 210000, candidate.CooldownUntilMS)
						assert.Zero(t, candidate.Rank)
					} else {
						assert.Equal(t, 1, candidate.Rank)
					}
				}
			})
			now := time.Now().UnixMilli()
			key := scope.MetricKey("1080p")
			events := []model.VideoRouteAttempt{
				{PoolKey: key, ChannelID: 41, StartedMS: now - 212000, AcceptedMS: now - 202000, FinishedMS: now - 2000, Success: true, OutputSeconds: 10},
				{PoolKey: key, ChannelID: 42, StartedMS: now - 102000, AcceptedMS: now - 42000, ProcessingMS: now - 32000, FinishedMS: now - 2000, Success: true, OutputSeconds: 5},
				{PoolKey: key, ChannelID: 42, StartedMS: now - 91000, AcceptedMS: now - 81000, FinishedMS: now - 1000, Success: true, OutputSeconds: 10},
				{PoolKey: key, ChannelID: 42, StartedMS: now - 20000, FinishedMS: now - 1000, Success: true},
				{PoolKey: key, ChannelID: 42, StartedMS: now - 8000000, FinishedMS: now - 4000000, Success: true, OutputSeconds: 1},
				{PoolKey: scope.MetricKey("720p"), ChannelID: 42, StartedMS: now - 900, FinishedMS: now - 10, Success: false},
			}
			require.NoError(t, db.Create(&events).Error)
			metrics, active, err := model.VideoMetrics(key, now, &high)
			require.NoError(t, err)
			assert.Zero(t, active)
			assert.Equal(t, 8.0, metrics[42].SecondsPerSecond, "exclude time preparing input, unknown duration and stale samples")
			assert.Equal(t, 2, metrics[42].Samples)
			assert.Equal(t, 10.0, metrics[42].AverageQueueSeconds)
			processingOnly := high
			processingOnly.ExcludeQueue = true
			processing, _, err := model.VideoMetrics(key, now, &processingOnly)
			require.NoError(t, err)
			assert.Equal(t, 6.0, processing[42].SecondsPerSecond)
			assert.Equal(t, 1, processing[42].Samples, "missing start times must not mix queue-inclusive and processing-only observations")
			assert.Equal(t, 3, metrics[42].Successes)
			assert.Zero(t, metrics[42].Failures)
			for _, cache := range []bool{false, true} {
				common.MemoryCacheEnabled = cache
				if cache {
					model.InitChannelCache()
				}
				p := params("1080p", user.Id)
				require.Equal(t, 42, pick(p), "speed beats the higher static priority")
				assert.ErrorIs(t, service.ValidateSelectedChannelGroupPolicy(p.Ctx, 43, scope.Model), service.ErrGroupModelChannelDenied)
				assert.NoError(t, service.ValidateSelectedChannelGroupPolicy(p.Ctx, 42, scope.Model))
				p.MarkAttempted(42)
				p.IncreaseRetry()
				assert.Equal(t, 42, pick(p), "channel retry stays in this resolution")
				p.IncreaseRetry()
				assert.Equal(t, 41, pick(p), "exhausted attempt moves to the sibling")
				p.MarkAttempted(41)
				assert.Zero(t, pick(p), "all attempted cannot escape the subpool")
			}
			common.MemoryCacheEnabled = false
			// Race two independent requests for the last slot. The losing
			// transaction must not retain a reservation or count as an upstream error.
			barrier := make(chan struct{})
			var wg sync.WaitGroup
			attempts := [2]model.VideoRouteAttempt{{PoolKey: key, StartedMS: now, ChannelID: 41}, {PoolKey: key, StartedMS: now, ChannelID: 42}}
			var results [2]error
			for i := range attempts {
				wg.Go(func() { <-barrier; results[i] = model.ReserveVideoAttempt(&attempts[i], &high) })
			}
			close(barrier)
			wg.Wait()
			winners := 0
			for i, err := range results {
				if err != nil {
					assert.ErrorIs(t, err, model.ErrVideoPoolBusy)
					continue
				}
				winners++
				model.CloseVideoSubmission(attempts[i].ID, false, now)
			}
			require.Equal(t, 1, winners)
			p := params("1080p", 0)
			snapshot, err := p.BeginVideoSubmission(42)
			require.NoError(t, err)
			require.NotNil(t, snapshot)
			_, err = params("1080p", 0).BeginVideoSubmission(41)
			require.ErrorIs(t, err, model.ErrVideoPoolBusy)
			require.Zero(t, pick(params("1080p", 0)))
			assert.Equal(t, 43, pick(params("480p", 0)))
			task := model.Task{TaskID: "test-durable", Status: model.TaskStatusSubmitted, PrivateData: model.TaskPrivateData{VideoRouting: snapshot}, ChannelId: 42}
			require.NoError(t, task.Insert())
			require.Zero(t, pick(params("1080p", 0)), "receipt must not release a running task")
			var reloaded model.Task
			require.NoError(t, db.First(&reloaded, task.ID).Error)
			require.NotNil(t, reloaded.PrivateData.VideoRouting)
			old := now - (50 * time.Hour).Milliseconds()
			require.NoError(t, db.Model(&model.VideoRouteAttempt{}).Where("id = ?", snapshot.AttemptID).Updates(map[string]any{"started_ms": old, "accepted_ms": now - 40000}).Error)
			expired := []model.VideoRouteAttempt{
				{PoolKey: key, ChannelID: 42, StartedMS: old, FinishedMS: old + 100},
				{PoolKey: key, ChannelID: 41, StartedMS: old},
			}
			require.NoError(t, db.Create(&expired).Error)
			require.NoError(t, model.PruneVideoAttempts(now))
			var retained []int64
			require.NoError(t, db.Model(&model.VideoRouteAttempt{}).Where("started_ms = ?", old).Pluck("id", &retained).Error)
			assert.Equal(t, []int64{snapshot.AttemptID}, retained, "keep a long-running job, expire completed and abandoned attempts")
			require.Zero(t, pick(params("1080p", 0)), "the live job still holds its slot")
			reloaded.PrivateData.Usage = &types.TaskUsage{Kind: types.TaskUsageKindVideoDuration, Unit: types.TaskUsageUnitSecond, Input: 10, Output: 4, Total: 14}
			reloaded.Status = model.TaskStatusSuccess
			won, err := reloaded.UpdateWithStatus(model.TaskStatusSubmitted)
			require.NoError(t, err)
			require.True(t, won)
			staleTask := task
			staleTask.Status = model.TaskStatusFailure
			won, err = staleTask.UpdateWithStatus(model.TaskStatusSubmitted)
			require.NoError(t, err)
			assert.False(t, won)
			var event model.VideoRouteAttempt
			require.NoError(t, db.First(&event, snapshot.AttemptID).Error)
			assert.True(t, event.Success)
			assert.Equal(t, 4.0, event.OutputSeconds)
			assert.False(t, event.Estimated)
			_, active, err = model.VideoMetrics(key, time.Now().UnixMilli(), &high)
			require.NoError(t, err)
			assert.Zero(t, active)

			// Deferred jobs reserve their slot immediately. Local asset work
			// must neither start the generation clock nor penalize the vendor.
			for _, stage := range []string{model.TaskSubmissionAssets, model.TaskSubmissionUpstream} {
				receipt, err := params("1080p", 0).BeginVideoSubmission(41)
				require.NoError(t, err)
				pending := model.Task{TaskID: "delayed-" + stage, ChannelId: 41, Status: model.TaskStatusQueued, SubmitTime: now/1000 - 120,
					PrivateData: model.TaskPrivateData{VideoRouting: receipt, PendingSubmission: &model.TaskPendingSubmission{Stage: stage}}}
				require.NoError(t, pending.Insert())
				require.Zero(t, pick(params("1080p", 0)))
				var initial model.VideoRouteAttempt
				require.NoError(t, db.First(&initial, receipt.AttemptID).Error)
				assert.Zero(t, initial.AcceptedMS)
				if stage == model.TaskSubmissionAssets {
					_, expired, err := model.ExpireTaskSubmission(t.Context(), pending.ID, now/1000-60, now/1000)
					require.NoError(t, err)
					require.True(t, expired)
				} else {
					claimed, ok, err := model.ClaimTaskSubmission(t.Context(), pending.ID, now/1000)
					require.NoError(t, err)
					require.True(t, ok)
					leaseID := claimed.PrivateData.PendingSubmission.LeaseID
					claimed.PrivateData.PendingSubmission = nil
					claimed.Status = model.TaskStatusSubmitted
					ok, err = model.UpdateClaimedTaskSubmission(t.Context(), claimed, leaseID)
					require.NoError(t, err)
					require.True(t, ok)
					var accepted model.VideoRouteAttempt
					require.NoError(t, db.First(&accepted, receipt.AttemptID).Error)
					assert.GreaterOrEqual(t, accepted.AcceptedMS, initial.StartedMS)
					claimed.Status = model.TaskStatusSuccess
					claimed.Data = []byte(`{"duration":6}`)
					ok, err = claimed.UpdateWithStatus(model.TaskStatusSubmitted)
					require.NoError(t, err)
					require.True(t, ok)
				}
				measured, active, err := model.VideoMetrics(key, time.Now().UnixMilli(), &high)
				require.NoError(t, err)
				assert.Zero(t, active)
				assert.Zero(t, measured[41].Failures, "pre-dispatch failures cannot trip the vendor circuit breaker")
			}
			for range 2 {
				attempt, err := params("1080p", 0).BeginVideoSubmission(42)
				require.NoError(t, err)
				service.FinishVideoSubmission(attempt, true)
			}
			assert.Equal(t, 41, pick(params("1080p", 0)), "cooldown applies to the failed channel and tier only")
			binding := model.UserRoutingServiceType{UserID: user.Id, ServiceTypeID: tier.ID}
			require.NoError(t, model.SaveUserRoutingServiceType(&binding, "", false))
			typeDefault := parent
			typeDefault.ServiceTypeID = tier.ID
			require.NoError(t, model.SaveModelRoutingPool(&typeDefault, ""))
			assert.Equal(t, 43, pick(params("1080p", user.Id)), "type default outranks shared child")
			custom := high
			custom.ServiceTypeID = tier.ID
			custom.Revision = ""
			custom.Channels = []model.ModelRoutingPoolChannel{{ChannelID: 42, Enabled: true}}
			require.NoError(t, model.SaveVideoRoutingPools([]model.VideoRoutingPool{custom}))
			assert.Equal(t, 42, pick(params("1080p", user.Id)), "public cooldown is isolated from the service tier")
			require.NoError(t, db.Create(&model.UserGroupChannelRoutingOverride{RoutingGroup: "default", UserChannelRoutingOverride: model.UserChannelRoutingOverride{UserId: user.Id, Model: scope.Model, ChannelId: 43}}).Error)
			assert.Equal(t, 43, pick(params("1080p", user.Id)), "user defaults outrank a service type child")
			personal := custom
			personal.ServiceTypeID, personal.UserID = 0, user.Id
			personal.Channels = []model.ModelRoutingPoolChannel{{ChannelID: 41, Enabled: true}}
			require.NoError(t, model.SaveVideoRoutingPools([]model.VideoRoutingPool{personal}))
			assert.Equal(t, 41, pick(params("1080p", user.Id)))
			assert.ErrorIs(t, model.DeleteVideoRoutingPool(scope, "1080p", "stale"), model.ErrRoutingPoolConflict)
			require.NoError(t, model.DeleteVideoRoutingPool(scope, "720p", low.Revision))
			assert.Equal(t, 43, pick(params("720p", 0)))
			api := gin.New()
			api.GET("/api/channel/video-routing-pools", GetVideoRoutingPools)
			api.GET("/api/channel/routing-pools", ListModelRoutingPools)
			filtered := httptest.NewRecorder()
			api.ServeHTTP(filtered, httptest.NewRequest(http.MethodGet, "/api/channel/routing-pools?mode=smart&channel_id=42&channel_role=non_primary", nil))
			require.Equal(t, http.StatusOK, filtered.Code, filtered.Body.String())
			var listed struct {
				Data struct {
					Items []modelRoutingPoolView `json:"items"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(filtered.Body.Bytes(), &listed))
			require.Len(t, listed.Data.Items, 1)
			assert.Equal(t, []string{"1080p"}, listed.Data.Items[0].VideoResolutions, "match a child even when the parent uses a different mode and channel")
			api.PUT("/api/channel/video-routing-pools", SaveVideoRoutingPools)
			api.DELETE("/api/channel/video-routing-pools", DeleteVideoRoutingPool)
			url := "/api/channel/video-routing-pools?routing_group=default&model=seedance-test&resolution=1080p"
			preview := httptest.NewRecorder()
			api.ServeHTTP(preview, httptest.NewRequest(http.MethodGet, url, nil))
			require.Equal(t, http.StatusOK, preview.Code, preview.Body.String())
			assert.NotContains(t, preview.Body.String(), "must-not-be-exposed")
			type poolResponse struct {
				Data struct {
					Preview   service.VideoPreview    `json:"preview"`
					Default   model.VideoRoutingPool  `json:"default_pool"`
					Effective *model.VideoRoutingPool `json:"effective_pool"`
				} `json:"data"`
			}
			var response poolResponse
			require.NoError(t, common.Unmarshal(preview.Body.Bytes(), &response))
			require.NotNil(t, response.Data.Effective)
			assert.Equal(t, 60, response.Data.Preview.WindowMinutes)
			assert.Equal(t, 10.0, response.Data.Effective.TargetSecondsPerSecond)
			assert.Equal(t, 1, response.Data.Effective.MaxConcurrent)
			var inherited poolResponse
			draft := httptest.NewRecorder()
			api.ServeHTTP(draft, httptest.NewRequest(http.MethodGet, strings.Replace(url, "1080p", "480p", 1), nil))
			require.Equal(t, http.StatusOK, draft.Code, draft.Body.String())
			require.NoError(t, common.Unmarshal(draft.Body.Bytes(), &inherited))
			assert.Nil(t, inherited.Data.Effective)
			assert.Equal(t, 240, inherited.Data.Preview.WindowMinutes)
			defaults := inherited.Data.Default
			assert.Equal(t, 240, defaults.WindowMinutes)
			assert.Equal(t, 3, defaults.MinSamples)
			assert.Zero(t, defaults.MaxConcurrent)
			assert.Equal(t, 3, defaults.FailureThreshold)
			assert.Equal(t, 120, defaults.CooldownSeconds)
			assert.False(t, defaults.ExcludeQueue)
			assert.False(t, defaults.AllowEstimates)
			assert.Equal(t, parent.Channels, defaults.Channels)
			require.Len(t, response.Data.Preview.Candidates, 2)
			assert.Equal(t, 41, response.Data.Preview.Candidates[0].ChannelID)
			assert.Equal(t, "cooldown", response.Data.Preview.Candidates[1].State)
			for _, bad := range []string{`{"pools":[]}`, `{"pools":[{"resolution":"720p","mode":"smart","window_minutes":10,"min_samples":1}]}`, `{"pools":[{"resolution":"720p","mode":"smart","user_id":2,"channels":[],"window_minutes":10,"min_samples":1}]}`} {
				r := httptest.NewRecorder()
				api.ServeHTTP(r, httptest.NewRequest(http.MethodPut, url, strings.NewReader(bad)))
				assert.Equal(t, http.StatusBadRequest, r.Code)
			}
			create := httptest.NewRecorder()
			api.ServeHTTP(create, httptest.NewRequest(http.MethodPut, url, strings.NewReader(`{"pools":[{"resolution":"720p","mode":"priority","window_minutes":10,"min_samples":1,"channels":[],"probe_percent":100}]}`)))
			assert.Equal(t, http.StatusOK, create.Code, create.Body.String())
			assert.NotContains(t, create.Body.String(), "probe_percent", "legacy probe settings must not survive a save")
			assert.Zero(t, pick(params("720p", 0)))
			// A global channel-only toggle leaves child membership alone. The
			// explicit "also update pools" action changes it with a fresh revision.
			impact, err := model.LoadChannelStatusRoutingPools(t.Context(), []int{41}, common.RoleRootUser)
			require.NoError(t, err)
			var affected []int
			for _, row := range impact {
				if row.Resolution == "1080p" {
					affected = append(affected, row.UserID)
				}
			}
			assert.ElementsMatch(t, []int{0, user.Id}, affected)
			_, err = model.SetChannelsAndRoutingPoolsEnabled(t.Context(), []int{41}, common.RoleRootUser, false)
			require.NoError(t, err)
			updated, err := model.ListVideoRoutingPools(scope)
			require.NoError(t, err)
			assert.NotEqual(t, original, updated[0].Revision)
			assert.False(t, updated[0].Channels[0].Enabled)
			assert.ErrorIs(t, model.DeleteVideoRoutingPool(scope, "1080p", original), model.ErrRoutingPoolConflict)
		})
	}
}
