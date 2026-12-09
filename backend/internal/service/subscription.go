package service

import (
	"fmt"
	"strings"
	"time"

	"github.com/new-api-tools/backend/internal/cache"
	"github.com/new-api-tools/backend/internal/compat"
	"github.com/new-api-tools/backend/internal/database"
)

// SubscriptionService 提供 new-api 订阅体系（subscription_plans /
// user_subscriptions / subscription_orders）的只读运营分析。
//
// 这些表在 new-api v1.0.0 系列里持续扩展（allow_balance_pay、
// allow_wallet_overflow、downgrade_group、payment_provider 等列）。
// 所有查询都先做结构探测：缺表/缺列时返回 Supported=false，而不是报错。
type SubscriptionService struct {
	db     *database.Manager
	schema *compat.Schema
}

// NewSubscriptionService 创建订阅分析服务。
func NewSubscriptionService() *SubscriptionService {
	return &SubscriptionService{db: database.Get(), schema: compat.Detect(database.Get())}
}

// newSubscriptionServiceWith 用于测试注入固定结构快照。
func newSubscriptionServiceWith(db *database.Manager, schema *compat.Schema) *SubscriptionService {
	return &SubscriptionService{db: db, schema: schema}
}

// SubscriptionOverview 是订阅运营总览。
type SubscriptionOverview struct {
	Supported          bool               `json:"supported"`
	Reason             string             `json:"reason,omitempty"`
	PlansTotal         int64              `json:"plans_total"`
	PlansEnabled       int64              `json:"plans_enabled"`
	SubscriptionsTotal int64              `json:"subscriptions_total"`
	SubscriptionsActive int64             `json:"subscriptions_active"`
	ActiveUsers        int64              `json:"active_users"`
	MRR                float64            `json:"mrr"`
	ARR                float64            `json:"arr"`
	MRRByCurrency      map[string]float64 `json:"mrr_by_currency"`
	QuotaTotal         int64              `json:"quota_total"`
	QuotaUsed          int64              `json:"quota_used"`
	QuotaUtilization   float64            `json:"quota_utilization"`
	OrdersTotal        int64              `json:"orders_total"`
	OrdersSuccess      int64              `json:"orders_success"`
	OrdersPending      int64              `json:"orders_pending"`
	RevenueTotal       float64            `json:"revenue_total"`
	Revenue30d         float64            `json:"revenue_30d"`
	OrdersByStatus     map[string]int64   `json:"orders_by_status"`
	SubsByStatus       map[string]int64   `json:"subs_by_status"`
	ByProvider         []NameValue        `json:"by_provider"`
	ByPaymentMethod    []NameValue        `json:"by_payment_method"`
	Currency           string             `json:"currency"`
	GeneratedAt        int64              `json:"generated_at"`
}

// NameValue 是通用「名称 + 数值」结构。
type NameValue struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
	Count int64   `json:"count,omitempty"`
}

// SubscriptionPlanRow 是套餐行。
type SubscriptionPlanRow struct {
	ID                    int64   `json:"id"`
	Title                 string  `json:"title"`
	Subtitle              string  `json:"subtitle"`
	PriceAmount           float64 `json:"price_amount"`
	Currency              string  `json:"currency"`
	DurationUnit          string  `json:"duration_unit"`
	DurationValue         int64   `json:"duration_value"`
	CustomSeconds         int64   `json:"custom_seconds"`
	TotalAmount           int64   `json:"total_amount"`
	QuotaResetPeriod      string  `json:"quota_reset_period"`
	QuotaResetCustomSec   int64   `json:"quota_reset_custom_seconds"`
	Enabled               bool    `json:"enabled"`
	SortOrder             int64   `json:"sort_order"`
	AllowBalancePay       bool    `json:"allow_balance_pay"`
	AllowWalletOverflow   bool    `json:"allow_wallet_overflow"`
	MaxPurchasePerUser    int64   `json:"max_purchase_per_user"`
	UpgradeGroup          string  `json:"upgrade_group"`
	DowngradeGroup        string  `json:"downgrade_group"`
	StripePriceID         string  `json:"stripe_price_id"`
	CreemProductID        string  `json:"creem_product_id"`
	WaffoPancakeProductID string  `json:"waffo_pancake_product_id"`
	ActiveSubscriptions   int64   `json:"active_subscriptions"`
	MonthlyValue          float64 `json:"monthly_value"`
	CreatedAt             int64   `json:"created_at"`
	UpdatedAt             int64   `json:"updated_at"`
}

