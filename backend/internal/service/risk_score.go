package service

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/new-api-tools/backend/internal/cache"
	"github.com/new-api-tools/backend/internal/compat"
	"github.com/new-api-tools/backend/internal/config"
	"github.com/new-api-tools/backend/internal/database"
)

// RiskScoreService 把分散的风控信号（日志、会话、审计、额度、缓存）
// 聚合成确定性的用户风险评分。与 AI 封禁不同，这里没有模型判断：
// 每条规则都给出阈值、命中值与可复核的证据，便于运营解释「为什么高分」。
type RiskScoreService struct {
	db        *database.Manager
	logDB     *database.Manager
	schema    *compat.Schema
	logSchema *compat.Schema
	thresholds RiskThresholds
}

// NewRiskScoreService 创建风险评分服务。
func NewRiskScoreService() *RiskScoreService {
	logDB := database.GetLog()
	return &RiskScoreService{
		db:         database.Get(),
		logDB:      logDB,
		schema:     compat.Detect(database.Get()),
		logSchema:  compat.DetectManager(logDB),
		thresholds: DefaultThresholds(),
	}
}

// NewRiskScoreServiceWithThresholds 使用自定义阈值构造（处置工单扫描使用）。
func NewRiskScoreServiceWithThresholds(th RiskThresholds) *RiskScoreService {
	svc := NewRiskScoreService()
	svc.thresholds = th.Normalize()
	return svc
}

// SetThresholds 更新阈值（测试与内部复用）。
func (s *RiskScoreService) SetThresholds(th RiskThresholds) {
	s.thresholds = th.Normalize()
}

func newRiskScoreServiceWith(db, logDB *database.Manager, schema, logSchema *compat.Schema) *RiskScoreService {
	return &RiskScoreService{db: db, logDB: logDB, schema: schema, logSchema: logSchema, thresholds: DefaultThresholds()}
}

// RiskRule 描述一条评分规则。
type RiskRule struct {
	Key         string  `json:"key"`
	Label       string  `json:"label"`
	Weight      int     `json:"weight"`
	Description string  `json:"description"`
	Threshold   float64 `json:"threshold"`
	Unit        string  `json:"unit,omitempty"`
	Source      string  `json:"source"`
}

// RiskSignal 是一次规则命中。
type RiskSignal struct {
	Key      string  `json:"key"`
	Label    string  `json:"label"`
	Score    int     `json:"score"`
	Value    float64 `json:"value"`
	Evidence string  `json:"evidence"`
}

// RiskUserRow 是评分结果行。
type RiskUserRow struct {
	UserID     int64        `json:"user_id"`
	Username   string       `json:"username"`
	UserGroup  string       `json:"user_group"`
	UserStatus int64        `json:"user_status"`
	CreatedAt  int64        `json:"created_at"`
	Score      int          `json:"score"`
	Level      string       `json:"level"`
	Signals    []RiskSignal `json:"signals"`
	Requests   int64        `json:"requests"`
	Failures   int64        `json:"failures"`
	FailureRate float64     `json:"failure_rate"`
	Quota      int64        `json:"quota"`
	IPs        int64        `json:"ips"`
	Tokens     int64        `json:"tokens"`
	Models     int64        `json:"models"`
}

// RiskThresholds 是评分规则的阈值集合，可由「处置工单」页持久化覆盖。
type RiskThresholds struct {
	MultiIP            int     `json:"multi_ip"`
	IPBurst            int     `json:"ip_burst"`
	TokenRotation      int     `json:"token_rotation_tokens"`
	FailureRatePct     float64 `json:"failure_rate_pct"`
	FailureMinRequests int     `json:"failure_min_requests"`
	RetryStormCount    int     `json:"retry_storm_count"`
	QuotaSpikeFactor   float64 `json:"quota_spike_factor"`
	QuotaSpikeMin      int64   `json:"quota_spike_min"`
	NightRatioPct      float64 `json:"night_ratio_pct"`
	NewAccountDays     float64 `json:"new_account_days"`
	LoginFailureCount  int     `json:"login_failure_count"`
	CacheWriteMin      int64   `json:"cache_write_min"`
}

