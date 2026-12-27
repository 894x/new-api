package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestParameterMediaDownloaderCachesAndValidatesContent(t *testing.T) {
	var pngBytes bytes.Buffer
	require.NoError(t, png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 1, 1))))
	wavBytes := []byte{'R', 'I', 'F', 'F', 38, 0, 0, 0, 'W', 'A', 'V', 'E', 'f', 'm', 't', ' ', 16, 0, 0, 0, 1, 0, 1, 0, 0x40, 0x1f, 0, 0, 0x80, 0x3e, 0, 0, 2, 0, 16, 0, 'd', 'a', 't', 'a', 2, 0, 0, 0, 0, 0}
	mp4Header := []byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0, 0, 0, 0, 'm', 'p', '4', '2', 'i', 's', 'o', 'm'}
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		// Some media hosts reject the default Go client identification with 403.
		if r.UserAgent() == "" || strings.HasPrefix(r.UserAgent(), "Go-http-client/") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/image":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes.Bytes())
		case "/fake":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("<html>not media</html>"))
		case "/large":
			w.Header().Set("Content-Length", "67108865")
		case "/audio":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(wavBytes)
		case "/video":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(mp4Header)
		case "/redirect":
			http.Redirect(w, r, "/video", http.StatusFound)
		case "/chunked":
			w.(http.Flusher).Flush()
			_, _ = w.Write(bytes.Repeat([]byte{0}, (1<<20)+1))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	fetch := system_setting.GetFetchSetting()
	originalFetch, originalClient, originalLimit := *fetch, httpClient, constant.MaxFileDownloadMB
	t.Cleanup(func() {
		*fetch = originalFetch
		httpClient = originalClient
		constant.MaxFileDownloadMB = originalLimit
	})
	fetch.EnableSSRFProtection = false
	httpClient = server.Client()
	constant.MaxFileDownloadMB = 64
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	transform := NewParameterMediaTransformer(c)
	encoded, err := transform(server.URL+"/image", "image")
	require.NoError(t, err)
	assert.Equal(t, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(pngBytes.Bytes()), encoded)
	// Re-creating the processor models a retry selecting another channel.
	again, err := NewParameterMediaTransformer(c)(server.URL+"/image", "image")
	require.NoError(t, err)
	assert.Equal(t, encoded, again)
	assert.Equal(t, 1, hits)
	for _, tc := range []struct {
		path, kind, mime string
		body             []byte
	}{
		{"/audio", "audio", "audio/wave", wavBytes},
		{"/video", "video", "video/mp4", mp4Header},
		{"/redirect", "video", "video/mp4", mp4Header},
	} {
		data, err := transform(server.URL+tc.path, tc.kind)
		require.NoError(t, err)
		assert.Equal(t, "data:"+tc.mime+";base64,"+base64.StdEncoding.EncodeToString(tc.body), data)
	}
	_, err = transform(server.URL+"/fake", "image")
	require.ErrorContains(t, err, "not image")
	_, err = transform(server.URL+"/image", "audio")
	require.ErrorContains(t, err, "not audio")
	_, err = transform(server.URL+"/large", "video")
	require.ErrorContains(t, err, "size limit")
	_, err = transform(server.URL+"/missing?token=secret", "image")
	require.ErrorContains(t, err, "HTTP 404")
	assert.NotContains(t, err.Error(), "secret")
	t.Run("wire validation reuses measured videos without consuming input slots", func(t *testing.T) {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		processor := requestVideoMedia(ctx)
		for i := range parameterMediaMaxDownloads {
			source := server.URL + "/video?id=" + strconv.Itoa(i)
			converted, err := processor.Convert(source, "base64", 64)
			require.NoError(t, err)
			info, err := processor.Inspect(converted)
			require.NoError(t, err)
			assert.Equal(t, relayparam.MediaInfo{Format: "base64", Bytes: int64(len(mp4Header)), Exact: true}, info)
		}
		_, err := processor.Inspect(server.URL + "/video?excess")
		assert.ErrorContains(t, err, "too many distinct video sources")
	})
	constant.MaxFileDownloadMB = 1
	_, err = transform(server.URL+"/chunked", "video")
	require.ErrorContains(t, err, "size limit")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.Request = c.Request.WithContext(ctx)
	before := hits
	_, err = transform(server.URL+"/cancel", "image")
	require.ErrorContains(t, err, "cancelled")
	assert.Equal(t, before, hits)
}