// SubscriptionRow 是用户订阅行。
type SubscriptionRow struct {
	ID                int64   `json:"id"`
	UserID            int64   `json:"user_id"`
	Username          string  `json:"username"`
	Email             string  `json:"email"`
	UserGroup         string  `json:"user_group"`
	PlanID            int64   `json:"plan_id"`
	PlanTitle         string  `json:"plan_title"`
	AmountTotal       int64   `json:"amount_total"`
	AmountUsed        int64   `json:"amount_used"`
	UsagePercent      float64 `json:"usage_percent"`
	StartTime         int64   `json:"start_time"`
	EndTime           int64   `json:"end_time"`
	Status            string  `json:"status"`
	Source            string  `json:"source"`
	LastResetTime     int64   `json:"last_reset_time"`
	NextResetTime     int64   `json:"next_reset_time"`
	UpgradeGroup      string  `json:"upgrade_group"`
	PrevUserGroup     string  `json:"prev_user_group"`
	DowngradeGroup    string  `json:"downgrade_group"`
	AllowWalletOverflow bool  `json:"allow_wallet_overflow"`
	CreatedAt         int64   `json:"created_at"`
	UpdatedAt         int64   `json:"updated_at"`
	DaysRemaining     int64   `json:"days_remaining"`
}

// SubscriptionOrderRow 是订阅订单行。
type SubscriptionOrderRow struct {
	ID              int64   `json:"id"`
	UserID          int64   `json:"user_id"`
	Username        string  `json:"username"`
	PlanID          int64   `json:"plan_id"`
	PlanTitle       string  `json:"plan_title"`
	Money           float64 `json:"money"`
	TradeNo         string  `json:"trade_no"`
	PaymentMethod   string  `json:"payment_method"`
	PaymentProvider string  `json:"payment_provider"`
	Status          string  `json:"status"`
	CreateTime      int64   `json:"create_time"`
	CompleteTime    int64   `json:"complete_time"`
}

// SubscriptionListParams 是订阅/订单列表的筛选条件。
type SubscriptionListParams struct {
	Page      int
	PageSize  int
	Status    string
	PlanID    int64
	UserID    int64
	Keyword   string
	StartTime int64
	EndTime   int64
}

const subscriptionTablesHint = "需要 new-api v1.0.0+ 的订阅表（subscription_plans / user_subscriptions / subscription_orders）"

