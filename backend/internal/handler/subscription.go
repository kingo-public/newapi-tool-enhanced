package handler

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/new-api-tools/backend/internal/service"
)

// RegisterSubscriptionRoutes 注册 /api/subscriptions 路由（new-api v1.0.0 订阅体系）。
func RegisterSubscriptionRoutes(r *gin.RouterGroup) {
	g := r.Group("/subscriptions")
	{
		g.GET("/overview", GetSubscriptionOverview)
		g.GET("/plans", GetSubscriptionPlans)
		g.GET("/list", GetSubscriptionList)
		g.GET("/orders", GetSubscriptionOrders)
		g.GET("/revenue-trend", GetSubscriptionRevenueTrend)
	}
}

// GET /api/subscriptions/overview
func GetSubscriptionOverview(c *gin.Context) {
	noCache := c.Query("no_cache") == "true"
	data, err := service.NewSubscriptionService().GetOverview(noCache)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "SUBSCRIPTION_OVERVIEW_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// GET /api/subscriptions/plans
func GetSubscriptionPlans(c *gin.Context) {
	data, err := service.NewSubscriptionService().ListPlans()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "SUBSCRIPTION_PLANS_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// GET /api/subscriptions/list
func GetSubscriptionList(c *gin.Context) {
	params := service.SubscriptionListParams{
		Page:     parsePage(c),
		PageSize: parsePageSize(c, 20, 200),
		Status:   strings.TrimSpace(c.Query("status")),
		PlanID:   parseInt64Query(c, "plan_id"),
		UserID:   parseInt64Query(c, "user_id"),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
	}
	params.StartTime, params.EndTime = parseTimeRange(c)

	data, err := service.NewSubscriptionService().ListSubscriptions(params)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "SUBSCRIPTION_LIST_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// GET /api/subscriptions/orders
func GetSubscriptionOrders(c *gin.Context) {
	params := service.SubscriptionListParams{
		Page:     parsePage(c),
		PageSize: parsePageSize(c, 20, 200),
		Status:   strings.TrimSpace(c.Query("status")),
		PlanID:   parseInt64Query(c, "plan_id"),
		UserID:   parseInt64Query(c, "user_id"),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
	}
	params.StartTime, params.EndTime = parseTimeRange(c)

	data, err := service.NewSubscriptionService().ListOrders(params)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "SUBSCRIPTION_ORDERS_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// GET /api/subscriptions/revenue-trend?days=30&granularity=day
func GetSubscriptionRevenueTrend(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	granularity := c.DefaultQuery("granularity", "day")
	if granularity != "month" {
		granularity = "day"
	}

	data, err := service.NewSubscriptionService().RevenueTrend(days, granularity)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": gin.H{"code": "SUBSCRIPTION_TREND_FAILED", "message": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

func parseInt64Query(c *gin.Context, key string) int64 {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return 0
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

// parseTimeRange 支持 start_time/end_time 时间戳，也支持 start/end（RFC3339 或日期）。
func parseTimeRange(c *gin.Context) (int64, int64) {
	start := parseInt64Query(c, "start_time")
	end := parseInt64Query(c, "end_time")
	if start == 0 {
		start = parseFlexibleTime(c.Query("start"))
	}
	if end == 0 {
		end = parseFlexibleTime(c.Query("end"))
	}
	return start, end
}

func parseFlexibleTime(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return v
	}
	layouts := []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return t.Unix()
		}
	}
	return 0
}
