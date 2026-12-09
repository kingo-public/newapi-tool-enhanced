package service

import (
	"testing"

	"github.com/new-api-tools/backend/internal/compat"
	"github.com/new-api-tools/backend/internal/database"
)

// schemaWith 构造一个只声明部分表/列的 schema 快照。
func schemaWith(tables map[string][]string) *compat.Schema {
	s := &compat.Schema{
		Tables:      map[string]bool{},
		Columns:     map[string]map[string]bool{},
		ColumnTypes: map[string]map[string]string{},
	}
	for table, cols := range tables {
		s.Tables[table] = true
		s.Columns[table] = map[string]bool{}
		s.ColumnTypes[table] = map[string]string{}
		for _, c := range cols {
			s.Columns[table][c] = true
		}
	}
	return s
}

// TestMonthlyAmount 校验套餐价格按月折算（MRR 计算基础）。
func TestMonthlyAmount(t *testing.T) {
	cases := []struct {
		name          string
		price         float64
		unit          string
		value         int64
		customSeconds int64
		want          float64
	}{
		{"monthly", 30, "month", 1, 0, 30},
		{"quarterly", 90, "month", 3, 0, 30},
		{"yearly", 360, "year", 1, 0, 30},
		{"daily", 1, "day", 1, 0, 30},
		{"weekly", 7, "week", 1, 0, 30},
		{"custom30d", 30, "custom", 1, 30 * 86400, 30},
		{"zeroPrice", 0, "month", 1, 0, 0},
	}
	for _, c := range cases {
		got := monthlyAmount(c.price, c.unit, c.value, c.customSeconds)
		if diff := got - c.want; diff > 0.01 || diff < -0.01 {
			t.Errorf("%s: monthlyAmount=%v want %v", c.name, got, c.want)
		}
	}
}

