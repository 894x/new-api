package relay

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/groupdiscount"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayhelper "github.com/QuantumNous/new-api/relay/helper"
	relaykitdto "github.com/QuantumNous/new-api/relaykit/dto"
	kittypes "github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type taskReserveRecordingBilling struct {
	preConsumed       int
	reserveErr        error
	reserves          []int
	admissionReserves []int
}

func (*taskReserveRecordingBilling) Settle(int) error { return nil }

func (*taskReserveRecordingBilling) Refund(*gin.Context) {}

func (s *taskReserveRecordingBilling) NeedsRefund() bool { return s.preConsumed > 0 }

func (s *taskReserveRecordingBilling) GetPreConsumedQuota() int { return s.preConsumed }

func (s *taskReserveRecordingBilling) Reserve(targetQuota int) error {
	s.reserves = append(s.reserves, targetQuota)
	if targetQuota > s.preConsumed {
		s.preConsumed = targetQuota
	}
	return nil
}

func (s *taskReserveRecordingBilling) ReserveForAdmission(targetQuota int) error {
	s.admissionReserves = append(s.admissionReserves, targetQuota)
	if s.reserveErr != nil {
		return s.reserveErr
	}
	if targetQuota > s.preConsumed {
		s.preConsumed = targetQuota
	}
	return nil
}

func TestTaskSubmitResponseStaysBufferedUntilDurableCommit(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	original := c.Writer
	buffered := newTaskBufferedResponseWriter(original)
	c.Writer = buffered
	c.Header("X-Task-Billing", "prepared")
	c.JSON(http.StatusAccepted, gin.H{"id": "task_public"})
	c.Writer = original

	assert.Empty(t, recorder.Body.String())
	assert.Empty(t, recorder.Header().Get("X-Task-Billing"))

	result := &TaskSubmitResult{
		responseStatus: buffered.Status(),
		responseHeader: buffered.Header().Clone(),
		responseBody:   append([]byte(nil), buffered.body.Bytes()...),
	}
	require.NoError(t, result.WriteResponse(c))
	assert.Equal(t, http.StatusAccepted, recorder.Code)
	assert.Equal(t, "prepared", recorder.Header().Get("X-Task-Billing"))
	assert.JSONEq(t, `{"id":"task_public"}`, recorder.Body.String())
}

func TestTaskSubmitBufferedSuccessCanBeDiscardedForPersistenceError(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	original := c.Writer
	buffered := newTaskBufferedResponseWriter(original)
	c.Writer = buffered
	c.JSON(http.StatusOK, gin.H{"id": "task_public"})
	c.Writer = original

	c.JSON(http.StatusInternalServerError, gin.H{"error": "insert_task_failed"})

	assert.Equal(t, http.StatusInternalServerError, recorder.Code)
	assert.NotContains(t, recorder.Body.String(), "task_public")
	assert.Contains(t, recorder.Body.String(), "insert_task_failed")
}

func TestTaskModel2DtoReplacesUpstreamRequestIDs(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("role", common.RoleAdminUser)
	c.Set(common.RequestIdKey, "request-local")
	task := &model.Task{
		TaskID:     "task_public",
		FailReason: "ratio is invalid. Request id: upstream-failure-id (code=InvalidParameter.TaskTypeConstraint)",
		Data:       []byte(`{"data":{"result_url":"ratio is invalid. Request id: upstream-data-id (code=InvalidParameter.TaskTypeConstraint)"}}`),
	}

	result := TaskModel2Dto(c, task)

	assert.Equal(t, "ratio is invalid. request id: request-local (code=InvalidParameter.TaskTypeConstraint)", result.FailReason)
	assert.JSONEq(t, `{"data":{"result_url":"ratio is invalid. request id: request-local (code=InvalidParameter.TaskTypeConstraint)"}}`, string(result.Data))
	assert.NotContains(t, string(result.Data), "upstream-data-id")
}

func TestTaskModel2DtoPreservesMeasuredUsageForCustomers(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("role", common.RoleCommonUser)
	usage := &types.TaskUsage{Kind: types.TaskUsageKindVideoDuration, Unit: types.TaskUsageUnitSecond, Input: 2, Output: 4, Total: 6, InputImages: common.GetPointer(0)}
	result := TaskModel2Dto(c, &model.Task{TaskID: "task_public", Usage: usage})
	encoded, err := common.Marshal(result)
	require.NoError(t, err)
	var body map[string]any
	require.NoError(t, common.Unmarshal(encoded, &body))
	assert.Equal(t, map[string]any{"kind": "video_duration", "unit": "second", "input": 2.0, "output": 4.0, "total": 6.0, "input_images": 0.0}, body["usage"])
}

func TestRelayTaskFetchReplacesUpstreamRequestIDInResponse(t *testing.T) {
	const testRelayMode = 987654
	originalBuilder, existed := fetchRespBuilders[testRelayMode]
	fetchRespBuilders[testRelayMode] = func(*gin.Context) ([]byte, *dto.TaskError) {
		return []byte(`{"status":"failed","error":{"message":"ratio is invalid. Request id: upstream-request-id (code=InvalidParameter.TaskTypeConstraint)"}}`), nil
	}
	t.Cleanup(func() {
		if existed {
			fetchRespBuilders[testRelayMode] = originalBuilder
			return
		}
		delete(fetchRespBuilders, testRelayMode)
	})

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/video/generations/task_public", nil)
	c.Set(common.RequestIdKey, "request-local")

	taskErr := RelayTaskFetch(c, testRelayMode)

	require.Nil(t, taskErr)
	assert.JSONEq(t, `{"status":"failed","error":{"message":"ratio is invalid. request id: request-local (code=InvalidParameter.TaskTypeConstraint)"}}`, recorder.Body.String())
	assert.NotContains(t, recorder.Body.String(), "upstream-request-id")
}

func TestRecalculateTaskSubmitRatiosRebuildsOriginalAndNetFromFrozenPriceInputs(t *testing.T) {
	previousQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 100
	t.Cleanup(func() { common.QuotaPerUnit = previousQuotaPerUnit })

	priceData := types.PriceData{
		ModelPrice:    2,
		UsePrice:      true,
		Quota:         99,
		OriginalQuota: 777,
		GroupRatioInfo: types.GroupRatioInfo{
			GroupRatio: 0.25,
		},
	}
	priceData.AddOtherRatio("seconds", 3)
	info := &relaycommon.RelayInfo{PriceData: priceData}

	netQuota, ok := recalcQuotaFromRatios(info, map[string]float64{"seconds": 2})

	require.True(t, ok)
	// The adjusted amount is rebuilt from the frozen model price, never by
	// dividing the already rounded/discounted 99-quota value.
	assert.Equal(t, 100, netQuota)
	assert.Equal(t, 400, info.PriceData.OriginalQuota)
	assert.Equal(t, 100, info.PriceData.Quota)
}

func TestTaskQuotaToPreConsumeUsesOriginalOnlyForCapturedMonthlyPolicy(t *testing.T) {
	info := &relaycommon.RelayInfo{PriceData: types.PriceData{Quota: 250, OriginalQuota: 1000}}

	assert.Equal(t, 250, taskQuotaToPreConsume(info))

	info.GroupModelDiscountSnapshot = &groupdiscount.Snapshot{}
	assert.Equal(t, 1000, taskQuotaToPreConsume(info))
}

func TestRecalculateTaskSubmitRatiosKeepsPositiveMonthlyOriginalBillable(t *testing.T) {
	previousQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 100
	t.Cleanup(func() { common.QuotaPerUnit = previousQuotaPerUnit })

	info := &relaycommon.RelayInfo{
		PriceData: types.PriceData{
			ModelPrice: 0.005,
			UsePrice:   true,
			GroupRatioInfo: types.GroupRatioInfo{
				GroupRatio: 0.5,
			},
		},
		GroupModelDiscountSnapshot: &groupdiscount.Snapshot{},
	}

	_, ok := recalcQuotaFromRatios(info, map[string]float64{"identity": 1})

	require.True(t, ok)
	assert.Equal(t, 1, info.PriceData.OriginalQuota)
	assert.Zero(t, info.PriceData.Quota)
}

func TestRecalculateTaskSubmitRatiosPreservesLegacyNetRoundingOrder(t *testing.T) {
	previousQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 100
	t.Cleanup(func() { common.QuotaPerUnit = previousQuotaPerUnit })

	info := &relaycommon.RelayInfo{PriceData: types.PriceData{
		ModelPrice: 0.019,
		UsePrice:   true,
		GroupRatioInfo: types.GroupRatioInfo{
			GroupRatio: 0.5,
		},
	}}

	netQuota, ok := recalcQuotaFromRatios(info, map[string]float64{"seconds": 2})

	require.True(t, ok)
	// Legacy fixed-group path truncates 1.9*0.5 to zero before applying
	// request ratios. The independently computed original remains 1.9*2=3.
	assert.Zero(t, netQuota)
	assert.Equal(t, 3, info.PriceData.OriginalQuota)
}

