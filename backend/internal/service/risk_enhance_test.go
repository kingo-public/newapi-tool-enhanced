package service

import (
	"testing"
	"time"

	"github.com/new-api-tools/backend/internal/database"
)

// TestSessionOverview 校验会话风控总览。
func TestSessionOverview(t *testing.T) {
	db := installSQLiteForTests(t)
	now := time.Now().Unix()
	day := int64(86400)

	stmts := []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT, "group" TEXT, auth_version INTEGER DEFAULT 1, deleted_at TEXT)`,
		`CREATE TABLE user_sessions (
			sid TEXT PRIMARY KEY, user_id INTEGER, version INTEGER, user_auth_version INTEGER,
			status TEXT, refresh_hash TEXT, login_method TEXT, ip TEXT, user_agent TEXT,
			created_at INTEGER, last_active_at INTEGER, expires_at INTEGER, revoked_at INTEGER, revoked_reason TEXT)`,
		`INSERT INTO users VALUES (1,'alice','vip',3,NULL),(2,'bob','default',1,NULL),(3,'carol','default',1,NULL)`,
		// alice 两个活跃会话（不同 IP），bob 一个已撤销会话，carol 一个 8 天未活跃的活跃会话
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("exec: %v\n%s", err, q)
		}
	}

	rows := []struct {
		sid     string
		uid     int64
		status  string
		method  string
		ip      string
		created int64
		active  int64
		revoked int64
		reason  string
	}{
		{"sid-alice-1", 1, "active", "password", "1.1.1.1", now - 2*day, now - 3600, 0, ""},
		{"sid-alice-2", 1, "active", "github", "2.2.2.2", now - 1*day, now - 600, 0, ""},
		{"sid-bob-1", 2, "revoked", "password", "3.3.3.3", now - 3*day, now - 2*day, now - 2*day, "logout_all"},
		{"sid-carol-1", 3, "active", "password", "4.4.4.4", now - 10*day, now - 8*day, 0, ""},
	}
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO user_sessions
			(sid,user_id,version,user_auth_version,status,refresh_hash,login_method,ip,user_agent,created_at,last_active_at,expires_at,revoked_at,revoked_reason)
			VALUES (?,?,1,1,?, 'h', ?, ?, 'UA', ?, ?, ?, ?, ?)`,
			r.sid, r.uid, r.status, r.method, r.ip, r.created, r.active, now+30*day, r.revoked, r.reason); err != nil {
			t.Fatalf("insert session: %v", err)
		}
	}

	schema := schemaWith(map[string][]string{
		"users":         {"id", "username", "group", "auth_version"},
		"user_sessions": {"sid", "user_id", "status", "login_method", "ip", "created_at", "last_active_at", "expires_at", "revoked_at", "revoked_reason"},
	})
	svc := newSessionRiskServiceWith(database.Get(), schema)

	ov, err := svc.GetOverview(30, true)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if !ov.Supported {
		t.Fatalf("expected supported: %s", ov.Reason)
	}
	if ov.Total != 4 || ov.Active != 3 || ov.Revoked != 1 {
		t.Errorf("total/active/revoked = %d/%d/%d, want 4/3/1", ov.Total, ov.Active, ov.Revoked)
	}
	if ov.Users != 3 {
		t.Errorf("users = %d, want 3", ov.Users)
	}
	if ov.StaleActive != 1 {
		t.Errorf("stale = %d, want 1 (carol 8 天未活跃)", ov.StaleActive)
	}
	if ov.ForcedLogoutUsers != 1 {
		t.Errorf("forced logout users = %d, want 1 (alice auth_version=3)", ov.ForcedLogoutUsers)
	}
	if len(ov.ByLoginMethod) == 0 {
		t.Error("expected login method distribution")
	}

	// 异常：min_ips=2 时 alice 命中
	an, err := svc.GetAnomalies(30, 2, 10)
	if err != nil {
		t.Fatalf("anomalies: %v", err)
	}
	multi, _ := an["multi_ip_users"].([]map[string]interface{})
	if len(multi) != 1 {
		t.Fatalf("multi ip users = %d, want 1", len(multi))
	}
	if toInt64(multi[0]["user_id"]) != 1 || toInt64(multi[0]["ip_count"]) != 2 {
		t.Errorf("unexpected multi ip row: %+v", multi[0])
	}
	ips, _ := multi[0]["ips"].([]string)
	if len(ips) != 2 {
		t.Errorf("ips = %v, want 2 entries", multi[0]["ips"])
	}

	shared, _ := an["shared_ips"].([]map[string]interface{})
	if len(shared) != 0 {
		t.Errorf("shared ips should be empty (每个 IP 仅 1 用户), got %+v", shared)
	}

	reasons, _ := an["revoked_reasons"].([]map[string]interface{})
	if len(reasons) != 1 || toString(reasons[0]["reason"]) != "logout_all" {
		t.Errorf("unexpected revoked reasons: %+v", reasons)
	}

	stale, _ := an["stale_sessions"].([]map[string]interface{})
	if len(stale) != 1 || toInt64(stale[0]["user_id"]) != 3 {
		t.Errorf("unexpected stale sessions: %+v", stale)
	}
}