// TestSubscriptionOverview 覆盖 rc.5x 订阅三表的核心汇总。
func TestSubscriptionOverview(t *testing.T) {
	db := installSQLiteForTests(t)

	stmts := []string{
		`CREATE TABLE subscription_plans (
			id INTEGER PRIMARY KEY, title TEXT, subtitle TEXT, price_amount REAL, currency TEXT,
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
		`INSERT INTO subscription_plans (id, title, price_amount, currency, duration_unit, duration_value,
			total_amount, enabled, sort_order, allow_balance_pay, allow_wallet_overflow, downgrade_group)
		 VALUES (1, 'Pro', 30.0, 'USD', 'month', 1, 500000, 1, 0, 1, 1, 'default')`,
		`INSERT INTO user_subscriptions (id, user_id, plan_id, amount_total, amount_used, start_time, end_time, status)
		 VALUES (1, 100, 1, 500000, 250000, 1, 9999999999, 'active'),
		        (2, 101, 1, 500000, 0, 1, 9999999999, 'active'),
		        (3, 102, 1, 500000, 500000, 1, 100, 'expired')`,
		`INSERT INTO subscription_orders (id, user_id, plan_id, money, trade_no, payment_method, payment_provider, status, create_time)
		 VALUES (1, 100, 1, 30.0, 'T1', 'stripe', 'stripe', 'success', 1),
		        (2, 101, 1, 30.0, 'T2', 'creem', 'creem', 'pending', 1)`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("exec failed: %v\n%s", err, q)
		}
	}

	schema := schemaWith(map[string][]string{
		"subscription_plans":   {"id", "title", "price_amount", "currency", "duration_unit", "duration_value", "enabled"},
		"user_subscriptions":   {"id", "user_id", "plan_id", "amount_total", "amount_used", "status", "downgrade_group", "allow_wallet_overflow"},
		"subscription_orders":  {"id", "user_id", "plan_id", "money", "status", "create_time", "payment_provider", "payment_method", "trade_no"},
	})

	svc := newSubscriptionServiceWith(database.Get(), schema)
	ov, err := svc.GetOverview(true)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if !ov.Supported {
		t.Fatalf("expected supported, got reason=%s", ov.Reason)
	}
	if ov.PlansTotal != 1 || ov.PlansEnabled != 1 {
		t.Errorf("plans total/enabled = %d/%d, want 1/1", ov.PlansTotal, ov.PlansEnabled)
	}
	if ov.SubscriptionsTotal != 3 || ov.SubscriptionsActive != 2 {
		t.Errorf("subs total/active = %d/%d, want 3/2", ov.SubscriptionsTotal, ov.SubscriptionsActive)
	}
	if ov.MRR != 60 {
		t.Errorf("MRR = %v, want 60", ov.MRR)
	}
	if ov.ARR != 720 {
		t.Errorf("ARR = %v, want 720", ov.ARR)
	}
	if ov.QuotaTotal != 1000000 || ov.QuotaUsed != 250000 {
		t.Errorf("quota total/used = %d/%d, want 1000000/250000", ov.QuotaTotal, ov.QuotaUsed)
	}
	if ov.OrdersTotal != 2 || ov.OrdersSuccess != 1 || ov.OrdersPending != 1 {
		t.Errorf("orders = %d/%d/%d, want 2/1/1", ov.OrdersTotal, ov.OrdersSuccess, ov.OrdersPending)
	}
	if ov.RevenueTotal != 30 {
		t.Errorf("revenue total = %v, want 30", ov.RevenueTotal)
	}
	if ov.OrdersByStatus["success"] != 1 {
		t.Errorf("by status success = %d, want 1", ov.OrdersByStatus["success"])
	}
}

// TestSubscriptionUnsupported 校验缺表时优雅降级而不是报错。
func TestSubscriptionUnsupported(t *testing.T) {
	installSQLiteForTests(t)
	svc := newSubscriptionServiceWith(database.Get(), schemaWith(map[string][]string{"users": {"id"}}))

	ov, err := svc.GetOverview(true)
	if err != nil {
		t.Fatalf("overview should not error: %v", err)
	}
	if ov.Supported {
		t.Fatal("expected unsupported")
	}
	if ov.Reason == "" {
		t.Fatal("expected reason")
	}

	plans, err := svc.ListPlans()
	if err != nil {
		t.Fatalf("plans should not error: %v", err)
	}
	if plans["supported"] != false {
		t.Fatalf("plans supported = %v, want false", plans["supported"])
	}
}

// TestSubscriptionListPagination 校验分页与状态过滤。
func TestSubscriptionListPagination(t *testing.T) {
	db := installSQLiteForTests(t)
	stmts := []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT, email TEXT, "group" TEXT)`,
		`CREATE TABLE subscription_plans (id INTEGER PRIMARY KEY, title TEXT)`,
		`CREATE TABLE user_subscriptions (
			id INTEGER PRIMARY KEY, user_id INTEGER, plan_id INTEGER, amount_total INTEGER, amount_used INTEGER,
			start_time INTEGER, end_time INTEGER, status TEXT, source TEXT, last_reset_time INTEGER,
			next_reset_time INTEGER, upgrade_group TEXT, prev_user_group TEXT, downgrade_group TEXT,
			allow_wallet_overflow INTEGER, created_at INTEGER, updated_at INTEGER)`,
		`INSERT INTO users (id, username, email, "group") VALUES (7, 'alice', 'a@example.com', 'vip')`,
		`INSERT INTO subscription_plans (id, title) VALUES (1, 'Pro')`,
		`INSERT INTO user_subscriptions (id, user_id, plan_id, amount_total, amount_used, start_time, end_time, status, created_at)
		 VALUES (11, 7, 1, 1000, 400, 1, 9999999999, 'active', 10),
		        (12, 7, 1, 1000, 1000, 1, 100, 'expired', 20)`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("exec failed: %v\n%s", err, q)
		}
	}

	schema := schemaWith(map[string][]string{
		"users":               {"id", "username", "email", "group"},
		"subscription_plans":  {"id", "title"},
		"user_subscriptions":  {"id", "user_id", "plan_id", "amount_total", "amount_used", "status", "downgrade_group", "allow_wallet_overflow", "created_at"},
	})
	svc := newSubscriptionServiceWith(database.Get(), schema)

	res, err := svc.ListSubscriptions(SubscriptionListParams{Page: 1, PageSize: 10, Status: "active"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if res["total"] != int64(1) {
		t.Errorf("total = %v, want 1", res["total"])
	}
	items, _ := res["items"].([]SubscriptionRow)
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	if items[0].Username != "alice" || items[0].PlanTitle != "Pro" || items[0].UserGroup != "vip" {
		t.Errorf("unexpected row: %+v", items[0])
	}
	if items[0].UsagePercent != 40 {
		t.Errorf("usage percent = %v, want 40", items[0].UsagePercent)
	}
}

// TestCacheOverview 校验缓存命中率与节省估算。
func TestCacheOverview(t *testing.T) {
	db := installSQLiteForTests(t)
	stmts := []string{
		`CREATE TABLE quota_data (
			id INTEGER PRIMARY KEY, user_id INTEGER, username TEXT, model_name TEXT, created_at INTEGER,
			use_group TEXT, token_id INTEGER, channel_id INTEGER, node_name TEXT,
			token_used INTEGER, count INTEGER, quota INTEGER, cache_read_tokens INTEGER, cache_creation_tokens INTEGER)`,
		`INSERT INTO quota_data (id, user_id, username, model_name, created_at, token_used, quota, cache_read_tokens, cache_creation_tokens)
		 VALUES (1, 1, 'alice', 'gpt-5', strftime('%s','now'), 1000, 5000, 400, 100),
		        (2, 1, 'alice', 'gpt-5', strftime('%s','now'), 1000, 5000, 600, 0)`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("exec failed: %v\n%s", err, q)
		}
	}

	schema := schemaWith(map[string][]string{
		"quota_data": {"id", "model_name", "created_at", "token_used", "quota", "cache_read_tokens", "cache_creation_tokens", "channel_id", "use_group", "node_name", "username"},
	})
	svc := newCacheInsightsServiceWith(database.Get(), schema)

	ov, err := svc.GetOverview(7, true)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if !ov.Supported {
		t.Fatalf("expected supported, reason=%s", ov.Reason)
	}
	if ov.Requests != 2 || ov.TotalTokens != 2000 || ov.CacheReadTokens != 1000 {
		t.Errorf("totals = %d/%d/%d, want 2/2000/1000", ov.Requests, ov.TotalTokens, ov.CacheReadTokens)
	}
	if ov.CacheReadRatio != 50 {
		t.Errorf("cache read ratio = %v, want 50", ov.CacheReadRatio)
	}
	if !ov.HasExportData {
		t.Error("expected has_export_data")
	}

	bd, err := svc.GetBreakdown("model", 7, 10)
	if err != nil {
		t.Fatalf("breakdown: %v", err)
	}
	items, _ := bd["items"].([]CacheBreakdownRow)
	if len(items) != 1 || items[0].Key != "gpt-5" || items[0].CacheReadRatio != 50 {
		t.Fatalf("unexpected breakdown: %+v", bd["items"])
	}
}

