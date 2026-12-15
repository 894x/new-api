package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
)

type seedanceReference struct {
	SourceURL string
	AssetType string
}

func seedanceMediaType(field string) string {
	switch field {
	case "image_url":
		return "Image"
	case "video_url":
		return "Video"
	case "audio_url":
		return "Audio"
	default:
		return ""
	}
}

func normalizeSeedanceSourceURL(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) > 8192 {
		return "", errors.New("URL must not exceed 8192 bytes")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return "", errors.New("URL must be a publicly accessible http or https URL without embedded credentials")
	}
	return value, nil
}

type seedanceMediaCacheKey struct{}

type seedanceMediaCache struct {
	userID   int
	metadata map[seedanceReference]seedanceMediaMetadata
}

// ValidateSeedanceMedia checks reference media before upstream submission.
// The returned context carries verified metadata for repeated validation.
func ValidateSeedanceMedia(ctx context.Context, userID int, upstreamModel string, payload map[string]any) (context.Context, error) {
	modelName := strings.ReplaceAll(strings.ToLower(upstreamModel), "_", "-")
	modelName = strings.ReplaceAll(modelName, ".", "-")
	maxDuration, maxCount := 15.0, 3
	switch {
	case modelName == "doubao-seedance-2-5" || strings.HasPrefix(modelName, "doubao-seedance-2-5-"):
		maxDuration, maxCount = 30, 10
	case modelName == "doubao-seedance-2-0" || strings.HasPrefix(modelName, "doubao-seedance-2-0-"):
	default:
		return ctx, nil
	}
	content, ok := payload["content"].([]any)
	if !ok {
		return ctx, fmt.Errorf("content must be an array")
	}
	references := make([]seedanceReference, 0)
	indices := make([]int, 0)
	counts := map[string]int{}
	firstFrames, lastFrames := 0, 0
	maxImages := 9
	if maxCount == 10 {
		maxImages = 30
	}
	for index, value := range content {
		item, ok := value.(map[string]any)
		if !ok {
			return ctx, fmt.Errorf("content[%d] must be an object", index)
		}
		field, _ := item["type"].(string)
		assetType := seedanceMediaType(field)
		if assetType == "" {
			continue
		}
		media, ok := item[field].(map[string]any)
		if !ok {
			return ctx, fmt.Errorf("content[%d].%s must contain a url", index, field)
		}
		source, ok := media["url"].(string)
		if !ok || strings.TrimSpace(source) == "" {
			return ctx, fmt.Errorf("content[%d].%s.url must be a non-empty string", index, field)
		}
		role, _ := item["role"].(string)
		if role == "first_frame" || role == "last_frame" {
			if assetType != "Image" {
				return ctx, fmt.Errorf("content[%d].role: %s requires an image", index, role)
			}
			if role == "first_frame" {
				firstFrames++
			} else {
				lastFrames++
			}
		}
		counts[assetType]++
		if assetType == "Image" {
			continue
		}
		if assetType == "Video" && strings.HasPrefix(strings.TrimSpace(source), "data:") {
			return ctx, fmt.Errorf("content[%d].video_url: video requires an HTTP URL", index)
		}
		references = append(references, seedanceReference{AssetType: assetType, SourceURL: strings.TrimSpace(source)})
		indices = append(indices, index)
	}
	for _, assetType := range []string{"Audio", "Video", "Image"} {
		limit := maxCount
		if assetType == "Image" {
			limit = maxImages
		}
		if counts[assetType] > limit {
			return ctx, fmt.Errorf("content: reference %s count %d exceeds the limit of %d for %s", strings.ToLower(assetType), counts[assetType], limit, upstreamModel)
		}
	}
	if firstFrames > 1 || lastFrames > 1 || lastFrames > firstFrames {
		return ctx, fmt.Errorf("content.role: use one first_frame image, optionally followed by one last_frame image")
	}
	if firstFrames > 0 {
		if counts["Image"] != firstFrames+lastFrames || counts["Video"] > 0 || counts["Audio"] > 0 {
			return ctx, fmt.Errorf("content.role: first/last frame generation cannot be mixed with reference media")
		}
		if maxCount == 10 {
			if ratio, exists := payload["ratio"]; exists && ratio != "adaptive" {
				return ctx, fmt.Errorf("ratio must be adaptive for Seedance 2.5 first/last frame generation")
			}
		}
	}
	if maxCount == 3 && counts["Audio"] > 0 && counts["Image"] == 0 && counts["Video"] == 0 {
		return ctx, fmt.Errorf("content: Seedance 2.0 reference audio requires an image or video")
	}
	cache := &seedanceMediaCache{userID: userID, metadata: make(map[seedanceReference]seedanceMediaMetadata)}
	if previous, ok := ctx.Value(seedanceMediaCacheKey{}).(*seedanceMediaCache); ok && previous.userID == userID {
		maps.Copy(cache.metadata, previous.metadata)
	}
	ctx = context.WithValue(ctx, seedanceMediaCacheKey{}, cache)
	totalDurations := map[string]float64{}
	for index, reference := range references {
		kind := strings.ToLower(reference.AssetType)
		metadata, err := seedanceReferenceMetadata(ctx, userID, reference)
		if err != nil {
			return ctx, fmt.Errorf("content[%d].%s_url: %w", indices[index], kind, err)
		}
		if !isFiniteSeedanceNumber(metadata.Duration) || metadata.Duration < 2 || metadata.Duration > maxDuration {
			return ctx, fmt.Errorf("content[%d].%s_url: %s duration %.3f seconds must be between 2 and %g seconds for %s", indices[index], kind, kind, metadata.Duration, maxDuration, upstreamModel)
		}
		totalDurations[reference.AssetType] += metadata.Duration
		totalDuration := totalDurations[reference.AssetType]
		if totalDuration > maxDuration {
			return ctx, fmt.Errorf("content[%d].%s_url: total reference %s duration %.3f seconds exceeds %g seconds for %s", indices[index], kind, kind, totalDuration, maxDuration, upstreamModel)
		}
	}
	return ctx, nil
}

