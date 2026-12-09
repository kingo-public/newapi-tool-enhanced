package service

import (
	"strings"
	"testing"
	"time"

	"github.com/new-api-tools/backend/internal/database"
)

// TestRiskScoreEvaluate 校验规则命中、分值与等级。
func TestRiskScoreEvaluate(t *testing.T) {
	db := installSQLiteForTests(t)
	now := time.Now().Unix()
	offset := timezoneOffsetSeconds()

	for _, q := range []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT, "group" TEXT, status INTEGER, created_at INTEGER, deleted_at TEXT)`,
		`CREATE TABLE channels (id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE logs (id INTEGER PRIMARY KEY, user_id INTEGER, created_at INTEGER, type INTEGER,
			username TEXT, model_name TEXT, quota INTEGER, use_time INTEGER, channel_id INTEGER,
			token_id INTEGER, ip TEXT, request_id TEXT, upstream_request_id TEXT)`,
		`CREATE TABLE user_sessions (sid TEXT PRIMARY KEY, user_id INTEGER, status TEXT, ip TEXT,
			login_method TEXT, created_at INTEGER, last_active_at INTEGER, expires_at INTEGER)`,
		`CREATE TABLE audit_logs (id INTEGER PRIMARY KEY, user_id INTEGER, category TEXT, success INTEGER, created_at INTEGER)`,
		`CREATE TABLE quota_data (id INTEGER PRIMARY KEY, user_id INTEGER, model_name TEXT, created_at INTEGER,
			token_used INTEGER, quota INTEGER, cache_read_tokens INTEGER, cache_creation_tokens INTEGER)`,
		// 高风险用户 1（新注册 1 天，额度高）；普通用户 2
		`INSERT INTO users VALUES (1,'badactor','default',1,?,NULL)`,
		`INSERT INTO users VALUES (2,'normal','default',1,?,NULL)`,
	} {
		var err error
		if strings.Count(q, "?") == 1 {
			_, err = db.Exec(q, now-86400)
		} else if strings.Count(q, "?") == 2 {
			_, err = db.Exec(q, now-86400, now-86400*30)
		} else {
			_, err = db.Exec(q)
		}
		if err != nil {
			t.Fatalf("exec: %v\n%s", err, q)
		}
	}

	// 本地时区：取本地 0 点后的第 1 小时作为夜间时间戳
	localMidnight := now - ((now + offset) % 86400)
	nightTs := localMidnight + 3600
	if nightTs > now {
		nightTs -= 86400
	}
	dayTs := localMidnight + 12*3600
	if dayTs > now {
		dayTs -= 86400
	}

	// 用户 1：60 条夜间请求 + 40 条白天请求；6 个 IP；10 个 token（平均每令牌 10 次）；40% 失败
	ipList := []string{"10.0.0.1", "10.0.0.2", "10.0.0.3", "10.0.0.4", "10.0.0.5", "10.0.0.6"}
	id := 1
	for i := 0; i < 100; i++ {
		typ := 2
		if i < 40 {
			typ = 5
		}
		ts := nightTs
		if i >= 60 {
			ts = dayTs
		}
		reqID := "req-" + string(rune('a'+i%10))
		if i < 3 {
			reqID = "storm-1" // 前 3 条构成一次重试风暴
		}
		if _, err := db.Exec(`INSERT INTO logs (id,user_id,created_at,type,username,model_name,quota,use_time,channel_id,token_id,ip,request_id,upstream_request_id)
			VALUES (?,1,?,?,'badactor','gpt-5',?,100,1,?,?,?,'')`,
			id, ts, typ, 20000, (i%10)+1, ipList[i%len(ipList)], reqID); err != nil {
			t.Fatalf("insert log: %v", err)
		}
		id++
	}
	// 用户 2：10 条白天成功请求，单 IP 单 token
	for i := 0; i < 10; i++ {
		if _, err := db.Exec(`INSERT INTO logs (id,user_id,created_at,type,username,model_name,quota,use_time,channel_id,token_id,ip,request_id,upstream_request_id)
			VALUES (?,2,?,2,'normal','gpt-5-mini',1000,100,1,9,'10.9.9.9',?,'')`,
			id, dayTs, "n-"+string(rune('a'+i))); err != nil {
			t.Fatalf("insert log: %v", err)
		}
		id++
	}

	// 共享登录 IP：用户 1 与用户 2 共用 10.9.9.9
	for _, row := range []struct {
		sid string
		uid int64
		ip  string
	}{
		{"s1", 1, "10.9.9.9"}, {"s2", 2, "10.9.9.9"},
		{"s3", 1, "10.0.0.1"}, {"s4", 1, "10.0.0.2"},
	} {
		if _, err := db.Exec(`INSERT INTO user_sessions (sid,user_id,status,ip,login_method,created_at,last_active_at,expires_at)
			VALUES (?,?,'active',?,'password',?,?,?)`, row.sid, row.uid, row.ip, now-3600, now-60, now+86400); err != nil {
			t.Fatalf("insert session: %v", err)
		}
	}

	// 登录失败 6 次
	for i := 0; i < 6; i++ {
		if _, err := db.Exec(`INSERT INTO audit_logs (user_id,category,success,created_at) VALUES (1,'login',0,?)`, now-600); err != nil {
			t.Fatalf("insert audit: %v", err)
		}
	}

	// 缓存只写不读
	if _, err := db.Exec(`INSERT INTO quota_data (user_id,model_name,created_at,token_used,quota,cache_read_tokens,cache_creation_tokens)
		VALUES (1,'gpt-5',?,5000,300000,0,2000)`, now-3600); err != nil {
		t.Fatalf("insert quota_data: %v", err)
	}

	schema := schemaWith(map[string][]string{
		"users":         {"id", "username", "group", "status", "created_at"},
		"logs":          {"id", "user_id", "created_at", "type", "username", "model_name", "quota", "use_time", "channel_id", "token_id", "ip", "request_id", "upstream_request_id"},
		"user_sessions": {"sid", "user_id", "status", "ip", "login_method", "created_at", "last_active_at", "expires_at"},
		"audit_logs":    {"id", "user_id", "category", "success", "created_at"},
		"quota_data":    {"id", "user_id", "model_name", "created_at", "token_used", "quota", "cache_read_tokens", "cache_creation_tokens"},
	})
	svc := newRiskScoreServiceWith(database.Get(), database.GetLog(), schema, schema)

	res, err := svc.Evaluate(RiskScoreParams{Window: "24h", Limit: 50, NoCache: true})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if res["supported"] != true {
		t.Fatalf("expected supported")
	}
	items, _ := res["items"].([]RiskUserRow)
	if len(items) < 1 {
		t.Fatalf("expected at least 1 scored user")
	}
	top := items[0]
	if top.UserID != 1 {
		t.Fatalf("top user = %d, want 1 (badactor)", top.UserID)
	}
	if top.Score < 60 || top.Level != "high" {
		t.Fatalf("expected high risk, got score=%d level=%s signals=%+v", top.Score, top.Level, top.Signals)
	}

	hit := map[string]bool{}
	for _, sg := range top.Signals {
		hit[sg.Key] = true
		if sg.Evidence == "" {
			t.Errorf("signal %s missing evidence", sg.Key)
		}
	}
	for _, key := range []string{"multi_ip", "shared_ip", "token_rotation", "high_failure", "retry_storm", "night_activity", "new_account", "login_failures", "cache_write_only"} {
		if !hit[key] {
			t.Errorf("expected signal %s to hit, got %v", key, hit)
		}
	}

	// 等级过滤
	highRes, err := svc.Evaluate(RiskScoreParams{Window: "24h", Level: "high", NoCache: true})
	if err != nil {
		t.Fatalf("evaluate high: %v", err)
	}
	highItems, _ := highRes["items"].([]RiskUserRow)
	for _, it := range highItems {
		if it.Level != "high" {
			t.Errorf("level filter leaked %s", it.Level)
		}
	}

	// 单用户详情
	one, err := svc.EvaluateUser(1, "24h")
	if err != nil {
		t.Fatalf("evaluate user: %v", err)
	}
	userRow, _ := one["user"].(RiskUserRow)
	if userRow.Score != top.Score {
		t.Errorf("user detail score = %d, list score = %d", userRow.Score, top.Score)
	}

	// CSV
	csv, err := svc.ExportRiskScoreCSV(RiskScoreParams{Window: "24h"})
	if err != nil {
		t.Fatalf("csv: %v", err)
	}
	if !strings.Contains(csv, "user_id,username") || !strings.Contains(csv, "badactor") {
		t.Errorf("unexpected csv head: %s", truncate(csv, 200))
	}
}

// TestRiskScoreSafeUser 校验无风险用户不被误判。
func TestRiskScoreSafeUser(t *testing.T) {
	db := installSQLiteForTests(t)
	now := time.Now().Unix()

	for _, q := range []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT, "group" TEXT, status INTEGER, created_at INTEGER, deleted_at TEXT)`,
		`CREATE TABLE logs (id INTEGER PRIMARY KEY, user_id INTEGER, created_at INTEGER, type INTEGER,
			username TEXT, model_name TEXT, quota INTEGER, use_time INTEGER, channel_id INTEGER,
			token_id INTEGER, ip TEXT, request_id TEXT, upstream_request_id TEXT)`,
		`INSERT INTO users VALUES (5,'gooduser','default',1,?,NULL)`,
	} {
		if _, err := db.Exec(q, now-86400*90); err != nil {
			t.Fatalf("exec: %v\n%s", err, q)
		}
	}
	for i := 0; i < 20; i++ {
		if _, err := db.Exec(`INSERT INTO logs (id,user_id,created_at,type,username,model_name,quota,use_time,channel_id,token_id,ip,request_id,upstream_request_id)
			VALUES (?,5,?,2,'gooduser','gpt-5',1000,100,1,1,'10.1.1.1',?,'')`, i+1, now-600, "r"+string(rune('a'+i))); err != nil {
			t.Fatalf("insert log: %v", err)
		}
	}

	schema := schemaWith(map[string][]string{
		"users": {"id", "username", "group", "status", "created_at"},
		"logs":  {"id", "user_id", "created_at", "type", "username", "model_name", "quota", "use_time", "channel_id", "token_id", "ip", "request_id", "upstream_request_id"},
	})
	svc := newRiskScoreServiceWith(database.Get(), database.GetLog(), schema, schema)

	res, err := svc.Evaluate(RiskScoreParams{Window: "24h", NoCache: true, IncludeSafe: true})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	items, _ := res["items"].([]RiskUserRow)
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	if items[0].Score != 0 || items[0].Level != "safe" {
		t.Errorf("expected safe user, got score=%d level=%s signals=%+v", items[0].Score, items[0].Level, items[0].Signals)
	}
}

