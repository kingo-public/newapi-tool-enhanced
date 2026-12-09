package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/new-api-tools/backend/internal/service"
)

// RegisterAuditRiskRoutes 注册 /api/risk/audit 路由（new-api v1.0.0 audit_logs 风控）。
func RegisterAuditRiskRoutes(r *gin.RouterGroup) {
	g := r.Group("/risk/audit")
	{
		g.GET("/overview", GetAuditOverview)
		g.GET("/list", GetAuditList)
		g.GET("/security-events", GetAuditSecurityEvents)
	}
}

// GET /api/risk/audit/overview?days=7
func GetAuditOverview(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	noCache := c.Query("no_cache") == "true"

	data, err := service.NewAuditRiskService().GetOverview(days, noCache)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "AUDIT_OVERVIEW_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// GET /api/risk/audit/list
func GetAuditList(c *gin.Context) {
	params := service.AuditListParams{
		Page:       parsePage(c),
		PageSize:   parsePageSize(c, 20, 200),
		Category:   strings.TrimSpace(c.Query("category")),
		Action:     strings.TrimSpace(c.Query("action")),
		UserID:     parseInt64Query(c, "user_id"),
		IP:         strings.TrimSpace(c.Query("ip")),
		Keyword:    strings.TrimSpace(c.Query("keyword")),
		OnlyFailed: c.Query("only_failed") == "true",
	}
	params.StartTime, params.EndTime = parseTimeRange(c)

	data, err := service.NewAuditRiskService().List(params)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "AUDIT_LIST_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// GET /api/risk/audit/security-events?days=7&limit=20
func GetAuditSecurityEvents(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	limit := parseLimit(c, 20, 200)

	data, err := service.NewAuditRiskService().GetSecurityEvents(days, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "AUDIT_SECURITY_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}
