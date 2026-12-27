package service

import (
	"errors"
	"maps"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const videoRequestKey = "video_routing_request"

// NativeTaskEnvelope exposes routing and billing inputs while keeping the
// complete provider payload for the native decoder. Rebuild it from the
// normalized fields on a V2 rewrite so the two representations never diverge.
func NativeTaskEnvelope(native map[string]any, format string) ([]byte, error) {
	name, _ := native["model"].(string)
	envelope := map[string]any{"model": name, "metadata": native}
	prompt := ""
	if format == constant.TaskResponseFormatAliVideo {
		input, _ := native["input"].(map[string]any)
		prompt, _ = input["prompt"].(string)
		params, _ := native["parameters"].(map[string]any)
		if duration, ok := params["duration"]; ok {
			envelope["duration"] = duration
		}
		if size, ok := params["resolution"].(string); ok {
			envelope["size"] = size
		}
	} else {
		content, _ := native["content"].([]any)
		for _, part := range content {
			item, _ := part.(map[string]any)
			if item["type"] == "text" {
				prompt, _ = item["text"].(string)
				if prompt != "" {
					break
				}
			}
		}
		if duration, ok := native["duration"]; ok {
			envelope["duration"] = duration
		}
	}
	envelope["prompt"] = prompt
	return common.Marshal(envelope)
}

var ErrConflictingVideoResolution = errors.New("conflicting video resolution parameters")

// The original selection data survives provider-specific decoders and retries.
type videoRequest struct {
	resolution   string
	requested    string
	seconds      float64
	autoDuration bool // Preserve the public auto-duration flag for pricing only.
	routes       map[videoRouteKey]*VideoRoute
}

type videoRouteKey struct {
	group string
	name  string
	user  int
}

func videoRequestFor(c *gin.Context) *videoRequest {
	if c == nil {
		return nil
	}
	value, _ := c.Get(videoRequestKey)
	request, _ := value.(*videoRequest)
	return request
}

// Explicit dimensions have protocol-dependent tier semantics. Avoid guessing
// from the short side of an arbitrary frame (especially square Wan outputs).
func NormalizeVideoResolution(name, value string) string {
	raw := strings.ToLower(strings.TrimSpace(value))
	name = strings.ToLower(name)
	// These models convert the requested tier before sending it upstream.
	// Keep the original value for the audit snapshot.
	modernHailuo := name == "minimax-hailuo-02" || name == "minimax-hailuo-2.3" || name == "minimax-hailuo-2.3-fast"
	if modernHailuo && (raw == "720p" || raw == "720") {
		return "768p"
	}
	if model.ValidVideoResolution(raw + "p") {
		raw += "p"
	}
	if raw != "unspecified" && model.ValidVideoResolution(raw) {
		if name == "viduq1" {
			return "1080p"
		}
		return raw
	}
	switch raw {
	case "2160p", "2160":
		return "4k"
	case "4320p", "4320":
		return "8k"
	}
	raw = strings.ReplaceAll(strings.ReplaceAll(raw, "*", "x"), "×", "x")
	w, h, ok := strings.Cut(raw, "x")
	if !ok {
		return ""
	}
	width, err := strconv.Atoi(strings.TrimSpace(w))
	if err != nil {
		return ""
	}
	height, err := strconv.Atoi(strings.TrimSpace(h))
	if err != nil || min(width, height) <= 0 || max(width, height) > 16384 {
		return ""
	}
	if width < height {
		width, height = height, width
	}
	if modernHailuo {
		switch height {
		case 512:
			return "512p"
		case 720, 768:
			return "768p"
		case 1080:
			return "1080p"
		}
	}
	if scenoraDefaultResolution(name) != "" {
		switch height {
		case 1440:
			return "2k"
		case 2160:
			return "4k"
		case 480, 720, 1080:
			return strconv.Itoa(height) + "p"
		}
		return ""
	}
	if strings.HasPrefix(name, "vidu") {
		switch {
		case name == "viduq1" || width >= 1920:
			return "1080p"
		case width >= 1280:
			return "720p"
		case width >= 960:
			return "540p"
		default:
			return "360p"
		}
	}
	if strings.Contains(name, "seedance") || strings.HasPrefix(name, "veo-") {
		switch {
		case width >= 3840:
			return "4k"
		case width >= 1920:
			return "1080p"
		case width >= 1280 || strings.HasPrefix(name, "veo-"):
			return "720p"
		default:
			return "480p"
		}
	}
	dims := strconv.Itoa(width) + "x" + strconv.Itoa(height)
	if strings.HasPrefix(name, "wan") {
		switch dims {
		case "624x624":
			return "480p"
		case "960x960", "1088x832", "1104x832":
			return "720p"
		case "1440x1440", "1632x1248", "1648x1248":
			return "1080p"
		}
	}
	switch dims {
	case "640x360":
		return "360p"
	case "832x480", "848x480", "854x480", "864x480", "640x480":
		return "480p"
	case "960x540":
		return "540p"
	case "1024x576":
		return "576p"
	case "1280x720":
		return "720p"
	case "1366x768":
		return "768p"
	case "1600x900":
		return "900p"
	case "1792x1024":
		return "1024p"
	case "1920x1080":
		return "1080p"
	case "2560x1440":
		return "1440p"
	case "3840x2160", "4096x2160":
		return "4k"
	case "7680x4320":
		return "8k"
	}
	return ""
}

// Scenora's direct SKUs have a fixed tier. Grouped names use the first
// supported tier, and 1440px on the short edge is called 2K.
func scenoraDefaultResolution(name string) string {
	base := name
	var suffix string
	if i := strings.LastIndexByte(name, '-'); i > 0 {
		switch name[i+1:] {
		case "480p", "720p", "1080p", "2k", "4k", "2160p":
			base, suffix = name[:i], name[i+1:]
		}
	}
	var tier string
	switch base {
	case "seedance-2.0", "seedance-2.0-fast":
		if suffix != "720p" {
			return ""
		}
		return suffix
	case "happywan", "happywan-a", "happywan-prime", "pixverse-v7", "seedance-2.5-fast", "seedance-2.5-max":
		tier = "720p"
	case "happywan-40s":
		tier = "480p"
	case "kling-4.5", "seedance-2.6", "seedance-2.6-flash":
		tier = "1080p"
	default:
		return ""
	}
	if suffix == "2160p" {
		return "4k"
	}
	if suffix != "" {
		return suffix
	}
	return tier
}

func defaultVideoResolution(name string) string {
	name = strings.ToLower(name)
	if tier := scenoraDefaultResolution(name); tier != "" {
		return tier
	}
	switch name {
	case "minimax-h3", "minimax-hailuo-02", "minimax-hailuo-2.3", "minimax-hailuo-2.3-fast":
		return "768p"
	case "t2v-01-director", "t2v-01", "i2v-01-director", "i2v-01-live", "i2v-01", "s2v-01", "viduq2",
		"veo-3.0-generate-001", "veo-3.0-fast-generate-001", "veo-3.1-generate-preview", "veo-3.1-fast-generate-preview":
		return "720p"
	case "vidu2.0", "yt-video-fx":
		return "360p"
	case "viduq1", "vidu1.5", "yt-video-humanactor":
		return "1080p"
	case "yt-video-2.0":
		return "480p"
	case "inmind/video/seedance-2-5-qcfl", "sora-2", "sora-2-pro", "wan2.2-i2v-flash", "wan2.2-kf2v-flash", "wanx2.1-t2v-plus", "wanx2.1-t2v-turbo", "wanx2.1-i2v-plus", "wanx2.1-i2v-turbo":
		return "720p"
	case "wan2.2-s2v":
		return "480p"
	case "wan3.0-video", "wan3.0-video-prime", "wan2.7-t2v", "wan2.7-i2v", "wan2.6-t2v", "wan2.6-t2v-us", "wan2.6-i2v", "wan2.6-i2v-us", "wan2.6-i2v-flash", "wan2.5-t2v-preview", "wan2.5-i2v-preview", "wan2.2-t2v-plus", "wan2.2-i2v-plus":
		return "1080p"
	}
	// A conservative reservation tier is not a provider's output default.
	return "unspecified"
}

func (r *videoRequest) read(name string, body []byte) error {
	var invalid error
	var sawUnknown bool
	objects := []gjson.Result{gjson.ParseBytes(body)}
	width, height := objects[0].Get("width"), objects[0].Get("height")
	if width.Exists() && height.Exists() {
		raw := width.String() + "x" + height.String()
		if len(raw) <= 24 {
			if tier := NormalizeVideoResolution(name, raw); tier != "" {
				r.resolution, r.requested = tier, raw
			}
		}
	}
	for i := 0; i < len(objects) && invalid == nil; i++ {
		objects[i].ForEach(func(k, v gjson.Result) bool {
			key := k.String()
			switch key {
			case "metadata", "parameters", "payload", "video_config", "videoConfig":
				if i != 0 && key != "parameters" {
					break
				}
				if v.Type == gjson.String && gjson.Valid(v.String()) {
					v = gjson.Parse(v.String())
				}
				if v.IsObject() {
					if len(objects) >= 12 {
						invalid = ErrConflictingVideoResolution
						return false
					}
					objects = append(objects, v)
				}
			case "resolution", "size", "video_resolution", "videoResolution":
				if v.Type == gjson.Null || v.String() == "" {
					break
				}
				if v.Type != gjson.String && v.Type != gjson.Number {
					invalid = ErrConflictingVideoResolution
					return false
				}
				raw := strings.TrimSpace(v.String())
				// Several native video protocols use size for the aspect ratio.
				if key == "size" && (strings.Contains(raw, ":") || strings.EqualFold(raw, "auto")) {
					break
				}
				tier := NormalizeVideoResolution(name, raw)
				if tier == "" {
					sawUnknown = true
					break
				}
				if r.resolution != "" && tier != r.resolution {
					invalid = ErrConflictingVideoResolution
					return false
				}
				r.resolution = tier
				// Never persist opaque strings supplied by clients in routing logs.
				if r.requested == "" && len(raw) <= 24 {
					r.requested = raw
				}
			case "auto_duration":
				r.autoDuration = r.autoDuration || v.Type == gjson.True
			case "duration", "seconds", "duration_seconds", "durationSeconds":
				if v.Type != gjson.Number && v.Type != gjson.String {
					break
				}
				seconds, err := strconv.ParseFloat(v.String(), 64)
				if err != nil || !(seconds > 0 && seconds <= relaycommon.MaxTaskDurationSeconds) || r.seconds != 0 && r.seconds != seconds {
					r.seconds = -1
					break
				}
				r.seconds = seconds
			}
			return true
		})
	}
	if sawUnknown && r.resolution != "" {
		return ErrConflictingVideoResolution
	}
	if sawUnknown {
		r.resolution = "unspecified"
	}
	return invalid
}

func PrepareVideoRouting(c *gin.Context, name string, body []byte) error {
	if name == "" || videoRequestFor(c) != nil {
		return nil
	}
	request := &videoRequest{routes: make(map[videoRouteKey]*VideoRoute)}
	if err := request.read(name, body); err != nil {
		return err
	}
	if request.resolution == "" {
		request.resolution = defaultVideoResolution(name)
	}
	c.Set(videoRequestKey, request)
	return nil
}

// VideoRetailDimensions reads the client contract before channel rewrites.
func VideoRetailDimensions(c *gin.Context, modelName string) (string, float64) {
	if request := videoRequestFor(c); request != nil {
		// Both Wan3 models default to five output seconds. Do not substitute
		// the input-video reservation, or treat explicit auto (-1) as omitted.
		if request.seconds == 0 && !request.autoDuration && (modelName == "wan3.0-video" || modelName == "wan3.0-video-prime") {
			return request.resolution, 5
		}
		return request.resolution, request.seconds
	}
	return "", 0
}

// ApplyVideoRetailUsage supplies common video dimensions even when the
// selected vendor measures its own costs in credits or completed clips.
func ApplyVideoRetailUsage(resolution string, seconds float64, schema, retailSchema map[string]jsplugin.UsageFieldSchema, facts map[string]any, expr string) (map[string]jsplugin.UsageFieldSchema, string) {
	var frozenResolution string
	fields := maps.Clone(schema)
	if fields == nil {
		fields = make(map[string]jsplugin.UsageFieldSchema)
	}
	zeroPriced := billingexpr.ZeroPricedUsageKeys(expr)
	for key := range billingexpr.UsedUsageKeys(expr) {
		switch key {
		case "seconds":
			if ValidGroupPriceVideoSeconds(seconds) {
				facts[key] = seconds
				fields[key] = jsplugin.UsageFieldSchema{Type: "number", Unit: "second"}
			}
		case "resolution":
			if resolution != "" && resolution != "unspecified" {
				// The router normalizes to 720p, but retail tiers may compare
				// against 720P. Use the same spelling as the model editor.
				for _, option := range retailSchema[key].Enum {
					if strings.EqualFold(resolution, option) {
						resolution = option
						break
					}
				}
				frozenResolution = resolution
				facts[key] = resolution
				fields[key] = jsplugin.UsageFieldSchema{Enum: []string{resolution}}
			}
		default:
			// Model price editors retain zero-rate terms for meters other
			// vendors provide. Only fill the retail copy, never vendor usage.
			if _, declared := fields[key]; !declared && zeroPriced[key] && facts[key] == nil {
				fields[key] = jsplugin.UsageFieldSchema{Type: "number"}
				facts[key] = float64(0)
			}
		}
	}
	return fields, frozenResolution
}

// Reject channel rewrites that would send a different tier after selection.
// Never mutate a plugin's frozen request, usage or billing input.
func CheckPreparedVideoResolution(c *gin.Context, name string, body any) error {
	request := videoRequestFor(c)
	snapshot := VideoSnapshot(c)
	if request == nil || snapshot == nil || body == nil {
		return nil
	}
	data, err := common.Marshal(body)
	if err != nil {
		return err
	}
	var prepared videoRequest
	if err := prepared.read(name, data); err != nil {
		return err
	}
	// A plugin may expand an automatic duration into an estimate. Only a
	// fixed client request can opt into the missing-output fallback.
	if request.seconds > 0 && prepared.seconds != 0 {
		snapshot.RequestedSeconds = max(0, prepared.seconds)
	}
	if prepared.resolution == "" || prepared.resolution == request.resolution {
		return nil
	}
	if !snapshot.Inherited {
		return ErrConflictingVideoResolution
	}
	// Existing channels may enforce their own tier. Preserve that behavior only
	// when neither the source nor destination has an explicit resolution pool.
	check := c.Copy()
	prepared.routes = make(map[videoRouteKey]*VideoRoute)
	check.Set(videoRequestKey, &prepared)
	param := RetryParam{Ctx: check, ModelName: name}
	group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	if group == "" || group == "auto" {
		group = snapshot.Scope.RoutingGroup
	}
	target, err := param.videoRoute(group)
	if err != nil {
		return err
	}
	if target == nil || target.Pool != nil {
		return ErrConflictingVideoResolution
	}
	snapshot.Resolution = prepared.resolution
	return nil
}
