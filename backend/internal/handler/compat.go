package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/new-api-tools/backend/internal/service"
)

// RegisterCompatRoutes 注册 /api/system/compat 路由（上游版本 + 结构能力矩阵）。
func RegisterCompatRoutes(r *gin.RouterGroup) {
	g := r.Group("/system")
	{
		g.GET("/compat", GetCompatStatus)
		g.POST("/compat/refresh", RefreshCompatStatus)
	}
}

// GET /api/system/compat?refresh=true
func GetCompatStatus(c *gin.Context) {
	refresh := c.Query("refresh") == "true"
	data := service.NewCompatService().Get(refresh)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// POST /api/system/compat/refresh
func RefreshCompatStatus(c *gin.Context) {
	data := service.NewCompatService().Get(true)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data, "message": "结构探测已刷新"})
}
