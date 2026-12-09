import { useState, useEffect, useCallback, useMemo } from 'react'
import { useAuth } from '../contexts/AuthContext'
import { useToast } from './Toast'
import {
  CreditCard, Loader2, RefreshCw, TrendingUp, Users, Coins, Wallet,
  Receipt, Package, AlertTriangle, ChevronLeft, ChevronRight, Search,
} from 'lucide-react'
import { Card, CardContent, CardHeader, CardTitle } from './ui/card'
import { Button } from './ui/button'
import { Badge } from './ui/badge'
import { Input } from './ui/input'
import { Select } from './ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from './ui/table'
import { StatCard } from './StatCard'
import { cn } from '../lib/utils'

interface Overview {
  supported: boolean
  reason?: string
  plans_total: number
  plans_enabled: number
  subscriptions_total: number
  subscriptions_active: number
  active_users: number
  mrr: number
  arr: number
  mrr_by_currency: Record<string, number>
  quota_total: number
  quota_used: number
  quota_utilization: number
  orders_total: number
  orders_success: number
  orders_pending: number
  revenue_total: number
  revenue_30d: number
  orders_by_status: Record<string, number>
  subs_by_status: Record<string, number>
  by_provider: { name: string; value: number; count: number }[]
  by_payment_method: { name: string; value: number; count: number }[]
  currency: string
}

interface Plan {
  id: number
  title: string
  subtitle: string
  price_amount: number
  currency: string
  duration_unit: string
  duration_value: number
  custom_seconds: number
  total_amount: number
  quota_reset_period: string
  enabled: boolean
  allow_balance_pay: boolean
  allow_wallet_overflow: boolean
  max_purchase_per_user: number
  upgrade_group: string
  downgrade_group: string
  active_subscriptions: number
  monthly_value: number
}

interface SubscriptionRow {
  id: number
  user_id: number
  username: string
  email: string
  user_group: string
  plan_id: number
  plan_title: string
  amount_total: number
  amount_used: number
  usage_percent: number
  start_time: number
  end_time: number
  status: string
  source: string
  next_reset_time: number
  upgrade_group: string
  downgrade_group: string
  allow_wallet_overflow: boolean
  days_remaining: number
}

interface RevenuePoint {
  timestamp: number
  orders: number
  paid: number
  revenue: number
}

interface OrderRow {
  id: number
  user_id: number
  username: string
  plan_id: number
  plan_title: string
  money: number
  trade_no: string
  payment_method: string
  payment_provider: string
  status: string
  create_time: number
  complete_time: number
}

type ViewTab = 'plans' | 'subscriptions' | 'orders'

const QUOTA_PER_UNIT = 500000

