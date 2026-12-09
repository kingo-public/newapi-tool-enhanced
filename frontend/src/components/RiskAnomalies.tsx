import { useState, useEffect, useCallback, useMemo } from 'react'
import { useAuth } from '../contexts/AuthContext'
import { useToast } from './Toast'
import {
  Loader2, RefreshCw, AlertTriangle, Repeat, ServerCrash, DatabaseZap, ExternalLink,
} from 'lucide-react'
import { Card, CardContent, CardHeader, CardTitle } from './ui/card'
import { Button } from './ui/button'
import { Badge } from './ui/badge'
import { Select } from './ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from './ui/table'
import { cn } from '../lib/utils'

interface RetryStorm {
  request_id: string
  log_count: number
  failed_count: number
  user_id: number
  username: string
  model_name: string
  channel_count: number
  first_at: number
  last_at: number
  span_seconds: number
  total_quota: number
}

interface ChannelFailure {
  channel_id: number
  channel_name: string
  requests: number
  failed: number
  failure_rate: number
  avg_use_time: number
}

interface CacheAnomaly {
  model_name: string
  requests: number
  total_tokens: number
  cache_read_tokens: number
  cache_creation_tokens: number
  read_ratio: number
  quota: number
}

interface ListResponse<T> {
  supported: boolean
  reason?: string
  window_days: number
  items: T[]
}

const QUOTA_PER_UNIT = 500000

