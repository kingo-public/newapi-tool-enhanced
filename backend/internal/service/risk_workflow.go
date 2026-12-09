package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/new-api-tools/backend/internal/config"
	"github.com/new-api-tools/backend/internal/logger"
)

// RiskWorkflowService 把风险评分结果落成「处置工单」，并提供阈值持久化与
// 定时扫描。存储使用工具自己的 SQLite（{DATA_DIR}/risk-workflow.db），
// 完全不触碰 new-api 的表结构。
type RiskWorkflowService struct {
	storePathOverride string
	now               func() time.Time
}

// NewRiskWorkflowService 创建工单服务。
func NewRiskWorkflowService() *RiskWorkflowService {
	return &RiskWorkflowService{now: time.Now}
}

// NewRiskWorkflowServiceWithPath 用于测试注入临时数据库路径。
func NewRiskWorkflowServiceWithPath(path string) *RiskWorkflowService {
	return &RiskWorkflowService{storePathOverride: path, now: time.Now}
}

// WorkflowConfig 是持久化的扫描配置。
type WorkflowConfig struct {
	Enabled             bool            `json:"enabled"`
	Window              string          `json:"window"`
	MinScore            int             `json:"min_score"`
	ScanIntervalMinutes int             `json:"scan_interval_minutes"`
	CooldownHours       int             `json:"cooldown_hours"`
	MaxTicketsPerScan   int             `json:"max_tickets_per_scan"`
	Thresholds          RiskThresholds  `json:"thresholds"`
}

// DefaultWorkflowConfig 返回出厂配置：开启、24h 窗口、35 分起单、每 15 分钟扫描。
func DefaultWorkflowConfig() WorkflowConfig {
	return WorkflowConfig{
		Enabled:             true,
		Window:              "24h",
		MinScore:            35,
		ScanIntervalMinutes: 15,
		CooldownHours:       6,
		MaxTicketsPerScan:   200,
		Thresholds:          DefaultThresholds(),
	}
}

// Normalize 修正非法配置。
func (c WorkflowConfig) Normalize() WorkflowConfig {
	d := DefaultWorkflowConfig()
	if c.Window == "" {
		c.Window = d.Window
	}
	if _, ok := WindowSeconds[c.Window]; !ok {
		c.Window = d.Window
	}
	if c.MinScore < 0 {
		c.MinScore = 0
	}
	if c.MinScore > 100 {
		c.MinScore = 100
	}
	if c.ScanIntervalMinutes < 1 {
		c.ScanIntervalMinutes = d.ScanIntervalMinutes
	}
	if c.ScanIntervalMinutes > 1440 {
		c.ScanIntervalMinutes = 1440
	}
	if c.CooldownHours < 0 {
		c.CooldownHours = 0
	}
	if c.CooldownHours > 720 {
		c.CooldownHours = 720
	}
	if c.MaxTicketsPerScan <= 0 {
		c.MaxTicketsPerScan = d.MaxTicketsPerScan
	}
	if c.MaxTicketsPerScan > 2000 {
		c.MaxTicketsPerScan = 2000
	}
	c.Thresholds = c.Thresholds.Normalize()
	return c
}

// RiskTicket 是一张处置工单。
type RiskTicket struct {
	ID          int64        `json:"id"`
	TicketKey   string       `json:"ticket_key"`
	UserID      int64        `json:"user_id"`
	Username    string       `json:"username"`
	Window      string       `json:"window"`
	Score       int          `json:"score"`
	Level       string       `json:"level"`
	Signals     []RiskSignal `json:"signals"`
	Status      string       `json:"status"`
	Assignee    string       `json:"assignee"`
	Note        string       `json:"note"`
	Occurrences int64        `json:"occurrences"`
	FirstSeen   int64        `json:"first_seen"`
	LastSeen    int64        `json:"last_seen"`
	CreatedAt   int64        `json:"created_at"`
	UpdatedAt   int64        `json:"updated_at"`
	ResolvedAt  int64        `json:"resolved_at"`
}

// TicketListParams 是工单列表筛选条件。
type TicketListParams struct {
	Page     int
	PageSize int
	Status   string
	Level    string
	Keyword  string
	UserID   int64
}