// GetOverview 汇总订阅规模、MRR/ARR 与订单收入。
func (s *SubscriptionService) GetOverview(noCache bool) (*SubscriptionOverview, error) {
	out := &SubscriptionOverview{
		MRRByCurrency:  map[string]float64{},
		OrdersByStatus: map[string]int64{},
		SubsByStatus:   map[string]int64{},
		GeneratedAt:    time.Now().Unix(),
	}

	if !s.schema.HasTable("subscription_plans") || !s.schema.HasTable("user_subscriptions") {
		out.Supported = false
		out.Reason = "当前数据库缺少订阅表，" + subscriptionTablesHint
		return out, nil
	}

	const cacheKey = "subscription:overview"
	cm := cache.Get()
	if !noCache {
		var cached SubscriptionOverview
		if found, _ := cm.GetJSON(cacheKey, &cached); found {
			return &cached, nil
		}
	}

	out.Supported = true

	// 套餐规模
	if row, err := s.db.QueryOne(s.db.RebindQuery(`
		SELECT COUNT(*) AS total,
		       SUM(CASE WHEN enabled THEN 1 ELSE 0 END) AS enabled
		FROM subscription_plans`)); err == nil && row != nil {
		out.PlansTotal = toInt64(row["total"])
		out.PlansEnabled = toInt64(row["enabled"])
	}

	// 订阅状态分布
	if rows, err := s.db.Query(`
		SELECT COALESCE(status, '') AS status, COUNT(*) AS cnt
		FROM user_subscriptions
		GROUP BY COALESCE(status, '')`); err == nil {
		for _, r := range rows {
			status := strings.ToLower(toString(r["status"]))
			cnt := toInt64(r["cnt"])
			out.SubsByStatus[status] = cnt
			out.SubscriptionsTotal += cnt
			if status == "active" {
				out.SubscriptionsActive += cnt
			}
		}
	}

	// 活跃订阅额度使用
	if row, err := s.db.QueryOne(s.db.RebindQuery(`
		SELECT COALESCE(SUM(amount_total), 0) AS total,
		       COALESCE(SUM(amount_used), 0) AS used,
		       COUNT(DISTINCT user_id) AS users
		FROM user_subscriptions
		WHERE status = ?`), "active"); err == nil && row != nil {
		out.QuotaTotal = toInt64(row["total"])
		out.QuotaUsed = toInt64(row["used"])
		out.ActiveUsers = toInt64(row["users"])
		if out.QuotaTotal > 0 {
			out.QuotaUtilization = float64(out.QuotaUsed) / float64(out.QuotaTotal) * 100
		}
	}

	// MRR：按活跃订阅的套餐价格折算成月
	mrrRows, err := s.db.Query(s.db.RebindQuery(`
		SELECT p.price_amount, p.currency, p.duration_unit, p.duration_value,
		       p.custom_seconds, COUNT(s.id) AS cnt
		FROM user_subscriptions s
		INNER JOIN subscription_plans p ON p.id = s.plan_id
		WHERE s.status = ?
		GROUP BY p.price_amount, p.currency, p.duration_unit, p.duration_value,
		         p.custom_seconds`), "active")
	if err == nil {
		for _, r := range mrrRows {
			price := toFloat64(r["price_amount"])
			currency := strings.ToUpper(toString(r["currency"]))
			if currency == "" {
				currency = "USD"
			}
			monthly := monthlyAmount(price, toString(r["duration_unit"]), toInt64(r["duration_value"]), toInt64(r["custom_seconds"]))
			out.MRRByCurrency[currency] += monthly * float64(toInt64(r["cnt"]))
		}
	}
	for cur, v := range out.MRRByCurrency {
		out.MRR += v
		if out.Currency == "" || v > out.MRRByCurrency[out.Currency] {
			out.Currency = cur
		}
	}
	out.ARR = out.MRR * 12
	if out.Currency == "" {
		out.Currency = "USD"
	}

	// 订单与收入
	if s.schema.HasTable("subscription_orders") {
		if rows, err := s.db.Query(`
			SELECT COALESCE(status, '') AS status,
			       COUNT(*) AS cnt,
			       COALESCE(SUM(money), 0) AS money
			FROM subscription_orders
			GROUP BY COALESCE(status, '')`); err == nil {
			for _, r := range rows {
				status := strings.ToLower(toString(r["status"]))
				cnt := toInt64(r["cnt"])
				out.OrdersTotal += cnt
				out.OrdersByStatus[status] = cnt
				if status == "success" {
					out.OrdersSuccess += cnt
					out.RevenueTotal += toFloat64(r["money"])
				}
				if status == "pending" {
					out.OrdersPending += cnt
				}
			}
		}

		since := time.Now().AddDate(0, 0, -30).Unix()
		if row, err := s.db.QueryOne(s.db.RebindQuery(`
			SELECT COALESCE(SUM(money), 0) AS money, COUNT(*) AS cnt
			FROM subscription_orders
			WHERE status = ? AND create_time >= ?`), "success", since); err == nil && row != nil {
			out.Revenue30d = toFloat64(row["money"])
		}

		// 支付渠道分布（payment_provider 是 v1.0.0 新增列，缺失时降级到 payment_method）
		providerCol := "payment_provider"
		if !s.schema.HasColumn("subscription_orders", "payment_provider") {
			providerCol = "''"
		}
		if rows, err := s.db.Query(fmt.Sprintf(`
			SELECT COALESCE(%s, '') AS provider,
			       COALESCE(payment_method, '') AS method,
			       COUNT(*) AS cnt,
			       COALESCE(SUM(CASE WHEN status = 'success' THEN money ELSE 0 END), 0) AS money
			FROM subscription_orders
			GROUP BY COALESCE(%s, ''), COALESCE(payment_method, '')`, providerCol, providerCol)); err == nil {
			aggProvider := map[string]*NameValue{}
			aggMethod := map[string]*NameValue{}
			for _, r := range rows {
				provider := toString(r["provider"])
				if provider == "" {
					provider = "unknown"
				}
				method := toString(r["method"])
				if method == "" {
					method = "unknown"
				}
				money := toFloat64(r["money"])
				cnt := toInt64(r["cnt"])
				if aggProvider[provider] == nil {
					aggProvider[provider] = &NameValue{Name: provider}
				}
				aggProvider[provider].Value += money
				aggProvider[provider].Count += cnt
				if aggMethod[method] == nil {
					aggMethod[method] = &NameValue{Name: method}
				}
				aggMethod[method].Value += money
				aggMethod[method].Count += cnt
			}
			out.ByProvider = sortNameValues(aggProvider)
			out.ByPaymentMethod = sortNameValues(aggMethod)
		}
	} else {
		out.Reason = "缺少 subscription_orders 表，订单收入统计已跳过"
	}

	_ = cm.Set(cacheKey, out, 60*time.Second)
	return out, nil
}