// DefaultThresholds 返回出厂阈值。
func DefaultThresholds() RiskThresholds {
	return RiskThresholds{
		MultiIP:            5,
		IPBurst:            10,
		TokenRotation:      5,
		FailureRatePct:     30,
		FailureMinRequests: 50,
		RetryStormCount:    3,
		QuotaSpikeFactor:   3,
		QuotaSpikeMin:      100000,
		NightRatioPct:      50,
		NewAccountDays:     3,
		LoginFailureCount:  5,
		CacheWriteMin:      1000,
	}
}

// Normalize 修正非法值，避免 0/负数导致规则永不命中或除零。
func (t RiskThresholds) Normalize() RiskThresholds {
	d := DefaultThresholds()
	if t.MultiIP <= 0 {
		t.MultiIP = d.MultiIP
	}
	if t.IPBurst <= 0 {
		t.IPBurst = d.IPBurst
	}
	if t.TokenRotation <= 0 {
		t.TokenRotation = d.TokenRotation
	}
	if t.FailureRatePct <= 0 || t.FailureRatePct > 100 {
		t.FailureRatePct = d.FailureRatePct
	}
	if t.FailureMinRequests <= 0 {
		t.FailureMinRequests = d.FailureMinRequests
	}
	if t.RetryStormCount < 2 {
		t.RetryStormCount = d.RetryStormCount
	}
	if t.QuotaSpikeFactor < 1 {
		t.QuotaSpikeFactor = d.QuotaSpikeFactor
	}
	if t.QuotaSpikeMin <= 0 {
		t.QuotaSpikeMin = d.QuotaSpikeMin
	}
	if t.NightRatioPct <= 0 || t.NightRatioPct > 100 {
		t.NightRatioPct = d.NightRatioPct
	}
	if t.NewAccountDays <= 0 {
		t.NewAccountDays = d.NewAccountDays
	}
	if t.LoginFailureCount <= 0 {
		t.LoginFailureCount = d.LoginFailureCount
	}
	if t.CacheWriteMin <= 0 {
		t.CacheWriteMin = d.CacheWriteMin
	}
	return t
}

// RiskRules 返回规则清单（使用出厂默认阈值，用于文档与初始展示）。
func RiskRules() []RiskRule {
	d := DefaultThresholds()
	return []RiskRule{
		{Key: "multi_ip", Label: "多 IP 访问", Weight: 20, Threshold: float64(d.MultiIP), Unit: "个 IP", Source: "logs", Description: "窗口内不同出口 IP 数超过阈值"},
		{Key: "ip_burst", Label: "IP 爆发", Weight: 10, Threshold: float64(d.IPBurst), Unit: "个 IP", Source: "logs", Description: "IP 数进一步超过爆发阈值（叠加在 multi_ip 之上）"},
		{Key: "shared_ip", Label: "共享登录 IP", Weight: 15, Threshold: 2, Unit: "个账号", Source: "user_sessions", Description: "与其它账号共用同一登录 IP，常见于代充、养号"},
		{Key: "token_rotation", Label: "令牌轮换", Weight: 10, Threshold: float64(d.TokenRotation), Unit: "个令牌", Source: "logs", Description: "单用户令牌数多且平均每令牌请求少"},
		{Key: "high_failure", Label: "高失败率", Weight: 10, Threshold: d.FailureRatePct, Unit: "%", Source: "logs", Description: "失败请求占比过高且请求量达到最小样本"},
		{Key: "retry_storm", Label: "重试风暴", Weight: 10, Threshold: float64(d.RetryStormCount), Unit: "次", Source: "logs", Description: "同一 request_id 触发多次上游调用的请求数"},
		{Key: "quota_spike", Label: "额度突增", Weight: 15, Threshold: d.QuotaSpikeFactor, Unit: "倍", Source: "logs", Description: "当前窗口消耗超过上一等长窗口的倍数"},
		{Key: "night_activity", Label: "夜间集中", Weight: 10, Threshold: d.NightRatioPct, Unit: "%", Source: "logs", Description: "本地 0-6 点请求占比过高"},
		{Key: "new_account", Label: "新号高消耗", Weight: 20, Threshold: d.NewAccountDays, Unit: "天", Source: "users", Description: "注册不足 N 天但已产生明显额度消耗"},
		{Key: "login_failures", Label: "登录失败", Weight: 15, Threshold: float64(d.LoginFailureCount), Unit: "次", Source: "audit_logs", Description: "窗口内登录失败次数（撞库、暴力破解信号）"},
		{Key: "cache_write_only", Label: "缓存只写不读", Weight: 5, Threshold: float64(d.CacheWriteMin), Unit: "tokens", Source: "quota_data", Description: "写入缓存但从未命中，可能是异常重试或缓存失效"},
	}
}