func TestRecalculateTaskSubmitRatiosAuditsOnlyActiveChargeClamp(t *testing.T) {
	previousQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 1
	t.Cleanup(func() { common.QuotaPerUnit = previousQuotaPerUnit })

	newInfo := func(groupRatio float64) *relaycommon.RelayInfo {
		return &relaycommon.RelayInfo{PriceData: types.PriceData{
			ModelPrice: float64(common.MaxQuota) * 4,
			UsePrice:   true,
			GroupRatioInfo: types.GroupRatioInfo{
				GroupRatio: groupRatio,
			},
		}}
	}

	t.Run("inactive policy ignores overflowing informational original", func(t *testing.T) {
		info := newInfo(0.125)
		netQuota, ok := recalcQuotaFromRatios(info, map[string]float64{"identity": 1})

		require.True(t, ok)
		assert.Equal(t, common.MaxQuota/2, netQuota)
		assert.Nil(t, info.QuotaClamp)
	})

	t.Run("inactive policy still audits overflowing legacy net", func(t *testing.T) {
		info := newInfo(0.75)
		_, ok := recalcQuotaFromRatios(info, map[string]float64{"identity": 1})

		require.True(t, ok)
		require.NotNil(t, info.QuotaClamp)
		assert.Equal(t, common.QuotaClampOverflow, info.QuotaClamp.Kind)
		assert.Equal(t, float64(common.MaxQuota)*3, info.QuotaClamp.Original)
	})

	t.Run("active policy audits overflowing original", func(t *testing.T) {
		info := newInfo(0.125)
		info.GroupModelDiscountSnapshot = &groupdiscount.Snapshot{}
		_, ok := recalcQuotaFromRatios(info, map[string]float64{"identity": 1})

		require.True(t, ok)
		require.NotNil(t, info.QuotaClamp)
		assert.Equal(t, float64(common.MaxQuota)*4, info.QuotaClamp.Original)
	})
}

func TestResolveOriginTaskBindsMonthlyPolicyToRestoredOriginModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB = db
	t.Cleanup(func() {
		model.DB = previousDB
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(
		&model.Task{},
		&model.Channel{},
		&model.UserGroupModelMonthlyUsage{},
		&model.GroupModelDiscountSettlement{},
		&model.GroupModelDiscountAdjustment{},
	))

	previousTiered := ratio_setting.ModelTieredRatios2JSONString()
	previousContracts := ratio_setting.GroupGroupRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelTieredRatiosByJSONString(previousTiered))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(previousContracts))
	})
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{}`))
	admissionPolicies := `{
		"vip":{
			"resolved-exact":{"enabled":true,"effective_from":0,"effective_until":null,"timezone":"UTC","tiers":[{"min_monthly_original_quota":0,"ratio":0.8}]},
			"*":{"enabled":true,"effective_from":0,"effective_until":null,"timezone":"UTC","tiers":[{"min_monthly_original_quota":0,"ratio":0.7}]}
		}
	}`
	replacementPolicies := `{
		"vip":{
			"resolved-exact":{"enabled":true,"effective_from":0,"effective_until":null,"timezone":"UTC","tiers":[{"min_monthly_original_quota":0,"ratio":0.2}]},
			"*":{"enabled":true,"effective_from":0,"effective_until":null,"timezone":"UTC","tiers":[{"min_monthly_original_quota":0,"ratio":0.1}]}
		}
	}`

	channel := &model.Channel{
		Type:   constant.ChannelTypeOpenAI,
		Key:    "sk-origin-task",
		Status: common.ChannelStatusEnabled,
		Name:   "origin-task-channel",
		Models: "resolved-exact,resolved-wildcard",
		Group:  "vip",
	}
	require.NoError(t, db.Create(channel).Error)

	requestAt := time.Date(2026, time.August, 15, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name         string
		userID       int
		taskID       string
		originModel  string
		matchedModel string
		wantRatio    float64
	}{
		{
			name:         "exact model policy",
			userID:       7101,
			taskID:       "origin-exact-task",
			originModel:  "resolved-exact",
			matchedModel: "resolved-exact",
			wantRatio:    0.8,
		},
		{
			name:         "wildcard policy keeps real origin model",
			userID:       7102,
			taskID:       "origin-wildcard-task",
			originModel:  "resolved-wildcard",
			matchedModel: "*",
			wantRatio:    0.7,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, ratio_setting.UpdateModelTieredRatiosByJSONString(admissionPolicies))
			originTask := &model.Task{
				TaskID:    tt.taskID,
				UserId:    tt.userID,
				ChannelId: channel.Id,
				Properties: model.Properties{
					OriginModelName: tt.originModel,
				},
			}
			require.NoError(t, db.Create(originTask).Error)

			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/videos/"+tt.taskID+"/remix", nil)
			ctx.Params = gin.Params{{Key: "video_id", Value: tt.taskID}}
			info := &relaycommon.RelayInfo{
				UserId:        tt.userID,
				UserGroup:     "ordinary-user",
				UsingGroup:    "vip",
				StartTime:     requestAt,
				ChannelMeta:   &relaycommon.ChannelMeta{ChannelId: channel.Id},
				TaskRelayInfo: &relaycommon.TaskRelayInfo{},
				// This is the resolver produced at admission for a continuation
				// request whose model is only known after loading the origin task.
				GroupModelDiscountResolver: ratio_setting.CaptureModelTieredDiscountResolver(
					"ordinary-user", "", requestAt,
				),
			}
			require.NoError(t, ratio_setting.UpdateModelTieredRatiosByJSONString(replacementPolicies))

			require.Nil(t, ResolveOriginTask(ctx, info))
			assert.Equal(t, tt.originModel, info.OriginModelName)

			snapshot, active, err := info.ResolveGroupModelDiscount()
			require.NoError(t, err)
			require.True(t, active)
			assert.Equal(t, tt.originModel, snapshot.OriginModel)
			assert.Equal(t, tt.matchedModel, snapshot.MatchedModel)
			require.Len(t, snapshot.Tiers, 1)
			assert.Equal(t, tt.wantRatio, snapshot.Tiers[0].Ratio)

			reservation, err := model.ReserveGroupModelDiscount(model.GroupModelDiscountReserveInput{
				RequestID:     "settle-" + tt.taskID,
				UserID:        tt.userID,
				UsingGroup:    info.UsingGroup,
				OriginModel:   info.OriginModelName,
				Snapshot:      snapshot,
				OriginalQuota: 100,
			})
			require.NoError(t, err, "the restored model and frozen snapshot must form one ledger scope")
			assert.Equal(t, tt.originModel, reservation.Settlement.OriginModel)
		})
	}
}

func setupRelayChannelDB(t *testing.T) *gorm.DB {
	t.Helper()
	previousDB := model.DB
	previousType := common.MainDatabaseType()
	previousCache := common.MemoryCacheEnabled
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, database.AutoMigrate(&model.Channel{}))
	model.DB = database
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	common.MemoryCacheEnabled = false
	t.Cleanup(func() {
		model.DB = previousDB
		common.SetMainDatabaseType(previousType)
		common.MemoryCacheEnabled = previousCache
		require.NoError(t, sqlDB.Close())
	})
	return database
}

func TestRealtimeFetchAppliesChannelHeaderOverrides(t *testing.T) {
	database := setupRelayChannelDB(t)
	require.NoError(t, database.AutoMigrate(&model.Option{}))
	oldOptions := common.OptionMap
	common.OptionMap = make(map[string]string)
	t.Cleanup(func() { common.OptionMap = oldOptions })
	require.NoError(t, model.SaveModelRequestPolicy(model.ModelRequestPolicy{
		Model: "public", HeaderOverride: map[string]any{"X-Model": "public", "X-API-Key": "model-default", "X-Client": "{client_header:X-Client}"},
	}))
	service.InitHttpClient()
	requests := make(chan *http.Request, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Clone(r.Context())
		_, _ = w.Write([]byte(`{"name":"operations/task-1","done":false}`))
	}))
	t.Cleanup(server.Close)
	headerOverride := `{"X-API-Key":"{api_key}"}`
	channel := &model.Channel{
		Name: "realtime-header-override", Type: constant.ChannelTypeGemini,
		Key: "channel-key", BaseURL: &server.URL, HeaderOverride: &headerOverride,
	}
	require.NoError(t, database.Create(channel).Error)
	task := &model.Task{
		TaskID: "public-task", ChannelId: channel.Id,
		Properties: model.Properties{OriginModelName: "public", UpstreamModelName: "upstream"},
		Status:     model.TaskStatusInProgress, Progress: "50%",
		PrivateData: model.TaskPrivateData{
			Key: "saved-key", UpstreamTaskID: base64.RawURLEncoding.EncodeToString([]byte("operations/task-1")),
		},
	}

	tryRealtimeFetch(task, true)

	require.Len(t, requests, 1)
	request := <-requests
	assert.Equal(t, "/v1beta/operations/task-1", request.URL.Path)
	assert.Equal(t, "saved-key", request.Header.Get("X-API-Key"))
	assert.Equal(t, "public", request.Header.Get("X-Model"))
	assert.Empty(t, request.Header.Get("X-Client"))
	assert.Equal(t, "saved-key", request.Header.Get("X-Goog-Api-Key"))
}

func TestRealtimeFetchRefundsTaskItFindsFailed(t *testing.T) {
	database := setupRelayChannelDB(t)
	require.NoError(t, database.AutoMigrate(&model.Task{}, &model.User{}, &model.Log{}))
	previousLogDB := model.LOG_DB
	previousFactory := service.GetTaskAdaptorFunc
	previousRedis := common.RedisEnabled
	model.LOG_DB = database
	common.RedisEnabled = false
	service.GetTaskAdaptorFunc = func(platform constant.TaskPlatform) service.TaskPollingAdaptor {
		if adaptor := GetTaskAdaptor(platform); adaptor != nil {
			return adaptor
		}
		return nil
	}
	t.Cleanup(func() {
		model.LOG_DB = previousLogDB
		service.GetTaskAdaptorFunc = previousFactory
		common.RedisEnabled = previousRedis
	})
	service.InitHttpClient()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"name":"operations/task-1","done":true,"error":{"code":3,"message":"blocked by safety"}}`))
	}))
	t.Cleanup(server.Close)
	channel := &model.Channel{Name: "realtime-refund", Type: constant.ChannelTypeGemini, Key: "channel-key", BaseURL: &server.URL}
	require.NoError(t, database.Create(channel).Error)
	require.NoError(t, database.Create(&model.User{Id: 7, Username: "realtime-owner", Quota: 100}).Error)
	task := &model.Task{
		TaskID: "public-task", Platform: constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeGemini)),
		UserId: 7, ChannelId: channel.Id, Quota: 1000,
		Status: model.TaskStatusInProgress, Progress: "50%",
		PrivateData: model.TaskPrivateData{
			Key: "channel-key", UpstreamTaskID: base64.RawURLEncoding.EncodeToString([]byte("operations/task-1")),
		},
	}
	require.NoError(t, database.Create(task).Error)

	tryRealtimeFetch(task, true)

	var stored model.Task
	require.NoError(t, database.First(&stored, task.ID).Error)
	assert.Equal(t, model.TaskStatus(model.TaskStatusFailure), stored.Status)
	assert.Equal(t, "blocked by safety", stored.FailReason)
	assert.Zero(t, stored.Quota, "the failed task is refunded")
	var user model.User
	require.NoError(t, database.First(&user, 7).Error)
	assert.Equal(t, 1100, user.Quota)
}

