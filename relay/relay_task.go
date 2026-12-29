package relay

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	kitdto "github.com/QuantumNous/new-api/relaykit/dto"
	kittypes "github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

type TaskSubmitResult struct {
	CostSnapshot      *model.TaskCostSnapshot `json:"-"`
	UpstreamTaskID    string
	TaskData          []byte
	ClientResponse    any
	Platform          constant.TaskPlatform
	Quota             int // fixed-group fallback quota; controller replaces it with the settled net amount
	OriginalQuota     int // true pre-group amount used by monthly group/model tier calculation
	responseStatus    int
	responseHeader    http.Header
	responseBody      []byte
	Immediate         *relaycommon.TaskInfo
	PluginState       []byte
	PendingSubmission *model.TaskPendingSubmission
	//PerCallPrice   types.PriceData
}

// WriteResponse publishes the upstream success response only after the task's
// durable billing state has been inserted and finalized by the controller.
func (r *TaskSubmitResult) WriteResponse(c *gin.Context) error {
	if r == nil || c == nil || c.Writer == nil {
		return errors.New("task response target is nil")
	}
	for key, values := range r.responseHeader {
		c.Writer.Header()[key] = append([]string(nil), values...)
	}
	status := r.responseStatus
	if status == 0 {
		status = http.StatusOK
	}
	c.Writer.WriteHeader(status)
	if len(r.responseBody) == 0 {
		c.Writer.WriteHeaderNow()
		return nil
	}
	_, err := c.Writer.Write(r.responseBody)
	return err
}

type taskBufferedResponseWriter struct {
	original gin.ResponseWriter
	header   http.Header
	body     bytes.Buffer
	status   int
	size     int
}

func newTaskBufferedResponseWriter(original gin.ResponseWriter) *taskBufferedResponseWriter {
	return &taskBufferedResponseWriter{
		original: original,
		header:   original.Header().Clone(),
		status:   http.StatusOK,
		size:     -1,
	}
}

func (w *taskBufferedResponseWriter) Header() http.Header { return w.header }

func (w *taskBufferedResponseWriter) WriteHeader(code int) {
	if code > 0 && !w.Written() {
		w.status = code
	}
}

func (w *taskBufferedResponseWriter) WriteHeaderNow() {
	if !w.Written() {
		w.size = 0
	}
}

func (w *taskBufferedResponseWriter) Write(data []byte) (int, error) {
	w.WriteHeaderNow()
	n, err := w.body.Write(data)
	w.size += n
	return n, err
}

func (w *taskBufferedResponseWriter) WriteString(value string) (int, error) {
	return w.Write([]byte(value))
}

func (w *taskBufferedResponseWriter) Status() int   { return w.status }
func (w *taskBufferedResponseWriter) Size() int     { return w.size }
func (w *taskBufferedResponseWriter) Written() bool { return w.size >= 0 }
func (w *taskBufferedResponseWriter) Flush()        { w.WriteHeaderNow() }
func (w *taskBufferedResponseWriter) CloseNotify() <-chan bool {
	return w.original.CloseNotify()
}
func (w *taskBufferedResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.original.Hijack()
}
func (w *taskBufferedResponseWriter) Pusher() http.Pusher { return w.original.Pusher() }

// ResolveOriginTask 处理基于已有任务的提交（remix / continuation）：
// 查找原始任务、从中提取模型名称、将渠道锁定到原始任务的渠道
// （通过 info.LockedChannel，受管 Key 的续作固定使用原账号），
// 以及提取 OtherRatios（时长、分辨率）。
// 该函数在控制器的重试循环之前调用一次，其结果通过 info 字段和上下文持久化。
func ResolveOriginTask(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	// 检测 remix action
	path := c.Request.URL.Path
	if strings.Contains(path, "/v1/videos/") && strings.HasSuffix(path, "/remix") {
		info.Action = constant.TaskActionRemix
	}

	// 提取 remix 任务的 video_id
	if info.Action == constant.TaskActionRemix {
		videoID := c.Param("video_id")
		if strings.TrimSpace(videoID) == "" {
			return service.TaskErrorWrapperLocal(fmt.Errorf("video_id is required"), "invalid_request", http.StatusBadRequest)
		}
		info.OriginTaskID = videoID
	}

	if info.OriginTaskID == "" {
		return nil
	}

	// 查找原始任务
	originTask, exist, err := model.GetByTaskId(info.UserId, info.OriginTaskID)
	if err != nil {
		return service.TaskErrorWrapper(err, "get_origin_task_failed", http.StatusInternalServerError, common.UpstreamAddresses(c)...)
	}
	if !exist || !service.TokenMayAccessTask(c, originTask) {
		return service.TaskErrorWrapperLocal(errors.New("task_origin_not_exist"), "task_not_exist", http.StatusBadRequest)
	}

	// 从原始任务推导模型名称
	restoredOriginModel := false
	if info.OriginModelName == "" {
		if originTask.Properties.OriginModelName != "" {
			info.OriginModelName = originTask.Properties.OriginModelName
			info.PublicModelName = originTask.Properties.OriginModelName
		} else if originTask.Properties.UpstreamModelName != "" {
			info.OriginModelName = originTask.Properties.UpstreamModelName
		} else {
			var taskData map[string]any
			_ = common.Unmarshal(originTask.Data, &taskData)
			if m, ok := taskData["model"].(string); ok && m != "" {
				info.OriginModelName = m
			}
		}
		restoredOriginModel = info.OriginModelName != ""
	}
	if restoredOriginModel {
		info.BindGroupModelDiscountResolver()
	}

	// 锁定到原始任务的渠道
	ch, err := model.GetChannelById(originTask.ChannelId, true)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "channel_not_found", http.StatusBadRequest)
	}
	if ch.Status != common.ChannelStatusEnabled {
		return service.TaskErrorWrapperLocal(errors.New("the channel of the origin task is disabled"), "task_channel_disable", http.StatusBadRequest)
	}
	info.LockedChannel = ch

	if taskErr := selectTaskOriginKey(c, info, ch, []*model.Task{originTask}); taskErr != nil {
		return taskErr
	}

	// 提取 remix 参数（时长、分辨率 → OtherRatios）
	if info.Action == constant.TaskActionRemix {
		if originTask.PrivateData.BillingContext != nil {
			// 新的 remix 逻辑：直接从原始任务的 BillingContext 中提取 OtherRatios（如果存在）
			for s, f := range originTask.PrivateData.BillingContext.OtherRatios {
				info.PriceData.AddOtherRatio(s, f)
			}
		} else {
			// 旧的 remix 逻辑：直接从 task data 解析 seconds 和 size（如果存在）
			var taskData map[string]any
			_ = common.Unmarshal(originTask.Data, &taskData)
			secondsStr, _ := taskData["seconds"].(string)
			seconds, _ := strconv.Atoi(secondsStr)
			if seconds <= 0 {
				seconds = 4
			}
			// 历史任务数据可能包含未经校验的时长，作为计费乘数前必须钳制
			if seconds > relaycommon.MaxTaskDurationSeconds {
				seconds = relaycommon.MaxTaskDurationSeconds
			}
			sizeStr, _ := taskData["size"].(string)
			info.PriceData.AddOtherRatio("seconds", float64(seconds))
			info.PriceData.AddOtherRatio("size", 1)
			if sizeStr == "1792x1024" || sizeStr == "1024x1792" {
				info.PriceData.AddOtherRatio("size", 1.666667)
			}
		}
	}

	return nil
}

