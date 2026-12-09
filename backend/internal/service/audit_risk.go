package service

import (
	"fmt"
	"strings"
	"time"

	"github.com/new-api-tools/backend/internal/cache"
	"github.com/new-api-tools/backend/internal/compat"
	"github.com/new-api-tools/backend/internal/database"
)

// AuditRiskService 读取 new-api v1.0.0 的 audit_logs（写在 LOG_DB，即日志库），
// 提供操作审计风控：登录失败、敏感操作、失败率异常的操作者。
//
// 注意：audit_logs 与 logs 同库（new-api model/audit_log.go 使用 LOG_DB），
// 因此这里必须走 database.GetLog()，不能走主库。
type AuditRiskService struct {
	logDB  *database.Manager
	schema *compat.Schema
}

// NewAuditRiskService 创建操作审计风控服务。
func NewAuditRiskService() *AuditRiskService {
	logDB := database.GetLog()
	return &AuditRiskService{logDB: logDB, schema: compat.DetectManager(logDB)}
}

func newAuditRiskServiceWith(logDB *database.Manager, schema *compat.Schema) *AuditRiskService {
	return &AuditRiskService{logDB: logDB, schema: schema}
}

// AuditOverview 是审计风控总览。
type AuditOverview struct {
	Supported      bool          `json:"supported"`
	Reason         string        `json:"reason,omitempty"`
	WindowDays     int           `json:"window_days"`
	Total          int64         `json:"total"`
	Success        int64         `json:"success"`
	Failed         int64         `json:"failed"`
	FailureRate    float64       `json:"failure_rate"`
	Users          int64         `json:"users"`
	UniqueIPs      int64         `json:"unique_ips"`
	ByCategory     []NameValue   `json:"by_category"`
	ByAction       []NameValue   `json:"by_action"`
	ByAuthMethod   []NameValue   `json:"by_auth_method"`
	ByDay          []map[string]interface{} `json:"by_day"`
	TopUsers       []map[string]interface{} `json:"top_users"`
	TopIPs         []map[string]interface{} `json:"top_ips"`
	GeneratedAt    int64         `json:"generated_at"`
}

// AuditRow 是审计日志行。
type AuditRow struct {
	ID         int64  `json:"id"`
	EventID    string `json:"event_id"`
	UserID     int64  `json:"user_id"`
	Username   string `json:"username"`
	ActorRole  int64  `json:"actor_role"`
	CreatedAt  int64  `json:"created_at"`
	Category   string `json:"category"`
	Action     string `json:"action"`
	TokenRef   string `json:"token_ref"`
	AuthMethod string `json:"auth_method"`
	IP         string `json:"ip"`
	UserAgent  string `json:"user_agent"`
	Method     string `json:"method"`
	Route      string `json:"route"`
	Status     int64  `json:"status"`
	Success    bool   `json:"success"`
	RequestID  string `json:"request_id"`
	Content    string `json:"content"`
}

// AuditListParams 是审计列表筛选条件。
type AuditListParams struct {
	Page      int
	PageSize  int
	Category  string
	Action    string
	UserID    int64
	IP        string
	Keyword   string
	OnlyFailed bool
	StartTime int64
	EndTime   int64
}

const auditTableHint = "需要 new-api v1.0.0+ 的 audit_logs 表（写在日志库 LOG_DB）"

func (s *AuditRiskService) supported() (bool, string) {
	if s.logDB == nil {
		return false, "日志库未初始化"
	}
	if !s.schema.HasTable("audit_logs") {
		return false, "当前日志库缺少 audit_logs 表，" + auditTableHint
	}
	return true, ""
}