// TestSessionListPagination 校验会话列表筛选与 sid 脱敏。
func TestSessionListPagination(t *testing.T) {
	db := installSQLiteForTests(t)
	now := time.Now().Unix()
	for _, q := range []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT, "group" TEXT)`,
		`CREATE TABLE user_sessions (
			sid TEXT PRIMARY KEY, user_id INTEGER, status TEXT, login_method TEXT, ip TEXT, user_agent TEXT,
			created_at INTEGER, last_active_at INTEGER, expires_at INTEGER, revoked_at INTEGER, revoked_reason TEXT, user_auth_version INTEGER)`,
		`INSERT INTO users VALUES (7,'alice','vip')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("exec: %v", err)
		}
	}
	for i, sid := range []string{"abcdefgh-1111", "abcdefgh-2222"} {
		if _, err := db.Exec(`INSERT INTO user_sessions VALUES (?,7,'active','password','9.9.9.9','Mozilla',?,?,?,0,'',1)`,
			sid, now-int64(i*60), now, now+3600); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}

	schema := schemaWith(map[string][]string{
		"users":         {"id", "username", "group"},
		"user_sessions": {"sid", "user_id", "status", "login_method", "ip", "user_agent", "created_at", "last_active_at", "expires_at", "revoked_at", "revoked_reason", "user_auth_version"},
	})
	svc := newSessionRiskServiceWith(database.Get(), schema)

	res, err := svc.ListSessions(SessionListParams{Page: 1, PageSize: 10, Status: "active"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if res["total"] != int64(2) {
		t.Errorf("total = %v, want 2", res["total"])
	}
	items, _ := res["items"].([]SessionRow)
	if len(items) != 2 {
		t.Fatalf("items = %d", len(items))
	}
	if items[0].Username != "alice" || items[0].UserGroup != "vip" {
		t.Errorf("unexpected row: %+v", items[0])
	}
	if items[0].SIDPrefix == "abcdefgh-1111" {
		t.Error("sid should be shortened")
	}
}

// TestSessionUnsupported 缺表时降级。
func TestSessionUnsupported(t *testing.T) {
	installSQLiteForTests(t)
	svc := newSessionRiskServiceWith(database.Get(), schemaWith(map[string][]string{"users": {"id"}}))

	ov, err := svc.GetOverview(7, true)
	if err != nil || ov.Supported || ov.Reason == "" {
		t.Fatalf("expected unsupported with reason, got %+v err=%v", ov, err)
	}
	res, err := svc.ListSessions(SessionListParams{})
	if err != nil || res["supported"] != false {
		t.Fatalf("expected unsupported list, got %+v err=%v", res, err)
	}
}

// TestAuditOverviewAndEvents 校验审计风控总览与安全事件。
func TestAuditOverviewAndEvents(t *testing.T) {
	db := installSQLiteForTests(t)
	now := time.Now().Unix()

	for _, q := range []string{
		`CREATE TABLE audit_logs (
			id INTEGER PRIMARY KEY, event_id TEXT, user_id INTEGER, username TEXT, actor_role INTEGER,
			created_at INTEGER, category TEXT, action TEXT, token_ref TEXT, auth_method TEXT, ip TEXT,
			user_agent TEXT, method TEXT, route TEXT, status INTEGER, success INTEGER, request_id TEXT,
			content TEXT, other TEXT)`,
		`INSERT INTO audit_logs (id,event_id,user_id,username,actor_role,created_at,category,action,auth_method,ip,method,route,status,success,content)
		 VALUES (1,'e1',1,'alice',1,?,'login','login_password','password','1.1.1.1','POST','/api/user/login',200,1,'ok')`,
		`INSERT INTO audit_logs (id,event_id,user_id,username,actor_role,created_at,category,action,auth_method,ip,method,route,status,success,content)
		 VALUES (2,'e2',2,'bob',1,?,'login','login_password','password','2.2.2.2','POST','/api/user/login',401,0,'bad password')`,
		`INSERT INTO audit_logs (id,event_id,user_id,username,actor_role,created_at,category,action,auth_method,ip,method,route,status,success,content)
		 VALUES (3,'e3',2,'bob',1,?,'login','login_password','password','2.2.2.2','POST','/api/user/login',401,0,'bad password')`,
		`INSERT INTO audit_logs (id,event_id,user_id,username,actor_role,created_at,category,action,auth_method,ip,method,route,status,success,content)
		 VALUES (4,'e4',1,'alice',1,?,'operation','channel_update','session','1.1.1.1','PUT','/api/channel/1',200,1,'update channel')`,
		`INSERT INTO audit_logs (id,event_id,user_id,username,actor_role,created_at,category,action,auth_method,ip,method,route,status,success,content)
		 VALUES (5,'e5',1,'alice',1,?,'access_token','create','access_token','1.1.1.1','POST','/api/user/token',200,1,'create token')`,
	} {
		if _, err := db.Exec(q, now-3600); err != nil {
			t.Fatalf("exec: %v\n%s", err, q)
		}
	}

	schema := schemaWith(map[string][]string{
		"audit_logs": {"id", "event_id", "user_id", "username", "actor_role", "created_at", "category", "action",
			"token_ref", "auth_method", "ip", "user_agent", "method", "route", "status", "success", "request_id", "content", "other"},
	})
	svc := newAuditRiskServiceWith(database.Get(), schema)

	ov, err := svc.GetOverview(7, true)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if !ov.Supported {
		t.Fatalf("expected supported: %s", ov.Reason)
	}
	if ov.Total != 5 || ov.Success != 3 || ov.Failed != 2 {
		t.Errorf("total/success/failed = %d/%d/%d, want 5/3/2", ov.Total, ov.Success, ov.Failed)
	}
	if ov.FailureRate < 39.9 || ov.FailureRate > 40.1 {
		t.Errorf("failure rate = %v, want 40", ov.FailureRate)
	}
	if len(ov.ByCategory) == 0 {
		t.Error("expected category distribution")
	}

	ev, err := svc.GetSecurityEvents(7, 20)
	if err != nil {
		t.Fatalf("security events: %v", err)
	}
	loginFails, _ := ev["login_failures_by_user"].([]map[string]interface{})
	if len(loginFails) != 1 || toInt64(loginFails[0]["failures"]) != 2 {
		t.Fatalf("unexpected login failures: %+v", loginFails)
	}
	ips, _ := ev["login_failures_by_ip"].([]map[string]interface{})
	if len(ips) != 1 || toString(ips[0]["ip"]) != "2.2.2.2" {
		t.Errorf("unexpected login failure ips: %+v", ips)
	}
	sensitive, _ := ev["sensitive_operations"].([]map[string]interface{})
	if len(sensitive) != 1 {
		t.Errorf("sensitive operations = %d, want 1", len(sensitive))
	}
	tokenEvents, _ := ev["access_token_events"].([]map[string]interface{})
	if len(tokenEvents) != 1 || toString(tokenEvents[0]["action"]) != "create" {
		t.Errorf("unexpected token events: %+v", tokenEvents)
	}

	// 列表筛选：只看失败
	list, err := svc.List(AuditListParams{Page: 1, PageSize: 10, OnlyFailed: true})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if list["total"] != int64(2) {
		t.Errorf("failed total = %v, want 2", list["total"])
	}
	items, _ := list["items"].([]AuditRow)
	if len(items) != 2 || items[0].Success {
		t.Errorf("unexpected failed items: %+v", items)
	}
}

// TestAuditUnsupported 缺 audit_logs 时降级。
func TestAuditUnsupported(t *testing.T) {
	installSQLiteForTests(t)
	svc := newAuditRiskServiceWith(database.Get(), schemaWith(map[string][]string{"logs": {"id"}}))
	ov, err := svc.GetOverview(7, true)
	if err != nil || ov.Supported || ov.Reason == "" {
		t.Fatalf("expected unsupported, got %+v err=%v", ov, err)
	}
}

// TestRetryStorms 校验重试风暴识别。
func TestRetryStorms(t *testing.T) {
	db := installSQLiteForTests(t)
	now := time.Now().Unix()

	for _, q := range []string{
		`CREATE TABLE channels (id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE logs (id INTEGER PRIMARY KEY, user_id INTEGER, created_at INTEGER, type INTEGER,
			username TEXT, model_name TEXT, quota INTEGER, use_time INTEGER, channel_id INTEGER,
			request_id TEXT, upstream_request_id TEXT)`,
		`INSERT INTO channels VALUES (1,'openai-main'),(2,'claude-main')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("exec: %v", err)
		}
	}
	// req-A：3 条日志，2 条失败，跨 2 个渠道；req-B：2 条（低于阈值）
	logs := []struct {
		id, typ, ch int64
		req         string
		quota       int64
	}{
		{1, 5, 1, "req-A", 0}, {2, 5, 2, "req-A", 0}, {3, 2, 1, "req-A", 1000},
		{4, 2, 1, "req-B", 500}, {5, 2, 1, "req-B", 500},
	}
	for _, l := range logs {
		if _, err := db.Exec(`INSERT INTO logs (id,user_id,created_at,type,username,model_name,quota,use_time,channel_id,request_id,upstream_request_id)
			VALUES (?,9,?,?, 'alice','gpt-5',?,100,?,?,'')`, l.id, now-60, l.typ, l.quota, l.ch, l.req); err != nil {
			t.Fatalf("insert log: %v", err)
		}
	}

	schema := schemaWith(map[string][]string{
		"logs": {"id", "user_id", "created_at", "type", "username", "model_name", "quota", "use_time", "channel_id", "request_id", "upstream_request_id"},
	})
	svc := newRequestAnomalyServiceWith(database.Get(), schema)

	res, err := svc.GetRetryStorms(1, 3, 10)
	if err != nil {
		t.Fatalf("retry storms: %v", err)
	}
	if res["supported"] != true {
		t.Fatalf("expected supported: %v", res["reason"])
	}
	items, _ := res["items"].([]RetryStormRow)
	if len(items) != 1 {
		t.Fatalf("storms = %d, want 1", len(items))
	}
	if items[0].RequestID != "req-A" || items[0].LogCount != 3 || items[0].FailedCount != 2 || items[0].ChannelCount != 2 {
		t.Errorf("unexpected storm: %+v", items[0])
	}

	// 渠道失败率
	cf, err := svc.GetChannelFailures(1, 1, 10)
	if err != nil {
		t.Fatalf("channel failures: %v", err)
	}
	rows, _ := cf["items"].([]ChannelFailureRow)
	if len(rows) != 2 {
		t.Fatalf("channel rows = %d, want 2", len(rows))
	}
	if rows[0].ChannelID != 2 || rows[0].FailureRate < 99 {
		t.Errorf("expected channel 2 at 100%% failure first, got %+v", rows[0])
	}
	if rows[0].ChannelName != "claude-main" {
		t.Errorf("channel name not filled: %+v", rows[0])
	}
}

// TestRetryStormsUnsupported 缺 request_id 列时降级。
func TestRetryStormsUnsupported(t *testing.T) {
	installSQLiteForTests(t)
	schema := schemaWith(map[string][]string{"logs": {"id", "user_id", "created_at", "type"}})
	svc := newRequestAnomalyServiceWith(database.Get(), schema)
	res, err := svc.GetRetryStorms(1, 3, 10)
	if err != nil {
		t.Fatalf("should not error: %v", err)
	}
	if res["supported"] != false || res["reason"] == "" {
		t.Fatalf("expected unsupported, got %+v", res)
	}
}

// TestCacheAnomalies 校验「只写不读」模型识别。
func TestCacheAnomalies(t *testing.T) {
	db := installSQLiteForTests(t)
	now := time.Now().Unix()
	for _, q := range []string{
		`CREATE TABLE quota_data (id INTEGER PRIMARY KEY, model_name TEXT, created_at INTEGER,
			token_used INTEGER, quota INTEGER, cache_read_tokens INTEGER, cache_creation_tokens INTEGER)`,
		`INSERT INTO quota_data VALUES (1,'gpt-5',?,1000,5000,0,400)`,
		`INSERT INTO quota_data VALUES (2,'claude-4',?,2000,9000,1500,100)`,
	} {
		if _, err := db.Exec(q, now-3600); err != nil {
			t.Fatalf("exec: %v\n%s", err, q)
		}
	}

	// 主库 schema：quota_data 带缓存列
	schema := schemaWith(map[string][]string{
		"quota_data": {"id", "model_name", "created_at", "token_used", "quota", "cache_read_tokens", "cache_creation_tokens"},
	})
	// GetCacheAnomalies 内部用 compat.Detect(s.db) 真实探测 sqlite 表结构。
	svc := newRequestAnomalyServiceWith(database.Get(), schema)

	res, err := svc.GetCacheAnomalies(7, 10)
	if err != nil {
		t.Fatalf("cache anomalies: %v", err)
	}
	if res["supported"] != true {
		t.Fatalf("expected supported: %v", res["reason"])
	}
	items, _ := res["items"].([]CacheAnomalyRow)
	if len(items) != 1 || items[0].ModelName != "gpt-5" {
		t.Fatalf("unexpected items: %+v", items)
	}
	if items[0].CacheCreationTokens != 400 || items[0].CacheReadTokens != 0 {
		t.Errorf("unexpected row: %+v", items[0])
	}
}