func TestApplyChannelPinPreservesOriginTasksAndRetryMode(t *testing.T) {
	database := setupRelayChannelDB(t)
	channel := &model.Channel{Name: "origin-channel", Key: "sk-test", Status: common.ChannelStatusEnabled, Type: constant.ChannelTypeDoubaoVideo}
	require.NoError(t, database.Create(channel).Error)
	originTask := &model.Task{
		TaskID: "task-lock", ChannelId: channel.Id, Action: "text_to_video", Status: model.TaskStatusSuccess,
		PrivateData: model.TaskPrivateData{UpstreamTaskID: "upstream-task-lock"},
		Data:        []byte(`{"id":"upstream-task-lock"}`),
	}

	for _, tc := range []struct {
		name     string
		tokenPin bool
		apply    func(*gin.Context, *relaycommon.RelayInfo) *dto.TaskError
	}{
		{name: "origin affinity", apply: ApplyOriginTaskAffinity},
		{name: "same channel retry", apply: ApplyChannelPin},
		{name: "token pin suppresses channel lock", tokenPin: true, apply: ApplyChannelPin},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			common.SetContextKey(c, constant.ContextKeyOriginTasks, []*model.Task{originTask})
			constraints := service.GetChannelConstraints(c)
			constraints.AddPin(dto.ChannelPin{ChannelId: channel.Id, Source: dto.PinSourceOriginTask, Rank: dto.PinRankOriginTask, RetryMode: dto.PinRetrySameChannel})
			if tc.tokenPin {
				constraints.AddPin(dto.ChannelPin{ChannelId: channel.Id, Source: dto.PinSourceToken, Rank: dto.PinRankToken, RetryMode: dto.PinRetrySingleAttempt})
			}
			info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{}}
			require.Nil(t, tc.apply(c, info))
			if tc.tokenPin {
				assert.Nil(t, info.LockedChannel)
			} else {
				locked, ok := info.LockedChannel.(*model.Channel)
				require.True(t, ok)
				require.NotNil(t, locked)
				assert.Equal(t, channel.Id, locked.Id)
			}
			require.Len(t, info.OriginTasks, 1)
			assert.Equal(t, "task-lock", info.OriginTasks[0].TaskID)
			assert.Equal(t, "upstream-task-lock", info.OriginTasks[0].UpstreamTaskID)
			assert.Equal(t, "text_to_video", info.OriginTasks[0].Action)
			assert.Equal(t, string(model.TaskStatusSuccess), info.OriginTasks[0].Status)
			assert.Equal(t, []byte(originTask.Data), info.OriginTasks[0].Data)
		})
	}
}

func TestManagedTaskUndeliveredSuccessDebitsMeasuredUsageOnlyOnPinnedKey(t *testing.T) {
	db := setupRelayChannelDB(t)
	require.NoError(t, db.AutoMigrate(&model.ChannelModelOverride{}, &model.MultiKeyWallet{}, &model.MultiKeyLease{}, &model.MultiKeyLedgerEntry{}))
	ch := &model.Channel{Name: "continuation", Models: "video", Key: "first\nsecond", Status: common.ChannelStatusEnabled,
		ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeyManaged: true, MultiKeySize: 2}}
	require.NoError(t, db.Create(ch).Error)
	require.NoError(t, db.Create(&model.ChannelModelOverride{ChannelId: ch.Id, Model: "video", CostUnit: model.CostPerSecond, CostPrice: common.GetPointer(0.25)}).Error)
	wallets, err := model.ListMultiKeyWallets(db, ch)
	require.NoError(t, err)
	require.Len(t, wallets, 2)
	require.NoError(t, db.Model(&wallets[1]).Updates(map[string]any{
		"balance_enabled": true, "balance_nano": int64(1_500_000_000), "discount_bps": 5000,
	}).Error)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	t.Cleanup(func() { service.ReleaseRequestMultiKey(c) })
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", nil)
	origin := &model.Task{ChannelId: ch.Id, PrivateData: model.TaskPrivateData{MultiKeyLeaseID: "prior-lease", Key: "second"}}
	common.SetContextKey(c, constant.ContextKeyOriginTasks, []*model.Task{origin})
	service.GetChannelConstraints(c).AddPin(dto.ChannelPin{ChannelId: ch.Id, Source: dto.PinSourceOriginTask, RetryMode: dto.PinRetrySameChannel})
	info := &relaycommon.RelayInfo{OriginModelName: "video", ChannelMeta: &relaycommon.ChannelMeta{ChannelId: ch.Id, ApiKey: "first"}, TaskRelayInfo: &relaycommon.TaskRelayInfo{PublicTaskID: "continuation"}}
	require.Nil(t, ApplyChannelPin(c, info))
	assert.Equal(t, "second", info.ApiKey)
	lease, cost := model.GetMultiKeyLease(c), model.GetMultiKeyCost(c)
	require.NotNil(t, lease)
	require.NotNil(t, cost)
	require.ErrorIs(t, reserveTaskKeyCost(lease, cost, info, nil, 16), model.ErrMultiKeyUnavailable)
	require.NoError(t, reserveTaskKeyCost(lease, cost, info, nil, 8))
	wallets, err = model.ListMultiKeyWallets(db, ch)
	require.NoError(t, err)
	assert.Equal(t, int64(1_000_000_000), wallets[1].ReservedNano)
	result := &TaskSubmitResult{CostSnapshot: cost, Immediate: &relaycommon.TaskInfo{Status: model.TaskStatusSuccess, UsageFacts: map[string]any{"seconds": float64(4)}}}
	SettleUndeliveredMultiKeyTask(c, info, result)
	SettleUndeliveredMultiKeyTask(c, info, result)
	wallets, err = model.ListMultiKeyWallets(db, ch)
	require.NoError(t, err)
	assert.Zero(t, wallets[0].UsedNano)
	assert.Equal(t, int64(1_000_000_000), wallets[1].BalanceNano)
	assert.Zero(t, wallets[1].InFlight)
	assert.Zero(t, wallets[1].ReservedNano)
}

func TestReserveTaskSubmitQuotaUsesNewGroupMonthlyOriginalOnRetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousQuotaPerUnit := common.QuotaPerUnit
	previousPrices := ratio_setting.ModelPrice2JSONString()
	previousGroups := ratio_setting.GroupRatio2JSONString()
	previousTiered := ratio_setting.ModelTieredRatios2JSONString()
	previousContracts := ratio_setting.GroupGroupRatio2JSONString()
	t.Cleanup(func() {
		common.QuotaPerUnit = previousQuotaPerUnit
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(previousPrices))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(previousGroups))
		require.NoError(t, ratio_setting.UpdateModelTieredRatiosByJSONString(previousTiered))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(previousContracts))
	})

	common.QuotaPerUnit = 1_000
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{}`))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"task-retry-model":1}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"legacy-low":0.1,"monthly-protected":0.1}`))
	require.NoError(t, ratio_setting.UpdateModelTieredRatiosByJSONString(`{
		"monthly-protected":{
			"task-retry-model":{"enabled":true,"effective_from":0,"effective_until":null,"timezone":"UTC","tiers":[{"min_monthly_original_quota":0,"ratio":0.8}]}
		}
	}`))

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", nil)
	requestAt := time.Date(2026, time.August, 15, 12, 0, 0, 0, time.UTC)
	info := &relaycommon.RelayInfo{
		UserGroup:       "ordinary-user",
		UsingGroup:      "legacy-low",
		OriginModelName: "task-retry-model",
		StartTime:       requestAt,
		GroupModelDiscountResolver: ratio_setting.CaptureModelTieredDiscountResolver(
			"ordinary-user", "task-retry-model", requestAt,
		),
	}
	legacyPrice, err := relayhelper.ModelPriceHelperPerCall(ctx, info)
	require.NoError(t, err)
	require.Nil(t, info.GroupModelDiscountSnapshot)
	assert.Equal(t, 100, legacyPrice.Quota)

	reserveErr := errors.New("insufficient quota while raising retry reservation")
	billing := &taskReserveRecordingBilling{preConsumed: legacyPrice.Quota, reserveErr: reserveErr}
	info.Billing = billing
	info.PriceData = legacyPrice

	// Auto routing retries the same request in a group protected by a monthly
	// policy. Repricing still has the same legacy fallback net, but the safe
	// reservation target becomes the true pre-group original quota.
	info.UsingGroup = "monthly-protected"
	monthlyPrice, err := relayhelper.ModelPriceHelperPerCall(ctx, info)
	require.NoError(t, err)
	info.PriceData = monthlyPrice
	require.NotNil(t, info.GroupModelDiscountSnapshot)
	assert.Equal(t, 100, monthlyPrice.Quota)
	assert.Equal(t, 1_000, monthlyPrice.OriginalQuota)

	taskErr := reserveTaskSubmitQuota(ctx, info)
	require.NotNil(t, taskErr)
	assert.ErrorIs(t, taskErr.Error, reserveErr)
	assert.Empty(t, billing.reserves, "task admission must not use the debt-permitting post-upstream reserve path")
	assert.Equal(t, []int{1_000}, billing.admissionReserves)
}

