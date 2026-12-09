package handler

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/new-api-tools/backend/internal/service"
)

// RegisterRequestAnomalyRoutes 注册 /api/risk/anomalies 路由。
func RegisterRequestAnomalyRoutes(r *gin.RouterGroup) {
	g := r.Group("/risk/anomalies")
	{
		g.GET("/retry-storms", GetRetryStorms)
		g.GET("/channel-failures", GetChannelFailures)
		g.GET("/cache-anomalies", GetCacheAnomalies)
	}
}

// GET /api/risk/anomalies/retry-storms?days=1&min_logs=3&limit=50
func GetRetryStorms(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "1"))
	minLogs, _ := strconv.Atoi(c.DefaultQuery("min_logs", "3"))
	limit := parseLimit(c, 50, 200)

	data, err := service.NewRequestAnomalyService().GetRetryStorms(days, minLogs, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "RETRY_STORMS_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// GET /api/risk/anomalies/channel-failures?days=1&min_requests=10&limit=20
func GetChannelFailures(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "1"))
	minRequests, _ := strconv.Atoi(c.DefaultQuery("min_requests", "10"))
	limit := parseLimit(c, 20, 200)

	data, err := service.NewRequestAnomalyService().GetChannelFailures(days, minRequests, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "CHANNEL_FAILURES_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// GET /api/risk/anomalies/cache-anomalies?days=7&limit=20
func GetCacheAnomalies(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	limit := parseLimit(c, 20, 200)

	data, err := service.NewRequestAnomalyService().GetCacheAnomalies(days, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "CACHE_ANOMALIES_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}