func TestParameterMediaDownloaderHonorsFetchPolicy(t *testing.T) {
	originalLimit := constant.MaxFileDownloadMB
	constant.MaxFileDownloadMB = 64
	t.Cleanup(func() { constant.MaxFileDownloadMB = originalLimit })
	fetch := system_setting.GetFetchSetting()
	original := *fetch
	t.Cleanup(func() { *fetch = original })
	fetch.EnableSSRFProtection = true
	fetch.AllowPrivateIp = false
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	_, err := NewParameterMediaTransformer(c)("http://127.0.0.1/media", "image")
	require.ErrorContains(t, err, "fetch policy")
	_, err = NewParameterMediaTransformer(c)("http://127.0.0.1/media", "image/png")
	require.ErrorContains(t, err, "fetch policy")
	_, err = NewParameterMediaTransformer(c)("http://127.0.0.1/accepted.png", "image/jpeg", "image/png")
	require.ErrorContains(t, err, "fetch policy")
}

type mediaProbeBody struct {
	*bytes.Reader
	firstRead int
	closed    bool
}

func (b *mediaProbeBody) Read(p []byte) (int, error) {
	if b.firstRead == 0 {
		b.firstRead = len(p)
	}
	return b.Reader.Read(p)
}

func (b *mediaProbeBody) Close() error {
	b.closed = true
	return nil
}

func TestParameterImageURLReadsOnlyRequiredBytes(t *testing.T) {
	fetch := system_setting.GetFetchSetting()
	original, client, limit := *fetch, httpClient, constant.MaxFileDownloadMB
	t.Cleanup(func() {
		*fetch, httpClient, constant.MaxFileDownloadMB = original, client, limit
	})
	fetch.EnableSSRFProtection = false
	constant.MaxFileDownloadMB = 1
	var pngData, jpegData bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for y := range 256 {
		for x := range 256 {
			img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), uint8(x * y), 255})
		}
	}
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	require.NoError(t, encoder.Encode(&pngData, img))
	require.NoError(t, jpeg.Encode(&jpegData, img, nil))
	// A JPEG APP1 segment pushes the dimensions past the first 512 bytes.
	withMetadata := append([]byte{0xff, 0xd8, 0xff, 0xe1, 8, 2}, make([]byte, 2048)...)
	withMetadata = append(withMetadata, jpegData.Bytes()[2:]...)
	// An HEIF container with a free box before meta/iprp/ipco/ispe, and
	// media data that must not be consumed just to validate the dimensions.
	heif := []byte("\x00\x00\x00\x14ftypmif1\x00\x00\x00\x00mif1\x00\x00\x02\x00free")
	heif = append(heif, make([]byte, 504)...)
	heif = append(heif, "\x00\x00\x00\x30meta\x00\x00\x00\x00\x00\x00\x00\x24iprp\x00\x00\x00\x1cipco"...)
	heif = append(heif, "\x00\x00\x00\x14ispe\x00\x00\x00\x00\x00\x00\x01\x00\x00\x00\x01\x00\x00\x00\x00\x00mdat"...)
	heif = append(heif, make([]byte, 4096)...)
	for _, tc := range []struct {
		name    string
		body    []byte
		accept  string
		keep    bool
		minRead int
		wantErr string
	}{
		{name: "keep PNG", body: pngData.Bytes(), accept: "image/png", keep: true, minRead: 512},
		{name: "extend JPEG header", body: withMetadata, accept: "image/jpeg", keep: true, minRead: 2048},
		{name: "extend HEIF header", body: heif, accept: "image/heif", keep: true, minRead: 580},
		{name: "convert PNG", body: pngData.Bytes(), accept: "image/webp"},
		{name: "oversized conversion", body: append(pngData.Bytes(), make([]byte, 1<<20)...), accept: "image/webp", wantErr: "size limit", minRead: (1 << 20) + 1},
		{name: "truncated JPEG header", body: withMetadata[:600], accept: "image/jpeg", wantErr: "invalid", minRead: 600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const url = "https://media.test/misleading.webp?token=private"
			stream := &mediaProbeBody{Reader: bytes.NewReader(tc.body)}
			requests := 0
			httpClient = &http.Client{Transport: bodyRoutingTestTransport(func(req *http.Request) (*http.Response, error) {
				requests++
				assert.Equal(t, http.MethodGet, req.Method)
				assert.Empty(t, req.Header.Get("Range"))
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"image/webp"}}, ContentLength: -1, Body: stream}, nil
			})}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
			transform := NewParameterMediaTransformer(c)
			got, err := transform(url, "image/jpeg", tc.accept)
			assert.Equal(t, 1, requests)
			assert.True(t, stream.closed)
			assert.Equal(t, 512, stream.firstRead)
			read := len(tc.body) - stream.Len()
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				assert.Equal(t, tc.minRead, read)
				assert.NotContains(t, err.Error(), "private")
				return
			}
			require.NoError(t, err)
			if tc.keep {
				assert.Equal(t, url, got)
				assert.GreaterOrEqual(t, read, tc.minRead)
				assert.Less(t, read, len(tc.body))
				if tc.minRead == 512 {
					assert.Equal(t, 512, read)
				}
			} else {
				assert.Equal(t, len(tc.body), read)
				data, ok := strings.CutPrefix(got, "data:image/jpeg;base64,")
				require.True(t, ok)
				raw, err := base64.StdEncoding.DecodeString(data)
				require.NoError(t, err)
				result, err := jpeg.Decode(bytes.NewReader(raw))
				require.NoError(t, err)
				assert.Equal(t, img.Bounds(), result.Bounds())
			}
			again, err := transform(url, "image/jpeg", tc.accept)
			require.NoError(t, err)
			assert.Equal(t, got, again)
			assert.Equal(t, 1, requests)
		})
	}
}

