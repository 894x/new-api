package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"

	"github.com/gin-gonic/gin"
)

func SetVideoRouter(router *gin.Engine) {
	for _, protocol := range pluginruntime.HostProtocols() {
		if protocol.TaskResponseFormat != "" || protocol.Name == pluginruntime.ProtocolVideoGenerations {
			registerTaskPluginProtocol(router, protocol)
		}
	}
	router.GET("/v1/seedance-media/:name", controller.SeedanceMediaContent)
	router.HEAD("/v1/seedance-media/:name", controller.SeedanceMediaContent)

	miniMaxVideoV2Router := router.Group("/v2")
	miniMaxVideoV2Router.Use(middleware.RouteTag("relay"))
	miniMaxVideoV2Router.Use(middleware.MiniMaxVideoV2RequestConvert(), middleware.TokenAuth(), middleware.AssetLibraryRouting(), middleware.Distribute())
	{
		miniMaxVideoV2Router.POST("/video_generation", controller.RelayTask)
		miniMaxVideoV2Router.GET("/query/video_generation/:task_id", controller.RelayTaskFetch)
	}

	doubaoVideoRouter := router.Group("/api/v3/contents/generations")
	doubaoVideoRouter.Use(middleware.RouteTag("relay"))
	doubaoVideoRouter.Use(middleware.TokenAuth(), middleware.DoubaoVideoRequestConvert(), middleware.AssetLibraryRouting(), middleware.Distribute())
	{
		doubaoVideoRouter.POST("/tasks", controller.RelayTask)
		doubaoVideoRouter.GET("/tasks/:task_id", controller.RelayTaskFetch)
	}

	videoV1Router := router.Group("/v1")
	videoV1Router.Use(middleware.RouteTag("relay"))
	videoV1Router.Use(middleware.TokenAuth(), middleware.AssetLibraryRouting(), middleware.Distribute())
	{
		videoV1Router.POST("/videos/:video_id/remix", controller.RelayTask)
	}
}