func TestRelayTaskSubmitRetryRejectsMonthlyOriginalBeforeUpstream(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousDB := model.DB
	previousRedisEnabled := common.RedisEnabled
	previousBatchUpdateEnabled := common.BatchUpdateEnabled
	previousQuotaPerUnit := common.QuotaPerUnit
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB = db
	common.RedisEnabled = false
	common.BatchUpdateEnabled = false
	common.QuotaPerUnit = 1_000
	t.Cleanup(func() {
		model.DB = previousDB
		common.RedisEnabled = previousRedisEnabled
		common.BatchUpdateEnabled = previousBatchUpdateEnabled
		common.QuotaPerUnit = previousQuotaPerUnit
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(
		&model.User{},
		&model.Token{},
		&model.UserSubscription{},
		&model.BillingAdmissionReserveOperation{},
	))

	previousPrices := ratio_setting.ModelPrice2JSONString()
	previousGroups := ratio_setting.GroupRatio2JSONString()
	previousTiered := ratio_setting.ModelTieredRatios2JSONString()
	previousContracts := ratio_setting.GroupGroupRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(previousPrices))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(previousGroups))
		require.NoError(t, ratio_setting.UpdateModelTieredRatiosByJSONString(previousTiered))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(previousContracts))
	})
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{}`))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"task-strict-retry":1}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"legacy-low":0.1,"monthly-protected":0.1}`))
	require.NoError(t, ratio_setting.UpdateModelTieredRatiosByJSONString(`{
		"monthly-protected":{
			"task-strict-retry":{"enabled":true,"effective_from":0,"effective_until":null,"timezone":"UTC","tiers":[{"min_monthly_original_quota":0,"ratio":0.8}]}
		}
	}`))

	const (
		userID   = 78901
		tokenID  = 78902
		tokenKey = "task-strict-retry-token"
	)
	require.NoError(t, db.Create(&model.User{
		Id:       userID,
		Username: "task-strict-retry-user",
		Status:   common.UserStatusEnabled,
		Group:    "ordinary-user",
		Quota:    150,
	}).Error)
	require.NoError(t, db.Create(&model.Token{
		Id:             tokenID,
		UserId:         userID,
		Key:            tokenKey,
		Name:           "task-strict-retry-token",
		Status:         common.TokenStatusEnabled,
		ExpiredTime:    -1,
		RemainQuota:    150,
		UnlimitedQuota: false,
	}).Error)

	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		upstreamCalls.Add(1)
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"base_resp":{"status_code":0},"task_id":"must-not-exist"}`))
	}))
	t.Cleanup(upstream.Close)

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", bytes.NewBufferString(`{"prompt":"hello"}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(ctx, constant.ContextKeyChannelType, constant.ChannelTypeMiniMax)
	common.SetContextKey(ctx, constant.ContextKeyChannelId, 991)
	common.SetContextKey(ctx, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(ctx, constant.ContextKeyChannelKey, "sk-upstream")
	common.SetContextKey(ctx, constant.ContextKeyOriginalModel, "task-strict-retry")

	requestAt := time.Date(2026, time.August, 15, 12, 0, 0, 0, time.UTC)
	info := &relaycommon.RelayInfo{
		RequestId:       "task-strict-retry-request",
		UserId:          userID,
		UserQuota:       150,
		UserGroup:       "ordinary-user",
		UsingGroup:      "legacy-low",
		OriginModelName: "task-strict-retry",
		TokenId:         tokenID,
		TokenKey:        tokenKey,
		StartTime:       requestAt,
		ForcePreConsume: true,
		TaskRelayInfo:   &relaycommon.TaskRelayInfo{},
		UserSetting: relaykitdto.UserSetting{
			BillingPreference: "wallet_only",
		},
		GroupModelDiscountResolver: ratio_setting.CaptureModelTieredDiscountResolver(
			"ordinary-user", "task-strict-retry", requestAt,
		),
		GroupModelDiscountResolverOriginModel: "task-strict-retry",
	}
	legacyPrice, err := relayhelper.ModelPriceHelperPerCall(ctx, info)
	require.NoError(t, err)
	info.PriceData = legacyPrice
	require.Equal(t, 100, legacyPrice.Quota)
	require.Nil(t, service.PreConsumeBilling(ctx, legacyPrice.Quota, info))

	// Auto-group selection has moved this retry to the monthly-protected group.
	// RelayTaskSubmit must reprice and atomically raise the existing reservation
	// to the 1,000 original quota before it can reach BuildRequest/DoRequest.
	info.UsingGroup = "monthly-protected"
	result, taskErr := RelayTaskSubmit(ctx, info)
	require.Nil(t, result)
	require.NotNil(t, taskErr)
	assert.Equal(t, http.StatusForbidden, taskErr.StatusCode)
	assert.Equal(t, int32(0), upstreamCalls.Load())

	var user model.User
	require.NoError(t, db.First(&user, userID).Error)
	assert.Equal(t, 50, user.Quota)
	var token model.Token
	require.NoError(t, db.First(&token, tokenID).Error)
	assert.Equal(t, 50, token.RemainQuota)
}
func TestTaskModel2DtoNormalizesLegacyAction(t *testing.T) {
	task := &model.Task{Action: "firstTailGenerate"}

	dtoTask := TaskModel2Dto(nil, task)

	assert.Equal(t, constant.TaskActionFirstTailToVideo, dtoTask.Action)
	assert.Equal(t, "firstTailGenerate", task.Action)
}

const mappingOrderSubmitPlugin = `
export const meta = {apiVersion:1,key:"maporder",name:"Map Order",version:"1.0.0",author:{name:"Test"},models:["declared-model"],fetchMode:"per_task"};
export function buildSubmitRequest(ctx) {
  return {url: ctx.baseUrl+"/submit", method:"POST", body:{upstreamModel: ctx.upstreamModel, model: ctx.model}, action:"text_to_video"};
}
export function parseSubmitResponse(){return {taskId:"1"};}
export function buildQueryRequest(){return {url:"https://provider.example"};}
export function parseTaskResult(){return {status:"SUCCESS"};}
`

const mappingOrderRewritePlugin = `
export const meta = {apiVersion:1,key:"maporder-rw",name:"Map Order RW",version:"1.0.0",author:{name:"Test"},models:["declared-model"],fetchMode:"per_task"};
export function buildSubmitRequest(ctx) {
  return {url: ctx.baseUrl+"/submit", method:"POST", body:{upstreamModel: ctx.upstreamModel}, rewriteModel:"rewritten"};
}
export function parseSubmitResponse(){return {taskId:"1"};}
export function buildQueryRequest(){return {url:"https://provider.example"};}
export function parseTaskResult(){return {status:"SUCCESS"};}
`

func pinMappingOrderPlugin(t *testing.T, c *gin.Context, source string) {
	t.Helper()
	plugin, err := pluginruntime.NewRegistry().Register(source, pluginruntime.Options{})
	require.NoError(t, err)
	c.Set(pluginruntime.ContextKeyPinnedPlugin, pluginruntime.PinnedPlugin{Plugin: plugin})
}

func newTaskSubmitContext(t *testing.T, originalModel, mapping string) (*gin.Context, *relaycommon.RelayInfo) {
	t.Helper()
	require.NoError(t, i18n.Init())
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", nil)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, originalModel)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, "https://provider.example")
	if mapping != "" {
		c.Set("model_mapping", mapping)
	}
	c.Set("task_request", map[string]any{"prompt": "p"})
	return c, &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{}}
}

func TestRelayTaskSubmitMapsBeforeValidateWhenOriginSet(t *testing.T) {
	const mapping = `{"alias-model":"mid-model","mid-model":"declared-model"}`

	c, info := newTaskSubmitContext(t, "alias-model", mapping)
	pinMappingOrderPlugin(t, c, mappingOrderSubmitPlugin)
	info.OriginModelName = "alias-model"

	_, taskErr := RelayTaskSubmit(c, info)
	require.NotNil(t, taskErr)
	assert.Equal(t, "model_price_error", taskErr.Code)
	assert.Equal(t, "alias-model", info.OriginModelName)
	assert.Equal(t, "declared-model", info.UpstreamModelName)
	assert.True(t, info.IsModelMapped)
}

