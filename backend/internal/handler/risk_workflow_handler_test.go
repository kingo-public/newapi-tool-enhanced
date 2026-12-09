package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/new-api-tools/backend/internal/config"
	"github.com/new-api-tools/backend/internal/database"
)

func newRiskWorkflowRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api")
	RegisterRiskWorkflowRoutes(api)
	return r
}

func postJSON(t *testing.T, r http.Handler, path, body string) map[string]interface{} {
	t.Helper()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("%s -> %d: %s", path, w.Code, w.Body.String())
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("%s invalid json: %v", path, err)
	}
	if payload["success"] != true {
		t.Fatalf("%s success=false: %s", path, w.Body.String())
	}
	return payload
}

// TestRiskWorkflowRoutes 端到端覆盖配置、扫描、工单与统计。
func TestRiskWorkflowRoutes(t *testing.T) {
	setupRiskTestDB(t)
	t.Setenv("DATA_DIR", t.TempDir())
	config.Load()

	// 造一个高分用户：30 条失败请求 + 6 个 IP（复用 setupRiskTestDB 的同一个库）
	db := database.Get().DB
	now := time.Now().Unix()
	for i := 0; i < 30; i++ {
		if _, err := db.Exec(`INSERT INTO logs
			(user_id, created_at, type, content, model_name, quota, use_time, channel_id, token_id, request_id, upstream_request_id, other, ip)
			VALUES (9,?,5,'err','gpt-5',0,100,3,5,?,'','{}',?)`,
			now-600, "wf-"+string(rune('a'+i)), "10.30.0."+string(rune('1'+i%6))); err != nil {
			t.Fatalf("insert log: %v", err)
		}
	}

	r := newRiskWorkflowRouter()

	// 默认配置
	cfgData := doJSON(t, r, "/api/risk/workflow/config")
	cfg, _ := cfgData["config"].(map[string]interface{})
	if cfg == nil {
		t.Fatalf("config missing: %v", cfgData)
	}
	if cfg["enabled"] != true || cfg["window"] != "24h" {
		t.Errorf("unexpected defaults: %v", cfg)
	}
	if rules, _ := cfgData["rules"].([]interface{}); len(rules) < 10 {
		t.Errorf("rules = %d", len(rules))
	}

	// 保存配置：min_score=0，冷却 0 便于重复扫描
	postJSON(t, r, "/api/risk/workflow/config", `{"min_score":0,"cooldown_hours":0,"thresholds":{"multi_ip":5}}`)

	// 扫描
	scan := postJSON(t, r, "/api/risk/workflow/scan?force=true", `{}`)
	scanData, _ := scan["data"].(map[string]interface{})
	if scanData["created"] == nil {
		t.Fatalf("scan result missing: %v", scan)
	}
	if created, _ := scanData["created"].(float64); created < 1 {
		t.Fatalf("expected created>=1, got %v", scanData)
	}

	// 工单列表
	tickets := doJSON(t, r, "/api/risk/workflow/tickets?status=open&page=1&page_size=10")
	if total, _ := tickets["total"].(float64); total < 1 {
		t.Fatalf("tickets total = %v", tickets["total"])
	}
	items, _ := tickets["items"].([]interface{})
	if len(items) == 0 {
		t.Fatalf("tickets empty")
	}
	first, _ := items[0].(map[string]interface{})
	id, _ := first["id"].(float64)
	if id <= 0 {
		t.Fatalf("invalid ticket id: %v", first)
	}
	if sigs, _ := first["signals"].([]interface{}); len(sigs) == 0 {
		t.Errorf("expected signals in ticket")
	}

	// 处置
	updated := postJSON(t, r, "/api/risk/workflow/tickets/"+itoa(int64(id)), `{"status":"resolved","note":"已封禁","assignee":"ops"}`)
	upd, _ := updated["data"].(map[string]interface{})
	if upd["status"] != "resolved" || upd["note"] != "已封禁" {
		t.Fatalf("unexpected updated ticket: %v", upd)
	}

	// 非法状态
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/risk/workflow/tickets/"+itoa(int64(id)), strings.NewReader(`{"status":"bogus"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("invalid status -> %d, want 400", w.Code)
	}

	// 统计
	stats := doJSON(t, r, "/api/risk/workflow/stats")
	if total, _ := stats["total"].(float64); total < 1 {
		t.Errorf("stats total = %v", stats["total"])
	}
	byStatus, _ := stats["by_status"].(map[string]interface{})
	if byStatus == nil {
		t.Fatalf("by_status missing")
	}
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
