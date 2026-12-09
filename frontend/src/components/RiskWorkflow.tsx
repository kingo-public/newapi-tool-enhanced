import { useState, useEffect, useCallback, useMemo } from 'react'
import { useAuth } from '../contexts/AuthContext'
import { useToast } from './Toast'
import {
  ClipboardList, Loader2, RefreshCw, Play, Save, ChevronLeft, ChevronRight,
  Search, Settings2, CheckCircle2, XCircle, BellRing, ShieldAlert,
} from 'lucide-react'
import { Card, CardContent, CardHeader, CardTitle } from './ui/card'
import { Button } from './ui/button'
import { Input } from './ui/input'
import { Select } from './ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from './ui/table'
import { StatCard } from './StatCard'
import { cn } from '../lib/utils'

interface Thresholds {
  multi_ip: number
  ip_burst: number
  token_rotation_tokens: number
  failure_rate_pct: number
  failure_min_requests: number
  retry_storm_count: number
  quota_spike_factor: number
  quota_spike_min: number
  night_ratio_pct: number
  new_account_days: number
  login_failure_count: number
  cache_write_min: number
}

interface WorkflowConfig {
  enabled: boolean
  window: string
  min_score: number
  scan_interval_minutes: number
  cooldown_hours: number
  max_tickets_per_scan: number
  thresholds: Thresholds
}

interface Ticket {
  id: number
  ticket_key: string
  user_id: number
  username: string
  window: string
  score: number
  level: string
  signals: { key: string; label: string; score: number; evidence: string }[]
  status: string
  assignee: string
  note: string
  occurrences: number
  first_seen: number
  last_seen: number
  created_at: number
  updated_at: number
  resolved_at: number
}

interface Stats {
  total: number
  by_status: Record<string, number>
  by_level: Record<string, number>
  today_new: number
  high_open: number
  handled_rate: number
  last_activity: number
}