// ListPlans 返回套餐列表，附带活跃订阅数与月折算价值。
func (s *SubscriptionService) ListPlans() (map[string]interface{}, error) {
	if !s.schema.HasTable("subscription_plans") {
		return map[string]interface{}{"supported": false, "reason": "缺少 subscription_plans 表，" + subscriptionTablesHint, "items": []SubscriptionPlanRow{}}, nil
	}

	// 新列按存在性拼接，兼容 rc.4x/rc.5x 与更早的 v0.9 库
	allowBalance := exprOr(s.schema.HasColumn("subscription_plans", "allow_balance_pay"), "allow_balance_pay", "NULL")
	allowOverflow := exprOr(s.schema.HasColumn("subscription_plans", "allow_wallet_overflow"), "allow_wallet_overflow", "NULL")
	downgrade := exprOr(s.schema.HasColumn("subscription_plans", "downgrade_group"), "downgrade_group", "''")
	waffo := exprOr(s.schema.HasColumn("subscription_plans", "waffo_pancake_product_id"), "waffo_pancake_product_id", "''")

	query := fmt.Sprintf(`
		SELECT id, title, subtitle, price_amount, currency, duration_unit, duration_value,
		       custom_seconds, total_amount, quota_reset_period, quota_reset_custom_seconds,
		       enabled, sort_order, %s AS allow_balance_pay, %s AS allow_wallet_overflow,
		       max_purchase_per_user, upgrade_group, %s AS downgrade_group,
		       stripe_price_id, creem_product_id, %s AS waffo_pancake_product_id,
		       created_at, updated_at
		FROM subscription_plans
		ORDER BY sort_order ASC, id ASC`, allowBalance, allowOverflow, downgrade, waffo)

	rows, err := s.db.Query(query)
	if err != nil {
		return nil, err
	}

	counts := map[int64]int64{}
	if s.schema.HasTable("user_subscriptions") {
		if cr, err := s.db.Query(`
			SELECT plan_id, COUNT(*) AS cnt
			FROM user_subscriptions
			WHERE status = 'active'
			GROUP BY plan_id`); err == nil {
			for _, r := range cr {
				counts[toInt64(r["plan_id"])] = toInt64(r["cnt"])
			}
		}
	}

	items := make([]SubscriptionPlanRow, 0, len(rows))
	for _, r := range rows {
		p := SubscriptionPlanRow{
			ID:                    toInt64(r["id"]),
			Title:                 toString(r["title"]),
			Subtitle:              toString(r["subtitle"]),
			PriceAmount:           toFloat64(r["price_amount"]),
			Currency:              strings.ToUpper(toString(r["currency"])),
			DurationUnit:          toString(r["duration_unit"]),
			DurationValue:         toInt64(r["duration_value"]),
			CustomSeconds:         toInt64(r["custom_seconds"]),
			TotalAmount:           toInt64(r["total_amount"]),
			QuotaResetPeriod:      toString(r["quota_reset_period"]),
			QuotaResetCustomSec:   toInt64(r["quota_reset_custom_seconds"]),
			Enabled:               toBool(r["enabled"]),
			SortOrder:             toInt64(r["sort_order"]),
			AllowBalancePay:       toBoolDefault(r["allow_balance_pay"], true),
			AllowWalletOverflow:   toBoolDefault(r["allow_wallet_overflow"], true),
			MaxPurchasePerUser:    toInt64(r["max_purchase_per_user"]),
			UpgradeGroup:          toString(r["upgrade_group"]),
			DowngradeGroup:        toString(r["downgrade_group"]),
			StripePriceID:         toString(r["stripe_price_id"]),
			CreemProductID:        toString(r["creem_product_id"]),
			WaffoPancakeProductID: toString(r["waffo_pancake_product_id"]),
			ActiveSubscriptions:   counts[toInt64(r["id"])],
			CreatedAt:             toInt64(r["created_at"]),
			UpdatedAt:             toInt64(r["updated_at"]),
		}
		if p.Currency == "" {
			p.Currency = "USD"
		}
		p.MonthlyValue = monthlyAmount(p.PriceAmount, p.DurationUnit, p.DurationValue, p.CustomSeconds)
		items = append(items, p)
	}

	return map[string]interface{}{
		"supported": true,
		"items":     items,
		"total":     len(items),
	}, nil
}

