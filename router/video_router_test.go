package router

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/plugins"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupVideoPluginRoutes(t *testing.T, videoModel string) {
	t.Helper()
	setupRelayRouterTestDB(t)
	require.NoError(t, i18n.Init())
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}, &model.ChannelModelOverride{}, &model.Task{}, &model.Log{}, &model.UserSubscription{}))
	require.NoError(t, model.MigrateGrossProfit(model.DB))

	previousPrices := ratio_setting.ModelPrice2JSONString()
	previousRetries, previousBatch, previousCache := common.RetryTimes, common.BatchUpdateEnabled, common.MemoryCacheEnabled
	previousFactory := service.GetTaskAdaptorFunc
	previousSecret, previousAddress := common.CryptoSecret, system_setting.TaskPublicAddress
	previousFetch := *system_setting.GetFetchSetting()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(previousPrices))
		common.RetryTimes, common.BatchUpdateEnabled, common.MemoryCacheEnabled = previousRetries, previousBatch, previousCache
		service.GetTaskAdaptorFunc = previousFactory
		common.CryptoSecret, system_setting.TaskPublicAddress = previousSecret, previousAddress
		*system_setting.GetFetchSetting() = previousFetch
		service.InitHttpClient()
	})
	common.RetryTimes, common.BatchUpdateEnabled, common.MemoryCacheEnabled = 1, false, true
	common.CryptoSecret, system_setting.TaskPublicAddress = "video-test-secret", "https://gateway.example"
	system_setting.GetFetchSetting().EnableSSRFProtection = false
	service.GetTaskAdaptorFunc = func(platform constant.TaskPlatform) service.TaskPollingAdaptor {
		return relay.GetTaskAdaptor(platform)
	}
	service.InitHttpClient()
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(fmt.Sprintf("{%q:0.001}", videoModel)))
}

// The in-memory limiter outlives a test database, including on -count reruns.
var sharedVideoLimitUser atomic.Int32