// Origin-bound operations must not spend a reservation made on the initially
// selected channel, or send a continuation to a different upstream account.
func selectTaskOriginKey(c *gin.Context, info *relaycommon.RelayInfo, ch *model.Channel, origins []*model.Task) *dto.TaskError {
	managed, err := service.ManagedMultiKeyChannel(ch)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "channel_no_available_key", http.StatusServiceUnavailable)
	}
	if !managed && info.OriginTaskID == "" {
		return nil
	}
	var pinned string
	if managed {
		for _, origin := range origins {
			if origin == nil || origin.ChannelId != ch.Id || origin.PrivateData.MultiKeyLeaseID == "" {
				continue
			}
			key := origin.PrivateData.Key
			if key == "" || (pinned != "" && pinned != key) {
				return service.TaskErrorWrapperLocal(model.ErrMultiKeyUnavailable, "multi_key_unavailable", http.StatusTooManyRequests)
			}
			pinned = key
		}
		if pinned != "" {
			common.SetContextKey(c, constant.ContextKeyMultiKeyPinnedTaskKey, pinned)
		}
	}
	currentID := common.GetContextKeyInt(c, constant.ContextKeyChannelId)
	if info.ChannelMeta != nil {
		currentID = info.ChannelId
	}
	if ch.Id == currentID {
		if !managed {
			return nil
		}
		current := model.GetMultiKeyLease(c)
		if current != nil && current.ChannelID == ch.Id && (pinned == "" || pinned == common.GetContextKeyString(c, constant.ContextKeyChannelKey)) {
			return nil
		}
	}
	service.ReleaseRequestMultiKey(c)
	var key string
	var idx int
	var apiErr *kittypes.NewAPIError
	switch {
	case pinned != "":
		key, idx, apiErr = service.AcquirePinnedMultiKey(c, ch, info.OriginModelName, pinned)
	case managed:
		key, idx, apiErr = service.AcquireMultiKey(c, ch, info.OriginModelName)
	default:
		key, idx, apiErr = ch.GetNextEnabledKey()
	}
	if apiErr != nil {
		return service.TaskErrorWrapperLocal(apiErr, "channel_no_available_key", apiErr.StatusCode)
	}
	if managed {
		service.KeepRequestMultiKey(c)
	}
	common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, ch.ChannelInfo.IsMultiKey)
	common.SetContextKey(c, constant.ContextKeyChannelMultiKeyIndex, idx)
	common.SetContextKey(c, constant.ContextKeyChannelKey, key)
	common.SetContextKey(c, constant.ContextKeyChannelType, ch.Type)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, ch.GetBaseURL())
	common.SetContextKey(c, constant.ContextKeyChannelId, ch.Id)
	if info.ChannelMeta != nil {
		info.ChannelBaseUrl, info.ChannelId, info.ChannelType, info.ApiKey = ch.GetBaseURL(), ch.Id, ch.Type, key
	}
	return nil
}

// ApplyChannelPin copies plugin-declared origin-task facts from the prepare
// context onto RelayInfo and, when the resolved pin retries on the same
// channel, writes LockedChannel. A stricter token pin still honors the
// submitting account when both pins resolve to the same managed channel.
func ApplyChannelPin(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	if info == nil {
		return nil
	}
	if info.TaskRelayInfo == nil {
		info.TaskRelayInfo = &relaycommon.TaskRelayInfo{}
	}
	tasks, ok := common.GetContextKeyType[[]*model.Task](c, constant.ContextKeyOriginTasks)
	if ok {
		refs := make([]relaycommon.OriginTaskRef, 0, len(tasks))
		for _, task := range tasks {
			if task == nil {
				continue
			}
			refs = append(refs, relaycommon.OriginTaskRef{
				TaskID:         task.TaskID,
				UpstreamTaskID: task.GetUpstreamTaskID(),
				Action:         task.Action,
				Status:         string(task.Status),
				Data:           append([]byte(nil), task.Data...),
			})
		}
		info.OriginTasks = refs
	}
	pin, found, _ := service.GetChannelConstraints(c).ResolvedPin()
	if !found || (pin.RetryMode != dto.PinRetrySameChannel && len(tasks) == 0) {
		return nil
	}
	ch, err := model.CacheGetChannel(pin.ChannelId)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "origin_task_channel_disabled", http.StatusBadRequest)
	}
	if ch.Status != common.ChannelStatusEnabled {
		return service.TaskErrorWrapperLocal(errors.New("the channel of the origin task is disabled"), "origin_task_channel_disabled", http.StatusBadRequest)
	}
	if pin.RetryMode == dto.PinRetrySameChannel {
		info.LockedChannel = ch
	}
	if ch.ChannelInfo.IsMultiKey && len(tasks) > 0 {
		return selectTaskOriginKey(c, info, ch, tasks)
	}
	return nil
}

// ApplyOriginTaskAffinity is the compatibility name for ApplyChannelPin.
func ApplyOriginTaskAffinity(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	return ApplyChannelPin(c, info)
}