// ListSubscriptions 分页返回用户订阅。
func (s *SubscriptionService) ListSubscriptions(p SubscriptionListParams) (map[string]interface{}, error) {
	if !s.schema.HasTable("user_subscriptions") {
		return map[string]interface{}{"supported": false, "reason": "缺少 user_subscriptions 表，" + subscriptionTablesHint, "items": []SubscriptionRow{}, "total": 0}, nil
	}
	p = normalizePage(p)

	joinPlan := s.schema.HasTable("subscription_plans")
	planTitle := "''"
	if joinPlan {
		planTitle = "COALESCE(p.title, '')"
	}

	where := []string{"1=1"}
	args := []interface{}{}
	add := func(cond string, val interface{}) {
		where = append(where, cond)
		args = append(args, val)
	}

	if p.Status != "" && p.Status != "all" {
		add("s.status = ?", p.Status)
	}
	if p.PlanID > 0 {
		add("s.plan_id = ?", p.PlanID)
	}
	if p.UserID > 0 {
		add("s.user_id = ?", p.UserID)
	}
	if p.StartTime > 0 {
		add("s.created_at >= ?", p.StartTime)
	}
	if p.EndTime > 0 {
		add("s.created_at <= ?", p.EndTime)
	}
	if kw := strings.TrimSpace(p.Keyword); kw != "" {
		like := "%" + kw + "%"
		where = append(where, "(u.username LIKE ? OR u.email LIKE ?)")
		args = append(args, like, like)
	}
	whereSQL := strings.Join(where, " AND ")

	joinUser := "LEFT JOIN users u ON u.id = s.user_id"
	joinPlanSQL := ""
	if joinPlan {
		joinPlanSQL = "LEFT JOIN subscription_plans p ON p.id = s.plan_id"
	}

	countQuery := fmt.Sprintf("SELECT COUNT(*) AS cnt FROM user_subscriptions s %s %s WHERE %s", joinUser, joinPlanSQL, whereSQL)
	countRow, err := s.db.QueryOne(s.db.RebindQuery(countQuery), args...)
	if err != nil {
		return nil, err
	}
	total := int64(0)
	if countRow != nil {
		total = toInt64(countRow["cnt"])
	}

	listQuery := fmt.Sprintf(`
		SELECT s.id, s.user_id, COALESCE(u.username, '') AS username, COALESCE(u.email, '') AS email,
		       COALESCE(u.%s, '') AS user_group,
		       s.plan_id, %s AS plan_title,
		       s.amount_total, s.amount_used, s.start_time, s.end_time, COALESCE(s.status, '') AS status,
		       COALESCE(s.source, '') AS source, s.last_reset_time, s.next_reset_time,
		       COALESCE(s.upgrade_group, '') AS upgrade_group, COALESCE(s.prev_user_group, '') AS prev_user_group,
		       s.created_at, s.updated_at
		FROM user_subscriptions s %s %s
		WHERE %s
		ORDER BY s.id DESC
		LIMIT ? OFFSET ?`,
		s.db.QuoteIdentifier("group"), planTitle, joinUser, joinPlanSQL, whereSQL)

	listArgs := append(append([]interface{}{}, args...), p.PageSize, (p.Page-1)*p.PageSize)
	rows, err := s.db.Query(s.db.RebindQuery(listQuery), listArgs...)
	if err != nil {
		return nil, err
	}

	// 新列单独探测，缺失时给默认值
	hasDowngrade := s.schema.HasColumn("user_subscriptions", "downgrade_group")
	hasOverflow := s.schema.HasColumn("user_subscriptions", "allow_wallet_overflow")
	if (hasDowngrade || hasOverflow) && len(rows) > 0 {
		extra := map[int64][2]interface{}{}
		extraRows, err := s.db.Query(s.db.RebindQuery(fmt.Sprintf(
			"SELECT id, %s AS downgrade_group, %s AS allow_wallet_overflow FROM user_subscriptions WHERE id IN (%s)",
			exprOr(hasDowngrade, "downgrade_group", "''"),
			exprOr(hasOverflow, "allow_wallet_overflow", "NULL"),
			placeholders(len(rows)))), idsOf(rows, "id")...)
		if err == nil {
			for _, r := range extraRows {
				extra[toInt64(r["id"])] = [2]interface{}{r["downgrade_group"], r["allow_wallet_overflow"]}
			}
		}
		for i := range rows {
			if v, ok := extra[toInt64(rows[i]["id"])]; ok {
				rows[i]["downgrade_group"] = v[0]
				rows[i]["allow_wallet_overflow"] = v[1]
			}
		}
	}

	now := time.Now().Unix()
	items := make([]SubscriptionRow, 0, len(rows))
	for _, r := range rows {
		row := SubscriptionRow{
			ID:                  toInt64(r["id"]),
			UserID:              toInt64(r["user_id"]),
			Username:            toString(r["username"]),
			Email:               toString(r["email"]),
			UserGroup:           toString(r["user_group"]),
			PlanID:              toInt64(r["plan_id"]),
			PlanTitle:           toString(r["plan_title"]),
			AmountTotal:         toInt64(r["amount_total"]),
			AmountUsed:          toInt64(r["amount_used"]),
			StartTime:           toInt64(r["start_time"]),
			EndTime:             toInt64(r["end_time"]),
			Status:              strings.ToLower(toString(r["status"])),
			Source:              toString(r["source"]),
			LastResetTime:       toInt64(r["last_reset_time"]),
			NextResetTime:       toInt64(r["next_reset_time"]),
			UpgradeGroup:        toString(r["upgrade_group"]),
			PrevUserGroup:       toString(r["prev_user_group"]),
			DowngradeGroup:      toString(r["downgrade_group"]),
			AllowWalletOverflow: toBoolDefault(r["allow_wallet_overflow"], true),
			CreatedAt:           toInt64(r["created_at"]),
			UpdatedAt:           toInt64(r["updated_at"]),
		}
		if row.AmountTotal > 0 {
			row.UsagePercent = float64(row.AmountUsed) / float64(row.AmountTotal) * 100
		}
		if row.EndTime > now {
			row.DaysRemaining = (row.EndTime - now) / 86400
		}
		items = append(items, row)
	}

	return map[string]interface{}{
		"supported": true,
		"items":     items,
		"total":     total,
		"page":      p.Page,
		"page_size": p.PageSize,
	}, nil
}