func TestRelayTaskSubmitDeclaredNameWithoutMappingIsUnchanged(t *testing.T) {
	c, info := newTaskSubmitContext(t, "declared-model", "")
	pinMappingOrderPlugin(t, c, mappingOrderSubmitPlugin)
	info.OriginModelName = "declared-model"

	_, taskErr := RelayTaskSubmit(c, info)
	require.NotNil(t, taskErr)
	assert.Equal(t, "model_price_error", taskErr.Code)
	assert.Equal(t, "declared-model", info.OriginModelName)
	assert.Equal(t, "declared-model", info.UpstreamModelName)
	assert.False(t, info.IsModelMapped)
}

func TestRelayTaskSubmitDoesNotApplyMappingTwice(t *testing.T) {
	c, info := newTaskSubmitContext(t, "alias-model", `{"alias-model":"declared-model"}`)
	pinMappingOrderPlugin(t, c, mappingOrderRewritePlugin)
	info.OriginModelName = "alias-model"

	_, taskErr := RelayTaskSubmit(c, info)
	require.NotNil(t, taskErr)
	assert.Equal(t, "model_price_error", taskErr.Code)
	assert.Equal(t, "rewritten", info.UpstreamModelName, "late mapping would overwrite rewriteModel with the chain tail")
	assert.Equal(t, "alias-model", info.OriginModelName)
}

func TestRelayTaskSubmitEmptyOriginKeepsLateMapping(t *testing.T) {
	plugin, err := pluginruntime.NewRegistry().Register(mappingOrderSubmitPlugin, pluginruntime.Options{})
	require.NoError(t, err)
	synthesized := service.CoverTaskActionToModelName(constant.TaskPlatform(plugin.Meta.Key), "text_to_video")
	c, info := newTaskSubmitContext(t, "pre-validate-upstream",
		`{"pre-validate-upstream":"should-not-apply-early","`+synthesized+`":"legacy-tail"}`)
	c.Set(pluginruntime.ContextKeyPinnedPlugin, pluginruntime.PinnedPlugin{Plugin: plugin})
	info.OriginModelName = ""

	_, taskErr := RelayTaskSubmit(c, info)
	require.NotNil(t, taskErr)
	assert.Equal(t, "model_price_error", taskErr.Code)
	assert.Equal(t, synthesized, info.OriginModelName)
	assert.Equal(t, "legacy-tail", info.UpstreamModelName)
	assert.True(t, info.IsModelMapped)
}

const billingFallbackPlugin = `
export const meta = {apiVersion:1,key:"bill-fallback",name:"Bill Fallback",version:"1.0.0",author:{name:"Test"},models:["declared-model"],fetchMode:"per_task"};
export function buildSubmitRequest(ctx) {
  return {url: ctx.baseUrl+"/submit", method:"POST", body:{upstreamModel: ctx.upstreamModel, model: ctx.model}, action:"text_to_video"};
}
export function parseSubmitResponse(){return {taskId:"1"};}
export function buildQueryRequest(){return {url:"https://provider.example"};}
export function parseTaskResult(){return {status:"SUCCESS"};}
`

func saveBillingConfig(t *testing.T) {
	t.Helper()
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
}

func TestRelayTaskSubmitUsesPublicModelWithoutMappedPriceFallback(t *testing.T) {
	const mapping = `{"alias-model":"declared-model"}`
	const aliasExpr = `tier("alias", 2)`
	const tailExpr = `tier("tail", 3)`
	const legacyExpr = `tier("legacy", u("old_units") * 2)`

	tests := []struct {
		name       string
		modes      map[string]string
		exprs      map[string]string
		wantTiered bool
		wantExpr   string
		source     string
	}{
		{
			name:       "alias own tiered wins",
			modes:      map[string]string{"alias-model": "tiered_expr", "declared-model": "tiered_expr"},
			exprs:      map[string]string{"alias-model": aliasExpr, "declared-model": tailExpr},
			wantTiered: true,
			wantExpr:   aliasExpr,
		},
		{
			name:       "unpriced public model ignores target price",
			modes:      map[string]string{"declared-model": "tiered_expr"},
			exprs:      map[string]string{"declared-model": tailExpr},
			wantTiered: false,
		},
		{
			name:       "explicit public ratio never inherits target price",
			modes:      map[string]string{"alias-model": "ratio", "declared-model": "tiered_expr"},
			exprs:      map[string]string{"declared-model": tailExpr},
			wantTiered: false,
		},
		{
			name:       "stored expression keeps running after schema narrows",
			modes:      map[string]string{"alias-model": "tiered_expr"},
			exprs:      map[string]string{"alias-model": legacyExpr},
			wantTiered: true,
			wantExpr:   legacyExpr,
			source: strings.Replace(billingFallbackPlugin, `fetchMode:"per_task"`, `fetchMode:"per_task", usageSchema:{old_units:{type:"number",unit:"count"}}, usageProfiles:[{models:["declared-model"],schema:{seconds:{type:"number",unit:"second"}}}]`, 1) + `
export function extractUsage(){return {old_units:2};}
`,
		},
		{
			name:       "neither tiered uses ordinary pricing",
			wantTiered: false,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			saveBillingConfig(t)
			if len(testCase.modes) > 0 {
				modeJSON, marshalErr := common.Marshal(testCase.modes)
				require.NoError(t, marshalErr)
				exprJSON, marshalErr := common.Marshal(testCase.exprs)
				require.NoError(t, marshalErr)
				require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
					"billing_setting.billing_mode": string(modeJSON),
					"billing_setting.billing_expr": string(exprJSON),
				}))
				if testCase.wantTiered {
					require.Equal(t, billing_setting.BillingModeTieredExpr, billing_setting.GetBillingMode("alias-model"))
				} else {
					require.Equal(t, billing_setting.BillingModeRatio, billing_setting.GetBillingMode("alias-model"))
					require.Equal(t, billing_setting.BillingModeTieredExpr, billing_setting.GetBillingMode("declared-model"))
				}
			}

			c, info := newTaskSubmitContext(t, "alias-model", mapping)
			c.Set("group", "default")
			info.UserGroup = "default"
			info.UsingGroup = "default"
			source := testCase.source
			if source == "" {
				source = billingFallbackPlugin
			}
			pinMappingOrderPlugin(t, c, source)
			info.OriginModelName = "alias-model"

			_, taskErr := RelayTaskSubmit(c, info)
			require.NotNil(t, taskErr)
			assert.Equal(t, "alias-model", info.OriginModelName)
			assert.Equal(t, "declared-model", info.UpstreamModelName)
			assert.True(t, info.IsModelMapped)

			task := model.InitTask(constant.TaskPlatform("bill-fallback"), info)
			assert.Equal(t, "alias-model", task.Properties.OriginModelName)
			assert.Equal(t, "declared-model", task.Properties.UpstreamModelName)

			if testCase.wantTiered {
				require.NotNil(t, info.TieredBillingSnapshot, "submission error: %+v", taskErr)
				assert.Equal(t, "alias-model", info.TieredBillingSnapshot.ModelName)
				assert.Equal(t, testCase.wantExpr, info.TieredBillingSnapshot.ExprString)
				assert.Equal(t, billingexpr.ExprHashString(testCase.wantExpr), info.TieredBillingSnapshot.ExprHash)
				assert.NotEqual(t, "model_price_error", taskErr.Code)
				if testCase.wantExpr == legacyExpr {
					assert.Equal(t, 4*common.QuotaPerUnit, info.TieredBillingSnapshot.EstimatedQuotaBeforeGroup)
				}
			} else {
				assert.Nil(t, info.TieredBillingSnapshot)
				assert.Equal(t, "model_price_error", taskErr.Code)
			}
		})
	}
}

func TestHistoricalTaskVideoSettlement(t *testing.T) {
	for _, tc := range []struct {
		name, key, unit string
		want            int
	}{
		{"group rate", service.GroupPriceVideoSecondsFact, "second", 600},
		{"original provider expression", "seconds", "", 900},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expr := fmt.Sprintf(`tier("video", u(%q) * 0.1)`, tc.key)
			frozen := &billingexpr.BillingSnapshot{TaskUsageBilling: true, GroupModelPriceUnit: tc.unit, ExprString: expr, ExprHash: billingexpr.ExprHashString(expr), QuotaPerUnit: 1000, GroupRatio: 1, UsageFacts: map[string]any{tc.key: 5.0}}
			price, err := service.ComputeTaskUsagePrice(frozen, &relaycommon.TaskInfo{
				UsageFacts: map[string]any{"seconds": 9.0},
				Usage:      &types.TaskUsage{Kind: types.TaskUsageKindVideoDuration, Unit: types.TaskUsageUnitSecond, Input: 3, Output: 6, Total: 9},
			})
			require.NoError(t, err)
			assert.Equal(t, tc.want, price.ActualQuotaAfterGroup)
		})
	}
}