func TestParameterAcceptedImageFormats(t *testing.T) {
	t.Setenv("IMAGE_TRANSCODE_PYTHON", "missing-python-for-native-test")
	var pngData, gifData bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 12, 8))
	require.NoError(t, png.Encode(&pngData, img))
	require.NoError(t, gif.Encode(&gifData, img, nil))
	pngPayload := base64.StdEncoding.EncodeToString(pngData.Bytes())
	gifPayload := base64.StdEncoding.EncodeToString(gifData.Bytes())
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "image/jpeg")
		if r.URL.Path == "/fake.png" {
			_, _ = w.Write(gifData.Bytes())
			return
		}
		_, _ = w.Write(pngData.Bytes())
	}))
	defer server.Close()
	fetch := system_setting.GetFetchSetting()
	original, client, limit := *fetch, httpClient, constant.MaxFileDownloadMB
	t.Cleanup(func() {
		*fetch, httpClient, constant.MaxFileDownloadMB = original, client, limit
	})
	fetch.EnableSSRFProtection = false
	httpClient, constant.MaxFileDownloadMB = server.Client(), 64
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	transform := NewParameterMediaTransformer(c)
	var config dto.ParameterCapabilityConfig
	require.NoError(t, common.UnmarshalJsonStr(`{"defaults":{"content.*.image_url":{"transform":"image_to_jpeg","accepted_formats":["image/jpeg","image/png","image/webp"]}}}`, &config))
	require.NoError(t, config.Validate())
	url := server.URL + "/actually.png.gif?token=secret"
	body, err := common.Marshal(map[string]any{"content": []any{
		map[string]any{"image_url": map[string]string{"url": url, "detail": "high"}},
		map[string]string{"image_url": url},
		map[string]string{"image_url": "data:image/png;base64," + pngPayload},
		map[string]string{"image_url": server.URL + "/fake.png"},
		map[string]string{"image_url": "data:image/png;base64," + gifPayload},
		map[string]string{"image_url": pngPayload},
		map[string]string{"image_url": gifPayload},
	}})
	require.NoError(t, err)
	out, changes, err := relayparam.ApplyMediaTransforms(body, &config, "model", transform)
	require.NoError(t, err)
	assert.Equal(t, 2, hits)
	assert.Equal(t, url, gjson.GetBytes(out, "content.0.image_url.url").String())
	assert.Equal(t, "high", gjson.GetBytes(out, "content.0.image_url.detail").String())
	assert.Equal(t, url, gjson.GetBytes(out, "content.1.image_url").String())
	assert.Equal(t, "data:image/png;base64,"+pngPayload, gjson.GetBytes(out, "content.2.image_url").String())
	assert.Equal(t, pngPayload, gjson.GetBytes(out, "content.5.image_url").String())
	converted := gjson.GetBytes(out, "content.3.image_url").String()
	assert.Equal(t, converted, gjson.GetBytes(out, "content.4.image_url").String())
	assert.Equal(t, "data:image/jpeg;base64,"+gjson.GetBytes(out, "content.6.image_url").String(), converted)
	_, data, ok := strings.Cut(converted, ",")
	require.True(t, ok)
	raw, err := base64.StdEncoding.DecodeString(data)
	require.NoError(t, err)
	_, err = jpeg.Decode(bytes.NewReader(raw))
	require.NoError(t, err)
	assert.Equal(t, []relayparam.CapabilityChange{
		{Parameter: "content.3.image_url", Action: "image_to_jpeg"},
		{Parameter: "content.4.image_url", Action: "image_to_jpeg"},
		{Parameter: "content.6.image_url", Action: "image_to_jpeg"},
	}, changes)
	// A channel retry without a list must still enforce the original conversion.
	old, err := transform(url, "image/jpeg")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(old, "data:image/jpeg;base64,"))
	kept, err := transform("data:image/gif;base64,"+pngPayload, "image/jpeg", "image/png")
	require.NoError(t, err)
	assert.Equal(t, "data:image/png;base64,"+pngPayload, kept)
	_, err = transform("data:image/png;base64,iVBORw0KGgo=", "image/jpeg", "image/png")
	require.Error(t, err)
}

