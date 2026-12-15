package middleware

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestRejectAssetURIsBlocksAccountAndProviderReferences(t *testing.T) {
	for _, uri := range []string{
		"asset://asset-na-0123456789abcdef0123456789abcdef",
		"asset://Asset-upstream-owned-by-another-user",
		"ASSET://Asset-upstream-owned-by-another-user",
		" asset://Asset-upstream-owned-by-another-user ",
	} {
		t.Run(uri, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			body := fmt.Sprintf(`{"content":[{"image_url":{"url":%q}}]}`, uri)
			ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v3/contents/generations/tasks", io.NopCloser(strings.NewReader(body)))
			ctx.Request.Header.Set("Content-Type", "application/json")

			RejectAssetURIs()(ctx)

			assert.True(t, ctx.IsAborted())
			assert.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.Contains(t, recorder.Body.String(), `"code":"request_failed"`)
			assert.NotContains(t, recorder.Body.String(), "use an account asset ID")
		})
	}
}

func TestRejectAssetURIsPassesThroughMultipartVideoRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader("multipart-body"))
	ctx.Request.Header.Set("Content-Type", "multipart/form-data; boundary=test-boundary")

	RejectAssetURIs()(ctx)

	assert.False(t, ctx.IsAborted())
}
