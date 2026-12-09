package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func newRiskScoreRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api")
	RegisterRiskScoreRoutes(api)
	return r
}

// TestRiskScoreRoutes 端到端校验评分列表、详情、规则与导出。
func TestRiskScoreRoutes(t *testing.T) {
	setupRiskTestDB(t)
	r := newRiskScoreRouter()

	// 列表
	data := doJSON(t, r, "/api/risk/score/users?window=24h&limit=50&no_cache=true")
	if data["supported"] != true {
		t.Fatalf("unsupported: %v", data)
	}
	if _, ok := data["items"].([]interface{}); !ok {
		t.Fatalf("items missing: %v", data)
	}
	rules, _ := data["rules"].([]interface{})
	if len(rules) < 10 {
		t.Errorf("rules = %d, want >= 10", len(rules))
	}
	counts, _ := data["counts"].(map[string]interface{})
	if counts == nil {
		t.Errorf("counts missing")
	}

	// 规则清单
	rulesData := doJSON(t, r, "/api/risk/score/rules")
	if rl, _ := rulesData["rules"].([]interface{}); len(rl) < 10 {
		t.Errorf("rules endpoint returned %d rules", len(rl))
	}
	if _, ok := rulesData["level_thresholds"].(map[string]interface{}); !ok {
		t.Errorf("level_thresholds missing")
	}

	// 单用户详情
	userData := doJSON(t, r, "/api/risk/score/user/9?window=24h")
	if userData["supported"] != true {
		t.Fatalf("user detail unsupported: %v", userData)
	}
	user, _ := userData["user"].(map[string]interface{})
	if user == nil {
		t.Fatalf("user missing: %v", userData)
	}
	if _, ok := user["signals"].([]interface{}); !ok {
		t.Errorf("signals should be an array, got %T", user["signals"])
	}

	// 非法 user_id
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/risk/score/user/abc", nil))
	if w.Code != http.StatusBadRequest {
		t.Errorf("invalid user_id status = %d, want 400", w.Code)
	}

	// CSV 导出
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/risk/score/export?window=24h", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("export status = %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/csv") {
		t.Errorf("content-type = %q", ct)
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.Contains(cd, "risk_score_") {
		t.Errorf("content-disposition = %q", cd)
	}
	body := w.Body.String()
	if !strings.HasPrefix(body, "\ufeffuser_id,username") {
		t.Errorf("csv head = %q", truncateStr(body, 60))
	}
}

// TestRiskScoreRulesEndpointWithoutDB 规则端点不依赖数据库连接。
func TestRiskScoreRulesEndpointWithoutDB(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api")
	RegisterRiskScoreRoutes(api)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/risk/score/rules", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "multi_ip") {
		t.Errorf("unexpected body: %s", w.Body.String())
	}
}

func truncateStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
