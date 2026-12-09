package service

import (
	"fmt"
	"strings"
	"time"

	"github.com/new-api-tools/backend/internal/cache"
	"github.com/new-api-tools/backend/internal/compat"
	"github.com/new-api-tools/backend/internal/database"
)

// SessionRiskService 基于 new-api v1.0.0 的 user_sessions 表与 users.auth_version
// 做登录会话风控：多端登录、共享登录 IP、被撤销会话、长期不活跃会话。
//
// 表缺失（v0.9 及更早）时统一返回 Supported=false，不影响其他风控模块。
type SessionRiskService struct {
	db     *database.Manager
	schema *compat.Schema
}

// NewSessionRiskService 创建会话风控服务。
func NewSessionRiskService() *SessionRiskService {
	return &SessionRiskService{db: database.Get(), schema: compat.Detect(database.Get())}
}

func newSessionRiskServiceWith(db *database.Manager, schema *compat.Schema) *SessionRiskService {
	return &SessionRiskService{db: db, schema: schema}
}

// SessionOverview 是会话风控总览。
type SessionOverview struct {
	Supported        bool         `json:"supported"`
	Reason           string       `json:"reason,omitempty"`
	WindowDays       int          `json:"window_days"`
	Total            int64        `json:"total"`
	Active           int64        `json:"active"`
	Revoking         int64        `json:"revoking"`
	Revoked          int64        `json:"revoked"`
	Users            int64        `json:"users"`
	StaleActive      int64        `json:"stale_active"`
	AvgPerUser       float64      `json:"avg_per_user"`
	ByLoginMethod    []NameValue  `json:"by_login_method"`
	ByDay            []map[string]interface{} `json:"by_day"`
	ForcedLogoutUsers int64       `json:"forced_logout_users"`
	GeneratedAt      int64        `json:"generated_at"`
}

// SessionRow 是会话列表行（sid 只返回前缀，避免泄露完整会话标识）。
type SessionRow struct {
	SIDPrefix       string `json:"sid_prefix"`
	UserID          int64  `json:"user_id"`
	Username        string `json:"username"`
	UserGroup       string `json:"user_group"`
	Status          string `json:"status"`
	LoginMethod     string `json:"login_method"`
	IP              string `json:"ip"`
	UserAgent       string `json:"user_agent"`
	CreatedAt       int64  `json:"created_at"`
	LastActiveAt    int64  `json:"last_active_at"`
	ExpiresAt       int64  `json:"expires_at"`
	RevokedAt       int64  `json:"revoked_at"`
	RevokedReason   string `json:"revoked_reason"`
	UserAuthVersion int64  `json:"user_auth_version"`
}

// SessionListParams 是会话列表筛选条件。
type SessionListParams struct {
	Page      int
	PageSize  int
	Status    string
	UserID    int64
	IP        string
	Keyword   string
	StartTime int64
	EndTime   int64
}

const sessionTablesHint = "需要 new-api v1.0.0+ 的 user_sessions 表"

func (s *SessionRiskService) supported() (bool, string) {
	if !s.schema.HasTable("user_sessions") {
		return false, "当前数据库缺少 user_sessions 表，" + sessionTablesHint
	}
	return true, ""
}

