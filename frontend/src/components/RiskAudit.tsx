import { useState, useEffect, useCallback, useMemo } from 'react'
import { useAuth } from '../contexts/AuthContext'
import { useToast } from './Toast'
import {
  ScrollText, Loader2, RefreshCw, AlertTriangle, ShieldAlert, ChevronLeft, ChevronRight, Search, Ban, KeyRound,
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
  window_days: number
  total: number
  success: number
  failed: number
  failure_rate: number
  users: number
  unique_ips: number
  by_category: { name: string; count: number }[]
  by_action: { name: string; count: number }[]
  by_auth_method: { name: string; count: number }[]
  by_day: { timestamp: number; total: number; failed: number }[]
  top_users: { user_id: number; username: string; cnt: number; failed: number }[]
  top_ips: { ip: string; cnt: number; users: number }[]
}

interface AuditRow {
  id: number
  event_id: string
  user_id: number
  username: string
  actor_role: number
  created_at: number
  category: string
  action: string
  token_ref: string
  auth_method: string
  ip: string
  user_agent: string
  method: string
  route: string
  status: number
  success: boolean
  request_id: string
  content: string
}

interface SecurityEvents {
  supported: boolean
  reason?: string
  window_days: number
  login_failures_by_user?: { user_id: number; username: string; failures: number; ip_count: number; last_at: number }[]
  login_failures_by_ip?: { ip: string; failures: number; user_count: number; last_at: number }[]
  high_failure_actors?: { user_id: number; username: string; total: number; failed: number; failure_rate: number }[]
  sensitive_operations?: { id: number; user_id: number; username: string; created_at: number; category: string; action: string; method: string; route: string; status: number; success: boolean; ip: string; content: string }[]
  access_token_events?: { action: string; cnt: number; failed: number }[]
}

