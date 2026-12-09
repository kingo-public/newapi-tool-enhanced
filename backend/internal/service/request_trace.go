package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/new-api-tools/backend/internal/compat"
	"github.com/new-api-tools/backend/internal/database"
)

// RequestTraceService 用 new-api v1.0.0 的 logs.request_id /
// logs.upstream_request_id 做单请求全链路追踪：
// 一次请求可能在 logs 里留下多条记录（重试、跨渠道），这里按 request_id
// 聚合，并补齐用户、令牌、渠道上下文。
type RequestTraceService struct {
	db     *database.Manager
	logDB  *database.Manager
	schema *compat.Schema
}

// NewRequestTraceService 创建请求追踪服务。
func NewRequestTraceService() *RequestTraceService {
	return &RequestTraceService{
		db:     database.Get(),
		logDB:  database.GetLog(),
		schema: compat.DetectManager(database.GetLog()),
	}
}

// newRequestTraceServiceWith 用于测试注入固定结构快照。
func newRequestTraceServiceWith(db *database.Manager, schema *compat.Schema) *RequestTraceService {
	return &RequestTraceService{db: db, logDB: db, schema: schema}
}

// TraceLog 是单条日志记录。
type TraceLog struct {
	ID                int64       `json:"id"`
	CreatedAt         int64       `json:"created_at"`
	Type              int64       `json:"type"`
	Content           string      `json:"content"`
	UserID            int64       `json:"user_id"`
	Username          string      `json:"username"`
	TokenID           int64       `json:"token_id"`
	TokenName         string      `json:"token_name"`
	ModelName         string      `json:"model_name"`
	Quota             int64       `json:"quota"`
	PromptTokens      int64       `json:"prompt_tokens"`
	CompletionTokens  int64       `json:"completion_tokens"`
	UseTime           int64       `json:"use_time"`
	IsStream          bool        `json:"is_stream"`
	ChannelID         int64       `json:"channel_id"`
	ChannelName       string      `json:"channel_name"`
	Group             string      `json:"group"`
	IP                string      `json:"ip"`
	RequestID         string      `json:"request_id"`
	UpstreamRequestID string      `json:"upstream_request_id"`
	Other             string      `json:"other"`
	OtherParsed       interface{} `json:"other_parsed,omitempty"`
}

// TraceResult 是追踪结果。
type TraceResult struct {
	Supported bool                     `json:"supported"`
	Reason    string                   `json:"reason,omitempty"`
	Query     map[string]string        `json:"query"`
	Found     bool                     `json:"found"`
	Entries   []TraceLog               `json:"entries"`
	Primary   *TraceLog                `json:"primary,omitempty"`
	User      map[string]interface{}   `json:"user,omitempty"`
	Token     map[string]interface{}   `json:"token,omitempty"`
	Channel   map[string]interface{}   `json:"channel,omitempty"`
	Timeline  []map[string]interface{} `json:"timeline"`
	TotalCost int64                    `json:"total_quota"`
}

// TraceParams 是追踪查询参数。
type TraceParams struct {
	RequestID         string
	UpstreamRequestID string
	LogID             int64
}