// ScanResult 是一次扫描的结果。
type ScanResult struct {
	Enabled     bool         `json:"enabled"`
	Window      string       `json:"window"`
	Scanned     int          `json:"scanned"`
	Created     int          `json:"created"`
	Updated     int          `json:"updated"`
	Skipped     int          `json:"skipped"`
	MinScore    int          `json:"min_score"`
	StartedAt   int64        `json:"started_at"`
	FinishedAt  int64        `json:"finished_at"`
	Tickets     []RiskTicket `json:"tickets"`
	Config      WorkflowConfig `json:"config"`
	Reason      string       `json:"reason,omitempty"`
}

const (
	ticketStatusOpen     = "open"
	ticketStatusAcked    = "acked"
	ticketStatusResolved = "resolved"
	ticketStatusIgnored  = "ignored"
)

var validTicketStatuses = map[string]bool{
	ticketStatusOpen:     true,
	ticketStatusAcked:    true,
	ticketStatusResolved: true,
	ticketStatusIgnored:  true,
}

// scanMu 防止手动扫描与定时扫描并发写工单。
var scanMu sync.Mutex

func (s *RiskWorkflowService) storePath() string {
	if s.storePathOverride != "" {
		return s.storePathOverride
	}
	dataDir := "./data"
	if cfg := config.TryGet(); cfg != nil && strings.TrimSpace(cfg.DataDir) != "" {
		dataDir = strings.TrimSpace(cfg.DataDir)
	}
	return filepath.Join(dataDir, "risk-workflow.db")
}

func (s *RiskWorkflowService) openStore() (*sql.DB, error) {
	path := s.storePath()
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", sqliteDSN(path))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := ensureRiskWorkflowTables(context.Background(), db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func ensureRiskWorkflowTables(ctx context.Context, db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS risk_tickets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ticket_key TEXT NOT NULL UNIQUE,
			user_id INTEGER NOT NULL,
			username TEXT NOT NULL DEFAULT '',
			window TEXT NOT NULL DEFAULT '',
			score INTEGER NOT NULL DEFAULT 0,
			level TEXT NOT NULL DEFAULT 'low',
			signals TEXT NOT NULL DEFAULT '[]',
			status TEXT NOT NULL DEFAULT 'open',
			assignee TEXT NOT NULL DEFAULT '',
			note TEXT NOT NULL DEFAULT '',
			occurrences INTEGER NOT NULL DEFAULT 1,
			first_seen INTEGER NOT NULL DEFAULT 0,
			last_seen INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL DEFAULT 0,
			resolved_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_risk_tickets_status ON risk_tickets (status, level, last_seen DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_risk_tickets_user ON risk_tickets (user_id)`,
		`CREATE TABLE IF NOT EXISTS risk_workflow_config (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			json TEXT NOT NULL DEFAULT ''
		)`,
	}
	for _, q := range stmts {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

// GetConfig 读取配置（不存在时返回默认值并落库）。
func (s *RiskWorkflowService) GetConfig() (WorkflowConfig, error) {
	db, err := s.openStore()
	if err != nil {
		return WorkflowConfig{}, err
	}
	defer db.Close()

	var raw string
	err = db.QueryRow(`SELECT json FROM risk_workflow_config WHERE id = 1`).Scan(&raw)
	if err == sql.ErrNoRows || raw == "" {
		cfg := DefaultWorkflowConfig()
		if saveErr := saveWorkflowConfig(context.Background(), db, cfg); saveErr != nil {
			return WorkflowConfig{}, saveErr
		}
		return cfg, nil
	}
	if err != nil {
		return WorkflowConfig{}, err
	}
	cfg := DefaultWorkflowConfig()
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		// 配置损坏时回退默认值，避免整个模块不可用
		cfg = DefaultWorkflowConfig()
	}
	return cfg.Normalize(), nil
}

// SaveConfig 持久化配置。
func (s *RiskWorkflowService) SaveConfig(cfg WorkflowConfig) (WorkflowConfig, error) {
	cfg = cfg.Normalize()
	db, err := s.openStore()
	if err != nil {
		return cfg, err
	}
	defer db.Close()
	if err := saveWorkflowConfig(context.Background(), db, cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func saveWorkflowConfig(ctx context.Context, db *sql.DB, cfg WorkflowConfig) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO risk_workflow_config (id, json) VALUES (1, ?)
		ON CONFLICT(id) DO UPDATE SET json = excluded.json`, string(raw))
	return err
}

