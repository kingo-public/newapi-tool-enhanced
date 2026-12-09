package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/new-api-tools/backend/internal/cache"
	"github.com/new-api-tools/backend/internal/compat"
	"github.com/new-api-tools/backend/internal/database"
)

// CacheInsightsService 基于 new-api v1.0.0 的 quota_data 缓存统计列
// （cache_read_tokens / cache_creation_tokens）做成本洞察。
//
// 语义（见 new-api model/log.go）：
//   TokenUsed           = prompt_tokens + completion_tokens
//   CacheReadTokens     = prompt 中被缓存命中的 token
//   CacheCreationTokens = 写入缓存的 token
// 因此 cache_read_ratio = cache_read_tokens / token_used 即「全量 token 的缓存命中占比」。
type CacheInsightsService struct {
	db     *database.Manager
	schema *compat.Schema
}

// NewCacheInsightsService 创建缓存洞察服务。
func NewCacheInsightsService() *CacheInsightsService {
	return &CacheInsightsService{db: database.Get(), schema: compat.Detect(database.Get())}
}

// newCacheInsightsServiceWith 用于测试注入固定结构快照。
func newCacheInsightsServiceWith(db *database.Manager, schema *compat.Schema) *CacheInsightsService {
	return &CacheInsightsService{db: db, schema: schema}
}

// CacheOverview 是缓存命中总览。
type CacheOverview struct {
	Supported           bool    `json:"supported"`
	Reason              string  `json:"reason,omitempty"`
	WindowDays          int     `json:"window_days"`
	Requests            int64   `json:"requests"`
	TotalTokens         int64   `json:"total_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	Quota               int64   `json:"quota"`
	CacheReadRatio      float64 `json:"cache_read_ratio"`
	CacheWriteRatio     float64 `json:"cache_write_ratio"`
	EstimatedSavedQuota float64 `json:"estimated_saved_quota"`
	EstimatedSavedRatio float64 `json:"estimated_saved_ratio"`
	ActiveModels        int64   `json:"active_models"`
	HasExportData       bool    `json:"has_export_data"`
	GeneratedAt         int64   `json:"generated_at"`
}

// CacheBreakdownRow 是单一维度的缓存表现。
type CacheBreakdownRow struct {
	Key                 string  `json:"key"`
	Requests            int64   `json:"requests"`
	TotalTokens         int64   `json:"total_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	Quota               int64   `json:"quota"`
	CacheReadRatio      float64 `json:"cache_read_ratio"`
	EstimatedSavedQuota float64 `json:"estimated_saved_quota"`
}

// cacheSupported 判断 quota_data 是否具备缓存统计能力。
func (s *CacheInsightsService) cacheSupported() (bool, string) {
	if !s.schema.HasTable("quota_data") {
		return false, "缺少 quota_data 表：new-api 需要开启 DATA_EXPORT（数据看板导出）"
	}
	if !s.schema.HasColumn("quota_data", "cache_read_tokens") {
		return false, "quota_data 缺少 cache_read_tokens 列：请升级到 new-api v1.0.0-rc.20+"
	}
	return true, ""
}

// pricing 保存从 options 表解析出的计价参数，用于估算缓存节省。
type pricing struct {
	modelRatio map[string]float64
	cacheRatio map[string]float64
	defaultRatio float64
	defaultCache float64
}

// loadPricing 读取 options 里的 ModelRatio / CacheRatio。
// 解析失败时返回保守默认值（ratio=1、cacheRatio=0.1），保证不阻断统计。
func (s *CacheInsightsService) loadPricing() pricing {
	p := pricing{
		modelRatio:   map[string]float64{},
		cacheRatio:   map[string]float64{},
		defaultRatio: 1,
		defaultCache: 0.1,
	}
	if !s.schema.HasTable("options") {
		return p
	}
	keyCol := s.db.QuoteIdentifier("key")
	rows, err := s.db.Query(fmt.Sprintf(`SELECT %s AS k, value FROM options WHERE %s IN ('ModelRatio','CacheRatio','CompletionRatio')`, keyCol, keyCol))
	if err != nil {
		return p
	}
	for _, r := range rows {
		key := toString(r["k"])
		raw := toString(r["value"])
		if strings.TrimSpace(raw) == "" {
			continue
		}
		switch key {
		case "ModelRatio":
			_ = json.Unmarshal([]byte(raw), &p.modelRatio)
		case "CacheRatio":
			// 既可能是 {"model": 0.1} 也可能是全局数值
			var asMap map[string]float64
			if err := json.Unmarshal([]byte(raw), &asMap); err == nil {
				p.cacheRatio = asMap
			} else {
				var asNum float64
				if err := json.Unmarshal([]byte(raw), &asNum); err == nil && asNum > 0 {
					p.defaultCache = asNum
				}
			}
		}
	}
	return p
}