// TestRiskScoreMissingTables 缺新表时仍能基于 logs 打分。
func TestRiskScoreMissingTables(t *testing.T) {
	db := installSQLiteForTests(t)
	now := time.Now().Unix()
	for _, q := range []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT, "group" TEXT, status INTEGER, created_at INTEGER, deleted_at TEXT)`,
		`CREATE TABLE logs (id INTEGER PRIMARY KEY, user_id INTEGER, created_at INTEGER, type INTEGER,
			username TEXT, model_name TEXT, quota INTEGER, use_time INTEGER, channel_id INTEGER,
			token_id INTEGER, ip TEXT, request_id TEXT, upstream_request_id TEXT)`,
		`INSERT INTO users VALUES (1,'x','default',1,?,NULL)`,
	} {
		if _, err := db.Exec(q, now-86400); err != nil {
			t.Fatalf("exec: %v", err)
		}
	}
	for i := 0; i < 20; i++ {
		if _, err := db.Exec(`INSERT INTO logs (id,user_id,created_at,type,username,model_name,quota,use_time,channel_id,token_id,ip,request_id,upstream_request_id)
			VALUES (?,1,?,2,'x','m',1000,10,1,1,?,'r'||?,'')`, i+1, now-600, "10.0.0."+string(rune('1'+i%5)), i); err != nil {
			t.Fatalf("insert log: %v", err)
		}
	}

	// schema 只声明 logs（无 user_sessions/audit_logs/quota_data）
	schema := schemaWith(map[string][]string{
		"users": {"id", "username", "group", "status", "created_at"},
		"logs":  {"id", "user_id", "created_at", "type", "username", "model_name", "quota", "use_time", "channel_id", "token_id", "ip", "request_id", "upstream_request_id"},
	})
	svc := newRiskScoreServiceWith(database.Get(), database.GetLog(), schema, schema)

	res, err := svc.Evaluate(RiskScoreParams{Window: "24h", NoCache: true})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	items, _ := res["items"].([]RiskUserRow)
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	if items[0].Score == 0 {
		t.Errorf("expected some score from logs-only signals, got 0")
	}
}

// TestRiskRulesMetadata 校验规则清单完整性。
func TestRiskRulesMetadata(t *testing.T) {
	rules := RiskRules()
	if len(rules) < 10 {
		t.Fatalf("rules = %d, want >= 10", len(rules))
	}
	seen := map[string]bool{}
	total := 0
	for _, r := range rules {
		if r.Key == "" || r.Label == "" || r.Weight <= 0 || r.Description == "" {
			t.Errorf("incomplete rule: %+v", r)
		}
		if seen[r.Key] {
			t.Errorf("duplicate rule key %s", r.Key)
		}
		seen[r.Key] = true
		total += r.Weight
	}
	if total < 100 {
		t.Errorf("total weight = %d, want >= 100", total)
	}
}
