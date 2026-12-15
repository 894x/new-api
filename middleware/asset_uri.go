package middleware

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// RejectAssetURIs prevents references to private provider resources from
// reaching an upstream account shared by multiple callers.
func RejectAssetURIs() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodPost {
			c.Next()
			return
		}
		if !strings.HasPrefix(c.GetHeader("Content-Type"), gin.MIMEJSON) {
			c.Next()
			return
		}

		var request any
		if err := common.UnmarshalBodyReusable(c, &request); err != nil {
			abortWithOpenAiMessage(c, http.StatusBadRequest, "Invalid request body")
			return
		}
		if err := service.RejectAssetReferences(request); err != nil {
			abortWithOpenAiMessage(c, http.StatusBadRequest, err.Error())
			return
		}
		c.Next()
	}
}
