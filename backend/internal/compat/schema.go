// Package compat 提供对上游 new-api 数据库结构与运行时版本的探测能力。
//
// new-api 在 v1.0.0 系列里持续新增表（audit_logs / system_tasks /
// user_sessions / perf_metrics …）与列（logs.upstream_request_id、
// quota_data.cache_read_tokens、tokens.allow_user_quota_query …）。
// 本工具是旁路中间件，必须能同时跑在新旧库上：能力探测不到时对应模块
// 返回 supported=false，而不是让整页 500。
package compat

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/new-api-tools/backend/internal/database"
)

// 关注的核心表。探测按整库扫描，这里只用于「能力矩阵」的可读输出。
var WatchedTables = []string{
	"users", "tokens", "logs", "channels", "abilities", "models", "vendors",
	"redemptions", "top_ups", "quota_data", "checkins", "tasks", "midjourneys",
	"options", "setups", "messages", "user_messages", "prefill_groups",
	"subscription_plans", "user_subscriptions", "subscription_orders",
	"subscription_pre_consume_records", "redemption_logs",
	"two_fas", "two_fa_backup_codes", "passkey_credentials",
	"custom_oauth_providers", "user_oauth_bindings",
	// v1.0.0 新增
	"audit_logs", "perf_metrics", "system_instances", "system_tasks", "system_task_locks",
	"task_plugins", "user_access_tokens", "user_sessions", "auth_flows",
	"external_identity_claims", "login_encryption_keys", "casbin_rule", "authz_roles",
}

// Schema 是某一时刻的数据库结构快照。
type Schema struct {
	Engine      string                       `json:"engine"`
	Tables      map[string]bool              `json:"tables"`
	Columns     map[string]map[string]bool   `json:"columns"`
	ColumnTypes map[string]map[string]string `json:"column_types"`
	DetectedAt  time.Time                    `json:"detected_at"`
	Error       string                       `json:"error,omitempty"`
}

// HasTable reports whether the table exists.
func (s *Schema) HasTable(table string) bool {
	if s == nil {
		return false
	}
	return s.Tables[strings.ToLower(table)]
}

// HasColumn reports whether table.column exists.
func (s *Schema) HasColumn(table, column string) bool {
	if s == nil {
		return false
	}
	cols, ok := s.Columns[strings.ToLower(table)]
	if !ok {
		return false
	}
	return cols[strings.ToLower(column)]
}

// ColumnType returns the lowercase data type of a column ("" when unknown).
func (s *Schema) ColumnType(table, column string) string {
	if s == nil {
		return ""
	}
	cols, ok := s.ColumnTypes[strings.ToLower(table)]
	if !ok {
		return ""
	}
	return cols[strings.ToLower(column)]
}

// HasAll reports whether every table exists.
func (s *Schema) HasAll(tables ...string) bool {
	for _, t := range tables {
		if !s.HasTable(t) {
			return false
		}
	}
	return true
}

// HasColumns reports whether every table.column exists.
func (s *Schema) HasColumns(pairs ...[2]string) bool {
	for _, p := range pairs {
		if !s.HasColumn(p[0], p[1]) {
			return false
		}
	}
	return true
}

var (
	mu        sync.RWMutex
	cacheMap  = map[*database.Manager]*schemaEntry{}
	// TTL 覆盖探测结果的复用窗口。结构变更（升级 new-api）后最长 3 分钟生效。
	ttl = 3 * time.Minute
)

type schemaEntry struct {
	schema *Schema
	at     time.Time
}

// Invalidate 清空全部缓存，下次调用重新探测（升级 new-api 后可手动触发）。
func Invalidate() {
	mu.Lock()
	cacheMap = map[*database.Manager]*schemaEntry{}
	mu.Unlock()
}

// Detect 返回主库 schema 快照；命中缓存时零查询。
func Detect(m *database.Manager) *Schema {
	return DetectManager(m)
}