const STATUS_META: Record<string, { label: string; className: string }> = {
  open: { label: '待处理', className: 'bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300' },
  acked: { label: '已确认', className: 'bg-amber-100 text-amber-700 dark:bg-amber-950 dark:text-amber-300' },
  resolved: { label: '已处置', className: 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300' },
  ignored: { label: '已忽略', className: 'bg-muted text-muted-foreground' },
}

const LEVEL_CLASS: Record<string, string> = {
  high: 'bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300',
  medium: 'bg-amber-100 text-amber-700 dark:bg-amber-950 dark:text-amber-300',
  low: 'bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300',
  safe: 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300',
}

const THRESHOLD_FIELDS: { key: keyof Thresholds; label: string; step?: number; unit: string }[] = [
  { key: 'multi_ip', label: '多 IP 阈值', unit: '个' },
  { key: 'ip_burst', label: 'IP 爆发阈值', unit: '个' },
  { key: 'token_rotation_tokens', label: '令牌轮换阈值', unit: '个' },
  { key: 'failure_rate_pct', label: '失败率阈值', unit: '%' },
  { key: 'failure_min_requests', label: '最小请求样本', unit: '次' },
  { key: 'retry_storm_count', label: '重试风暴阈值', unit: '条' },
  { key: 'quota_spike_factor', label: '额度突增倍数', unit: '倍', step: 0.5 },
  { key: 'quota_spike_min', label: '额度突增下限', unit: 'quota' },
  { key: 'night_ratio_pct', label: '夜间占比阈值', unit: '%' },
  { key: 'new_account_days', label: '新号天数', unit: '天', step: 0.5 },
  { key: 'login_failure_count', label: '登录失败阈值', unit: '次' },
  { key: 'cache_write_min', label: '缓存写入门槛', unit: 'tokens' },
]

export function RiskWorkflow() {
  const { token } = useAuth()
  const { showToast } = useToast()
  const apiUrl = import.meta.env.VITE_API_URL || ''

  const [config, setConfig] = useState<WorkflowConfig | null>(null)
  const [stats, setStats] = useState<Stats | null>(null)
  const [tickets, setTickets] = useState<Ticket[]>([])
  const [total, setTotal] = useState(0)
  const [status, setStatus] = useState('open')
  const [level, setLevel] = useState('all')
  const [keyword, setKeyword] = useState('')
  const [page, setPage] = useState(1)
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [saving, setSaving] = useState(false)
  const [scanning, setScanning] = useState(false)
  const [showThresholds, setShowThresholds] = useState(false)
  const pageSize = 20

  const headers = useMemo(() => ({
    'Content-Type': 'application/json',
    'Authorization': `Bearer ${token}`,
  }), [token])

  const load = useCallback(async () => {
    try {
      const q = new URLSearchParams({ page: String(page), page_size: String(pageSize) })
      if (status !== 'all') q.set('status', status)
      if (level !== 'all') q.set('level', level)
      if (keyword.trim()) q.set('keyword', keyword.trim())

      const [cfgRes, stRes, tkRes] = await Promise.all([
        fetch(`${apiUrl}/api/risk/workflow/config`, { headers }),
        fetch(`${apiUrl}/api/risk/workflow/stats`, { headers }),
        fetch(`${apiUrl}/api/risk/workflow/tickets?${q.toString()}`, { headers }),
      ])
      const [cfg, st, tk] = await Promise.all([cfgRes.json(), stRes.json(), tkRes.json()])
      if (cfg.success) setConfig(cfg.data.config)
      if (st.success) setStats(st.data)
      if (tk.success) {
        setTickets(tk.data?.items || [])
        setTotal(Number(tk.data?.total || 0))
      }
    } catch (e) {
      showToast('error', e instanceof Error ? e.message : '获取工单数据失败')
    } finally {
      setLoading(false)
      setRefreshing(false)
    }
  }, [apiUrl, headers, status, level, keyword, page, showToast])

  useEffect(() => { void load() }, [load])

  const saveConfig = async () => {
    if (!config) return
    setSaving(true)
    try {
      const res = await fetch(`${apiUrl}/api/risk/workflow/config`, {
        method: 'POST', headers, body: JSON.stringify(config),
      })
      const json = await res.json()
      if (!json.success) throw new Error(json.error?.message || '保存失败')
      setConfig(json.data.config)
      showToast('success', '配置已保存')
    } catch (e) {
      showToast('error', e instanceof Error ? e.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }

  const runScan = async () => {
    setScanning(true)
    try {
      const res = await fetch(`${apiUrl}/api/risk/workflow/scan?force=true`, { method: 'POST', headers })
      const json = await res.json()
      if (!json.success) throw new Error(json.error?.message || '扫描失败')
      const d = json.data
      showToast('success', `扫描完成：评分 ${d.scanned} 人，新建 ${d.created}，更新 ${d.updated}，跳过 ${d.skipped}`)
      await load()
    } catch (e) {
      showToast('error', e instanceof Error ? e.message : '扫描失败')
    } finally {
      setScanning(false)
    }
  }

  const updateTicket = async (id: number, next: string, note?: string) => {
    try {
      const res = await fetch(`${apiUrl}/api/risk/workflow/tickets/${id}`, {
        method: 'POST', headers, body: JSON.stringify({ status: next, note: note || '' }),
      })
      const json = await res.json()
      if (!json.success) throw new Error(json.error?.message || '更新失败')
      showToast('success', '工单已更新')
      await load()
    } catch (e) {
      showToast('error', e instanceof Error ? e.message : '更新失败')
    }
  }

  const fmtTs = (ts: number) => {
    if (!ts || ts <= 0) return '-'
    return new Date(ts * 1000).toLocaleString('zh-CN', {
      month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
    })
  }

  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const byStatus = stats?.by_status || {}

  if (loading) {
    return <div className="flex items-center justify-center py-20"><Loader2 className="h-7 w-7 animate-spin text-muted-foreground" /></div>
  }

  return (
    <div className="mt-4 space-y-4">
      <div className="flex items-center justify-between gap-3 flex-wrap">
        <p className="text-xs text-muted-foreground">
          把评分结果落成工单：阈值可持久化，定时扫描自动开单，同一用户按冷却期去重
        </p>
        <div className="flex items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => setShowThresholds(v => !v)}>
            <Settings2 className="h-4 w-4 mr-1.5" />
            规则阈值
          </Button>
          <Button variant="outline" size="sm" onClick={() => { setRefreshing(true); void load() }} disabled={refreshing}>
            <RefreshCw className={cn('h-4 w-4 mr-1.5', refreshing && 'animate-spin')} />
            刷新
          </Button>
          <Button size="sm" onClick={runScan} disabled={scanning}>
            {scanning ? <Loader2 className="h-4 w-4 mr-1.5 animate-spin" /> : <Play className="h-4 w-4 mr-1.5" />}
            立即扫描
          </Button>
        </div>
      </div>

      <div className="grid grid-cols-2 md:grid-cols-4 gap-3">
        <StatCard title="待处理工单" value={byStatus.open || 0} subValue={`已确认 ${byStatus.acked || 0}`} icon={ClipboardList} color="rose" variant="compact" />
        <StatCard title="高危待处理" value={stats?.high_open || 0} icon={ShieldAlert} color="amber" variant="compact" />
        <StatCard title="今日新增" value={stats?.today_new || 0} subValue={`累计 ${stats?.total || 0}`} icon={BellRing} color="blue" variant="compact" />
        <StatCard title="处置率" value={`${(stats?.handled_rate || 0).toFixed(1)}%`} subValue={`已处置 ${byStatus.resolved || 0} / 忽略 ${byStatus.ignored || 0}`} icon={CheckCircle2} color="emerald" variant="compact" />
      </div>

      {/* 配置 */}
      {config && (
        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-medium text-muted-foreground">扫描配置</CardTitle>
          </CardHeader>
          <CardContent className="space-y-3">
            <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-6 gap-3">
              <label className="flex items-center gap-2 text-xs">
                <input
                  type="checkbox"
                  checked={config.enabled}
                  onChange={e => setConfig({ ...config, enabled: e.target.checked })}
                  className="h-4 w-4"
                />
                启用定时扫描
              </label>
              <div className="space-y-1">
                <div className="text-[11px] text-muted-foreground">评分窗口</div>
                <Select value={config.window} onChange={e => setConfig({ ...config, window: e.target.value })} className="h-8 text-xs">
                  <option value="1h">1h</option>
                  <option value="6h">6h</option>
                  <option value="24h">24h</option>
                  <option value="7d">7d</option>
                </Select>
              </div>
              <div className="space-y-1">
                <div className="text-[11px] text-muted-foreground">最低分数</div>
                <Input type="number" value={config.min_score}
                  onChange={e => setConfig({ ...config, min_score: Number(e.target.value) })} className="h-8 text-xs" />
              </div>
              <div className="space-y-1">
                <div className="text-[11px] text-muted-foreground">扫描间隔（分钟）</div>
                <Input type="number" value={config.scan_interval_minutes}
                  onChange={e => setConfig({ ...config, scan_interval_minutes: Number(e.target.value) })} className="h-8 text-xs" />
              </div>
              <div className="space-y-1">
                <div className="text-[11px] text-muted-foreground">冷却期（小时）</div>
                <Input type="number" value={config.cooldown_hours}
                  onChange={e => setConfig({ ...config, cooldown_hours: Number(e.target.value) })} className="h-8 text-xs" />
              </div>
              <div className="space-y-1">
                <div className="text-[11px] text-muted-foreground">每轮上限</div>
                <Input type="number" value={config.max_tickets_per_scan}
                  onChange={e => setConfig({ ...config, max_tickets_per_scan: Number(e.target.value) })} className="h-8 text-xs" />
              </div>
            </div>

            {showThresholds && (
              <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-4 gap-3 pt-2 border-t">
                {THRESHOLD_FIELDS.map(f => (
                  <div key={f.key} className="space-y-1">
                    <div className="text-[11px] text-muted-foreground">{f.label}（{f.unit}）</div>
                    <Input
                      type="number"
                      step={f.step || 1}
                      value={config.thresholds[f.key]}
                      onChange={e => setConfig({
                        ...config,
                        thresholds: { ...config.thresholds, [f.key]: Number(e.target.value) },
                      })}
                      className="h-8 text-xs"
                    />
                  </div>
                ))}
              </div>
            )}

            <div className="flex items-center justify-between gap-2">
              <p className="text-[11px] text-muted-foreground">
                配置保存后下一轮扫描生效；冷却期内同一用户不会重复开单。
              </p>
              <Button size="sm" onClick={saveConfig} disabled={saving}>
                {saving ? <Loader2 className="h-4 w-4 mr-1.5 animate-spin" /> : <Save className="h-4 w-4 mr-1.5" />}
                保存配置
              </Button>
            </div>
          </CardContent>
        </Card>
      )}

      {/* 工单列表 */}
      <Card className="glass-card">
        <CardHeader className="pb-3">
          <div className="flex items-center justify-between gap-3 flex-wrap">
            <CardTitle className="text-sm font-medium text-muted-foreground">处置工单</CardTitle>
            <div className="flex items-center gap-2 flex-wrap">
              <div className="flex items-center gap-1 rounded-lg bg-muted p-1">
                {[
                  { id: 'open', label: '待处理' },
                  { id: 'acked', label: '已确认' },
                  { id: 'resolved', label: '已处置' },
                  { id: 'ignored', label: '已忽略' },
                  { id: 'all', label: '全部' },
                ].map(t => (
                  <button
                    key={t.id}
                    onClick={() => { setStatus(t.id); setPage(1) }}
                    className={cn(
                      'rounded-md px-2.5 py-1 text-xs font-medium transition-colors',
                      status === t.id ? 'bg-background shadow-sm text-foreground' : 'text-muted-foreground hover:text-foreground'
                    )}
                  >
                    {t.label}
                  </button>
                ))}
              </div>
              <Select value={level} onChange={e => { setLevel(e.target.value); setPage(1) }} className="h-8 w-28 text-xs">
                <option value="all">全部等级</option>
                <option value="high">高危</option>
                <option value="medium">中危</option>
                <option value="low">低危</option>
              </Select>
              <div className="relative">
                <Search className="absolute left-2 top-1/2 -translate-y-1/2 h-3.5 w-3.5 text-muted-foreground" />
                <Input value={keyword} onChange={e => { setKeyword(e.target.value); setPage(1) }}
                  placeholder="用户名 / 备注 / 处理人" className="pl-7 h-8 w-52 text-xs" />
              </div>
            </div>
          </div>
        </CardHeader>
        <CardContent>
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>用户</TableHead>
                  <TableHead>等级 / 分数</TableHead>
                  <TableHead>命中规则</TableHead>
                  <TableHead className="text-right">次数</TableHead>
                  <TableHead>首次 / 最近</TableHead>
                  <TableHead>状态</TableHead>
                  <TableHead>备注</TableHead>
                  <TableHead className="text-right">操作</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {tickets.length === 0 && (
                  <TableRow><TableCell colSpan={8} className="text-center text-muted-foreground py-10">暂无工单</TableCell></TableRow>
                )}
                {tickets.map(t => (
                  <TableRow key={t.id}>
                    <TableCell>
                      <div className="text-sm font-medium">{t.username || `#${t.user_id}`}</div>
                      <div className="text-[11px] text-muted-foreground font-mono">#{t.user_id} · {t.window}</div>
                    </TableCell>
                    <TableCell>
                      <div className="flex items-center gap-2">
                        <span className={cn('px-1.5 py-0.5 rounded text-[11px] font-semibold', LEVEL_CLASS[t.level] || '')}>
                          {t.level}
                        </span>
                        <span className="text-xs font-mono">{t.score}</span>
                      </div>
                    </TableCell>
                    <TableCell>
                      <div className="flex flex-wrap gap-1 max-w-[260px]">
                        {(t.signals || []).map(s => (
                          <span key={s.key} className="px-1.5 py-0.5 rounded bg-muted text-[10px] text-muted-foreground" title={s.evidence}>
                            {s.label}
                          </span>
                        ))}
                      </div>
                    </TableCell>
                    <TableCell className="text-right text-xs">{t.occurrences}</TableCell>
                    <TableCell className="text-[11px] text-muted-foreground whitespace-nowrap">
                      {fmtTs(t.first_seen)}<br />{fmtTs(t.last_seen)}
                    </TableCell>
                    <TableCell>
                      <span className={cn('px-2 py-0.5 rounded-full text-[11px] font-medium', STATUS_META[t.status]?.className)}>
                        {STATUS_META[t.status]?.label || t.status}
                      </span>
                      {t.assignee && <div className="text-[10px] text-muted-foreground mt-0.5">@{t.assignee}</div>}
                    </TableCell>
                    <TableCell className="text-[11px] text-muted-foreground max-w-[160px] truncate" title={t.note}>{t.note || '-'}</TableCell>
                    <TableCell className="text-right whitespace-nowrap">
                      {t.status === 'open' && (
                        <Button variant="ghost" size="sm" className="h-7 px-2 text-[11px]" onClick={() => updateTicket(t.id, 'acked')}>
                          确认
                        </Button>
                      )}
                      {t.status !== 'resolved' && (
                        <Button variant="ghost" size="sm" className="h-7 px-2 text-[11px] text-emerald-600" onClick={() => updateTicket(t.id, 'resolved')}>
                          <CheckCircle2 className="h-3.5 w-3.5 mr-0.5" />处置
                        </Button>
                      )}
                      {t.status !== 'ignored' && t.status !== 'resolved' && (
                        <Button variant="ghost" size="sm" className="h-7 px-2 text-[11px] text-muted-foreground" onClick={() => updateTicket(t.id, 'ignored')}>
                          <XCircle className="h-3.5 w-3.5 mr-0.5" />忽略
                        </Button>
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
          {totalPages > 1 && (
            <div className="flex items-center justify-between pt-3">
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

      <p className="text-[11px] text-muted-foreground">
        工单存储在本工具的 SQLite（<code>DATA_DIR/risk-workflow.db</code>），不写入 new-api 任何表。处置动作仅记录状态，不自动封禁账号。
      </p>
    </div>
  )
}