// Trace 按 request_id / upstream_request_id / log_id 追踪。
func (s *RequestTraceService) Trace(p TraceParams) (*TraceResult, error) {
	out := &TraceResult{Supported: true, Entries: []TraceLog{}, Timeline: []map[string]interface{}{}}
	out.Query = map[string]string{
		"request_id":          p.RequestID,
		"upstream_request_id": p.UpstreamRequestID,
	}
	if p.LogID > 0 {
		out.Query["log_id"] = fmt.Sprintf("%d", p.LogID)
	}

	hasReq := s.hasLogColumn("request_id")
	hasUpstream := s.hasLogColumn("upstream_request_id")
	if (p.RequestID != "" || p.UpstreamRequestID != "") && !hasReq && !hasUpstream {
		out.Supported = false
		out.Reason = "当前日志库缺少 request_id / upstream_request_id 列：请升级到 new-api v1.0.0-rc.20+"
		return out, nil
	}

	where := []string{}
	args := []interface{}{}
	if p.LogID > 0 {
		where = append(where, "id = ?")
		args = append(args, p.LogID)
	}
	if p.RequestID != "" {
		if hasReq {
			where = append(where, "request_id = ?")
			args = append(args, p.RequestID)
		}
		if hasUpstream {
			where = append(where, "upstream_request_id = ?")
			args = append(args, p.RequestID)
		}
	}
	if p.UpstreamRequestID != "" {
		if hasUpstream {
			where = append(where, "upstream_request_id = ?")
			args = append(args, p.UpstreamRequestID)
		}
		if hasReq {
			where = append(where, "request_id = ?")
			args = append(args, p.UpstreamRequestID)
		}
	}
	if len(where) == 0 {
		out.Found = false
		out.Reason = "请提供 request_id、upstream_request_id 或 log_id"
		return out, nil
	}

	hasChannelName := s.hasLogColumn("channel_name")
	channelNameExpr := exprOr(hasChannelName, "COALESCE(channel_name, '')", "''")
	orderExpr := "id DESC"
	if s.logDB.IsCH {
		orderExpr = "created_at DESC"
	}
	requestExpr := exprOr(hasReq, "COALESCE(request_id, '')", "''")
	upstreamExpr := exprOr(hasUpstream, "COALESCE(upstream_request_id, '')", "''")

	query := s.logDB.RebindQuery(fmt.Sprintf(`
		SELECT id, created_at, COALESCE(type, 0) AS type, COALESCE(content, '') AS content,
		       COALESCE(user_id, 0) AS user_id, COALESCE(username, '') AS username,
		       COALESCE(token_id, 0) AS token_id, COALESCE(token_name, '') AS token_name,
		       COALESCE(model_name, '') AS model_name, COALESCE(quota, 0) AS quota,
		       COALESCE(prompt_tokens, 0) AS prompt_tokens, COALESCE(completion_tokens, 0) AS completion_tokens,
		       COALESCE(use_time, 0) AS use_time, is_stream,
		       COALESCE(channel_id, 0) AS channel_id, %s AS channel_name,
		       COALESCE(%s, '') AS grp, COALESCE(ip, '') AS ip,
		       %s AS request_id, %s AS upstream_request_id,
		       COALESCE(other, '') AS other
		FROM logs
		WHERE %s
		ORDER BY %s
		LIMIT 100`, channelNameExpr, s.logDB.QuoteIdentifier("group"), requestExpr, upstreamExpr, strings.Join(where, " OR "), orderExpr))

	rows, err := s.logDB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		out.Found = false
		return out, nil
	}

	for _, r := range rows {
		entry := TraceLog{
			ID:                toInt64(r["id"]),
			CreatedAt:         toInt64(r["created_at"]),
			Type:              toInt64(r["type"]),
			Content:           toString(r["content"]),
			UserID:            toInt64(r["user_id"]),
			Username:          toString(r["username"]),
			TokenID:           toInt64(r["token_id"]),
			TokenName:         toString(r["token_name"]),
			ModelName:         toString(r["model_name"]),
			Quota:             toInt64(r["quota"]),
			PromptTokens:      toInt64(r["prompt_tokens"]),
			CompletionTokens:  toInt64(r["completion_tokens"]),
			UseTime:           toInt64(r["use_time"]),
			IsStream:          toBool(r["is_stream"]),
			ChannelID:         toInt64(r["channel_id"]),
			ChannelName:       toString(r["channel_name"]),
			Group:             toString(r["grp"]),
			IP:                toString(r["ip"]),
			RequestID:         toString(r["request_id"]),
			UpstreamRequestID: toString(r["upstream_request_id"]),
			Other:             toString(r["other"]),
		}
		if entry.Other != "" {
			var parsed interface{}
			if err := json.Unmarshal([]byte(entry.Other), &parsed); err == nil {
				entry.OtherParsed = parsed
			}
		}
		out.Entries = append(out.Entries, entry)
		out.TotalCost += entry.Quota
	}

	if !hasChannelName {
		names := s.channelNames(collectIDs(out.Entries, func(e TraceLog) int64 { return e.ChannelID }))
		for i := range out.Entries {
			if n, ok := names[out.Entries[i].ChannelID]; ok {
				out.Entries[i].ChannelName = n
			}
		}
	}

	primary := out.Entries[0]
	out.Primary = &primary
	out.Found = true

	// 时间线：按时间正序，方便看重试链
	for i := len(out.Entries) - 1; i >= 0; i-- {
		e := out.Entries[i]
		out.Timeline = append(out.Timeline, map[string]interface{}{
			"id":                  e.ID,
			"created_at":          e.CreatedAt,
			"type":                e.Type,
			"channel_id":          e.ChannelID,
			"channel_name":        e.ChannelName,
			"model_name":          e.ModelName,
			"quota":               e.Quota,
			"use_time":            e.UseTime,
			"prompt_tokens":       e.PromptTokens,
			"completion_tokens":   e.CompletionTokens,
			"upstream_request_id": e.UpstreamRequestID,
			"content":             truncate(e.Content, 200),
		})
	}

	out.User = s.lookupUser(primary.UserID)
	out.Token = s.lookupToken(primary.TokenID)
	out.Channel = s.lookupChannel(primary.ChannelID)

	return out, nil
}