// RelayTaskSubmit 完成 task 提交的全部流程（每次尝试调用一次）：
// 刷新渠道元数据 → 确定 platform/adaptor → 验证请求 →
// 估算计费(EstimateBilling) → 计算价格 → 预扣费（重试时补足差额）→
// 构建/发送/解析上游请求 → 提交后计费调整(AdjustBillingOnSubmit)。
// 共享控制器编排负责未落库退款、最终额度预留、落库和结算。
func RelayTaskSubmit(c *gin.Context, info *relaycommon.RelayInfo) (*TaskSubmitResult, *dto.TaskError) {
	info.InitChannelMeta(c)
	if info.UsesParameterPolicyV2() && info.FundedTaskQuota == nil {
		// A new group may have a different normalized body and therefore
		// different billing predicates. A funded replay keeps its frozen probes.
		info.BillingRequestInput = nil
	}

	// 1. 确定 platform → 创建适配器 → 验证请求
	platform := constant.TaskPlatform(c.GetString("platform"))
	if platform == "" {
		platform = GetTaskPlatform(c)
	}
	platform, adaptor := getTaskAdaptorForRequest(c, platform)
	if adaptor == nil {
		code, message := TaskPlatformUnavailableError(platform)
		return nil, service.TaskErrorWrapperLocal(errors.New(message), code, http.StatusBadRequest)
	}
	// buildSubmitRequest runs during validation and the unreleased plugin
	// contract exposes this host-generated id to that hook.
	if info.PublicTaskID == "" {
		info.PublicTaskID = model.GenerateTaskID()
	}
	taskResponseFormat := common.GetContextKeyString(c, constant.ContextKeyTaskResponseFormat)
	if native, ok := adaptor.(channel.NativeTaskProtocol); ok && taskResponseFormat != "" {
		if !native.SupportsNativeTaskFormat(taskResponseFormat) {
			return nil, service.TaskErrorWrapperLocal(errors.New("selected channel does not support the requested native video protocol"), "invalid_api_platform", http.StatusBadRequest)
		}
	} else if taskResponseFormat == constant.TaskResponseFormatDoubaoVideo {
		if _, ok := adaptor.(channel.NativeVideoConverter); !ok {
			return nil, service.TaskErrorWrapperLocal(errors.New("selected channel does not support the Doubao video protocol"), "invalid_api_platform", http.StatusBadRequest)
		}
	} else if taskResponseFormat == constant.TaskResponseFormatAliVideo {
		if _, ok := adaptor.(channel.AliNativeVideoConverter); !ok {
			return nil, service.TaskErrorWrapperLocal(errors.New("selected channel does not support the Ali video protocol"), "invalid_api_platform", http.StatusBadRequest)
		}
	}
	if _, pluginNative := adaptor.(channel.NativeTaskProtocol); !pluginNative && taskResponseFormat == constant.TaskResponseFormatMiniMaxVideoV2 {
		if _, ok := adaptor.(channel.MiniMaxVideoV2Converter); !ok {
			return nil, service.TaskErrorWrapperLocal(errors.New("selected channel does not support the MiniMax video V2 protocol"), "invalid_api_platform", http.StatusBadRequest)
		}
	}
	adaptor.Init(info)
	// Submit hooks cache the upstream body during validation. Resolve the
	// channel mapping first, but keep the public model as the billing identity.
	mappedBeforeValidate := info.OriginModelName != ""
	if mappedBeforeValidate {
		info.UpstreamModelName = info.OriginModelName
		if err := helper.ModelMappedHelper(c, info, nil); err != nil {
			return nil, service.TaskErrorWrapperLocal(err, "model_mapping_failed", http.StatusBadRequest)
		}
	}
	// Capture the client contract before channel policies.
	// Persist only expression-referenced probes, not this full transient input.
	if info.BillingRequestInput == nil && (info.IsModelMapped || billing_setting.GetBillingMode(info.OriginModelName) == billing_setting.BillingModeTieredExpr || info.UsesParameterPolicyV2() && info.TieredBillingSnapshot != nil) {
		input, inputErr := helper.ResolveIncomingBillingExprRequestInput(c, info)
		if inputErr != nil {
			return nil, service.TaskErrorWrapperLocal(inputErr, "model_price_error", http.StatusBadRequest)
		}
		if taskResponseFormat != "" {
			if native := gjson.GetBytes(input.Body, "metadata"); native.IsObject() {
				input.Body = []byte(native.Raw)
			}
		}
		info.BillingRequestInput = &input
	}
	if taskErr := adaptor.ValidateRequestAndSetAction(c, info); taskErr != nil {
		return nil, taskErr
	}

	// 2. 确定模型名称
	modelName := info.OriginModelName
	if modelName == "" {
		modelName = service.CoverTaskActionToModelName(platform, info.Action)
	}

	if !mappedBeforeValidate {
		info.OriginModelName = modelName
		if info.PublicModelName == "" {
			info.PublicModelName = modelName
		}
		info.UpstreamModelName = modelName
		if err := helper.ModelMappedHelper(c, info, nil); err != nil {
			return nil, service.TaskErrorWrapperLocal(err, "model_mapping_failed", http.StatusBadRequest)
		}
	}
	if validator, ok := adaptor.(channel.MappedTaskRequestValidator); ok {
		if taskErr := validator.ValidateMappedRequest(c, info); taskErr != nil {
			return nil, taskErr
		}
	}

	// Channel mapping and plugin selection determine procurement only.
	// The public model and selected group determine the customer rate.
	if info.PublicModelName != "" {
		modelName = info.PublicModelName
	}
	info.OriginModelName = modelName
	var priceData types.PriceData
	var err error
	pluginKey := c.GetString("task_plugin_key")
	pinnedValue, _ := c.Get(jsplugin.ContextKeyPinnedPlugin)
	pinnedPlugin, _ := pinnedValue.(jsplugin.PinnedPlugin)
	if pinnedPlugin.Plugin != nil {
		pluginKey = pinnedPlugin.Plugin.Meta.Key
	}
	sharedModel := pinnedPlugin.Generation.SharedModel(modelName) || pinnedPlugin.Generation.SharedModel(info.UpstreamModelName)
	useTiered := billing_setting.GetBillingMode(modelName) == billing_setting.BillingModeTieredExpr
	var exprStr string
	var exists bool
	if useTiered {
		exprStr, exists = billing_setting.GetBillingExpr(modelName)
	} else if pinnedPlugin.Plugin != nil {
		request, _ := common.GetContextKeyType[jsplugin.ProtocolRequestContext](c, jsplugin.ContextKeyProtocolRequest)
		image := request.Protocol == jsplugin.ProtocolOpenAIImage || common.IsImageGenerationModel(modelName) || model.ModelCategoryFor(modelName) == "image"
		exprStr, exists = billing_setting.LegacyMediaRetailExpression(modelName, image, pinnedPlugin.Generation.SharedModel(modelName))
		useTiered = exists
	}
	groupRatioInfo := helper.HandleGroupRatio(c, info)
	prices := info.CaptureGroupModelPrices()
	var groupPrice ratio_setting.GroupModelPrice
	var hasGroupPrice bool
	videoRoute := service.VideoSnapshot(c)
	resolution, requestedSeconds := service.VideoRetailDimensions(c, modelName)
	if len(prices[info.UsingGroup]) != 0 {
		if (resolution == "" || resolution == "unspecified") && videoRoute != nil {
			resolution = videoRoute.Resolution
		}
		groupPrice, hasGroupPrice = prices.Resolve(info.UsingGroup, resolution)
		if !hasGroupPrice {
			message := i18n.T(c, i18n.MsgRelayGroupPriceResolutionMissing, map[string]any{"Resolution": resolution})
			return nil, service.TaskErrorWrapperLocal(errors.New(message), "model_price_error", http.StatusBadRequest)
		}
		exists = true
	}
	frozenBilling := info.TieredBillingSnapshot
	reuseTaskExpression := !hasGroupPrice && frozenBilling != nil && frozenBilling.GroupModelPriceUnit == "" &&
		frozenBilling.TaskUsageBilling && frozenBilling.ModelName == modelName
	var upstreamFacts map[string]any
	if reuseTaskExpression || useTiered || hasGroupPrice {
		quotaPerUnit := common.QuotaPerUnit
		var frozenRequest *billingexpr.RequestInput
		if reuseTaskExpression {
			exprStr, exists = frozenBilling.ExprString, true
			quotaPerUnit = frozenBilling.QuotaPerUnit
			if !info.UsesParameterPolicyV2() || info.FundedTaskQuota != nil {
				frozenRequest = frozenBilling.RequestInput
			}
		}
		provider, supported := adaptor.(channel.TaskUsageFactsProvider)
		if exists && !hasGroupPrice && !reuseTaskExpression {
			exprStr, exists = billing_setting.TaskRetailExpression(exprStr)
		}
		if !exists || (!supported && !hasGroupPrice) {
			return nil, service.TaskErrorWrapper(fmt.Errorf("task model %s has no usage expression or meter", modelName), "model_price_error", http.StatusBadRequest, common.UpstreamAddresses(c)...)
		}
		var facts map[string]any
		if validatedProvider, ok := adaptor.(channel.TaskValidatedUsageFactsProvider); ok {
			facts, err = validatedProvider.ExtractUsageFactsValidated(c, info)
			if err != nil {
				return nil, service.TaskErrorWrapperLocal(err, "plugin_usage_invalid", http.StatusBadRequest)
			}
		} else if supported {
			facts = provider.ExtractUsageFacts(c, info)
		}
		upstreamFacts = facts
		if hasGroupPrice && (len(groupPrice.Tiers) > 0 || groupPrice.PriceUnset) {
			groupPrice, hasGroupPrice = groupPrice.ResolveTier(taskRetailPriceConditions(c, upstreamFacts, resolution))
			if !hasGroupPrice {
				message := i18n.T(c, i18n.MsgRelayGroupPriceResolutionMissing, map[string]any{"Resolution": resolution})
				return nil, service.TaskErrorWrapperLocal(errors.New(message), "model_price_error", http.StatusBadRequest)
			}
		}
		needsImages := groupPrice.Unit == ratio_setting.GroupModelPricePerImage || (!hasGroupPrice && billingexpr.UsedUsageKeys(exprStr)["image_count"])
		// Some plugins expose per-size counts for procurement and a separate
		// aggregate output count for the Images API. Never multiply a retail
		// price by the other (provider-specific) ratios.
		if needsImages && facts["image_count"] == nil {
			if meter, ok := adaptor.(channel.TaskValidatedBillingProvider); ok {
				ratios, err := meter.EstimateBillingValidated(c, info)
				if err != nil {
					return nil, service.TaskErrorWrapperLocal(err, "plugin_usage_invalid", http.StatusBadRequest)
				}
				if count := ratios["image_count"]; billingexpr.ValidTaskImageCount(count) {
					facts = make(map[string]any, len(upstreamFacts)+1)
					maps.Copy(facts, upstreamFacts)
					facts["image_count"] = count
				}
			}
		}
		if needsImages && !billingexpr.ValidTaskImageCount(facts["image_count"]) {
			return nil, service.TaskErrorWrapperLocal(errors.New(i18n.T(c, i18n.MsgRelayGroupPriceImageRequired)), "model_price_error", http.StatusBadRequest)
		}
		var retailResolution string
		var retailOutputSeconds bool
		if !hasGroupPrice && pinnedPlugin.Plugin != nil {
			schema, _ := pinnedPlugin.Plugin.Meta.UsageForModels(info.UpstreamModelName, modelName)
			if sharedModel && service.HasVideoRouting(c) {
				retailOutputSeconds = billingexpr.UsedUsageKeys(exprStr)["seconds"]
				facts = maps.Clone(facts)
				if facts == nil {
					facts = make(map[string]any)
				}
				retailSchema, _ := model.ModelRetailUsage(pinnedPlugin.Generation, modelName, exprStr)
				schema, retailResolution = service.ApplyVideoRetailUsage(resolution, requestedSeconds, schema, retailSchema, facts, exprStr)
			}
			if _, declared := schema["image_count"]; needsImages && sharedModel && !declared {
				fields := make(map[string]jsplugin.UsageFieldSchema, len(schema)+1)
				maps.Copy(fields, schema)
				fields["image_count"] = jsplugin.UsageFieldSchema{Type: "number", Unit: "count"}
				schema = fields
			}
			if sharedModel && !billing_setting.TaskExprCompatible(exprStr, schema) {
				return nil, service.TaskErrorWrapperLocal(errors.New("model pricing requires unavailable usage fields"), "model_price_error", http.StatusBadRequest)
			}
			if seconds, _ := facts["seconds"].(float64); retailOutputSeconds && !service.ValidGroupPriceVideoSeconds(seconds) {
				return nil, service.TaskErrorWrapperLocal(errors.New(i18n.T(c, i18n.MsgRelayGroupPriceDurationRequired)), "model_price_error", http.StatusBadRequest)
			}
		}
		if hasGroupPrice {
			// Freeze the customer's unit price at submission. Completion can
			// replace the measured quantity, never the selected price tier.
			unitPrice := groupPrice.Price
			switch groupPrice.Unit {
			case ratio_setting.GroupModelPricePerSecond:
				exprStr = fmt.Sprintf(`tier("video", u("seconds") * %g)`, unitPrice)
				retailOutputSeconds = true
			case ratio_setting.GroupModelPricePerImage:
				exprStr = fmt.Sprintf(`tier("image", u("image_count") * %g)`, unitPrice)
			default:
				exprStr = fmt.Sprintf(`tier("request", %g)`, unitPrice)
			}
		}
		if groupPrice.Unit == ratio_setting.GroupModelPricePerSecond {
			seconds := requestedSeconds
			if !service.ValidGroupPriceVideoSeconds(seconds) && videoRoute != nil {
				seconds = videoRoute.RequestedSeconds
			}
			if !service.ValidGroupPriceVideoSeconds(seconds) {
				seconds, _ = facts["seconds"].(float64)
			}
			if !service.ValidGroupPriceVideoSeconds(seconds) {
				return nil, service.TaskErrorWrapperLocal(errors.New(i18n.T(c, i18n.MsgRelayGroupPriceDurationRequired)), "model_price_error", http.StatusBadRequest)
			}
			// Keep the provider's total out of the public usage breakdown.
			facts = map[string]any{"seconds": seconds}
			if resolution != "" && resolution != "unspecified" {
				facts["resolution"] = resolution
			}
		}
		input := billingexpr.RequestInput{}
		if info.BillingRequestInput != nil {
			input = *info.BillingRequestInput
		}
		if frozenRequest == nil {
			var snapshotErr error
			frozenRequest, snapshotErr = billingexpr.SnapshotRequestInput(exprStr, input, info.StartTime)
			if snapshotErr != nil {
				return nil, service.TaskErrorWrapperLocal(snapshotErr, "model_price_error", http.StatusBadRequest)
			}
		}
		evaluationInput := *frozenRequest
		evaluationInput.Usage = facts
		cost, trace, runErr := billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{}, evaluationInput)
		if runErr != nil || cost < 0 || math.IsNaN(cost) || math.IsInf(cost, 0) {
			if runErr == nil {
				runErr = fmt.Errorf("task expression result must be finite and non-negative")
			}
			return nil, service.TaskErrorWrapper(runErr, "model_price_error", http.StatusBadRequest, common.UpstreamAddresses(c)...)
		}
		snapshot, active, snapshotErr := info.ResolveGroupModelDiscount()
		if snapshotErr != nil {
			return nil, service.TaskErrorWrapperLocal(snapshotErr, "model_price_error", http.StatusBadRequest)
		}
		info.GroupModelDiscountSnapshot = nil
		if active {
			info.GroupModelDiscountSnapshot = &snapshot
		}
		originalQuota, originalClamp := common.QuotaRoundChecked(cost * quotaPerUnit)
		if active && originalClamp != nil {
			return nil, service.TaskErrorWrapperLocal(originalClamp, "model_price_error", http.StatusBadRequest)
		}
		if active && cost > 0 && originalQuota == 0 {
			originalQuota = 1
		}
		quota, clamp := common.QuotaRoundChecked(cost * quotaPerUnit * groupRatioInfo.GroupRatio)
		noteTaskQuotaClamp(info, clamp)
		if hasGroupPrice && clamp != nil {
			return nil, service.TaskErrorWrapperLocal(clamp, "pre_consume_quota_failed", http.StatusBadRequest)
		}
		priceData = types.PriceData{OriginalQuota: originalQuota, Quota: quota, QuotaToPreConsume: quota, GroupRatioInfo: groupRatioInfo}
		info.TieredBillingSnapshot = &billingexpr.BillingSnapshot{BillingMode: billing_setting.BillingModeTieredExpr, ModelName: modelName, ExprString: exprStr, ExprHash: billingexpr.ExprHashString(exprStr), GroupRatio: groupRatioInfo.GroupRatio, EstimatedQuotaBeforeGroup: cost * quotaPerUnit, EstimatedQuotaAfterGroup: quota, EstimatedTier: trace.MatchedTier, QuotaPerUnit: quotaPerUnit, ExprVersion: billingexpr.ExprVersion(exprStr), TaskUsageBilling: true, UsageFacts: facts}
		info.TieredBillingSnapshot.RequestInput = frozenRequest
		info.TieredBillingSnapshot.TaskPluginKey = pluginKey
		info.TieredBillingSnapshot.RetailVideoResolution = retailResolution
		info.TieredBillingSnapshot.RetailVideoOutputSeconds = retailOutputSeconds
		info.TieredBillingSnapshot.RequestRules = trace.RequestRules
		info.TieredBillingSnapshot.GroupModelPriceUnit = groupPrice.Unit
	} else {
		info.TieredBillingSnapshot = nil
		priceData, err = helper.ModelPriceHelperPerCall(c, info)
		if err != nil {
			return nil, service.TaskErrorWrapper(err, "model_price_error", http.StatusBadRequest, common.UpstreamAddresses(c)...)
		}
	}
	info.PriceData = priceData

	// 5. 计费估算：让适配器根据用户请求提供 OtherRatios（时长、分辨率等）
	//    必须在 ModelPriceHelperPerCall 之后调用（它会重建 PriceData）。
	//    ResolveOriginTask 可能已在 remix 路径中预设了 OtherRatios，此处合并。
	if info.TieredBillingSnapshot == nil {
		var estimatedRatios map[string]float64
		if validatedProvider, ok := adaptor.(channel.TaskValidatedBillingProvider); ok {
			estimatedRatios, err = validatedProvider.EstimateBillingValidated(c, info)
			if err != nil {
				return nil, service.TaskErrorWrapperLocal(err, "plugin_usage_invalid", http.StatusBadRequest)
			}
		} else {
			estimatedRatios = adaptor.EstimateBilling(c, info)
		}
		if len(estimatedRatios) > 0 {
			for k, v := range estimatedRatios {
				info.PriceData.AddOtherRatio(k, v)
			}
		}
	}

	// Procurement uses a separate snapshot, even when retail pricing is legacy.
	// Managed wallets also require procurement data when consume logging is off.
	lease := model.GetMultiKeyLease(c)
	var costSnapshot *model.TaskCostSnapshot
	if lease != nil {
		costSnapshot = model.GetMultiKeyCost(c)
		if costSnapshot == nil {
			costSnapshot = model.CaptureMultiKeyCost(info.ChannelId, modelName)
		}
	} else {
		costSnapshot = model.CaptureTaskCost(info.ChannelId, modelName)
	}
	if costSnapshot != nil && costSnapshot.CostUnit == model.CostTaskExpression {
		var facts map[string]any
		if info.TieredBillingSnapshot != nil {
			facts = upstreamFacts
		} else if provider, ok := adaptor.(channel.TaskValidatedUsageFactsProvider); ok {
			facts, _ = provider.ExtractUsageFactsValidated(c, info)
		}
		costSnapshot.SetUsage(facts)
		var input billingexpr.RequestInput
		var inputErr error
		if info.BillingRequestInput != nil {
			input = *info.BillingRequestInput
		} else if billingexpr.UsedVars(costSnapshot.Expression)["param"] {
			input, inputErr = helper.ResolveIncomingBillingExprRequestInput(c, info)
			if taskResponseFormat != "" {
				if native := gjson.GetBytes(input.Body, "metadata"); native.IsObject() {
					input.Body = []byte(native.Raw)
				}
			}
		}
		if inputErr == nil {
			frozen, snapshotErr := billingexpr.SnapshotRequestInput(costSnapshot.Expression, input, info.StartTime)
			if snapshotErr == nil {
				// Keep scalar pricing conditions only. Neither credentials nor
				// arbitrary nested payloads belong to the procurement snapshot.
				for _, v := range frozen.Params {
					switch value := v.(type) {
					case nil, bool, float64:
					case string:
						if len(value) > 1024 {
							snapshotErr = errors.New("oversized pricing condition")
						}
					default:
						snapshotErr = errors.New("non-scalar pricing condition")
					}
				}
				if snapshotErr == nil && len(frozen.Body) == 0 && len(frozen.Headers) == 0 {
					costSnapshot.Request = frozen
				}
			}
		}
	}

	// 6. 将 OtherRatios 应用到基础额度（饱和转换，防止溢出成负数）
	if info.TieredBillingSnapshot == nil && !common.StringsContains(constant.TaskPricePatches, modelName) {
		if ratios := info.PriceData.OtherRatios(); len(ratios) > 0 {
			if _, ok := recalcQuotaFromRatios(info, ratios); !ok {
				return nil, service.TaskErrorWrapperLocal(errors.New("invalid task billing ratios"), "model_price_error", http.StatusBadRequest)
			}
		}
	}

	if lease != nil && lease.BalanceEnabled {
		if err := reserveTaskKeyCost(lease, costSnapshot, info, upstreamFacts, requestedSeconds); err != nil {
			if errors.Is(err, model.ErrMultiKeyUnavailable) {
				return nil, service.TaskErrorWrapperLocal(model.ErrMultiKeyUnavailable, "multi_key_unavailable", http.StatusTooManyRequests)
			}
			logger.LogError(c, common.LogText("task key cost reservation failed for channel %d: %v", info.ChannelId, err))
			return nil, service.TaskErrorWrapperLocal(errors.New(i18n.T(c, i18n.MsgMultiKeyCostRequired)), "model_price_error", http.StatusServiceUnavailable)
		}
	}

	// Channel rate limits keep their public model identity. A capacity denial
	// is a local skip before quota reservation and must never reach the vendor.
	if service.HasVideoRouting(c) {
		if err := service.AdmitFinalChannelModelCapacity(c, info, nil); err != nil {
			var denied *service.ChannelModelCapacityError
			if errors.As(err, &denied) {
				return nil, service.TaskErrorWrapperLocal(denied, "channel_model_capacity_exhausted", http.StatusTooManyRequests)
			}
			logger.LogWarn(c, common.LogText("video capacity admission failed: %s", err.Error()))
			return nil, service.TaskErrorWrapperLocal(errors.New(i18n.T(c, i18n.MsgVideoRouteUnavailable)), "video_capacity_unavailable", http.StatusServiceUnavailable)
		}
	}
	// 7. Reserve the safe amount for every routing attempt. A retry can switch
	// groups and reprice the task, so an existing billing session may need to be
	// raised before any request body is built or sent upstream.
	if taskErr := reserveTaskSubmitQuota(c, info); taskErr != nil {
		return nil, taskErr
	}

	// 8. 构建请求体
	if deferred, ok := adaptor.(interface {
		PrepareTaskSubmission(*gin.Context, *relaycommon.RelayInfo) (*model.TaskPendingSubmission, error)
	}); ok {
		pending, err := deferred.PrepareTaskSubmission(c, info)
		if err != nil {
			return nil, service.TaskErrorWrapperLocal(err, "build_request_failed", http.StatusBadRequest)
		}
		if pending != nil {
			return &TaskSubmitResult{CostSnapshot: costSnapshot, Platform: platform, Quota: info.PriceData.Quota,
				OriginalQuota: info.PriceData.OriginalQuota, PendingSubmission: pending}, nil
		}
	}
	requestBody, err := adaptor.BuildRequestBody(c, info)
	if err != nil {
		if info.UsesParameterPolicyV2() && info.ParameterPolicyFailure {
			if _, incompatible := relaycommon.AsParameterCapabilityViolation(err); incompatible {
				return nil, service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
			}
			return nil, service.TaskErrorWrapperLocal(err, "channel_policy_failed", http.StatusInternalServerError)
		}
		return nil, service.TaskErrorWrapper(err, "build_request_failed", http.StatusInternalServerError, common.UpstreamAddresses(c)...)
	}

	// 9. 发送请求
	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		failure := service.TaskErrorWrapper(err, "do_request_failed", http.StatusInternalServerError, common.UpstreamAddresses(c)...)
		// A transport error after dispatch is not proof that no task was
		// accepted. Do not replay the billable POST on another V2 channel.
		failure.NoRetry = info.UsesParameterPolicyV2() && info.UpstreamRequestStarted
		return nil, failure
	}
	if resp == nil {
		failure := service.TaskErrorWrapperLocal(errors.New("upstream returned an empty response"), "fail_to_fetch_task", http.StatusBadGateway)
		failure.NoRetry = info.UsesParameterPolicyV2() && info.UpstreamRequestStarted
		return nil, failure
	}
	defer resp.Body.Close()
	// Any 2xx reaches the plugin parser; preserve provider-specific error
	// decoding for all other statuses.
	if resp.StatusCode/100 != 2 {
		if parser, ok := adaptor.(channel.TaskSubmitErrorParser); ok {
			return nil, parser.ParseSubmitError(c, resp, info)
		}
		responseBody, _ := io.ReadAll(resp.Body)
		return nil, service.TaskErrorWrapper(fmt.Errorf("%s", string(responseBody)), "fail_to_fetch_task", resp.StatusCode, common.UpstreamAddresses(c)...)
	}

	// 10. Parse only. The controller presents the response after the durable
	// task barrier and billing settlement.
	parsed, taskErr := adaptor.ParseResponse(c, resp, info)
	if taskErr != nil {
		return nil, taskErr
	}
	if parsed == nil {
		failure := service.TaskErrorWrapperLocal(errors.New("task adaptor returned an empty response"), "plugin_submit_response_invalid", http.StatusBadGateway)
		failure.NoRetry = info.UsesParameterPolicyV2()
		return nil, failure
	}

	// 11. 提交后计费调整：让适配器根据上游实际返回调整 OtherRatios
	finalQuota := info.PriceData.Quota
	if parsed.Immediate != nil && parsed.Immediate.Status == model.TaskStatusFailure {
		finalQuota = 0
	} else if info.TieredBillingSnapshot == nil {
		if adjustedRatios := adaptor.AdjustBillingOnSubmit(info, parsed.TaskData); len(adjustedRatios) > 0 {
			if adjustedQuota, ok := recalcQuotaFromRatios(info, adjustedRatios); ok {
				// 基于调整后的 ratios 重新计算 quota
				finalQuota = adjustedQuota
				info.PriceData.ReplaceOtherRatios(adjustedRatios)
				info.PriceData.Quota = finalQuota
			}
		}
	}

	if immediate := parsed.Immediate; immediate != nil {
		switch immediate.Status {
		case model.TaskStatusFailure:
			info.PriceData.OriginalQuota, info.PriceData.Quota = 0, 0
			finalQuota = 0
		case model.TaskStatusSuccess:
			finalQuota = priceImmediateTaskCompletion(c, adaptor, info, platform, parsed)
		}
	}
	info.PriceData.Quota = finalQuota
	return &TaskSubmitResult{
		CostSnapshot:   costSnapshot,
		UpstreamTaskID: parsed.UpstreamTaskID,
		TaskData:       parsed.TaskData,
		ClientResponse: parsed.ClientResponse,
		Platform:       platform,
		Quota:          finalQuota,
		OriginalQuota:  info.PriceData.OriginalQuota,
		Immediate:      parsed.Immediate,
		PluginState:    parsed.PluginState,
	}, nil
}

