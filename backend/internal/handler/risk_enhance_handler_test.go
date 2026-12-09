package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/new-api-tools/backend/internal/compat"
)

// refreshCompatCache 清空结构探测缓存（测试里改表结构后必须调用）。
func refreshCompatCache() { compat.Invalidate() }

// setupRiskTestDB 在兼容测试库基础上补齐风控增强所需表：
// user_sessions / audit_logs，以及同一 request_id 的多条 logs。
func setupRiskTestDB(t *testing.T) {
	t.Helper()
	db := setupCompatTestDB(t)
	now := time.Now().Unix()

	stmts := []string{
		`CREATE TABLE user_sessions (
			sid TEXT PRIMARY KEY, user_id INTEGER, version INTEGER, user_auth_version INTEGER,
			status TEXT, refresh_hash TEXT, previous_refresh_hash TEXT, previous_valid_until INTEGER,
			login_method TEXT, ip TEXT, user_agent TEXT, created_at INTEGER, last_active_at INTEGER,
			expires_at INTEGER, revoked_at INTEGER, revoked_reason TEXT)`,
		// audit_logs 已由 setupCompatTestDB 创建，这里只确保存在
		`CREATE TABLE IF NOT EXISTS audit_logs (
			id INTEGER PRIMARY KEY, event_id TEXT, user_id INTEGER, username TEXT, actor_role INTEGER,
			created_at INTEGER, category TEXT, action TEXT, token_ref TEXT, auth_method TEXT, ip TEXT,
			user_agent TEXT, method TEXT, route TEXT, status INTEGER, success INTEGER, request_id TEXT,
			content TEXT, other TEXT)`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("exec: %v\n%s", err, q)
		}
	}

	sessions := []struct {
		sid, status, method, ip, reason string
		uid, created, active, revoked    int64
	}{
		{"sid-1-alice", "active", "password", "1.1.1.1", "", 9, now - 3600, now - 60, 0},
		{"sid-2-alice", "active", "github", "2.2.2.2", "", 9, now - 7200, now - 120, 0},
		{"sid-3-bob", "revoked", "password", "1.1.1.1", "logout_all", 2, now - 86400, now - 80000, now - 80000},
	}
	for _, s := range sessions {
		if _, err := db.Exec(`INSERT INTO user_sessions VALUES (?,?,1,1,?,'h','',0,?,?,'UA',?,?,?,?,?)`,
			s.sid, s.uid, s.status, s.method, s.ip, s.created, s.active, now+86400, s.revoked, s.reason); err != nil {
			t.Fatalf("insert session: %v", err)
		}
	}

	audits := []struct {
		id, uid, created int64
		category, action string
		ip               string
		success          bool
	}{
		{1, 9, now - 100, "login", "login_password", "1.1.1.1", true},
		{2, 2, now - 200, "login", "login_password", "3.3.3.3", false},
		{3, 2, now - 300, "login", "login_password", "3.3.3.3", false},
		{4, 9, now - 400, "operation", "channel_update", "1.1.1.1", true},
		{5, 9, now - 500, "access_token", "create", "1.1.1.1", true},
	}
	for _, a := range audits {
		if _, err := db.Exec(`INSERT INTO audit_logs
			(id,event_id,user_id,username,actor_role,created_at,category,action,auth_method,ip,method,route,status,success,content)
			VALUES (?,?,?,?,1,?,?,?,'password',?,'POST','/api/x',200,?,'c')`,
			a.id, "e", a.uid, "u", a.created, a.category, a.action, a.ip, boolToInt(a.success)); err != nil {
			t.Fatalf("insert audit: %v", err)
		}
	}

	// 重试风暴：同一 request_id 3 条日志（2 失败，跨 2 渠道）
	for i := 0; i < 3; i++ {
		typ := 2
		ch := 3
		if i < 2 {
			typ = 5
			ch = 3 + i
		}
		if _, err := db.Exec(`INSERT INTO logs
			(user_id, created_at, type, content, model_name, quota, use_time, channel_id, token_id, request_id, upstream_request_id, other)
			VALUES (9,?,?,?,?,?,100,?,5,'req-storm','up-s','{}')`,
			now-int64(300-i*10), typ, "err", "gpt-5", 0, ch); err != nil {
			t.Fatalf("insert log: %v", err)
		}
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func newRiskRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api")
	RegisterSessionRiskRoutes(api)
	RegisterAuditRiskRoutes(api)
	RegisterRequestAnomalyRoutes(api)
	return r
}