// GetOverview 返回审计事件规模与分布。
func (s *AuditRiskService) GetOverview(days int, noCache bool) (*AuditOverview, error) {
	if days <= 0 || days > 180 {
		days = 7
	}
	out := &AuditOverview{WindowDays: days, GeneratedAt: time.Now().Unix()}
	out.ByCategory = []NameValue{}
	out.ByAction = []NameValue{}
	out.ByAuthMethod = []NameValue{}
	out.ByDay = []map[string]interface{}{}
	out.TopUsers = []map[string]interface{}{}
	out.TopIPs = []map[string]interface{}{}

	ok, reason := s.supported()
	if !ok {
		out.Supported = false
		out.Reason = reason
		return out, nil
	}
	out.Supported = true

	cacheKey := fmt.Sprintf("risk:audit:overview:%d", days)
	cm := cache.Get()
	if !noCache {
		var cached AuditOverview
		if found, _ := cm.GetJSON(cacheKey, &cached); found {
			return &cached, nil
		}
	}

	since := time.Now().AddDate(0, 0, -days).Unix()

	row, err := s.logDB.QueryOne(s.logDB.RebindQuery(`
		SELECT COUNT(*) AS total,
		       SUM(CASE WHEN success THEN 1 ELSE 0 END) AS ok_count,
		       SUM(CASE WHEN success THEN 0 ELSE 1 END) AS fail_count,
		       COUNT(DISTINCT user_id) AS users,
		       COUNT(DISTINCT NULLIF(ip, '')) AS ips
		FROM audit_logs
		WHERE created_at >= ?`), since)
	if err != nil {
		return nil, err
	}
	if row != nil {
		out.Total = toInt64(row["total"])
		out.Success = toInt64(row["ok_count"])
		out.Failed = toInt64(row["fail_count"])
		out.Users = toInt64(row["users"])
		out.UniqueIPs = toInt64(row["ips"])
	}
	if out.Total > 0 {
		out.FailureRate = float64(out.Failed) / float64(out.Total) * 100
	}

	if rows, err := s.logDB.Query(s.logDB.RebindQuery(`
		SELECT COALESCE(NULLIF(category, ''), 'unknown') AS name, COUNT(*) AS cnt
		FROM audit_logs
		WHERE created_at >= ?
		GROUP BY COALESCE(NULLIF(category, ''), 'unknown')
		ORDER BY cnt DESC`), since); err == nil {
		for _, r := range rows {
			out.ByCategory = append(out.ByCategory, NameValue{
				Name:  toString(r["name"]),
				Value: float64(toInt64(r["cnt"])),
				Count: toInt64(r["cnt"]),
			})
		}
	}

	if rows, err := s.logDB.Query(s.logDB.RebindQuery(`
		SELECT COALESCE(NULLIF(action, ''), 'unknown') AS name, COUNT(*) AS cnt
		FROM audit_logs
		WHERE created_at >= ?
		GROUP BY COALESCE(NULLIF(action, ''), 'unknown')
		ORDER BY cnt DESC
		LIMIT 20`), since); err == nil {
		for _, r := range rows {
			out.ByAction = append(out.ByAction, NameValue{
				Name:  toString(r["name"]),
				Value: float64(toInt64(r["cnt"])),
				Count: toInt64(r["cnt"]),
			})
		}
	}

	if rows, err := s.logDB.Query(s.logDB.RebindQuery(`
		SELECT COALESCE(NULLIF(auth_method, ''), 'unknown') AS name, COUNT(*) AS cnt
		FROM audit_logs
		WHERE created_at >= ?
		GROUP BY COALESCE(NULLIF(auth_method, ''), 'unknown')
		ORDER BY cnt DESC`), since); err == nil {
		for _, r := range rows {
			out.ByAuthMethod = append(out.ByAuthMethod, NameValue{
				Name:  toString(r["name"]),
				Value: float64(toInt64(r["cnt"])),
				Count: toInt64(r["cnt"]),
			})
		}
	}

	if rows, err := s.logDB.Query(s.logDB.RebindQuery(`
		SELECT (created_at - (created_at % 86400)) AS bucket,
		       COUNT(*) AS total,
		       SUM(CASE WHEN success THEN 0 ELSE 1 END) AS failed
		FROM audit_logs
		WHERE created_at >= ?
		GROUP BY (created_at - (created_at % 86400))
		ORDER BY bucket ASC`), since); err == nil {
		for _, r := range rows {
			out.ByDay = append(out.ByDay, map[string]interface{}{
				"timestamp": toInt64(r["bucket"]),
				"total":     toInt64(r["total"]),
				"failed":    toInt64(r["failed"]),
			})
		}
	}

	if rows, err := s.logDB.Query(s.logDB.RebindQuery(`
		SELECT user_id, COALESCE(MAX(username), '') AS username, COUNT(*) AS cnt,
		       SUM(CASE WHEN success THEN 0 ELSE 1 END) AS failed
		FROM audit_logs
		WHERE created_at >= ?
		GROUP BY user_id
		ORDER BY cnt DESC
		LIMIT 10`), since); err == nil {
		out.TopUsers = rows
	}

	if rows, err := s.logDB.Query(s.logDB.RebindQuery(`
		SELECT ip, COUNT(*) AS cnt, COUNT(DISTINCT user_id) AS users
		FROM audit_logs
		WHERE created_at >= ? AND COALESCE(ip, '') <> ''
		GROUP BY ip
		ORDER BY cnt DESC
		LIMIT 10`), since); err == nil {
		out.TopIPs = rows
	}

	_ = cm.Set(cacheKey, out, time.Minute)
	return out, nil
}