func reserveTaskKeyCost(lease *model.MultiKeyLease, snapshot *model.TaskCostSnapshot, info *relaycommon.RelayInfo, upstreamFacts map[string]any, seconds float64) error {
	if snapshot == nil || lease.ChannelID != info.ChannelId {
		return errors.New("missing task procurement snapshot")
	}
	var input billingexpr.RequestInput
	switch snapshot.CostUnit {
	case model.CostRelayExpression:
		return errors.New("task procurement requires task usage, unit pricing or a discount")
	case model.CostTaskExpression:
		if snapshot.Request == nil {
			return errors.New("missing task procurement request")
		}
		input = *snapshot.Request
		input.Usage = snapshot.Usage
	case model.CostPerSecond, model.CostPerImage:
		// Use the vendor's quantities even if the retail expression meters a
		// different unit. Legacy adaptors supply them through validated ratios.
		facts := make(map[string]any)
		for k, v := range info.PriceData.OtherRatios() {
			facts[k] = v
		}
		if snap := info.TieredBillingSnapshot; snap != nil {
			maps.Copy(facts, snap.UsageFacts)
		}
		maps.Copy(facts, upstreamFacts)
		if facts["seconds"] == nil {
			if service.ValidGroupPriceVideoSeconds(seconds) {
				facts["seconds"] = seconds
			} else {
				facts["seconds"] = facts["duration"]
			}
		}
		snapshot.SetUsage(facts)
		input.Usage = snapshot.Usage
	}
	original := decimal.NewFromInt(int64(info.PriceData.OriginalQuota))
	cost, err := snapshot.EstimateMultiKeyUSD(billingexpr.TokenParams{}, input, original)
	if err != nil {
		return err
	}
	return model.ReserveMultiKeyLease(lease, cost)
}