func TestSharedVideoSubmissionChannelAndRateLimit(t *testing.T) {
	const videoModel = "inmind/video/seedance-2-5-qcfl"
	setupVideoPluginRoutes(t, videoModel)
	enabled, minutes := setting.ModelRequestRateLimitEnabled, setting.ModelRequestRateLimitDurationMinutes
	total, success, groups := setting.ModelRequestRateLimitCount, setting.ModelRequestRateLimitSuccessCount, setting.ModelRequestRateLimitGroup
	t.Cleanup(func() {
		setting.ModelRequestRateLimitEnabled, setting.ModelRequestRateLimitDurationMinutes = enabled, minutes
		setting.ModelRequestRateLimitCount, setting.ModelRequestRateLimitSuccessCount, setting.ModelRequestRateLimitGroup = total, success, groups
	})
	setting.ModelRequestRateLimitEnabled, setting.ModelRequestRateLimitDurationMinutes = true, 1
	setting.ModelRequestRateLimitCount, setting.ModelRequestRateLimitSuccessCount = 1, 0
	setting.ModelRequestRateLimitGroup = map[string]setting.GroupRateLimit{}
	for _, tc := range []struct {
		name, path string
		preferred  int
		wantKey    string
	}{
		{"ordinary channel observes model limit", "/v1/videos", constant.ChannelTypeOpenAI, "ordinary"},
		{"unbound gateway cannot displace plugin", "/v1/videos", constant.ChannelTypeNewAPI, "plugin"},
		{"legacy generations excludes unbound gateway", "/v1/video/generations", constant.ChannelTypeNewAPI, "plugin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var submissions atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				submissions.Add(1)
				assert.Equal(t, "Bearer "+tc.wantKey, r.Header.Get("Authorization"))
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"video-1","status":"queued"}`)
			}))
			t.Cleanup(upstream.Close)
			id := 7100000 + int(sharedVideoLimitUser.Add(1))
			user := model.User{Id: id, Username: fmt.Sprintf("video-%d", id), AffCode: fmt.Sprint(id), Group: "default", Status: common.UserStatusEnabled, Quota: 100000}
			require.NoError(t, model.DB.Create(&user).Error)
			token := model.Token{UserId: user.Id, Key: fmt.Sprintf("sharedvideo%d", id), Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}
			require.NoError(t, model.DB.Create(&token).Error)
			for _, ch := range []*model.Channel{
				{Type: tc.preferred, Name: "ordinary", Key: "ordinary", Priority: common.GetPointer(int64(20))},
				{Type: constant.ChannelTypeTaskPlugin, Name: "plugin", Key: "plugin", Priority: common.GetPointer(int64(10)), Setting: common.GetPointer(`{"task_plugin_key":"huahuo"}`)},
			} {
				ch.Models, ch.Group, ch.Status, ch.BaseURL = videoModel, "default", common.ChannelStatusEnabled, &upstream.URL
				require.NoError(t, ch.Insert())
				t.Cleanup(func() { require.NoError(t, ch.Delete()) })
			}
			model.InitChannelCache()
			engine := gin.New()
			SetVideoRouter(engine)
			SetTaskPluginProtocolRouter(engine)
			for _, status := range []int{http.StatusOK, http.StatusTooManyRequests} {
				body := fmt.Sprintf(`{"model":%q,"prompt":"sunset","seconds":"5","size":"1280x720","resolution":"720p"}`, videoModel)
				req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(body))
				req.Header.Set("Content-Type", gin.MIMEJSON)
				req.Header.Set("Authorization", "Bearer "+token.Key)
				rec := httptest.NewRecorder()
				engine.ServeHTTP(rec, req)
				require.Equal(t, status, rec.Code, rec.Body.String())
				assert.Equal(t, int32(1), submissions.Load())
			}
		})
	}
}

func TestHuahuoVideoRoutesAndIdempotency(t *testing.T) {
	const videoModel = "inmind/video/seedance-2-5-qcfl"
	setupVideoPluginRoutes(t, videoModel)

	const retryKey = "video.Client-1_2"
	type submission struct {
		key    string
		body   map[string]any
		images []string
	}
	submissions := make(chan submission, 8)
	var attemptedRetry atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer huahuo-upstream-key", r.Header.Get("Authorization"))
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
			body := make(map[string]any)
			var images []string
			if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
				if !assert.NoError(t, r.ParseMultipartForm(1<<20)) {
					http.Error(w, "invalid multipart body", http.StatusBadRequest)
					return
				}
				defer r.MultipartForm.RemoveAll()
				for name, values := range r.MultipartForm.Value {
					body[name] = values[0]
				}
				for _, header := range r.MultipartForm.File["input_reference[]"] {
					file, err := header.Open()
					if !assert.NoError(t, err) {
						http.Error(w, "missing reference image", http.StatusBadRequest)
						return
					}
					data, err := io.ReadAll(file)
					file.Close()
					if !assert.NoError(t, err) {
						http.Error(w, "invalid reference image", http.StatusBadRequest)
						return
					}
					images = append(images, string(data))
				}
			} else if err := common.DecodeJson(r.Body, &body); !assert.NoError(t, err) {
				http.Error(w, "invalid video body", http.StatusBadRequest)
				return
			}
			key := r.Header.Get("Idempotency-Key")
			submissions <- submission{key: key, body: body, images: images}
			w.Header().Set("Content-Type", "application/json")
			if key == retryKey && !attemptedRetry.Swap(true) {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, `{"error":{"message":"retry the original submission"}}`)
				return
			}
			_, _ = fmt.Fprintf(w, `{"id":%q,"status":"queued"}`, "private-"+key)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/videos/private-"):
			if strings.HasSuffix(r.URL.Path, "/content") {
				w.Header().Set("Content-Type", "video/mp4")
				_, _ = io.WriteString(w, "generated video")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"id":%q,"status":"completed","size":"16:9","seconds":"5","resolution":"720p","video_url":"https://provider.example/private.mp4?signature=example"}`,
				strings.TrimPrefix(r.URL.Path, "/v1/videos/"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)

	const tokenKey = "huahuotestkey"
	user := model.User{Username: "huahuo-video-test", Group: "default", Status: common.UserStatusEnabled, Quota: 100000}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{
		UserId: user.Id, Key: tokenKey, Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true,
	}).Error)
	settings := `{"task_plugin_key":"huahuo","disable_task_polling_sleep":true}`
	for _, priority := range []int64{10, 1} {
		channel := model.Channel{
			Type: constant.ChannelTypeTaskPlugin, Name: fmt.Sprintf("huahuo-%d", priority), Key: "huahuo-upstream-key",
			Models: videoModel, Group: "default", Status: common.ChannelStatusEnabled, BaseURL: &upstream.URL,
			Setting: &settings, AutoBan: common.GetPointer(0), Priority: &priority,
		}
		require.NoError(t, model.DB.Create(&channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}
	model.InitChannelCache()
	engine := gin.New()
	SetVideoRouter(engine)
	SetTaskPluginProtocolRouter(engine)

	for _, test := range []struct {
		path, fields, key string
		attempts          int
	}{
		{"/v1/videos", `"seconds":"5","size":"16:9","resolution":"720p"`, retryKey, 2},
		{"/v1/video/generations", `"duration":5,"width":1280,"height":720`, "legacy-video-1", 1},
		{"/v1/videos", `"size":"16:9"`, "", 1},
	} {
		t.Run(test.path+"/"+test.key, func(t *testing.T) {
			data := fmt.Sprintf(`{"model":%q,"prompt":"sunset",%s}`, videoModel, test.fields)
			req := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(data))
			req.Header.Set("Content-Type", gin.MIMEJSON)
			req.Header.Set("Authorization", "Bearer "+tokenKey)
			if test.key != "" {
				req.Header.Set("Idempotency-Key", test.key)
			}
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			var receipt struct {
				ID     string `json:"id"`
				TaskID string `json:"task_id"`
			}
			require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &receipt))
			require.NotEmpty(t, receipt.ID)
			if test.path == "/v1/video/generations" {
				assert.Equal(t, receipt.ID, receipt.TaskID)
			}
			wantKey := test.key
			if wantKey == "" {
				wantKey = receipt.ID
			}
			require.Len(t, submissions, test.attempts)
			for range test.attempts {
				actual := <-submissions
				assert.Equal(t, wantKey, actual.key)
				assert.Equal(t, map[string]any{
					"model": videoModel, "prompt": "sunset", "seconds": "5", "size": "16:9", "resolution": "720p",
				}, actual.body)
			}

			var task model.Task
			require.NoError(t, model.DB.Where("task_id = ?", receipt.ID).First(&task).Error)
			upstreamID := task.GetUpstreamTaskID()
			require.Equal(t, "private-"+wantKey, upstreamID)
			require.NoError(t, service.UpdateVideoTasks(t.Context(), task.Platform,
				map[int][]string{task.ChannelId: {upstreamID}}, map[string]*model.Task{upstreamID: &task}))
			require.NoError(t, model.DB.First(&task, task.ID).Error)
			require.EqualValues(t, model.TaskStatusSuccess, task.Status)

			for _, path := range []string{"/v1/videos/", "/v1/video/generations/"} {
				req = httptest.NewRequest(http.MethodGet, path+receipt.ID, nil)
				req.Header.Set("Authorization", "Bearer "+tokenKey)
				rec = httptest.NewRecorder()
				engine.ServeHTTP(rec, req)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				assert.Contains(t, rec.Body.String(), receipt.ID)
				assert.NotContains(t, rec.Body.String(), "provider.example")
				assert.NotContains(t, rec.Body.String(), upstreamID)
			}

			req = httptest.NewRequest(http.MethodGet, "/v1/videos/"+receipt.ID+"/content", nil)
			req.Header.Set("Authorization", "Bearer "+tokenKey)
			rec = httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.Equal(t, "generated video", rec.Body.String())
		})
	}

	t.Run("compatibility endpoint preserves uploaded references", func(t *testing.T) {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		for name, value := range map[string]string{"model": videoModel, "prompt": "sunset", "size": "16:9"} {
			require.NoError(t, writer.WriteField(name, value))
		}
		for _, name := range []string{"first.png", "second.png"} {
			part, err := writer.CreateFormFile("input_reference[]", name)
			require.NoError(t, err)
			_, err = io.WriteString(part, name)
			require.NoError(t, err)
		}
		require.NoError(t, writer.Close())
		req := httptest.NewRequest(http.MethodPost, "/v1/video/generations", &body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+tokenKey)
		req.Header.Set("Idempotency-Key", "reference-video-1")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Len(t, submissions, 1)
		actual := <-submissions
		assert.Equal(t, "reference-video-1", actual.key)
		assert.Equal(t, "16:9", actual.body["size"])
		assert.Equal(t, []string{"first.png", "second.png"}, actual.images)
	})

	t.Run("ambiguous idempotency key is rejected before submission", func(t *testing.T) {
		body := fmt.Sprintf(`{"model":%q,"prompt":"sunset","size":"16:9"}`, videoModel)
		req := httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(body))
		req.Header.Set("Content-Type", gin.MIMEJSON)
		req.Header.Set("Authorization", "Bearer "+tokenKey)
		req.Header.Add("Idempotency-Key", "first")
		req.Header.Add("Idempotency-Key", "second")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		assert.Empty(t, submissions)
	})
}