export function Subscriptions() {
  const { token } = useAuth()
  const { showToast } = useToast()
  const apiUrl = import.meta.env.VITE_API_URL || ''

  const [overview, setOverview] = useState<Overview | null>(null)
  const [plans, setPlans] = useState<Plan[]>([])
  const [subs, setSubs] = useState<SubscriptionRow[]>([])
  const [orders, setOrders] = useState<OrderRow[]>([])
  const [revenue, setRevenue] = useState<RevenuePoint[]>([])
  const [subsTotal, setSubsTotal] = useState(0)
  const [ordersTotal, setOrdersTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [view, setView] = useState<ViewTab>('plans')
  const [statusFilter, setStatusFilter] = useState('all')
  const [keyword, setKeyword] = useState('')
  const [page, setPage] = useState(1)
  const pageSize = 20

  const headers = useMemo(() => ({
    'Content-Type': 'application/json',
    'Authorization': `Bearer ${token}`,
  }), [token])

  const fetchOverview = useCallback(async () => {
    const res = await fetch(`${apiUrl}/api/subscriptions/overview`, { headers })
    const json = await res.json()
    if (json.success) setOverview(json.data)
    else throw new Error(json.error?.message || 'overview failed')
  }, [apiUrl, headers])

  const fetchRevenue = useCallback(async () => {
    const res = await fetch(`${apiUrl}/api/subscriptions/revenue-trend?days=30`, { headers })
    const json = await res.json()
    if (json.success) setRevenue(json.data?.points || [])
  }, [apiUrl, headers])

  const fetchPlans = useCallback(async () => {
    const res = await fetch(`${apiUrl}/api/subscriptions/plans`, { headers })
    const json = await res.json()
    if (json.success) setPlans(json.data?.items || [])
  }, [apiUrl, headers])

  const fetchList = useCallback(async () => {
    const query = new URLSearchParams({ page: String(page), page_size: String(pageSize) })
    if (statusFilter !== 'all') query.set('status', statusFilter)
    if (keyword.trim()) query.set('keyword', keyword.trim())

    if (view === 'orders') {
      const res = await fetch(`${apiUrl}/api/subscriptions/orders?${query.toString()}`, { headers })
      const json = await res.json()
      if (json.success) {
        setOrders(json.data?.items || [])
        setOrdersTotal(Number(json.data?.total || 0))
      }
    } else if (view === 'subscriptions') {
      const res = await fetch(`${apiUrl}/api/subscriptions/list?${query.toString()}`, { headers })
      const json = await res.json()
      if (json.success) {
        setSubs(json.data?.items || [])
        setSubsTotal(Number(json.data?.total || 0))
      }
    }
  }, [apiUrl, headers, page, statusFilter, keyword, view])

  const loadAll = useCallback(async () => {
    try {
      await Promise.all([fetchOverview(), fetchPlans(), fetchRevenue()])
      await fetchList()
    } catch (e) {
      showToast('error', e instanceof Error ? e.message : '获取订阅数据失败')
    } finally {
      setLoading(false)
      setRefreshing(false)
    }
  }, [fetchOverview, fetchPlans, fetchRevenue, fetchList, showToast])

  useEffect(() => { void loadAll() }, [loadAll])

  const refresh = () => {
    setRefreshing(true)
    void loadAll()
  }

  const total = view === 'orders' ? ordersTotal : subsTotal
  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  const fmtMoney = (v: number, currency = 'USD') =>
    `${currency === 'CNY' ? '¥' : '$'}${(Number(v) || 0).toFixed(2)}`

  const fmtQuota = (q: number) => `$${((Number(q) || 0) / QUOTA_PER_UNIT).toFixed(2)}`

  const fmtTs = (ts: number) => {
    if (!ts || ts <= 0) return '-'
    return new Date(ts * 1000).toLocaleString('zh-CN', {
      year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
    })
  }

  const statusBadge = (status: string) => {
    const map: Record<string, string> = {
      active: 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300',
      success: 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300',
      pending: 'bg-amber-50 text-amber-700 dark:bg-amber-950 dark:text-amber-300',
      expired: 'bg-gray-100 text-gray-600 dark:bg-gray-900 dark:text-gray-400',
      cancelled: 'bg-red-50 text-red-700 dark:bg-red-950 dark:text-red-300',
      failed: 'bg-red-50 text-red-700 dark:bg-red-950 dark:text-red-300',
    }
    return <span className={cn('px-2 py-0.5 rounded-full text-[11px] font-medium', map[status] || map.expired)}>{status || 'unknown'}</span>
  }

  if (loading) {
    return (
      <div className="flex items-center justify-center py-24">
        <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
      </div>
    )
  }

  if (overview && !overview.supported) {
    return (
      <Card className="glass-card">
        <CardContent className="py-16 flex flex-col items-center gap-3 text-center">
          <AlertTriangle className="h-10 w-10 text-amber-500" />
          <p className="font-medium">当前数据库不支持订阅模块</p>
          <p className="text-sm text-muted-foreground max-w-lg">{overview.reason}</p>
          <p className="text-xs text-muted-foreground">
            该模块读取 new-api v1.0.0 的 subscription_plans / user_subscriptions / subscription_orders 三张表，缺失时其余功能不受影响。
          </p>
        </CardContent>
      </Card>
    )
  }

  return (
    <div className="space-y-6">
      {/* 顶部操作栏 */}
      <div className="flex items-center justify-between gap-3 flex-wrap">
        <div>
          <h2 className="text-lg font-semibold flex items-center gap-2">
            <CreditCard className="h-5 w-5 text-primary" />
            订阅中心
          </h2>
          <p className="text-xs text-muted-foreground mt-1">
            读取 new-api v1.0.0 订阅体系：套餐、用户订阅、订单与 MRR 折算
          </p>
        </div>
        <Button variant="outline" size="sm" onClick={refresh} disabled={refreshing}>
          <RefreshCw className={cn('h-4 w-4 mr-1.5', refreshing && 'animate-spin')} />
          刷新
        </Button>
      </div>

      {/* 指标卡 */}
      <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-6 gap-3">
        <StatCard title="MRR" value={fmtMoney(overview?.mrr || 0, overview?.currency)} icon={TrendingUp} color="emerald" variant="compact" />
        <StatCard title="ARR" value={fmtMoney(overview?.arr || 0, overview?.currency)} icon={TrendingUp} color="teal" variant="compact" />
        <StatCard title="活跃订阅" value={overview?.subscriptions_active || 0} subValue={`共 ${overview?.subscriptions_total || 0}`} icon={Package} color="blue" variant="compact" />
        <StatCard title="订阅用户" value={overview?.active_users || 0} icon={Users} color="indigo" variant="compact" />
        <StatCard title="近 30 天收入" value={fmtMoney(overview?.revenue_30d || 0, overview?.currency)} subValue={`累计 ${fmtMoney(overview?.revenue_total || 0, overview?.currency)}`} icon={Wallet} color="amber" variant="compact" />
        <StatCard title="额度使用率" value={`${(overview?.quota_utilization || 0).toFixed(1)}%`} subValue={`${fmtQuota(overview?.quota_used || 0)} / ${fmtQuota(overview?.quota_total || 0)}`} icon={Coins} color="purple" variant="compact" />
      </div>

      {/* 支付渠道分布 */}
      {overview && (overview.by_provider?.length > 0 || overview.by_payment_method?.length > 0) && (
        <div className="grid md:grid-cols-2 gap-4">
          <Card className="glass-card">
            <CardHeader className="pb-2">
              <CardTitle className="text-sm font-medium text-muted-foreground">支付渠道（payment_provider）</CardTitle>
            </CardHeader>
            <CardContent className="space-y-2">
              {overview.by_provider.map(p => (
                <div key={p.name} className="flex items-center justify-between text-sm">
                  <span className="font-mono text-xs">{p.name}</span>
                  <span className="flex items-center gap-3">
                    <span className="text-muted-foreground text-xs">{p.count} 单</span>
                    <span className="font-medium">{fmtMoney(p.value, overview.currency)}</span>
                  </span>
                </div>
              ))}
            </CardContent>
          </Card>
          <Card className="glass-card">
            <CardHeader className="pb-2">
              <CardTitle className="text-sm font-medium text-muted-foreground">支付方式（payment_method）</CardTitle>
            </CardHeader>
            <CardContent className="space-y-2">
              {overview.by_payment_method.map(p => (
                <div key={p.name} className="flex items-center justify-between text-sm">
                  <span className="font-mono text-xs">{p.name}</span>
                  <span className="flex items-center gap-3">
                    <span className="text-muted-foreground text-xs">{p.count} 单</span>
                    <span className="font-medium">{fmtMoney(p.value, overview.currency)}</span>
                  </span>
                </div>
              ))}
            </CardContent>
          </Card>
        </div>
      )}

      {/* 近 30 天收入趋势 */}
      {revenue.length > 0 && (
        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-medium text-muted-foreground">近 30 天订阅收入（按天）</CardTitle>
          </CardHeader>
          <CardContent>
            <div className="flex items-end gap-1.5 h-32">
              {(() => {
                const maxRevenue = Math.max(...revenue.map(r => Number(r.revenue) || 0), 1)
                return revenue.map(r => {
                  const h = Math.max(2, (Number(r.revenue) / maxRevenue) * 100)
                  return (
                    <div key={r.timestamp} className="flex-1 h-full flex flex-col items-center justify-end gap-1 group relative">
                      <div className="w-full rounded-t bg-emerald-500/70" style={{ height: `${h}%` }} />
                      <span className="text-[9px] text-muted-foreground whitespace-nowrap">
                        {new Date(r.timestamp * 1000).toLocaleDateString('zh-CN', { month: '2-digit', day: '2-digit' })}
                      </span>
                      <div className="absolute bottom-full mb-2 hidden group-hover:block z-20 rounded-md border bg-popover px-2 py-1 text-[11px] shadow-lg whitespace-nowrap">
                        <div className="font-medium">{new Date(r.timestamp * 1000).toLocaleDateString('zh-CN')}</div>
                        <div>收入 {fmtMoney(r.revenue, overview?.currency)}</div>
                        <div>订单 {r.orders}（成功 {r.paid}）</div>
                      </div>
                    </div>
                  )
                })
              })()}
            </div>
          </CardContent>
        </Card>
      )}

      {/* 视图切换 */}
      <Card className="glass-card">
        <CardHeader className="pb-3">
          <div className="flex items-center justify-between gap-3 flex-wrap">
            <div className="flex items-center gap-1 rounded-lg bg-muted p-1">
              {([
                { id: 'plans', label: '套餐', icon: Package },
                { id: 'subscriptions', label: '用户订阅', icon: Users },
                { id: 'orders', label: '订单', icon: Receipt },
              ] as { id: ViewTab; label: string; icon: typeof Package }[]).map(t => (
                <button
                  key={t.id}
                  onClick={() => { setView(t.id); setPage(1) }}
                  className={cn(
                    'flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium transition-colors',
                    view === t.id ? 'bg-background shadow-sm text-foreground' : 'text-muted-foreground hover:text-foreground'
                  )}
                >
                  <t.icon className="h-3.5 w-3.5" />
                  {t.label}
                </button>
              ))}
            </div>

            {view !== 'plans' && (
              <div className="flex items-center gap-2">
                <div className="relative">
                  <Search className="absolute left-2 top-1/2 -translate-y-1/2 h-3.5 w-3.5 text-muted-foreground" />
                  <Input
                    value={keyword}
                    onChange={e => { setKeyword(e.target.value); setPage(1) }}
                    placeholder="用户名 / 邮箱 / 交易号"
                    className="pl-7 h-8 w-52 text-xs"
                  />
                </div>
                <Select value={statusFilter} onChange={e => { setStatusFilter(e.target.value); setPage(1) }} className="h-8 w-32 text-xs">
                  <option value="all">全部状态</option>
                  {view === 'orders' ? (
                    <>
                      <option value="success">success</option>
                      <option value="pending">pending</option>
                      <option value="failed">failed</option>
                      <option value="expired">expired</option>
                    </>
                  ) : (
                    <>
                      <option value="active">active</option>
                      <option value="expired">expired</option>
                      <option value="cancelled">cancelled</option>
                    </>
                  )}
                </Select>
              </div>
            )}
          </div>
        </CardHeader>

        <CardContent>
          {view === 'plans' && (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>套餐</TableHead>
                    <TableHead>价格</TableHead>
                    <TableHead>周期</TableHead>
                    <TableHead>额度</TableHead>
                    <TableHead>重置</TableHead>
                    <TableHead>分组</TableHead>
                    <TableHead>支付</TableHead>
                    <TableHead className="text-right">活跃订阅</TableHead>
                    <TableHead className="text-right">月价值</TableHead>
                    <TableHead>状态</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {plans.length === 0 && (
                    <TableRow><TableCell colSpan={10} className="text-center text-muted-foreground py-10">暂无套餐</TableCell></TableRow>
                  )}
                  {plans.map(p => (
                    <TableRow key={p.id}>
                      <TableCell>
                        <div className="font-medium">{p.title || `#${p.id}`}</div>
                        {p.subtitle && <div className="text-[11px] text-muted-foreground">{p.subtitle}</div>}
                      </TableCell>
                      <TableCell className="font-medium">{fmtMoney(p.price_amount, p.currency)}</TableCell>
                      <TableCell className="text-xs">
                        {p.duration_unit === 'custom'
                          ? `${Math.round(p.custom_seconds / 86400)} 天`
                          : `${p.duration_value} ${p.duration_unit}`}
                      </TableCell>
                      <TableCell className="text-xs">{p.total_amount > 0 ? fmtQuota(p.total_amount) : '不限'}</TableCell>
                      <TableCell className="text-xs">{p.quota_reset_period || 'never'}</TableCell>
                      <TableCell className="text-xs">
                        <div className="flex flex-col gap-0.5">
                          {p.upgrade_group && <span className="text-emerald-600">↑ {p.upgrade_group}</span>}
                          {p.downgrade_group && <span className="text-rose-600">↓ {p.downgrade_group}</span>}
                          {!p.upgrade_group && !p.downgrade_group && <span className="text-muted-foreground">-</span>}
                        </div>
                      </TableCell>
                      <TableCell className="text-[11px] space-y-0.5">
                        <div className={p.allow_balance_pay ? 'text-emerald-600' : 'text-muted-foreground'}>
                          余额支付 {p.allow_balance_pay ? '✓' : '✗'}
                        </div>
                        <div className={p.allow_wallet_overflow ? 'text-emerald-600' : 'text-muted-foreground'}>
                          额度溢出 {p.allow_wallet_overflow ? '✓' : '✗'}
                        </div>
                      </TableCell>
                      <TableCell className="text-right">{p.active_subscriptions}</TableCell>
                      <TableCell className="text-right text-xs">{fmtMoney(p.monthly_value, p.currency)}</TableCell>
                      <TableCell>
                        <Badge variant={p.enabled ? 'success' : 'secondary'} className="text-[11px]">
                          {p.enabled ? '启用' : '停用'}
                        </Badge>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}

          {view === 'subscriptions' && (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>用户</TableHead>
                    <TableHead>套餐</TableHead>
                    <TableHead>状态</TableHead>
                    <TableHead className="min-w-[140px]">额度使用</TableHead>
                    <TableHead>开始</TableHead>
                    <TableHead>到期</TableHead>
                    <TableHead className="text-right">剩余</TableHead>
                    <TableHead>来源</TableHead>
                    <TableHead>分组变更</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {subs.length === 0 && (
                    <TableRow><TableCell colSpan={9} className="text-center text-muted-foreground py-10">暂无订阅记录</TableCell></TableRow>
                  )}
                  {subs.map(s => (
                    <TableRow key={s.id}>
                      <TableCell>
                        <div className="font-medium text-sm">{s.username || `#${s.user_id}`}</div>
                        {s.email && <div className="text-[11px] text-muted-foreground">{s.email}</div>}
                      </TableCell>
                      <TableCell className="text-sm">{s.plan_title || `#${s.plan_id}`}</TableCell>
                      <TableCell>{statusBadge(s.status)}</TableCell>
                      <TableCell>
                        <div className="flex items-center gap-2">
                          <div className="h-1.5 flex-1 rounded-full bg-muted overflow-hidden min-w-[60px]">
                            <div
                              className={cn('h-full rounded-full', s.usage_percent > 90 ? 'bg-rose-500' : s.usage_percent > 70 ? 'bg-amber-500' : 'bg-emerald-500')}
                              style={{ width: `${Math.min(100, s.usage_percent)}%` }}
                            />
                          </div>
                          <span className="text-[11px] text-muted-foreground whitespace-nowrap">{s.usage_percent.toFixed(0)}%</span>
                        </div>
                        <div className="text-[11px] text-muted-foreground mt-0.5">{fmtQuota(s.amount_used)} / {fmtQuota(s.amount_total)}</div>
                      </TableCell>
                      <TableCell className="text-xs whitespace-nowrap">{fmtTs(s.start_time)}</TableCell>
                      <TableCell className="text-xs whitespace-nowrap">{fmtTs(s.end_time)}</TableCell>
                      <TableCell className="text-right text-xs">
                        {s.days_remaining > 0 ? `${s.days_remaining} 天` : <span className="text-muted-foreground">-</span>}
                      </TableCell>
                      <TableCell className="text-xs">{s.source || '-'}</TableCell>
                      <TableCell className="text-[11px]">
                        {s.upgrade_group && <div className="text-emerald-600">↑ {s.upgrade_group}</div>}
                        {s.downgrade_group && <div className="text-rose-600">↓ {s.downgrade_group}</div>}
                        {!s.upgrade_group && !s.downgrade_group && <span className="text-muted-foreground">-</span>}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}

          {view === 'orders' && (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>订单号</TableHead>
                    <TableHead>用户</TableHead>
                    <TableHead>套餐</TableHead>
                    <TableHead className="text-right">金额</TableHead>
                    <TableHead>方式</TableHead>
                    <TableHead>渠道</TableHead>
                    <TableHead>状态</TableHead>
                    <TableHead>创建</TableHead>
                    <TableHead>完成</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {orders.length === 0 && (
                    <TableRow><TableCell colSpan={9} className="text-center text-muted-foreground py-10">暂无订单</TableCell></TableRow>
                  )}
                  {orders.map(o => (
                    <TableRow key={o.id}>
                      <TableCell className="font-mono text-[11px] max-w-[180px] truncate" title={o.trade_no}>{o.trade_no || `#${o.id}`}</TableCell>
                      <TableCell className="text-sm">{o.username || `#${o.user_id}`}</TableCell>
                      <TableCell className="text-sm">{o.plan_title || `#${o.plan_id}`}</TableCell>
                      <TableCell className="text-right font-medium">{fmtMoney(o.money, overview?.currency)}</TableCell>
                      <TableCell className="text-xs font-mono">{o.payment_method || '-'}</TableCell>
                      <TableCell className="text-xs font-mono">{o.payment_provider || '-'}</TableCell>
                      <TableCell>{statusBadge(o.status)}</TableCell>
                      <TableCell className="text-xs whitespace-nowrap">{fmtTs(o.create_time)}</TableCell>
                      <TableCell className="text-xs whitespace-nowrap">{fmtTs(o.complete_time)}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}

          {view !== 'plans' && totalPages > 1 && (
            <div className="flex items-center justify-between pt-4">
              <span className="text-xs text-muted-foreground">共 {total} 条 · 第 {page}/{totalPages} 页</span>
              <div className="flex items-center gap-2">
                <Button variant="outline" size="sm" disabled={page <= 1} onClick={() => setPage(p => Math.max(1, p - 1))}>
                  <ChevronLeft className="h-4 w-4" />
                </Button>
                <Button variant="outline" size="sm" disabled={page >= totalPages} onClick={() => setPage(p => p + 1)}>
                  <ChevronRight className="h-4 w-4" />
                </Button>
              </div>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
