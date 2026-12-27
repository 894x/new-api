package model

import (
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/dynamic_routing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/performance_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Option struct {
	Key   string `json:"key" gorm:"primaryKey"`
	Value string `json:"value"`
}

const LogFilterStatusCodesKey = "LogFilterStatusCodes"
const DefaultLogFilterStatusCodes = "200-202,204,400-404,408,409,413,422,429,499,500-504,524"

const DNSPodConfigOptionKey = "DNSPodTrafficConfigSecret"
const retiredAssetQuotaOptionKey = "asset_storage_setting.default_quota_mb"

var groupPricingOptionMutex sync.Mutex

var ErrUserGroupChanged = errors.New("user group changed; reload the configuration")

type UserGroupTransition struct {
	UserID        int
	ExpectedGroup string
	NewGroup      string
}

func AllOption() ([]*Option, error) {
	var options []*Option
	// Historical body-policy revisions are only needed by pinned replays and
	// rollbacks. Keep their cumulative size out of every options sync.
	err := DB.Not(clause.Like{Column: clause.Column{Name: "key"}, Value: parameterPolicyArchivePrefix + "%"}).Find(&options).Error
	return options, err
}

func InitOptionMap() {
	_ = applyGroupModelAccess("{}")
	_ = ratio_setting.UpdateGroupModelPrices("[]")
	_ = ratio_setting.UpdateCustomerModelPrices("{}")
	common.OptionMapRWMutex.Lock()
	common.OptionMap = make(map[string]string)
	common.OptionMap[GroupModelAccessOptionKey] = "{}"
	common.OptionMap[LogExportMaxRowsOptionKey] = strconv.Itoa(DefaultLogExportMaxRows)
	common.OptionMap[RequestCaptureStorageOptionKey] = DefaultRequestCaptureStorageJSON
	dashboardRateLimits = defaultDashboardRateLimits()
	encodedLimits, _ := common.Marshal(dashboardRateLimits)
	common.OptionMap[DashboardRateLimitsOptionKey] = string(encodedLimits)

	// 添加原有的系统配置
	common.OptionMap["FileUploadPermission"] = strconv.Itoa(common.FileUploadPermission)
	common.OptionMap["FileDownloadPermission"] = strconv.Itoa(common.FileDownloadPermission)
	common.OptionMap["ImageUploadPermission"] = strconv.Itoa(common.ImageUploadPermission)
	common.OptionMap["ImageDownloadPermission"] = strconv.Itoa(common.ImageDownloadPermission)
	common.OptionMap["PasswordLoginEnabled"] = strconv.FormatBool(common.PasswordLoginEnabled)
	common.OptionMap["PasswordRegisterEnabled"] = strconv.FormatBool(common.PasswordRegisterEnabled)
	common.OptionMap["EmailVerificationEnabled"] = strconv.FormatBool(common.EmailVerificationEnabled)
	common.OptionMap["GitHubOAuthEnabled"] = strconv.FormatBool(common.GitHubOAuthEnabled)
	common.OptionMap["LinuxDOOAuthEnabled"] = strconv.FormatBool(common.LinuxDOOAuthEnabled)
	common.OptionMap["TelegramOAuthEnabled"] = strconv.FormatBool(common.TelegramOAuthEnabled)
	common.OptionMap["WeChatAuthEnabled"] = strconv.FormatBool(common.WeChatAuthEnabled)
	common.OptionMap["TurnstileCheckEnabled"] = strconv.FormatBool(common.TurnstileCheckEnabled)
	common.OptionMap["RegisterEnabled"] = strconv.FormatBool(common.RegisterEnabled)
	common.OptionMap["AutomaticDisableChannelEnabled"] = strconv.FormatBool(common.AutomaticDisableChannelEnabled)
	common.OptionMap["AutomaticEnableChannelEnabled"] = strconv.FormatBool(common.AutomaticEnableChannelEnabled)
	common.OptionMap[LogFilterStatusCodesKey] = DefaultLogFilterStatusCodes
	common.OptionMap["LogConsumeEnabled"] = strconv.FormatBool(common.LogConsumeEnabled)
	common.OptionMap["DisplayInCurrencyEnabled"] = strconv.FormatBool(common.DisplayInCurrencyEnabled)
	common.OptionMap["DisplayTokenStatEnabled"] = strconv.FormatBool(common.DisplayTokenStatEnabled)
	common.OptionMap["DrawingEnabled"] = strconv.FormatBool(common.DrawingEnabled)
	common.OptionMap["TaskEnabled"] = strconv.FormatBool(common.TaskEnabled)
	common.OptionMap["TaskPluginEnabled"] = strconv.FormatBool(constant.TaskPluginEnabled)
	jsplugin.DefaultRegistry.SetEnabled(constant.TaskPluginEnabled)
	common.OptionMap[setting.TaskPluginMarketplaceSourcesKey] = setting.TaskPluginMarketplaceSources2JsonString()
	common.OptionMap[setting.TaskPluginDisabledFactoryKeysKey] = "[]"
	jsplugin.DefaultRegistry.SetDisabledFactoryKeys(nil)
	common.OptionMap["DataExportEnabled"] = strconv.FormatBool(common.DataExportEnabled)
	common.OptionMap["ChannelDisableThreshold"] = strconv.FormatFloat(common.ChannelDisableThreshold, 'f', -1, 64)
	common.OptionMap["EmailDomainRestrictionEnabled"] = strconv.FormatBool(common.EmailDomainRestrictionEnabled)
	common.OptionMap["EmailAliasRestrictionEnabled"] = strconv.FormatBool(common.EmailAliasRestrictionEnabled)
	common.OptionMap["EmailDomainWhitelist"] = strings.Join(common.EmailDomainWhitelist, ",")
	common.OptionMap["SMTPServer"] = ""
	common.OptionMap["EmailProvider"] = "smtp"
	common.OptionMap["ResendApiKey"] = ""
	common.OptionMap["ResendFrom"] = ""
	common.OptionMap["SMTPFrom"] = ""
	common.OptionMap["SMTPPort"] = strconv.Itoa(common.SMTPPort)
	common.OptionMap["SMTPAccount"] = ""
	common.OptionMap["SMTPToken"] = ""
	common.OptionMap["SMTPSSLEnabled"] = strconv.FormatBool(common.SMTPSSLEnabled)
	common.OptionMap["SMTPStartTLSEnabled"] = strconv.FormatBool(common.SMTPStartTLSEnabled)
	common.OptionMap["SMTPInsecureSkipVerify"] = strconv.FormatBool(common.SMTPInsecureSkipVerify)
	common.OptionMap["SMTPForceAuthLogin"] = strconv.FormatBool(common.SMTPForceAuthLogin)
	common.OptionMap["Notice"] = ""
	common.OptionMap["About"] = ""
	common.OptionMap["HomePageTemplate"] = ""
	common.OptionMap["HomePageContent"] = ""
	common.OptionMap["BusinessContactEmail"] = "ruiheng@rhcontact.cn"
	common.OptionMap["BusinessContactQRCode"] = "/business-contact-wechat.jpg"
	common.OptionMap["Footer"] = common.Footer
	common.OptionMap["SystemName"] = common.SystemName
	common.OptionMap["Logo"] = common.Logo
	common.OptionMap["ServerAddress"] = ""
	common.OptionMap["TaskPublicAddress"] = system_setting.TaskPublicAddress
	common.OptionMap["WorkerUrl"] = system_setting.WorkerUrl
	common.OptionMap["WorkerValidKey"] = system_setting.WorkerValidKey
	common.OptionMap["WorkerAllowHttpImageRequestEnabled"] = strconv.FormatBool(system_setting.WorkerAllowHttpImageRequestEnabled)
	common.OptionMap["PayAddress"] = ""
	common.OptionMap["CustomCallbackAddress"] = ""
	common.OptionMap["EpayId"] = ""
	common.OptionMap["EpayKey"] = ""
	common.OptionMap["WechatPayAppID"] = setting.WechatPayAppID
	common.OptionMap["WechatPayMchID"] = setting.WechatPayMchID
	common.OptionMap["WechatPayMerchantSerialNumber"] = setting.WechatPayMerchantSerialNumber
	common.OptionMap["WechatPayAPIv3Key"] = setting.WechatPayAPIv3Key
	common.OptionMap["WechatPayMerchantPrivateKey"] = setting.WechatPayMerchantPrivateKey
	common.OptionMap["WechatPayPublicKeyID"] = setting.WechatPayPublicKeyID
	common.OptionMap["WechatPayPublicKey"] = setting.WechatPayPublicKey
	common.OptionMap["Price"] = strconv.FormatFloat(operation_setting.Price, 'f', -1, 64)
	common.OptionMap["USDExchangeRate"] = strconv.FormatFloat(operation_setting.USDExchangeRate, 'f', -1, 64)
	common.OptionMap["MinTopUp"] = strconv.Itoa(operation_setting.MinTopUp)
	common.OptionMap["StripeMinTopUp"] = strconv.Itoa(setting.StripeMinTopUp)
	common.OptionMap["StripeApiSecret"] = setting.StripeApiSecret
	common.OptionMap["StripeWebhookSecret"] = setting.StripeWebhookSecret
	common.OptionMap["StripePriceId"] = setting.StripePriceId
	common.OptionMap["StripeUnitPrice"] = strconv.FormatFloat(setting.StripeUnitPrice, 'f', -1, 64)
	common.OptionMap["StripePromotionCodesEnabled"] = strconv.FormatBool(setting.StripePromotionCodesEnabled)
	common.OptionMap["CreemApiKey"] = setting.CreemApiKey
	common.OptionMap["CreemProducts"] = setting.CreemProducts
	common.OptionMap["CreemTestMode"] = strconv.FormatBool(setting.CreemTestMode)
	common.OptionMap["CreemWebhookSecret"] = setting.CreemWebhookSecret
	common.OptionMap["WaffoEnabled"] = strconv.FormatBool(setting.WaffoEnabled)
	common.OptionMap["WaffoApiKey"] = setting.WaffoApiKey
	common.OptionMap["WaffoPrivateKey"] = setting.WaffoPrivateKey
	common.OptionMap["WaffoPublicCert"] = setting.WaffoPublicCert
	common.OptionMap["WaffoSandboxPublicCert"] = setting.WaffoSandboxPublicCert
	common.OptionMap["WaffoSandboxApiKey"] = setting.WaffoSandboxApiKey
	common.OptionMap["WaffoSandboxPrivateKey"] = setting.WaffoSandboxPrivateKey
	common.OptionMap["WaffoSandbox"] = strconv.FormatBool(setting.WaffoSandbox)
	common.OptionMap["WaffoMerchantId"] = setting.WaffoMerchantId
	common.OptionMap["WaffoNotifyUrl"] = setting.WaffoNotifyUrl
	common.OptionMap["WaffoReturnUrl"] = setting.WaffoReturnUrl
	common.OptionMap["WaffoSubscriptionReturnUrl"] = setting.WaffoSubscriptionReturnUrl
	common.OptionMap["WaffoCurrency"] = setting.WaffoCurrency
	common.OptionMap["WaffoUnitPrice"] = strconv.FormatFloat(setting.WaffoUnitPrice, 'f', -1, 64)
	common.OptionMap["WaffoMinTopUp"] = strconv.Itoa(setting.WaffoMinTopUp)
	common.OptionMap["WaffoPayMethods"] = setting.WaffoPayMethods2JsonString()
	common.OptionMap["WaffoPancakeMerchantID"] = setting.WaffoPancakeMerchantID
	common.OptionMap["WaffoPancakePrivateKey"] = setting.WaffoPancakePrivateKey
	common.OptionMap["WaffoPancakeReturnURL"] = setting.WaffoPancakeReturnURL
	common.OptionMap["WaffoPancakeUnitPrice"] = strconv.FormatFloat(setting.WaffoPancakeUnitPrice, 'f', -1, 64)
	common.OptionMap["WaffoPancakeMinTopUp"] = strconv.Itoa(setting.WaffoPancakeMinTopUp)
	common.OptionMap["WaffoPancakeStoreID"] = setting.WaffoPancakeStoreID
	common.OptionMap["WaffoPancakeProductID"] = setting.WaffoPancakeProductID
	common.OptionMap["TopupGroupRatio"] = common.TopupGroupRatio2JSONString()
	common.OptionMap["Chats"] = setting.Chats2JsonString()
	common.OptionMap["AutoGroups"] = setting.AutoGroups2JsonString()
	common.OptionMap["DefaultUseAutoGroup"] = strconv.FormatBool(setting.DefaultUseAutoGroup)
	common.OptionMap["MaxTokenAutoGroups"] = strconv.Itoa(setting.GetMaxTokenAutoGroups())
	common.OptionMap["PayMethods"] = operation_setting.PayMethods2JsonString()
	common.OptionMap["GitHubClientId"] = ""
	common.OptionMap["GitHubClientSecret"] = ""
	common.OptionMap["TelegramBotToken"] = ""
	common.OptionMap["TelegramBotName"] = ""
	common.OptionMap["WeChatServerAddress"] = ""
	common.OptionMap["WeChatServerToken"] = ""
	common.OptionMap["WeChatAccountQRCodeImageURL"] = ""
	common.OptionMap["TurnstileSiteKey"] = ""
	common.OptionMap["TurnstileSecretKey"] = ""
	common.OptionMap["QuotaForNewUser"] = strconv.Itoa(common.QuotaForNewUser)
	common.OptionMap["QuotaForInviter"] = strconv.Itoa(common.QuotaForInviter)
	common.OptionMap["QuotaForInvitee"] = strconv.Itoa(common.QuotaForInvitee)
	common.OptionMap["QuotaRemindEnabled"] = strconv.FormatBool(common.QuotaRemindEnabled)
	common.OptionMap["QuotaRemindThreshold"] = strconv.Itoa(common.QuotaRemindThreshold)
	common.OptionMap["PreConsumedQuota"] = strconv.Itoa(common.PreConsumedQuota)
	common.OptionMap["ModelRequestRateLimitCount"] = strconv.Itoa(setting.ModelRequestRateLimitCount)
	common.OptionMap["ModelRequestRateLimitDurationMinutes"] = strconv.Itoa(setting.ModelRequestRateLimitDurationMinutes)
	common.OptionMap["ModelRequestRateLimitSuccessCount"] = strconv.Itoa(setting.ModelRequestRateLimitSuccessCount)
	common.OptionMap["ModelRequestRateLimitTPM"] = strconv.Itoa(setting.ModelRequestRateLimitTPM)
	common.OptionMap["ModelRequestRateLimitGroup"] = setting.ModelRequestRateLimitGroup2JSONString()
	common.OptionMap["ModelRatio"] = ratio_setting.ModelRatio2JSONString()
	common.OptionMap["ModelPrice"] = ratio_setting.ModelPrice2JSONString()
	common.OptionMap["CacheRatio"] = ratio_setting.CacheRatio2JSONString()
	common.OptionMap["CreateCacheRatio"] = ratio_setting.CreateCacheRatio2JSONString()
	common.OptionMap["GroupRatio"] = ratio_setting.GroupRatio2JSONString()
	common.OptionMap["GroupGroupRatio"] = ratio_setting.GroupGroupRatio2JSONString()
	common.OptionMap["UserUsableGroups"] = setting.UserUsableGroups2JSONString()
	common.OptionMap["CompletionRatio"] = ratio_setting.CompletionRatio2JSONString()
	common.OptionMap["ImageRatio"] = ratio_setting.ImageRatio2JSONString()
	common.OptionMap["AudioRatio"] = ratio_setting.AudioRatio2JSONString()
	common.OptionMap["AudioCompletionRatio"] = ratio_setting.AudioCompletionRatio2JSONString()
	common.OptionMap["TopUpLink"] = common.TopUpLink
	//common.OptionMap["ChatLink"] = common.ChatLink
	//common.OptionMap["ChatLink2"] = common.ChatLink2
	common.OptionMap["QuotaPerUnit"] = strconv.FormatFloat(common.QuotaPerUnit, 'f', -1, 64)
	common.OptionMap["RetryTimes"] = strconv.Itoa(common.RetryTimes)
	common.OptionMap["DataExportInterval"] = strconv.Itoa(common.DataExportInterval)
	common.OptionMap["DataExportDefaultTime"] = common.DataExportDefaultTime
	common.OptionMap["DefaultCollapseSidebar"] = strconv.FormatBool(common.DefaultCollapseSidebar)
	common.OptionMap["MjNotifyEnabled"] = strconv.FormatBool(setting.MjNotifyEnabled)
	common.OptionMap["MjAccountFilterEnabled"] = strconv.FormatBool(setting.MjAccountFilterEnabled)
	common.OptionMap["MjModeClearEnabled"] = strconv.FormatBool(setting.MjModeClearEnabled)
	common.OptionMap["MjForwardUrlEnabled"] = strconv.FormatBool(setting.MjForwardUrlEnabled)
	common.OptionMap["MjActionCheckSuccessEnabled"] = strconv.FormatBool(setting.MjActionCheckSuccessEnabled)
	common.OptionMap["CheckSensitiveEnabled"] = strconv.FormatBool(setting.CheckSensitiveEnabled)
	common.OptionMap["DemoSiteEnabled"] = strconv.FormatBool(operation_setting.DemoSiteEnabled)
	common.OptionMap["SelfUseModeEnabled"] = strconv.FormatBool(operation_setting.SelfUseModeEnabled)
	common.OptionMap["ModelRequestRateLimitEnabled"] = strconv.FormatBool(setting.ModelRequestRateLimitEnabled)
	common.OptionMap["CheckSensitiveOnPromptEnabled"] = strconv.FormatBool(setting.CheckSensitiveOnPromptEnabled)
	common.OptionMap["StopOnSensitiveEnabled"] = strconv.FormatBool(setting.StopOnSensitiveEnabled)
	common.OptionMap["SensitiveWords"] = setting.SensitiveWordsToString()
	common.OptionMap["StreamCacheQueueLength"] = strconv.Itoa(setting.StreamCacheQueueLength)
	common.OptionMap["AutomaticDisableKeywords"] = operation_setting.AutomaticDisableKeywordsToString()
	common.OptionMap["AutomaticDisableStatusCodes"] = operation_setting.AutomaticDisableStatusCodesToString()
	common.OptionMap["AutomaticRetryStatusCodes"] = operation_setting.AutomaticRetryStatusCodesToString()
	common.OptionMap["ExposeRatioEnabled"] = strconv.FormatBool(ratio_setting.IsExposeRatioEnabled())

	// 自动添加所有注册的模型配置
	modelConfigs := config.GlobalConfig.ExportAllConfigs()
	maps.Copy(common.OptionMap, modelConfigs)

	common.OptionMapRWMutex.Unlock()
	loadOptionsFromDatabase()
}

func loadOptionsFromDatabase() {
	requestPolicyOptionMutex.Lock()
	defer requestPolicyOptionMutex.Unlock()
	defer func() {
		if err := refreshRequestPolicySnapshot(); err != nil {
			common.SysError(common.LogText("invalid request policy: %s", err.Error()))
		}
	}()
	passkeyOptionMutex.Lock()
	defer passkeyOptionMutex.Unlock()
	passkeyOptions := make(map[string]string)
	dynamicRoutingOptionsMu.Lock()
	defer dynamicRoutingOptionsMu.Unlock()
	dynamicValues := make(map[string]string)
	groupPricingOptionMutex.Lock()
	defer groupPricingOptionMutex.Unlock()

	options, err := AllOption()
	if err != nil {
		common.SysError("failed to load options from database: " + err.Error())
		return
	}
	reloadParameterPolicyReleases(options)
	optionValues := make(map[string]string, len(options))
	for _, option := range options {
		optionValues[option.Key] = option.Value
	}
	groupRatios, hasGroupRatios := optionValues["GroupRatio"]
	modelTieredRatios, hasModelTieredRatios := optionValues[ratio_setting.ModelTieredRatiosOptionKey]
	updatesGroupPricing := hasGroupRatios || hasModelTieredRatios
	if updatesGroupPricing {
		if !hasGroupRatios {
			groupRatios = ratio_setting.GroupRatio2JSONString()
		}
		if !hasModelTieredRatios {
			modelTieredRatios = ratio_setting.ModelTieredRatios2JSONString()
		}
		if err := applyGroupPricingOptions(groupRatios, modelTieredRatios); err != nil {
			common.SysLog("failed to update group pricing options: " + err.Error())
			if recoveryErr := ratio_setting.RecoverGroupPricingConfiguration(groupRatios); recoveryErr != nil {
				common.SysLog("failed to recover safe group pricing runtime: " + recoveryErr.Error())
			}
			common.OptionMapRWMutex.Lock()
			common.OptionMap["GroupRatio"] = groupRatios
			common.OptionMap[ratio_setting.ModelTieredRatiosOptionKey] = modelTieredRatios
			common.OptionMapRWMutex.Unlock()
		}
	}
	for _, option := range options {
		if IsParameterPolicyOption(option.Key) {
			continue
		}
		if IsPasskeyDomainOption(option.Key) {
			passkeyOptions[option.Key] = option.Value
			continue
		}
		if strings.HasPrefix(option.Key, dynamic_routing_setting.OptionPrefix) {
			dynamicValues[option.Key] = option.Value
			continue
		}
		if updatesGroupPricing &&
			(option.Key == "GroupRatio" || option.Key == ratio_setting.ModelTieredRatiosOptionKey) {
			continue
		}
		err := updateOptionMap(option.Key, option.Value)
		if err != nil {
			common.SysLog(common.LogText("failed to update option map: %s", err.Error()))
		}
	}
	applyPasskeyDomainOptions(passkeyOptions)
	if len(dynamicValues) == 0 {
		return
	}
	candidate, err := dynamic_routing_setting.MergeOptionValues(dynamic_routing_setting.GetSetting(), dynamicValues)
	if err != nil {
		common.SysLog("failed to load dynamic routing options: " + err.Error())
		return
	}
	common.OptionMapRWMutex.Lock()
	defer common.OptionMapRWMutex.Unlock()
	if err := dynamic_routing_setting.ReplaceAndSync(candidate); err != nil {
		common.SysLog("failed to publish dynamic routing options: " + err.Error())
		return
	}
	for key, value := range dynamicValues {
		common.OptionMap[key] = value
	}
}

func SyncOptions(frequency int) {
	for {
		time.Sleep(time.Duration(frequency) * time.Second)
		common.SysLog(common.LogText("syncing options from database"))
		loadOptionsFromDatabase()
	}
}

func validateOptionValue(key string, value string) error {
	if IsRetiredPricingOption(key) {
		return errors.New("upstream costs must be configured on channels")
	}
	if key == legacyAccessTokenRetireAtKey {
		return errLegacyRetireAtReadOnly
	}
	if IsParameterPolicyOption(key) || strings.HasPrefix(key, UserRequestPolicyOptionPrefix) {
		return errors.New("Invalid parameters")
	}
	if strings.HasPrefix(key, ModelRequestPolicyOptionPrefix) {
		policy, err := ParseModelRequestPolicy(value)
		if err != nil {
			return err
		}
		if key != modelRequestPolicyKey(policy.Model) {
			return errors.New("model request policy key does not match model")
		}
		return nil
	}
	if key == GroupModelAccessOptionKey {
		return errors.New("group-model access requires its dedicated matrix endpoint")
	}
	if key == LogFilterStatusCodesKey {
		_, err := operation_setting.ParseHTTPStatusCodeRanges(value)
		return err
	}
	if key == LogExportMaxRowsOptionKey {
		_, err := ParseLogExportMaxRows(value)
		return err
	}
	if key == DNSPodConfigOptionKey {
		return errors.New("DNSPod configuration requires its dedicated verified endpoint")
	}
	if key == "GroupModelChannelGroups" {
		return errors.New("resource group policies have been removed; use model routing pools")
	}
	if key == retiredAssetQuotaOptionKey {
		return errors.New("asset storage quotas have been removed")
	}
	if key == DashboardRateLimitsOptionKey {
		_, err := parseDashboardRateLimits(value)
		return err
	}
	if key == RequestCaptureStorageOptionKey {
		_, err := ParseRequestCaptureStorageSettings(value)
		return err
	}
	if strings.HasPrefix(key, dynamic_routing_setting.OptionPrefix) {
		return fmt.Errorf("dynamic routing settings must be updated atomically")
	}
	if err := operation_setting.ValidateQuotaOption(key, value); err != nil {
		return err
	}
	if key == "EmailProvider" || key == "ResendApiKey" || key == "ResendFrom" {
		if key == "EmailProvider" && value != "smtp" && value != "resend" {
			return common.NewMessage("Email sending method must be SMTP or Resend")
		}
		common.OptionMapRWMutex.RLock()
		settings := map[string]string{
			"EmailProvider": common.OptionMap["EmailProvider"],
			"ResendApiKey":  common.OptionMap["ResendApiKey"],
			"ResendFrom":    common.OptionMap["ResendFrom"],
		}
		common.OptionMapRWMutex.RUnlock()
		settings[key] = value
		// While Resend is the active method, a change must keep settings it can
		// send with. Inactive drafts are checked when Resend is turned on.
		if settings["EmailProvider"] == "resend" {
			return common.ValidateResendConfiguration(settings["ResendApiKey"], settings["ResendFrom"])
		}
	}
	if key == "ResendKeyConfigured" {
		return common.NewMessage("Resend key configuration status is read-only")
	}
	if key == operation_setting.ToolPriceOptionKey {
		return operation_setting.ValidateToolPricesJSON(value)
	}
	if key == operation_setting.ChannelTestConcurrencyOptionKey {
		return operation_setting.ValidateChannelTestConcurrency(value)
	}
	if key == operation_setting.LogMaxRangeDaysOptionKey {
		return operation_setting.ValidateLogMaxRangeDays(value)
	}
	if key == "MaxTokenAutoGroups" {
		return setting.ValidateMaxTokenAutoGroups(value)
	}
	if key == "ModelRequestRateLimitTPM" {
		return setting.ValidateModelRequestRateLimitTPM(value)
	}
	if key == "ModelRequestRateLimitGroup" {
		return setting.CheckModelRequestRateLimitGroup(value)
	}
	if key == "GroupRatio" {
		return ratio_setting.CheckGroupRatio(value)
	}
	if key == ratio_setting.ModelTieredRatiosOptionKey {
		return ratio_setting.CheckModelTieredRatios(value)
	}
	if key == ratio_setting.CustomerPricesOptionKey {
		prices, err := ratio_setting.ParseCustomerModelPrices(value)
		if err != nil {
			return err
		}
		for customer, groups := range prices {
			if err := ValidateCustomerPriceTiers(groups, ratio_setting.GetCustomerGroupPrices(customer)); err != nil {
				return err
			}
		}
		return nil
	}
	if key == ratio_setting.GroupGroupModelRatioOptionKey {
		_, err := ratio_setting.ParseGroupGroupModelRatios(value)
		return err
	}
	if key == "error_setting.blocked_response_headers" {
		_, err := operation_setting.ValidateBlockedResponseHeadersJSON(value)
		return err
	}
	if key == "error_setting.response_replacement_rules" {
		_, err := operation_setting.ValidateErrorResponseReplacementRulesJSON(value)
		return err
	}
	return nil
}

func UpdateOption(key string, value string) error {
	if IsRequestPolicyOption(key) {
		return UpdateRequestPolicyOptions(map[string]string{key: value})
	}
	if IsPasskeyDomainOption(key) {
		_, err := UpdatePasskeyDomainOptions(map[string]string{key: value}, false, "")
		return err
	}
	if IsModelPricingOption(key) {
		return UpdateModelPricingOptions(map[string]string{key: value})
	}
	if key == ratio_setting.GroupModelPricesOptionKey {
		return UpdateOptionsBulk(map[string]string{key: value})
	}
	updatesGroupPricing := key == "GroupRatio" || key == ratio_setting.ModelTieredRatiosOptionKey
	var groupRatios string
	var modelTieredRatios string
	if updatesGroupPricing {
		groupPricingOptionMutex.Lock()
		defer groupPricingOptionMutex.Unlock()
		groupRatios, modelTieredRatios = currentGroupPricingOptionValues()
		if key == "GroupRatio" {
			groupRatios = value
		} else {
			modelTieredRatios = value
		}
		if err := ratio_setting.CheckGroupPricingConfiguration(groupRatios, modelTieredRatios); err != nil {
			return err
		}
	}
	if !updatesGroupPricing {
		if err := validateOptionValue(key, value); err != nil {
			return err
		}
	}
	if err := DB.Transaction(func(tx *gorm.DB) error {
		option := Option{Key: key}
		if err := tx.FirstOrCreate(&option, Option{Key: key}).Error; err != nil {
			return err
		}
		option.Value = value
		return tx.Save(&option).Error
	}); err != nil {
		return err
	}
	if updatesGroupPricing {
		return applyGroupPricingOptions(groupRatios, modelTieredRatios)
	}
	// Update OptionMap
	return updateOptionMap(key, value)
}

// UpdateOptionsBulk persists multiple key/value pairs in a single database
// transaction, then dispatches them through updateOptionMap in one pass. If
// any DB write fails the whole transaction rolls back and no in-memory state
// is touched — safe for callers that must commit a set of related options
// atomically (e.g. payment gateway binding).
func UpdateOptionsBulk(values map[string]string) error {
	return updateOptionsBulk(values, nil)
}

// UpdateOptionsBulkWithUserGroupChange commits the option snapshot and the
// user's new group together. The caller must prepare and validate the option
// values before calling this function.
func UpdateOptionsBulkWithUserGroupChange(values map[string]string, change UserGroupTransition) error {
	if change.UserID <= 0 || change.ExpectedGroup == "" || change.NewGroup == "" || change.ExpectedGroup == change.NewGroup {
		return fmt.Errorf("invalid user group transition")
	}
	return updateOptionsBulk(values, &change)
}

func updateOptionsBulk(values map[string]string, change *UserGroupTransition) error {
	if _, exists := values[DNSPodConfigOptionKey]; exists {
		return errors.New("DNSPod configuration requires its dedicated verified endpoint")
	}
	if len(values) == 0 {
		if change == nil {
			return nil
		}
		return fmt.Errorf("user group transition requires option updates")
	}
	for key := range values {
		if IsPasskeyDomainOption(key) {
			_, err := UpdatePasskeyDomainOptions(values, false, "")
			return err
		}
	}
	groupRatios, hasGroupRatios := values["GroupRatio"]
	modelTieredRatios, hasModelTieredRatios := values[ratio_setting.ModelTieredRatiosOptionKey]
	directPrices, hasDirectPrices := values[ratio_setting.GroupModelPricesOptionKey]
	updatesGroupPricing := hasGroupRatios || hasModelTieredRatios
	if updatesGroupPricing || hasDirectPrices {
		groupPricingOptionMutex.Lock()
		defer groupPricingOptionMutex.Unlock()
		currentGroupRatios, currentModelTieredRatios := currentGroupPricingOptionValues()
		if !hasGroupRatios {
			groupRatios = currentGroupRatios
		}
		if !hasModelTieredRatios {
			modelTieredRatios = currentModelTieredRatios
		}
		if updatesGroupPricing {
			if err := ratio_setting.CheckGroupPricingConfiguration(groupRatios, modelTieredRatios); err != nil {
				return err
			}
		}
		if hasDirectPrices {
			rows, err := ratio_setting.ParseGroupModelPrices(directPrices, groupRatios)
			if err != nil {
				return err
			}
			for _, price := range rows {
				prev := ratio_setting.CaptureGroupModelPrices(price.Model)[price.Group][price.Resolution]
				if !needsPriceTierValidation(price.Tiers, prev.Tiers) {
					continue
				}
				if err := validatePriceConditions(price.Tiers, CustomerPriceSchema(price.Model), price.Resolution); err != nil {
					return err
				}
			}
		}
	}
	for key, value := range values {
		if updatesGroupPricing &&
			(key == "GroupRatio" || key == ratio_setting.ModelTieredRatiosOptionKey) {
			continue
		}
		if err := validateOptionValue(key, value); err != nil {
			return err
		}
	}
	var policySnapshot *RequestPolicySnapshot
	for key := range values {
		if IsRequestPolicyOption(key) {
			requestPolicyOptionMutex.Lock()
			defer requestPolicyOptionMutex.Unlock()
			options := maps.Clone(CurrentRequestPolicy().Options)
			for key, value := range values {
				if IsRequestPolicyOption(key) {
					options[key] = value
				}
			}
			var err error
			policySnapshot, err = BuildRequestPolicy(options)
			if err != nil {
				return err
			}
			break
		}
	}

	err := DB.Transaction(func(tx *gorm.DB) error {
		for k, v := range values {
			option := Option{Key: k}
			if err := tx.FirstOrCreate(&option, Option{Key: k}).Error; err != nil {
				return err
			}
			option.Value = v
			if err := tx.Save(&option).Error; err != nil {
				return err
			}
		}
		if change != nil {
			var user User
			if err := lockForUpdate(tx).First(&user, change.UserID).Error; err != nil {
				return err
			}
			if user.Group != change.ExpectedGroup {
				return ErrUserGroupChanged
			}
			user.Group = change.NewGroup
			if err := user.EditWithTx(tx, false); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if updatesGroupPricing {
		if err := applyGroupPricingOptions(groupRatios, modelTieredRatios); err != nil {
			return err
		}
	}
	for k, v := range values {
		if updatesGroupPricing &&
			(k == "GroupRatio" || k == ratio_setting.ModelTieredRatiosOptionKey) {
			continue
		}
		if err := updateOptionMap(k, v); err != nil {
			return err
		}
	}
	if policySnapshot != nil {
		requestPolicySnapshot.Store(policySnapshot)
	}
	return nil
}

func currentGroupPricingOptionValues() (string, string) {
	common.OptionMapRWMutex.RLock()
	groupRatios, hasGroupRatios := common.OptionMap["GroupRatio"]
	modelTieredRatios, hasModelTieredRatios := common.OptionMap[ratio_setting.ModelTieredRatiosOptionKey]
	common.OptionMapRWMutex.RUnlock()
	if !hasGroupRatios {
		groupRatios = ratio_setting.GroupRatio2JSONString()
	}
	if !hasModelTieredRatios {
		modelTieredRatios = ratio_setting.ModelTieredRatios2JSONString()
	}
	return groupRatios, modelTieredRatios
}

func applyGroupPricingOptions(groupRatios, modelTieredRatios string) error {
	if err := ratio_setting.UpdateGroupPricingConfiguration(groupRatios, modelTieredRatios); err != nil {
		return err
	}
	common.OptionMapRWMutex.Lock()
	common.OptionMap["GroupRatio"] = groupRatios
	common.OptionMap[ratio_setting.ModelTieredRatiosOptionKey] = modelTieredRatios
	common.OptionMapRWMutex.Unlock()
	return nil
}

func updateOptionMap(key string, value string) (err error) {
	if IsParameterPolicyOption(key) {
		return errors.New("Invalid parameters")
	}
	// Replication also reads values written by other nodes. Do not replace a
	// working V1 policy with a document from a different policy format.
	if value != "" && (strings.HasPrefix(key, ModelRequestPolicyOptionPrefix) || strings.HasPrefix(key, UserRequestPolicyOptionPrefix)) {
		common.OptionMapRWMutex.RLock()
		unchanged := common.OptionMap[key] == value
		common.OptionMapRWMutex.RUnlock()
		if unchanged {
			return nil
		}
		if strings.HasPrefix(key, ModelRequestPolicyOptionPrefix) {
			if err := validateOptionValue(key, value); err != nil {
				return err
			}
		} else {
			var records []struct {
				PolicyVersion int `json:"policy_version"`
			}
			if err := common.UnmarshalJsonStr(value, &records); err != nil {
				return err
			}
			for _, record := range records {
				if !isLegacyParameterPolicy(record.PolicyVersion) {
					return errors.New("Invalid parameters")
				}
			}
		}
	}
	if key == DNSPodConfigOptionKey || key == legacyAccessTokenRetireAtKey || IsRetiredPricingOption(key) {
		common.OptionMapRWMutex.Lock()
		delete(common.OptionMap, key)
		common.OptionMapRWMutex.Unlock()
		return nil
	}
	if key == DashboardRateLimitsOptionKey {
		limits, err := parseDashboardRateLimits(value)
		if err != nil {
			return err
		}
		common.OptionMapRWMutex.Lock()
		dashboardRateLimits = limits
		common.OptionMap[key] = value
		common.OptionMapRWMutex.Unlock()
		return nil
	}
	if key == RequestCaptureStorageOptionKey {
		if _, err := ParseRequestCaptureStorageSettings(value); err != nil {
			return err
		}
	}
	if strings.HasPrefix(key, dynamic_routing_setting.OptionPrefix) {
		return fmt.Errorf("dynamic routing settings must be updated atomically")
	}
	if key == retiredThemeOptionKey || key == retiredAssetQuotaOptionKey || key == "GroupModelChannelGroups" {
		common.OptionMapRWMutex.Lock()
		delete(common.OptionMap, key)
		common.OptionMapRWMutex.Unlock()
		return nil
	}
	if key == GroupModelAccessOptionKey {
		if err := applyGroupModelAccess(value); err != nil {
			return err
		}
		common.OptionMapRWMutex.Lock()
		common.OptionMap[key] = value
		common.OptionMapRWMutex.Unlock()
		return nil
	}
	common.OptionMapRWMutex.Lock()
	defer common.OptionMapRWMutex.Unlock()
	if key == ratio_setting.CustomerPricesOptionKey {
		if err := ratio_setting.UpdateCustomerModelPrices(value); err != nil {
			return err
		}
		common.OptionMap[key] = value
		return nil
	}
	if key == ratio_setting.GroupModelPricesOptionKey {
		if err := ratio_setting.UpdateGroupModelPrices(value); err != nil {
			return err
		}
		common.OptionMap[key] = value
		return nil
	}
	if key == ratio_setting.GroupGroupModelRatioOptionKey {
		if err := ratio_setting.UpdateGroupGroupModelRatioByJSONString(value); err != nil {
			return err
		}
		common.OptionMap[key] = value
		return nil
	}
	if key == "error_setting.blocked_response_headers" {
		headers, validateErr := operation_setting.ValidateBlockedResponseHeadersJSON(value)
		if validateErr != nil {
			return validateErr
		}
		if updateErr := operation_setting.UpdateBlockedResponseHeaders(headers); updateErr != nil {
			return updateErr
		}
		normalized, marshalErr := common.Marshal(headers)
		if marshalErr != nil {
			return marshalErr
		}
		common.OptionMap[key] = string(normalized)
		return nil
	}
	if key == "error_setting.response_replacement_rules" {
		rules, validateErr := operation_setting.ValidateErrorResponseReplacementRulesJSON(value)
		if validateErr != nil {
			return validateErr
		}
		if updateErr := operation_setting.UpdateErrorResponseReplacementRules(rules); updateErr != nil {
			return updateErr
		}
		normalized, marshalErr := common.Marshal(rules)
		if marshalErr != nil {
			return marshalErr
		}
		common.OptionMap[key] = string(normalized)
		return nil
	}
	common.OptionMap[key] = value

	// 检查是否是模型配置 - 使用更规范的方式处理
	if handleConfigUpdate(key, value) {
		return nil // 已由配置系统处理
	}

	// 处理传统配置项...
	if strings.HasSuffix(key, "Permission") {
		intValue, _ := strconv.Atoi(value)
		switch key {
		case "FileUploadPermission":
			common.FileUploadPermission = intValue
		case "FileDownloadPermission":
			common.FileDownloadPermission = intValue
		case "ImageUploadPermission":
			common.ImageUploadPermission = intValue
		case "ImageDownloadPermission":
			common.ImageDownloadPermission = intValue
		}
	}
	if strings.HasSuffix(key, "Enabled") || key == "DefaultCollapseSidebar" || key == "DefaultUseAutoGroup" || key == "SMTPForceAuthLogin" || key == "SMTPInsecureSkipVerify" {
		boolValue := value == "true"
		switch key {
		case "PasswordRegisterEnabled":
			common.PasswordRegisterEnabled = boolValue
		case "PasswordLoginEnabled":
			common.PasswordLoginEnabled = boolValue
		case "EmailVerificationEnabled":
			common.EmailVerificationEnabled = boolValue
		case "GitHubOAuthEnabled":
			common.GitHubOAuthEnabled = boolValue
		case "LinuxDOOAuthEnabled":
			common.LinuxDOOAuthEnabled = boolValue
		case "WeChatAuthEnabled":
			common.WeChatAuthEnabled = boolValue
		case "TelegramOAuthEnabled":
			common.TelegramOAuthEnabled = boolValue
		case "TurnstileCheckEnabled":
			common.TurnstileCheckEnabled = boolValue
		case "RegisterEnabled":
			common.RegisterEnabled = boolValue
		case "EmailDomainRestrictionEnabled":
			common.EmailDomainRestrictionEnabled = boolValue
		case "EmailAliasRestrictionEnabled":
			common.EmailAliasRestrictionEnabled = boolValue
		case "AutomaticDisableChannelEnabled":
			common.AutomaticDisableChannelEnabled = boolValue
		case "AutomaticEnableChannelEnabled":
			common.AutomaticEnableChannelEnabled = boolValue
		case "QuotaRemindEnabled":
			common.QuotaRemindEnabled = boolValue
		case "LogConsumeEnabled":
			common.LogConsumeEnabled = boolValue
		case "DisplayInCurrencyEnabled":
			// 兼容旧字段：同步到新配置 general_setting.quota_display_type（运行时生效）
			// true -> USD, false -> TOKENS
			newVal := "USD"
			if !boolValue {
				newVal = "TOKENS"
			}
			if cfg := config.GlobalConfig.Get("general_setting"); cfg != nil {
				_ = config.UpdateConfigFromMap(cfg, map[string]string{"quota_display_type": newVal})
			}
		case "DisplayTokenStatEnabled":
			common.DisplayTokenStatEnabled = boolValue
		case "DrawingEnabled":
			common.DrawingEnabled = boolValue
		case "TaskEnabled":
			common.TaskEnabled = boolValue
		case "TaskPluginEnabled":
			constant.TaskPluginEnabled = boolValue
			jsplugin.DefaultRegistry.SetEnabled(boolValue)
		case "DataExportEnabled":
			common.DataExportEnabled = boolValue
		case "DefaultCollapseSidebar":
			common.DefaultCollapseSidebar = boolValue
		case "MjNotifyEnabled":
			setting.MjNotifyEnabled = boolValue
		case "MjAccountFilterEnabled":
			setting.MjAccountFilterEnabled = boolValue
		case "MjModeClearEnabled":
			setting.MjModeClearEnabled = boolValue
		case "MjForwardUrlEnabled":
			setting.MjForwardUrlEnabled = boolValue
		case "MjActionCheckSuccessEnabled":
			setting.MjActionCheckSuccessEnabled = boolValue
		case "CheckSensitiveEnabled":
			setting.CheckSensitiveEnabled = boolValue
		case "DemoSiteEnabled":
			operation_setting.DemoSiteEnabled = boolValue
		case "SelfUseModeEnabled":
			operation_setting.SelfUseModeEnabled = boolValue
		case "CheckSensitiveOnPromptEnabled":
			setting.CheckSensitiveOnPromptEnabled = boolValue
		case "ModelRequestRateLimitEnabled":
			setting.ModelRequestRateLimitEnabled = boolValue
		case "StopOnSensitiveEnabled":
			setting.StopOnSensitiveEnabled = boolValue
		case "SMTPSSLEnabled":
			common.SMTPSSLEnabled = boolValue
		case "SMTPStartTLSEnabled":
			common.SMTPStartTLSEnabled = boolValue
		case "SMTPInsecureSkipVerify":
			common.SMTPInsecureSkipVerify = boolValue
		case "SMTPForceAuthLogin":
			common.SMTPForceAuthLogin = boolValue
		case "WorkerAllowHttpImageRequestEnabled":
			system_setting.WorkerAllowHttpImageRequestEnabled = boolValue
		case "DefaultUseAutoGroup":
			setting.DefaultUseAutoGroup = boolValue
		case "ExposeRatioEnabled":
			ratio_setting.SetExposeRatioEnabled(boolValue)
		}
	}
	if key == setting.TaskPluginDisabledFactoryKeysKey {
		jsplugin.DefaultRegistry.SetDisabledFactoryKeys(setting.ParseTaskPluginDisabledFactoryKeys(value))
	}
	switch key {
	case "EmailDomainWhitelist":
		common.EmailDomainWhitelist = strings.Split(value, ",")
	case "SMTPServer":
		common.SMTPServer = value
	case "SMTPPort":
		intValue, _ := strconv.Atoi(value)
		common.SMTPPort = intValue
	case "SMTPAccount":
		common.SMTPAccount = value
	case "SMTPFrom":
		common.SMTPFrom = value
	case "SMTPToken":
		common.SMTPToken = value
	case "ServerAddress":
		system_setting.ServerAddress = value
	case "TaskPublicAddress":
		system_setting.TaskPublicAddress = value
	case "WorkerUrl":
		system_setting.WorkerUrl = value
	case "WorkerValidKey":
		system_setting.WorkerValidKey = value
	case "PayAddress":
		operation_setting.PayAddress = value
	case "Chats":
		err = setting.UpdateChatsByJsonString(value)
	case "AutoGroups":
		err = setting.UpdateAutoGroupsByJsonString(value)
	case "MaxTokenAutoGroups":
		err = setting.UpdateMaxTokenAutoGroups(value)
	case "CustomCallbackAddress":
		operation_setting.CustomCallbackAddress = value
	case "EpayId":
		operation_setting.EpayId = value
	case "EpayKey":
		operation_setting.EpayKey = value
	case "WechatPayAppID":
		setting.WechatPayAppID = value
	case "WechatPayMchID":
		setting.WechatPayMchID = value
	case "WechatPayMerchantSerialNumber":
		setting.WechatPayMerchantSerialNumber = value
	case "WechatPayAPIv3Key":
		setting.WechatPayAPIv3Key = value
	case "WechatPayMerchantPrivateKey":
		setting.WechatPayMerchantPrivateKey = value
	case "WechatPayPublicKeyID":
		setting.WechatPayPublicKeyID = value
	case "WechatPayPublicKey":
		setting.WechatPayPublicKey = value
	case "Price":
		operation_setting.Price, _ = strconv.ParseFloat(value, 64)
	case "USDExchangeRate":
		operation_setting.USDExchangeRate, _ = strconv.ParseFloat(value, 64)
	case "MinTopUp":
		operation_setting.MinTopUp, _ = strconv.Atoi(value)
	case "StripeApiSecret":
		setting.StripeApiSecret = value
	case "StripeWebhookSecret":
		setting.StripeWebhookSecret = value
	case "StripePriceId":
		setting.StripePriceId = value
	case "StripeUnitPrice":
		setting.StripeUnitPrice, _ = strconv.ParseFloat(value, 64)
	case "StripeMinTopUp":
		setting.StripeMinTopUp, _ = strconv.Atoi(value)
	case "StripePromotionCodesEnabled":
		setting.StripePromotionCodesEnabled = value == "true"
	case "CreemApiKey":
		setting.CreemApiKey = value
	case "CreemProducts":
		setting.CreemProducts = value
	case "CreemTestMode":
		setting.CreemTestMode = value == "true"
	case "CreemWebhookSecret":
		setting.CreemWebhookSecret = value
	case "WaffoEnabled":
		setting.WaffoEnabled = value == "true"
	case "WaffoApiKey":
		setting.WaffoApiKey = value
	case "WaffoPrivateKey":
		setting.WaffoPrivateKey = value
	case "WaffoPublicCert":
		setting.WaffoPublicCert = value
	case "WaffoSandboxPublicCert":
		setting.WaffoSandboxPublicCert = value
	case "WaffoSandboxApiKey":
		setting.WaffoSandboxApiKey = value
	case "WaffoSandboxPrivateKey":
		setting.WaffoSandboxPrivateKey = value
	case "WaffoSandbox":
		setting.WaffoSandbox = value == "true"
	case "WaffoMerchantId":
		setting.WaffoMerchantId = value
	case "WaffoNotifyUrl":
		setting.WaffoNotifyUrl = value
	case "WaffoReturnUrl":
		setting.WaffoReturnUrl = value
	case "WaffoSubscriptionReturnUrl":
		setting.WaffoSubscriptionReturnUrl = value
	case "WaffoCurrency":
		setting.WaffoCurrency = value
	case "WaffoUnitPrice":
		setting.WaffoUnitPrice, _ = strconv.ParseFloat(value, 64)
	case "WaffoMinTopUp":
		setting.WaffoMinTopUp, _ = strconv.Atoi(value)
	case "WaffoPancakeMerchantID":
		setting.WaffoPancakeMerchantID = value
	case "WaffoPancakePrivateKey":
		setting.WaffoPancakePrivateKey = value
	case "WaffoPancakeReturnURL":
		setting.WaffoPancakeReturnURL = value
	case "WaffoPancakeStoreID":
		setting.WaffoPancakeStoreID = value
	case "WaffoPancakeProductID":
		setting.WaffoPancakeProductID = value
	case "WaffoPancakeUnitPrice":
		setting.WaffoPancakeUnitPrice, _ = strconv.ParseFloat(value, 64)
	case "WaffoPancakeMinTopUp":
		setting.WaffoPancakeMinTopUp, _ = strconv.Atoi(value)
	case "TopupGroupRatio":
		err = common.UpdateTopupGroupRatioByJSONString(value)
	case "GitHubClientId":
		common.GitHubClientId = value
	case "GitHubClientSecret":
		common.GitHubClientSecret = value
	case "LinuxDOClientId":
		common.LinuxDOClientId = value
	case "LinuxDOClientSecret":
		common.LinuxDOClientSecret = value
	case "LinuxDOMinimumTrustLevel":
		common.LinuxDOMinimumTrustLevel, _ = strconv.Atoi(value)
	case "Footer":
		common.Footer = value
	case "SystemName":
		common.SystemName = value
	case "Logo":
		common.Logo = value
	case "WeChatServerAddress":
		common.WeChatServerAddress = value
	case "WeChatServerToken":
		common.WeChatServerToken = value
	case "WeChatAccountQRCodeImageURL":
		common.WeChatAccountQRCodeImageURL = value
	case "TelegramBotToken":
		common.TelegramBotToken = value
	case "TelegramBotName":
		common.TelegramBotName = value
	case "TurnstileSiteKey":
		common.TurnstileSiteKey = value
	case "TurnstileSecretKey":
		common.TurnstileSecretKey = value
	case "QuotaForNewUser":
		common.QuotaForNewUser, _ = strconv.Atoi(value)
	case "QuotaForInviter":
		common.QuotaForInviter, _ = strconv.Atoi(value)
	case "QuotaForInvitee":
		common.QuotaForInvitee, _ = strconv.Atoi(value)
	case "QuotaRemindThreshold":
		common.QuotaRemindThreshold, _ = strconv.Atoi(value)
	case "PreConsumedQuota":
		common.PreConsumedQuota, _ = strconv.Atoi(value)
	case "ModelRequestRateLimitCount":
		setting.ModelRequestRateLimitCount, _ = strconv.Atoi(value)
	case "ModelRequestRateLimitDurationMinutes":
		setting.ModelRequestRateLimitDurationMinutes, _ = strconv.Atoi(value)
	case "ModelRequestRateLimitSuccessCount":
		setting.ModelRequestRateLimitSuccessCount, _ = strconv.Atoi(value)
	case "ModelRequestRateLimitTPM":
		setting.ModelRequestRateLimitTPM, _ = strconv.Atoi(value)
	case "ModelRequestRateLimitGroup":
		err = setting.UpdateModelRequestRateLimitGroupByJSONString(value)
	case "RetryTimes":
		common.RetryTimes, _ = strconv.Atoi(value)
	case "DataExportInterval":
		common.DataExportInterval, _ = strconv.Atoi(value)
	case "DataExportDefaultTime":
		common.DataExportDefaultTime = value
	case "ModelRatio":
		err = ratio_setting.UpdateModelRatioByJSONString(value)
	case "GroupRatio":
		err = ratio_setting.UpdateGroupRatioByJSONString(value)
	case "GroupGroupRatio":
		err = ratio_setting.UpdateGroupGroupRatioByJSONString(value)
	case "UserUsableGroups":
		err = setting.UpdateUserUsableGroupsByJSONString(value)
	case "CompletionRatio":
		err = ratio_setting.UpdateCompletionRatioByJSONString(value)
	case "ModelPrice":
		err = ratio_setting.UpdateModelPriceByJSONString(value)
	case "CacheRatio":
		err = ratio_setting.UpdateCacheRatioByJSONString(value)
	case "CreateCacheRatio":
		err = ratio_setting.UpdateCreateCacheRatioByJSONString(value)
	case "ImageRatio":
		err = ratio_setting.UpdateImageRatioByJSONString(value)
	case "AudioRatio":
		err = ratio_setting.UpdateAudioRatioByJSONString(value)
	case "AudioCompletionRatio":
		err = ratio_setting.UpdateAudioCompletionRatioByJSONString(value)
	case "TopUpLink":
		common.TopUpLink = value
	//case "ChatLink":
	//	common.ChatLink = value
	//case "ChatLink2":
	//	common.ChatLink2 = value
	case "ChannelDisableThreshold":
		common.ChannelDisableThreshold, _ = strconv.ParseFloat(value, 64)
	case "QuotaPerUnit":
		common.QuotaPerUnit, _ = strconv.ParseFloat(value, 64)
	case "SensitiveWords":
		setting.SensitiveWordsFromString(value)
	case "AutomaticDisableKeywords":
		operation_setting.AutomaticDisableKeywordsFromString(value)
	case "AutomaticDisableStatusCodes":
		err = operation_setting.AutomaticDisableStatusCodesFromString(value)
	case "AutomaticRetryStatusCodes":
		err = operation_setting.AutomaticRetryStatusCodesFromString(value)
	case "StreamCacheQueueLength":
		setting.StreamCacheQueueLength, _ = strconv.Atoi(value)
	case "PayMethods":
		err = operation_setting.UpdatePayMethodsByJsonString(value)
	case "WaffoPayMethods":
		// WaffoPayMethods is read directly from OptionMap via setting.GetWaffoPayMethods().
		// The value is already stored in OptionMap at the top of this function (line: common.OptionMap[key] = value).
		// No additional in-memory variable to update.
	}
	return err
}

// handleConfigUpdate 处理分层配置更新，返回是否已处理
func handleConfigUpdate(key, value string) bool {
	if key == operation_setting.ToolPriceOptionKey {
		operation_setting.LoadToolPricesFromJSONString(value)
		return true
	}

	parts := strings.SplitN(key, ".", 2)
	if len(parts) != 2 {
		return false // 不是分层配置
	}

	configName := parts[0]
	configKey := parts[1]
	// 获取配置对象
	cfg := config.GlobalConfig.Get(configName)
	if cfg == nil {
		return false // 未注册的配置
	}

	// 更新配置
	configMap := map[string]string{
		configKey: value,
	}
	config.UpdateConfigFromMap(cfg, configMap)

	// 特定配置的后处理
	if configName == "performance_setting" {
		performance_setting.UpdateAndSync()
	} else if configName == "billing_setting" {
		InvalidatePricingCache()
		ratio_setting.InvalidateExposedDataCache()
	}

	return true // 已处理
}