// ListOrders 分页返回订阅订单。
func (s *SubscriptionService) ListOrders(p SubscriptionListParams) (map[string]interface{}, error) {
	if !s.schema.HasTable("subscription_orders") {
		return map[string]interface{}{"supported": false, "reason": "缺少 subscription_orders 表，" + subscriptionTablesHint, "items": []SubscriptionOrderRow{}, "total": 0}, nil
	}
	p = normalizePage(p)

	joinPlan := s.schema.HasTable("subscription_plans")
	planTitle := "''"
	joinPlanSQL := ""
	if joinPlan {
		planTitle = "COALESCE(p.title, '')"
		joinPlanSQL = "LEFT JOIN subscription_plans p ON p.id = o.plan_id"
	}

	where := []string{"1=1"}
	args := []interface{}{}
	if p.Status != "" && p.Status != "all" {
		where = append(where, "o.status = ?")
		args = append(args, p.Status)
	}
	if p.PlanID > 0 {
		where = append(where, "o.plan_id = ?")
		args = append(args, p.PlanID)
	}
	if p.UserID > 0 {
		where = append(where, "o.user_id = ?")
		args = append(args, p.UserID)
	}
	if p.StartTime > 0 {
		where = append(where, "o.create_time >= ?")
		args = append(args, p.StartTime)
	}
	if p.EndTime > 0 {
		where = append(where, "o.create_time <= ?")
		args = append(args, p.EndTime)
	}
	if kw := strings.TrimSpace(p.Keyword); kw != "" {
		like := "%" + kw + "%"
		where = append(where, "(u.username LIKE ? OR u.email LIKE ? OR o.trade_no LIKE ?)")
		args = append(args, like, like, like)
	}
	whereSQL := strings.Join(where, " AND ")
	joinUser := "LEFT JOIN users u ON u.id = o.user_id"

	countRow, err := s.db.QueryOne(s.db.RebindQuery(fmt.Sprintf(
		"SELECT COUNT(*) AS cnt FROM subscription_orders o %s %s WHERE %s", joinUser, joinPlanSQL, whereSQL)), args...)
	if err != nil {
		return nil, err
	}
	total := int64(0)
	if countRow != nil {
		total = toInt64(countRow["cnt"])
	}

	providerCol := exprOr(s.schema.HasColumn("subscription_orders", "payment_provider"), "o.payment_provider", "''")
	listQuery := fmt.Sprintf(`
		SELECT o.id, o.user_id, COALESCE(u.username, '') AS username, o.plan_id, %s AS plan_title,
		       o.money, COALESCE(o.trade_no, '') AS trade_no,
		       COALESCE(o.payment_method, '') AS payment_method, %s AS payment_provider,
		       COALESCE(o.status, '') AS status, o.create_time, o.complete_time
		FROM subscription_orders o %s %s
		WHERE %s
		ORDER BY o.id DESC
		LIMIT ? OFFSET ?`, planTitle, providerCol, joinUser, joinPlanSQL, whereSQL)

	listArgs := append(append([]interface{}{}, args...), p.PageSize, (p.Page-1)*p.PageSize)
	rows, err := s.db.Query(s.db.RebindQuery(listQuery), listArgs...)
	if err != nil {
		return nil, err
	}

	items := make([]SubscriptionOrderRow, 0, len(rows))
	for _, r := range rows {
		items = append(items, SubscriptionOrderRow{
			ID:              toInt64(r["id"]),
			UserID:          toInt64(r["user_id"]),
			Username:        toString(r["username"]),
			PlanID:          toInt64(r["plan_id"]),
			PlanTitle:       toString(r["plan_title"]),
			Money:           toFloat64(r["money"]),
			TradeNo:         toString(r["trade_no"]),
			PaymentMethod:   toString(r["payment_method"]),
			PaymentProvider: toString(r["payment_provider"]),
			Status:          strings.ToLower(toString(r["status"])),
			CreateTime:      toInt64(r["create_time"]),
			CompleteTime:    toInt64(r["complete_time"]),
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

// RevenueTrend 返回按天（或按月）的订阅收入与订单量。
func (s *SubscriptionService) RevenueTrend(days int, granularity string) (map[string]interface{}, error) {
	if !s.schema.HasTable("subscription_orders") {
		return map[string]interface{}{"supported": false, "reason": "缺少 subscription_orders 表，" + subscriptionTablesHint, "points": []map[string]interface{}{}}, nil
	}
	if days <= 0 || days > 365 {
		days = 30
	}
	bucket := int64(86400)
	if granularity == "month" {
		bucket = 86400 * 30
	}
	since := time.Now().AddDate(0, 0, -days).Unix()

	query := s.db.RebindQuery(fmt.Sprintf(`
		SELECT (create_time - (create_time %% %d)) AS bucket,
		       COUNT(*) AS orders,
		       COALESCE(SUM(CASE WHEN status = 'success' THEN money ELSE 0 END), 0) AS revenue,
		       SUM(CASE WHEN status = 'success' THEN 1 ELSE 0 END) AS paid
		FROM subscription_orders
		WHERE create_time >= ?
		GROUP BY (create_time - (create_time %% %d))
		ORDER BY bucket ASC`, bucket, bucket))

	rows, err := s.db.Query(query, since)
	if err != nil {
		return nil, err
	}

	points := make([]map[string]interface{}, 0, len(rows))
	for _, r := range rows {
		points = append(points, map[string]interface{}{
			"timestamp": toInt64(r["bucket"]),
			"orders":    toInt64(r["orders"]),
			"paid":      toInt64(r["paid"]),
			"revenue":   toFloat64(r["revenue"]),
		})
	}

	return map[string]interface{}{
		"supported":   true,
		"days":        days,
		"granularity": granularity,
		"points":      points,
	}, nil
}

// monthlyAmount 把套餐价格折算成「每 30 天」的等效月金额。
// 用固定 30 天而非平均月（30.4375 天），保证运营口径可解释、可手工复算。
func monthlyAmount(price float64, unit string, value, customSeconds int64) float64 {
	if price <= 0 {
		return 0
	}
	unit = strings.ToLower(strings.TrimSpace(unit))
	if value <= 0 {
		value = 1
	}
	perMonth := 30.0
	switch unit {
	case "year", "years", "y":
		return price / (float64(value) * 12)
	case "month", "months", "m":
		return price / float64(value)
	case "week", "weeks", "w":
		return price / (float64(value) * 7 / perMonth)
	case "day", "days", "d":
		return price / (float64(value) / perMonth)
	case "hour", "hours", "h":
		return price / (float64(value) / (perMonth * 24))
	case "minute", "minutes":
		return price / (float64(value) / (perMonth * 24 * 60))
	case "second", "seconds", "custom":
		secs := float64(customSeconds)
		if secs <= 0 {
			secs = float64(value)
		}
		if secs <= 0 {
			return price
		}
		return price / (secs / (perMonth * 86400))
	default:
		return price
	}
}

func normalizePage(p SubscriptionListParams) SubscriptionListParams {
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

func exprOr(ok bool, expr, fallback string) string {
	if ok {
		return expr
	}
	return fallback
}

func idsOf(rows []map[string]interface{}, key string) []interface{} {
	out := make([]interface{}, 0, len(rows))
	for _, r := range rows {
		out = append(out, toInt64(r[key]))
	}
	return out
}

func sortNameValues(m map[string]*NameValue) []NameValue {
	out := make([]NameValue, 0, len(m))
	for _, v := range m {
		out = append(out, *v)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Value > out[j-1].Value; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func toBool(v interface{}) bool {
	switch x := v.(type) {
	case bool:
		return x
	case int64:
		return x != 0
	case int:
		return x != 0
	case int32:
		return x != 0
	case []byte:
		return len(x) > 0 && string(x) != "0" && string(x) != "false"
	case string:
		return x == "1" || strings.EqualFold(x, "true")
	case nil:
		return false
	}
	return false
}

func toBoolDefault(v interface{}, def bool) bool {
	if v == nil {
		return def
	}
	return toBool(v)
}