// SettleUndeliveredMultiKeyTask handles confirmed vendor work that never
// crossed the durable task barrier. It does not charge the customer's wallet.
func SettleUndeliveredMultiKeyTask(c *gin.Context, info *relaycommon.RelayInfo, result *TaskSubmitResult) {
	lease := model.GetMultiKeyLease(c)
	if lease == nil || result == nil || result.PendingSubmission != nil || info == nil || info.ChannelMeta == nil || lease.ChannelID != info.ChannelId {
		return
	}
	if result.Immediate == nil || result.Immediate.Status != model.TaskStatusSuccess {
		if result.UpstreamTaskID != "" && (result.Immediate == nil || result.Immediate.Status != model.TaskStatusFailure) {
			// There is no row to poll. An accepted job must not look like an
			// undispatched attempt; keep its bounded hold for reconciliation.
			model.SetMultiKeyLease(c, nil)
			err := model.PromoteMultiKeyLease(lease, !lease.ReleaseOnSubmit)
			logger.LogError(c, common.LogText("unpersisted upstream task requires reconciliation for key lease %s (promotion error: %v)", lease.ID, err))
		}
		return
	}
	task := model.InitTask(result.Platform, info)
	task.Status = model.TaskStatusSuccess
	task.Quota = result.Quota
	task.PrivateData.Usage = result.Immediate.Usage
	task.PrivateData.GrossProfit = result.CostSnapshot
	task.PrivateData.BillingContext = &model.TaskBillingContext{
		OriginModelName: info.OriginModelName, OriginalQuota: result.OriginalQuota,
		GroupRatio: info.PriceData.GroupRatioInfo.GroupRatio, TieredSnapshot: info.TieredBillingSnapshot,
		OtherRatios: info.PriceData.OtherRatios(),
	}
	if info.GroupModelDiscountSnapshot != nil {
		task.PrivateData.BillingContext.DiscountSettlementID = "task:" + task.TaskID
	}
	task.BindMultiKeyLease(c)
	task.FreezeTaskGrossProfit(result.Immediate)
	task.PromoteMultiKeyLease(c)
	task.FinishMultiKeyLease()
}