// RecentParams 是最近日志列表参数。
type RecentParams struct {
	UserID    int64
	ModelName string
	IP        string
	OnlyError bool
	StartTime int64
	EndTime   int64
	Limit     int
}

// ListRecent 返回最近带 request_id 的日志，用于追踪页面的入口列表。
func (s *RequestTraceService) ListRecent(p RecentParams) (map[string]interface{}, error) {
	if p.Limit <= 0 || p.Limit > 200 {
		p.Limit = 50
	}
	hasReq := s.hasLogColumn("request_id")
	hasUpstream := s.hasLogColumn("upstream_request_id")

	where := []string{"1=1"}
	args := []interface{}{}
	if p.UserID > 0 {
		where = append(where, "user_id = ?")
		args = append(args, p.UserID)
	}
	if p.ModelName != "" {
		where = append(where, "model_name = ?")
		args = append(args, p.ModelName)
	}
	if p.IP != "" {
		where = append(where, "ip = ?")
		args = append(args, p.IP)
	}
	if p.OnlyError {
		where = append(where, "type IN (2, 5)")
	}
	if p.StartTime > 0 {
		where = append(where, "created_at >= ?")
		args = append(args, p.StartTime)
	}
	if p.EndTime > 0 {
		where = append(where, "created_at <= ?")
		args = append(args, p.EndTime)
	}
	if hasReq {
		where = append(where, "COALESCE(request_id, '') <> ''")
	}

	hasChannelName := s.hasLogColumn("channel_name")
	channelNameExpr := exprOr(hasChannelName, "COALESCE(channel_name, '')", "''")
	orderExpr := "id DESC"
	if s.logDB.IsCH {
		orderExpr = "created_at DESC"
	}
	requestExpr := exprOr(hasReq, "COALESCE(request_id, '')", "''")
	upstreamExpr := exprOr(hasUpstream, "COALESCE(upstream_request_id, '')", "''")

	query := s.logDB.RebindQuery(fmt.Sprintf(`
		SELECT id, created_at, COALESCE(type, 0) AS type, COALESCE(user_id, 0) AS user_id,
		       COALESCE(username, '') AS username, COALESCE(model_name, '') AS model_name,
		       COALESCE(channel_id, 0) AS channel_id, %s AS channel_name,
		       COALESCE(token_id, 0) AS token_id, COALESCE(token_name, '') AS token_name,
		       COALESCE(quota, 0) AS quota, COALESCE(use_time, 0) AS use_time,
		       COALESCE(ip, '') AS ip, %s AS request_id, %s AS upstream_request_id,
		       COALESCE(content, '') AS content
		FROM logs
		WHERE %s
		ORDER BY %s
		LIMIT ?`, channelNameExpr, requestExpr, upstreamExpr, strings.Join(where, " AND "), orderExpr))

	listArgs := append(append([]interface{}{}, args...), p.Limit)
	rows, err := s.logDB.Query(query, listArgs...)
	if err != nil {
		return nil, err
	}

	items := make([]map[string]interface{}, 0, len(rows))
	for _, r := range rows {
		items = append(items, map[string]interface{}{
			"id":                  toInt64(r["id"]),
			"created_at":          toInt64(r["created_at"]),
			"type":                toInt64(r["type"]),
			"user_id":             toInt64(r["user_id"]),
			"username":            toString(r["username"]),
			"model_name":          toString(r["model_name"]),
			"channel_id":          toInt64(r["channel_id"]),
			"channel_name":        toString(r["channel_name"]),
			"token_id":            toInt64(r["token_id"]),
			"token_name":          toString(r["token_name"]),
			"quota":               toInt64(r["quota"]),
			"use_time":            toInt64(r["use_time"]),
			"ip":                  toString(r["ip"]),
			"request_id":          toString(r["request_id"]),
			"upstream_request_id": toString(r["upstream_request_id"]),
			"content":             truncate(toString(r["content"]), 160),
		})
	}

	if !hasChannelName {
		ids := make([]int64, 0, len(items))
		for _, it := range items {
			ids = append(ids, toInt64(it["channel_id"]))
		}
		names := s.channelNames(ids)
		for _, it := range items {
			if n, ok := names[toInt64(it["channel_id"])]; ok {
				it["channel_name"] = n
			}
		}
	}

	return map[string]interface{}{
		"supported":      hasReq || hasUpstream,
		"items":          items,
		"trace_columns":  map[string]bool{"request_id": hasReq, "upstream_request_id": hasUpstream},
		"generated_at":   time.Now().Unix(),
	}, nil
}

