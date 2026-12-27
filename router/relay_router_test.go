package router

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/plugins"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	sqlmysql "github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestListModelsSupportsOpenAIAndGeminiAuthentication(t *testing.T) {
	setupRelayRouterTestDB(t)

	user := model.User{
		Username: "models-user",
		Status:   common.UserStatusEnabled,
		Group:    "default",
		Quota:    100,
	}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{
		UserId:         user.Id,
		Key:            "modelstestkey",
		Status:         common.TokenStatusEnabled,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
	}).Error)

	engine := gin.New()
	SetRelayRouter(engine)

	tests := []struct {
		name           string
		path           string
		headerName     string
		expectedObject string
		expectedField  string
	}{
		{
			name:           "OpenAI bearer token",
			path:           "/v1/models",
			headerName:     "Authorization",
			expectedObject: "list",
			expectedField:  "data",
		},
		{
			name:          "Gemini API key header",
			path:          "/v1/models",
			headerName:    "x-goog-api-key",
			expectedField: "models",
		},
		{
			name:          "Gemini API key query",
			path:          "/v1/models?key=modelstestkey",
			expectedField: "models",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, test.path, nil)
			if test.headerName != "" {
				value := "modelstestkey"
				if test.headerName == "Authorization" {
					value = "Bearer " + value
				}
				request.Header.Set(test.headerName, value)
			}

			engine.ServeHTTP(recorder, request)

			require.Equal(t, http.StatusOK, recorder.Code)
			var payload map[string]any
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
			assert.Contains(t, payload, test.expectedField)
			assert.NotContains(t, payload, "error")
			if test.expectedObject != "" {
				assert.Equal(t, test.expectedObject, payload["object"])
			}
		})
	}
}

func TestGeminiRelayHandsLongRunningPredictionToPluginRoute(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, i18n.Init())
	user := model.User{Username: "veo-user", Status: common.UserStatusEnabled, Group: "default", Quota: 100}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{UserId: user.Id, Key: "veotestkey", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)

	engine := gin.New()
	SetRelayRouter(engine)
	source, err := plugins.Source("google")
	require.NoError(t, err)
	registry := jsplugin.NewRegistry()
	_, err = registry.RegisterFactory(source, jsplugin.Options{Key: "google"})
	require.NoError(t, err)
	// The plugin route authenticates as in production, then names itself.
	handlers := func(generation *jsplugin.RoutingGeneration, group jsplugin.RouteGroup) []gin.HandlerFunc {
		production := productionPluginRouteHandlers(generation, group)
		return []gin.HandlerFunc{production[0], production[1], production[2], func(c *gin.Context) {
			c.String(http.StatusOK, "plugin %s for user %d", group.Bindings[0].Plugin.Meta.Key, c.GetInt("id"))
		}}
	}
	require.NoError(t, registry.SetGenerationPreparer(newPluginGenerationBuilder(engine.Routes(), nil, handlers).prepare))
	require.Empty(t, registry.RoutingErrors())
	previousRegistry := defaultPluginDispatcher.registry
	defaultPluginDispatcher.registry = registry
	t.Cleanup(func() { defaultPluginDispatcher.registry = previousRegistry })
	engine.NoRoute(defaultPluginDispatcher.dispatch)

	for _, testCase := range []struct {
		method   string
		path     string
		toPlugin bool
	}{
		{method: http.MethodPost, path: "/v1beta/models/veo-3.1-generate-preview:predictLongRunning", toPlugin: true},
		{method: http.MethodGet, path: "/v1beta/models/veo-3.1-generate-preview/operations/task_sample", toPlugin: true},
		{method: http.MethodPost, path: "/v1beta/models/gemini-2.5-flash:generateContent"},
	} {
		t.Run(testCase.path, func(t *testing.T) {
			request := httptest.NewRequest(testCase.method, testCase.path, strings.NewReader(`{}`))
			request.Header.Set("x-goog-api-key", "veotestkey")
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)

			if testCase.toPlugin {
				assert.Equal(t, fmt.Sprintf("plugin google for user %d", user.Id), recorder.Body.String())
				return
			}
			// The relay looks for a Gemini channel serving the model; there is none.
			assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
			assert.Contains(t, recorder.Body.String(), `"code":"request_failed"`)
		})
	}
}