// A decoder can drop or rename public options when building a vendor request.
// Keep the provider facts intact for procurement and only overlay public tiers.
func taskRetailPriceConditions(c *gin.Context, upstream map[string]any, resolution string) map[string]any {
	conditions := make(map[string]any, len(upstream)+2)
	maps.Copy(conditions, upstream)
	if resolution != "" && resolution != "unspecified" {
		conditions["resolution"] = resolution
	}
	value, _ := c.Get(jsplugin.ContextKeyProtocolRequest)
	req, ok := value.(jsplugin.ProtocolRequestContext)
	if !ok || req.Protocol != jsplugin.ProtocolOpenAIImage {
		return conditions
	}
	image := &kitdto.ImageRequest{Model: req.Model}
	body, _ := req.Body.(map[string]any)
	switch body["kind"] {
	case string(jsplugin.BodyJSON):
		input, _ := body["value"].(map[string]any)
		image.Size, _ = input["size"].(string)
		image.Quality, _ = input["quality"].(string)
		if err := image.NormalizeLegacyDalleImageRequest(); err != nil {
			return conditions
		}
	case string(jsplugin.BodyMultipart), string(jsplugin.BodyForm):
		fields, _ := body["fields"].(map[string][]string)
		image.Size = url.Values(fields).Get("size")
		image.Quality = url.Values(fields).Get("quality")
		if image.Model == "gpt-image-1" && image.Quality == "" {
			image.Quality = "standard"
		}
	default:
		return conditions
	}
	maps.Copy(conditions, helper.ImagePriceConditions(image))
	return conditions
}

// priceImmediateTaskCompletion calculates the final price before the durable
// submission barrier. The controller then reserves and settles it once, using
// the same monthly-discount policy as asynchronously completed tasks.
func priceImmediateTaskCompletion(c *gin.Context, adaptor channel.TaskAdaptor, info *relaycommon.RelayInfo, platform constant.TaskPlatform, parsed *channel.TaskSubmitResponse) int {
	result := parsed.Immediate
	if snap := info.TieredBillingSnapshot; snap != nil {
		// Synchronous tiered-image providers may report the aggregate count
		// only through their submit hook. Use just that validated fact.
		if result.UsageFacts["image_count"] == nil && billingexpr.UsedUsageKeys(snap.ExprString)["image_count"] {
			count := adaptor.AdjustBillingOnSubmit(info, parsed.TaskData)["image_count"]
			if billingexpr.ValidTaskImageCount(count) {
				measured := *result
				measured.UsageFacts = make(map[string]any, len(result.UsageFacts)+1)
				maps.Copy(measured.UsageFacts, result.UsageFacts)
				measured.UsageFacts["image_count"] = count
				result = &measured
			}
		}
		price, err := service.ComputeTaskUsagePrice(snap, result)
		if err != nil {
			logger.LogWarn(c, "immediate task expression failed; retaining reservation: "+err.Error())
			return info.PriceData.Quota
		}
		original, clamp := common.QuotaRoundChecked(price.ActualQuotaBeforeGroup)
		if info.GroupModelDiscountSnapshot != nil && price.ActualQuotaBeforeGroup > 0 && original == 0 {
			original = 1
		}
		noteTaskQuotaClamp(info, clamp)
		noteTaskQuotaClamp(info, price.Clamp)
		info.PriceData.OriginalQuota, info.PriceData.Quota = original, price.ActualQuotaAfterGroup
		return info.PriceData.Quota
	}
	if info.PriceData.UsePrice || common.StringsContains(constant.TaskPricePatches, info.OriginModelName) {
		return info.PriceData.Quota
	}
	task := model.InitTask(platform, info)
	task.Status, task.Data = model.TaskStatusSuccess, parsed.TaskData
	task.PrivateData.UpstreamTaskID = parsed.UpstreamTaskID
	task.PrivateData.Usage, task.Usage = result.Usage, result.Usage
	task.PrivateData.BillingContext = &model.TaskBillingContext{ModelRatio: info.PriceData.ModelRatio, GroupRatio: info.PriceData.GroupRatioInfo.GroupRatio, OtherRatios: info.PriceData.OtherRatios(), OriginModelName: info.OriginModelName}
	actualQuota := adaptor.AdjustBillingOnComplete(task, result)
	if actualQuota > 0 && info.GroupModelDiscountSnapshot == nil {
		info.PriceData.Quota = actualQuota
		return actualQuota
	}
	tokens := result.TotalTokens
	if tokens == 0 {
		tokens = result.CompletionTokens
	}
	if tokens <= 0 || info.PriceData.ModelRatio <= 0 {
		return info.PriceData.Quota
	}
	price := info.PriceData
	if !price.ReplaceOtherRatios(task.PrivateData.BillingContext.OtherRatios) {
		return info.PriceData.Quota
	}
	originalRaw := price.ApplyOtherRatiosToFloat(float64(tokens) * price.ModelRatio)
	original, originalClamp := common.QuotaFromFloatChecked(originalRaw)
	if originalRaw > 0 && original == 0 {
		original = 1
	}
	net, netClamp := common.QuotaFromFloatChecked(originalRaw * price.GroupRatioInfo.GroupRatio)
	noteTaskQuotaClamp(info, result.QuotaClamp)
	if info.GroupModelDiscountSnapshot != nil {
		noteTaskQuotaClamp(info, originalClamp)
	}
	noteTaskQuotaClamp(info, netClamp)
	price.OriginalQuota, price.Quota = original, net
	info.PriceData = price
	return net
}

