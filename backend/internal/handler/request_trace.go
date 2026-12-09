package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/new-api-tools/backend/internal/service"
)

// RegisterRequestTraceRoutes 注册 /api/request-trace 路由。
func RegisterRequestTraceRoutes(r *gin.RouterGroup) {
	g := r.Group("/request-trace")
	{
		g.GET("/search", SearchRequestTrace)
		g.GET("/recent", ListRecentTraces)
	}
}

// GET /api/request-trace/search?request_id=xxx 或 ?upstream_request_id=xxx 或 ?log_id=123
func SearchRequestTrace(c *gin.Context) {
	params := service.TraceParams{
		RequestID:         strings.TrimSpace(c.Query("request_id")),
		UpstreamRequestID: strings.TrimSpace(c.Query("upstream_request_id")),
		LogID:             parseInt64Query(c, "log_id"),
	}

	data, err := service.NewRequestTraceService().Trace(params)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "TRACE_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// GET /api/request-trace/recent
func ListRecentTraces(c *gin.Context) {
	params := service.RecentParams{
		UserID:    parseInt64Query(c, "user_id"),
		ModelName: strings.TrimSpace(c.Query("model")),
		IP:        strings.TrimSpace(c.Query("ip")),
		OnlyError: c.Query("only_error") == "true",
		Limit:     parseLimit(c, 50, 200),
	}
	params.StartTime, params.EndTime = parseTimeRange(c)

	data, err := service.NewRequestTraceService().ListRecent(params)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "TRACE_RECENT_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}