func TestChatCompletionsSessionAndAPIKey(t *testing.T) {
	setupModelSpecialRatioE2E(t)
	require.NoError(t, i18n.Init())
	require.NoError(t, model.DB.AutoMigrate(&model.UserSession{}))
	require.NoError(t, model.MigrateGrossProfit(model.DB))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"playground-chat":0.1}`))
	user := model.User{
		Username: "playground-user", Role: common.RoleCommonUser, Status: common.UserStatusEnabled,
		AuthVersion: 1, Group: "pool-b", Quota: 10000, AccessToken: common.GetPointer("dashboardpat"),
	}
	require.NoError(t, model.DB.Create(&user).Error)
	session, err := service.CreateLoginSession(user.Id, "password", "127.0.0.1", "test")
	require.NoError(t, err)
	key := model.Token{
		UserId: user.Id, Key: "chatclientkey", Name: "client", Group: "pool-a",
		Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: 10000,
		ModelLimitsEnabled: true, ModelLimits: "playground-chat",
	}
	require.NoError(t, model.DB.Create(&key).Error)

	const path = "/v1/chat/completions"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, path, r.URL.Path)
		assert.Empty(t, r.Header.Get("Cookie"))
		assert.False(t, strings.Contains(r.Header.Get("Authorization"), session.AccessToken))
		var body map[string]any
		if !assert.NoError(t, common.DecodeJson(r.Body, &body)) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		assert.Equal(t, "playground-chat", body["model"])
		assert.NotContains(t, body, "group")
		if body["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: "+`{"id":"chatcmpl-test","object":"chat.completion.chunk","model":"playground-chat","choices":[{"index":0,"delta":{"content":"ok"}}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`+"\n\ndata: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"chatcmpl-test","object":"chat.completion","model":"playground-chat","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`)
	}))
	t.Cleanup(upstream.Close)
	channel := model.Channel{
		Type: constant.ChannelTypeAdvancedCustom, Name: "v1-only", Key: "upstream-key", Status: common.ChannelStatusEnabled,
		BaseURL: &upstream.URL, Models: "playground-chat", Group: "pool-a",
		OtherSettings: `{"advanced_custom":{"advanced_routes":[{"incoming_path":"/v1/chat/completions","upstream_path":"/v1/chat/completions","pass_through_body_enabled":true}]}}`,
	}
	require.NoError(t, model.DB.Create(&channel).Error)
	require.NoError(t, channel.AddAbilities(nil))
	model.InitChannelCache()
	engine := gin.New()
	SetRelayRouter(engine)
	send := func(endpoint, credential, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, endpoint, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "browser", Value: "private"})
		if credential != "" {
			req.Header.Set("Authorization", "Bearer "+credential)
		}
		resp := httptest.NewRecorder()
		engine.ServeHTTP(resp, req)
		return resp
	}
	const chat = `{"model":"playground-chat","messages":[{"role":"user","content":"hello"}]}`
	const browser = `{"model":"playground-chat","group":"pool-a","messages":[{"role":"user","content":"hello"}]}`
	for _, tc := range []struct{ credential, body, want string }{
		{session.AccessToken, browser, "ok"},
		{session.AccessToken, strings.Replace(browser, "{", `{"stream":true,`, 1), "[DONE]"},
		{key.Key, chat, "ok"},
	} {
		resp := send(path, tc.credential, tc.body)
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		assert.Contains(t, resp.Body.String(), tc.want)
	}
	var logs []model.Log
	require.NoError(t, model.DB.Where("type = ?", model.LogTypeConsume).Order("id").Find(&logs).Error)
	require.Len(t, logs, 3)
	for i, log := range logs {
		assert.Equal(t, "pool-a", log.Group)
		assert.Equal(t, channel.Id, log.ChannelId)
		assert.Equal(t, 200, log.Quota)
		if i < 2 {
			assert.Zero(t, log.TokenId)
			assert.Equal(t, "playground-pool-a", log.TokenName)
		} else {
			assert.Equal(t, key.Id, log.TokenId)
		}
	}
	assert.Equal(t, http.StatusForbidden, send(path, session.AccessToken, strings.Replace(browser, "pool-a", "private", 1)).Code)
	assert.Equal(t, http.StatusBadRequest, send(path, session.AccessToken, `{"model":"playground-chat","group":"pool-a","group":"private"}`).Code)
	assert.Equal(t, http.StatusForbidden, send(path, key.Key, `{"model":"forbidden","group":"pool-a","is_playground":true}`).Code)
	assert.Equal(t, http.StatusUnauthorized, send(path, "", browser).Code)
	assert.Equal(t, http.StatusUnauthorized, send(path, *user.AccessToken, browser).Code)
	assert.Equal(t, http.StatusUnauthorized, send("/v1/completions", session.AccessToken, browser).Code)
	assert.Equal(t, http.StatusUnauthorized, send(path, session.AccessToken+"x", browser).Code)
	revoked, err := model.RevokeUserSession(user.Id, session.Session.SID, "logout")
	require.NoError(t, err)
	require.True(t, revoked)
	assert.Equal(t, http.StatusUnauthorized, send(path, session.AccessToken, browser).Code)
	expired, err := service.CreateLoginSession(user.Id, "password", "127.0.0.1", "expired")
	require.NoError(t, err)
	require.NoError(t, model.DB.Model(&model.UserSession{}).Where("sid = ?", expired.Session.SID).Update("expires_at", time.Now().Add(-time.Minute).Unix()).Error)
	assert.Equal(t, http.StatusUnauthorized, send(path, expired.AccessToken, browser).Code)
	require.NoError(t, model.DB.First(&user, user.Id).Error)
	require.NoError(t, model.DB.First(&key, key.Id).Error)
	assert.Equal(t, 9400, user.Quota)
	assert.Equal(t, 9800, key.RemainQuota)
}

