package middleware

import (
	"errors"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const parameterPolicyEndpointKey = "parameter_policy_endpoint"
const parameterReleaseKey = "parameter_policy_release"

// Pin absence too. A publish between the endpoint probe and Distribute cannot
// turn a request which already passed V1 routing into a V2 request.
func requestParameterRelease(c *gin.Context, name string) *model.ParameterPolicyRelease {
	if value, exists := c.Get(parameterReleaseKey); exists {
		release, _ := value.(*model.ParameterPolicyRelease)
		return release
	}
	release := model.GetParameterPolicyRelease(name, common.GetContextKeyInt(c, constant.ContextKeyUserId))
	c.Set(parameterReleaseKey, release)
	return release
}

// Reuse the protocol validators both before public rewrites and on a private
// copy of the normalized request. An override may not hide malformed input.
func ValidatePolicyRequest(c *gin.Context) error {
	path := c.Request.URL.Path
	fields, _ := common.GetContextKeyType[[]byte](c, constant.ContextKeySelectionRequestBody)
	plugin, _ := common.GetContextKeyType[jsplugin.PinnedPlugin](c, jsplugin.ContextKeyPinnedPlugin)
	endpoint, _ := common.GetContextKeyType[jsplugin.PinnedEndpoint](c, parameterPolicyEndpointKey)
	native := common.GetContextKeyString(c, constant.ContextKeyTaskResponseFormat) != ""
	task := plugin.Plugin != nil || endpoint.Plugin != nil || native
	autoDuration := plugin.Plugin != nil && plugin.Plugin.Meta.AcceptsAutoDuration()
	if native && plugin.Plugin == nil {
		if generation := jsplugin.DefaultRegistry.Generation(); generation != nil {
			if owner, found := generation.GetByModel(gjson.GetBytes(fields, "model").String()); found {
				autoDuration = owner.Meta.AcceptsAutoDuration()
			}
		}
	}
	for _, candidate := range endpoint.Candidates {
		if candidate.Plugin != nil && candidate.Plugin.Meta.AcceptsAutoDuration() {
			autoDuration = true
			break
		}
	}
	// Chat media slots contain only checked JSON strings. The structural
	// validators below still see every key, type and quantity.
	if !task {
		fields = relaycommon.ChatMediaFor(c).ValidationJSON(fields)
	}
	if err := validatePolicyQuantities(gjson.ParseBytes(fields), true, task, autoDuration); err != nil {
		return err
	}
	var format types.RelayFormat
	switch relayconstant.Path2RelayMode(path) {
	case relayconstant.RelayModeChatCompletions, relayconstant.RelayModeCompletions, relayconstant.RelayModeModerations:
		format = types.RelayFormatOpenAI
	case relayconstant.RelayModeGemini:
		format = types.RelayFormatGemini
	case relayconstant.RelayModeResponses:
		format = types.RelayFormatOpenAIResponses
	case relayconstant.RelayModeResponsesCompact:
		format = types.RelayFormatOpenAIResponsesCompaction
	case relayconstant.RelayModeImagesGenerations, relayconstant.RelayModeImagesEdits, relayconstant.RelayModeEdits:
		format = types.RelayFormatOpenAIImage
	case relayconstant.RelayModeAudioSpeech, relayconstant.RelayModeAudioTranscription, relayconstant.RelayModeAudioTranslation:
		format = types.RelayFormatOpenAIAudio
	case relayconstant.RelayModeEmbeddings:
		format = types.RelayFormatEmbedding
		if strings.HasPrefix(path, "/v1/engines/") {
			format = types.RelayFormatGemini
		}
	case relayconstant.RelayModeRerank:
		format = types.RelayFormatRerank
	case relayconstant.RelayModeAlphaSearch:
		format = types.RelayFormatOpenAIAlphaSearch
	case relayconstant.RelayModeToolsSearch, relayconstant.RelayModeToolsFetch:
		format = types.RelayFormatDeepSeekTools
	default:
		if path != "/v1/messages" {
			return nil
		}
		format = types.RelayFormatClaude
	}
	request, err := helper.GetAndValidateRequest(c, format)
	if err != nil {
		return errors.New("invalid request before channel selection")
	}
	if err := relayparam.ValidatePolicyRequestJSON(fields, request); err != nil {
		return err
	}
	if setting.ShouldCheckPromptSensitive() && request != nil {
		if meta := request.GetTokenCountMeta(); meta != nil {
			if blocked, _ := service.CheckSensitiveText(meta.CombineText); blocked {
				return errors.New("request rejected by content policy")
			}
		}
	}
	return nil
}

// Check passthrough and nested multiplier fields in addition to the typed DTO.
// Do not interpret arbitrary tool schemas or text inside messages as options.
func validatePolicyQuantities(object gjson.Result, top, task, autoDuration bool) error {
	var err error
	object.ForEach(func(key, value gjson.Result) bool {
		name := strings.ReplaceAll(strings.ReplaceAll(strings.ToLower(key.String()), "_", ""), "-", "")
		if value.Type == gjson.Null {
			return true
		}
		switch name {
		case "duration", "durationseconds", "seconds", "second":
			seconds, parseErr := strconv.ParseFloat(strings.TrimSpace(value.String()), 64)
			if parseErr != nil || !(seconds >= 0 && seconds <= relaycommon.MaxTaskDurationSeconds || seconds == -1 && autoDuration) {
				err = errors.New("request duration is outside the supported range")
			}
		case "n", "batchsize", "batchcount", "numimages", "imagecount", "samplecount", "count", "maxtokens", "maxcompletiontokens", "maxoutputtokens", "maxtokenstosample", "mintokens":
			if name == "count" && !task {
				return true
			}
			number, parseErr := strconv.ParseUint(value.String(), 10, 32)
			n := uint(number)
			invalid := parseErr != nil
			switch {
			case strings.HasPrefix(name, "max") || name == "mintokens":
				invalid = invalid || helper.ExceedsMaxTokensLimit(&n)
			default:
				invalid = invalid || n > dto.MaxImageN
			}
			if invalid {
				err = errors.New("request quantity is outside the supported range")
			}
		default:
			options := name == "metadata" || name == "parameters" || name == "generationconfig" || name == "inferenceconfig"
			if options && value.Type == gjson.String && gjson.Valid(value.String()) {
				value = gjson.Parse(value.String())
			}
			if (task || !top || options) && (value.IsObject() || value.IsArray()) {
				err = validatePolicyQuantities(value, false, task, autoDuration)
			}
		}
		return err == nil
	})
	return err
}