func TestScenoraVideoRoutes(t *testing.T) {
	const videoModel = "seedance-2.5-max"
	setupVideoPluginRoutes(t, videoModel)
	t.Setenv("SEEDANCE_VIDEO_DIR", t.TempDir())
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(k, v string) error { saved[k] = v; return nil }))
	t.Cleanup(func() { require.NoError(t, config.GlobalConfig.LoadFromDB(saved)) })
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.plugin_billing_expr": `{"scenora::seedance-2.5-max":"tier(\"cost\", u(\"credits\") * 0.002)"}`,
		"billing_setting.billing_mode":        `{"seedance-2.5-max":"tiered_expr"}`,
		"billing_setting.billing_expr":        `{"seedance-2.5-max":"tier(\"base\", u(\"credits\") * 0.001)"}`,
	}))

	var quotes, submitted, polls atomic.Int32
	keys := make(chan string, 4)
	uploads := make(chan string, 4)
	var retried atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer scenora-key", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", gin.MIMEJSON)
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/videos/quote", "POST /v1/videos/generations":
			var body map[string]any
			if !assert.NoError(t, common.DecodeJson(r.Body, &body)) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if r.URL.Path == "/v1/videos/quote" {
				quotes.Add(1)
				assert.Empty(t, r.Header.Get("Idempotency-Key"))
				assert.NotContains(t, body, "expected_price_units")
				assert.NotContains(t, body, "expected_pricing_revision")
				switch body["prompt"] {
				case "invalid":
					_, _ = io.WriteString(w, `{"price_units":-1,"pricing_revision":"bad"}`)
					return
				case "insufficient":
					_, _ = io.WriteString(w, `{"price_units":1250,"pricing_revision":"rev","sufficient":false}`)
					return
				case "redirect":
					http.Redirect(w, r, "/v1/videos/generations", http.StatusTemporaryRedirect)
					return
				}
				_, _ = io.WriteString(w, `{"price_units":1250,"pricing_revision":"rev","unit_scale":100,"sufficient":true}`)
			} else {
				assert.Equal(t, float64(1250), body["expected_price_units"])
				assert.Equal(t, "rev", body["expected_pricing_revision"])
				delete(body, "expected_price_units")
				delete(body, "expected_pricing_revision")
				keys <- r.Header.Get("Idempotency-Key")
				if submitted.Load() == 1 && !retried.Swap(true) {
					w.WriteHeader(http.StatusServiceUnavailable)
					_, _ = io.WriteString(w, `{"error":{"message":"retry this order"}}`)
				} else {
					w.WriteHeader(http.StatusAccepted)
					_, _ = fmt.Fprintf(w, `{"id":"private-%d","status":"queued","billing":"reserved"}`, submitted.Add(1))
				}
			}
			if refs, ok := body["reference_images"].([]any); ok && len(refs) == 2 {
				assert.Regexp(t, `^https://gateway\.example/v1/seedance-media/[a-zA-Z0-9]+\.png$`, refs[1])
				uploads <- fmt.Sprint(refs[1])
				body["reference_images"] = refs[:1]
			}
			assert.Equal(t, map[string]any{
				"model": "seedance-2.5-max-1080p", "prompt": "sunset", "duration": float64(8), "ratio": "9:16", "resolution": "1080p",
				"reference_images": []any{"https://example.com/a.png"}, "reference_videos": []any{"https://example.com/b.mp4"},
				"reference_audios": []any{"https://example.com/c.mp3"}, "image_mode": "omni_reference",
			}, body)
		case "GET /v1/videos/private-1":
			if polls.Add(1) == 1 {
				_, _ = io.WriteString(w, `{"id":"private-1","status":"needs_review","billing":"reserved"}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"private-1","status":"completed","duration":8,"ratio":"9:16","resolution":"1080p","download_url":"/v1/videos/private-1/content","price_units":1250}`)
		case "GET /v1/videos/private-1/content":
			assert.Equal(t, "1", r.URL.Query().Get("download"))
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = io.WriteString(w, "Scenora video")
		case "GET /v1/videos/private-2":
			_, _ = io.WriteString(w, `{"id":"private-2","status":"failed","error":"Reference expired","billing":"refunded"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	user := model.User{Username: "scenora-user", Group: "default", Status: common.UserStatusEnabled, Quota: 100000}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{
		UserId: user.Id, Key: "scenoratestkey", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true,
	}).Error)
	channel := model.Channel{
		Type: constant.ChannelTypeTaskPlugin, Name: "scenora", Key: "scenora-key", Models: videoModel, Group: "default",
		Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(upstream.URL + "/v1"),
		Setting:      common.GetPointer(`{"task_plugin_key":"scenora","disable_task_polling_sleep":true}`),
		ModelMapping: common.GetPointer(`{"seedance-2.5-max":"seedance-2.5-max-1080p"}`),
	}
	for _, priority := range []int64{10, 1} {
		ch := channel
		ch.Priority, ch.AutoBan = &priority, common.GetPointer(0)
		ch.Name = fmt.Sprintf("scenora-%d", priority)
		require.NoError(t, ch.Insert())
	}
	model.InitChannelCache()
	engine := gin.New()
	SetVideoRouter(engine)
	SetTaskPluginProtocolRouter(engine)
	SetTaskRouter(engine)
	request := func(method, path, contentType string, body io.Reader, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, body)
		req.Header.Set("Authorization", "Bearer scenoratestkey")
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "private-")
		assert.NotContains(t, rec.Body.String(), "price_units")
		return rec.Body.String()
	}
	for _, fields := range []string{`"seconds":0`, `"metadata":{"duration":31}`, `"n":2`, `"resolution":"4k"`, `"images":["data:image/png;base64,AAAA"]`} {
		data := `{"model":"seedance-2.5-max","prompt":"invalid",` + fields + "}"
		request(http.MethodPost, "/v1/videos", gin.MIMEJSON, strings.NewReader(data), http.StatusBadRequest)
	}
	assert.Zero(t, quotes.Load())
	for _, tc := range []struct {
		prompt string
		status int
	}{{"invalid", http.StatusBadGateway}, {"insufficient", http.StatusPaymentRequired}, {"redirect", http.StatusBadGateway}} {
		body := fmt.Sprintf(`{"model":"seedance-2.5-max","prompt":%q}`, tc.prompt)
		request(http.MethodPost, "/v1/videos", gin.MIMEJSON, strings.NewReader(body), tc.status)
	}
	require.Zero(t, submitted.Load())
	poll := func(id string) model.Task {
		t.Helper()
		var task model.Task
		require.NoError(t, model.DB.Where("task_id = ?", id).First(&task).Error)
		upstreamID := task.GetUpstreamTaskID()
		require.NoError(t, service.UpdateVideoTasks(t.Context(), task.Platform,
			map[int][]string{task.ChannelId: {upstreamID}}, map[string]*model.Task{upstreamID: &task}))
		require.NoError(t, model.DB.First(&task, task.ID).Error)
		return task
	}
	before := quotes.Load()
	input := `{"model":"seedance-2.5-max","prompt":"sunset","seconds":"8","size":"1080x1920",
		"input_reference":{"image_url":"https://example.com/a.png"},"video_refs":["https://example.com/b.mp4"],
		"metadata":{"reference_audios":["https://example.com/c.mp3"],"image_mode":"omni_reference","expected_price_units":1,"expected_pricing_revision":"spoof"}}`
	receipt := request(http.MethodPost, "/v1/videos", gin.MIMEJSON, strings.NewReader(input), http.StatusOK)
	require.Len(t, keys, 1)
	id := <-keys
	require.NotEmpty(t, id)
	require.Contains(t, receipt, `"id":"`+id+`"`)
	pending := poll(id)
	assert.EqualValues(t, model.TaskStatusInProgress, pending.Status)
	task := poll(id)
	require.EqualValues(t, model.TaskStatusSuccess, task.Status)
	assert.Equal(t, common.QuotaRound(12.5*0.001*common.QuotaPerUnit), task.Quota)
	openAI := request(http.MethodGet, "/v1/videos/"+id, "", nil, http.StatusOK)
	assert.Contains(t, openAI, `"status":"completed"`)
	assert.Contains(t, openAI, `"seconds":"8"`)
	assert.Contains(t, openAI, "/artifacts/video/content")
	legacy := request(http.MethodGet, "/v1/video/generations/"+id, "", nil, http.StatusOK)
	assert.Contains(t, legacy, "/v1/videos/"+id+"/content")
	assert.Equal(t, "Scenora video", request(http.MethodGet, "/v1/videos/"+id+"/content", "", nil, http.StatusOK))

	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	for name, value := range map[string]string{
		"model": videoModel, "prompt": "sunset", "duration": "8", "aspect_ratio": "9:16", "image_mode": "omni_reference",
		"images[]": "https://example.com/a.png", "videos": "https://example.com/b.mp4", "audios": "https://example.com/c.mp3",
	} {
		require.NoError(t, writer.WriteField(name, value))
	}
	part, err := writer.CreateFormFile("input_reference", "frame.png")
	require.NoError(t, err)
	require.NoError(t, png.Encode(part, image.NewRGBA(image.Rect(0, 0, 512, 512))))
	require.NoError(t, writer.Close())
	receipt = request(http.MethodPost, "/v1/video/generations", writer.FormDataContentType(), &form, http.StatusOK)
	require.Len(t, uploads, 3)
	quotedURL := <-uploads
	assert.Equal(t, quotedURL, <-uploads)
	assert.Equal(t, quotedURL, <-uploads)
	require.Len(t, keys, 2)
	second := <-keys
	assert.Equal(t, second, <-keys)
	require.NotEqual(t, id, second)
	assert.Contains(t, receipt, `"task_id":"`+second+`"`)
	failed := poll(second)
	require.EqualValues(t, model.TaskStatusFailure, failed.Status)
	assert.Equal(t, "Reference expired", failed.FailReason)
	assert.Equal(t, before+2, quotes.Load())
	var account model.User
	require.NoError(t, model.DB.First(&account, user.Id).Error)
	assert.Equal(t, user.Quota-task.Quota, account.Quota)
}

func TestManjuVideoRoutes(t *testing.T) {
	const videoModel = "seedance-2.5"
	setupVideoPluginRoutes(t, videoModel)
	require.NoError(t, model.ValidateModelPricing(videoModel, model.PricingValues{
		"billing_setting.billing_mode": "ratio", "ModelPrice": 0.001,
	}))
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Empty(t, r.Header.Get("Authorization"))
		assert.Equal(t, "fresh", r.URL.Query().Get("sig"))
		_, _ = io.WriteString(w, r.URL.Path)
	}))
	t.Cleanup(media.Close)
	submissions := make(chan map[string]any, 4)
	var submitted, polls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer manju-upstream-key", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", gin.MIMEJSON)
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/videos":
			assert.Contains(t, r.Header.Get("Content-Type"), gin.MIMEJSON)
			var body map[string]any
			if !assert.NoError(t, common.DecodeJson(r.Body, &body)) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			submissions <- body
			_, _ = fmt.Fprintf(w, `{"id":"private-%d","status":"queued","progress":0}`, submitted.Add(1))
		case "GET /v1/videos/private-1":
			switch polls.Add(1) {
			case 1:
				_, _ = io.WriteString(w, `{"id":"private-1","status":"in_progress","progress":42}`)
			case 2:
				_, _ = fmt.Fprintf(w, `{"id":"private-1","status":"completed","progress":100,"metadata":{"order":123},"url":"%s/old?exp=1&sig=expired","poster_url":"%s/poster?sig=fresh"}`, media.URL, media.URL)
			case 4:
				http.Redirect(w, r, media.URL+"/redirect", http.StatusFound)
			case 5:
				_, _ = fmt.Fprintf(w, `{"id":"other","status":"completed","url":"%s/wrong?sig=fresh"}`, media.URL)
			default:
				_, _ = fmt.Fprintf(w, `{"id":"private-1","status":"completed","url":"%s/video?exp=4102444800&sig=fresh"}`, media.URL)
			}
		case "GET /v1/videos/private-2":
			_, _ = io.WriteString(w, `{"id":"private-2","status":"failed","error":{"message":"Reference expired"}}`)
		case "GET /v1/videos/private-3":
			_, _ = fmt.Fprintf(w, `{"id":"private-3","status":"completed","url":"%s/video?sig=fresh"}`, media.URL)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	user := model.User{Username: "manju-user", Group: "default", Status: common.UserStatusEnabled, Quota: 100000}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{
		UserId: user.Id, Key: "manjutestkey", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true,
	}).Error)
	settings := `{"task_plugin_key":"manju","disable_task_polling_sleep":true}`
	channel := model.Channel{
		Type: constant.ChannelTypeTaskPlugin, Name: "manju", Key: "manju-upstream-key",
		Models: videoModel, Group: "default", Status: common.ChannelStatusEnabled, BaseURL: &upstream.URL, Setting: &settings,
	}
	require.NoError(t, model.DB.Create(&channel).Error)
	require.NoError(t, channel.AddAbilities(nil))
	model.InitChannelCache()
	engine := gin.New()
	SetVideoRouter(engine)
	SetTaskPluginProtocolRouter(engine)
	SetTaskRouter(engine)
	request := func(method, path, contentType string, body io.Reader, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, body)
		req.Header.Set("Authorization", "Bearer manjutestkey")
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "private-")
		assert.NotContains(t, rec.Body.String(), "sig=")
		return rec.Body.String()
	}
	for _, fields := range []string{`"seconds":3`, `"duration":31`, `"seconds":4.5`, `"n":2`, `"ratio":"auto"`,
		`"resolution":"4k"`, `"callback_url":"https://example.com"`, `"video_refs":["data:video/mp4;base64,AAAA"]`,
		`"input_reference":{"file_id":"file-unsupported"}`, `"metadata":{"__fileRef":"request_file:input_reference"}`} {
		body := `{"model":"seedance-2.5","prompt":"sunset",` + fields + "}"
		request(http.MethodPost, "/v1/videos", gin.MIMEJSON, strings.NewReader(body), http.StatusBadRequest)
	}
	request(http.MethodPost, "/v1/tasks/manju", gin.MIMEJSON,
		strings.NewReader(`{"model":"seedance-2.5","prompt":"sunset","seconds":31}`), http.StatusBadRequest)
	require.Empty(t, submissions)
	poll := func(receipt string) model.Task {
		t.Helper()
		var result struct{ ID string }
		require.NoError(t, common.UnmarshalJsonStr(receipt, &result))
		require.NotEmpty(t, result.ID)
		var task model.Task
		require.NoError(t, model.DB.Where("task_id = ?", result.ID).First(&task).Error)
		upstreamID := task.GetUpstreamTaskID()
		require.NoError(t, service.UpdateVideoTasks(t.Context(), task.Platform,
			map[int][]string{task.ChannelId: {upstreamID}}, map[string]*model.Task{upstreamID: &task}))
		require.NoError(t, model.DB.First(&task, task.ID).Error)
		return task
	}
	input := `{"model":"seedance-2.5","prompt":"一只橘猫在窗台上晒太阳","duration":30,"width":720,"height":1280,
		"input_reference":{"image_url":"https://example.com/a.png"},"images":["data:image/png;base64,Y2F0"],
		"video_refs":["https://example.com/b.mp4"],"audio_refs":["https://example.com/c.wav"],"metadata":{"order":123}}`
	receipt := request(http.MethodPost, "/v1/video/generations", gin.MIMEJSON, strings.NewReader(input), http.StatusOK)
	require.Len(t, submissions, 1)
	assert.Equal(t, map[string]any{
		"model": videoModel, "prompt": "一只橘猫在窗台上晒太阳", "seconds": float64(30), "ratio": "9:16", "resolution": "720p",
		"reference_images": []any{"https://example.com/a.png", "data:image/png;base64,Y2F0"}, "reference_videos": []any{"https://example.com/b.mp4"},
		"reference_audios": []any{"https://example.com/c.wav"}, "metadata": map[string]any{"order": float64(123)},
	}, <-submissions)
	pending := poll(receipt)
	assert.Equal(t, "42%", pending.Progress)
	assert.Contains(t, receipt, `"task_id":"`+pending.TaskID+`"`)
	task := poll(receipt)
	require.EqualValues(t, model.TaskStatusSuccess, task.Status)
	assert.Equal(t, common.QuotaFromFloat(common.QuotaPerUnit*0.001), task.Quota)
	openAI := request(http.MethodGet, "/v1/videos/"+task.TaskID, "", nil, http.StatusOK)
	assert.Contains(t, openAI, `"status":"completed"`)
	assert.Contains(t, openAI, `"order":123`)
	assert.Contains(t, openAI, "/artifacts/video/content")
	legacy := request(http.MethodGet, "/v1/video/generations/"+task.TaskID, "", nil, http.StatusOK)
	assert.Contains(t, legacy, "/v1/videos/"+task.TaskID+"/content")
	assert.Equal(t, "/poster", request(http.MethodGet, "/v1/tasks/"+task.TaskID+"/artifacts/poster/content", "", nil, http.StatusOK))
	assert.Equal(t, int32(2), polls.Load())
	assert.Equal(t, "/video", request(http.MethodGet, "/v1/videos/"+task.TaskID+"/content", "", nil, http.StatusOK))
	assert.Equal(t, int32(3), polls.Load())
	// A redirect or another task's media must never be served as this task's refreshed result.
	for range 2 {
		request(http.MethodGet, "/v1/tasks/"+task.TaskID+"/artifacts/video/content", "", nil, http.StatusInternalServerError)
	}
	assert.Equal(t, int32(5), polls.Load())

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for k, v := range map[string]string{"model": videoModel, "prompt": "sunset", "seconds": "4", "size": "1280x720"} {
		require.NoError(t, form.WriteField(k, v))
	}
	part, err := form.CreateFormFile("input_reference", "cat.png")
	require.NoError(t, err)
	_, err = io.WriteString(part, "cat")
	require.NoError(t, err)
	require.NoError(t, form.Close())
	receipt = request(http.MethodPost, "/v1/videos", form.FormDataContentType(), &body, http.StatusOK)
	require.Len(t, submissions, 1)
	assert.Equal(t, map[string]any{
		"model": videoModel, "prompt": "sunset", "seconds": float64(4), "ratio": "16:9", "resolution": "720p",
		"reference_images": []any{"data:image/png;base64,Y2F0"},
	}, <-submissions)
	failed := poll(receipt)
	require.EqualValues(t, model.TaskStatusFailure, failed.Status)
	assert.Equal(t, "Reference expired", failed.FailReason)
	assert.Contains(t, request(http.MethodGet, "/v1/videos/"+failed.TaskID, "", nil, http.StatusOK), `"status":"failed"`)
	var account model.User
	require.NoError(t, model.DB.First(&account, user.Id).Error)
	assert.Equal(t, user.Quota-task.Quota, account.Quota)

	// The visual editor's per-video expression must also charge one unit, even
	// when the legacy ModelPrice is still configured at a different price.
	const expr = `tier("base", u("video_count") * 0.002)`
	require.NoError(t, model.ValidateModelPricing(videoModel, model.PricingValues{
		"billing_setting.billing_mode": "tiered_expr", "billing_setting.billing_expr": expr,
	}))
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(k, v string) error { saved[k] = v; return nil }))
	t.Cleanup(func() { require.NoError(t, config.GlobalConfig.LoadFromDB(saved)) })
	encoded, err := common.Marshal(map[string]string{videoModel: expr})
	require.NoError(t, err)
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode": `{"seedance-2.5":"tiered_expr"}`, "billing_setting.billing_expr": string(encoded),
	}))
	receipt = request(http.MethodPost, "/v1/videos", gin.MIMEJSON,
		strings.NewReader(`{"model":"seedance-2.5","prompt":"sunset"}`), http.StatusOK)
	require.Len(t, submissions, 1)
	assert.Equal(t, float64(5), (<-submissions)["seconds"])
	expressionTask := poll(receipt)
	require.EqualValues(t, model.TaskStatusSuccess, expressionTask.Status)
	assert.Equal(t, common.QuotaFromFloat(common.QuotaPerUnit*0.002), expressionTask.Quota)
	require.NoError(t, model.DB.First(&account, user.Id).Error)
	assert.Equal(t, user.Quota-task.Quota-expressionTask.Quota, account.Quota)
}

func TestSeedanceMediaRouteServesOnlyOpaqueMediaFiles(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("SEEDANCE_VIDEO_DIR", directory)
	name := strings.Repeat("a", 32) + ".mp4"
	require.NoError(t, os.WriteFile(filepath.Join(directory, name), []byte("video-content"), 0600))
	imageName := strings.Repeat("b", 32) + ".png"
	require.NoError(t, os.WriteFile(filepath.Join(directory, imageName), []byte("image-content"), 0600))
	engine := gin.New()
	SetVideoRouter(engine)
	request := httptest.NewRequest(http.MethodGet, "/v1/seedance-media/"+name, nil)
	request.Header.Set("Range", "bytes=0-4")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	assert.Equal(t, http.StatusPartialContent, recorder.Code)
	assert.Equal(t, "video", recorder.Body.String())
	assert.Equal(t, "video/mp4", recorder.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", recorder.Header().Get("X-Content-Type-Options"))
	request = httptest.NewRequest(http.MethodGet, "/v1/seedance-media/"+imageName, nil)
	recorder = httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "image-content", recorder.Body.String())
	assert.Equal(t, "image/png", recorder.Header().Get("Content-Type"))
	request = httptest.NewRequest(http.MethodGet, "/v1/seedance-media/invalid.mp4", nil)
	recorder = httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	assert.Equal(t, http.StatusNotFound, recorder.Code)
}

func TestVideoContentRoutePreservesDashboardAndTokenAuthorization(t *testing.T) {
	f := setupVideoPluginE2E(t)
	var other model.User
	require.NoError(t, model.DB.Where("username = ?", "asset-e2e-other").First(&other).Error)
	otherSession, err := service.CreateLoginSession(other.Id, "password", "127.0.0.1", "video-content-test")
	require.NoError(t, err)
	for _, owner := range []model.User{f.user, other} {
		task := model.Task{TaskID: model.GenerateTaskID(), UserId: owner.Id, Platform: "54", Status: model.TaskStatusSuccess,
			PrivateData: model.TaskPrivateData{ResultURL: "data:video/mp4;base64,ZGF0YQ=="},
		}
		require.NoError(t, model.DB.Create(&task).Error)
		for _, tc := range []struct {
			name, credential string
			permitted        bool
		}{
			{"dashboard administrator", f.adminToken, true},
			{"administrator API token", "assete2euserkey", owner.Id == f.user.Id},
			{"dashboard common user", otherSession.AccessToken, owner.Id == other.Id},
			{"common API token", "assete2eotherkey", owner.Id == other.Id},
		} {
			t.Run(tc.name+"/"+owner.Username, func(t *testing.T) {
				status, headers, body := f.request(t, http.MethodGet, "/v1/videos/"+task.TaskID+"/content", tc.credential, nil)
				if tc.permitted {
					assert.Equal(t, http.StatusOK, status, string(body))
					assert.Equal(t, "data", string(body))
					assert.Contains(t, headers.Get("Content-Type"), "video/mp4")
				} else {
					assert.Equal(t, http.StatusNotFound, status, string(body))
					assert.NotEqual(t, "data", string(body))
				}
			})
		}
		status, _, _ := f.request(t, http.MethodGet, "/v1/videos/"+task.TaskID+"/content", "", nil)
		assert.Equal(t, http.StatusUnauthorized, status)
	}
}

func TestGetOpenAIVideoRouteRendersJimengTask(t *testing.T) {
	gin.SetMode(gin.TestMode)

	previousDB := model.DB
	previousDatabaseType := common.MainDatabaseType()
	previousLogDatabaseType := common.LogDatabaseType()
	previousSQLitePath := common.SQLitePath
	previousMasterNode := common.IsMasterNode
	previousRedisEnabled := common.RedisEnabled
	common.SQLitePath = t.TempDir() + "/router-video.db"
	common.IsMasterNode = false
	common.RedisEnabled = false
	t.Setenv("SQL_DSN", "")
	require.NoError(t, model.InitDB())
	database := model.DB
	require.NoError(t, database.AutoMigrate(&model.User{}, &model.Token{}, &model.Channel{}, &model.Task{}))
	t.Cleanup(func() {
		sqlDB, closeErr := database.DB()
		require.NoError(t, closeErr)
		require.NoError(t, sqlDB.Close())
		model.DB = previousDB
		common.SetDatabaseTypes(previousDatabaseType, previousLogDatabaseType)
		common.SQLitePath = previousSQLitePath
		common.IsMasterNode = previousMasterNode
		common.RedisEnabled = previousRedisEnabled
	})

	require.NoError(t, database.Create(&model.User{
		Id:          91,
		Username:    "jimeng-fetch-user",
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
		Quota:       100,
		Group:       "default",
		AuthVersion: 1,
	}).Error)
	require.NoError(t, database.Create(&model.Token{
		Id:             1,
		UserId:         91,
		Key:            "jimengfetch",
		Status:         common.TokenStatusEnabled,
		Name:           "jimeng fetch",
		ExpiredTime:    -1,
		UnlimitedQuota: true,
	}).Error)
	require.NoError(t, database.Create(&model.Channel{
		Id:     17,
		Type:   constant.ChannelTypeJimeng,
		Key:    "unused",
		Status: common.ChannelStatusEnabled,
		Name:   "jimeng fetch",
		Models: "jimeng_vgfm_t2v_l20",
		Group:  "default",
	}).Error)

	task := &model.Task{
		CreatedAt: 1710000000,
		UpdatedAt: 1710000060,
		TaskID:    "task_jimeng_public",
		Platform:  constant.TaskPlatform("jimeng"),
		UserId:    91,
		Group:     "default",
		ChannelId: 17,
		Status:    model.TaskStatusSuccess,
		Progress:  "100%",
		PrivateData: model.TaskPrivateData{
			ResultURL: "data:video/mp4;base64,ZGF0YQ==",
		},
	}
	task.SetData(map[string]any{
		"code": 10000,
		"data": map[string]any{
			"status":    "done",
			"task_id":   "jimeng-private-1",
			"video_url": "https://cdn.example/video.mp4",
		},
		"message": "success",
	})
	require.NoError(t, database.Create(task).Error)

	engine := gin.New()
	SetVideoRouter(engine)
	SetTaskPluginProtocolRouter(engine)
	request := httptest.NewRequest(http.MethodGet, "/v1/videos/task_jimeng_public", nil)
	request.Header.Set("Authorization", "Bearer sk-jimengfetch")
	recorder := httptest.NewRecorder()

	engine.ServeHTTP(recorder, request)

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var response struct {
		ID          string `json:"id"`
		Object      string `json:"object"`
		Status      string `json:"status"`
		Progress    int    `json:"progress"`
		CreatedAt   int64  `json:"created_at"`
		CompletedAt int64  `json:"completed_at"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.Equal(t, "task_jimeng_public", response.ID)
	assert.Equal(t, "video", response.Object)
	assert.Equal(t, "completed", response.Status)
	assert.Equal(t, 100, response.Progress)
	assert.Equal(t, int64(1710000000), response.CreatedAt)
	assert.Equal(t, int64(1710000060), response.CompletedAt)
	assert.NotContains(t, recorder.Body.String(), "cdn.example")
	assert.NotContains(t, recorder.Body.String(), "jimeng-private-1")

	for _, testCase := range []struct {
		name          string
		authorization string
		query         string
		wantStatus    int
	}{
		{name: "missing credential rejected", wantStatus: http.StatusUnauthorized},
		{name: "access rejected", query: "?access=not-a-video-credential", wantStatus: http.StatusUnauthorized},
		{name: "bearer accepted", authorization: "Bearer sk-jimengfetch", wantStatus: http.StatusOK},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			request := httptest.NewRequest(
				http.MethodGet,
				"/v1/videos/task_jimeng_public/content"+testCase.query,
				nil,
			)
			if testCase.authorization != "" {
				request.Header.Set("Authorization", testCase.authorization)
			}
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)
			assert.Equal(t, testCase.wantStatus, recorder.Code, recorder.Body.String())
			if testCase.wantStatus == http.StatusOK {
				assert.Equal(t, "data", recorder.Body.String())
			}
		})
	}
}

