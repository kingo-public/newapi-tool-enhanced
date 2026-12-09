package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/new-api-tools/backend/internal/service"
)

// RegisterRiskScoreRoutes 注册 /api/risk/score 路由（确定性风险评分）。
func RegisterRiskScoreRoutes(r *gin.RouterGroup) {
	g := r.Group("/risk/score")
	{
		g.GET("/users", GetRiskScoreUsers)
		g.GET("/user/:user_id", GetRiskScoreUser)
		g.GET("/rules", GetRiskScoreRules)
		g.GET("/export", ExportRiskScore)
	}
}

// GET /api/risk/score/users?window=24h&limit=100&min_score=0&level=high
func GetRiskScoreUsers(c *gin.Context) {
	params := service.RiskScoreParams{
		Window:      c.DefaultQuery("window", "24h"),
		Limit:       parseLimit(c, 100, 500),
		MinScore:    parseIntDefault(c, "min_score", 0),
		Level:       strings.ToLower(strings.TrimSpace(c.Query("level"))),
		IncludeSafe: c.Query("include_safe") == "true",
		NoCache:     c.Query("no_cache") == "true",
	}

	data, err := service.NewRiskScoreService().Evaluate(params)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "RISK_SCORE_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// GET /api/risk/score/user/:user_id?window=24h
func GetRiskScoreUser(c *gin.Context) {
	userID, err := strconv.ParseInt(c.Param("user_id"), 10, 64)
	if err != nil || userID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": gin.H{"code": "INVALID_PARAMS", "message": "invalid user_id"}})
		return
	}
	window := c.DefaultQuery("window", "24h")

	data, err := service.NewRiskScoreService().EvaluateUser(userID, window)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "RISK_SCORE_USER_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// GET /api/risk/score/rules
func GetRiskScoreRules(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"rules":        service.RiskRules(),
			"level_thresholds": gin.H{"high": 60, "medium": 35, "low": 15},
			"note":         "分值累加后封顶 100；high/medium/low 由总分判定，规则命中同时给出证据值",
		},
	})
}

// GET /api/risk/score/export?window=24h&min_score=35
func ExportRiskScore(c *gin.Context) {
	params := service.RiskScoreParams{
		Window:   c.DefaultQuery("window", "24h"),
		Limit:    parseLimit(c, 1000, 5000),
		MinScore: parseIntDefault(c, "min_score", 0),
		Level:    strings.ToLower(strings.TrimSpace(c.Query("level"))),
	}

	csv, err := service.NewRiskScoreService().ExportRiskScoreCSV(params)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "RISK_SCORE_EXPORT_FAILED", "message": err.Error()}})
		return
	}

	filename := fmt.Sprintf("risk_score_%s.csv", time.Now().Format("20060102_150405"))
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	// 加 BOM，Excel 打开中文不乱码
	c.String(http.StatusOK, "\ufeff"+csv)
}

func parseIntDefault(c *gin.Context, key string, def int) int {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return v
}
