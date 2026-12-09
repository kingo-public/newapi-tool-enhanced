import { useState, useEffect, useCallback, useMemo } from 'react'
import { useAuth } from '../contexts/AuthContext'
import { useToast } from './Toast'
import {
  ShieldCheck, Loader2, RefreshCw, Server, Database, AlertTriangle, CheckCircle2, XCircle, MinusCircle, ExternalLink,
} from 'lucide-react'
import { Card, CardContent, CardHeader, CardTitle } from './ui/card'
import { Button } from './ui/button'
import { Badge } from './ui/badge'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from './ui/table'
import { cn } from '../lib/utils'

interface Capability {
  key: string
  name: string
  module: string
  level: 'full' | 'partial' | 'missing'
  supported: boolean
  requires: string[]
  missing: string[]
  note?: string
}

interface QuotaCheck {
  column: string
  data_type: string
  bits: number
  ok: boolean
}

interface CompatStatus {
  tool_version: string
  upstream: {
    configured: boolean
    reachable: boolean
    version?: string
    system_name?: string
    start_time?: number
    latency_ms: number
    error?: string
    checked_at: string
  }
  engine: string
  table_count: number
  schema_error?: string
  schema_detected_at: number
  quota_64bit: QuotaCheck[]
  quota_64bit_ok: boolean
  capabilities: Capability[]
  summary: Record<string, number>
  recommendations: string[]
  generated_at: number
}

const LEVEL_META: Record<string, { label: string; className: string; icon: typeof CheckCircle2 }> = {
  full: { label: '完整支持', className: 'text-emerald-600 dark:text-emerald-400', icon: CheckCircle2 },
  partial: { label: '部分支持', className: 'text-amber-600 dark:text-amber-400', icon: MinusCircle },
  missing: { label: '缺失', className: 'text-rose-600 dark:text-rose-400', icon: XCircle },
}