func TestSharedTaskBillingExpressionSelectionAndFrozenSettlement(t *testing.T) {
	const baseExpr = `tier("base", u("seconds") * 2)`
	const alphaExpr = `tier("alpha", u("seconds") * 3)`
	const betaExpr = `tier("beta", u("credits") * 5)`
	const aliasExpr = `tier("alias", u("credits") * 7)`
	const videoExpr = `u("resolution") == "720P" ? tier("720P", u("seconds") * 0.6) : tier("1080P", u("seconds") * 1.2)`
	for _, tc := range []struct {
		name, plugin, model, mapping, modelExpr, mode, wantExpr string
		frozenPlugin, frozenExpr                                string
		variants                                                map[string]string
		wantPriceError, profiled                                bool
	}{
		{name: "credit-based provider uses the public video rate", plugin: "billing-beta", model: "declared-model", modelExpr: videoExpr, mode: "tiered_expr", variants: map[string]string{"billing-beta::declared-model": betaExpr}, wantExpr: videoExpr},
		{name: "cost expression never replaces model price", plugin: "billing-alpha", model: "declared-model", modelExpr: baseExpr, mode: "tiered_expr", variants: map[string]string{"billing-alpha::declared-model": alphaExpr}, wantExpr: baseExpr},
		{name: "cost alone cannot configure customer pricing", plugin: "billing-beta", model: "declared-model", mode: "ratio", variants: map[string]string{"billing-beta::declared-model": betaExpr}, wantPriceError: true},
		{name: "model expression fallback", plugin: "billing-alpha", model: "declared-model", modelExpr: baseExpr, mode: "tiered_expr", wantExpr: baseExpr},
		{name: "mapped costs cannot price an unconfigured alias", plugin: "billing-beta", model: "alias-model", mapping: `{"alias-model":"declared-model"}`, modelExpr: baseExpr, mode: "tiered_expr", variants: map[string]string{"billing-beta::declared-model": betaExpr, "billing-beta::alias-model": aliasExpr}, wantPriceError: true},
		{name: "unconfigured plugin cannot use another schema", plugin: "billing-beta", model: "declared-model", modelExpr: baseExpr, mode: "tiered_expr", wantPriceError: true},
		{name: "missing usage in skipped branch remains incompatible", plugin: "billing-beta", model: "declared-model", modelExpr: `true ? tier("free", 0) : tier("missing", u("seconds"))`, mode: "tiered_expr", wantPriceError: true},
		{name: "same plugin retry keeps frozen expression", plugin: "billing-alpha", model: "declared-model", modelExpr: baseExpr, mode: "tiered_expr", variants: map[string]string{"billing-alpha::declared-model": alphaExpr}, frozenPlugin: "billing-alpha", frozenExpr: baseExpr, wantExpr: baseExpr},
		{name: "same plugin with changed mapping retains the model price", plugin: "billing-alpha", model: "declared-model", mapping: `{"declared-model":"ep-endpoint"}`, modelExpr: alphaExpr, mode: "tiered_expr", frozenPlugin: "billing-alpha", frozenExpr: baseExpr, wantExpr: baseExpr},
		{name: "different plugin retry keeps the same customer expression", plugin: "billing-alpha", model: "declared-model", modelExpr: alphaExpr, mode: "tiered_expr", frozenPlugin: "billing-beta", frozenExpr: baseExpr, variants: map[string]string{"billing-alpha::declared-model": alphaExpr}, wantExpr: baseExpr},
		{name: "endpoint mapping keeps the declared profile", plugin: "billing-beta", model: "declared-model", mapping: `{"declared-model":"ep-endpoint"}`, modelExpr: betaExpr, mode: "tiered_expr", variants: map[string]string{"billing-beta::declared-model": aliasExpr}, wantExpr: betaExpr, profiled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saveBillingConfig(t)
			registry := pluginruntime.NewRegistry()
			for _, spec := range []struct{ key, field, unit string }{{"billing-alpha", "seconds", "second"}, {"billing-beta", "credits", "credit"}} {
				source := strings.ReplaceAll(billingFallbackPlugin, "bill-fallback", spec.key)
				schema := `usageSchema:{` + spec.field + `:{type:"number",unit:"` + spec.unit + `"}}`
				if tc.modelExpr == videoExpr && spec.key == "billing-alpha" {
					schema = `usageSchema:{seconds:{type:"number",unit:"second"},resolution:{enum:["720P","1080P"]}}`
				}
				if tc.profiled && spec.key == "billing-beta" {
					// The endpoint ID is undeclared, so only the declared model's profile carries this schema.
					schema = `usageSchema:{seconds:{type:"number",unit:"second"}},usageProfiles:[{models:["declared-model"],schema:{` + spec.field + `:{type:"number",unit:"` + spec.unit + `"}}}]`
				}
				source = strings.Replace(source, `fetchMode:"per_task"`, `fetchMode:"per_task",`+schema, 1)
				source += `export function extractUsage(){return {` + spec.field + `:2};}`
				_, err := registry.Register(source, pluginruntime.Options{})
				require.NoError(t, err)
			}
			variants := tc.variants
			if variants == nil {
				variants = map[string]string{}
			}
			rawVariants, err := common.Marshal(variants)
			require.NoError(t, err)
			modes, err := common.Marshal(map[string]string{"declared-model": tc.mode})
			require.NoError(t, err)
			expressions, err := common.Marshal(map[string]string{"declared-model": tc.modelExpr})
			require.NoError(t, err)
			require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
				billing_setting.PluginBillingExprOption: string(rawVariants), "billing_setting.billing_mode": string(modes), "billing_setting.billing_expr": string(expressions),
			}))
			c, info := newTaskSubmitContext(t, tc.model, tc.mapping)
			c.Set("group", "default")
			c.Set("task_plugin_key", tc.plugin)
			info.UserGroup = "default"
			info.UsingGroup = "default"
			info.OriginModelName = tc.model
			plugin, ok := registry.Generation().Get(tc.plugin)
			require.True(t, ok)
			c.Set(pluginruntime.ContextKeyPinnedPlugin, pluginruntime.PinnedPlugin{Generation: registry.Generation(), Plugin: plugin})
			if tc.modelExpr == videoExpr {
				require.NoError(t, service.PrepareVideoRouting(c, tc.model, []byte(`{"seconds":5,"resolution":"720p"}`)))
			}
			if tc.frozenPlugin != "" {
				info.TieredBillingSnapshot = &billingexpr.BillingSnapshot{
					BillingMode: "tiered_expr", TaskUsageBilling: true, ModelName: tc.model,
					TaskPluginKey: tc.frozenPlugin, ExprString: tc.frozenExpr, QuotaPerUnit: common.QuotaPerUnit,
				}
			}
			_, taskErr := RelayTaskSubmit(c, info)
			require.NotNil(t, taskErr) // This fixture stops at reservation, before upstream submission.
			if tc.wantPriceError {
				assert.Equal(t, "model_price_error", taskErr.Code)
				assert.Nil(t, info.TieredBillingSnapshot)
				return
			}
			require.NotNil(t, info.TieredBillingSnapshot, "submission error: %+v", taskErr)
			assert.Equal(t, tc.wantExpr, info.TieredBillingSnapshot.ExprString)
			assert.NotEqual(t, "model_price_error", taskErr.Code)
			require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{billing_setting.PluginBillingExprOption: `{}`, "billing_setting.billing_expr": `{}`}))
			if tc.modelExpr == videoExpr {
				snapshot := info.TieredBillingSnapshot
				assert.Equal(t, "720P", snapshot.EstimatedTier)
				assert.Equal(t, common.QuotaRound(3*common.QuotaPerUnit), snapshot.EstimatedQuotaAfterGroup)
				// A provider can bill the input and output duration together.
				// Retail seconds must still agree with an output-only provider.
				for _, measured := range []*relaycommon.TaskInfo{
					{UsageFacts: map[string]any{"credits": 30.0, "seconds": 6.0, "resolution": "1080p"}},
					{UsageFacts: map[string]any{"seconds": 13.5}, Usage: &types.TaskUsage{Kind: types.TaskUsageKindVideoDuration, Unit: types.TaskUsageUnitSecond, Input: 7.5, Output: 6, Total: 13.5}},
				} {
					persisted, err := common.Marshal(snapshot)
					require.NoError(t, err)
					var frozen billingexpr.BillingSnapshot
					require.NoError(t, common.Unmarshal(persisted, &frozen))
					final, err := service.ComputeTaskUsagePrice(&frozen, measured)
					require.NoError(t, err)
					assert.Equal(t, "720P", final.MatchedTier)
					assert.Equal(t, common.QuotaRound(3.6*common.QuotaPerUnit), final.ActualQuotaAfterGroup)
					assert.Equal(t, 6.0, frozen.UsageFacts["seconds"])
					if measured.Usage != nil {
						assert.Equal(t, 13.5, measured.UsageFacts["seconds"], "preserve the provider's cost meter")
					}
				}
				return
			}
			field := "seconds"
			if tc.plugin == "billing-beta" {
				field = "credits"
			}
			result, usage, err := service.EvaluateTaskCompletionUsage(info.TieredBillingSnapshot, map[string]any{field: float64(4)})
			require.NoError(t, err)
			assert.Equal(t, float64(4), usage[field])
			assert.Equal(t, float64(2), info.TieredBillingSnapshot.UsageFacts[field])
			assert.Equal(t, 2*info.TieredBillingSnapshot.EstimatedQuotaAfterGroup, result.ActualQuotaAfterGroup)
			assert.Equal(t, tc.wantExpr, info.TieredBillingSnapshot.ExprString)
		})
	}
}