export function RiskAudit() {
  const { token } = useAuth()
  const { showToast } = useToast()
  const apiUrl = import.meta.env.VITE_API_URL || ''

  const [overview, setOverview] = useState<Overview | null>(null)
  const [events, setEvents] = useState<SecurityEvents | null>(null)
  const [rows, setRows] = useState<AuditRow[]>([])
  const [total, setTotal] = useState(0)
  const [days, setDays] = useState(7)
  const [category, setCategory] = useState('all')
  const [onlyFailed, setOnlyFailed] = useState(false)
  const [keyword, setKeyword] = useState('')
  const [page, setPage] = useState(1)
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const pageSize = 20

  const headers = useMemo(() => ({
    'Content-Type': 'application/json',
    'Authorization': `Bearer ${token}`,
  }), [token])

  const load = useCallback(async () => {
    try {
      const query = new URLSearchParams({ page: String(page), page_size: String(pageSize) })
      // 与概览保持同一时间窗口口径
      query.set('start_time', String(Math.floor(Date.now() / 1000) - days * 86400))
      if (category !== 'all') query.set('category', category)
      if (onlyFailed) query.set('only_failed', 'true')
      if (keyword.trim()) query.set('keyword', keyword.trim())

      const [ovRes, evRes, listRes] = await Promise.all([
        fetch(`${apiUrl}/api/risk/audit/overview?days=${days}`, { headers }),
        fetch(`${apiUrl}/api/risk/audit/security-events?days=${days}&limit=20`, { headers }),
        fetch(`${apiUrl}/api/risk/audit/list?${query.toString()}`, { headers }),
      ])
      const [ov, ev, list] = await Promise.all([ovRes.json(), evRes.json(), listRes.json()])
      if (ov.success) setOverview(ov.data)
      if (ev.success) setEvents(ev.data)
      if (list.success) {
        setRows(list.data?.items || [])
        setTotal(Number(list.data?.total || 0))
      }
    } catch (e) {
      showToast('error', e instanceof Error ? e.message : '获取审计数据失败')
    } finally {
      setLoading(false)
      setRefreshing(false)
    }
  }, [apiUrl, headers, days, category, onlyFailed, keyword, page, showToast])

  useEffect(() => { void load() }, [load])

  const fmtTs = (ts: number) => {
    if (!ts || ts <= 0) return '-'
    return new Date(ts * 1000).toLocaleString('zh-CN', {
      month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
    })
  }

  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const maxDay = Math.max(...(overview?.by_day || []).map(d => d.total || 0), 1)

  const categoryColor = (c: string) => {
    switch (c) {
      case 'login': return 'bg-blue-50 text-blue-700 dark:bg-blue-950 dark:text-blue-300'
      case 'security': return 'bg-rose-50 text-rose-700 dark:bg-rose-950 dark:text-rose-300'
      case 'operation': return 'bg-amber-50 text-amber-700 dark:bg-amber-950 dark:text-amber-300'
      case 'access_token': return 'bg-purple-50 text-purple-700 dark:bg-purple-950 dark:text-purple-300'
      default: return 'bg-muted text-muted-foreground'
    }
  }

  if (loading) {
    return <div className="flex items-center justify-center py-20"><Loader2 className="h-7 w-7 animate-spin text-muted-foreground" /></div>
  }

  if (overview && !overview.supported) {
    return (
      <Card className="glass-card mt-4">
        <CardContent className="py-16 flex flex-col items-center gap-3 text-center">
          <AlertTriangle className="h-9 w-9 text-amber-500" />
          <p className="font-medium">当前数据库不支持操作审计风控</p>
          <p className="text-sm text-muted-foreground max-w-lg">{overview.reason}</p>
          <p className="text-xs text-muted-foreground">audit_logs 与 logs 同库（LOG_DB），若配置了独立日志库请确认已升级到 new-api v1.0.0。</p>
        </CardContent>
      </Card>
    )
  }

  return (
    <div className="mt-4 space-y-4">
      <div className="flex items-center justify-between gap-3 flex-wrap">
        <p className="text-xs text-muted-foreground">
          读取 new-api v1.0.0 的 audit_logs（日志库），聚焦登录失败、敏感操作与高失败率操作者
        </p>
        <div className="flex items-center gap-2">
          <Select value={String(days)} onChange={e => { setDays(Number(e.target.value)); setPage(1) }} className="h-8 w-28 text-xs">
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

      <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-5 gap-3">
        <StatCard title="审计事件" value={overview?.total || 0} icon={ScrollText} color="blue" variant="compact" />
        <StatCard title="失败事件" value={overview?.failed || 0} subValue={`成功 ${overview?.success || 0}`} icon={Ban} color="rose" variant="compact" />
        <StatCard title="失败率" value={`${(overview?.failure_rate || 0).toFixed(1)}%`} icon={ShieldAlert} color="amber" variant="compact" />
        <StatCard title="涉及用户" value={overview?.users || 0} icon={ScrollText} color="indigo" variant="compact" />
        <StatCard title="涉及 IP" value={overview?.unique_ips || 0} icon={ScrollText} color="teal" variant="compact" />
      </div>

      <div className="grid lg:grid-cols-2 gap-4">
        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-medium text-muted-foreground">事件分类</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            {(overview?.by_category || []).length === 0 && <p className="text-sm text-muted-foreground py-4 text-center">暂无数据</p>}
            {(overview?.by_category || []).map(c => {
              const max = Math.max(...(overview?.by_category || []).map(x => x.count || 0), 1)
              return (
                <div key={c.name} className="space-y-1">
                  <div className="flex items-center justify-between text-xs">
                    <span className={cn('px-2 py-0.5 rounded-full text-[11px] font-medium', categoryColor(c.name))}>{c.name}</span>
                    <span className="text-muted-foreground">{c.count}</span>
                  </div>
                  <div className="h-1.5 rounded-full bg-muted overflow-hidden">
                    <div className="h-full bg-primary/70 rounded-full" style={{ width: `${((c.count || 0) / max) * 100}%` }} />
                  </div>
                </div>
              )
            })}
          </CardContent>
        </Card>

        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-medium text-muted-foreground">事件趋势</CardTitle>
          </CardHeader>
          <CardContent>
            {(overview?.by_day || []).length === 0 ? (
              <p className="text-sm text-muted-foreground py-8 text-center">暂无趋势数据</p>
            ) : (
              <div className="flex items-end gap-1 h-28">
                {(overview?.by_day || []).map(d => (
                  <div key={d.timestamp} className="flex-1 h-full flex flex-col justify-end items-center gap-1 group relative">
                    <div className="w-full rounded-t bg-primary/30 relative overflow-hidden" style={{ height: `${Math.max(2, (d.total / maxDay) * 100)}%` }}>
                      <div className="absolute bottom-0 left-0 right-0 bg-rose-500/70" style={{ height: `${d.total > 0 ? (d.failed / d.total) * 100 : 0}%` }} />
                    </div>
                    <span className="text-[9px] text-muted-foreground whitespace-nowrap">
                      {new Date(d.timestamp * 1000).toLocaleDateString('zh-CN', { month: '2-digit', day: '2-digit' })}
                    </span>
                    <div className="absolute bottom-full mb-2 hidden group-hover:block z-20 rounded-md border bg-popover px-2 py-1 text-[11px] shadow-lg whitespace-nowrap">
                      <div>总数 {d.total}</div>
                      <div>失败 {d.failed}</div>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      <div className="grid lg:grid-cols-3 gap-4">
        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-medium text-muted-foreground flex items-center gap-1.5">
              <KeyRound className="h-3.5 w-3.5" />登录失败（按用户）
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            {(events?.login_failures_by_user || []).length === 0 && <p className="text-sm text-muted-foreground py-4 text-center">未发现</p>}
            {(events?.login_failures_by_user || []).map(u => (
              <div key={u.user_id} className="flex items-center justify-between text-sm">
                <span className="text-xs">{u.username || `#${u.user_id}`}</span>
                <span className="text-xs text-rose-600 font-medium">{u.failures} 次 / {u.ip_count} IP</span>
              </div>
            ))}
          </CardContent>
        </Card>

        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-medium text-muted-foreground flex items-center gap-1.5">
              <Ban className="h-3.5 w-3.5" />登录失败（按 IP）
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            {(events?.login_failures_by_ip || []).length === 0 && <p className="text-sm text-muted-foreground py-4 text-center">未发现</p>}
            {(events?.login_failures_by_ip || []).map(i => (
              <div key={i.ip} className="flex items-center justify-between text-sm">
                <span className="text-xs font-mono">{i.ip}</span>
                <span className="text-xs text-amber-600 font-medium">{i.failures} 次 / {i.user_count} 账号</span>
              </div>
            ))}
          </CardContent>
        </Card>

        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-medium text-muted-foreground">高失败率操作者</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            {(events?.high_failure_actors || []).length === 0 && <p className="text-sm text-muted-foreground py-4 text-center">未发现</p>}
            {(events?.high_failure_actors || []).map(a => (
              <div key={a.user_id} className="flex items-center justify-between text-sm">
                <span className="text-xs">{a.username || `#${a.user_id}`}</span>
                <span className="text-xs text-muted-foreground">
                  {(a.failure_rate * 100).toFixed(0)}% · {a.failed}/{a.total}
                </span>
              </div>
            ))}
          </CardContent>
        </Card>
      </div>

      {(events?.sensitive_operations || []).length > 0 && (
        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-medium text-muted-foreground">敏感操作（operation / security）</CardTitle>
          </CardHeader>
          <CardContent className="p-0">
            <div className="max-h-64 overflow-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>时间</TableHead>
                    <TableHead>用户</TableHead>
                    <TableHead>分类</TableHead>
                    <TableHead>动作</TableHead>
                    <TableHead>路由</TableHead>
                    <TableHead>IP</TableHead>
                    <TableHead>结果</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {(events?.sensitive_operations || []).map(op => (
                    <TableRow key={op.id}>
                      <TableCell className="text-xs whitespace-nowrap">{fmtTs(op.created_at)}</TableCell>
                      <TableCell className="text-xs">{op.username || `#${op.user_id}`}</TableCell>
                      <TableCell>
                        <span className={cn('px-2 py-0.5 rounded-full text-[11px]', categoryColor(op.category))}>{op.category}</span>
                      </TableCell>
                      <TableCell className="text-xs font-mono">{op.action}</TableCell>
                      <TableCell className="text-[11px] font-mono text-muted-foreground">{op.method} {op.route}</TableCell>
                      <TableCell className="text-xs font-mono">{op.ip}</TableCell>
                      <TableCell>
                        <Badge variant={op.success ? 'success' : 'destructive'} className="text-[10px]">{op.status}</Badge>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          </CardContent>
        </Card>
      )}

      <Card className="glass-card">
        <CardHeader className="pb-3">
          <div className="flex items-center justify-between gap-3 flex-wrap">
            <CardTitle className="text-sm font-medium text-muted-foreground">审计事件列表</CardTitle>
            <div className="flex items-center gap-2 flex-wrap">
              <div className="relative">
                <Search className="absolute left-2 top-1/2 -translate-y-1/2 h-3.5 w-3.5 text-muted-foreground" />
                <Input value={keyword} onChange={e => { setKeyword(e.target.value); setPage(1) }}
                  placeholder="用户名 / IP / 路由 / 动作" className="pl-7 h-8 w-56 text-xs" />
              </div>
              <Select value={category} onChange={e => { setCategory(e.target.value); setPage(1) }} className="h-8 w-32 text-xs">
                <option value="all">全部分类</option>
                <option value="login">login</option>
                <option value="security">security</option>
                <option value="operation">operation</option>
                <option value="access_token">access_token</option>
              </Select>
              <Button variant={onlyFailed ? 'default' : 'outline'} size="sm" className="h-8 text-xs"
                onClick={() => { setOnlyFailed(v => !v); setPage(1) }}>
                只看失败
              </Button>
            </div>
          </div>
        </CardHeader>
        <CardContent>
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>时间</TableHead>
                  <TableHead>用户</TableHead>
                  <TableHead>分类</TableHead>
                  <TableHead>动作</TableHead>
                  <TableHead>路由</TableHead>
                  <TableHead>IP</TableHead>
                  <TableHead>状态</TableHead>
                  <TableHead>内容</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.length === 0 && (
                  <TableRow><TableCell colSpan={8} className="text-center text-muted-foreground py-8">暂无审计事件</TableCell></TableRow>
                )}
                {rows.map(r => (
                  <TableRow key={r.id}>
                    <TableCell className="text-xs whitespace-nowrap">{fmtTs(r.created_at)}</TableCell>
                    <TableCell className="text-xs">{r.username || `#${r.user_id}`}</TableCell>
                    <TableCell>
                      <span className={cn('px-2 py-0.5 rounded-full text-[11px]', categoryColor(r.category))}>{r.category || '-'}</span>
                    </TableCell>
                    <TableCell className="text-xs font-mono">{r.action}</TableCell>
                    <TableCell className="text-[11px] font-mono text-muted-foreground max-w-[220px] truncate" title={`${r.method} ${r.route}`}>
                      {r.method} {r.route}
                    </TableCell>
                    <TableCell className="text-xs font-mono">{r.ip || '-'}</TableCell>
                    <TableCell>
                      <Badge variant={r.success ? 'success' : 'destructive'} className="text-[10px]">{r.status}</Badge>
                    </TableCell>
                    <TableCell className="text-[11px] text-muted-foreground max-w-[240px] truncate" title={r.content}>{r.content || '-'}</TableCell>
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
    </div>
  )
}
