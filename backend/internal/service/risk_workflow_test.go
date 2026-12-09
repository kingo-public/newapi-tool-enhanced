package service

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/new-api-tools/backend/internal/database"
)

// setupWorkflowScoreDB 建一个能稳定产出高分用户的最小库。
func setupWorkflowScoreDB(t *testing.T) {
	t.Helper()
	db := installSQLiteForTests(t)
	now := time.Now().Unix()
	offset := timezoneOffsetSeconds()
	localMidnight := now - ((now + offset) % 86400)
	nightTs := localMidnight + 3600
	if nightTs > now {
		nightTs -= 86400
	}

	for _, q := range []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT, "group" TEXT, status INTEGER, created_at INTEGER, deleted_at TEXT)`,
		`CREATE TABLE logs (id INTEGER PRIMARY KEY, user_id INTEGER, created_at INTEGER, type INTEGER,
			username TEXT, model_name TEXT, quota INTEGER, use_time INTEGER, channel_id INTEGER,
			token_id INTEGER, ip TEXT, request_id TEXT, upstream_request_id TEXT)`,
		`INSERT INTO users VALUES (1,'risky','vip',1,?,NULL)`,
	} {
		if _, err := db.Exec(q, now-86400); err != nil {
			t.Fatalf("exec: %v\n%s", err, q)
		}
	}

	// 60 条请求、6 个 IP、40% 失败、夜间集中 → 分数远超 35
	for i := 0; i < 60; i++ {
		typ := 2
		if i < 24 {
			typ = 5
		}
		if _, err := db.Exec(`INSERT INTO logs (id,user_id,created_at,type,username,model_name,quota,use_time,channel_id,token_id,ip,request_id,upstream_request_id)
			VALUES (?,1,?,?,'risky','gpt-5',?,100,1,1,?,'wf-'||?,'')`,
			i+1, nightTs, typ, 20000, "10.20.0."+string(rune('1'+i%6)), i); err != nil {
			t.Fatalf("insert log: %v", err)
		}
	}
}

// TestRiskWorkflowScanAndTicketLifecycle 覆盖配置持久化、扫描、去重、处置与统计。
func TestRiskWorkflowScanAndTicketLifecycle(t *testing.T) {
	setupWorkflowScoreDB(t)
	storePath := filepath.Join(t.TempDir(), "risk-workflow.db")
	svc := NewRiskWorkflowServiceWithPath(storePath)

	// 1) 默认配置
	cfg, err := svc.GetConfig()
	if err != nil {
		t.Fatalf("get config: %v", err)
	}
	if !cfg.Enabled || cfg.Window != "24h" || cfg.MinScore != 35 {
		t.Fatalf("unexpected default config: %+v", cfg)
	}

	// 2) 保存自定义配置并读回
	cfg.MinScore = 0
	cfg.CooldownHours = 6
	cfg.ScanIntervalMinutes = 5
	cfg.Thresholds.MultiIP = 3
	if _, err := svc.SaveConfig(cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}
	reloaded, err := svc.GetConfig()
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	if reloaded.MinScore != 0 || reloaded.ScanIntervalMinutes != 5 || reloaded.Thresholds.MultiIP != 3 {
		t.Fatalf("config not persisted: %+v", reloaded)
	}

	// 3) 首次扫描：新建工单
	res, err := svc.Scan("", true)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if !res.Enabled || res.Created < 1 {
		t.Fatalf("expected created>=1, got %+v", res)
	}
	if res.Tickets == nil {
		t.Fatalf("expected tickets snapshot")
	}

	list, err := svc.ListTickets(TicketListParams{Page: 1, PageSize: 10, Status: "open"})
	if err != nil {
		t.Fatalf("list tickets: %v", err)
	}
	items, _ := list["items"].([]RiskTicket)
	if len(items) != 1 {
		t.Fatalf("tickets = %d, want 1", len(items))
	}
	ticket := items[0]
	if ticket.UserID != 1 || ticket.Status != "open" || ticket.Score < 35 {
		t.Fatalf("unexpected ticket: %+v", ticket)
	}
	if len(ticket.Signals) == 0 {
		t.Errorf("expected signals persisted")
	}

	// 4) 冷却期内再扫：跳过，不重复开单
	res2, err := svc.Scan("", true)
	if err != nil {
		t.Fatalf("scan2: %v", err)
	}
	if res2.Created != 0 || res2.Skipped < 1 {
		t.Fatalf("expected skip within cooldown, got %+v", res2)
	}

	// 5) 处置工单
	updated, err := svc.UpdateTicket(ticket.ID, "resolved", "已确认并封禁", "ops")
	if err != nil {
		t.Fatalf("update ticket: %v", err)
	}
	if updated.Status != "resolved" || updated.Note != "已确认并封禁" || updated.Assignee != "ops" {
		t.Fatalf("unexpected updated ticket: %+v", updated)
	}
	if updated.ResolvedAt == 0 {
		t.Errorf("resolved_at should be set")
	}

	// 6) 已处置且冷却期内：不重新开单
	res3, err := svc.Scan("", true)
	if err != nil {
		t.Fatalf("scan3: %v", err)
	}
	if res3.Created != 0 {
		t.Fatalf("resolved ticket should not reopen within cooldown, got %+v", res3)
	}

	// 7) 统计
	stats, err := svc.Stats()
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats["total"] != int64(1) {
		t.Errorf("total = %v, want 1", stats["total"])
	}
	byStatus, _ := stats["by_status"].(map[string]int64)
	if byStatus["resolved"] != 1 {
		t.Errorf("resolved = %d, want 1", byStatus["resolved"])
	}
	if rate, _ := stats["handled_rate"].(float64); rate != 100 {
		t.Errorf("handled rate = %v, want 100", rate)
	}
}

// TestRiskWorkflowDisabledSkipsScan 关闭自动扫描且非强制时不产出工单。
func TestRiskWorkflowDisabledSkipsScan(t *testing.T) {
	setupWorkflowScoreDB(t)
	svc := NewRiskWorkflowServiceWithPath(filepath.Join(t.TempDir(), "wf.db"))

	cfg, err := svc.GetConfig()
	if err != nil {
		t.Fatalf("get config: %v", err)
	}
	cfg.Enabled = false
	if _, err := svc.SaveConfig(cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}

	res, err := svc.Scan("", false)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if res.Created != 0 || res.Reason == "" {
		t.Fatalf("expected skipped scan with reason, got %+v", res)
	}

	// 强制扫描仍然执行
	forced, err := svc.Scan("", true)
	if err != nil {
		t.Fatalf("forced scan: %v", err)
	}
	if forced.Created < 1 {
		t.Fatalf("forced scan should create tickets, got %+v", forced)
	}
}

// TestRiskWorkflowUpdateValidation 非法状态被拒绝。
func TestRiskWorkflowUpdateValidation(t *testing.T) {
	svc := NewRiskWorkflowServiceWithPath(filepath.Join(t.TempDir(), "wf.db"))
	if _, err := svc.UpdateTicket(1, "bogus", "", ""); err == nil {
		t.Fatal("expected error for invalid status")
	}
	if _, err := svc.UpdateTicket(999, "resolved", "", ""); err == nil {
		t.Fatal("expected error for missing ticket")
	}
}

// TestRiskWorkflowConfigNormalize 非法配置被收敛到安全值。
func TestRiskWorkflowConfigNormalize(t *testing.T) {
	cfg := WorkflowConfig{
		Window:              "bogus",
		MinScore:            -5,
		ScanIntervalMinutes: 0,
		CooldownHours:       -1,
		MaxTicketsPerScan:   0,
		Thresholds:          RiskThresholds{},
	}.Normalize()

	if cfg.Window != "24h" || cfg.MinScore != 0 || cfg.ScanIntervalMinutes != 15 ||
		cfg.CooldownHours != 0 || cfg.MaxTicketsPerScan != 200 {
		t.Fatalf("unexpected normalized config: %+v", cfg)
	}
	if cfg.Thresholds.MultiIP != 5 || cfg.Thresholds.CacheWriteMin != 1000 {
		t.Fatalf("thresholds not normalized: %+v", cfg.Thresholds)
	}
}

// TestRiskRulesWithThresholds 自定义阈值反映到规则清单。
func TestRiskRulesWithThresholds(t *testing.T) {
	th := DefaultThresholds()
	th.MultiIP = 8
	th.FailureRatePct = 45
	rules := RiskRulesWith(th)
	found := map[string]float64{}
	for _, r := range rules {
		found[r.Key] = r.Threshold
	}
	if found["multi_ip"] != 8 {
		t.Errorf("multi_ip threshold = %v, want 8", found["multi_ip"])
	}
	if found["high_failure"] != 45 {
		t.Errorf("high_failure threshold = %v, want 45", found["high_failure"])
	}
}

var _ = database.Get