// RiskRulesWith 返回按给定阈值渲染的规则清单（用于前端展示当前生效阈值）。
func RiskRulesWith(t RiskThresholds) []RiskRule {
	t = t.Normalize()
	rules := RiskRules()
	override := map[string]float64{
		"multi_ip":         float64(t.MultiIP),
		"ip_burst":         float64(t.IPBurst),
		"token_rotation":   float64(t.TokenRotation),
		"high_failure":     t.FailureRatePct,
		"retry_storm":      float64(t.RetryStormCount),
		"quota_spike":      t.QuotaSpikeFactor,
		"night_activity":   t.NightRatioPct,
		"new_account":      t.NewAccountDays,
		"login_failures":   float64(t.LoginFailureCount),
		"cache_write_only": float64(t.CacheWriteMin),
	}
	for i := range rules {
		if v, ok := override[rules[i].Key]; ok {
			rules[i].Threshold = v
		}
	}
	return rules
}

// RiskScoreParams 是评分请求参数。
type RiskScoreParams struct {
	Window      string
	Limit       int
	MinScore    int
	Level       string
	IncludeSafe bool
	NoCache     bool
}

// riskRaw 是单个用户的原始指标。
type riskRaw struct {
	userID      int64
	username    string
	requests    int64
	failures    int64
	quota       int64
	ips         int64
	tokens      int64
	models      int64
	nightReq    int64
	prevQuota   int64
	stormReqs   int64
	sharedIPs   int64
	loginFails  int64
	cacheWrite  int64
	createdAt   int64
	userStatus  int64
	userGroup   string
}