func TestRelayRouterDisablesClaudeTokenCountingEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	SetRelayRouter(engine)

	for _, route := range engine.Routes() {
		assert.False(t, route.Method == http.MethodPost && route.Path == "/v1/messages/count_tokens")
	}
}

func setupRelayRouterTestDB(t *testing.T) func(*testing.T) {
	t.Helper()

	gin.SetMode(gin.TestMode)
	originalIsMasterNode := common.IsMasterNode
	originalRedisEnabled := common.RedisEnabled
	originalSQLitePath := common.SQLitePath
	originalMainDatabaseType := common.MainDatabaseType()
	originalLogDatabaseType := common.LogDatabaseType()
	originalSQLDSN, hadSQLDSN := os.LookupEnv("SQL_DSN")

	common.IsMasterNode = false
	common.RedisEnabled = false
	common.SQLitePath = fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	testDSN := "local"
	if dialect := os.Getenv("TEST_RELAY_DIALECT"); dialect != "" && dialect != "sqlite" {
		name := fmt.Sprintf("newapi_discount_relay_%d", time.Now().UnixNano())
		var driver gorm.Dialector
		switch dialect {
		case "mysql":
			dsn := os.Getenv("TEST_MYSQL_DSN")
			require.NotEmpty(t, dsn)
			parsed, err := sqlmysql.ParseDSN(dsn)
			require.NoError(t, err)
			require.Equal(t, "tcp", parsed.Net)
			host, _, err := net.SplitHostPort(parsed.Addr)
			require.NoError(t, err)
			require.True(t, net.ParseIP(host).IsLoopback(), "external relay tests require a disposable loopback instance")
			driver = mysql.Open(dsn)
			parsed.DBName = name
			testDSN = parsed.FormatDSN()
		case "postgres":
			dsn := os.Getenv("TEST_POSTGRES_DSN")
			require.NotEmpty(t, dsn)
			parsed, err := url.Parse(dsn)
			require.NoError(t, err)
			require.True(t, net.ParseIP(parsed.Hostname()).IsLoopback(), "external relay tests require a disposable loopback instance")
			driver = postgres.Open(dsn)
			parsed.Path = "/" + name
			testDSN = parsed.String()
		default:
			t.Fatalf("unsupported relay test dialect: %s", dialect)
		}
		admin, err := gorm.Open(driver, &gorm.Config{})
		require.NoError(t, err)
		create := "CREATE DATABASE " + name
		if dialect == "mysql" {
			create += " CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"
		}
		require.NoError(t, admin.Exec(create).Error)
		// Only the newly created, task-owned database is removed. Register this
		// before connection cleanup so refunds finish and connections close first.
		t.Cleanup(func() {
			assert.NoError(t, admin.Exec("DROP DATABASE "+name).Error)
			connection, err := admin.DB()
			require.NoError(t, err)
			assert.NoError(t, connection.Close())
		})
	}
	require.NoError(t, os.Setenv("SQL_DSN", testDSN))
	require.NoError(t, model.InitDB())
	model.LOG_DB = model.DB
	require.NoError(t, model.DB.AutoMigrate(
		&model.User{},
		&model.Token{},
		&model.Ability{},
		&model.UserChannelRoutingOverride{},
		&model.UserGroupChannelRoutingOverride{}, &model.UserRoutingStrategy{},
		&model.ModelRoutingPool{},
		&model.RoutingServiceType{}, &model.RoutingServiceTypePool{}, &model.UserRoutingServiceType{}, &model.VideoRoutingPool{}, &model.VideoRouteAttempt{},
		&model.BillingAdmissionReserveOperation{},
		&model.BillingRefundOperation{},
	))
	testDB := model.DB
	versionQuery := "SELECT version()"
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		versionQuery = "SELECT sqlite_version()"
	}
	var version string
	require.NoError(t, testDB.Raw(versionQuery).Scan(&version).Error)
	t.Logf("relay database: %s %s", common.MainDatabaseType(), version)
	var completedRefundReads sync.Map
	const refundCallback = "test:relay_refund_final_read"
	// Status persistence precedes the reconciler's final read. Observe that
	// read so cleanup cannot close the database while it is still needed.
	require.NoError(t, testDB.Callback().Query().After("gorm:query").Register(refundCallback, func(tx *gorm.DB) {
		operation, ok := tx.Statement.Dest.(*model.BillingRefundOperation)
		if tx.Error == nil && ok && operation.Status == model.BillingRefundStatusApplied {
			completedRefundReads.Store(operation.OperationID, true)
		}
	}))
	waitForRefunds := func(t *testing.T) {
		t.Helper()
		require.EventuallyWithT(t, func(collect *assert.CollectT) {
			var refunds []model.BillingRefundOperation
			if !assert.NoError(collect, testDB.Find(&refunds).Error) {
				return
			}
			for _, refund := range refunds {
				assert.Equal(collect, model.BillingRefundStatusApplied, refund.Status, "refund %s", refund.OperationID)
				_, observed := completedRefundReads.Load(refund.OperationID)
				assert.True(collect, observed, "refund %s has not finished its database work", refund.OperationID)
			}
		}, 3*time.Second, 5*time.Millisecond)
	}

	t.Cleanup(func() {
		waitForRefunds(t)
		require.NoError(t, testDB.Callback().Query().Remove(refundCallback))
		if sqlDB, err := testDB.DB(); err == nil {
			_ = sqlDB.Close()
		}
		common.IsMasterNode = originalIsMasterNode
		common.RedisEnabled = originalRedisEnabled
		common.SQLitePath = originalSQLitePath
		common.SetDatabaseTypes(originalMainDatabaseType, originalLogDatabaseType)
		if hadSQLDSN {
			require.NoError(t, os.Setenv("SQL_DSN", originalSQLDSN))
		} else {
			require.NoError(t, os.Unsetenv("SQL_DSN"))
		}
	})
	return waitForRefunds
}
