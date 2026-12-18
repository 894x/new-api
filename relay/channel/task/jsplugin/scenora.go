package jsplugin

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"maps"
	"math"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

type scenoraOrder struct {
	base       string
	credential [sha256.Size]byte
	parameters map[string]any
	confirmed  map[string]any
}

// Scenora requires a non-billable POST for the exact mapped generation payload.
// Keep the destination and method host-owned. JS fetch remains read-only.
func (a *TaskAdaptor) prepareScenoraQuote(c *gin.Context, info *relaycommon.RelayInfo, descriptor *requestDescriptor) *dto.TaskError {
	base := strings.TrimSuffix(strings.TrimRight(info.ChannelBaseUrl, "/"), "/v1")
	body, ok := descriptor.Body.(map[string]any)
	if !ok || descriptor.URL != base+"/v1/videos/generations" || descriptor.Method != http.MethodPost || descriptor.BodyType == "multipart" {
		return service.TaskErrorWrapperLocal(errors.New("invalid Scenora generation request"), "plugin_request_invalid", http.StatusBadRequest)
	}
	if enabled := info.ChannelOtherSettings.SeedanceBase64VideoToURL; len(a.files) > 0 && enabled != nil && !*enabled {
		return service.TaskErrorWrapperLocal(errors.New("reference image hosting is disabled"), "invalid_request", http.StatusBadRequest)
	}
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, base+"/v1/videos/quote", nil)
	if err != nil || pluginruntime.ValidateRequestURL(req.URL.String(), info.ChannelBaseUrl, nil) != nil {
		return service.TaskErrorWrapperLocal(errors.New("invalid Scenora quote URL"), "plugin_request_invalid", http.StatusBadRequest)
	}
	req.Header.Set("Authorization", descriptor.Headers["Authorization"])
	req.Header.Set("Content-Type", "application/json")
	if err := channel.ApplyHeaderOverride(info, c, req); err != nil {
		return service.TaskErrorWrapperLocal(err, "plugin_request_invalid", http.StatusBadRequest)
	}
	// A transport retry can arrive after the vendor has already frozen the
	// credits. Replay the original order, including hosted URLs and revision,
	// only within this request and for the same account and parameters.
	credential := sha256.Sum256([]byte(req.Header.Get("Authorization")))
	previous, _ := c.Get("scenora_order")
	if order, ok := previous.(scenoraOrder); ok && order.base == base && order.credential == credential && reflect.DeepEqual(order.parameters, body) {
		descriptor.Body = order.confirmed
		descriptor.BodyText = nil
		return nil
	}
	order := scenoraOrder{base: base, credential: credential, parameters: body}
	body = maps.Clone(body)
	if len(a.files) > 0 {
		images, err := inlineJSONFilePlaceholders(c, body["reference_images"])
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
		refs, ok := images.([]any)
		if !ok {
			return service.TaskErrorWrapperLocal(errors.New("missing Scenora reference images"), "invalid_request", http.StatusBadRequest)
		}
		for i, ref := range refs {
			image, _ := ref.(string)
			if strings.HasPrefix(image, "data:") {
				image, err = service.StoreSeedanceBase64Image(c.Request.Context(), image)
				if err != nil {
					return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
				}
				refs[i] = image
			}
			if !strings.HasPrefix(strings.ToLower(image), "https://") {
				return service.TaskErrorWrapperLocal(errors.New("Scenora requires a public HTTPS media address"), "invalid_request", http.StatusBadRequest)
			}
		}
		body["reference_images"] = refs
	}
	delete(body, "expected_price_units")
	delete(body, "expected_pricing_revision")
	payload, err := common.Marshal(body)
	if err != nil || len(payload) > pluginruntime.MaxFetchBodyBytes {
		return service.TaskErrorWrapperLocal(errors.New("invalid or oversized Scenora quote request"), "plugin_request_invalid", http.StatusBadRequest)
	}
	req.Body = io.NopCloser(bytes.NewReader(payload))
	req.ContentLength = int64(len(payload))
	if taskErr := a.confirmScenoraPrice(c, info, req, body); taskErr != nil {
		return taskErr
	}
	order.confirmed = body
	c.Set("scenora_order", order)
	descriptor.Body = body
	descriptor.BodyText = nil
	return nil
}

func (a *TaskAdaptor) confirmScenoraPrice(c *gin.Context, info *relaycommon.RelayInfo, req *http.Request, body map[string]any) *dto.TaskError {
	client, err := service.GetHttpClientWithProxySettings(info.ChannelSetting.Proxy, a.channelSetting())
	if err != nil {
		return service.TaskErrorWrapperLocal(errors.New("could not initialize Scenora quote client"), "quote_failed", http.StatusBadGateway)
	}
	noRedirects := *client
	if noRedirects.Timeout == 0 || noRedirects.Timeout > 15*time.Second {
		noRedirects.Timeout = 15 * time.Second
	}
	noRedirects.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := noRedirects.Do(req)
	if err != nil {
		return service.TaskErrorWrapper(errors.New("Scenora quote request failed"), "quote_failed", http.StatusBadGateway)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, pluginruntime.MaxFetchBodyBytes+1))
	var quote struct {
		PriceUnits int64  `json:"price_units"`
		Revision   string `json:"pricing_revision"`
		UnitScale  *int   `json:"unit_scale"`
		Sufficient *bool  `json:"sufficient"`
		Error      struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err != nil || len(data) > pluginruntime.MaxFetchBodyBytes || common.Unmarshal(data, &quote) != nil {
		return service.TaskErrorWrapper(errors.New("invalid Scenora quote response"), "quote_failed", http.StatusBadGateway)
	}
	if resp.StatusCode >= 400 && resp.StatusCode <= 599 {
		message := strings.TrimSpace(quote.Error.Message)
		if message == "" {
			message = "Scenora quote request failed"
		}
		return service.TaskErrorWrapper(errors.New(message), "quote_failed", resp.StatusCode, common.UpstreamAddresses(c)...)
	}
	if resp.StatusCode != http.StatusOK || quote.PriceUnits <= 0 || quote.PriceUnits > math.MaxInt32 ||
		strings.TrimSpace(quote.Revision) == "" || (quote.UnitScale != nil && *quote.UnitScale != 100) {
		return service.TaskErrorWrapper(errors.New("invalid Scenora quote"), "quote_failed", http.StatusBadGateway)
	}
	if quote.Sufficient != nil && !*quote.Sufficient {
		return service.TaskErrorWrapper(errors.New("insufficient Scenora credits"), "quote_failed", http.StatusPaymentRequired)
	}
	body["expected_price_units"] = quote.PriceUnits
	body["expected_pricing_revision"] = quote.Revision
	return nil
}
