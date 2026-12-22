package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/gin-gonic/gin"
)

// Limits apply across fields and channel retries in one request. This feature
// downloads locally; it does not send arbitrary client URLs or credentials to a worker.
const parameterMediaMaxBytes int64 = 64 << 20
const parameterMediaMaxDownloads = 16

type parameterMediaCache struct {
	data           map[string]string
	bytes          int64
	downloads      int
	deadline       time.Time
	transcodes     int
	convertedBytes int64
}

// readMediaResponse returns the full bytes unless the original URL can be
// kept. Probe the same GET so a conversion never needs a second request.
func readMediaResponse(r io.Reader, acceptedFormats []string) (body []byte, keepURL bool, err error) {
	if len(acceptedFormats) > 0 {
		header, err := io.ReadAll(io.LimitReader(r, 512))
		if err != nil {
			return nil, false, errors.New("failed to read media response")
		}
		source := imageCodec(header)
		if source == "" {
			return nil, false, errInvalidImage
		}
		if slices.Contains(acceptedFormats, "image/"+source) {
			// Dimensions can follow variable-length metadata.
			if _, err := imageInputBounds(header, source, r); err != nil {
				return nil, false, err
			}
			return nil, true, nil
		}
		r = io.MultiReader(bytes.NewReader(header), r)
	}
	body, err = io.ReadAll(r)
	if err != nil {
		return nil, false, errors.New("failed to read media response")
	}
	return body, false, nil
}

// NewParameterMediaTransformer creates a lazy request-scoped downloader. No I/O
// or cache allocation occurs for requests without a matching media field.
func NewParameterMediaTransformer(c *gin.Context, infos ...*relaycommon.RelayInfo) relayparam.MediaTransformer {
	for _, info := range infos {
		if info != nil {
			info.MediaProcessor = requestVideoMedia(c)
		}
	}
	return func(source, mediaType string, acceptedFormats ...string) (string, error) {
		if c == nil || c.Request == nil {
			return "", errors.New("request context is unavailable")
		}
		const cacheKey = "parameter_media_downloads"
		cached, exists := c.Get(cacheKey)
		var cache *parameterMediaCache
		if exists {
			cache = cached.(*parameterMediaCache)
		} else {
			cache = &parameterMediaCache{data: make(map[string]string), deadline: time.Now().Add(60 * time.Second)}
			c.Set(cacheKey, cache)
		}
		// A retry may use the same fallback with a different set of accepted formats.
		key := fmt.Sprintf("%s:%s:%x", mediaType, strings.Join(acceptedFormats, ","), sha256.Sum256([]byte(source)))
		if data, ok := cache.data[key]; ok {
			return data, nil
		}
		ctx, cancel := context.WithDeadline(c.Request.Context(), cache.deadline)
		defer cancel()
		target, transcode := strings.CutPrefix(mediaType, "image/")
		if transcode {
			mediaType = "image"
			if strings.HasPrefix(source, "data:") || (len(acceptedFormats) > 0 && !strings.Contains(source, ":")) {
				payload := source
				if strings.HasPrefix(source, "data:") {
					header, data, ok := strings.Cut(source, ",")
					if !ok || !strings.HasPrefix(header, "data:image/") || !strings.HasSuffix(header, ";base64") || data == "" {
						return "", errors.New("expected a Base64 image data URI")
					}
					payload = data
				}
				remaining := parameterMediaMaxBytes - cache.bytes
				if remaining <= 0 || len(payload) > base64.StdEncoding.EncodedLen(int(remaining)) {
					return "", errors.New("image input size limit exceeded")
				}
				body, err := base64.StdEncoding.DecodeString(payload)
				if err != nil || len(body) == 0 || int64(len(body)) > remaining {
					return "", errors.New("invalid or oversized Base64 image")
				}
				cache.bytes += int64(len(body))
				return cache.transcodeImage(ctx, key, source, body, target, acceptedFormats)
			}
		}
		if cache.downloads >= parameterMediaMaxDownloads {
			return "", errors.New("too many media downloads in one request")
		}
		remaining := parameterMediaMaxBytes - cache.bytes
		fileLimit := int64(constant.MaxFileDownloadMB) * 1024 * 1024
		if fileLimit <= 0 {
			return "", errors.New("media downloads are disabled by the size limit")
		}
		if remaining > fileLimit {
			remaining = fileLimit
		}
		if remaining <= 0 {
			return "", errors.New("media download size limit exceeded")
		}
		cache.downloads++
		if err := ctx.Err(); err != nil {
			return "", errors.New("media download cancelled or timed out")
		}
		if err := ValidateSSRFProtectedFetchURL(source); err != nil {
			return "", errors.New("media URL blocked by fetch policy")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
		if err != nil {
			return "", errors.New("invalid media URL")
		}
		// Identify media fetches explicitly; some hosts reject Go's default User-Agent.
		req.Header.Set("User-Agent", "new-api/1.0 (media downloader)")
		resp, err := GetSSRFProtectedHTTPClient().Do(req)
		if err != nil {
			return "", errors.New("media download failed or timed out")
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("media server returned HTTP %d", resp.StatusCode)
		}
		if resp.ContentLength > remaining {
			return "", errors.New("media download size limit exceeded")
		}
		limited := &io.LimitedReader{R: resp.Body, N: remaining + 1}
		body, keepURL, err := readMediaResponse(limited, acceptedFormats)
		// Charge actual response bytes once, including failed and partial probes.
		cache.bytes += remaining + 1 - limited.N
		if limited.N == 0 {
			return "", errors.New("media download size limit exceeded")
		}
		if err != nil {
			return "", err
		}
		if keepURL {
			cache.data[key] = source
			return source, nil
		}
		if len(body) == 0 {
			return "", errors.New("media response is empty")
		}
		// Prefer the actual bytes; use the existing MIME detector for formats
		// without a standard-library signature, but never accept HTML/text as media.
		mimeType, _, _ := mime.ParseMediaType(http.DetectContentType(body))
		if heif := detectHEIF(body); heif != "" && transcode {
			mimeType = heif
		} else if mimeType == "application/octet-stream" || mimeType == "application/ogg" {
			mimeType, _, _ = mime.ParseMediaType(smartDetectMimeType(resp, source, body))
		}
		// MP4 and WebM containers can carry audio-only streams.
		declared, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if mediaType == "audio" && ((mimeType == "video/mp4" && declared == "audio/mp4") || (mimeType == "video/webm" && declared == "audio/webm")) {
			mimeType = declared
		}
		if !strings.HasPrefix(mimeType, mediaType+"/") {
			return "", fmt.Errorf("downloaded content is not %s media", mediaType)
		}
		if transcode {
			return cache.transcodeImage(ctx, key, source, body, target, nil)
		}
		data := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(body)
		cache.data[key] = data
		return data, nil
	}
}