func TestSharedEndpointBillingIgnoresPluginCosts(t *testing.T) {
	require.NoError(t, i18n.Init())
	const taskExpr = `tier("images", u("image_count") * 0.05)`
	const ordinaryExpr = `tier("images", fixed(0.04)) * image_count`
	savedPrices := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(savedPrices)) })
	for _, tc := range []struct {
		name, expression, override          string
		ordinaryQuota, taskQuota, taskFinal int
		wantError                           string
		alias, shared, legacy, rejectTask   bool
	}{
		{name: "shared visual image price uses the same unit on either route", expression: taskExpr, ordinaryQuota: 50000, taskQuota: 50000, taskFinal: 75000},
		{name: "enum fallback cannot silently bill zero", expression: `u("output_image_type") == "2k" ? tier("2k", u("image_count") * 0.08) : tier("1k", 0.04)`, taskQuota: 20000, taskFinal: 20000, wantError: "task usage expression"},
		{name: "unselected usage branch is rejected", expression: `true ? tier("flat", 0.04) : tier("images", u("image_count"))`, taskQuota: 20000, taskFinal: 20000, wantError: "task usage expression"},
		{name: "dynamic usage key is rejected", expression: `tier("images", u(u("unit")) * 0.05)`, taskQuota: 50000, taskFinal: 75000, wantError: "task usage expression"},
		{name: "plain task USD price is ambiguous", expression: `tier("flat", 0.04)`, taskQuota: 20000, taskFinal: 20000, wantError: "ambiguous"},
		{name: "alias retains task USD price", expression: `tier("flat", 0.04)`, taskQuota: 20000, taskFinal: 20000, wantError: "ambiguous", alias: true},
		{name: "per image relay and plugin overrides", expression: ordinaryExpr, override: taskExpr, ordinaryQuota: 40000, taskQuota: 40000, taskFinal: 60000},
		{name: "mapped plugin override", expression: ordinaryExpr, override: taskExpr, ordinaryQuota: 40000, taskQuota: 40000, taskFinal: 60000, alias: true},
		{name: "token relay and plugin overrides", expression: `tier("tokens", p * 2)`, override: taskExpr, ordinaryQuota: 1000, rejectTask: true},
		{name: "no provider cost can alter the shared USD rate", expression: `tier("flat", 0.04)`, override: taskExpr, taskQuota: 20000, taskFinal: 20000, wantError: "ambiguous", shared: true},
		{name: "legacy per image pricing stays shared", ordinaryQuota: 40000, taskQuota: 40000, legacy: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saveBillingConfig(t)
			name, mapping, mappedModel := "declared-model", "", ""
			if tc.alias {
				name, mapping, mappedModel = "alias-model", `{"alias-model":"declared-model"}`, "declared-model"
			}
			mode := billing_setting.BillingModeTieredExpr
			if tc.legacy {
				mode = billing_setting.BillingModeRatio
			}
			variants := map[string]string{}
			if tc.override != "" {
				variants["bill-fallback::declared-model"] = tc.override
			}
			modes, err := common.Marshal(map[string]string{name: mode})
			require.NoError(t, err)
			expressions, err := common.Marshal(map[string]string{name: tc.expression})
			require.NoError(t, err)
			overrides, err := common.Marshal(variants)
			require.NoError(t, err)
			require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
				"billing_setting.billing_mode": string(modes), "billing_setting.billing_expr": string(expressions),
				billing_setting.PluginBillingExprOption: string(overrides), "group_ratio_setting.group_ratio": `{"default":1}`,
			}))
			prices, err := common.Marshal(map[string]float64{name: 0.04})
			require.NoError(t, err)
			require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(string(prices)))
			registry := pluginruntime.NewRegistry()
			source := strings.Replace(billingFallbackPlugin, `fetchMode:"per_task"`, `fetchMode:"per_task",usageSchema:{image_count:{type:"number",unit:"count",description:"Image generation unit price"},output_image_type:{enum:["1k","2k"]},unit:{enum:["image_count"]}}`, 1)
			source += `export function extractUsage(){return {image_count:2,output_image_type:"1k",unit:"image_count"};}`
			plugin, err := registry.Register(source, pluginruntime.Options{})
			require.NoError(t, err)
			candidates := []pluginruntime.ProtocolBinding{{Plugin: plugin}}
			if tc.shared {
				other, err := registry.Register(strings.ReplaceAll(source, "bill-fallback", "other-images"), pluginruntime.Options{})
				require.NoError(t, err)
				candidates = append(candidates, pluginruntime.ProtocolBinding{Plugin: other})
			}
			ordinaryContext, _ := gin.CreateTestContext(httptest.NewRecorder())
			ordinaryContext.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
			ordinaryContext.Request.Header.Set("Accept-Language", "en")
			ordinaryContext.Set(pluginruntime.ContextKeyRelayEndpoint, pluginruntime.PinnedEndpoint{Generation: registry.Generation(), Model: name, MappedModel: mappedModel, Candidates: candidates})
			ordinary := &relaycommon.RelayInfo{
				OriginModelName: name, UserGroup: "default", UsingGroup: "default", RelayFormat: kittypes.RelayFormatOpenAIImage,
				Request: &relaykitdto.ImageRequest{Model: name, N: common.GetPointer(uint(2))}, BillingRequestInput: &billingexpr.RequestInput{},
			}
			ordinaryPrice, err := relayhelper.ModelPriceHelper(ordinaryContext, ordinary, 1000, &kittypes.TokenCountMeta{})
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				assert.Nil(t, ordinary.TieredBillingSnapshot)
				assert.Nil(t, ordinary.Billing, "pricing must fail before reservation")
			} else {
				require.NoError(t, err)
				assert.Equal(t, tc.ordinaryQuota, ordinaryPrice.QuotaToPreConsume)
			}

			pluginContext, task := newTaskSubmitContext(t, name, mapping)
			pluginContext.Set("group", "default")
			pluginContext.Set(pluginruntime.ContextKeyPinnedPlugin, pluginruntime.PinnedPlugin{Generation: registry.Generation(), Plugin: plugin})
			task.OriginModelName, task.UserGroup, task.UsingGroup = name, "default", "default"
			_, taskErr := RelayTaskSubmit(pluginContext, task)
			require.NotNil(t, taskErr) // This fixture stops at reservation, before upstream submission.
			if tc.rejectTask {
				assert.Equal(t, "model_price_error", taskErr.Code)
				assert.Nil(t, task.TieredBillingSnapshot)
				return
			}
			assert.NotEqual(t, "model_price_error", taskErr.Code)
			assert.Equal(t, tc.taskQuota, task.PriceData.Quota)
			if tc.legacy {
				assert.Nil(t, task.TieredBillingSnapshot)
				assert.Nil(t, ordinary.TieredBillingSnapshot)
				return
			}
			require.NotNil(t, task.TieredBillingSnapshot)
			assert.True(t, task.TieredBillingSnapshot.TaskUsageBilling)
			// Updating live prices must not change either in-flight meter.
			require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
				"billing_setting.billing_expr": `{}`, billing_setting.PluginBillingExprOption: `{}`,
			}))
			settlement, _, err := service.EvaluateTaskCompletionUsage(task.TieredBillingSnapshot, map[string]any{"image_count": float64(3)})
			require.NoError(t, err)
			assert.Equal(t, tc.taskFinal, settlement.ActualQuotaAfterGroup)
			if tc.wantError != "" {
				return
			}
			for _, invalid := range []float64{0, 1.5, relaykitdto.MaxImageN + 1} {
				retained, usage, err := service.EvaluateTaskCompletionUsage(task.TieredBillingSnapshot, map[string]any{"image_count": invalid})
				require.NoError(t, err)
				assert.Equal(t, 2.0, usage["image_count"])
				assert.Equal(t, tc.taskQuota, retained.ActualQuotaAfterGroup)
			}
			require.NotNil(t, ordinary.TieredBillingSnapshot)
			assert.False(t, ordinary.TieredBillingSnapshot.TaskUsageBilling)
			settlement, err = billingexpr.ComputeTieredQuotaWithRequest(ordinary.TieredBillingSnapshot, billingexpr.TokenParams{P: 1000, Len: 1000}, *ordinary.BillingRequestInput)
			require.NoError(t, err)
			assert.Equal(t, tc.ordinaryQuota, settlement.ActualQuotaAfterGroup)
		})
	}
}

