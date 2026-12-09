import { useState, useEffect, useCallback, useMemo } from 'react'
import { useAuth } from '../contexts/AuthContext'
import { useToast } from './Toast'
import {
  Gauge, Loader2, RefreshCw, Download, ChevronRight, ShieldAlert, ShieldCheck, ShieldQuestion,
} from 'lucide-react'
import { Card, CardContent, CardHeader, CardTitle } from './ui/card'
import { Button } from './ui/button'
import { Badge } from './ui/badge'
import { Select } from './ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from './ui/table'
import {
  Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle,
} from './ui/dialog'
import { StatCard } from './StatCard'
import { cn } from '../lib/utils'

interface RiskSignal {
  key: string
  label: string
  score: number
  value: number
  evidence: string
}

interface RiskUser {
  user_id: number
  username: string
  user_group: string
  user_status: number
  created_at: number
  score: number
  level: 'high' | 'medium' | 'low' | 'safe'
  signals: RiskSignal[]
  requests: number
  failures: number
  failure_rate: number
  quota: number
  ips: number
  tokens: number
  models: number
}

interface ScoreResponse {
  supported: boolean
  window: string
  window_seconds: number
  items: RiskUser[]
  total: number
  counts: Record<string, number>
  scored_users: number
  generated_at: number
}

const LEVEL_META: Record<string, { label: string; className: string; bar: string }> = {
  high: { label: '高危', className: 'bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300', bar: 'bg-rose-500' },
  medium: { label: '中危', className: 'bg-amber-100 text-amber-700 dark:bg-amber-950 dark:text-amber-300', bar: 'bg-amber-500' },
  low: { label: '低危', className: 'bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300', bar: 'bg-blue-500' },
  safe: { label: '正常', className: 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300', bar: 'bg-emerald-500' },
}

const QUOTA_PER_UNIT = 500000

export function RiskScore() {
  const { token } = useAuth()
  const { showToast } = useToast()
  const apiUrl = import.meta.env.VITE_API_URL || ''

  const [data, setData] = useState<ScoreResponse | null>(null)
  const [window, setWindow] = useState('24h')
  const [level, setLevel] = useState('all')
  const [minScore, setMinScore] = useState(0)
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [selected, setSelected] = useState<RiskUser | null>(null)
  const [exporting, setExporting] = useState(false)

  const headers = useMemo(() => ({
    'Content-Type': 'application/json',
    'Authorization': `Bearer ${token}`,
  }), [token])

  const load = useCallback(async () => {
    try {
      const q = new URLSearchParams({
        window, limit: '100', min_score: String(minScore), no_cache: 'true',
      })
      if (level !== 'all') q.set('level', level)
      const res = await fetch(`${apiUrl}/api/risk/score/users?${q.toString()}`, { headers })
      const json = await res.json()
      if (json.success) setData(json.data)
      else showToast('error', json.error?.message || '获取风险评分失败')
    } catch (e) {
      showToast('error', e instanceof Error ? e.message : '获取风险评分失败')
    } finally {
      setLoading(false)
      setRefreshing(false)
    }
  }, [apiUrl, headers, window, level, minScore, showToast])

  useEffect(() => { void load() }, [load])

  const exportCSV = async () => {
    setExporting(true)
    try {
      const q = new URLSearchParams({ window, min_score: String(minScore) })
      if (level !== 'all') q.set('level', level)
      const res = await fetch(`${apiUrl}/api/risk/score/export?${q.toString()}`, { headers })
      if (!res.ok) throw new Error(`export failed: ${res.status}`)
      const blob = await res.blob()
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `risk_score_${window}.csv`
      document.body.appendChild(a)
      a.click()
      a.remove()
      URL.revokeObjectURL(url)
      showToast('success', '已导出 CSV')
    } catch (e) {
      showToast('error', e instanceof Error ? e.message : '导出失败')
    } finally {
      setExporting(false)
    }
  }

  const fmtQuota = (q: number) => `$${((Number(q) || 0) / QUOTA_PER_UNIT).toFixed(2)}`
  const fmtTs = (ts: number) => {
    if (!ts || ts <= 0) return '-'
    return new Date(ts * 1000).toLocaleDateString('zh-CN')
  }

  if (loading) {
    return <div className="flex items-center justify-center py-20"><Loader2 className="h-7 w-7 animate-spin text-muted-foreground" /></div>
  }

  const items = data?.items || []
  const counts = data?.counts || {}

  return (
    <div className="mt-4 space-y-4">
      <div className="flex items-center justify-between gap-3 flex-wrap">
        <p className="text-xs text-muted-foreground">
          确定性规则评分：多 IP、共享 IP、令牌轮换、失败率、重试风暴、额度突增、夜间集中、新号高消耗、登录失败、缓存只写不读
        </p>
        <div className="flex items-center gap-2">
          <Select value={window} onChange={e => setWindow(e.target.value)} className="h-8 w-28 text-xs">
            <option value="1h">近 1 小时</option>
            <option value="6h">近 6 小时</option>
            <option value="24h">近 24 小时</option>
            <option value="7d">近 7 天</option>
          </Select>
          <Select value={level} onChange={e => setLevel(e.target.value)} className="h-8 w-28 text-xs">
            <option value="all">全部等级</option>
            <option value="high">高危</option>
            <option value="medium">中危</option>
            <option value="low">低危</option>
          </Select>
          <Select value={String(minScore)} onChange={e => setMinScore(Number(e.target.value))} className="h-8 w-28 text-xs">
            <option value="0">不限分数</option>
            <option value="15">≥15 分</option>
            <option value="35">≥35 分</option>
            <option value="60">≥60 分</option>
          </Select>
          <Button variant="outline" size="sm" onClick={exportCSV} disabled={exporting}>
            <Download className={cn('h-4 w-4 mr-1.5', exporting && 'animate-pulse')} />
            导出
          </Button>
          <Button variant="outline" size="sm" onClick={() => { setRefreshing(true); void load() }} disabled={refreshing}>
            <RefreshCw className={cn('h-4 w-4 mr-1.5', refreshing && 'animate-spin')} />
            刷新
          </Button>
        </div>
      </div>

      <div className="grid grid-cols-2 md:grid-cols-4 gap-3">
        <StatCard title="高危用户" value={counts.high || 0} subValue="≥60 分" icon={ShieldAlert} color="rose" variant="compact" />
        <StatCard title="中危用户" value={counts.medium || 0} subValue="35-59 分" icon={ShieldQuestion} color="amber" variant="compact" />
        <StatCard title="低危用户" value={counts.low || 0} subValue="15-34 分" icon={ShieldCheck} color="blue" variant="compact" />
        <StatCard title="参与评分" value={data?.scored_users || 0} subValue={`窗口内命中 ${data?.total || 0} 条`} icon={Gauge} color="purple" variant="compact" />
      </div>

      <Card className="glass-card">
        <CardHeader className="pb-3">
          <CardTitle className="text-sm font-medium text-muted-foreground">
            风险评分榜（{data?.window || window}，按总分降序）
          </CardTitle>
        </CardHeader>
        <CardContent>
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>用户</TableHead>
                  <TableHead className="min-w-[150px]">评分</TableHead>
                  <TableHead>命中规则</TableHead>
                  <TableHead className="text-right">请求</TableHead>
                  <TableHead className="text-right">失败率</TableHead>
                  <TableHead className="text-right">IP</TableHead>
                  <TableHead className="text-right">令牌</TableHead>
                  <TableHead className="text-right">消耗</TableHead>
                  <TableHead className="text-right">操作</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {items.length === 0 && (
                  <TableRow><TableCell colSpan={9} className="text-center text-muted-foreground py-10">当前条件下没有命中用户</TableCell></TableRow>
                )}
                {items.map(u => {
                  const meta = LEVEL_META[u.level] || LEVEL_META.safe
                  return (
                    <TableRow key={u.user_id}>
                      <TableCell>
                        <div className="text-sm font-medium">{u.username || `#${u.user_id}`}</div>
                        <div className="text-[11px] text-muted-foreground">
                          {u.user_group || 'default'}
                          {u.user_status === 2 && <span className="ml-1 text-rose-500">已封禁</span>}
                          <span className="ml-1">注册 {fmtTs(u.created_at)}</span>
                        </div>
                      </TableCell>
                      <TableCell>
                        <div className="flex items-center gap-2">
                          <span className={cn('px-1.5 py-0.5 rounded text-[11px] font-semibold', meta.className)}>{meta.label}</span>
                          <div className="h-1.5 flex-1 min-w-[60px] rounded-full bg-muted overflow-hidden">
                            <div className={cn('h-full rounded-full', meta.bar)} style={{ width: `${Math.min(100, u.score)}%` }} />
                          </div>
                          <span className="text-xs font-mono w-7 text-right">{u.score}</span>
                        </div>
                      </TableCell>
                      <TableCell>
                        <div className="flex flex-wrap gap-1 max-w-[320px]">
                          {(u.signals || []).map(s => (
                            <span key={s.key} className="px-1.5 py-0.5 rounded bg-muted text-[10px] text-muted-foreground" title={s.evidence}>
                              {s.label} +{s.score}
                            </span>
                          ))}
                          {(u.signals || []).length === 0 && <span className="text-[11px] text-muted-foreground">-</span>}
                        </div>
                      </TableCell>
                      <TableCell className="text-right text-xs">{u.requests}</TableCell>
                      <TableCell className={cn('text-right text-xs', u.failure_rate >= 30 ? 'text-rose-600' : '')}>
                        {u.failure_rate.toFixed(1)}%
                      </TableCell>
                      <TableCell className="text-right text-xs">{u.ips}</TableCell>
                      <TableCell className="text-right text-xs">{u.tokens}</TableCell>
                      <TableCell className="text-right text-xs">{fmtQuota(u.quota)}</TableCell>
                      <TableCell className="text-right">
                        <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => setSelected(u)}>
                          详情 <ChevronRight className="h-3.5 w-3.5 ml-0.5" />
                        </Button>
                      </TableCell>
                    </TableRow>
                  )
                })}
              </TableBody>
            </Table>
          </div>
          <p className="text-[11px] text-muted-foreground mt-3">
            评分 = 各规则权重累加（封顶 100）。规则阈值可在后端 `RiskRules()` 调整；本页只做只读评估，不自动封禁。
          </p>
        </CardContent>
      </Card>

      <Dialog open={!!selected} onOpenChange={(open) => { if (!open) setSelected(null) }}>
        <DialogContent className="max-w-3xl max-h-[85vh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              {selected?.username || `#${selected?.user_id}`}
              <Badge className={cn('text-[11px]', LEVEL_META[selected?.level || 'safe']?.className)}>
                {LEVEL_META[selected?.level || 'safe']?.label} · {selected?.score} 分
              </Badge>
            </DialogTitle>
            <DialogDescription>
              窗口 {data?.window} · 请求 {selected?.requests} · 失败率 {selected?.failure_rate.toFixed(1)}% · 消耗 {fmtQuota(selected?.quota || 0)}
            </DialogDescription>
          </DialogHeader>

          <div className="grid grid-cols-2 sm:grid-cols-4 gap-2 my-2">
            {[
              ['IP 数', selected?.ips],
              ['令牌数', selected?.tokens],
              ['模型数', selected?.models],
              ['失败请求', selected?.failures],
            ].map(([label, value]) => (
              <div key={label as string} className="rounded-lg border p-2">
                <div className="text-[11px] text-muted-foreground">{label}</div>
                <div className="text-sm font-semibold">{String(value ?? 0)}</div>
              </div>
            ))}
          </div>

          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>规则</TableHead>
                <TableHead className="text-right">分值</TableHead>
                <TableHead>证据</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {(selected?.signals || []).length === 0 && (
                <TableRow><TableCell colSpan={3} className="text-center text-muted-foreground py-6">未命中任何规则</TableCell></TableRow>
              )}
              {(selected?.signals || []).map(s => (
                <TableRow key={s.key}>
                  <TableCell className="text-xs">
                    <div className="font-medium">{s.label}</div>
                    <div className="text-[10px] text-muted-foreground font-mono">{s.key}</div>
                  </TableCell>
                  <TableCell className="text-right text-xs font-semibold">+{s.score}</TableCell>
                  <TableCell className="text-xs text-muted-foreground">{s.evidence}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </DialogContent>
      </Dialog>
    </div>
  )
}