// Evaluate 返回按分数降序排列的风险用户列表。
func (s *RiskScoreService) Evaluate(p RiskScoreParams) (map[string]interface{}, error) {
	seconds, ok := WindowSeconds[p.Window]
	if !ok {
		seconds = 86400
		p.Window = "24h"
	}
	if p.Limit <= 0 || p.Limit > 500 {
		p.Limit = 100
	}
	if p.Level != "" && p.Level != "all" && p.Level != "high" && p.Level != "medium" && p.Level != "low" {
		p.Level = ""
	}

	cacheKey := fmt.Sprintf("risk:score:%s:%d:%d:%s", p.Window, p.Limit, p.MinScore, p.Level)
	cm := cache.Get()
	if !p.NoCache {
		var cached map[string]interface{}
		if found, _ := cm.GetJSON(cacheKey, &cached); found {
			return cached, nil
		}
	}

	now := time.Now().Unix()
	start := now - seconds
	prevStart := start - seconds

	raw := map[int64]*riskRaw{}

	// 1) 日志维度：请求/失败/IP/令牌/模型/额度/夜间
	tzOffset := timezoneOffsetSeconds()
	wlCond, wlArgs := PanelWhitelistNotInClause("l.user_id")
	wlSQL := ""
	if wlCond != "" {
		wlSQL = " AND " + wlCond
	}

	nightExpr := fmt.Sprintf("SUM(CASE WHEN ((l.created_at + %d) %% 86400) < 21600 THEN 1 ELSE 0 END)", tzOffset)
	logQuery := s.logDB.RebindQuery(fmt.Sprintf(`
		SELECT l.user_id AS user_id,
		       COALESCE(MAX(l.username), '') AS username,
		       COUNT(*) AS requests,
		       SUM(CASE WHEN l.type = 5 THEN 1 ELSE 0 END) AS failures,
		       COALESCE(SUM(l.quota), 0) AS quota,
		       COUNT(DISTINCT NULLIF(l.ip, '')) AS ips,
		       COUNT(DISTINCT NULLIF(l.token_id, 0)) AS tokens,
		       COUNT(DISTINCT NULLIF(l.model_name, '')) AS models,
		       %s AS night_req
		FROM logs l
		WHERE l.created_at >= ? AND l.type IN (2, 5)%s
		GROUP BY l.user_id`, nightExpr, wlSQL))

	logArgs := append([]interface{}{start}, wlArgs...)
	rows, err := s.logDB.Query(logQuery, logArgs...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		uid := toInt64(r["user_id"])
		if uid <= 0 {
			continue
		}
		raw[uid] = &riskRaw{
			userID:   uid,
			username: toString(r["username"]),
			requests: toInt64(r["requests"]),
			failures: toInt64(r["failures"]),
			quota:    toInt64(r["quota"]),
			ips:      toInt64(r["ips"]),
			tokens:   toInt64(r["tokens"]),
			models:   toInt64(r["models"]),
			nightReq: toInt64(r["night_req"]),
		}
	}

	// 2) 上一等长窗口额度（用于突增判定）
	prevQuery := s.logDB.RebindQuery(fmt.Sprintf(`
		SELECT l.user_id AS user_id, COALESCE(SUM(l.quota), 0) AS prev_quota
		FROM logs l
		WHERE l.created_at >= ? AND l.created_at < ? AND l.type = 2%s
		GROUP BY l.user_id`, wlSQL))
	prevArgs := append([]interface{}{prevStart, start}, wlArgs...)
	if prevRows, err := s.logDB.Query(prevQuery, prevArgs...); err == nil {
		for _, r := range prevRows {
			if rr, ok := raw[toInt64(r["user_id"])]; ok {
				rr.prevQuota = toInt64(r["prev_quota"])
			}
		}
	}

	// 3) 重试风暴用户计数
	if logHasRequestID(s.logDB) {
		stormQuery := s.logDB.RebindQuery(fmt.Sprintf(`
			SELECT t.user_id AS user_id, COUNT(*) AS storm_requests
			FROM (
				SELECT l.user_id AS user_id, l.request_id AS request_id
				FROM logs l
				WHERE l.created_at >= ? AND COALESCE(l.request_id, '') <> ''%s
				GROUP BY l.user_id, l.request_id
				HAVING COUNT(*) >= ?
			) t
			GROUP BY t.user_id`, wlSQL))
		stormArgs := append([]interface{}{start}, wlArgs...)
		stormArgs = append(stormArgs, s.thresholds.RetryStormCount)
		if stormRows, err := s.logDB.Query(stormQuery, stormArgs...); err == nil {
			for _, r := range stormRows {
				if rr, ok := raw[toInt64(r["user_id"])]; ok {
					rr.stormReqs = toInt64(r["storm_requests"])
				}
			}
		}
	}

	// 4) 会话共享 IP（主库 user_sessions，可选）
	if s.schema.HasTable("user_sessions") {
		sharedQuery := s.db.RebindQuery(`
			SELECT ss.user_id AS user_id, COUNT(*) AS shared_ips
			FROM user_sessions ss
			INNER JOIN (
				SELECT ip FROM user_sessions
				WHERE created_at >= ? AND COALESCE(ip, '') <> ''
				GROUP BY ip HAVING COUNT(DISTINCT user_id) >= 2
			) shared ON shared.ip = ss.ip
			WHERE ss.created_at >= ?
			GROUP BY ss.user_id`)
		if sharedRows, err := s.db.Query(sharedQuery, start, start); err == nil {
			for _, r := range sharedRows {
				uid := toInt64(r["user_id"])
				if rr, ok := raw[uid]; ok {
					rr.sharedIPs = toInt64(r["shared_ips"])
				} else {
					raw[uid] = &riskRaw{userID: uid, sharedIPs: toInt64(r["shared_ips"])}
				}
			}
		}
	}

	// 5) 登录失败（日志库 audit_logs，可选）
	if s.logSchema.HasTable("audit_logs") {
		loginQuery := s.logDB.RebindQuery(`
			SELECT user_id, COUNT(*) AS failures
			FROM audit_logs
			WHERE created_at >= ? AND category = 'login' AND success = false
			GROUP BY user_id`)
		if loginRows, err := s.logDB.Query(loginQuery, start); err == nil {
			for _, r := range loginRows {
				uid := toInt64(r["user_id"])
				if rr, ok := raw[uid]; ok {
					rr.loginFails = toInt64(r["failures"])
				} else {
					raw[uid] = &riskRaw{userID: uid, loginFails: toInt64(r["failures"])}
				}
			}
		}
	}

	// 6) 缓存只写不读（主库 quota_data，可选）
	if s.schema.HasTable("quota_data") && s.schema.HasColumn("quota_data", "cache_creation_tokens") {
		cacheQuery := s.db.RebindQuery(`
			SELECT user_id, COALESCE(SUM(cache_creation_tokens), 0) AS cache_write
			FROM quota_data
			WHERE created_at >= ? AND cache_creation_tokens > 0 AND cache_read_tokens = 0
			GROUP BY user_id`)
		if cacheRows, err := s.db.Query(cacheQuery, start); err == nil {
			for _, r := range cacheRows {
				uid := toInt64(r["user_id"])
				if rr, ok := raw[uid]; ok {
					rr.cacheWrite = toInt64(r["cache_write"])
				} else {
					raw[uid] = &riskRaw{userID: uid, cacheWrite: toInt64(r["cache_write"])}
				}
			}
		}
	}

	// 7) 用户属性（主库 users）
	if len(raw) > 0 {
		ids := make([]interface{}, 0, len(raw))
		for uid := range raw {
			ids = append(ids, uid)
		}
		userQuery := s.db.RebindQuery(fmt.Sprintf(`
			SELECT id, COALESCE(username, '') AS username, COALESCE(%s, '') AS grp,
			       COALESCE(status, 0) AS status, COALESCE(created_at, 0) AS created_at
			FROM users WHERE id IN (%s)`, s.db.QuoteIdentifier("group"), placeholders(len(ids))))
		if userRows, err := s.db.Query(userQuery, ids...); err == nil {
			for _, r := range userRows {
				uid := toInt64(r["id"])
				if rr, ok := raw[uid]; ok {
					if rr.username == "" {
						rr.username = toString(r["username"])
					}
					rr.userGroup = toString(r["grp"])
					rr.userStatus = toInt64(r["status"])
					rr.createdAt = toInt64(r["created_at"])
				}
			}
		}
	}

	// 8) 打分
	items := make([]RiskUserRow, 0, len(raw))
	counts := map[string]int64{"high": 0, "medium": 0, "low": 0, "safe": 0}
	for _, rr := range raw {
		row := scoreRiskUser(rr, now, s.thresholds)
		switch row.Level {
		case "high":
			counts["high"]++
		case "medium":
			counts["medium"]++
		case "low":
			counts["low"]++
		default:
			counts["safe"]++
		}
		if row.Score < p.MinScore {
			continue
		}
		if p.Level != "" && row.Level != p.Level {
			continue
		}
		if !p.IncludeSafe && row.Score == 0 {
			continue
		}
		items = append(items, row)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].Score != items[j].Score {
			return items[i].Score > items[j].Score
		}
		return items[i].Quota > items[j].Quota
	})

	if len(items) > p.Limit {
		items = items[:p.Limit]
	}

	result := map[string]interface{}{
		"supported":    true,
		"window":       p.Window,
		"window_seconds": seconds,
		"min_score":    p.MinScore,
		"level":        p.Level,
		"items":        items,
		"total":        len(items),
		"counts":       counts,
		"scored_users": len(raw),
		"rules":        RiskRulesWith(s.thresholds),
		"thresholds":   s.thresholds,
		"generated_at": now,
	}
	_ = cm.Set(cacheKey, result, time.Minute)
	return result, nil
}