func reserveTaskSubmitQuota(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	if info == nil {
		return service.TaskErrorWrapperLocal(errors.New("relay info is nil"), "pre_consume_quota_failed", http.StatusInternalServerError)
	}
	if info.TaskRelayInfo != nil && info.FundedTaskQuota != nil {
		// A replacement reuses the original reservation. Never start a second
		// billing session or dispatch work beyond the authorized amount.
		if taskQuotaToPreConsume(info) > *info.FundedTaskQuota {
			return service.TaskErrorWrapperLocal(errors.New("retry exceeds funded task quota"), "pre_consume_quota_failed", http.StatusForbidden)
		}
		return nil
	}
	retry := info.Billing != nil
	if !retry && info.PriceData.FreeModel && info.GroupModelDiscountSnapshot == nil {
		return nil
	}
	info.ForcePreConsume = true
	if apiErr := service.PreConsumeBilling(c, taskQuotaToPreConsume(info), info); apiErr != nil {
		taskErr := service.TaskErrorFromAPIError(apiErr)
		if retry {
			taskErr.LocalError = true
		}
		return taskErr
	}
	info.FinalPreConsumedQuota = info.Billing.GetPreConsumedQuota()
	return nil
}

func taskQuotaToPreConsume(info *relaycommon.RelayInfo) int {
	if info == nil {
		return 0
	}
	if info.GroupModelDiscountSnapshot != nil {
		return info.PriceData.OriginalQuota
	}
	return info.PriceData.Quota
}

// recalcQuotaFromRatios 根据 adjustedRatios 从冻结的模型价格输入重新计算
// 原价与结算价。不得通过已取整、已乘分组倍率的 quota 反向除倍率恢复原价。
func recalcQuotaFromRatios(info *relaycommon.RelayInfo, ratios map[string]float64) (int, bool) {
	priceData := info.PriceData
	if !priceData.ReplaceOtherRatios(ratios) {
		return 0, false
	}

	var originalBase float64
	if priceData.UsePrice {
		originalBase = priceData.ModelPrice * common.QuotaPerUnit
	} else {
		originalBase = priceData.ModelRatio / 2 * common.QuotaPerUnit
	}
	if originalBase < 0 {
		return 0, false
	}

	rawOriginalQuota := priceData.ApplyOtherRatiosToFloat(originalBase)
	originalQuota, originalClamp := common.QuotaFromFloatChecked(rawOriginalQuota)
	if info.GroupModelDiscountSnapshot != nil && rawOriginalQuota > 0 && originalQuota == 0 {
		originalQuota = 1
	}
	// Keep the legacy fixed-group rounding order for the fallback net amount:
	// group price is converted first, then request-specific multipliers apply.
	// Only the monthly ledger uses the independently calculated true original.
	netBaseQuota, netBaseClamp := common.QuotaFromFloatChecked(originalBase * priceData.GroupRatioInfo.GroupRatio)
	netQuota, netClamp := common.QuotaFromFloatChecked(
		priceData.ApplyOtherRatiosToFloat(float64(netBaseQuota)),
	)
	if info.GroupModelDiscountSnapshot != nil {
		noteTaskQuotaClamp(info, originalClamp)
	}
	noteTaskQuotaClamp(info, netBaseClamp)
	noteTaskQuotaClamp(info, netClamp)
	priceData.OriginalQuota = originalQuota
	priceData.Quota = netQuota
	info.PriceData = priceData
	return netQuota, true
}

// noteTaskQuotaClamp records the first quota saturation event onto the task's
// RelayInfo so LogTaskConsumption can surface it on the submit log's
// admin_info. First non-nil clamp wins.
func noteTaskQuotaClamp(info *relaycommon.RelayInfo, clamp *common.QuotaClamp) {
	if clamp == nil || info == nil {
		return
	}
	if info.QuotaClamp == nil {
		info.QuotaClamp = clamp
	}
}

var fetchRespBuilders = map[int]func(c *gin.Context) (respBody []byte, taskResp *dto.TaskError){
	relayconstant.RelayModeVideoFetchByID: videoFetchByIDRespBodyBuilder,
}

func RelayTaskFetch(c *gin.Context, relayMode int) (taskResp *dto.TaskError) {
	respBuilder, ok := fetchRespBuilders[relayMode]
	if !ok {
		taskResp = service.TaskErrorWrapperLocal(errors.New("invalid_relay_mode"), "invalid_relay_mode", http.StatusBadRequest)
	}

	respBody, taskErr := respBuilder(c)
	if taskErr != nil {
		return taskErr
	}
	if len(respBody) == 0 {
		respBody = []byte("{\"code\":\"success\",\"data\":null}")
	}
	respBody = service.TaskResponseDataForClient(c, respBody)

	c.Writer.Header().Set("Content-Type", "application/json")
	_, err := io.Copy(c.Writer, bytes.NewBuffer(respBody))
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "copy_response_body_failed", http.StatusInternalServerError)
		return
	}
	return
}

func videoFetchByIDRespBodyBuilder(c *gin.Context) (respBody []byte, taskResp *dto.TaskError) {
	taskId := c.Param("task_id")
	if taskId == "" {
		taskId = c.GetString("task_id")
	}
	userId := c.GetInt("id")

	originTask, exist, err := model.GetByTaskId(userId, taskId)
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "get_task_failed", http.StatusInternalServerError)
		return
	}
	if !exist || !service.TokenMayAccessTask(c, originTask) || !originTask.ResultRetrievable() {
		taskResp = service.TaskErrorWrapperLocal(errors.New("task_not_exist"), "task_not_exist", http.StatusBadRequest)
		return
	}

	taskResponseFormat := common.GetContextKeyString(c, constant.ContextKeyTaskResponseFormat)
	if taskResponseFormat != "" {
		if native, ok := GetTaskAdaptor(originTask.Platform).(channel.NativeTaskProtocol); ok {
			if !native.SupportsNativeTaskFormat(taskResponseFormat) {
				return nil, service.TaskErrorWrapperLocal(errors.New("task does not support the requested native video protocol"), "not_implemented", http.StatusNotImplemented)
			}
			if taskResponseFormat == constant.TaskResponseFormatMiniMaxVideoV2 && originTask.Properties.OriginModelName != "MiniMax-H3" && originTask.Properties.UpstreamModelName != "MiniMax-H3" {
				return nil, service.TaskErrorWrapperLocal(errors.New("task was not created with the MiniMax video V2 protocol"), "invalid_model", http.StatusBadRequest)
			}
			respBody, err = native.RenderNativeTask(c, taskResponseFormat, originTask)
			if err != nil {
				return nil, service.TaskErrorWrapper(err, "convert_to_native_video_failed", http.StatusInternalServerError)
			}
			return respBody, nil
		}
	}
	if taskResponseFormat == constant.TaskResponseFormatMiniMaxVideoV2 {
		adaptor := GetTaskAdaptor(originTask.Platform)
		if adaptor == nil {
			return nil, service.TaskErrorWrapperLocal(fmt.Errorf("invalid channel id: %d", originTask.ChannelId), "invalid_channel_id", http.StatusBadRequest)
		}
		converter, ok := adaptor.(channel.MiniMaxVideoV2Converter)
		if !ok {
			return nil, service.TaskErrorWrapperLocal(errors.New("task does not support the MiniMax video V2 protocol"), "not_implemented", http.StatusNotImplemented)
		}
		if !converter.IsMiniMaxVideoV2Task(originTask) {
			return nil, service.TaskErrorWrapperLocal(errors.New("task was not created with the MiniMax video V2 protocol"), "invalid_model", http.StatusBadRequest)
		}
		respBody, err = converter.ConvertToMiniMaxVideoV2(originTask)
		if err != nil {
			return nil, service.TaskErrorWrapper(err, "convert_to_minimax_video_v2_failed", http.StatusInternalServerError)
		}
		return respBody, nil
	}

	if taskResponseFormat == constant.TaskResponseFormatDoubaoVideo {
		adaptor := GetTaskAdaptor(originTask.Platform)
		if adaptor == nil {
			return nil, service.TaskErrorWrapperLocal(fmt.Errorf("invalid channel id: %d", originTask.ChannelId), "invalid_channel_id", http.StatusBadRequest)
		}
		converter, ok := adaptor.(channel.NativeVideoConverter)
		if !ok {
			return nil, service.TaskErrorWrapperLocal(errors.New("task does not support the Doubao video protocol"), "not_implemented", http.StatusNotImplemented)
		}
		respBody, err = converter.ConvertToNativeVideo(originTask)
		if err != nil {
			return nil, service.TaskErrorWrapper(err, "convert_to_native_video_failed", http.StatusInternalServerError)
		}
		return respBody, nil
	} else if taskResponseFormat == constant.TaskResponseFormatAliVideo {
		adaptor := GetTaskAdaptor(originTask.Platform)
		if adaptor == nil {
			return nil, service.TaskErrorWrapperLocal(fmt.Errorf("invalid channel id: %d", originTask.ChannelId), "invalid_channel_id", http.StatusBadRequest)
		}
		converter, ok := adaptor.(channel.AliNativeVideoConverter)
		if !ok {
			return nil, service.TaskErrorWrapperLocal(errors.New("task does not support the Ali video protocol"), "not_implemented", http.StatusNotImplemented)
		}
		respBody, err = converter.ConvertToAliNativeVideo(originTask)
		if err != nil {
			return nil, service.TaskErrorWrapper(err, "convert_to_ali_native_video_failed", http.StatusInternalServerError)
		}
		return respBody, nil
	}

	isOpenAIVideoAPI := strings.HasPrefix(c.Request.RequestURI, "/v1/videos/")

	// Gemini/Vertex 支持实时查询：用户 fetch 时直接从上游拉取最新状态
	if realtimeResp := tryRealtimeFetch(originTask, isOpenAIVideoAPI); len(realtimeResp) > 0 {
		respBody = realtimeResp
		return
	}

	// OpenAI Video API 格式: 走各 adaptor 的 ConvertToOpenAIVideo
	if isOpenAIVideoAPI {
		adaptor := GetTaskAdaptor(originTask.Platform)
		if adaptor == nil {
			taskResp = service.TaskErrorWrapperLocal(fmt.Errorf("invalid channel id: %d", originTask.ChannelId), "invalid_channel_id", http.StatusBadRequest)
			return
		}
		if converter, ok := adaptor.(channel.OpenAIVideoConverter); ok {
			openAIVideoData, err := converter.ConvertToOpenAIVideo(originTask)
			if err != nil {
				taskResp = service.TaskErrorWrapper(err, "convert_to_openai_video_failed", http.StatusInternalServerError)
				return
			}
			respBody = openAIVideoData
			return
		}
		taskResp = service.TaskErrorWrapperLocal(fmt.Errorf("not_implemented:%s", originTask.Platform), "not_implemented", http.StatusNotImplemented)
		return
	}

	// 通用 TaskDto 格式
	respBody, err = common.Marshal(dto.TaskResponse[any]{
		Code: "success",
		Data: TaskModel2Dto(c, originTask),
	})
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "marshal_response_failed", http.StatusInternalServerError)
	}
	return
}