// TestSessionRiskRoutes 端到端校验会话风控三个端点。
func TestSessionRiskRoutes(t *testing.T) {
	setupRiskTestDB(t)
	r := newRiskRouter()

	ov := doJSON(t, r, "/api/risk/sessions/overview?days=7&no_cache=true")
	if ov["supported"] != true {
		t.Fatalf("unsupported: %v", ov["reason"])
	}
	if ov["total"] != float64(3) || ov["active"] != float64(2) || ov["revoked"] != float64(1) {
		t.Errorf("total/active/revoked = %v/%v/%v", ov["total"], ov["active"], ov["revoked"])
	}

	list := doJSON(t, r, "/api/risk/sessions/list?status=active&page=1&page_size=10")
	if list["total"] != float64(2) {
		t.Errorf("list total = %v, want 2", list["total"])
	}
	items, _ := list["items"].([]interface{})
	if len(items) != 2 {
		t.Fatalf("items = %d", len(items))
	}
	first, _ := items[0].(map[string]interface{})
	if first["username"] != "bob" && first["username"] != "" {
		t.Logf("username=%v (允许为空，取决于 users 表)", first["username"])
	}
	if sid, _ := first["sid_prefix"].(string); len(sid) > 12 {
		t.Errorf("sid should be shortened, got %q", sid)
	}

	an := doJSON(t, r, "/api/risk/sessions/anomalies?days=7&min_ips=2")
	if an["supported"] != true {
		t.Fatalf("anomalies unsupported")
	}
	multi, _ := an["multi_ip_users"].([]interface{})
	if len(multi) != 1 {
		t.Fatalf("multi ip users = %d, want 1", len(multi))
	}
	shared, _ := an["shared_ips"].([]interface{})
	if len(shared) != 1 {
		t.Errorf("shared ips = %d, want 1 (1.1.1.1 被 alice/bob 共用)", len(shared))
	}
}

// TestAuditRiskRoutes 端到端校验操作审计端点。
func TestAuditRiskRoutes(t *testing.T) {
	setupRiskTestDB(t)
	r := newRiskRouter()

	ov := doJSON(t, r, "/api/risk/audit/overview?days=7&no_cache=true")
	if ov["supported"] != true {
		t.Fatalf("unsupported: %v", ov["reason"])
	}
	if ov["total"] != float64(5) || ov["failed"] != float64(2) {
		t.Errorf("total/failed = %v/%v, want 5/2", ov["total"], ov["failed"])
	}

	list := doJSON(t, r, "/api/risk/audit/list?only_failed=true&page=1&page_size=10")
	if list["total"] != float64(2) {
		t.Errorf("failed list total = %v, want 2", list["total"])
	}

	ev := doJSON(t, r, "/api/risk/audit/security-events?days=7&limit=20")
	if ev["supported"] != true {
		t.Fatalf("security events unsupported")
	}
	loginFails, _ := ev["login_failures_by_user"].([]interface{})
	if len(loginFails) != 1 {
		t.Errorf("login failure users = %d, want 1", len(loginFails))
	}
	sensitive, _ := ev["sensitive_operations"].([]interface{})
	if len(sensitive) != 1 {
		t.Errorf("sensitive ops = %d, want 1", len(sensitive))
	}
}

// TestRequestAnomalyRoutes 端到端校验异常检测端点。
func TestRequestAnomalyRoutes(t *testing.T) {
	setupRiskTestDB(t)
	r := newRiskRouter()

	storms := doJSON(t, r, "/api/risk/anomalies/retry-storms?days=1&min_logs=3")
	if storms["supported"] != true {
		t.Fatalf("retry storms unsupported: %v", storms["reason"])
	}
	items, _ := storms["items"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("storms = %d, want 1", len(items))
	}
	storm, _ := items[0].(map[string]interface{})
	if storm["request_id"] != "req-storm" || storm["log_count"] != float64(3) {
		t.Errorf("unexpected storm: %+v", storm)
	}

	cf := doJSON(t, r, "/api/risk/anomalies/channel-failures?days=1&min_requests=1")
	rows, _ := cf["items"].([]interface{})
	if len(rows) == 0 {
		t.Fatalf("channel failures empty")
	}
	top, _ := rows[0].(map[string]interface{})
	if rate, _ := top["failure_rate"].(float64); rate < 99 {
		t.Errorf("expected 100%% failure channel first, got %+v", top)
	}

	ca := doJSON(t, r, "/api/risk/anomalies/cache-anomalies?days=7")
	if ca["supported"] != true {
		t.Fatalf("cache anomalies unsupported: %v", ca["reason"])
	}
}

// TestRiskRoutesUnsupported 缺表时各端点返回 supported=false 而不是 500。
func TestRiskRoutesUnsupported(t *testing.T) {
	db := setupCompatTestDB(t)
	_ = db
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api")
	RegisterSessionRiskRoutes(api)
	RegisterAuditRiskRoutes(api)

	// 清掉 audit_logs / user_sessions（setupCompatTestDB 建了 audit_logs，但无 user_sessions）
	for _, q := range []string{"DROP TABLE IF EXISTS audit_logs", "DROP TABLE IF EXISTS user_sessions"} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("drop: %v", err)
		}
	}
	// 清 compat 缓存，让探测重新执行
	refreshCompatCache()

	for _, path := range []string{
		"/api/risk/sessions/overview",
		"/api/risk/sessions/list",
		"/api/risk/audit/overview",
		"/api/risk/audit/list",
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s -> %d: %s", path, w.Code, w.Body.String())
		}
		var payload map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
			t.Fatalf("%s invalid json: %v", path, err)
		}
		data, _ := payload["data"].(map[string]interface{})
		if data["supported"] != false {
			t.Errorf("%s supported = %v, want false", path, data["supported"])
		}
	}
}