// GetOverview 返回时间窗口内的会话规模与登录方式分布。
func (s *SessionRiskService) GetOverview(days int, noCache bool) (*SessionOverview, error) {
	if days <= 0 || days > 180 {
		days = 7
	}
	out := &SessionOverview{WindowDays: days, GeneratedAt: time.Now().Unix()}
	out.ByLoginMethod = []NameValue{}
	out.ByDay = []map[string]interface{}{}

	ok, reason := s.supported()
	if !ok {
		out.Supported = false
		out.Reason = reason
		return out, nil
	}
	out.Supported = true

	cacheKey := fmt.Sprintf("risk:sessions:overview:%d", days)
	cm := cache.Get()
	if !noCache {
		var cached SessionOverview
		if found, _ := cm.GetJSON(cacheKey, &cached); found {
			return &cached, nil
		}
	}

	since := time.Now().AddDate(0, 0, -days).Unix()
	staleBefore := time.Now().AddDate(0, 0, -7).Unix()

	row, err := s.db.QueryOne(s.db.RebindQuery(`
		SELECT COUNT(*) AS total,
		       SUM(CASE WHEN status = 'active' THEN 1 ELSE 0 END) AS active,
		       SUM(CASE WHEN status = 'revoking' THEN 1 ELSE 0 END) AS revoking,
		       SUM(CASE WHEN status = 'revoked' THEN 1 ELSE 0 END) AS revoked,
		       COUNT(DISTINCT user_id) AS users,
		       SUM(CASE WHEN status = 'active' AND last_active_at < ? THEN 1 ELSE 0 END) AS stale_active
		FROM user_sessions
		WHERE created_at >= ?`), staleBefore, since)
	if err != nil {
		return nil, err
	}
	if row != nil {
		out.Total = toInt64(row["total"])
		out.Active = toInt64(row["active"])
		out.Revoking = toInt64(row["revoking"])
		out.Revoked = toInt64(row["revoked"])
		out.Users = toInt64(row["users"])
		out.StaleActive = toInt64(row["stale_active"])
	}
	if out.Users > 0 {
		out.AvgPerUser = float64(out.Total) / float64(out.Users)
	}

	if rows, err := s.db.Query(s.db.RebindQuery(`
		SELECT COALESCE(NULLIF(login_method, ''), 'unknown') AS method, COUNT(*) AS cnt
		FROM user_sessions
		WHERE created_at >= ?
		GROUP BY COALESCE(NULLIF(login_method, ''), 'unknown')
		ORDER BY cnt DESC`), since); err == nil {
		for _, r := range rows {
			out.ByLoginMethod = append(out.ByLoginMethod, NameValue{
				Name:  toString(r["method"]),
				Value: float64(toInt64(r["cnt"])),
				Count: toInt64(r["cnt"]),
			})
		}
	}

	if rows, err := s.db.Query(s.db.RebindQuery(`
		SELECT (created_at - (created_at % 86400)) AS bucket,
		       COUNT(*) AS total,
		       SUM(CASE WHEN status = 'revoked' THEN 1 ELSE 0 END) AS revoked
		FROM user_sessions
		WHERE created_at >= ?
		GROUP BY (created_at - (created_at % 86400))
		ORDER BY bucket ASC`), since); err == nil {
		for _, r := range rows {
			out.ByDay = append(out.ByDay, map[string]interface{}{
				"timestamp": toInt64(r["bucket"]),
				"total":     toInt64(r["total"]),
				"revoked":   toInt64(r["revoked"]),
			})
		}
	}

	// auth_version > 1 表示该用户被强制下线过（改密 / 管理员踢出）
	if s.schema.HasColumn("users", "auth_version") {
		if r, err := s.db.QueryOne(`SELECT COUNT(*) AS cnt FROM users WHERE auth_version > 1 AND deleted_at IS NULL`); err == nil && r != nil {
			out.ForcedLogoutUsers = toInt64(r["cnt"])
		}
	}

	_ = cm.Set(cacheKey, out, time.Minute)
	return out, nil
}

