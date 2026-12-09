package service

import (
	"strings"
	"time"

	"github.com/new-api-tools/backend/internal/compat"
	"github.com/new-api-tools/backend/internal/config"
	"github.com/new-api-tools/backend/internal/database"
)

// ToolVersion 是本工具的版本号（新增 rc.5x 兼容层后从 0.1.0 升到 0.2.0）。
const ToolVersion = "0.2.0"

// Capability 描述一项依赖上游 new-api 结构的能力。
type Capability struct {
	Key      string   `json:"key"`
	Name     string   `json:"name"`
	Module   string   `json:"module"`
	Level    string   `json:"level"` // full | partial | missing
	Supported bool    `json:"supported"`
	Requires []string `json:"requires"`
	Missing  []string `json:"missing"`
	Note     string   `json:"note,omitempty"`
}

// QuotaColumnCheck 是 64 位额度列检查结果。
type QuotaColumnCheck struct {
	Column   string `json:"column"`
	DataType string `json:"data_type"`
	Bits     int    `json:"bits"`
	OK       bool   `json:"ok"`
}

// CompatStatus 是版本与结构兼容总览。
type CompatStatus struct {
	ToolVersion    string               `json:"tool_version"`
	Upstream       *compat.Upstream     `json:"upstream"`
	Engine         string               `json:"engine"`
	TableCount     int                  `json:"table_count"`
	SchemaError    string               `json:"schema_error,omitempty"`
	SchemaDetected int64                `json:"schema_detected_at"`
	Quota64        []QuotaColumnCheck   `json:"quota_64bit"`
	Quota64OK      bool                 `json:"quota_64bit_ok"`
	Capabilities   []Capability         `json:"capabilities"`
	Summary        map[string]int       `json:"summary"`
	Recommendations []string            `json:"recommendations"`
	GeneratedAt    int64                `json:"generated_at"`
}

// CompatService 汇总上游版本、数据库结构能力矩阵与升级建议。
type CompatService struct {
	db     *database.Manager
	schema *compat.Schema
}

// NewCompatService 创建兼容状态服务。
func NewCompatService() *CompatService {
	return &CompatService{db: database.Get(), schema: compat.Detect(database.Get())}
}

// newCompatServiceWith 用于测试注入固定结构快照。
func newCompatServiceWith(db *database.Manager, schema *compat.Schema) *CompatService {
	return &CompatService{db: db, schema: schema}
}

// Get 返回完整兼容状态。
func (s *CompatService) Get(refresh bool) *CompatStatus {
	if refresh {
		compat.Invalidate()
		compat.InvalidateUpstream()
		s.schema = compat.Detect(s.db)
	}

	out := &CompatStatus{
		ToolVersion:    ToolVersion,
		Engine:         s.schema.Engine,
		TableCount:     len(s.schema.Tables),
		SchemaError:    s.schema.Error,
		SchemaDetected: s.schema.DetectedAt.Unix(),
		Summary:        map[string]int{},
		GeneratedAt:    time.Now().Unix(),
	}
	baseURL := ""
	if cfg := config.TryGet(); cfg != nil {
		baseURL = cfg.NewAPIBaseURL
	}
	out.Upstream = compat.ProbeUpstream(baseURL, 5*time.Second)

	out.Capabilities = s.capabilities()
	out.Quota64 = s.checkQuota64()
	out.Quota64OK = true
	for _, q := range out.Quota64 {
		if !q.OK {
			out.Quota64OK = false
		}
	}

	for _, c := range out.Capabilities {
		out.Summary[c.Level]++
	}
	out.Recommendations = s.recommendations(out)
	return out
}