// Issue #7478: task APIs answer 201 Created or 202 Accepted on submission.
// Every 2xx must reach parseSubmitResponse; only other statuses are upstream
// failures that keep the upstream status and body.
func TestRelayTaskSubmitAcceptsAnySuccessfulUpstreamStatus(t *testing.T) {
	service.InitHttpClient()
	const source = `
export const meta = {apiVersion:1,key:"status-echo",name:"Status Echo",version:"1.0.0",author:{name:"Test"},models:["declared-model"],fetchMode:"per_task"};
export function buildSubmitRequest(ctx) { return {url: ctx.baseUrl+"/submit", method:"POST", body:{model: ctx.model}, action:"text_to_video"}; }
export function parseSubmitResponse(ctx, response) { return {taskId: response.body.id, taskData: {status: response.statusCode}}; }
export function buildQueryRequest(ctx) { return {url: ctx.baseUrl+"/query"}; }
export function parseTaskResult() { return {status:"SUCCESS"}; }
`
	for _, tc := range []struct {
		status   int
		wantCode string
	}{
		{status: http.StatusOK},
		{status: http.StatusCreated},
		{status: http.StatusAccepted},
		{status: http.StatusBadRequest, wantCode: "fail_to_fetch_task"},
		{status: http.StatusBadGateway, wantCode: "fail_to_fetch_task"},
	} {
		t.Run(strconv.Itoa(tc.status), func(t *testing.T) {
			saveBillingConfig(t)
			require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
				"billing_setting.billing_mode": `{"declared-model":"tiered_expr"}`,
				"billing_setting.billing_expr": `{"declared-model":"tier(\"flat\", 3)"}`,
			}))
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"id":"job-42","message":"upstream body"}`))
			}))
			defer server.Close()

			c, info := newTaskSubmitContext(t, "declared-model", "")
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
			c.Set("group", "default")
			info.UserGroup, info.UsingGroup = "default", "default"
			info.OriginModelName = "declared-model"
			// An existing reservation stands in for the wallet so the fixture reaches the upstream call.
			info.Billing = &imageReservation{limit: 1 << 30}
			pinMappingOrderPlugin(t, c, source)

			result, taskErr := RelayTaskSubmit(c, info)
			if tc.wantCode != "" {
				require.NotNil(t, taskErr)
				assert.Equal(t, tc.wantCode, taskErr.Code)
				assert.Equal(t, tc.status, taskErr.StatusCode)
				assert.Contains(t, taskErr.Message, "upstream body")
				assert.Nil(t, result)
				return
			}
			require.Nil(t, taskErr, "submission error: %+v", taskErr)
			require.NotNil(t, result)
			assert.Equal(t, "job-42", result.UpstreamTaskID)
			assert.JSONEq(t, `{"status":`+strconv.Itoa(tc.status)+`}`, string(result.TaskData))
		})
	}
}

// A retry may land on a more expensive provider. Only a group change can
// change the retail rate, and each attempt must still be fully reserved.
func TestRelayTaskRetryKeepsRetailAcrossProviders(t *testing.T) {
	service.InitHttpClient()
	const source = `
export const meta = {apiVersion:1,key:"KEY",name:"KEY",version:"1.0.0",author:{name:"Test"},models:["declared-model"],fetchMode:"per_task",usageSchema:{seconds:{type:"number",unit:"second",description:"Video generation unit price"}}};
export function buildSubmitRequest(ctx) { return {url: ctx.baseUrl+"/submit", method:"POST", body:{model: ctx.model}, action:"text_to_video"}; }
export function parseSubmitResponse(ctx, response) { return {taskId: response.body.id}; }
export function buildQueryRequest(ctx) { return {url: ctx.baseUrl+"/query"}; }
export function parseTaskResult() { return {status:"SUCCESS"}; }
export function extractUsage() { return {seconds:2}; }
`
	const retail = `tier("base", u("seconds") * 0.05)`
	for _, tc := range []struct {
		name              string
		secondGroup       string
		wallet, wantQuota int
	}{
		{"provider cost changes only", "default", 60000, 50000},
		{"new group rate is reserved", "premium", 1 << 30, 150000},
		{"unaffordable group is never submitted", "premium", 60000, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saveBillingConfig(t)
			require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
				billing_setting.PluginBillingExprOption: `{"retry-a::declared-model":"u(\"seconds\") * 0.02","retry-b::declared-model":"u(\"seconds\") * 0.4"}`,
				"billing_setting.billing_mode":          `{"declared-model":"tiered_expr"}`,
				"billing_setting.billing_expr":          fmt.Sprintf(`{"declared-model":%q}`, retail),
				"group_ratio_setting.group_ratio":       `{"default":1,"premium":3}`,
			}))
			registry := pluginruntime.NewRegistry()
			for _, key := range []string{"retry-a", "retry-b"} {
				_, err := registry.Register(strings.ReplaceAll(source, "KEY", key), pluginruntime.Options{})
				require.NoError(t, err)
			}
			// The fake stands in for the session the first attempt created; its
			// limit is the most the wallet can hold.
			billing := &imageReservation{limit: tc.wallet}
			var submitted []string
			var heldAtSubmit []int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempt, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
				submitted = append(submitted, attempt)
				heldAtSubmit = append(heldAtSubmit, billing.held)
				w.Header().Set("Content-Type", "application/json")
				if attempt == "a" {
					w.WriteHeader(http.StatusInternalServerError)
				}
				_, _ = w.Write([]byte(`{"id":"job-` + attempt + `"}`))
			}))
			defer server.Close()

			c, info := newTaskSubmitContext(t, "declared-model", "")
			c.Set("group", "default")
			info.UserGroup, info.UsingGroup, info.OriginModelName = "default", "default", "declared-model"
			info.Billing = billing
			var result *TaskSubmitResult
			var taskErr *dto.TaskError
			for _, attempt := range []string{"a", "b"} {
				if attempt == "b" {
					info.UsingGroup = tc.secondGroup
					c.Set("group", tc.secondGroup)
				}
				plugin, ok := registry.Generation().Get("retry-" + attempt)
				require.True(t, ok)
				c.Set(pluginruntime.ContextKeyPinnedPlugin, pluginruntime.PinnedPlugin{Generation: registry.Generation(), Plugin: plugin})
				c.Set("task_plugin_key", plugin.Meta.Key)
				common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL+"/"+attempt)
				result, taskErr = RelayTaskSubmit(c, info)
				if attempt == "a" {
					require.NotNil(t, taskErr)
					require.Equal(t, http.StatusInternalServerError, taskErr.StatusCode, "the first attempt fails upstream and is retried")
				}
			}

			if tc.wantQuota == 0 {
				assert.Equal(t, []string{"a"}, submitted)
				require.NotNil(t, taskErr)
				assert.Equal(t, "insufficient_user_quota", taskErr.Code)
				assert.Equal(t, http.StatusForbidden, taskErr.StatusCode)
				return
			}
			require.Nil(t, taskErr, "%+v", taskErr)
			assert.Equal(t, []string{"a", "b"}, submitted)
			assert.Equal(t, tc.wantQuota, result.Quota)
			assert.Equal(t, []int{50000, tc.wantQuota}, heldAtSubmit)
			require.NotNil(t, info.TieredBillingSnapshot)
			assert.Equal(t, retail, info.TieredBillingSnapshot.ExprString)
		})
	}
}

func TestTaskProcurementExpressionWithLegacyCustomerPrice(t *testing.T) {
	db := setupRelayChannelDB(t)
	service.InitHttpClient()
	saveBillingConfig(t)
	savedPrices, oldLog := ratio_setting.ModelPrice2JSONString(), common.LogConsumeEnabled
	t.Cleanup(func() {
		common.LogConsumeEnabled = oldLog
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(savedPrices))
	})
	common.LogConsumeEnabled = true
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"declared-model":0.04}`))
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		billing_setting.PluginBillingExprOption: `{"cost-test::declared-model":"u(\"seconds\") * 9"}`, "billing_setting.billing_mode": `{}`, "billing_setting.billing_expr": `{}`, "group_ratio_setting.group_ratio": `{"default":1}`,
	}))
	require.NoError(t, db.AutoMigrate(&model.ChannelModelOverride{}))
	ch := model.Channel{Models: "declared-model", Name: "test", Key: "test"}
	require.NoError(t, db.Create(&ch).Error)
	require.NoError(t, db.Create(&model.ChannelModelOverride{ChannelId: ch.Id, Model: "declared-model", CostUnit: model.CostTaskExpression, CostExpression: `u("audio") == true ? tier("sound",u("seconds") * 0.2) : tier("silent",u("seconds") * 0.1)`}).Error)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"job"}`))
	}))
	defer server.Close()
	c, info := newTaskSubmitContext(t, "declared-model", "")
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
	common.SetContextKey(c, constant.ContextKeyChannelId, ch.Id)
	c.Set("group", "default")
	info.UserGroup, info.UsingGroup, info.OriginModelName = "default", "default", "declared-model"
	info.Billing = &imageReservation{limit: 1 << 30}
	pinMappingOrderPlugin(t, c, `
export const meta={apiVersion:1,key:"cost-test",name:"Cost test",version:"1.0.0",author:{name:"Test"},models:["declared-model"],fetchMode:"per_task",usageSchema:{
 seconds:{type:"number",unit:"second",description:"Video generation unit price"},
 audio:{type:"boolean",description:"Whether audio is generated"}
}};
export function buildSubmitRequest(ctx){return {url:ctx.baseUrl+"/submit",method:"POST",body:{model:ctx.model},action:"text_to_video"};}
export function parseSubmitResponse(ctx,response){return {taskId:response.body.id};}
export function buildQueryRequest(ctx){return {url:ctx.baseUrl+"/query"};}
export function parseTaskResult(){return {status:"SUCCESS"};}
export function extractUsage(ctx){return ctx.usagePurpose==="facts"?{audio:false,seconds:5}:{};}
`)
	result, taskErr := RelayTaskSubmit(c, info)
	require.Nil(t, taskErr, "%+v", taskErr)
	require.NotNil(t, result.CostSnapshot)
	assert.Contains(t, result.CostSnapshot.Expression, `tier("silent",u("seconds") * 0.1)`)
	assert.Equal(t, map[string]any{"audio": false, "seconds": float64(5)}, result.CostSnapshot.Usage)
	assert.NotNil(t, result.CostSnapshot.Request)
	assert.Equal(t, common.QuotaRound(0.04*common.QuotaPerUnit), result.Quota)
	assert.Nil(t, info.TieredBillingSnapshot)
	assert.Empty(t, info.PriceData.OtherRatios())
}
