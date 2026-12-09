package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"
	"github.com/new-api-tools/backend/internal/compat"
	"github.com/new-api-tools/backend/internal/database"
	_ "modernc.org/sqlite"
)

// setupCompatTestDB 建立一套 new-api v1.0.0-rc.5x 风格的最小 sqlite 库，
// 并把全局 manager 指向它，让新路由可以端到端跑通（含 compat 结构探测）。
func setupCompatTestDB(t *testing.T) *sqlx.DB {
	t.Helper()
	db, err := sqlx.Connect("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	database.SetForTesting(&database.Manager{DB: db})
	compat.Invalidate()

	stmts := []string{
		`CREATE TABLE users (
			id INTEGER PRIMARY KEY, username TEXT, email TEXT, display_name TEXT, status INTEGER,
			"group" TEXT, quota BIGINT, used_quota BIGINT, aff_quota BIGINT, aff_history BIGINT,
			request_count INTEGER)`,
		`CREATE TABLE tokens (
			id INTEGER PRIMARY KEY, name TEXT, status INTEGER, remain_quota INTEGER, unlimited_quota INTEGER,
			expired_time INTEGER, "group" TEXT, used_quota INTEGER, allow_user_quota_query INTEGER, auto_groups TEXT)`,
		`CREATE TABLE channels (id INTEGER PRIMARY KEY, name TEXT, type INTEGER, status INTEGER, priority INTEGER, weight INTEGER)`,
		`CREATE TABLE logs (
			id INTEGER PRIMARY KEY, user_id INTEGER, created_at INTEGER, type INTEGER, content TEXT,
			username TEXT, token_name TEXT, model_name TEXT, quota INTEGER, prompt_tokens INTEGER,
			completion_tokens INTEGER, use_time INTEGER, is_stream INTEGER, channel_id INTEGER,
			token_id INTEGER, "group" TEXT, ip TEXT, request_id TEXT, upstream_request_id TEXT, other TEXT)`,
		`CREATE TABLE quota_data (
			id INTEGER PRIMARY KEY, user_id INTEGER, username TEXT, model_name TEXT, created_at INTEGER,
			use_group TEXT, token_id INTEGER, channel_id INTEGER, node_name TEXT,
			token_used INTEGER, count INTEGER, quota INTEGER, cache_read_tokens INTEGER, cache_creation_tokens INTEGER)`,
		`CREATE TABLE subscription_plans (
			id INTEGER PRIMARY KEY, title TEXT, subtitle TEXT, price_amount NUMERIC, currency TEXT,
			duration_unit TEXT, duration_value INTEGER, custom_seconds INTEGER, total_amount INTEGER,
			quota_reset_period TEXT, quota_reset_custom_seconds INTEGER, enabled INTEGER, sort_order INTEGER,
			allow_balance_pay INTEGER, allow_wallet_overflow INTEGER, max_purchase_per_user INTEGER,
			upgrade_group TEXT, downgrade_group TEXT, stripe_price_id TEXT, creem_product_id TEXT,
			waffo_pancake_product_id TEXT, created_at INTEGER, updated_at INTEGER)`,
		`CREATE TABLE user_subscriptions (
			id INTEGER PRIMARY KEY, user_id INTEGER, plan_id INTEGER, amount_total INTEGER, amount_used INTEGER,
			start_time INTEGER, end_time INTEGER, status TEXT, source TEXT, last_reset_time INTEGER,
			next_reset_time INTEGER, upgrade_group TEXT, prev_user_group TEXT, downgrade_group TEXT,
			allow_wallet_overflow INTEGER, created_at INTEGER, updated_at INTEGER)`,
		`CREATE TABLE subscription_orders (
			id INTEGER PRIMARY KEY, user_id INTEGER, plan_id INTEGER, money REAL, trade_no TEXT,
			payment_method TEXT, payment_provider TEXT, status TEXT, create_time INTEGER, complete_time INTEGER)`,
		`CREATE TABLE audit_logs (
			id INTEGER PRIMARY KEY, event_id TEXT, user_id INTEGER, username TEXT, actor_role INTEGER,
			created_at INTEGER, category TEXT, action TEXT, token_ref TEXT, auth_method TEXT, ip TEXT,
			user_agent TEXT, method TEXT, route TEXT, status INTEGER, success INTEGER, request_id TEXT,
			content TEXT, other TEXT)`,
		`CREATE TABLE system_tasks (
			id INTEGER PRIMARY KEY, task_id TEXT, type TEXT, status TEXT, active_key TEXT, payload TEXT,
			state TEXT, result TEXT, error TEXT, locked_by TEXT, created_at INTEGER, updated_at INTEGER)`,
		`CREATE TABLE system_instances (
			node_name TEXT PRIMARY KEY, info TEXT, started_at INTEGER, last_seen_at INTEGER,
			created_at INTEGER, updated_at INTEGER)`,
		`INSERT INTO users VALUES (9, 'bob', 'b@example.com', 'Bob', 1, 'default', 100, 50, 0, 0, 3)`,
		`INSERT INTO tokens VALUES (5, 'cli', 1, 900, 0, -1, 'default', 10, 1, '')`,
		`INSERT INTO channels VALUES (3, 'openai-main', 1, 1, 0, 0)`,
		`INSERT INTO logs (id, user_id, created_at, type, content, model_name, quota, use_time, channel_id, token_id, request_id, upstream_request_id, other)
		 VALUES (1, 9, 1000, 2, 'ok', 'gpt-5', 700, 900, 3, 5, 'req-1', 'up-1', '{"cache_tokens":10}')`,
		`INSERT INTO quota_data (id, user_id, username, model_name, created_at, token_used, quota, cache_read_tokens, cache_creation_tokens)
		 VALUES (1, 9, 'bob', 'gpt-5', CAST(strftime('%s','now') AS INTEGER), 1000, 5000, 400, 100)`,
		`INSERT INTO subscription_plans (id, title, price_amount, currency, duration_unit, duration_value,
			total_amount, enabled, sort_order, allow_balance_pay, allow_wallet_overflow, downgrade_group)
		 VALUES (1, 'Pro', 30.0, 'USD', 'month', 1, 500000, 1, 0, 1, 1, 'default')`,
		`INSERT INTO user_subscriptions (id, user_id, plan_id, amount_total, amount_used, start_time, end_time, status)
		 VALUES (1, 9, 1, 500000, 250000, 1, 9999999999, 'active')`,
		`INSERT INTO subscription_orders (id, user_id, plan_id, money, trade_no, payment_method, payment_provider, status, create_time)
		 VALUES (1, 9, 1, 30.0, 'T1', 'stripe', 'stripe', 'success', CAST(strftime('%s','now') AS INTEGER))`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("exec failed: %v\n%s", err, q)
		}
	}
	return db
}

func newCompatRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api")
	RegisterSubscriptionRoutes(api)
	RegisterCacheInsightsRoutes(api)
	RegisterRequestTraceRoutes(api)
	RegisterCompatRoutes(api)
	return r
}

func doJSON(t *testing.T, r http.Handler, path string) map[string]interface{} {
	t.Helper()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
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
	data, _ := payload["data"].(map[string]interface{})
	if data == nil {
		t.Fatalf("%s missing data", path)
	}
	return data
}

// TestSubscriptionRoutes 端到端校验订阅中心三个端点。
func TestSubscriptionRoutes(t *testing.T) {
	setupCompatTestDB(t)
	r := newCompatRouter()

	ov := doJSON(t, r, "/api/subscriptions/overview?no_cache=true")
	if ov["supported"] != true {
		t.Fatalf("overview unsupported: %v", ov["reason"])
	}
	if ov["mrr"] != float64(30) {
		t.Errorf("mrr = %v, want 30", ov["mrr"])
	}
	if ov["subscriptions_active"] != float64(1) {
		t.Errorf("active subs = %v, want 1", ov["subscriptions_active"])
	}

	plans := doJSON(t, r, "/api/subscriptions/plans")
	items, _ := plans["items"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("plans = %d, want 1", len(items))
	}

	subs := doJSON(t, r, "/api/subscriptions/list?status=active&page=1&page_size=10")
	if subs["total"] != float64(1) {
		t.Errorf("subs total = %v, want 1", subs["total"])
	}

	orders := doJSON(t, r, "/api/subscriptions/orders?status=success")
	if orders["total"] != float64(1) {
		t.Errorf("orders total = %v, want 1", orders["total"])
	}

	trend := doJSON(t, r, "/api/subscriptions/revenue-trend?days=30")
	points, _ := trend["points"].([]interface{})
	if len(points) == 0 {
		t.Errorf("expected revenue trend points")
	}
}

