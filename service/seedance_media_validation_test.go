package service

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/image/bmp"
)

func seedanceTestMedia(field, source, role string) map[string]any {
	item := map[string]any{"type": field, field: map[string]any{"url": source}}
	if role != "" {
		item["role"] = role
	}
	return item
}

func TestSeedanceBase64MediaUsesSharedConfigurableDirectoryCapacity(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("SEEDANCE_VIDEO_DIR", directory)
	previousAddress := system_setting.TaskPublicAddress
	previousSetting := *system_setting.GetSeedanceMediaSetting()
	assert.Equal(t, int64(2000), previousSetting.SeedanceMediaMaxMB, "the default directory capacity is 2 GB")
	system_setting.TaskPublicAddress = "https://media.example"
	t.Cleanup(func() {
		system_setting.TaskPublicAddress = previousAddress
		*system_setting.GetSeedanceMediaSetting() = previousSetting
	})
	// A recent video must not lower the directory capacity to the image limit.
	videoName := strings.Repeat("a", 32) + ".mp4"
	video, err := os.Create(filepath.Join(directory, videoName))
	require.NoError(t, err)
	require.NoError(t, video.Truncate(40_000_000))
	require.NoError(t, video.Close())
	var imageBytes bytes.Buffer
	require.NoError(t, bmp.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 2400, 2400))))
	source := "data:image/bmp;base64," + base64.StdEncoding.EncodeToString(imageBytes.Bytes())
	for range 2 {
		_, err := StoreSeedanceBase64Image(t.Context(), source)
		require.NoError(t, err, "multiple legal images must coexist with a recent video")
	}
	_, err = os.Stat(filepath.Join(directory, videoName))
	require.NoError(t, err)
	entries, err := os.ReadDir(directory)
	require.NoError(t, err)
	require.Len(t, entries, 3)
	// A lowered global capacity must protect recent files, then evict old media.
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{"asset_storage_setting.seedance_media_max_mb": "1"}))
	smallSource := "data:image/png;base64," + base64.StdEncoding.EncodeToString(seedanceTestPNG(t, color.RGBA{R: 80, A: 255}))
	_, err = StoreSeedanceBase64Image(t.Context(), smallSource)
	require.ErrorContains(t, err, "storage limit")
	videoSource := "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(buildSeedanceTestMP4("isom", 854, 480, 1000, 2000, 48))
	_, err = StoreSeedanceBase64Video(t.Context(), videoSource)
	require.ErrorContains(t, err, "storage limit", "videos must use the same configured directory capacity")
	oldTime := time.Now().Add(-time.Hour)
	for _, entry := range entries {
		require.NoError(t, os.Chtimes(filepath.Join(directory, entry.Name()), oldTime, oldTime))
	}
	_, err = StoreSeedanceBase64Video(t.Context(), videoSource)
	require.NoError(t, err)
	_, err = StoreSeedanceBase64Image(t.Context(), smallSource)
	require.NoError(t, err)
	entries, err = os.ReadDir(directory)
	require.NoError(t, err)
	assert.Len(t, entries, 2)
}