func requireHEIFCodecs(t *testing.T) {
	t.Helper()
	if os.Getenv("IMAGE_TRANSCODE_PYTHON") == "" {
		if err := exec.Command(imagePython(), "-I", "-c", "import PIL, pillow_heif").Run(); err != nil {
			t.Skip("install service/image-requirements.txt to run the HEIF tests")
		}
	}
}

func TestParameterImageTranscoding(t *testing.T) {
	// Two 16x16 frames, red then blue. APNG also has a separate green poster.
	const animatedGIF = "data:image/gif;base64,R0lGODlhEAAQAIEAAP8AAAAAAAAAAAAAACH5BAAKAAAALAAAAAAQABAAAAgdAAEIHEiwoMGDCBMqXMiwocOHECNKnEixosWBAQEAIfkEAQoAAQAsAAAAABAAEACBAAD/AAAAAAAAAAAACB0AAQgcSLCgwYMIEypcyLChw4cQI0qcSLGixYEBAQA7"
	const animatedPNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAABAAAAAQCAIAAACQkWg2AAAACGFjVEwAAAACAAAAAPONk3AAAAAiSURBVHicY2RoYCAJMJGmnGFUA1GAiThlCDCqgRhAcigBALsfAKDylljuAAAAGmZjVEwAAAAAAAAAEAAAABAAAAAAAAAAAAABAAoAAGNGzyUAAAAlZmRBVAAAAAF4nGP8z0AaYCJRPcOoBmIAE1GqkMCoBmIAyaEEAEAuAR9+Hg2+AAAAGmZjVEwAAAACAAAAEAAAABAAAAAAAAAAAAABAAoAAI7QHMwAAAAnZmRBVAAAAAN4nGNkYPjPQApgIkk1w6gG4gATkergYFQDMYDkUAIAPjABH6s7GaUAAAAASUVORK5CYII="
	const animatedWebP = "data:image/webp;base64,UklGRoQAAABXRUJQVlA4WAoAAAACAAAADwAADwAAQU5JTQYAAAAAAAAAAABBTk1GKAAAAAAAAAAAAA8AAA8AAGQAAAJWUDhMDwAAAC8PwAMABxD9j/4HIqL/AQBBTk1GKAAAAAAAAAAAAA8AAA8AAGQAAABWUDhMDwAAAC8PwAMABxDR//4HIqL/AQA="
	convert := func(t *testing.T, source, target string) string {
		t.Helper()
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
			"content.*.image_url": {Transform: "image_to_" + target},
		}}
		body := []byte(`{"content":[{"image_url":{"url":"` + source + `","detail":"high"}}]}`)
		out, changes, err := relayparam.ApplyMediaTransforms(body, config, "model", NewParameterMediaTransformer(c))
		require.NoError(t, err)
		require.Len(t, changes, 1)
		assert.Equal(t, "image_to_"+target, changes[0].Action)
		assert.Empty(t, changes[0].From)
		assert.Empty(t, changes[0].To)
		assert.Equal(t, "high", gjson.GetBytes(out, "content.0.image_url.detail").String())
		uri := gjson.GetBytes(out, "content.0.image_url.url").String()
		require.True(t, strings.HasPrefix(uri, "data:image/"+target+";base64,"))
		return uri
	}
	t.Run("remote image and repeated fields", func(t *testing.T) {
		_, payload, _ := strings.Cut(animatedGIF, ",")
		body, err := base64.StdEncoding.DecodeString(payload)
		require.NoError(t, err)
		hits := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits++
			_, _ = w.Write(body)
		}))
		defer server.Close()
		fetch := system_setting.GetFetchSetting()
		original, client, limit := *fetch, httpClient, constant.MaxFileDownloadMB
		t.Cleanup(func() {
			*fetch, httpClient, constant.MaxFileDownloadMB = original, client, limit
		})
		fetch.EnableSSRFProtection = false
		httpClient, constant.MaxFileDownloadMB = server.Client(), 64
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		transform := NewParameterMediaTransformer(c)
		first, err := transform(server.URL, "image/png")
		require.NoError(t, err)
		assert.Equal(t, convert(t, animatedGIF, "png"), first)
		again, err := NewParameterMediaTransformer(c)(server.URL, "image/png")
		require.NoError(t, err)
		assert.Equal(t, first, again)
		assert.Equal(t, 1, hits)
		jpeg, err := transform(server.URL, "image/jpeg")
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(jpeg, "data:image/jpeg;base64,"))
	})
	t.Run("corrupt image", func(t *testing.T) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		for _, source := range []string{"data:image/png;base64,!!", "data:image/png;base64,c2VjcmV0"} {
			out, err := NewParameterMediaTransformer(c)(source, "image/jpeg")
			require.Error(t, err)
			assert.Empty(t, out)
			assert.NotContains(t, err.Error(), source)
		}
	})
	inputs := map[string]string{"gif": animatedGIF, "png": animatedPNG, "webp": animatedWebP}
	for _, suite := range []string{"native", "heif"} {
		t.Run(suite, func(t *testing.T) {
			formats := []string{"jpeg", "png", "gif", "webp", "bmp"}
			if suite == "native" {
				t.Setenv("IMAGE_TRANSCODE_PYTHON", "missing-python-for-native-test")
			} else {
				requireHEIFCodecs(t)
				formats = append(formats, "heic", "heif")
			}
			for _, source := range formats {
				input := inputs[source]
				if input == "" {
					input = convert(t, animatedGIF, source)
				}
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
				original, err := NewParameterMediaTransformer(c)(input, "image/jpeg", "image/"+source)
				require.NoError(t, err)
				assert.Equal(t, input, original, "preserve accepted %s bytes including animation", source)
				for _, target := range formats {
					if suite == "heif" && source != "heic" && source != "heif" && target != "heic" && target != "heif" {
						continue
					}
					t.Run(source+"_to_"+target, func(t *testing.T) {
						result := convert(t, input, target)
						_, payload, _ := strings.Cut(result, ",")
						raw, err := base64.StdEncoding.DecodeString(payload)
						require.NoError(t, err)
						if target == "heic" || target == "heif" {
							assert.Equal(t, "image/"+target, detectHEIF(raw))
							_, payload, _ = strings.Cut(convert(t, result, "png"), ",")
							raw, err = base64.StdEncoding.DecodeString(payload)
							require.NoError(t, err)
						} else if target == "gif" {
							frames, err := gif.DecodeAll(bytes.NewReader(raw))
							require.NoError(t, err)
							assert.Len(t, frames.Image, 1)
						}
						img, _, err := image.Decode(bytes.NewReader(raw))
						require.NoError(t, err)
						assert.Equal(t, image.Rect(0, 0, 16, 16), img.Bounds())
						r, g, b, _ := img.At(8, 8).RGBA()
						assert.Greater(t, r, uint32(0xe000))
						assert.Less(t, g+b, uint32(0x2000))
					})
				}
			}
		})
	}
}