// EvaluateUser 返回单个用户的评分明细。
func (s *RiskScoreService) EvaluateUser(userID int64, window string) (map[string]interface{}, error) {
	if userID <= 0 {
		return map[string]interface{}{"supported": false, "reason": "invalid user_id"}, nil
	}
	seconds, ok := WindowSeconds[window]
	if !ok {
		seconds = 86400
		window = "24h"
	}
	now := time.Now().Unix()
	start := now - seconds
	prevStart := start - seconds
	tzOffset := timezoneOffsetSeconds()

	rr := &riskRaw{userID: userID}

	// 用户属性
	if row, err := s.db.QueryOne(s.db.RebindQuery(fmt.Sprintf(
		"SELECT COALESCE(username,'') AS username, COALESCE(%s,'') AS grp, COALESCE(status,0) AS status, COALESCE(created_at,0) AS created_at FROM users WHERE id = ?",
		s.db.QuoteIdentifier("group"))), userID); err == nil && row != nil {
		rr.username = toString(row["username"])
		rr.userGroup = toString(row["grp"])
		rr.userStatus = toInt64(row["status"])
		rr.createdAt = toInt64(row["created_at"])
	}

	// 日志指标（日志库）
	if row, err := s.logDB.QueryOne(s.logDB.RebindQuery(fmt.Sprintf(`
		SELECT COUNT(*) AS requests,
		       SUM(CASE WHEN type = 5 THEN 1 ELSE 0 END) AS failures,
		       COALESCE(SUM(quota), 0) AS quota,
		       COUNT(DISTINCT NULLIF(ip, '')) AS ips,
		       COUNT(DISTINCT NULLIF(token_id, 0)) AS tokens,
		       COUNT(DISTINCT NULLIF(model_name, '')) AS models,
		       SUM(CASE WHEN ((created_at + %d) %% 86400) < 21600 THEN 1 ELSE 0 END) AS night_req
		FROM logs WHERE user_id = ? AND created_at >= ? AND type IN (2, 5)`, tzOffset)), userID, start); err == nil && row != nil {
		rr.requests = toInt64(row["requests"])
		rr.failures = toInt64(row["failures"])
		rr.quota = toInt64(row["quota"])
		rr.ips = toInt64(row["ips"])
		rr.tokens = toInt64(row["tokens"])
		rr.models = toInt64(row["models"])
		rr.nightReq = toInt64(row["night_req"])
	}

	// 上一窗口额度
	if row, err := s.logDB.QueryOne(s.logDB.RebindQuery(`
		SELECT COALESCE(SUM(quota), 0) AS prev_quota FROM logs
		WHERE user_id = ? AND created_at >= ? AND created_at < ? AND type = 2`), userID, prevStart, start); err == nil && row != nil {
		rr.prevQuota = toInt64(row["prev_quota"])
	}

	// 重试风暴
	if logHasRequestID(s.logDB) {
		if row, err := s.logDB.QueryOne(s.logDB.RebindQuery(`
			SELECT COUNT(*) AS storm_requests FROM (
				SELECT request_id FROM logs
				WHERE user_id = ? AND created_at >= ? AND COALESCE(request_id, '') <> ''
				GROUP BY request_id HAVING COUNT(*) >= ?
			) t`), userID, start, s.thresholds.RetryStormCount); err == nil && row != nil {
			rr.stormReqs = toInt64(row["storm_requests"])
		}
	}

	// 共享 IP
	if s.schema.HasTable("user_sessions") {
		if row, err := s.db.QueryOne(s.db.RebindQuery(`
			SELECT COUNT(*) AS shared_ips FROM user_sessions ss
			INNER JOIN (
				SELECT ip FROM user_sessions WHERE created_at >= ? AND COALESCE(ip,'') <> ''
				GROUP BY ip HAVING COUNT(DISTINCT user_id) >= 2
			) shared ON shared.ip = ss.ip
			WHERE ss.user_id = ? AND ss.created_at >= ?`), start, userID, start); err == nil && row != nil {
			rr.sharedIPs = toInt64(row["shared_ips"])
		}
	}

	// 登录失败
	if s.logSchema.HasTable("audit_logs") {
		if row, err := s.logDB.QueryOne(s.logDB.RebindQuery(`
			SELECT COUNT(*) AS failures FROM audit_logs
			WHERE user_id = ? AND created_at >= ? AND category = 'login' AND success = false`), userID, start); err == nil && row != nil {
			rr.loginFails = toInt64(row["failures"])
		}
	}

	// 缓存只写不读
	if s.schema.HasTable("quota_data") && s.schema.HasColumn("quota_data", "cache_creation_tokens") {
		if row, err := s.db.QueryOne(s.db.RebindQuery(`
			SELECT COALESCE(SUM(cache_creation_tokens), 0) AS cache_write FROM quota_data
			WHERE user_id = ? AND created_at >= ? AND cache_creation_tokens > 0 AND cache_read_tokens = 0`), userID, start); err == nil && row != nil {
			rr.cacheWrite = toInt64(row["cache_write"])
		}
	}

	row := scoreRiskUser(rr, now, s.thresholds)
	return map[string]interface{}{
		"supported":    true,
		"window":       window,
		"window_seconds": seconds,
		"user":         row,
		"rules":        RiskRulesWith(s.thresholds),
		"thresholds":   s.thresholds,
		"generated_at": now,
	}, nil
}