func seedanceReferenceMetadata(ctx context.Context, userID int, reference seedanceReference) (seedanceMediaMetadata, error) {
	if err := ctx.Err(); err != nil {
		return seedanceMediaMetadata{}, err
	}
	cache, _ := ctx.Value(seedanceMediaCacheKey{}).(*seedanceMediaCache)
	if cache != nil && cache.userID == userID {
		if metadata, ok := cache.metadata[reference]; ok {
			return metadata, nil
		}
	}
	source := reference.SourceURL
	var metadata seedanceMediaMetadata
	var err error
	if strings.HasPrefix(source, "data:") {
		header, encoded, found := strings.Cut(source, ",")
		if !found || !strings.HasSuffix(header, ";base64") {
			return seedanceMediaMetadata{}, fmt.Errorf("media must use a base64 data URI")
		}
		limit, _, sizeErr := seedanceMediaSizeLimit(reference.AssetType)
		if sizeErr != nil {
			return seedanceMediaMetadata{}, sizeErr
		}
		if int64(len(encoded)) > (limit+2)/3*4 {
			return seedanceMediaMetadata{}, seedanceMediaSizeError(reference.AssetType)
		}
		response := &http.Response{StatusCode: http.StatusOK, ContentLength: -1, Body: io.NopCloser(base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)))}
		metadata, err = inspectDownloadedSeedanceMedia(ctx, reference.AssetType, response)
	} else {
		normalized, normalizeErr := normalizeSeedanceSourceURL(source)
		if normalizeErr != nil {
			return seedanceMediaMetadata{}, normalizeErr
		}
		metadata, err = validateRemoteSeedanceMedia(ctx, normalized, reference.AssetType)
	}
	if err != nil {
		return seedanceMediaMetadata{}, err
	}
	if cache != nil {
		cache.metadata[reference] = metadata
	}
	return metadata, nil
}
