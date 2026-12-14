package controller

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetHomePageContentIncludesBusinessContactConfiguration(t *testing.T) {
	gin.SetMode(gin.TestMode)

	common.OptionMapRWMutex.Lock()
	previousOptions := common.OptionMap
	common.OptionMap = map[string]string{
		"HomePageContent":       "welcome",
		"HomePageTemplate":      "business",
		"BusinessContactEmail":  "business@example.com",
		"BusinessContactQRCode": "https://example.com/contact.png",
	}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previousOptions
		common.OptionMapRWMutex.Unlock()
	})

	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(http.MethodGet, "/api/home_page_content", nil)

	GetHomePageContent(context)

	require.Equal(t, http.StatusOK, recorder.Code)
	var response map[string]any
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.Equal(t, "business@example.com", response["business_contact_email"])
	assert.Equal(t, "https://example.com/contact.png", response["business_contact_qr_code"])
}

func TestFriendLinksStatusAndIcons(t *testing.T) {
	var icon bytes.Buffer
	require.NoError(t, png.Encode(&icon, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	upload := "data:image/png;base64," + base64.StdEncoding.EncodeToString(icon.Bytes())
	raw, err := common.Marshal([]friendLink{
		{URL: " https://one.example/a ", Tooltip: " One ", IconURL: upload},
		{URL: "http://two.example", Tooltip: "Two", IconURL: "https://two.example/i.png"},
	})
	require.NoError(t, err)
	common.OptionMapRWMutex.Lock()
	previous := common.OptionMap
	common.OptionMap = map[string]string{"FriendLinks": string(raw)}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previous
		common.OptionMapRWMutex.Unlock()
	})
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	GetStatus(ctx)
	var response struct {
		Data struct {
			Links []friendLink `json:"friend_links"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	links := response.Data.Links
	require.Len(t, links, 2)
	assert.Equal(t, "https://one.example/a", links[0].URL)
	assert.Equal(t, "One", links[0].Tooltip)
	assert.NotContains(t, recorder.Body.String(), "base64")
	assert.Equal(t, "https://two.example/i.png", links[1].IconURL)
	require.Regexp(t, "^/api/friend-icons/[0-9a-f]{64}$", links[0].IconURL)
	router := gin.New()
	router.GET("/api/friend-icons/:hash", GetFriendIcon)
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, links[0].IconURL, nil))
	assert.Equal(t, "image/png", recorder.Header().Get("Content-Type"))
	assert.Equal(t, icon.Bytes(), recorder.Body.Bytes())
	common.OptionMapRWMutex.Lock()
	common.OptionMap["FriendLinks"] = "[]"
	common.OptionMapRWMutex.Unlock()
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, links[0].IconURL, nil))
	assert.Equal(t, http.StatusNotFound, recorder.Code)
}

func TestFriendLinksRejectInvalidOptions(t *testing.T) {
	const valid = `{"url":"https://one.example","tooltip":"One","icon_url":"https://one.example/icon.png"}`
	for name, value := range map[string]string{
		"invalid JSON":  "{",
		"null":          "null",
		"too many":      "[" + strings.Repeat(valid+",", 12) + valid + "]",
		"script":        "[" + strings.Replace(valid, "https://one.example", "javascript:alert(1)", 1) + "]",
		"credentials":   "[" + strings.Replace(valid, "one.example", "user@one.example", 1) + "]",
		"long label":    "[" + strings.Replace(valid, "One", strings.Repeat("长", 81), 1) + "]",
		"insecure icon": "[" + strings.Replace(valid, "https://one.example/icon.png", "http://one.example/i", 1) + "]",
		"fake image":    "[" + strings.Replace(valid, "https://one.example/icon.png", "data:image/png;base64,YWJj", 1) + "]",
	} {
		t.Run(name, func(t *testing.T) {
			body, err := common.Marshal(map[string]string{"key": "FriendLinks", "value": value})
			require.NoError(t, err)
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodPut, "/api/option/", bytes.NewReader(body))
			UpdateOption(ctx)
			var result map[string]any
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &result))
			assert.Equal(t, false, result["success"])
			assert.NotEmpty(t, result["message"])
		})
	}
}