func (s *RequestTraceService) hasLogColumn(col string) bool {
	if s.schema != nil && len(s.schema.Tables) > 0 && s.schema.HasTable("logs") {
		if s.schema.HasColumn("logs", col) {
			return true
		}
	}
	switch col {
	case "request_id":
		return logHasRequestID(s.logDB)
	case "upstream_request_id":
		return logHasUpstreamRequestID(s.logDB)
	case "channel_name":
		return logHasChannelName(s.logDB)
	}
	return s.logDB.ColumnExists("logs", col)
}

func (s *RequestTraceService) channelNames(ids []int64) map[int64]string {
	out := map[int64]string{}
	uniq := make([]interface{}, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		uniq = append(uniq, id)
	}
	if len(uniq) == 0 {
		return out
	}
	rows, err := s.db.Query(s.db.RebindQuery(fmt.Sprintf(
		"SELECT id, COALESCE(name, '') AS name FROM channels WHERE id IN (%s)", placeholders(len(uniq)))), uniq...)
	if err != nil {
		return out
	}
	for _, r := range rows {
		out[toInt64(r["id"])] = toString(r["name"])
	}
	return out
}

func (s *RequestTraceService) lookupUser(id int64) map[string]interface{} {
	if id <= 0 {
		return nil
	}
	row, err := s.db.QueryOne(s.db.RebindQuery(fmt.Sprintf(
		"SELECT id, username, COALESCE(email, '') AS email, COALESCE(display_name, '') AS display_name, "+
			"COALESCE(status, 0) AS status, COALESCE(%s, '') AS grp, COALESCE(quota, 0) AS quota, "+
			"COALESCE(used_quota, 0) AS used_quota, COALESCE(request_count, 0) AS request_count "+
			"FROM users WHERE id = ?", s.db.QuoteIdentifier("group"))), id)
	if err != nil || row == nil {
		return nil
	}
	return map[string]interface{}{
		"id":            toInt64(row["id"]),
		"username":      toString(row["username"]),
		"email":         toString(row["email"]),
		"display_name":  toString(row["display_name"]),
		"status":        toInt64(row["status"]),
		"group":         toString(row["grp"]),
		"quota":         toInt64(row["quota"]),
		"used_quota":    toInt64(row["used_quota"]),
		"request_count": toInt64(row["request_count"]),
	}
}

func (s *RequestTraceService) lookupToken(id int64) map[string]interface{} {
	if id <= 0 {
		return nil
	}
	row, err := s.db.QueryOne(s.db.RebindQuery(fmt.Sprintf(
		"SELECT id, COALESCE(name, '') AS name, COALESCE(status, 0) AS status, "+
			"COALESCE(remain_quota, 0) AS remain_quota, unlimited_quota, "+
			"COALESCE(expired_time, -1) AS expired_time, COALESCE(%s, '') AS grp, "+
			"COALESCE(used_quota, 0) AS used_quota FROM tokens WHERE id = ?", s.db.QuoteIdentifier("group"))), id)
	if err != nil || row == nil {
		return nil
	}
	return map[string]interface{}{
		"id":              toInt64(row["id"]),
		"name":            toString(row["name"]),
		"status":          toInt64(row["status"]),
		"remain_quota":    toInt64(row["remain_quota"]),
		"unlimited_quota": toBool(row["unlimited_quota"]),
		"expired_time":    toInt64(row["expired_time"]),
		"group":           toString(row["grp"]),
		"used_quota":      toInt64(row["used_quota"]),
	}
}

func (s *RequestTraceService) lookupChannel(id int64) map[string]interface{} {
	if id <= 0 {
		return nil
	}
	row, err := s.db.QueryOne(s.db.RebindQuery(`
		SELECT id, COALESCE(name, '') AS name, COALESCE(type, 0) AS type, COALESCE(status, 0) AS status,
		       COALESCE(priority, 0) AS priority, COALESCE(weight, 0) AS weight
		FROM channels WHERE id = ?`), id)
	if err != nil || row == nil {
		return nil
	}
	return map[string]interface{}{
		"id":       toInt64(row["id"]),
		"name":     toString(row["name"]),
		"type":     toInt64(row["type"]),
		"status":   toInt64(row["status"]),
		"priority": toInt64(row["priority"]),
		"weight":   toInt64(row["weight"]),
	}
}

func collectIDs(entries []TraceLog, pick func(TraceLog) int64) []int64 {
	out := make([]int64, 0, len(entries))
	for _, e := range entries {
		out = append(out, pick(e))
	}
	return out
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