// TestCacheUnsupportedWithoutColumn 老版本 quota_data 缺少缓存列时应降级。
func TestCacheUnsupportedWithoutColumn(t *testing.T) {
	installSQLiteForTests(t)
	schema := schemaWith(map[string][]string{"quota_data": {"id", "model_name", "token_used", "quota"}})
	svc := newCacheInsightsServiceWith(database.Get(), schema)

	ov, err := svc.GetOverview(7, true)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if ov.Supported {
		t.Fatal("expected unsupported")
	}
	if ov.Reason == "" {
		t.Fatal("expected reason")
	}
}

// TestRequestTrace 校验按 request_id 聚合重试链。
func TestRequestTrace(t *testing.T) {
	db := installSQLiteForTests(t)
	stmts := []string{
		`CREATE TABLE logs (
			id INTEGER PRIMARY KEY, user_id INTEGER, created_at INTEGER, type INTEGER, content TEXT,
			username TEXT, token_name TEXT, model_name TEXT, quota INTEGER, prompt_tokens INTEGER,
			completion_tokens INTEGER, use_time INTEGER, is_stream INTEGER, channel_id INTEGER,
			token_id INTEGER, "group" TEXT, ip TEXT, request_id TEXT, upstream_request_id TEXT, other TEXT)`,
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT, email TEXT, display_name TEXT, status INTEGER, "group" TEXT, quota INTEGER, used_quota INTEGER, request_count INTEGER)`,
		`CREATE TABLE tokens (id INTEGER PRIMARY KEY, name TEXT, status INTEGER, remain_quota INTEGER, unlimited_quota INTEGER, expired_time INTEGER, "group" TEXT, used_quota INTEGER)`,
		`CREATE TABLE channels (id INTEGER PRIMARY KEY, name TEXT, type INTEGER, status INTEGER, priority INTEGER, weight INTEGER)`,
		`INSERT INTO users VALUES (9, 'bob', 'b@example.com', 'Bob', 1, 'default', 100, 50, 3)`,
		`INSERT INTO tokens VALUES (5, 'cli', 1, 900, 0, -1, 'default', 10)`,
		`INSERT INTO channels VALUES (3, 'openai-main', 1, 1, 0, 0)`,
		`INSERT INTO logs (id, user_id, created_at, type, content, model_name, quota, use_time, channel_id, token_id, request_id, upstream_request_id, other)
		 VALUES (1, 9, 1000, 2, 'upstream error', 'gpt-5', 0, 120, 3, 5, 'req-abc', 'up-1', '{"cache_tokens":10}'),
		        (2, 9, 1001, 2, 'ok', 'gpt-5', 700, 900, 3, 5, 'req-abc', 'up-1', '')`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("exec failed: %v\n%s", err, q)
		}
	}

	schema := schemaWith(map[string][]string{
		"logs": {"id", "user_id", "created_at", "type", "content", "model_name", "quota", "channel_id", "token_id", "group", "request_id", "upstream_request_id", "other"},
	})
	svc := newRequestTraceServiceWith(database.Get(), schema)

	res, err := svc.Trace(TraceParams{RequestID: "req-abc"})
	if err != nil {
		t.Fatalf("trace: %v", err)
	}
	if !res.Supported || !res.Found {
		t.Fatalf("expected found, got supported=%v found=%v reason=%s", res.Supported, res.Found, res.Reason)
	}
	if len(res.Entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(res.Entries))
	}
	if res.TotalCost != 700 {
		t.Errorf("total quota = %d, want 700", res.TotalCost)
	}
	if res.User == nil || res.User["username"] != "bob" {
		t.Errorf("user lookup failed: %+v", res.User)
	}
	if res.Token == nil || res.Token["name"] != "cli" {
		t.Errorf("token lookup failed: %+v", res.Token)
	}
	if res.Channel == nil || res.Channel["name"] != "openai-main" {
		t.Errorf("channel lookup failed: %+v", res.Channel)
	}
	if len(res.Timeline) != 2 {
		t.Errorf("timeline = %d, want 2", len(res.Timeline))
	}
	// 时间线按时间正序：先 1000 后 1001
	if toInt64(res.Timeline[0]["created_at"]) != 1000 {
		t.Errorf("timeline order wrong: %+v", res.Timeline[0])
	}
	parsed := false
	for _, e := range res.Entries {
		if e.OtherParsed != nil {
			parsed = true
		}
	}
	if !parsed {
		t.Errorf("expected other JSON parsed, entries=%+v", res.Entries)
	}
}

// TestRequestTraceUnsupported 老日志库缺少 request_id 时应降级。
func TestRequestTraceUnsupported(t *testing.T) {
	installSQLiteForTests(t)
	schema := schemaWith(map[string][]string{"logs": {"id", "user_id", "created_at", "type"}})
	svc := newRequestTraceServiceWith(database.Get(), schema)

	res, err := svc.Trace(TraceParams{RequestID: "x"})
	if err != nil {
		t.Fatalf("trace: %v", err)
	}
	if res.Supported {
		t.Fatal("expected unsupported")
	}
	if res.Reason == "" {
		t.Fatal("expected reason")
	}
}

// TestCompatQuota64 校验 32/64 位额度列识别（new-api v1.0.0 强制 bigint）。
func TestCompatQuota64(t *testing.T) {
	installSQLiteForTests(t)

	okSchema := schemaWith(map[string][]string{"users": {"quota", "used_quota", "aff_quota", "aff_history"}})
	okSchema.ColumnTypes["users"] = map[string]string{
		"quota": "bigint", "used_quota": "bigint", "aff_quota": "bigint", "aff_history": "bigint",
	}
	svc := newCompatServiceWith(database.Get(), okSchema)
	checks := svc.checkQuota64()
	for _, c := range checks {
		if !c.OK || c.Bits != 64 {
			t.Errorf("expected 64-bit ok for %s, got %+v", c.Column, c)
		}
	}

	badSchema := schemaWith(map[string][]string{"users": {"quota", "used_quota"}})
	badSchema.ColumnTypes["users"] = map[string]string{"quota": "int", "used_quota": "integer"}
	svc = newCompatServiceWith(database.Get(), badSchema)
	failed := 0
	for _, c := range svc.checkQuota64() {
		if !c.OK {
			failed++
			if c.Bits != 32 {
				t.Errorf("expected 32-bit for %s, got %+v", c.Column, c)
			}
		}
	}
	if failed != 2 {
		t.Errorf("failed columns = %d, want 2", failed)
	}
}

// TestCompatCapabilityLevels 校验能力矩阵 full/partial/missing 判定。
func TestCompatCapabilityLevels(t *testing.T) {
	installSQLiteForTests(t)
	schema := schemaWith(map[string][]string{
		"subscription_plans":  {"id", "title", "allow_balance_pay"},
		"user_subscriptions":  {"id", "allow_wallet_overflow"},
		"subscription_orders": {"id"},
		"quota_data":          {"id", "cache_read_tokens", "cache_creation_tokens"},
	})
	svc := newCompatServiceWith(database.Get(), schema)
	caps := svc.capabilities()

	byKey := map[string]Capability{}
	for _, c := range caps {
		byKey[c.Key] = c
	}

	if got := byKey["subscription"].Level; got != "full" {
		t.Errorf("subscription level = %s, want full", got)
	}
	if got := byKey["cache_metrics"].Level; got != "full" {
		t.Errorf("cache_metrics level = %s, want full", got)
	}
	if got := byKey["quota_dimensions"].Level; got != "missing" {
		t.Errorf("quota_dimensions level = %s, want missing", got)
	}
	if got := byKey["request_trace"].Level; got != "missing" {
		t.Errorf("request_trace level = %s, want missing", got)
	}
}
