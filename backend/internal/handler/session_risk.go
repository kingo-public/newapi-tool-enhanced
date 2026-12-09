package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/new-api-tools/backend/internal/service"
)

// RegisterSessionRiskRoutes 注册 /api/risk/sessions 路由（new-api v1.0.0 会话风控）。
func RegisterSessionRiskRoutes(r *gin.RouterGroup) {
	g := r.Group("/risk/sessions")
	{
		g.GET("/overview", GetSessionOverview)
		g.GET("/list", GetSessionList)
		g.GET("/anomalies", GetSessionAnomalies)
	}
}

// GET /api/risk/sessions/overview?days=7
func GetSessionOverview(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	noCache := c.Query("no_cache") == "true"

	data, err := service.NewSessionRiskService().GetOverview(days, noCache)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "SESSION_OVERVIEW_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// GET /api/risk/sessions/list
func GetSessionList(c *gin.Context) {
	params := service.SessionListParams{
		Page:     parsePage(c),
		PageSize: parsePageSize(c, 20, 200),
		Status:   strings.TrimSpace(c.Query("status")),
		UserID:   parseInt64Query(c, "user_id"),
		IP:       strings.TrimSpace(c.Query("ip")),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
	}
	params.StartTime, params.EndTime = parseTimeRange(c)

	data, err := service.NewSessionRiskService().ListSessions(params)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "SESSION_LIST_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// GET /api/risk/sessions/anomalies?days=7&min_ips=3&limit=20
func GetSessionAnomalies(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	minIPs, _ := strconv.Atoi(c.DefaultQuery("min_ips", "3"))
	limit := parseLimit(c, 20, 200)

	data, err := service.NewSessionRiskService().GetAnomalies(days, minIPs, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "SESSION_ANOMALY_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}