// TestCacheInsightsRoutes 端到端校验缓存洞察。
func TestCacheInsightsRoutes(t *testing.T) {
	setupCompatTestDB(t)
	r := newCompatRouter()

	ov := doJSON(t, r, "/api/cache-insights/overview?days=7")
	if ov["supported"] != true {
		t.Fatalf("unsupported: %v", ov["reason"])
	}
	if ov["cache_read_ratio"] != float64(40) {
		t.Errorf("cache read ratio = %v, want 40", ov["cache_read_ratio"])
	}

	bd := doJSON(t, r, "/api/cache-insights/breakdown?dimension=model&days=7")
	items, _ := bd["items"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("breakdown items = %d, want 1", len(items))
	}

	tr := doJSON(t, r, "/api/cache-insights/trend?days=7")
	if _, ok := tr["points"]; !ok {
		t.Fatalf("trend missing points")
	}
}

// TestRequestTraceRoutes 端到端校验请求追踪与最近列表。
func TestRequestTraceRoutes(t *testing.T) {
	setupCompatTestDB(t)
	r := newCompatRouter()

	res := doJSON(t, r, "/api/request-trace/search?request_id=req-1")
	if res["found"] != true {
		t.Fatalf("expected found, got %v (%v)", res["found"], res["reason"])
	}
	entries, _ := res["entries"].([]interface{})
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	user, _ := res["user"].(map[string]interface{})
	if user == nil || user["username"] != "bob" {
		t.Errorf("user lookup failed: %v", res["user"])
	}

	recent := doJSON(t, r, "/api/request-trace/recent?limit=10")
	items, _ := recent["items"].([]interface{})
	if len(items) != 1 {
		t.Errorf("recent items = %d, want 1", len(items))
	}
}

// TestCompatRoute 端到端校验能力矩阵与 64 位额度检查。
func TestCompatRoute(t *testing.T) {
	setupCompatTestDB(t)
	r := newCompatRouter()

	data := doJSON(t, r, "/api/system/compat")
	if data["engine"] != "sqlite" {
		t.Errorf("engine = %v, want sqlite", data["engine"])
	}
	if data["quota_64bit_ok"] != true {
		t.Errorf("quota_64bit_ok = %v, want true (BIGINT columns)", data["quota_64bit_ok"])
	}
	caps, _ := data["capabilities"].([]interface{})
	if len(caps) == 0 {
		t.Fatalf("capabilities empty")
	}

	// 订阅 / 缓存 / 追踪三项应判定为 full
	levels := map[string]string{}
	for _, c := range caps {
		m, _ := c.(map[string]interface{})
		levels[m["key"].(string)] = m["level"].(string)
	}
	for _, key := range []string{"subscription", "cache_metrics", "request_trace", "upstream_trace"} {
		if levels[key] != "full" {
			t.Errorf("%s level = %s, want full", key, levels[key])
		}
	}
}