// tryRealtimeFetch 尝试从上游实时拉取 Gemini/Vertex 任务状态。
// 仅当渠道类型为 Gemini 或 Vertex 时触发；其他渠道或出错时返回 nil。
// 当非 OpenAI Video API 时，还会构建自定义格式的响应体。
func tryRealtimeFetch(task *model.Task, isOpenAIVideoAPI bool) []byte {
	channelModel, err := model.GetChannelById(task.ChannelId, true)
	if err != nil {
		return nil
	}
	if channelModel.Type != constant.ChannelTypeVertexAi && channelModel.Type != constant.ChannelTypeGemini {
		return nil
	}

	baseURL := constant.GetChannelBaseURL(channelModel.Type)
	if channelModel.GetBaseURL() != "" {
		baseURL = channelModel.GetBaseURL()
	}
	proxy := channelModel.GetSetting().Proxy
	adaptor := GetTaskAdaptor(constant.TaskPlatform(strconv.Itoa(channelModel.Type)))
	if adaptor == nil {
		return nil
	}
	key := channelModel.Key
	if task.PrivateData.Key != "" {
		key = task.PrivateData.Key
	}
	adaptor.Init(&relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{
		ChannelType:          channelModel.Type,
		ChannelId:            channelModel.Id,
		ChannelBaseUrl:       baseURL,
		ApiKey:               key,
		ChannelSetting:       channelModel.GetSetting(),
		ChannelOtherSettings: channelModel.GetOtherSettings(),
		HeadersOverride:      task.RequestHeaderPolicies().Merge(channelModel.GetHeaderOverride()),
	}})

	resp, err := adaptor.FetchTask(baseURL, key, task, proxy)
	if err != nil || resp == nil {
		return nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}

	ti, err := adaptor.ParseTaskResult(task, resp, body)
	if err != nil || ti == nil {
		return nil
	}

	snap := task.Snapshot()
	status := model.TaskStatus(ti.Status)
	finished := status == model.TaskStatusSuccess || status == model.TaskStatusFailure
	if finished && snap.Status != model.TaskStatusSuccess && snap.Status != model.TaskStatusFailure {
		// Finishing a task settles or refunds it. Let the poller record the
		// final status, as it does for every other task, so that happens once.
		upstreamID := task.GetUpstreamTaskID()
		_ = service.UpdateVideoTasks(context.Background(), task.Platform,
			map[int][]string{task.ChannelId: {upstreamID}}, map[string]*model.Task{upstreamID: task})
	} else {
		// 将上游最新状态更新到 task
		if ti.Status != "" {
			task.Status = status
		}
		if ti.Progress != "" {
			task.Progress = ti.Progress
		}
		if strings.HasPrefix(ti.Url, "data:") {
			// data: URI — kept in Data, not ResultURL
		} else if ti.Url != "" {
			task.PrivateData.ResultURL = ti.Url
		} else if task.Status == model.TaskStatusSuccess {
			// No URL from adaptor — construct proxy URL using public task ID
			task.PrivateData.ResultURL = taskcommon.BuildProxyURL(task.TaskID)
		}

		if !snap.Equal(task.Snapshot()) {
			_, _ = task.UpdateWithStatus(snap.Status)
		}
	}

	// OpenAI Video API 由调用者的 ConvertToOpenAIVideo 分支处理
	if isOpenAIVideoAPI {
		return nil
	}

	// 非 OpenAI Video API: 构建自定义格式响应
	format := detectVideoFormat(body)
	out := map[string]any{
		"error":    nil,
		"format":   format,
		"metadata": nil,
		"status":   mapTaskStatusToSimple(task.Status),
		"task_id":  task.TaskID,
		"url":      task.GetResultURL(),
	}
	respBody, _ := common.Marshal(dto.TaskResponse[any]{
		Code: "success",
		Data: out,
	})
	return respBody
}

// detectVideoFormat 从 Gemini/Vertex 原始响应中探测视频格式
func detectVideoFormat(rawBody []byte) string {
	var raw map[string]any
	if err := common.Unmarshal(rawBody, &raw); err != nil {
		return "mp4"
	}
	respObj, ok := raw["response"].(map[string]any)
	if !ok {
		return "mp4"
	}
	vids, ok := respObj["videos"].([]any)
	if !ok || len(vids) == 0 {
		return "mp4"
	}
	v0, ok := vids[0].(map[string]any)
	if !ok {
		return "mp4"
	}
	mt, ok := v0["mimeType"].(string)
	if !ok || mt == "" || strings.Contains(mt, "mp4") {
		return "mp4"
	}
	return mt
}

// mapTaskStatusToSimple 将内部 TaskStatus 映射为简化状态字符串
func mapTaskStatusToSimple(status model.TaskStatus) string {
	switch status {
	case model.TaskStatusSuccess:
		return "succeeded"
	case model.TaskStatusFailure:
		return "failed"
	case model.TaskStatusQueued, model.TaskStatusSubmitted:
		return "queued"
	default:
		return "processing"
	}
}

func TaskModel2Dto(c *gin.Context, task *model.Task) *dto.TaskDto {
	return &dto.TaskDto{
		ID:         task.ID,
		CreatedAt:  task.CreatedAt,
		UpdatedAt:  task.UpdatedAt,
		TaskID:     task.TaskID,
		Platform:   string(task.Platform),
		UserId:     task.UserId,
		Group:      task.Group,
		ChannelId:  task.ChannelId,
		Quota:      task.Quota,
		Action:     constant.NormalizeTaskAction(task.Action),
		Status:     string(task.Status),
		FailReason: service.TaskFailReasonForClient(c, task.FailReason),
		ResultURL:  task.GetResultURL(),
		SubmitTime: task.SubmitTime,
		StartTime:  task.StartTime,
		FinishTime: task.FinishTime,
		Progress:   task.Progress,
		Properties: task.Properties,
		Username:   task.Username,
		Usage:      task.Usage,
		Data:       service.TaskResponseDataForClient(c, task.Data),
	}
}