// estimateSaved 估算缓存命中节省的额度（new-api quota 单位）。
// 计费公式近似为 quota = tokens × modelRatio × groupRatio；
// 缓存读按 cacheRatio 折扣，故节省 ≈ cacheRead × modelRatio × (1 − cacheRatio)。
func (p pricing) estimateSaved(model string, cacheRead int64) float64 {
	if cacheRead <= 0 {
		return 0
	}
	ratio, ok := p.modelRatio[model]
	if !ok || ratio <= 0 {
		ratio = p.defaultRatio
	}
	cacheRatio, ok := p.cacheRatio[model]
	if !ok || cacheRatio <= 0 {
		cacheRatio = p.defaultCache
	}
	if cacheRatio > 1 {
		cacheRatio = 1
	}
	return float64(cacheRead) * ratio * (1 - cacheRatio)
}

// GetOverview 返回时间窗口内的缓存总览。
func (s *CacheInsightsService) GetOverview(days int, noCache bool) (*CacheOverview, error) {
	if days <= 0 || days > 365 {
		days = 7
	}
	out := &CacheOverview{WindowDays: days, GeneratedAt: time.Now().Unix()}

	ok, reason := s.cacheSupported()
	if !ok {
		out.Supported = false
		out.Reason = reason
		return out, nil
	}
	out.Supported = true

	cacheKey := fmt.Sprintf("cache-insights:overview:%d", days)
	cm := cache.Get()
	if !noCache {
		var cached CacheOverview
		if found, _ := cm.GetJSON(cacheKey, &cached); found {
			return &cached, nil
		}
	}

	since := time.Now().AddDate(0, 0, -days).Unix()
	row, err := s.db.QueryOne(s.db.RebindQuery(`
		SELECT COUNT(*) AS requests,
		       COALESCE(SUM(token_used), 0) AS total_tokens,
		       COALESCE(SUM(cache_read_tokens), 0) AS cache_read,
		       COALESCE(SUM(cache_creation_tokens), 0) AS cache_creation,
		       COALESCE(SUM(quota), 0) AS quota,
		       COUNT(DISTINCT model_name) AS models
		FROM quota_data
		WHERE created_at >= ?`), since)
	if err != nil {
		return nil, err
	}
	if row != nil {
		out.Requests = toInt64(row["requests"])
		out.TotalTokens = toInt64(row["total_tokens"])
		out.CacheReadTokens = toInt64(row["cache_read"])
		out.CacheCreationTokens = toInt64(row["cache_creation"])
		out.Quota = toInt64(row["quota"])
		out.ActiveModels = toInt64(row["models"])
	}
	out.HasExportData = out.Requests > 0

	if out.TotalTokens > 0 {
		out.CacheReadRatio = float64(out.CacheReadTokens) / float64(out.TotalTokens) * 100
		out.CacheWriteRatio = float64(out.CacheCreationTokens) / float64(out.TotalTokens) * 100
	}

	if out.CacheReadTokens > 0 {
		p := s.loadPricing()
		// 逐模型估算，避免用单一全局比率放大误差
		rows, err := s.db.Query(s.db.RebindQuery(`
			SELECT COALESCE(model_name, '') AS model, COALESCE(SUM(cache_read_tokens), 0) AS read_tokens
			FROM quota_data
			WHERE created_at >= ?
			GROUP BY COALESCE(model_name, '')`), since)
		if err == nil {
			for _, r := range rows {
				out.EstimatedSavedQuota += p.estimateSaved(toString(r["model"]), toInt64(r["read_tokens"]))
			}
		}
		if total := float64(out.Quota) + out.EstimatedSavedQuota; total > 0 {
			out.EstimatedSavedRatio = out.EstimatedSavedQuota / total * 100
		}
	}

	_ = cm.Set(cacheKey, out, 2*time.Minute)
	return out, nil
}

