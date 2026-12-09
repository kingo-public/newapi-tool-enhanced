package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/new-api-tools/backend/internal/service"
)

// RegisterCacheInsightsRoutes 注册 /api/cache-insights 路由。
func RegisterCacheInsightsRoutes(r *gin.RouterGroup) {
	g := r.Group("/cache-insights")
	{
		g.GET("/overview", GetCacheOverview)
		g.GET("/breakdown", GetCacheBreakdown)
		g.GET("/trend", GetCacheTrend)
	}
}

// GET /api/cache-insights/overview?days=7
func GetCacheOverview(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	noCache := c.Query("no_cache") == "true"

	data, err := service.NewCacheInsightsService().GetOverview(days, noCache)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "CACHE_OVERVIEW_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// GET /api/cache-insights/breakdown?dimension=model&days=7&limit=20
func GetCacheBreakdown(c *gin.Context) {
	dimension := strings.ToLower(strings.TrimSpace(c.DefaultQuery("dimension", "model")))
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	limit := parseLimit(c, 20, 500)

	data, err := service.NewCacheInsightsService().GetBreakdown(dimension, days, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "CACHE_BREAKDOWN_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// GET /api/cache-insights/trend?days=30
func GetCacheTrend(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))

	data, err := service.NewCacheInsightsService().GetTrend(days)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "CACHE_TREND_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}
