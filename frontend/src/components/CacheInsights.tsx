import { useState, useEffect, useCallback, useMemo } from 'react'
import { useAuth } from '../contexts/AuthContext'
import { useToast } from './Toast'
import {
  Zap, Loader2, RefreshCw, AlertTriangle, Database, Percent, Coins, ArrowDownUp,
} from 'lucide-react'
import { Card, CardContent, CardHeader, CardTitle } from './ui/card'
import { Button } from './ui/button'
import { Select } from './ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from './ui/table'
import { StatCard } from './StatCard'
import { cn } from '../lib/utils'

interface Overview {
  supported: boolean
  reason?: string
  window_days: number
  requests: number
  total_tokens: number
  cache_read_tokens: number
  cache_creation_tokens: number
  quota: number
  cache_read_ratio: number
  cache_write_ratio: number
  estimated_saved_quota: number
  estimated_saved_ratio: number
  active_models: number
  has_export_data: boolean
}

interface BreakdownRow {
  key: string
  requests: number
  total_tokens: number
  cache_read_tokens: number
  cache_creation_tokens: number
  quota: number
  cache_read_ratio: number
  estimated_saved_quota: number
}

interface TrendPoint {
  timestamp: number
  total_tokens: number
  cache_read: number
  cache_creation: number
  quota: number
  requests: number
  cache_read_ratio: number
}

type Dimension = 'model' | 'channel' | 'group' | 'node' | 'user'

const QUOTA_PER_UNIT = 500000

const DIMENSION_LABELS: Record<Dimension, string> = {
  model: '模型',
  channel: '渠道',
  group: '分组',
  node: '节点',
  user: '用户',
}

