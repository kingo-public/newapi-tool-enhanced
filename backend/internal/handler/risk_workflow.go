package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/new-api-tools/backend/internal/service"
)

// RegisterRiskWorkflowRoutes 注册 /api/risk/workflow 路由（阈值配置 + 处置工单）。
func RegisterRiskWorkflowRoutes(r *gin.RouterGroup) {
	g := r.Group("/risk/workflow")
	{
		g.GET("/config", GetRiskWorkflowConfig)
		g.POST("/config", SaveRiskWorkflowConfig)
		g.POST("/scan", RunRiskWorkflowScan)
		g.GET("/tickets", ListRiskTickets)
		g.POST("/tickets/:id", UpdateRiskTicket)
		g.GET("/stats", GetRiskWorkflowStats)
	}
}

// GET /api/risk/workflow/config
func GetRiskWorkflowConfig(c *gin.Context) {
	cfg, err := service.NewRiskWorkflowService().GetConfig()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "RISK_CONFIG_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"config":     cfg,
			"rules":      service.RiskRulesWith(cfg.Thresholds),
			"thresholds": cfg.Thresholds,
		},
	})
}

// POST /api/risk/workflow/config
func SaveRiskWorkflowConfig(c *gin.Context) {
	var body struct {
		Enabled             *bool                   `json:"enabled"`
		Window              string                  `json:"window"`
		MinScore            *int                    `json:"min_score"`
		ScanIntervalMinutes *int                    `json:"scan_interval_minutes"`
		CooldownHours       *int                    `json:"cooldown_hours"`
		MaxTicketsPerScan   *int                    `json:"max_tickets_per_scan"`
		Thresholds          *service.RiskThresholds `json:"thresholds"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": gin.H{"code": "INVALID_PARAMS", "message": err.Error()}})
		return
	}

	svc := service.NewRiskWorkflowService()
	cfg, err := svc.GetConfig()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "RISK_CONFIG_FAILED", "message": err.Error()}})
		return
	}

	if body.Enabled != nil {
		cfg.Enabled = *body.Enabled
	}
	if strings.TrimSpace(body.Window) != "" {
		cfg.Window = strings.TrimSpace(body.Window)
	}
	if body.MinScore != nil {
		cfg.MinScore = *body.MinScore
	}
	if body.ScanIntervalMinutes != nil {
		cfg.ScanIntervalMinutes = *body.ScanIntervalMinutes
	}
	if body.CooldownHours != nil {
		cfg.CooldownHours = *body.CooldownHours
	}
	if body.MaxTicketsPerScan != nil {
		cfg.MaxTicketsPerScan = *body.MaxTicketsPerScan
	}
	if body.Thresholds != nil {
		cfg.Thresholds = *body.Thresholds
	}

	saved, err := svc.SaveConfig(cfg)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "RISK_CONFIG_SAVE_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"config":     saved,
			"rules":      service.RiskRulesWith(saved.Thresholds),
			"thresholds": saved.Thresholds,
		},
		"message": "配置已保存，下一轮扫描生效",
	})
}

// POST /api/risk/workflow/scan?window=24h&force=true
func RunRiskWorkflowScan(c *gin.Context) {
	window := strings.TrimSpace(c.Query("window"))
	force := c.Query("force") == "true" || c.Query("force") == "1"

	res, err := service.NewRiskWorkflowService().Scan(window, force)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "RISK_SCAN_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

// GET /api/risk/workflow/tickets?status=open&level=high&page=1&page_size=20
func ListRiskTickets(c *gin.Context) {
	params := service.TicketListParams{
		Page:     parsePage(c),
		PageSize: parsePageSize(c, 20, 200),
		Status:   strings.ToLower(strings.TrimSpace(c.DefaultQuery("status", "open"))),
		Level:    strings.ToLower(strings.TrimSpace(c.Query("level"))),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		UserID:   parseInt64Query(c, "user_id"),
	}
	data, err := service.NewRiskWorkflowService().ListTickets(params)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "RISK_TICKETS_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// POST /api/risk/workflow/tickets/:id  body: {status, note, assignee}
func UpdateRiskTicket(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": gin.H{"code": "INVALID_PARAMS", "message": "invalid ticket id"}})
		return
	}
	var body struct {
		Status   string `json:"status"`
		Note     string `json:"note"`
		Assignee string `json:"assignee"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": gin.H{"code": "INVALID_PARAMS", "message": err.Error()}})
		return
	}

	ticket, err := service.NewRiskWorkflowService().UpdateTicket(id, body.Status, strings.TrimSpace(body.Note), strings.TrimSpace(body.Assignee))
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "invalid") || strings.Contains(err.Error(), "not found") {
			status = http.StatusBadRequest
		}
		c.JSON(status, gin.H{"success": false, "error": gin.H{"code": "RISK_TICKET_UPDATE_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": ticket})
}

// GET /api/risk/workflow/stats
func GetRiskWorkflowStats(c *gin.Context) {
	data, err := service.NewRiskWorkflowService().Stats()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "RISK_STATS_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}