// Scan 执行一次评分并把达标用户写入工单。
func (s *RiskWorkflowService) Scan(window string, force bool) (*ScanResult, error) {
	scanMu.Lock()
	defer scanMu.Unlock()

	cfg, err := s.GetConfig()
	if err != nil {
		return nil, err
	}
	if window != "" {
		if _, ok := WindowSeconds[window]; ok {
			cfg.Window = window
		}
	}

	res := &ScanResult{
		Enabled:    cfg.Enabled,
		Window:     cfg.Window,
		MinScore:   cfg.MinScore,
		Config:     cfg,
		StartedAt:  s.now().Unix(),
		Tickets:    []RiskTicket{},
	}
	if !cfg.Enabled && !force {
		res.Reason = "自动扫描已关闭（可在配置中开启，或使用强制扫描）"
		res.FinishedAt = s.now().Unix()
		return res, nil
	}

	svc := NewRiskScoreServiceWithThresholds(cfg.Thresholds)
	scoreRes, err := svc.Evaluate(RiskScoreParams{
		Window:   cfg.Window,
		Limit:    cfg.MaxTicketsPerScan,
		MinScore: cfg.MinScore,
		NoCache:  true,
	})
	if err != nil {
		return nil, err
	}
	items, _ := scoreRes["items"].([]RiskUserRow)
	res.Scanned = len(items)

	db, err := s.openStore()
	if err != nil {
		return nil, err
	}
	defer db.Close()

	now := s.now().Unix()
	cooldown := int64(cfg.CooldownHours) * 3600
	ctx := context.Background()

	for _, it := range items {
		key := fmt.Sprintf("user:%d:%s", it.UserID, cfg.Window)
		signalsJSON, _ := json.Marshal(it.Signals)

		var (
			id        int64
			status    string
			lastSeen  int64
			occurrences int64
		)
		err := db.QueryRowContext(ctx,
			`SELECT id, status, last_seen, occurrences FROM risk_tickets WHERE ticket_key = ?`, key).
			Scan(&id, &status, &lastSeen, &occurrences)
		switch {
		case err == nil:
			if status == ticketStatusResolved || status == ticketStatusIgnored {
				// 已处置：冷却期内不重新开单
				if cooldown > 0 && now-lastSeen < cooldown {
					res.Skipped++
					continue
				}
				if _, uerr := db.ExecContext(ctx, `
					UPDATE risk_tickets SET status = ?, score = ?, level = ?, signals = ?, username = ?,
					       last_seen = ?, updated_at = ?, resolved_at = 0
					WHERE id = ?`,
					ticketStatusOpen, it.Score, it.Level, string(signalsJSON), it.Username, now, now, id); uerr != nil {
					return nil, uerr
				}
				res.Updated++
				continue
			}
			if cooldown > 0 && now-lastSeen < cooldown {
				res.Skipped++
				continue
			}
			if _, uerr := db.ExecContext(ctx, `
				UPDATE risk_tickets SET score = ?, level = ?, signals = ?, username = ?,
				       last_seen = ?, updated_at = ?, occurrences = occurrences + 1
				WHERE id = ?`,
				it.Score, it.Level, string(signalsJSON), it.Username, now, now, id); uerr != nil {
				return nil, uerr
			}
			res.Updated++
		case err == sql.ErrNoRows:
			_, ierr := db.ExecContext(ctx, `
				INSERT INTO risk_tickets
					(ticket_key, user_id, username, window, score, level, signals, status, occurrences,
					 first_seen, last_seen, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?)`,
				key, it.UserID, it.Username, cfg.Window, it.Score, it.Level, string(signalsJSON),
				ticketStatusOpen, now, now, now, now)
			if ierr != nil {
				return nil, ierr
			}
			res.Created++
		default:
			return nil, err
		}
	}

	// 回填本次产生的工单（便于前端即时展示）
	tickets, err := s.listTickets(ctx, db, TicketListParams{Page: 1, PageSize: 20, Status: ticketStatusOpen})
	if err == nil {
		res.Tickets = tickets
	}
	res.FinishedAt = s.now().Unix()
	logger.L.System(fmt.Sprintf("[风险工单] 扫描完成 window=%s 评分用户=%d 新建=%d 更新=%d 跳过=%d",
		cfg.Window, res.Scanned, res.Created, res.Updated, res.Skipped))
	return res, nil
}