export function SystemCompat() {
  const { token } = useAuth()
  const { showToast } = useToast()
  const apiUrl = import.meta.env.VITE_API_URL || ''

  const [data, setData] = useState<CompatStatus | null>(null)
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)

  const headers = useMemo(() => ({
    'Content-Type': 'application/json',
    'Authorization': `Bearer ${token}`,
  }), [token])

  const load = useCallback(async (force = false) => {
    try {
      const res = await fetch(`${apiUrl}/api/system/compat${force ? '?refresh=true' : ''}`, { headers })
      const json = await res.json()
      if (json.success) setData(json.data)
      else showToast('error', json.error?.message || '获取兼容状态失败')
    } catch (e) {
      showToast('error', e instanceof Error ? e.message : '获取兼容状态失败')
    } finally {
      setLoading(false)
      setRefreshing(false)
    }
  }, [apiUrl, headers, showToast])

  useEffect(() => { void load() }, [load])

  const fmtTs = (ts: number) => {
    if (!ts || ts <= 0) return '-'
    return new Date(ts * 1000).toLocaleString('zh-CN')
  }

  if (loading) {
    return (
      <div className="flex items-center justify-center py-24">
        <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
      </div>
    )
  }

  if (!data) {
    return (
      <Card className="glass-card">
        <CardContent className="py-16 text-center text-muted-foreground">无法获取兼容状态</CardContent>
      </Card>
    )
  }

  const upstream = data.upstream

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between gap-3 flex-wrap">
        <div>
          <h2 className="text-lg font-semibold flex items-center gap-2">
            <ShieldCheck className="h-5 w-5 text-primary" />
            版本与结构兼容
          </h2>
          <p className="text-xs text-muted-foreground mt-1">
            探测上游 new-api 版本与本库表/列能力，明确每个模块在 v1.0.0-rc.5x 下的可用性
          </p>
        </div>
        <Button variant="outline" size="sm" onClick={() => { setRefreshing(true); void load(true) }} disabled={refreshing}>
          <RefreshCw className={cn('h-4 w-4 mr-1.5', refreshing && 'animate-spin')} />
          重新探测
        </Button>
      </div>

      {/* 概览 */}
      <div className="grid md:grid-cols-2 xl:grid-cols-4 gap-4">
        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-xs font-medium text-muted-foreground uppercase tracking-wider">上游 new-api</CardTitle>
          </CardHeader>
          <CardContent className="space-y-1">
            <div className="flex items-baseline gap-2">
              <span className="text-2xl font-bold">{upstream.version || (upstream.configured ? '未知' : '未配置')}</span>
              {upstream.reachable
                ? <Badge variant="success" className="text-[10px]">在线</Badge>
                : <Badge variant="destructive" className="text-[10px]">不可达</Badge>}
            </div>
            <p className="text-[11px] text-muted-foreground">
              {upstream.system_name || 'New API'}
              {upstream.reachable && ` · ${upstream.latency_ms}ms`}
            </p>
            {upstream.error && <p className="text-[11px] text-rose-500 break-all">{upstream.error}</p>}
            {!upstream.configured && (
              <p className="text-[11px] text-muted-foreground">未配置 NEWAPI_BASEURL</p>
            )}
          </CardContent>
        </Card>

        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-xs font-medium text-muted-foreground uppercase tracking-wider">本工具</CardTitle>
          </CardHeader>
          <CardContent className="space-y-1">
            <div className="text-2xl font-bold">v{data.tool_version}</div>
            <p className="text-[11px] text-muted-foreground">新增订阅 / 缓存洞察 / 请求追踪 / 兼容矩阵</p>
          </CardContent>
        </Card>

        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-xs font-medium text-muted-foreground uppercase tracking-wider">数据库结构</CardTitle>
          </CardHeader>
          <CardContent className="space-y-1">
            <div className="flex items-baseline gap-2">
              <span className="text-2xl font-bold">{data.table_count}</span>
              <span className="text-xs text-muted-foreground">张表</span>
            </div>
            <p className="text-[11px] text-muted-foreground">
              {data.engine.toUpperCase()} · 探测于 {fmtTs(data.schema_detected_at)}
            </p>
            {data.schema_error && <p className="text-[11px] text-amber-500 break-all">{data.schema_error}</p>}
          </CardContent>
        </Card>

        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-xs font-medium text-muted-foreground uppercase tracking-wider">64 位额度</CardTitle>
          </CardHeader>
          <CardContent className="space-y-1">
            <div className="flex items-center gap-2">
              {data.quota_64bit_ok
                ? <CheckCircle2 className="h-5 w-5 text-emerald-500" />
                : <AlertTriangle className="h-5 w-5 text-rose-500" />}
              <span className="text-lg font-semibold">{data.quota_64bit_ok ? '符合要求' : '需要迁移'}</span>
            </div>
            <p className="text-[11px] text-muted-foreground">new-api v1.0.0 要求 users 额度列为 bigint</p>
          </CardContent>
        </Card>
      </div>

      {/* 能力汇总 */}
      <Card className="glass-card">
        <CardHeader className="pb-3">
          <div className="flex items-center justify-between flex-wrap gap-2">
            <CardTitle className="text-sm font-medium text-muted-foreground">能力矩阵</CardTitle>
            <div className="flex items-center gap-3 text-[11px]">
              <span className="text-emerald-600">完整 {data.summary.full || 0}</span>
              <span className="text-amber-600">部分 {data.summary.partial || 0}</span>
              <span className="text-rose-600">缺失 {data.summary.missing || 0}</span>
            </div>
          </div>
        </CardHeader>
        <CardContent>
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>能力</TableHead>
                  <TableHead>模块</TableHead>
                  <TableHead>状态</TableHead>
                  <TableHead>依赖</TableHead>
                  <TableHead>缺失项</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {(data.capabilities || []).map(c => {
                  const meta = LEVEL_META[c.level]
                  const Icon = meta.icon
                  return (
                    <TableRow key={c.key}>
                      <TableCell>
                        <div className="text-sm font-medium">{c.name}</div>
                        {c.note && <div className="text-[11px] text-muted-foreground">{c.note}</div>}
                      </TableCell>
                      <TableCell className="text-xs font-mono text-muted-foreground">{c.module}</TableCell>
                      <TableCell>
                        <span className={cn('flex items-center gap-1 text-xs font-medium', meta.className)}>
                          <Icon className="h-3.5 w-3.5" />
                          {meta.label}
                        </span>
                      </TableCell>
                      <TableCell className="text-[11px] font-mono text-muted-foreground max-w-[260px] break-all">
                        {(c.requires || []).join(', ')}
                      </TableCell>
                      <TableCell className="text-[11px] font-mono text-rose-500 max-w-[260px] break-all">
                        {(c.missing || []).length > 0 ? (c.missing || []).join(', ') : '-'}
                      </TableCell>
                    </TableRow>
                  )
                })}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      {/* 额度列检查 */}
      <Card className="glass-card">
        <CardHeader className="pb-3">
          <CardTitle className="text-sm font-medium text-muted-foreground">users 额度列类型</CardTitle>
        </CardHeader>
        <CardContent>
          <div className="grid sm:grid-cols-2 lg:grid-cols-4 gap-3">
            {(data.quota_64bit || []).map(q => (
              <div key={q.column} className={cn(
                'rounded-lg border p-3 flex items-center justify-between',
                q.ok ? 'border-emerald-200 dark:border-emerald-900' : 'border-rose-200 dark:border-rose-900'
              )}>
                <div>
                  <div className="text-xs text-muted-foreground">users.{q.column}</div>
                  <div className="text-sm font-mono font-medium">{q.data_type || 'unknown'}</div>
                </div>
                {q.ok
                  ? <CheckCircle2 className="h-4 w-4 text-emerald-500" />
                  : <AlertTriangle className="h-4 w-4 text-rose-500" />}
              </div>
            ))}
          </div>
        </CardContent>
      </Card>

      {/* 建议 */}
      <Card className="glass-card">
        <CardHeader className="pb-3">
          <CardTitle className="text-sm font-medium text-muted-foreground flex items-center gap-2">
            <Server className="h-4 w-4" />
            升级建议
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-2">
          {(data.recommendations || []).map((r, i) => (
            <div key={i} className="flex items-start gap-2 text-sm">
              <Database className="h-4 w-4 mt-0.5 shrink-0 text-muted-foreground" />
              <span className="leading-relaxed">{r}</span>
            </div>
          ))}
          <p className="text-[11px] text-muted-foreground pt-2 flex items-center gap-1">
            <ExternalLink className="h-3 w-3" />
            对照上游：QuantumNous/new-api v1.0.0-rc.52（model/ 下的 AutoMigrate 表清单）
          </p>
        </CardContent>
      </Card>
    </div>
  )
}