// ListSessions 分页返回会话记录。
func (s *SessionRiskService) ListSessions(p SessionListParams) (map[string]interface{}, error) {
	ok, reason := s.supported()
	if !ok {
		return map[string]interface{}{"supported": false, "reason": reason, "items": []SessionRow{}, "total": 0}, nil
	}
	if p.Page <= 0 {
		p.Page = 1
	}
	if p.PageSize <= 0 {
		p.PageSize = 20
	}
	if p.PageSize > 200 {
		p.PageSize = 200
	}

	where := []string{"1=1"}
	args := []interface{}{}
	if p.Status != "" && p.Status != "all" {
		where = append(where, "ss.status = ?")
		args = append(args, p.Status)
	}
	if p.UserID > 0 {
		where = append(where, "ss.user_id = ?")
		args = append(args, p.UserID)
	}
	if p.IP != "" {
		where = append(where, "ss.ip = ?")
		args = append(args, p.IP)
	}
	if p.StartTime > 0 {
		where = append(where, "ss.created_at >= ?")
		args = append(args, p.StartTime)
	}
	if p.EndTime > 0 {
		where = append(where, "ss.created_at <= ?")
		args = append(args, p.EndTime)
	}
	if kw := strings.TrimSpace(p.Keyword); kw != "" {
		like := "%" + kw + "%"
		where = append(where, "(u.username LIKE ? OR ss.ip LIKE ? OR ss.user_agent LIKE ?)")
		args = append(args, like, like, like)
	}
	whereSQL := strings.Join(where, " AND ")

	countRow, err := s.db.QueryOne(s.db.RebindQuery(fmt.Sprintf(
		"SELECT COUNT(*) AS cnt FROM user_sessions ss LEFT JOIN users u ON u.id = ss.user_id WHERE %s", whereSQL)), args...)
	if err != nil {
		return nil, err
	}
	total := int64(0)
	if countRow != nil {
		total = toInt64(countRow["cnt"])
	}

	query := s.db.RebindQuery(fmt.Sprintf(`
		SELECT ss.sid, ss.user_id, COALESCE(u.username, '') AS username,
		       COALESCE(u.%s, '') AS user_group,
		       COALESCE(ss.status, '') AS status, COALESCE(ss.login_method, '') AS login_method,
		       COALESCE(ss.ip, '') AS ip, COALESCE(ss.user_agent, '') AS user_agent,
		       ss.created_at, ss.last_active_at, ss.expires_at, ss.revoked_at,
		       COALESCE(ss.revoked_reason, '') AS revoked_reason, ss.user_auth_version
		FROM user_sessions ss
		LEFT JOIN users u ON u.id = ss.user_id
		WHERE %s
		ORDER BY ss.created_at DESC
		LIMIT ? OFFSET ?`, s.db.QuoteIdentifier("group"), whereSQL))

	listArgs := append(append([]interface{}{}, args...), p.PageSize, (p.Page-1)*p.PageSize)
	rows, err := s.db.Query(query, listArgs...)
	if err != nil {
		return nil, err
	}

	items := make([]SessionRow, 0, len(rows))
	for _, r := range rows {
		items = append(items, SessionRow{
			SIDPrefix:       shortenSID(toString(r["sid"])),
			UserID:          toInt64(r["user_id"]),
			Username:        toString(r["username"]),
			UserGroup:       toString(r["user_group"]),
			Status:          strings.ToLower(toString(r["status"])),
			LoginMethod:     toString(r["login_method"]),
			IP:              toString(r["ip"]),
			UserAgent:       truncate(toString(r["user_agent"]), 120),
			CreatedAt:       toInt64(r["created_at"]),
			LastActiveAt:    toInt64(r["last_active_at"]),
			ExpiresAt:       toInt64(r["expires_at"]),
			RevokedAt:       toInt64(r["revoked_at"]),
			RevokedReason:   toString(r["revoked_reason"]),
			UserAuthVersion: toInt64(r["user_auth_version"]),
		})
	}

	return map[string]interface{}{
		"supported": true,
		"items":     items,
		"total":     total,
		"page":      p.Page,
		"page_size": p.PageSize,
	}, nil
}