export function CacheInsights() {
  const { token } = useAuth()
  const { showToast } = useToast()
  const apiUrl = import.meta.env.VITE_API_URL || ''

  const [overview, setOverview] = useState<Overview | null>(null)
  const [rows, setRows] = useState<BreakdownRow[]>([])
  const [trend, setTrend] = useState<TrendPoint[]>([])
  const [days, setDays] = useState(7)
  const [dimension, setDimension] = useState<Dimension>('model')
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)

  const headers = useMemo(() => ({
    'Content-Type': 'application/json',
    'Authorization': `Bearer ${token}`,
  }), [token])

  const load = useCallback(async () => {
    try {
      const [ovRes, bdRes, trRes] = await Promise.all([
        fetch(`${apiUrl}/api/cache-insights/overview?days=${days}`, { headers }),
        fetch(`${apiUrl}/api/cache-insights/breakdown?dimension=${dimension}&days=${days}&limit=30`, { headers }),
        fetch(`${apiUrl}/api/cache-insights/trend?days=${Math.max(days, 14)}`, { headers }),
      ])
      const [ov, bd, tr] = await Promise.all([ovRes.json(), bdRes.json(), trRes.json()])
      if (ov.success) setOverview(ov.data)
      if (bd.success) setRows(bd.data?.items || [])
      if (tr.success) setTrend(tr.data?.points || [])
    } catch (e) {
      showToast('error', e instanceof Error ? e.message : '获取缓存数据失败')
    } finally {
      setLoading(false)
      setRefreshing(false)
    }
  }, [apiUrl, headers, days, dimension, showToast])

  useEffect(() => { void load() }, [load])

  const fmtQuota = (q: number) => `$${((Number(q) || 0) / QUOTA_PER_UNIT).toFixed(2)}`
  const fmtTokens = (n: number) => {
    const v = Number(n) || 0
    if (v >= 1e9) return `${(v / 1e9).toFixed(2)}B`
    if (v >= 1e6) return `${(v / 1e6).toFixed(2)}M`
    if (v >= 1e3) return `${(v / 1e3).toFixed(1)}K`
    return String(v)
  }
  const fmtDay = (ts: number) =>
    new Date(ts * 1000).toLocaleDateString('zh-CN', { month: '2-digit', day: '2-digit' })

  const maxTrendTokens = Math.max(...trend.map(t => Number(t.total_tokens) || 0), 1)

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
          <p className="font-medium">当前数据库不支持缓存成本洞察</p>
          <p className="text-sm text-muted-foreground max-w-lg">{overview.reason}</p>
          <p className="text-xs text-muted-foreground">
            需要 new-api v1.0.0-rc.20+ 且在系统设置中开启「数据看板导出」（DATA_EXPORT），quota_data 才会写入缓存 token 列。
          </p>
        </CardContent>
      </Card>
    )
  }

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between gap-3 flex-wrap">
        <div>
          <h2 className="text-lg font-semibold flex items-center gap-2">
            <Zap className="h-5 w-5 text-primary" />
            缓存成本洞察
          </h2>
          <p className="text-xs text-muted-foreground mt-1">
            基于 quota_data 的 cache_read_tokens / cache_creation_tokens，定位高缓存命中模型与渠道
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Select value={String(days)} onChange={e => setDays(Number(e.target.value))} className="h-8 w-28 text-xs">
            <option value="1">近 24 小时</option>
            <option value="7">近 7 天</option>
            <option value="30">近 30 天</option>
            <option value="90">近 90 天</option>
          </Select>
          <Button variant="outline" size="sm" onClick={() => { setRefreshing(true); void load() }} disabled={refreshing}>
            <RefreshCw className={cn('h-4 w-4 mr-1.5', refreshing && 'animate-spin')} />
            刷新
          </Button>
        </div>
      </div>

      <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-6 gap-3">
        <StatCard title="缓存命中率" value={`${(overview?.cache_read_ratio || 0).toFixed(1)}%`} subValue={`写入占比 ${(overview?.cache_write_ratio || 0).toFixed(1)}%`} icon={Percent} color="emerald" variant="compact" />
        <StatCard title="缓存读 token" value={fmtTokens(overview?.cache_read_tokens || 0)} icon={ArrowDownUp} color="blue" variant="compact" />
        <StatCard title="缓存写 token" value={fmtTokens(overview?.cache_creation_tokens || 0)} icon={Database} color="indigo" variant="compact" />
        <StatCard title="总 token" value={fmtTokens(overview?.total_tokens || 0)} subValue={`${overview?.requests || 0} 次请求`} icon={Zap} color="teal" variant="compact" />
        <StatCard title="估算节省" value={fmtQuota(overview?.estimated_saved_quota || 0)} subValue={`占总额度 ${(overview?.estimated_saved_ratio || 0).toFixed(1)}%`} icon={Coins} color="amber" variant="compact" />
        <StatCard title="活跃模型" value={overview?.active_models || 0} icon={Database} color="purple" variant="compact" />
      </div>

      {overview && !overview.has_export_data && (
        <Card className="border-amber-200 dark:border-amber-900 bg-amber-50/60 dark:bg-amber-950/30">
          <CardContent className="py-3 flex items-center gap-2 text-sm text-amber-800 dark:text-amber-300">
            <AlertTriangle className="h-4 w-4 shrink-0" />
            当前时间窗口内 quota_data 没有记录：请确认 new-api 已开启 DATA_EXPORT，并检查导出间隔（DataExportInterval）。
          </CardContent>
        </Card>
      )}

      <Card className="glass-card">
        <CardHeader className="pb-2">
          <CardTitle className="text-sm font-medium text-muted-foreground">缓存命中趋势（按天）</CardTitle>
        </CardHeader>
        <CardContent>
          {trend.length === 0 ? (
            <p className="text-sm text-muted-foreground py-8 text-center">暂无趋势数据</p>
          ) : (
            <div className="flex items-end gap-1.5 h-40">
              {trend.map(t => {
                const h = Math.max(2, (Number(t.total_tokens) / maxTrendTokens) * 100)
                const readPct = t.total_tokens > 0 ? (t.cache_read / t.total_tokens) * 100 : 0
                return (
                  <div key={t.timestamp} className="flex-1 h-full flex flex-col items-center justify-end gap-1 group relative">
                    <div className="w-full rounded-t bg-muted relative overflow-hidden" style={{ height: `${h}%` }}>
                      <div className="absolute bottom-0 left-0 right-0 bg-emerald-500/70" style={{ height: `${readPct}%` }} />
                    </div>
                    <span className="text-[9px] text-muted-foreground whitespace-nowrap">{fmtDay(t.timestamp)}</span>
                    <div className="absolute bottom-full mb-2 hidden group-hover:block z-20 rounded-md border bg-popover px-2 py-1 text-[11px] shadow-lg whitespace-nowrap">
                      <div className="font-medium">{fmtDay(t.timestamp)}</div>
                      <div>命中率 {t.cache_read_ratio.toFixed(1)}%</div>
                      <div>读 {fmtTokens(t.cache_read)} / 总 {fmtTokens(t.total_tokens)}</div>
                    </div>
                  </div>
                )
              })}
            </div>
          )}
          <div className="flex items-center gap-4 mt-3 text-[11px] text-muted-foreground">
            <span className="flex items-center gap-1"><span className="w-2.5 h-2.5 rounded-sm bg-muted inline-block" />总 token</span>
            <span className="flex items-center gap-1"><span className="w-2.5 h-2.5 rounded-sm bg-emerald-500/70 inline-block" />缓存命中部分</span>
          </div>
        </CardContent>
      </Card>

      <Card className="glass-card">
        <CardHeader className="pb-3">
          <div className="flex items-center justify-between gap-3 flex-wrap">
            <CardTitle className="text-sm font-medium text-muted-foreground">维度下钻</CardTitle>
            <div className="flex items-center gap-1 rounded-lg bg-muted p-1">
              {(Object.keys(DIMENSION_LABELS) as Dimension[]).map(d => (
                <button
                  key={d}
                  onClick={() => setDimension(d)}
                  className={cn(
                    'rounded-md px-3 py-1.5 text-xs font-medium transition-colors',
                    dimension === d ? 'bg-background shadow-sm text-foreground' : 'text-muted-foreground hover:text-foreground'
                  )}
                >
                  {DIMENSION_LABELS[d]}
                </button>
              ))}
            </div>
          </div>
        </CardHeader>
        <CardContent>
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{DIMENSION_LABELS[dimension]}</TableHead>
                  <TableHead className="text-right">请求数</TableHead>
                  <TableHead className="text-right">总 token</TableHead>
                  <TableHead className="text-right">缓存读</TableHead>
                  <TableHead className="text-right">缓存写</TableHead>
                  <TableHead className="min-w-[160px]">命中率</TableHead>
                  <TableHead className="text-right">消耗额度</TableHead>
                  <TableHead className="text-right">估算节省</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.length === 0 && (
                  <TableRow><TableCell colSpan={8} className="text-center text-muted-foreground py-10">暂无数据</TableCell></TableRow>
                )}
                {rows.map(r => (
                  <TableRow key={r.key}>
                    <TableCell className="font-mono text-xs max-w-[240px] truncate" title={r.key}>{r.key}</TableCell>
                    <TableCell className="text-right text-xs">{r.requests}</TableCell>
                    <TableCell className="text-right text-xs">{fmtTokens(r.total_tokens)}</TableCell>
                    <TableCell className="text-right text-xs text-emerald-600">{fmtTokens(r.cache_read_tokens)}</TableCell>
                    <TableCell className="text-right text-xs text-indigo-600">{fmtTokens(r.cache_creation_tokens)}</TableCell>
                    <TableCell>
                      <div className="flex items-center gap-2">
                        <div className="h-1.5 flex-1 rounded-full bg-muted overflow-hidden min-w-[60px]">
                          <div
                            className={cn('h-full rounded-full', r.cache_read_ratio >= 50 ? 'bg-emerald-500' : r.cache_read_ratio >= 20 ? 'bg-amber-500' : 'bg-rose-400')}
                            style={{ width: `${Math.min(100, r.cache_read_ratio)}%` }}
                          />
                        </div>
                        <span className="text-[11px] text-muted-foreground whitespace-nowrap">{r.cache_read_ratio.toFixed(1)}%</span>
                      </div>
                    </TableCell>
                    <TableCell className="text-right text-xs">{fmtQuota(r.quota)}</TableCell>
                    <TableCell className="text-right text-xs text-amber-600">{r.estimated_saved_quota > 0 ? fmtQuota(r.estimated_saved_quota) : '-'}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
          <p className="text-[11px] text-muted-foreground mt-3">
            命中率 = 缓存读 token / 总 token；估算节省 = 缓存读 token × 模型倍率 ×（1 − 缓存折扣），倍率取自 options 表的 ModelRatio / CacheRatio，仅供参考。
          </p>
        </CardContent>
      </Card>
    </div>
  )
}