// ListTickets 分页查询工单。
func (s *RiskWorkflowService) ListTickets(p TicketListParams) (map[string]interface{}, error) {
	db, err := s.openStore()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	ctx := context.Background()

	total, err := countTickets(ctx, db, p)
	if err != nil {
		return nil, err
	}
	items, err := s.listTickets(ctx, db, p)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"items":     items,
		"total":     total,
		"page":      normalizeTicketPage(p).Page,
		"page_size": normalizeTicketPage(p).PageSize,
	}, nil
}

func normalizeTicketPage(p TicketListParams) TicketListParams {
	if p.Page <= 0 {
		p.Page = 1
	}
	if p.PageSize <= 0 {
		p.PageSize = 20
	}
	if p.PageSize > 200 {
		p.PageSize = 200
	}
	return p
}

func ticketWhere(p TicketListParams) (string, []interface{}) {
	where := []string{"1=1"}
	args := []interface{}{}
	if p.Status != "" && p.Status != "all" && validTicketStatuses[p.Status] {
		where = append(where, "status = ?")
		args = append(args, p.Status)
	}
	if p.Level != "" && p.Level != "all" {
		where = append(where, "level = ?")
		args = append(args, p.Level)
	}
	if p.UserID > 0 {
		where = append(where, "user_id = ?")
		args = append(args, p.UserID)
	}
	if kw := strings.TrimSpace(p.Keyword); kw != "" {
		like := "%" + kw + "%"
		where = append(where, "(username LIKE ? OR note LIKE ? OR assignee LIKE ?)")
		args = append(args, like, like, like)
	}
	return strings.Join(where, " AND "), args
}

func countTickets(ctx context.Context, db *sql.DB, p TicketListParams) (int64, error) {
	whereSQL, args := ticketWhere(p)
	var total int64
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM risk_tickets WHERE "+whereSQL, args...).Scan(&total)
	return total, err
}

func (s *RiskWorkflowService) listTickets(ctx context.Context, db *sql.DB, p TicketListParams) ([]RiskTicket, error) {
	p = normalizeTicketPage(p)
	whereSQL, args := ticketWhere(p)
	query := fmt.Sprintf(`SELECT id, ticket_key, user_id, username, window, score, level, signals,
		status, assignee, note, occurrences, first_seen, last_seen, created_at, updated_at, resolved_at
		FROM risk_tickets WHERE %s
		ORDER BY CASE status WHEN 'open' THEN 0 WHEN 'acked' THEN 1 WHEN 'resolved' THEN 2 ELSE 3 END,
		         score DESC, last_seen DESC
		LIMIT ? OFFSET ?`, whereSQL)

	listArgs := append(append([]interface{}{}, args...), p.PageSize, (p.Page-1)*p.PageSize)
	rows, err := db.QueryContext(ctx, query, listArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]RiskTicket, 0, p.PageSize)
	for rows.Next() {
		var t RiskTicket
		var signals string
		if err := rows.Scan(&t.ID, &t.TicketKey, &t.UserID, &t.Username, &t.Window, &t.Score, &t.Level,
			&signals, &t.Status, &t.Assignee, &t.Note, &t.Occurrences, &t.FirstSeen, &t.LastSeen,
			&t.CreatedAt, &t.UpdatedAt, &t.ResolvedAt); err != nil {
			return nil, err
		}
		t.Signals = []RiskSignal{}
		if signals != "" {
			_ = json.Unmarshal([]byte(signals), &t.Signals)
		}
		items = append(items, t)
	}
	return items, rows.Err()
}

