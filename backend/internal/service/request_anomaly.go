package service

import (
	"fmt"
	"time"

	"github.com/new-api-tools/backend/internal/cache"
	"github.com/new-api-tools/backend/internal/compat"
	"github.com/new-api-tools/backend/internal/database"
)

// RequestAnomalyService 基于 new-api v1.0.0 的 logs.request_id 与
// quota_data 缓存列做请求级异常检测：
//   - 重试风暴：同一 request_id 在窗口内产生多条日志（渠道连续失败后重试）
//   - 渠道失败集中：失败率异常高的渠道
//   - 缓存异常：只写不读（cache_creation 高而 cache_read 为 0）
type RequestAnomalyService struct {
	db     *database.Manager
	logDB  *database.Manager
	schema *compat.Schema
}

// NewRequestAnomalyService 创建请求异常服务。
func NewRequestAnomalyService() *RequestAnomalyService {
	logDB := database.GetLog()
	return &RequestAnomalyService{
		db:     database.Get(),
		logDB:  logDB,
		schema: compat.DetectManager(logDB),
	}
}

func newRequestAnomalyServiceWith(db *database.Manager, schema *compat.Schema) *RequestAnomalyService {
	return &RequestAnomalyService{db: db, logDB: db, schema: schema}
}

// RetryStormRow 是一次重试风暴。
type RetryStormRow struct {
	RequestID     string `json:"request_id"`
	LogCount      int64  `json:"log_count"`
	FailedCount   int64  `json:"failed_count"`
	UserID        int64  `json:"user_id"`
	Username      string `json:"username"`
	ModelName     string `json:"model_name"`
	ChannelCount  int64  `json:"channel_count"`
	FirstAt       int64  `json:"first_at"`
	LastAt        int64  `json:"last_at"`
	SpanSeconds   int64  `json:"span_seconds"`
	TotalQuota    int64  `json:"total_quota"`
}

// ChannelFailureRow 是渠道失败统计。
type ChannelFailureRow struct {
	ChannelID   int64   `json:"channel_id"`
	ChannelName string  `json:"channel_name"`
	Requests    int64   `json:"requests"`
	Failed      int64   `json:"failed"`
	FailureRate float64 `json:"failure_rate"`
	AvgUseTime  float64 `json:"avg_use_time"`
}