export function RiskAnomalies() {
  const { token } = useAuth()
  const { showToast } = useToast()
  const apiUrl = import.meta.env.VITE_API_URL || ''

  const [storms, setStorms] = useState<ListResponse<RetryStorm> | null>(null)
  const [channels, setChannels] = useState<ListResponse<ChannelFailure> | null>(null)
  const [cache, setCache] = useState<ListResponse<CacheAnomaly> | null>(null)
  const [days, setDays] = useState(1)
  const [minLogs, setMinLogs] = useState(3)
  const [minRequests, setMinRequests] = useState(10)
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)

  const headers = useMemo(() => ({
    'Content-Type': 'application/json',
    'Authorization': `Bearer ${token}`,
  }), [token])

  const load = useCallback(async () => {
    try {
      const [sRes, cRes, caRes] = await Promise.all([
        fetch(`${apiUrl}/api/risk/anomalies/retry-storms?days=${days}&min_logs=${minLogs}&limit=50`, { headers }),
        fetch(`${apiUrl}/api/risk/anomalies/channel-failures?days=${days}&min_requests=${minRequests}&limit=20`, { headers }),
        fetch(`${apiUrl}/api/risk/anomalies/cache-anomalies?days=${Math.max(days, 7)}&limit=20`, { headers }),
      ])
      const [s, c, ca] = await Promise.all([sRes.json(), cRes.json(), caRes.json()])
      if (s.success) setStorms(s.data)
      if (c.success) setChannels(c.data)
      if (ca.success) setCache(ca.data)
    } catch (e) {
      showToast('error', e instanceof Error ? e.message : '获取异常数据失败')
    } finally {
      setLoading(false)
      setRefreshing(false)
    }
  }, [apiUrl, headers, days, minLogs, minRequests, showToast])

  useEffect(() => { void load() }, [load])

  const fmtTs = (ts: number) => {
    if (!ts || ts <= 0) return '-'
    return new Date(ts * 1000).toLocaleString('zh-CN', {
      month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit',
    })
  }
  const fmtQuota = (q: number) => `$${((Number(q) || 0) / QUOTA_PER_UNIT).toFixed(2)}`
  const fmtTokens = (n: number) => {
    const v = Number(n) || 0
    if (v >= 1e9) return `${(v / 1e9).toFixed(2)}B`
    if (v >= 1e6) return `${(v / 1e6).toFixed(2)}M`
    if (v >= 1e3) return `${(v / 1e3).toFixed(1)}K`
    return String(v)
  }

  if (loading) {
    return <div className="flex items-center justify-center py-20"><Loader2 className="h-7 w-7 animate-spin text-muted-foreground" /></div>
  }

  const stormItems = storms?.items || []
  const channelItems = channels?.items || []
  const cacheItems = cache?.items || []

  return (
    <div className="mt-4 space-y-4">
      <div className="flex items-center justify-between gap-3 flex-wrap">
        <p className="text-xs text-muted-foreground">
          用 logs.request_id 聚合重试链，定位渠道故障与「只写不读」的缓存浪费
        </p>
        <div className="flex items-center gap-2">
          <Select value={String(days)} onChange={e => setDays(Number(e.target.value))} className="h-8 w-28 text-xs">
            <option value="1">近 24 小时</option>
            <option value="3">近 3 天</option>
            <option value="7">近 7 天</option>
            <option value="30">近 30 天</option>
          </Select>
          <Select value={String(minLogs)} onChange={e => setMinLogs(Number(e.target.value))} className="h-8 w-36 text-xs">
            <option value="2">≥2 条日志</option>
            <option value="3">≥3 条日志</option>
            <option value="5">≥5 条日志</option>
            <option value="10">≥10 条日志</option>
          </Select>
          <Button variant="outline" size="sm" onClick={() => { setRefreshing(true); void load() }} disabled={refreshing}>
            <RefreshCw className={cn('h-4 w-4 mr-1.5', refreshing && 'animate-spin')} />
            刷新
          </Button>
        </div>
      </div>

      {/* 重试风暴 */}
      <Card className="glass-card">
        <CardHeader className="pb-3">
          <div className="flex items-center justify-between gap-2 flex-wrap">
            <CardTitle className="text-sm font-medium text-muted-foreground flex items-center gap-1.5">
              <Repeat className="h-3.5 w-3.5" />重试风暴（同一 request_id 多条日志）
            </CardTitle>
            <Badge variant={stormItems.length > 0 ? 'warning' : 'secondary'} className="text-[10px]">
              {storms?.supported ? `${stormItems.length} 条` : '不支持'}
            </Badge>
          </div>
        </CardHeader>
        <CardContent>
          {!storms?.supported ? (
            <p className="text-sm text-muted-foreground py-6 text-center">{storms?.reason || '当前日志库不支持'}</p>
          ) : (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>request_id</TableHead>
                    <TableHead>用户</TableHead>
                    <TableHead>模型</TableHead>
                    <TableHead className="text-right">日志数</TableHead>
                    <TableHead className="text-right">失败数</TableHead>
                    <TableHead className="text-right">跨渠道</TableHead>
                    <TableHead className="text-right">时间跨度</TableHead>
                    <TableHead>首次 / 末次</TableHead>
                    <TableHead className="text-right">消耗</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {stormItems.length === 0 && (
                    <TableRow><TableCell colSpan={9} className="text-center text-muted-foreground py-8">未发现重试风暴</TableCell></TableRow>
                  )}
                  {stormItems.map(s => (
                    <TableRow key={s.request_id}>
                      <TableCell className="font-mono text-[11px] max-w-[180px] truncate" title={s.request_id}>{s.request_id}</TableCell>
                      <TableCell className="text-xs">{s.username || `#${s.user_id}`}</TableCell>
                      <TableCell className="text-xs font-mono">{s.model_name || '-'}</TableCell>
                      <TableCell className="text-right text-xs font-medium">{s.log_count}</TableCell>
                      <TableCell className={cn('text-right text-xs font-medium', s.failed_count > 0 ? 'text-rose-600' : 'text-muted-foreground')}>
                        {s.failed_count}
                      </TableCell>
                      <TableCell className="text-right text-xs">{s.channel_count}</TableCell>
                      <TableCell className="text-right text-xs">{s.span_seconds}s</TableCell>
                      <TableCell className="text-[11px] text-muted-foreground whitespace-nowrap">
                        {fmtTs(s.first_at)} → {fmtTs(s.last_at)}
                      </TableCell>
                      <TableCell className="text-right text-xs">{fmtQuota(s.total_quota)}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      <div className="grid lg:grid-cols-2 gap-4">
        {/* 渠道失败率 */}
        <Card className="glass-card">
          <CardHeader className="pb-3">
            <div className="flex items-center justify-between gap-2">
              <CardTitle className="text-sm font-medium text-muted-foreground flex items-center gap-1.5">
                <ServerCrash className="h-3.5 w-3.5" />渠道失败集中
              </CardTitle>
              <Select value={String(minRequests)} onChange={e => setMinRequests(Number(e.target.value))} className="h-7 w-28 text-[11px]">
                <option value="1">≥1 请求</option>
                <option value="10">≥10 请求</option>
                <option value="50">≥50 请求</option>
                <option value="100">≥100 请求</option>
              </Select>
            </div>
          </CardHeader>
          <CardContent className="p-0">
            <div className="max-h-80 overflow-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>渠道</TableHead>
                    <TableHead className="text-right">请求</TableHead>
                    <TableHead className="text-right">失败</TableHead>
                    <TableHead className="min-w-[110px]">失败率</TableHead>
                    <TableHead className="text-right">均耗时</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {channelItems.length === 0 && (
                    <TableRow><TableCell colSpan={5} className="text-center text-muted-foreground py-8">暂无数据</TableCell></TableRow>
                  )}
                  {channelItems.map(c => (
                    <TableRow key={c.channel_id}>
                      <TableCell className="text-xs">
                        <div className="font-medium">{c.channel_name || `#${c.channel_id}`}</div>
                        <div className="text-[10px] text-muted-foreground font-mono">#{c.channel_id}</div>
                      </TableCell>
                      <TableCell className="text-right text-xs">{c.requests}</TableCell>
                      <TableCell className="text-right text-xs">{c.failed}</TableCell>
                      <TableCell>
                        <div className="flex items-center gap-2">
                          <div className="h-1.5 flex-1 rounded-full bg-muted overflow-hidden min-w-[50px]">
                            <div className={cn('h-full rounded-full',
                              c.failure_rate >= 50 ? 'bg-rose-500' : c.failure_rate >= 10 ? 'bg-amber-500' : 'bg-emerald-500')}
                              style={{ width: `${Math.min(100, c.failure_rate)}%` }} />
                          </div>
                          <span className="text-[11px] text-muted-foreground whitespace-nowrap">{c.failure_rate.toFixed(1)}%</span>
                        </div>
                      </TableCell>
                      <TableCell className="text-right text-xs">{(c.avg_use_time / 1000).toFixed(1)}s</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          </CardContent>
        </Card>

        {/* 缓存异常 */}
        <Card className="glass-card">
          <CardHeader className="pb-3">
            <CardTitle className="text-sm font-medium text-muted-foreground flex items-center gap-1.5">
              <DatabaseZap className="h-3.5 w-3.5" />缓存只写不读
            </CardTitle>
          </CardHeader>
          <CardContent className="p-0">
            <div className="max-h-80 overflow-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>模型</TableHead>
                    <TableHead className="text-right">请求</TableHead>
                    <TableHead className="text-right">写缓存</TableHead>
                    <TableHead className="text-right">读缓存</TableHead>
                    <TableHead className="text-right">消耗</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {!cache?.supported ? (
                    <TableRow><TableCell colSpan={5} className="text-center text-muted-foreground py-8">{cache?.reason || '不支持'}</TableCell></TableRow>
                  ) : cacheItems.length === 0 ? (
                    <TableRow><TableCell colSpan={5} className="text-center text-muted-foreground py-8">未发现（缓存命中正常）</TableCell></TableRow>
                  ) : (
                    cacheItems.map(c => (
                      <TableRow key={c.model_name}>
                        <TableCell className="text-xs font-mono">{c.model_name}</TableCell>
                        <TableCell className="text-right text-xs">{c.requests}</TableCell>
                        <TableCell className="text-right text-xs text-indigo-600">{fmtTokens(c.cache_creation_tokens)}</TableCell>
                        <TableCell className="text-right text-xs text-muted-foreground">0</TableCell>
                        <TableCell className="text-right text-xs">{fmtQuota(c.quota)}</TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </div>
          </CardContent>
        </Card>
      </div>

      <Card className="border-amber-200 dark:border-amber-900 bg-amber-50/50 dark:bg-amber-950/20">
        <CardContent className="py-3 flex items-start gap-2 text-xs text-amber-800 dark:text-amber-300">
          <AlertTriangle className="h-4 w-4 shrink-0 mt-0.5" />
          <div className="space-y-1">
            <p>重试风暴表示一次用户请求在网关内部触发了多次上游调用，通常由渠道超时或 5xx 引起；失败数高且跨渠道时优先检查渠道健康。</p>
            <p className="flex items-center gap-1">
              <ExternalLink className="h-3 w-3" />
              需要查看单次请求的完整链路时，使用「请求追踪」页按 request_id 检索。
            </p>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