// scoreRiskUser 应用全部规则并返回评分行。
func scoreRiskUser(rr *riskRaw, now int64, th RiskThresholds) RiskUserRow {
	th = th.Normalize()
	row := RiskUserRow{
		UserID:     rr.userID,
		Username:   rr.username,
		UserGroup:  rr.userGroup,
		UserStatus: rr.userStatus,
		CreatedAt:  rr.createdAt,
		Requests:   rr.requests,
		Failures:   rr.failures,
		Quota:      rr.quota,
		IPs:        rr.ips,
		Tokens:     rr.tokens,
		Models:     rr.models,
		Signals:    []RiskSignal{},
	}
	if rr.requests > 0 {
		row.FailureRate = float64(rr.failures) / float64(rr.requests) * 100
	}

	add := func(key string, value float64, evidence string) {
		weight := 0
		label := key
		for _, r := range RiskRules() {
			if r.Key == key {
				weight = r.Weight
				label = r.Label
				break
			}
		}
		if weight == 0 {
			return
		}
		row.Signals = append(row.Signals, RiskSignal{
			Key: key, Label: label, Score: weight, Value: value, Evidence: evidence,
		})
		row.Score += weight
	}

	if rr.ips >= int64(th.MultiIP) {
		add("multi_ip", float64(rr.ips), fmt.Sprintf("%d 个 IP", rr.ips))
	}
	if rr.ips >= int64(th.IPBurst) {
		add("ip_burst", float64(rr.ips), fmt.Sprintf("%d 个 IP（≥%d）", rr.ips, th.IPBurst))
	}
	if rr.sharedIPs > 0 {
		add("shared_ip", float64(rr.sharedIPs), fmt.Sprintf("%d 个共享登录 IP", rr.sharedIPs))
	}
	if rr.tokens >= int64(th.TokenRotation) && rr.requests > 0 && rr.requests/rr.tokens <= 10 {
		add("token_rotation", float64(rr.tokens), fmt.Sprintf("%d 个令牌，平均每令牌 %d 次请求", rr.tokens, rr.requests/rr.tokens))
	}
	if rr.requests >= int64(th.FailureMinRequests) && row.FailureRate >= th.FailureRatePct {
		add("high_failure", row.FailureRate, fmt.Sprintf("失败率 %.1f%%（%d/%d）", row.FailureRate, rr.failures, rr.requests))
	}
	if rr.stormReqs >= 1 {
		add("retry_storm", float64(rr.stormReqs), fmt.Sprintf("%d 个请求触发重试风暴", rr.stormReqs))
	}
	if rr.quota >= th.QuotaSpikeMin {
		ratio := 0.0
		if rr.prevQuota > 0 {
			ratio = float64(rr.quota) / float64(rr.prevQuota)
		}
		if ratio >= th.QuotaSpikeFactor {
			add("quota_spike", ratio, fmt.Sprintf("消耗 %.1f 倍于上一窗口（%d → %d）", ratio, rr.prevQuota, rr.quota))
		}
	}
	if rr.requests >= int64(th.FailureMinRequests) && float64(rr.nightReq)*100/float64(rr.requests) >= th.NightRatioPct {
		ratio := float64(rr.nightReq) / float64(rr.requests) * 100
		add("night_activity", ratio, fmt.Sprintf("夜间请求占比 %.1f%%（%d/%d）", ratio, rr.nightReq, rr.requests))
	}
	if rr.createdAt > 0 {
		ageDays := float64(now-rr.createdAt) / 86400
		if ageDays <= th.NewAccountDays && rr.quota >= th.QuotaSpikeMin {
			add("new_account", ageDays, fmt.Sprintf("注册 %.1f 天，已消耗 %d 额度", ageDays, rr.quota))
		}
	}
	if rr.loginFails >= int64(th.LoginFailureCount) {
		add("login_failures", float64(rr.loginFails), fmt.Sprintf("%d 次登录失败", rr.loginFails))
	}
	if rr.cacheWrite >= th.CacheWriteMin {
		add("cache_write_only", float64(rr.cacheWrite), fmt.Sprintf("写入 %d 缓存 token 但无命中", rr.cacheWrite))
	}

	if row.Score > 100 {
		row.Score = 100
	}
	switch {
	case row.Score >= 60:
		row.Level = "high"
	case row.Score >= 35:
		row.Level = "medium"
	case row.Score >= 15:
		row.Level = "low"
	default:
		row.Level = "safe"
	}
	if row.Signals == nil {
		row.Signals = []RiskSignal{}
	}
	return row
}