func TestNativeImageConversion(t *testing.T) {
	t.Setenv("IMAGE_TRANSCODE_PYTHON", "missing-python-for-native-test")
	var buf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 32, 16))
	require.NoError(t, png.Encode(&buf, img))
	ctx := t.Context()
	for _, target := range []string{"jpeg", "png", "gif", "bmp", "webp"} {
		out, err := convertNativeImage(ctx, buf.Bytes(), "png", target, parameterMediaMaxBytes)
		require.NoError(t, err)
		same, err := convertNativeImage(ctx, out, target, target, parameterMediaMaxBytes)
		require.NoError(t, err)
		assert.Equal(t, out, same, "static %s must not be recompressed", target)
		decoded, _, err := image.Decode(bytes.NewReader(out))
		require.NoError(t, err)
		pixel := color.NRGBAModel.Convert(decoded.At(0, 0)).(color.NRGBA)
		if target == "jpeg" || target == "bmp" {
			assert.Equal(t, color.NRGBA{255, 255, 255, 255}, pixel)
		} else {
			assert.Zero(t, pixel.A, target)
		}
	}
	_, err := convertNativeImage(ctx, buf.Bytes(), "png", "bmp", 32)
	require.ErrorIs(t, err, errImageOutputLimit)
	// A large logical GIF canvas must be rejected before allocating its pixels.
	oversize := []byte("GIF89a\x00\x00\x00\x00\x00\x00\x00")
	binary.LittleEndian.PutUint16(oversize[6:], 6000)
	binary.LittleEndian.PutUint16(oversize[8:], 5000)
	_, err = convertNativeImage(ctx, oversize, "gif", "png", parameterMediaMaxBytes)
	require.ErrorIs(t, err, errInvalidImage)

	buf.Reset()
	require.NoError(t, jpeg.Encode(&buf, img, nil))
	// EXIF orientation 6 rotates the 32x16 source 90 degrees clockwise.
	oriented := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, 34}, []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")...)
	oriented = append(oriented, buf.Bytes()[2:]...)
	out, err := convertNativeImage(ctx, oriented, "jpeg", "png", parameterMediaMaxBytes)
	require.NoError(t, err)
	rotated, err := png.Decode(bytes.NewReader(out))
	require.NoError(t, err)
	assert.Equal(t, image.Rect(0, 0, 16, 32), rotated.Bounds())
}