// GetAnomalies 返回多端登录、共享 IP、撤销原因等异常聚合。
func (s *SessionRiskService) GetAnomalies(days, minIPs, limit int) (map[string]interface{}, error) {
	ok, reason := s.supported()
	if !ok {
		return map[string]interface{}{"supported": false, "reason": reason}, nil
	}
	if days <= 0 || days > 180 {
		days = 7
	}
	if minIPs <= 1 {
		minIPs = 3
	}
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	since := time.Now().AddDate(0, 0, -days).Unix()

	out := map[string]interface{}{"supported": true, "window_days": days, "min_ips": minIPs}

	// 单账号多 IP 登录
	ipAgg := s.db.StringAggDistinct("ss.ip")
	multiIPQuery := s.db.RebindQuery(fmt.Sprintf(`
		SELECT ss.user_id, COALESCE(MAX(u.username), '') AS username,
		       COUNT(DISTINCT ss.ip) AS ip_count,
		       COUNT(*) AS session_count,
		       MIN(ss.created_at) AS first_seen,
		       MAX(ss.last_active_at) AS last_active,
		       %s AS ips
		FROM user_sessions ss
		LEFT JOIN users u ON u.id = ss.user_id
		WHERE ss.created_at >= ? AND COALESCE(ss.ip, '') <> ''
		GROUP BY ss.user_id
		HAVING COUNT(DISTINCT ss.ip) >= ?
		ORDER BY ip_count DESC, session_count DESC
		LIMIT ?`, ipAgg))
	multiIP, err := s.db.Query(multiIPQuery, since, minIPs, limit)
	if err != nil {
		return nil, err
	}
	for _, r := range multiIP {
		r["ips"] = splitLimited(toString(r["ips"]), 8)
	}
	out["multi_ip_users"] = multiIP

	// 同一登录 IP 多账号
	userAgg := s.db.StringAggDistinct("u.username")
	sharedQuery := s.db.RebindQuery(fmt.Sprintf(`
		SELECT ss.ip,
		       COUNT(DISTINCT ss.user_id) AS user_count,
		       COUNT(*) AS session_count,
		       MIN(ss.created_at) AS first_seen,
		       MAX(ss.last_active_at) AS last_active,
		       %s AS usernames
		FROM user_sessions ss
		LEFT JOIN users u ON u.id = ss.user_id
		WHERE ss.created_at >= ? AND COALESCE(ss.ip, '') <> ''
		GROUP BY ss.ip
		HAVING COUNT(DISTINCT ss.user_id) >= 2
		ORDER BY user_count DESC, session_count DESC
		LIMIT ?`, userAgg))
	shared, err := s.db.Query(sharedQuery, since, limit)
	if err != nil {
		return nil, err
	}
	for _, r := range shared {
		r["usernames"] = splitLimited(toString(r["usernames"]), 8)
	}
	out["shared_ips"] = shared

	// 撤销原因分布
	revoked, err := s.db.Query(s.db.RebindQuery(`
		SELECT COALESCE(NULLIF(revoked_reason, ''), '(未记录)') AS reason, COUNT(*) AS cnt
		FROM user_sessions
		WHERE status = 'revoked' AND created_at >= ?
		GROUP BY COALESCE(NULLIF(revoked_reason, ''), '(未记录)')
		ORDER BY cnt DESC
		LIMIT ?`), since, limit)
	if err == nil {
		out["revoked_reasons"] = revoked
	}

	// 长期未活跃但仍有效的会话
	staleBefore := time.Now().AddDate(0, 0, -7).Unix()
	stale, err := s.db.Query(s.db.RebindQuery(fmt.Sprintf(`
		SELECT ss.user_id, COALESCE(MAX(u.username), '') AS username,
		       COUNT(*) AS session_count, MIN(ss.last_active_at) AS oldest_active,
		       %s AS ips
		FROM user_sessions ss
		LEFT JOIN users u ON u.id = ss.user_id
		WHERE ss.status = 'active' AND ss.last_active_at < ? AND ss.expires_at > ?
		GROUP BY ss.user_id
		ORDER BY session_count DESC
		LIMIT ?`, ipAgg)), staleBefore, time.Now().Unix(), limit)
	if err == nil {
		for _, r := range stale {
			r["ips"] = splitLimited(toString(r["ips"]), 8)
		}
		out["stale_sessions"] = stale
	}

	return out, nil
}

func shortenSID(sid string) string {
	if len(sid) <= 8 {
		return sid
	}
	return sid[:8] + "…"
}

// splitLimited 把聚合字符串按逗号切开，最多保留 limit 个。
func splitLimited(raw string, limit int) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		out = append(out, p)
		if len(out) >= limit {
			break
		}
	}
	return out
}