func (s *CompatService) capabilities() []Capability {
	type spec struct {
		key, name, module, note string
		tables                  []string
		columns                 [][2]string
	}
	specs := []spec{
		{
			key: "subscription", name: "订阅中心（套餐 / 用户订阅 / 订单）", module: "subscriptions",
			note:   "缺少表时订阅页面会显示「不支持」，其余模块不受影响",
			tables: []string{"subscription_plans", "user_subscriptions", "subscription_orders"},
		},
		{
			key: "subscription_ext", name: "订阅扩展列（余额支付 / 额度溢出 / 降级分组）", module: "subscriptions",
			columns: [][2]string{
				{"subscription_plans", "allow_balance_pay"},
				{"subscription_plans", "allow_wallet_overflow"},
				{"user_subscriptions", "allow_wallet_overflow"},
			},
		},
		{
			key: "cache_metrics", name: "缓存成本洞察（cache_read_tokens）", module: "cache-insights",
			note:    "需要 new-api 开启 DATA_EXPORT 才会写入 quota_data",
			tables:  []string{"quota_data"},
			columns: [][2]string{{"quota_data", "cache_read_tokens"}, {"quota_data", "cache_creation_tokens"}},
		},
		{
			key: "quota_dimensions", name: "用量多维下钻（渠道 / 令牌 / 节点 / 分组）", module: "cache-insights",
			columns: [][2]string{
				{"quota_data", "channel_id"},
				{"quota_data", "token_id"},
				{"quota_data", "node_name"},
				{"quota_data", "use_group"},
			},
		},
		{
			key: "request_trace", name: "请求追踪（request_id）", module: "request-trace",
			columns: [][2]string{{"logs", "request_id"}},
		},
		{
			key: "upstream_trace", name: "上游请求 ID（upstream_request_id）", module: "request-trace",
			columns: [][2]string{{"logs", "upstream_request_id"}},
		},
		{
			key: "audit_logs", name: "操作审计日志", module: "system",
			tables: []string{"audit_logs"},
		},
		{
			key: "user_sessions", name: "登录会话表（多端会话 / 强制下线）", module: "system",
			tables: []string{"user_sessions"},
		},
		{
			key: "system_tasks", name: "系统任务与节点心跳", module: "system",
			tables: []string{"system_tasks", "system_instances"},
		},
		{
			key: "perf_metrics", name: "性能指标表", module: "system",
			tables: []string{"perf_metrics"},
		},
		{
			key: "task_plugins", name: "任务插件", module: "system",
			tables: []string{"task_plugins"},
		},
		{
			key: "token_quota_query", name: "令牌额度查询开关（allow_user_quota_query）", module: "tokens",
			columns: [][2]string{{"tokens", "allow_user_quota_query"}},
		},
		{
			key: "token_auto_groups", name: "令牌自动分组（auto_groups）", module: "tokens",
			columns: [][2]string{{"tokens", "auto_groups"}},
		},
		{
			key: "payment_provider", name: "支付渠道标识（payment_provider）", module: "topups",
			columns: [][2]string{{"top_ups", "payment_provider"}},
		},
		{
			key: "channel_settings", name: "渠道 JSON 设置（settings / channel_info）", module: "channels",
			columns: [][2]string{{"channels", "settings"}, {"channels", "channel_info"}},
		},
		{
			key: "vendor", name: "模型供应商（vendors）", module: "model-status",
			tables:  []string{"vendors"},
			columns: [][2]string{{"models", "vendor_id"}},
		},
		{
			key: "checkin", name: "签到记录", module: "checkins",
			tables:  []string{"checkins"},
			columns: [][2]string{{"checkins", "checkin_date"}},
		},
		{
			key: "passkey", name: "Passkey 凭证（aaguid）", module: "system",
			tables:  []string{"passkey_credentials"},
			columns: [][2]string{{"passkey_credentials", "aaguid"}},
		},
		{
			key: "user_access_token", name: "面板访问令牌表（user_access_tokens）", module: "users",
			tables: []string{"user_access_tokens"},
			note:   "new-api v1.0.0 起取代 users.access_token 单列",
		},
	}

	out := make([]Capability, 0, len(specs))
	for _, sp := range specs {
		c := Capability{
			Key:      sp.key,
			Name:     sp.name,
			Module:   sp.module,
			Note:     sp.note,
			Requires: []string{},
			Missing:  []string{},
		}
		for _, t := range sp.tables {
			c.Requires = append(c.Requires, "table:"+t)
			if !s.schema.HasTable(t) {
				c.Missing = append(c.Missing, "table:"+t)
			}
		}
		for _, col := range sp.columns {
			ref := "column:" + col[0] + "." + col[1]
			c.Requires = append(c.Requires, ref)
			if !s.schema.HasColumn(col[0], col[1]) {
				c.Missing = append(c.Missing, ref)
			}
		}
		switch {
		case len(c.Missing) == 0:
			c.Level = "full"
			c.Supported = true
		case len(c.Missing) < len(c.Requires):
			c.Level = "partial"
			c.Supported = true
		default:
			c.Level = "missing"
			c.Supported = false
		}
		out = append(out, c)
	}
	return out
}

func (s *CompatService) checkQuota64() []QuotaColumnCheck {
	columns := []string{"quota", "used_quota", "aff_quota", "aff_history"}
	out := make([]QuotaColumnCheck, 0, len(columns))
	for _, col := range columns {
		dataType := strings.ToLower(s.schema.ColumnType("users", col))
		check := QuotaColumnCheck{Column: col, DataType: dataType}
		switch {
		case dataType == "":
			// 列不存在或无法探测，不判定为失败
			check.OK = true
			check.Bits = 0
		case strings.Contains(dataType, "bigint") || dataType == "int8" || strings.Contains(dataType, "numeric") || strings.Contains(dataType, "decimal"):
			check.OK = true
			check.Bits = 64
		case dataType == "integer" || dataType == "int" || dataType == "int4" || dataType == "mediumint" || dataType == "smallint":
			check.OK = false
			check.Bits = 32
		default:
			check.OK = true
		}
		out = append(out, check)
	}
	return out
}

func (s *CompatService) recommendations(st *CompatStatus) []string {
	recs := []string{}

	if st.Upstream != nil && st.Upstream.Configured && !st.Upstream.Reachable {
		recs = append(recs, "无法访问 NEWAPI_BASEURL 的 /api/status：请确认 new-api 地址与反向代理，否则版本探测与模型状态页会失效。")
	}
	if !st.Quota64OK {
		bad := []string{}
		for _, q := range st.Quota64 {
			if !q.OK {
				bad = append(bad, "users."+q.Column+" ("+q.DataType+")")
			}
		}
		recs = append(recs, "检测到 32 位额度列："+strings.Join(bad, ", ")+
			"。new-api v1.0.0 要求 bigint，否则启动会被 ensureUserQuotaColumns 拒绝；请按官方文档迁移列类型。")
	}
	for _, c := range st.Capabilities {
		if c.Level == "missing" {
			recs = append(recs, "能力缺失："+c.Name+"（缺 "+strings.Join(c.Missing, ", ")+"），对应字段或页面会降级，其余模块不受影响。")
		}
	}
	if st.SchemaError != "" && st.Engine != "clickhouse" {
		recs = append(recs, "结构探测失败："+st.SchemaError+"。请确认数据库账号有 information_schema 读权限。")
	}
	if len(recs) == 0 {
		recs = append(recs, "结构完整：当前库已具备 new-api v1.0.0-rc.5x 的全部已知表与列。")
	}
	return recs
}