func TestHEIFWorkerIdleLifecycle(t *testing.T) {
	requireHEIFCodecs(t)
	var input bytes.Buffer
	require.NoError(t, png.Encode(&input, image.NewRGBA(image.Rect(0, 0, 16, 16))))
	synctest.Test(t, func(t *testing.T) {
		pool := &heifPool{busy: make(chan struct{}, 1)}
		t.Cleanup(func() {
			if w := pool.take(); w != nil {
				w.close()
			}
		})
		ctx := t.Context()
		heic, err := pool.convert(ctx, input.Bytes(), "heic", parameterMediaMaxBytes)
		require.NoError(t, err)
		require.Equal(t, "image/heic", detectHEIF(heic))
		// Simulate an idle process disappearing between requests.
		worker := pool.take()
		require.NotNil(t, worker)
		require.NoError(t, worker.cmd.Process.Kill())
		pool.release(worker)
		recovered, err := pool.convert(ctx, heic, "png", parameterMediaMaxBytes)
		require.NoError(t, err)
		assert.Equal(t, "image/png", http.DetectContentType(recovered))
		// Prevent any further launches. A successful request must reuse the worker.
		t.Setenv("IMAGE_TRANSCODE_PYTHON", "missing-python-for-reuse-test")
		<-time.After(4 * time.Minute)
		_, err = pool.convert(ctx, []byte("corrupt"), "heic", parameterMediaMaxBytes)
		require.ErrorIs(t, err, errInvalidImage)
		result, err := pool.convert(ctx, heic, "png", parameterMediaMaxBytes)
		require.NoError(t, err)
		assert.Equal(t, "image/png", http.DetectContentType(result))
		<-time.After(4 * time.Minute)
		_, err = pool.convert(ctx, heic, "jpeg", parameterMediaMaxBytes)
		require.NoError(t, err)
		// A full pool must respect request deadlines without spawning or
		// interrupting another request's process.
		pool.busy <- struct{}{}
		queued, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		_, err = pool.convert(queued, heic, "jpeg", parameterMediaMaxBytes)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		<-pool.busy
		_, err = pool.convert(ctx, heic, "png", parameterMediaMaxBytes)
		require.NoError(t, err)
		<-time.After(5 * time.Minute)
		synctest.Wait()
		_, err = pool.convert(ctx, heic, "png", parameterMediaMaxBytes)
		require.ErrorContains(t, err, "converter unavailable")
	})
}