func TestGetOpenAIVideoRouteHandsNativeXAITaskToPluginQuery(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}, &model.Task{}))
	require.NoError(t, model.DB.Create(&model.User{Id: 92, Username: "xai-fetch-user", Status: common.UserStatusEnabled, Group: "default", Quota: 100}).Error)
	require.NoError(t, model.DB.Create(&model.Token{UserId: 92, Key: "xaifetch", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)
	for taskID, requestPath := range map[string]string{"task_xai_native": "/v1/videos/generations", "task_xai_pinned": "/xai/v1/videos/generations", "task_xai_openai": "/v1/videos"} {
		task := &model.Task{
			CreatedAt:  1710000000,
			UpdatedAt:  1710000060,
			TaskID:     taskID,
			Platform:   constant.TaskPlatform("xai"),
			UserId:     92,
			Group:      "default",
			Status:     model.TaskStatusSuccess,
			Progress:   "100%",
			Properties: model.Properties{OriginModelName: "grok-imagine-video"},
			PrivateData: model.TaskPrivateData{
				UpstreamTaskID: "xai-private-1",
				Execution: &model.TaskExecutionSnapshot{
					RequestPath: requestPath,
					TaskPlugin:  &model.TaskPluginSnapshot{Key: "xai"},
				},
			},
		}
		task.SetData(map[string]any{
			"request_id": "xai-private-1",
			"status":     "done",
			"model":      "grok-imagine-video",
			"video":      map[string]any{"url": "https://cdn.example/xai.mp4", "duration": 8},
		})
		require.NoError(t, model.DB.Create(task).Error)
	}

	engine := gin.New()
	SetVideoRouter(engine)
	SetTaskPluginProtocolRouter(engine)
	source, err := plugins.Source("xai")
	require.NoError(t, err)
	registry := jsplugin.NewRegistry()
	_, err = registry.RegisterFactory(source, jsplugin.Options{Key: "xai"})
	require.NoError(t, err)
	require.NoError(t, registry.SetGenerationPreparer(newPluginGenerationBuilder(engine.Routes(), nil, productionPluginRouteHandlers).prepare))
	require.Empty(t, registry.RoutingErrors())
	previousRegistry := defaultPluginDispatcher.registry
	defaultPluginDispatcher.registry = registry
	t.Cleanup(func() { defaultPluginDispatcher.registry = previousRegistry })

	for _, testCase := range []struct {
		taskID     string
		wantStatus string
		wantObject any
	}{
		// Submitted on the xAI route: xAI's own query response.
		{taskID: "task_xai_native", wantStatus: "done"},
		// The same under /xai.
		{taskID: "task_xai_pinned", wantStatus: "done"},
		// Submitted through POST /v1/videos: the OpenAI video object.
		{taskID: "task_xai_openai", wantStatus: "completed", wantObject: "video"},
	} {
		t.Run(testCase.taskID, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/v1/videos/"+testCase.taskID, nil)
			request.Header.Set("Authorization", "Bearer sk-xaifetch")
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)

			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			var response map[string]any
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			assert.Equal(t, testCase.wantStatus, response["status"])
			assert.Equal(t, testCase.wantObject, response["object"])
			assert.NotContains(t, recorder.Body.String(), "xai-private-1")
		})
	}
}