// GetBreakdown 按维度聚合缓存表现。
// dimension 支持 model / channel / group / node / user。
func (s *CacheInsightsService) GetBreakdown(dimension string, days, limit int) (map[string]interface{}, error) {
	ok, reason := s.cacheSupported()
	if !ok {
		return map[string]interface{}{"supported": false, "reason": reason, "items": []CacheBreakdownRow{}}, nil
	}
	if days <= 0 || days > 365 {
		days = 7
	}
	if limit <= 0 || limit > 500 {
		limit = 20
	}

	var keyExpr, label string
	switch strings.ToLower(dimension) {
	case "channel":
		keyExpr, label = "channel_id", "channel"
	case "group":
		keyExpr, label = "COALESCE(use_group, '')", "group"
	case "node":
		keyExpr, label = "COALESCE(node_name, '')", "node"
	case "user":
		keyExpr, label = "COALESCE(username, '')", "user"
	default:
		keyExpr, label = "COALESCE(model_name, '')", "model"
	}

	since := time.Now().AddDate(0, 0, -days).Unix()
	query := s.db.RebindQuery(fmt.Sprintf(`
		SELECT %s AS bucket,
		       COUNT(*) AS requests,
		       COALESCE(SUM(token_used), 0) AS total_tokens,
		       COALESCE(SUM(cache_read_tokens), 0) AS cache_read,
		       COALESCE(SUM(cache_creation_tokens), 0) AS cache_creation,
		       COALESCE(SUM(quota), 0) AS quota
		FROM quota_data
		WHERE created_at >= ?
		GROUP BY %s
		ORDER BY total_tokens DESC
		LIMIT ?`, keyExpr, keyExpr))

	rows, err := s.db.Query(query, since, limit)
	if err != nil {
		return nil, err
	}

	p := s.loadPricing()
	items := make([]CacheBreakdownRow, 0, len(rows))
	for _, r := range rows {
		row := CacheBreakdownRow{
			Key:                 toString(r["bucket"]),
			Requests:            toInt64(r["requests"]),
			TotalTokens:         toInt64(r["total_tokens"]),
			CacheReadTokens:     toInt64(r["cache_read"]),
			CacheCreationTokens: toInt64(r["cache_creation"]),
			Quota:               toInt64(r["quota"]),
		}
		if row.Key == "" {
			row.Key = "unknown"
		}
		if row.TotalTokens > 0 {
			row.CacheReadRatio = float64(row.CacheReadTokens) / float64(row.TotalTokens) * 100
		}
		if label == "model" {
			row.EstimatedSavedQuota = p.estimateSaved(row.Key, row.CacheReadTokens)
		}
		items = append(items, row)
	}

	return map[string]interface{}{
		"supported": true,
		"dimension": label,
		"days":      days,
		"items":     items,
	}, nil
}

// GetTrend 返回按天的缓存 token 与命中率趋势。
func (s *CacheInsightsService) GetTrend(days int) (map[string]interface{}, error) {
	ok, reason := s.cacheSupported()
	if !ok {
		return map[string]interface{}{"supported": false, "reason": reason, "points": []map[string]interface{}{}}, nil
	}
	if days <= 0 || days > 365 {
		days = 30
	}
	since := time.Now().AddDate(0, 0, -days).Unix()

	rows, err := s.db.Query(s.db.RebindQuery(`
		SELECT (created_at - (created_at % 86400)) AS bucket,
		       COALESCE(SUM(token_used), 0) AS total_tokens,
		       COALESCE(SUM(cache_read_tokens), 0) AS cache_read,
		       COALESCE(SUM(cache_creation_tokens), 0) AS cache_creation,
		       COALESCE(SUM(quota), 0) AS quota,
		       COUNT(*) AS requests
		FROM quota_data
		WHERE created_at >= ?
		GROUP BY (created_at - (created_at % 86400))
		ORDER BY bucket ASC`), since)
	if err != nil {
		return nil, err
	}

	points := make([]map[string]interface{}, 0, len(rows))
	for _, r := range rows {
		total := toInt64(r["total_tokens"])
		read := toInt64(r["cache_read"])
		ratio := 0.0
		if total > 0 {
			ratio = float64(read) / float64(total) * 100
		}
		points = append(points, map[string]interface{}{
			"timestamp":      toInt64(r["bucket"]),
			"total_tokens":   total,
			"cache_read":     read,
			"cache_creation": toInt64(r["cache_creation"]),
			"quota":          toInt64(r["quota"]),
			"requests":       toInt64(r["requests"]),
			"cache_read_ratio": ratio,
		})
	}

	return map[string]interface{}{
		"supported": true,
		"days":      days,
		"points":    points,
	}, nil
}