func TestNativeWebPWithAlphaAndLargeJPEG(t *testing.T) {
	t.Setenv("IMAGE_TRANSCODE_PYTHON", "missing-python-for-native-test")
	// Lossy animation with a separate ALPH chunk, half-transparent red then blue.
	data, err := base64.StdEncoding.DecodeString("UklGRvwAAABXRUJQVlA4WAoAAAASAAAAHwAADwAAQU5JTQYAAAAAAAAAAABBTk1GcAAAAAAAAAAAAB8AAA8AAFAAAAJBTFBICgAAAAEHUMCICERE/wNWUDggRgAAANADAJ0BKiAAEAA+MRSIQqIhIRgEACADBKAHYA/AAE3TLC6stGJOGAD++uYbf//r0f0Zv0Zv6SH//8LM/hZn8LM/+E4AAABBTk1GWAAAAAAAAAAAAB8AAA8AAFAAAABWUDggQAAAAJQDAJ0BKiAAEAA+MRSIQoMAgAAAYJQA7AH4AAm6ZYXVloxJwwAA/v9IUwv//wsz+Fmfwsz/4WZ//8KtwxDJ0AA=")
	require.NoError(t, err)
	out, err := convertNativeImage(t.Context(), data, "webp", "png", parameterMediaMaxBytes)
	require.NoError(t, err)
	frame, err := png.Decode(bytes.NewReader(out))
	require.NoError(t, err)
	pixel := color.NRGBAModel.Convert(frame.At(12, 8)).(color.NRGBA)
	assert.Equal(t, uint8(128), pixel.A)
	assert.Greater(t, pixel.R, pixel.B)

	// A 1024-pixel-wide JPEG exposed an encoder crash in the last macroblock.
	src := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	for y := range 1024 {
		for x := range 1024 {
			v := (x*y>>5 + 7*x + 11*y) & 31
			src.SetRGBA(x, y, color.RGBA{uint8(200*x/1024 + v), uint8(200*y/1024 + v), uint8((x/48+y/24)%2*80 + 70 + v), 255})
		}
	}
	var jpegData bytes.Buffer
	require.NoError(t, jpeg.Encode(&jpegData, src, &jpeg.Options{Quality: 92}))
	out, err = convertNativeImage(t.Context(), jpegData.Bytes(), "jpeg", "webp", parameterMediaMaxBytes)
	require.NoError(t, err)
	decoded, kind, err := image.Decode(bytes.NewReader(out))
	require.NoError(t, err)
	assert.Equal(t, "webp", kind)
	assert.Equal(t, src.Bounds(), decoded.Bounds())
	r, g, _, _ := decoded.At(1016, 1016).RGBA()
	assert.Greater(t, r, uint32(0x9000))
	assert.Greater(t, g, uint32(0x9000))
}