// timezoneOffsetSeconds 返回配置时区相对 UTC 的秒偏移（用于夜间时段判断）。
func timezoneOffsetSeconds() int64 {
	loc := time.Local
	if cfg := config.TryGet(); cfg != nil && cfg.TimeZone != "" {
		if l, err := time.LoadLocation(cfg.TimeZone); err == nil {
			loc = l
		}
	}
	_, offset := time.Now().In(loc).Zone()
	return int64(offset)
}

// ExportRiskScoreCSV 生成风险评分 CSV。
func (s *RiskScoreService) ExportRiskScoreCSV(p RiskScoreParams) (string, error) {
	p.NoCache = true
	if p.Limit <= 0 || p.Limit > 5000 {
		p.Limit = 1000
	}
	res, err := s.Evaluate(p)
	if err != nil {
		return "", err
	}
	items, _ := res["items"].([]RiskUserRow)

	var b strings.Builder
	b.WriteString("user_id,username,group,status,score,level,requests,failures,failure_rate,quota,ips,tokens,models,signals\n")
	for _, it := range items {
		sigKeys := make([]string, 0, len(it.Signals))
		for _, sg := range it.Signals {
			sigKeys = append(sigKeys, sg.Key)
		}
		b.WriteString(fmt.Sprintf("%d,%s,%s,%d,%d,%s,%d,%d,%.2f,%d,%d,%d,%d,%s\n",
			it.UserID, csvEscape(it.Username), csvEscape(it.UserGroup), it.UserStatus,
			it.Score, it.Level, it.Requests, it.Failures, it.FailureRate, it.Quota,
			it.IPs, it.Tokens, it.Models, csvEscape(strings.Join(sigKeys, "|"))))
	}
	return b.String(), nil
}

func csvEscape(v string) string {
	if strings.ContainsAny(v, ",\"\n") {
		return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
	}
	return v
}