func TestRelayVideoUsesLocalMediaLimitsAndValidatesContent(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("SEEDANCE_VIDEO_DIR", directory)
	previousAddress := system_setting.TaskPublicAddress
	settings := system_setting.GetSeedanceMediaSetting()
	previousSettings := *settings
	t.Cleanup(func() {
		system_setting.TaskPublicAddress = previousAddress
		*settings = previousSettings
	})
	settings.SeedanceVideoMaxMB = 1
	settings.SeedanceMediaMaxMB = 1
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	media := requestVideoMedia(c)
	webm := []byte{0x1a, 0x45, 0xdf, 0xa3}
	encoded := base64.StdEncoding.EncodeToString(webm)
	source := "data:video/webm;base64," + encoded

	system_setting.TaskPublicAddress = "http://127.0.0.1"
	_, err := media.Convert(source, "url", 0)
	require.ErrorContains(t, err, "publicly reachable")
	system_setting.TaskPublicAddress = "https://gateway.example/api"
	_, err = media.Convert("data:video/mp4;base64,"+encoded, "url", 0)
	require.ErrorContains(t, err, "MIME")
	oversized := make([]byte, 1_000_001)
	copy(oversized, webm)
	settings.SeedanceMediaMaxMB = 2
	_, err = media.Convert("data:video/webm;base64,"+base64.StdEncoding.EncodeToString(oversized), "url", 0)
	require.ErrorContains(t, err, "storage limit")
	entries, err := os.ReadDir(directory)
	require.NoError(t, err)
	require.Empty(t, entries)

	settings.SeedanceMediaMaxMB = 1
	reference := filepath.Join(directory, strings.Repeat("b", 32)+".png")
	require.NoError(t, os.WriteFile(reference, make([]byte, 1_000_000), 0600))
	_, err = media.Convert(source, "url", 0)
	require.ErrorContains(t, err, "storage limit")
	require.FileExists(t, reference)
	old := time.Now().Add(-25 * time.Hour)
	require.NoError(t, os.Chtimes(reference, old, old))
	require.NoError(t, DeleteExpiredRelayMedia(t.Context()))
	require.FileExists(t, reference, "relay expiry must leave task references alone")
	publicURL, err := media.Convert(source, "url", 0)
	require.NoError(t, err)
	assert.NoFileExists(t, reference, "capacity eviction should now reclaim the old reference")
	assert.Regexp(t, "^https://gateway[.]example/api/v1/seedance-media/relay-[a-f0-9]{32}[.]webm$", publicURL)
	file, mimeType, err := OpenSeedanceMedia(filepath.Base(publicURL))
	require.NoError(t, err)
	defer file.Close()
	assert.Equal(t, "video/webm", mimeType)
}

func TestSeedanceBase64VideoConvertsToPublicURLAndPrunesOldFiles(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("SEEDANCE_VIDEO_DIR", directory)
	previousAddress := system_setting.TaskPublicAddress
	previousLimit := system_setting.GetSeedanceMediaSetting().SeedanceVideoMaxMB
	previousStorageLimit := system_setting.GetSeedanceMediaSetting().SeedanceMediaMaxMB
	system_setting.TaskPublicAddress = "https://media.example/gateway"
	system_setting.GetSeedanceMediaSetting().SeedanceVideoMaxMB = 1
	system_setting.GetSeedanceMediaSetting().SeedanceMediaMaxMB = 1
	t.Cleanup(func() {
		system_setting.TaskPublicAddress = previousAddress
		system_setting.GetSeedanceMediaSetting().SeedanceVideoMaxMB = previousLimit
		system_setting.GetSeedanceMediaSetting().SeedanceMediaMaxMB = previousStorageLimit
	})
	oldName := strings.Repeat("a", 32) + ".mp4"
	require.NoError(t, os.WriteFile(filepath.Join(directory, oldName), make([]byte, 1_000_000), 0600))
	oldTime := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(filepath.Join(directory, oldName), oldTime, oldTime))
	encoded := base64.StdEncoding.EncodeToString(buildSeedanceTestMP4("isom", 854, 480, 1000, 2000, 48))
	source := "data:video/mp4;base64," + encoded
	payload := map[string]any{"content": []any{
		seedanceTestMedia("video_url", source, "reference_video"),
		seedanceTestMedia("video_url", source, "reference_video"),
		seedanceTestMedia("image_url", "https://example.com/image.png", ""),
	}}
	prepared, err := ConvertSeedanceBase64Videos(t.Context(), payload, true)
	require.NoError(t, err)
	content := prepared["content"].([]any)
	first := content[0].(map[string]any)["video_url"].(map[string]any)["url"].(string)
	second := content[1].(map[string]any)["video_url"].(map[string]any)["url"].(string)
	assert.Equal(t, first, second)
	assert.Contains(t, first, "https://media.example/gateway/v1/seedance-media/")
	assert.Equal(t, source, payload["content"].([]any)[0].(map[string]any)["video_url"].(map[string]any)["url"])
	assert.Equal(t, "https://example.com/image.png", content[2].(map[string]any)["image_url"].(map[string]any)["url"])
	_, statErr := os.Stat(filepath.Join(directory, oldName))
	assert.ErrorIs(t, statErr, os.ErrNotExist)
	entries, err := os.ReadDir(directory)
	require.NoError(t, err)
	assert.Len(t, entries, 1)
	assert.True(t, validSeedanceVideoName(entries[0].Name()))
	_, err = ConvertSeedanceBase64Videos(t.Context(), payload, false)
	require.ErrorContains(t, err, "disabled")
	_, err = StoreSeedanceBase64Video(t.Context(), "data:video/mp4;base64,not-base64")
	require.ErrorContains(t, err, "invalid video base64")
	system_setting.GetSeedanceMediaSetting().SeedanceVideoMaxMB = 2
	rawURL, err := StoreSeedanceBase64Video(t.Context(), encoded)
	require.NoError(t, err)
	assert.Contains(t, rawURL, "/v1/seedance-media/")
	system_setting.TaskPublicAddress = "http://localhost:3000"
	_, err = StoreSeedanceBase64Video(t.Context(), source)
	require.ErrorContains(t, err, "publicly reachable")
}

func TestSeedanceAudioDurationBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, model     string
		seconds, copies int
		wantError       string
	}{
		{"minimum", "2-0", 2, 1, ""},
		{"too short", "2-0", 1, 1, "duration"},
		{"maximum 2.0", "2-0", 15, 1, ""},
		{"too long 2.0", "2-0", 16, 1, "content[1].audio_url"},
		{"duplicate references count toward total", "2-0", 8, 2, "total reference audio duration 16.000"},
		{"exact total", "2-0", 5, 3, ""},
		{"maximum 2.5", "2-5", 30, 1, ""},
		{"too long 2.5", "2-5", 31, 1, "duration"},
		{"total 2.5 exceeded", "2-5", 16, 2, "total reference audio duration 32.000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uri := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(buildSeedanceTestWAV(8000, uint32(tc.seconds)))
			content := []any{seedanceTestMedia("image_url", "https://example.com/image.png", "reference_image")}
			for i := 0; i < tc.copies; i++ {
				content = append(content, seedanceTestMedia("audio_url", uri, "reference_audio"))
			}
			_, err := ValidateSeedanceMedia(t.Context(), 7, "doubao-seedance-"+tc.model, map[string]any{"content": content})
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestSeedanceCompositionRejectsBeforeFetching(t *testing.T) {
	image := seedanceTestMedia("image_url", "https://example.com/image.png", "reference_image")
	audio := seedanceTestMedia("audio_url", "https://example.com/audio.wav", "reference_audio")
	video := seedanceTestMedia("video_url", "https://example.com/video.mp4", "reference_video")
	first := seedanceTestMedia("image_url", "https://example.com/first.png", "first_frame")
	last := seedanceTestMedia("image_url", "https://example.com/last.png", "last_frame")
	for _, tc := range []struct {
		name, model string
		content     []any
		ratio       any
		wantError   string
	}{
		{"audio only 2.0", "2-0", []any{audio}, nil, "requires an image or video"},
		{"audio count", "2-0", []any{image, audio, audio, audio, audio}, nil, "audio count 4"},
		{"video count", "2-0", []any{video, video, video, video}, nil, "video count 4"},
		{"duplicate first frame", "2-0", []any{first, first}, nil, "content.role"},
		{"last without first", "2-0", []any{last}, nil, "content.role"},
		{"mixed references", "2-0", []any{first, image}, nil, "cannot be mixed"},
		{"first and last", "2-0", []any{first, last}, nil, ""},
		{"first frame ratio 2.5", "2-5", []any{first}, "16:9", "ratio must be adaptive"},
		{"adaptive ratio", "2-5", []any{first, last}, "adaptive", ""},
		{"video base64", "2-5", []any{seedanceTestMedia("video_url", "data:video/mp4;base64,YQ==", "")}, nil, "video requires"},
		{"malformed audio", "2-5", []any{map[string]any{"type": "audio_url", "audio_url": "bad"}}, nil, "content[0].audio_url"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := map[string]any{"content": tc.content}
			if tc.ratio != nil {
				payload["ratio"] = tc.ratio
			}
			_, err := ValidateSeedanceMedia(t.Context(), 7, "doubao-seedance-"+tc.model, payload)
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
			} else {
				require.NoError(t, err)
			}
		})
	}
	for _, tc := range []struct {
		model   string
		maximum int
	}{{"2-0", 9}, {"2-5", 30}} {
		t.Run("image count "+tc.model, func(t *testing.T) {
			content := make([]any, tc.maximum)
			for i := range content {
				content[i] = image
			}
			_, err := ValidateSeedanceMedia(t.Context(), 7, "doubao-seedance-"+tc.model, map[string]any{"content": content})
			require.NoError(t, err)
			_, err = ValidateSeedanceMedia(t.Context(), 7, "doubao-seedance-"+tc.model, map[string]any{"content": append(content, image)})
			require.ErrorContains(t, err, "image count")
		})
	}
}