// CacheAnomalyRow 是缓存只写不读的模型统计。
type CacheAnomalyRow struct {
	ModelName           string  `json:"model_name"`
	Requests            int64   `json:"requests"`
	TotalTokens         int64   `json:"total_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	ReadRatio           float64 `json:"read_ratio"`
	Quota               int64   `json:"quota"`
}

// GetRetryStorms 返回窗口内日志条数超过阈值的 request_id。
func (s *RequestAnomalyService) GetRetryStorms(days, minLogs, limit int) (map[string]interface{}, error) {
	if days <= 0 || days > 30 {
		days = 1
	}
	if minLogs <= 1 {
		minLogs = 3
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	if !logHasRequestID(s.logDB) {
		return map[string]interface{}{
			"supported": false,
			"reason":    "当前日志库缺少 logs.request_id 列：需要 new-api v1.0.0-rc.20+",
			"items":     []RetryStormRow{},
		}, nil
	}

	cacheKey := fmt.Sprintf("risk:retry-storms:%d:%d:%d", days, minLogs, limit)
	cm := cache.Get()
	var cached map[string]interface{}
	if found, _ := cm.GetJSON(cacheKey, &cached); found {
		return cached, nil
	}

	since := time.Now().AddDate(0, 0, -days).Unix()
	query := s.logDB.RebindQuery(`
		SELECT request_id,
		       COUNT(*) AS log_count,
		       SUM(CASE WHEN type = 5 THEN 1 ELSE 0 END) AS failed_count,
		       COALESCE(MAX(user_id), 0) AS user_id,
		       COALESCE(MAX(username), '') AS username,
		       COALESCE(MAX(model_name), '') AS model_name,
		       COUNT(DISTINCT channel_id) AS channel_count,
		       MIN(created_at) AS first_at,
		       MAX(created_at) AS last_at,
		       COALESCE(SUM(quota), 0) AS total_quota
		FROM logs
		WHERE created_at >= ? AND COALESCE(request_id, '') <> ''
		GROUP BY request_id
		HAVING COUNT(*) >= ?
		ORDER BY log_count DESC, failed_count DESC
		LIMIT ?`)

	rows, err := s.logDB.Query(query, since, minLogs, limit)
	if err != nil {
		return nil, err
	}

	items := make([]RetryStormRow, 0, len(rows))
	for _, r := range rows {
		item := RetryStormRow{
			RequestID:    toString(r["request_id"]),
			LogCount:     toInt64(r["log_count"]),
			FailedCount:  toInt64(r["failed_count"]),
			UserID:       toInt64(r["user_id"]),
			Username:     toString(r["username"]),
			ModelName:    toString(r["model_name"]),
			ChannelCount: toInt64(r["channel_count"]),
			FirstAt:      toInt64(r["first_at"]),
			LastAt:       toInt64(r["last_at"]),
			TotalQuota:   toInt64(r["total_quota"]),
		}
		if item.LastAt > item.FirstAt {
			item.SpanSeconds = item.LastAt - item.FirstAt
		}
		items = append(items, item)
	}

	result := map[string]interface{}{
		"supported":   true,
		"window_days": days,
		"min_logs":    minLogs,
		"items":       items,
	}
	_ = cm.Set(cacheKey, result, time.Minute)
	return result, nil
}

// GetChannelFailures 返回失败率最高的渠道（窗口内请求数达到阈值）。
func (s *RequestAnomalyService) GetChannelFailures(days, minRequests, limit int) (map[string]interface{}, error) {
	if days <= 0 || days > 30 {
		days = 1
	}
	if minRequests <= 0 {
		minRequests = 10
	}
	if limit <= 0 || limit > 200 {
		limit = 20
	}

	since := time.Now().AddDate(0, 0, -days).Unix()
	query := s.logDB.RebindQuery(`
		SELECT channel_id,
		       COUNT(*) AS requests,
		       SUM(CASE WHEN type = 5 THEN 1 ELSE 0 END) AS failed,
		       (SUM(CASE WHEN type = 5 THEN 1 ELSE 0 END) * 1.0) / NULLIF(COUNT(*), 0) * 100 AS failure_rate,
		       COALESCE(AVG(NULLIF(use_time, 0)), 0) AS avg_use_time
		FROM logs
		WHERE created_at >= ? AND type IN (2, 5)
		GROUP BY channel_id
		HAVING COUNT(*) >= ?
		ORDER BY failure_rate DESC, requests DESC
		LIMIT ?`)

	rows, err := s.logDB.Query(query, since, minRequests, limit)
	if err != nil {
		return nil, err
	}

	// 渠道名在主库，单独回填（日志库可能独立部署）
	names := s.channelNames(rows)
	items := make([]ChannelFailureRow, 0, len(rows))
	for _, r := range rows {
		cid := toInt64(r["channel_id"])
		items = append(items, ChannelFailureRow{
			ChannelID:   cid,
			ChannelName: names[cid],
			Requests:    toInt64(r["requests"]),
			Failed:      toInt64(r["failed"]),
			FailureRate: toFloat64(r["failure_rate"]),
			AvgUseTime:  toFloat64(r["avg_use_time"]),
		})
	}

	return map[string]interface{}{
		"supported":    true,
		"window_days":  days,
		"min_requests": minRequests,
		"items":        items,
	}, nil
}

// GetCacheAnomalies 返回「只写不读」的模型：缓存写入很多但命中为 0。
func (s *RequestAnomalyService) GetCacheAnomalies(days, limit int) (map[string]interface{}, error) {
	mainSchema := compat.Detect(s.db)
	if !mainSchema.HasTable("quota_data") || !mainSchema.HasColumn("quota_data", "cache_creation_tokens") {
		return map[string]interface{}{
			"supported": false,
			"reason":    "缺少 quota_data.cache_creation_tokens：需要 new-api v1.0.0-rc.20+ 且开启 DATA_EXPORT",
			"items":     []CacheAnomalyRow{},
		}, nil
	}
	if days <= 0 || days > 90 {
		days = 7
	}
	if limit <= 0 || limit > 200 {
		limit = 20
	}

	since := time.Now().AddDate(0, 0, -days).Unix()
	query := s.db.RebindQuery(`
		SELECT COALESCE(NULLIF(model_name, ''), 'unknown') AS model_name,
		       COUNT(*) AS requests,
		       COALESCE(SUM(token_used), 0) AS total_tokens,
		       COALESCE(SUM(cache_read_tokens), 0) AS cache_read,
		       COALESCE(SUM(cache_creation_tokens), 0) AS cache_creation,
		       COALESCE(SUM(quota), 0) AS quota
		FROM quota_data
		WHERE created_at >= ?
		GROUP BY COALESCE(NULLIF(model_name, ''), 'unknown')
		HAVING SUM(cache_creation_tokens) > 0 AND SUM(cache_read_tokens) = 0
		ORDER BY SUM(cache_creation_tokens) DESC
		LIMIT ?`)

	rows, err := s.db.Query(query, since, limit)
	if err != nil {
		return nil, err
	}

	items := make([]CacheAnomalyRow, 0, len(rows))
	for _, r := range rows {
		row := CacheAnomalyRow{
			ModelName:           toString(r["model_name"]),
			Requests:            toInt64(r["requests"]),
			TotalTokens:         toInt64(r["total_tokens"]),
			CacheReadTokens:     toInt64(r["cache_read"]),
			CacheCreationTokens: toInt64(r["cache_creation"]),
			Quota:               toInt64(r["quota"]),
		}
		if row.TotalTokens > 0 {
			row.ReadRatio = float64(row.CacheReadTokens) / float64(row.TotalTokens) * 100
		}
		items = append(items, row)
	}

	return map[string]interface{}{
		"supported":   true,
		"window_days": days,
		"items":       items,
	}, nil
}

// channelNames 从主库按 channel_id 批量取渠道名。
func (s *RequestAnomalyService) channelNames(rows []map[string]interface{}) map[int64]string {
	out := map[int64]string{}
	ids := make([]interface{}, 0, len(rows))
	seen := map[int64]bool{}
	for _, r := range rows {
		id := toInt64(r["channel_id"])
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return out
	}
	query := s.db.RebindQuery(fmt.Sprintf(
		"SELECT id, COALESCE(name, '') AS name FROM channels WHERE id IN (%s)", placeholders(len(ids))))
	list, err := s.db.Query(query, ids...)
	if err != nil {
		return out
	}
	for _, r := range list {
		out[toInt64(r["id"])] = toString(r["name"])
	}
	return out
}
