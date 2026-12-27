package relayparam

import (
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/tidwall/sjson"
)

// MediaTransformer is supplied by the host. A media kind embeds the original
// URL bytes. An image MIME type requests transcoding of a URL or a data URI.
// Return the original source when its detected format is accepted, otherwise
// return a MIME-qualified data URI. Errors must be safe for clients.
type MediaTransformer func(source string, mediaType string, acceptedFormats ...string) (string, error)

// ApplyMediaTransforms changes only configured upstream fields. URL objects keep
// their siblings (detail, fps, etc.); input_audio uses raw base64 plus format.
func ApplyMediaTransforms(data []byte, config *dto.ParameterCapabilityConfig, model string, transform MediaTransformer) ([]byte, []CapabilityChange, error) {
	capabilities := config.Resolve(model)
	paths := make([]string, 0)
	for path, capability := range capabilities {
		if capability.Media != nil && capability.ImageTargetMIME() != "" {
			return nil, nil, newCapabilityViolation(model, path, "", "cannot combine image conversion with video delivery")
		}
		if capability.Media == nil && capability.HasMediaTransform() && (capability.Supported == nil || *capability.Supported) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	result := data
	var changes []CapabilityChange
	for _, path := range paths {
		capability := capabilities[path]
		// Validate the resolved rule too: constraints may come from another scope.
		if err := (&dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{path: capability}}).Validate(); err != nil {
			return nil, changes, newCapabilityViolation(model, path, "", "invalid media transform constraints")
		}
		imageTarget := capability.ImageTargetMIME()
		mediaType := imageTarget
		if mediaType == "" {
			mediaType = strings.TrimSuffix(capability.Transform, "_url_to_base64")
		}
		resolver := NewJSONPathResolver(result)
		matches, err := resolver.Resolve(path, false)
		if err != nil {
			return nil, changes, err
		}
		for _, match := range matches {
			if !resolver.matchesMediaField(match, capability) {
				continue
			}
			value := resolver.get(match)
			if !value.Exists() {
				continue
			}
			valuePath := match
			audioPath := ""
			mimeKey := ""
			switch {
			case imageTarget != "" && strings.HasSuffix(match, ".source"):
				mimeKey = "media_type"
			case imageTarget != "" && (strings.HasSuffix(match, ".inlineData") || strings.HasSuffix(match, ".inline_data")):
				mimeKey = "mimeType"
				if value.Get("mime_type").Exists() {
					mimeKey = "mime_type"
				}
			case mediaType == "audio" && strings.HasSuffix(match, ".input_audio"):
				audioPath = match
				valuePath = match + ".data"
				value = resolver.get(valuePath)
			case mediaType == "audio" && strings.HasSuffix(match, ".input_audio.data"):
				audioPath = strings.TrimSuffix(match, ".data")
			case value.IsObject():
				valuePath = match + ".url"
				value = resolver.get(valuePath)
			}
			if !value.Exists() && imageTarget == "" {
				continue
			}
			var source string
			switch {
			case mimeKey == "media_type" && value.Get("type").String() == "url":
				source = value.Get("url").String()
			case mimeKey != "":
				mime, payload := value.Get(mimeKey).String(), value.Get("data")
				if !strings.HasPrefix(mime, "image/") || payload.Type != ojson.String || payload.String() == "" {
					return nil, changes, newCapabilityViolation(model, match, "", "expected an inline image with MIME type and Base64 data")
				}
				source = "data:" + mime + ";base64," + payload.String()
			case value.Type == ojson.String:
				source = value.String()
			default:
				return nil, changes, newCapabilityViolation(model, match, "", "media source must be a URL string")
			}
			bareImage := len(capability.AcceptedFormats) > 0 && !strings.Contains(source, ":")
			if strings.HasPrefix(source, "data:") {
				if imageTarget == "" {
					continue
				}
			} else if !bareImage {
				parsed, err := url.Parse(source)
				// Bare base64 audio data is already in the upstream format.
				if audioPath != "" && err == nil && parsed.Scheme == "" {
					continue
				}
				if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
					return nil, changes, newCapabilityViolation(model, match, "", "media source must use HTTP or HTTPS without credentials")
				}
			}
			if transform == nil {
				return nil, changes, newCapabilityViolation(model, match, "", "media download handler is unavailable")
			}
			encoded, err := transform(source, mediaType, capability.AcceptedFormats...)
			if err != nil {
				return nil, changes, newCapabilityViolation(model, match, "", fmt.Sprintf("media conversion failed: %s", err))
			}
			if len(capability.AcceptedFormats) > 0 && encoded == source {
				continue
			}
			if audioPath != "" {
				header, payload, ok := strings.Cut(encoded, ",")
				format := ""
				switch header {
				case "data:audio/mpeg;base64":
					format = "mp3"
				case "data:audio/wav;base64", "data:audio/wave;base64", "data:audio/x-wav;base64":
					format = "wav"
				}
				if !ok || format == "" {
					return nil, changes, newCapabilityViolation(model, match, "", "input_audio requires MP3 or WAV media")
				}
				declared := ojson.GetBytes(result, audioPath+".format").String()
				if declared != "" && declared != format {
					return nil, changes, newCapabilityViolation(model, match, "", "input_audio format does not match downloaded media")
				}
				result, err = sjson.SetBytes(result, audioPath+".format", format)
				if err != nil {
					return nil, changes, err
				}
				encoded = payload
			}
			if int64(len(result))-int64(len(value.Raw))+int64(len(encoded))+64 > 96<<20 {
				return nil, changes, newCapabilityViolation(model, match, "", "converted media request exceeds 96 MiB")
			}
			var replacement any = encoded
			if imageTarget != "" {
				header, payload, ok := strings.Cut(encoded, ";base64,")
				actual, dataURI := strings.CutPrefix(header, "data:")
				if !ok || !dataURI || payload == "" || (actual != imageTarget && !slices.Contains(capability.AcceptedFormats, actual)) {
					return nil, changes, newCapabilityViolation(model, match, "", "invalid transcoded image")
				}
				if mimeKey == "media_type" {
					replacement = map[string]string{"type": "base64", "media_type": actual, "data": payload}
				} else if mimeKey != "" {
					replacement = map[string]string{mimeKey: actual, "data": payload}
				} else if bareImage {
					replacement = payload
				}
			}
			result, err = sjson.SetBytes(result, valuePath, replacement)
			if err != nil {
				return nil, changes, err
			}
			changes = append(changes, CapabilityChange{Parameter: valuePath, Action: capability.Transform})
		}
	}
	return result, changes, nil
}