func TestSeedanceURLVideoBoundariesAndRequestCache(t *testing.T) {
	settings := system_setting.GetFetchSetting()
	previous := *settings
	settings.EnableSSRFProtection = false
	InitHttpClient()
	t.Cleanup(func() { *settings = previous; InitHttpClient() })
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var duration uint32 = 15
		if r.URL.Path == "/long" {
			duration = 16
		}
		_, _ = w.Write(buildSeedanceTestMP4("isom", 1920, 1080, 1000, duration*1000, duration*30))
	}))
	defer server.Close()
	payload := map[string]any{"content": []any{seedanceTestMedia("video_url", server.URL, "")}}
	ctx, err := ValidateSeedanceMedia(t.Context(), 7, "doubao-seedance-2-0", payload)
	require.NoError(t, err)
	_, err = ValidateSeedanceMedia(ctx, 7, "doubao-seedance-2-0", payload)
	require.NoError(t, err)
	assert.Equal(t, int32(1), calls.Load())
	audio := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(buildSeedanceTestWAV(8000, 15))
	payload["content"] = []any{seedanceTestMedia("audio_url", audio, ""), seedanceTestMedia("video_url", server.URL, "")}
	_, err = ValidateSeedanceMedia(ctx, 7, "doubao-seedance-2-0", payload)
	require.NoError(t, err, "audio and video durations have separate budgets")
	payload["content"] = []any{seedanceTestMedia("video_url", server.URL, ""), seedanceTestMedia("video_url", server.URL, "")}
	_, err = ValidateSeedanceMedia(ctx, 7, "doubao-seedance-2-0", payload)
	require.ErrorContains(t, err, "total reference video duration 30.000 seconds exceeds 15")
	_, err = ValidateSeedanceMedia(ctx, 7, "doubao-seedance-2-5", payload)
	require.NoError(t, err)
	payload["content"] = []any{seedanceTestMedia("video_url", server.URL+"/long", "")}
	_, err = ValidateSeedanceMedia(t.Context(), 7, "doubao-seedance-2-0", payload)
	require.ErrorContains(t, err, "16.000 seconds must be between 2 and 15")
}

func seedanceTestPNG(t *testing.T, pixel color.RGBA) []byte {
	t.Helper()
	frame := image.NewRGBA(image.Rect(0, 0, 512, 512))
	frame.SetRGBA(0, 0, pixel)
	var buffer bytes.Buffer
	require.NoError(t, png.Encode(&buffer, frame))
	return buffer.Bytes()
}