// List 分页返回审计事件。
func (s *AuditRiskService) List(p AuditListParams) (map[string]interface{}, error) {
	ok, reason := s.supported()
	if !ok {
		return map[string]interface{}{"supported": false, "reason": reason, "items": []AuditRow{}, "total": 0}, nil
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
	if p.Category != "" && p.Category != "all" {
		where = append(where, "category = ?")
		args = append(args, p.Category)
	}
	if p.Action != "" {
		where = append(where, "action = ?")
		args = append(args, p.Action)
	}
	if p.UserID > 0 {
		where = append(where, "user_id = ?")
		args = append(args, p.UserID)
	}
	if p.IP != "" {
		where = append(where, "ip = ?")
		args = append(args, p.IP)
	}
	if p.OnlyFailed {
		where = append(where, "success = false")
	}
	if p.StartTime > 0 {
		where = append(where, "created_at >= ?")
		args = append(args, p.StartTime)
	}
	if p.EndTime > 0 {
		where = append(where, "created_at <= ?")
		args = append(args, p.EndTime)
	}
	if kw := strings.TrimSpace(p.Keyword); kw != "" {
		like := "%" + kw + "%"
		where = append(where, "(username LIKE ? OR ip LIKE ? OR route LIKE ? OR action LIKE ?)")
		args = append(args, like, like, like, like)
	}
	whereSQL := strings.Join(where, " AND ")

	countRow, err := s.logDB.QueryOne(s.logDB.RebindQuery(
		"SELECT COUNT(*) AS cnt FROM audit_logs WHERE "+whereSQL), args...)
	if err != nil {
		return nil, err
	}
	total := int64(0)
	if countRow != nil {
		total = toInt64(countRow["cnt"])
	}

	query := s.logDB.RebindQuery(fmt.Sprintf(`
		SELECT id, COALESCE(event_id, '') AS event_id, user_id, COALESCE(username, '') AS username,
		       COALESCE(actor_role, 0) AS actor_role, created_at,
		       COALESCE(category, '') AS category, COALESCE(action, '') AS action,
		       COALESCE(token_ref, '') AS token_ref, COALESCE(auth_method, '') AS auth_method,
		       COALESCE(ip, '') AS ip, COALESCE(user_agent, '') AS user_agent,
		       COALESCE(method, '') AS method, COALESCE(route, '') AS route,
		       COALESCE(status, 0) AS status, success, COALESCE(request_id, '') AS request_id,
		       COALESCE(content, '') AS content
		FROM audit_logs
		WHERE %s
		ORDER BY id DESC
		LIMIT ? OFFSET ?`, whereSQL))

	listArgs := append(append([]interface{}{}, args...), p.PageSize, (p.Page-1)*p.PageSize)
	rows, err := s.logDB.Query(query, listArgs...)
	if err != nil {
		return nil, err
	}

	items := make([]AuditRow, 0, len(rows))
	for _, r := range rows {
		items = append(items, AuditRow{
			ID:         toInt64(r["id"]),
			EventID:    toString(r["event_id"]),
			UserID:     toInt64(r["user_id"]),
			Username:   toString(r["username"]),
			ActorRole:  toInt64(r["actor_role"]),
			CreatedAt:  toInt64(r["created_at"]),
			Category:   toString(r["category"]),
			Action:     toString(r["action"]),
			TokenRef:   toString(r["token_ref"]),
			AuthMethod: toString(r["auth_method"]),
			IP:         toString(r["ip"]),
			UserAgent:  truncate(toString(r["user_agent"]), 120),
			Method:     toString(r["method"]),
			Route:      toString(r["route"]),
			Status:     toInt64(r["status"]),
			Success:    toBool(r["success"]),
			RequestID:  toString(r["request_id"]),
			Content:    truncate(toString(r["content"]), 300),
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

// GetSecurityEvents 返回登录失败、敏感操作与高失败率操作者。
func (s *AuditRiskService) GetSecurityEvents(days, limit int) (map[string]interface{}, error) {
	ok, reason := s.supported()
	if !ok {
		return map[string]interface{}{"supported": false, "reason": reason}, nil
	}
	if days <= 0 || days > 180 {
		days = 7
	}
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	since := time.Now().AddDate(0, 0, -days).Unix()

	out := map[string]interface{}{"supported": true, "window_days": days}

	// 登录失败：按用户
	loginFailUsers, err := s.logDB.Query(s.logDB.RebindQuery(`
		SELECT user_id, COALESCE(MAX(username), '') AS username, COUNT(*) AS failures,
		       COUNT(DISTINCT NULLIF(ip, '')) AS ip_count, MAX(created_at) AS last_at
		FROM audit_logs
		WHERE created_at >= ? AND category = 'login' AND success = false
		GROUP BY user_id
		ORDER BY failures DESC
		LIMIT ?`), since, limit)
	if err != nil {
		return nil, err
	}
	out["login_failures_by_user"] = loginFailUsers

	// 登录失败：按 IP
	loginFailIPs, err := s.logDB.Query(s.logDB.RebindQuery(`
		SELECT ip, COUNT(*) AS failures, COUNT(DISTINCT user_id) AS user_count,
		       MAX(created_at) AS last_at
		FROM audit_logs
		WHERE created_at >= ? AND category = 'login' AND success = false AND COALESCE(ip, '') <> ''
		GROUP BY ip
		ORDER BY failures DESC
		LIMIT ?`), since, limit)
	if err != nil {
		return nil, err
	}
	out["login_failures_by_ip"] = loginFailIPs

	// 高失败率操作者（失败率 >= 50% 且事件数 >= 5）
	highFailure, err := s.logDB.Query(s.logDB.RebindQuery(`
		SELECT user_id, COALESCE(MAX(username), '') AS username, COUNT(*) AS total,
		       SUM(CASE WHEN success THEN 0 ELSE 1 END) AS failed,
		       (SUM(CASE WHEN success THEN 0 ELSE 1 END) * 1.0) / NULLIF(COUNT(*), 0) AS failure_rate
		FROM audit_logs
		WHERE created_at >= ?
		GROUP BY user_id
		HAVING COUNT(*) >= 5 AND (SUM(CASE WHEN success THEN 0 ELSE 1 END) * 1.0) / NULLIF(COUNT(*), 0) >= 0.5
		ORDER BY failure_rate DESC, total DESC
		LIMIT ?`), since, limit)
	if err == nil {
		out["high_failure_actors"] = highFailure
	}

	// 敏感操作（operation / security）最近记录
	sensitive, err := s.logDB.Query(s.logDB.RebindQuery(`
		SELECT id, user_id, COALESCE(username, '') AS username, created_at,
		       COALESCE(category, '') AS category, COALESCE(action, '') AS action,
		       COALESCE(method, '') AS method, COALESCE(route, '') AS route,
		       COALESCE(status, 0) AS status, success, COALESCE(ip, '') AS ip,
		       COALESCE(content, '') AS content
		FROM audit_logs
		WHERE created_at >= ? AND category IN ('operation', 'security')
		ORDER BY id DESC
		LIMIT ?`), since, limit)
	if err == nil {
		for _, r := range sensitive {
			r["content"] = truncate(toString(r["content"]), 160)
		}
		out["sensitive_operations"] = sensitive
	}

	// 访问令牌事件（access_token）按动作分布
	tokenEvents, err := s.logDB.Query(s.logDB.RebindQuery(`
		SELECT COALESCE(NULLIF(action, ''), 'unknown') AS action, COUNT(*) AS cnt,
		       SUM(CASE WHEN success THEN 0 ELSE 1 END) AS failed
		FROM audit_logs
		WHERE created_at >= ? AND category = 'access_token'
		GROUP BY COALESCE(NULLIF(action, ''), 'unknown')
		ORDER BY cnt DESC
		LIMIT ?`), since, limit)
	if err == nil {
		out["access_token_events"] = tokenEvents
	}

	return out, nil
}