// DetectManager 返回指定连接（主库或独立日志库）的 schema 快照。
func DetectManager(m *database.Manager) *Schema {
	if m == nil {
		return &Schema{Tables: map[string]bool{}, Columns: map[string]map[string]bool{}, ColumnTypes: map[string]map[string]string{}, Error: "database not initialized"}
	}
	mu.RLock()
	if e, ok := cacheMap[m]; ok && time.Since(e.at) < ttl {
		s := e.schema
		mu.RUnlock()
		return s
	}
	mu.RUnlock()

	s := scan(m)

	mu.Lock()
	cacheMap[m] = &schemaEntry{schema: s, at: time.Now()}
	mu.Unlock()
	return s
}

// Peek 返回缓存快照，不做探测（用于后台任务等不宜阻塞的路径）。
func Peek() *Schema {
	mu.RLock()
	defer mu.RUnlock()
	for _, e := range cacheMap {
		if time.Since(e.at) < ttl {
			return e.schema
		}
	}
	return nil
}

func scan(m *database.Manager) *Schema {
	s := &Schema{
		Tables:      map[string]bool{},
		Columns:     map[string]map[string]bool{},
		ColumnTypes: map[string]map[string]string{},
		DetectedAt:  time.Now(),
	}
	if m == nil {
		s.Error = "database not initialized"
		return s
	}

	switch {
	case m.IsCH:
		s.Engine = "clickhouse"
		// ClickHouse 的日志库只承载 logs，且 information_schema 语义不同，
		// 这里不做结构探测，能力矩阵会按「未知」处理。
		s.Error = "clickhouse schema introspection skipped"
		return s
	case m.IsPG:
		s.Engine = "postgresql"
	default:
		s.Engine = "mysql"
	}

	// SQLite 分支：部分 fork / 单机部署使用 sqlite，测试也走这条路径。
	if m.DB != nil && strings.Contains(strings.ToLower(m.DB.DriverName()), "sqlite") {
		s.Engine = "sqlite"
		scanSQLite(m, s)
		return s
	}

	var query string
	// information_schema 在 MySQL 里列名是大写（TABLE_NAME），必须显式
	// 起小写别名，否则 MapScan 拿不到值。
	if m.IsPG {
		query = `SELECT table_name AS table_name, column_name AS column_name, data_type AS data_type
		         FROM information_schema.columns
		         WHERE table_schema = current_schema()`
	} else {
		query = `SELECT TABLE_NAME AS table_name, COLUMN_NAME AS column_name, DATA_TYPE AS data_type
		         FROM information_schema.columns
		         WHERE TABLE_SCHEMA = DATABASE()`
	}

	rows, err := m.QueryWithTimeout(15*time.Second, query)
	if err != nil {
		s.Error = fmt.Sprintf("schema scan failed: %v", err)
		return s
	}

	for _, row := range rows {
		table := strings.ToLower(toString(row["table_name"]))
		column := strings.ToLower(toString(row["column_name"]))
		dataType := strings.ToLower(toString(row["data_type"]))
		if table == "" || column == "" {
			continue
		}
		s.Tables[table] = true
		if s.Columns[table] == nil {
			s.Columns[table] = map[string]bool{}
			s.ColumnTypes[table] = map[string]string{}
		}
		s.Columns[table][column] = true
		s.ColumnTypes[table][column] = dataType
	}

	return s
}

// scanSQLite 用 sqlite_master + PRAGMA table_info 读取结构与列类型。
func scanSQLite(m *database.Manager, s *Schema) {
	tables, err := m.QueryWithTimeout(10*time.Second, `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		s.Error = fmt.Sprintf("sqlite schema scan failed: %v", err)
		return
	}
	for _, row := range tables {
		table := strings.ToLower(toString(row["name"]))
		if table == "" || strings.HasPrefix(table, "sqlite_") {
			continue
		}
		s.Tables[table] = true
		s.Columns[table] = map[string]bool{}
		s.ColumnTypes[table] = map[string]string{}
		cols, err := m.QueryWithTimeout(10*time.Second, fmt.Sprintf("PRAGMA table_info(%s)", m.QuoteIdentifier(table)))
		if err != nil {
			continue
		}
		for _, c := range cols {
			column := strings.ToLower(toString(c["name"]))
			if column == "" {
				continue
			}
			s.Columns[table][column] = true
			s.ColumnTypes[table][column] = strings.ToLower(toString(c["type"]))
		}
	}
}

func toString(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	default:
		return fmt.Sprintf("%v", x)
	}
}