// UpdateTicket 更新工单状态/备注/处理人。
func (s *RiskWorkflowService) UpdateTicket(id int64, status, note, assignee string) (*RiskTicket, error) {
	if id <= 0 {
		return nil, fmt.Errorf("invalid ticket id")
	}
	status = strings.ToLower(strings.TrimSpace(status))
	if status != "" && !validTicketStatuses[status] {
		return nil, fmt.Errorf("invalid status: %s", status)
	}

	db, err := s.openStore()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	ctx := context.Background()
	now := s.now().Unix()

	sets := []string{"updated_at = ?"}
	args := []interface{}{now}
	if status != "" {
		sets = append(sets, "status = ?")
		args = append(args, status)
		if status == ticketStatusResolved || status == ticketStatusIgnored {
			sets = append(sets, "resolved_at = ?")
			args = append(args, now)
		} else {
			sets = append(sets, "resolved_at = 0")
		}
	}
	if note != "" {
		sets = append(sets, "note = ?")
		args = append(args, note)
	}
	if assignee != "" {
		sets = append(sets, "assignee = ?")
		args = append(args, assignee)
	}
	args = append(args, id)

	if _, err := db.ExecContext(ctx,
		fmt.Sprintf("UPDATE risk_tickets SET %s WHERE id = ?", strings.Join(sets, ", ")), args...); err != nil {
		return nil, err
	}

	var t RiskTicket
	var signals string
	err = db.QueryRowContext(ctx, `SELECT id, ticket_key, user_id, username, window, score, level, signals,
		status, assignee, note, occurrences, first_seen, last_seen, created_at, updated_at, resolved_at
		FROM risk_tickets WHERE id = ?`, id).Scan(&t.ID, &t.TicketKey, &t.UserID, &t.Username, &t.Window,
		&t.Score, &t.Level, &signals, &t.Status, &t.Assignee, &t.Note, &t.Occurrences, &t.FirstSeen,
		&t.LastSeen, &t.CreatedAt, &t.UpdatedAt, &t.ResolvedAt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("ticket not found")
	}
	if err != nil {
		return nil, err
	}
	t.Signals = []RiskSignal{}
	if signals != "" {
		_ = json.Unmarshal([]byte(signals), &t.Signals)
	}
	return &t, nil
}

// Stats 返回工单统计。
func (s *RiskWorkflowService) Stats() (map[string]interface{}, error) {
	cfg, err := s.GetConfig()
	if err != nil {
		return nil, err
	}
	db, err := s.openStore()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	ctx := context.Background()

	byStatus := map[string]int64{ticketStatusOpen: 0, ticketStatusAcked: 0, ticketStatusResolved: 0, ticketStatusIgnored: 0}
	byLevel := map[string]int64{"high": 0, "medium": 0, "low": 0, "safe": 0}
	var total int64

	rows, err := db.QueryContext(ctx, `SELECT status, level, COUNT(*) FROM risk_tickets GROUP BY status, level`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var status, level string
		var cnt int64
		if err := rows.Scan(&status, &level, &cnt); err != nil {
			return nil, err
		}
		total += cnt
		byStatus[status] += cnt
		byLevel[level] += cnt
	}

	now := s.now()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Unix()
	var todayNew, highOpen, lastScan int64
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM risk_tickets WHERE created_at >= ?`, dayStart).Scan(&todayNew)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM risk_tickets WHERE status IN ('open','acked') AND level = 'high'`).Scan(&highOpen)
	_ = db.QueryRowContext(ctx, `SELECT COALESCE(MAX(updated_at), 0) FROM risk_tickets`).Scan(&lastScan)

	handled := byStatus[ticketStatusResolved] + byStatus[ticketStatusIgnored]
	handledRate := 0.0
	if total > 0 {
		handledRate = float64(handled) / float64(total) * 100
	}

	return map[string]interface{}{
		"total":          total,
		"by_status":      byStatus,
		"by_level":       byLevel,
		"today_new":      todayNew,
		"high_open":      highOpen,
		"handled_rate":   handledRate,
		"last_activity":  lastScan,
		"config":         cfg,
		"generated_at":   now.Unix(),
	}, nil
}

// StartRiskWorkflowScheduler 启动定时扫描（每 60 秒检查一次是否到期）。
func StartRiskWorkflowScheduler(stop <-chan struct{}) {
	svc := NewRiskWorkflowService()
	lastRun := time.Time{}
	// 启动后先等 1 分钟，避免与应用启动争抢数据库
	timer := time.NewTimer(60 * time.Second)
	defer timer.Stop()

	for {
		select {
		case <-stop:
			logger.L.System("[风险工单] 定时扫描已停止")
			return
		case <-timer.C:
			cfg, err := svc.GetConfig()
			if err != nil {
				logger.L.Warn("[风险工单] 读取配置失败: " + err.Error())
				timer.Reset(time.Minute)
				continue
			}
			interval := time.Duration(cfg.ScanIntervalMinutes) * time.Minute
			if cfg.Enabled && time.Since(lastRun) >= interval {
				if _, err := svc.Scan("", false); err != nil {
					logger.L.Warn("[风险工单] 自动扫描失败: " + err.Error())
				}
				lastRun = time.Now()
			}
			timer.Reset(time.Minute)
		}
	}
}

// sortTicketsByScore 仅用于测试稳定性。
func sortTicketsByScore(items []RiskTicket) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Score != items[j].Score {
			return items[i].Score > items[j].Score
		}
		return items[i].ID < items[j].ID
	})
}
