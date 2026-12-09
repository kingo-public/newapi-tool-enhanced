import { useState, useEffect, useCallback, useMemo } from 'react'
import { useAuth } from '../contexts/AuthContext'
import { useToast } from './Toast'
import {
  MonitorSmartphone, Loader2, RefreshCw, AlertTriangle, Users, ShieldX,
  Clock, ChevronLeft, ChevronRight, Search, Globe, UserX,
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
  active: number
  revoking: number
  revoked: number
  users: number
  stale_active: number
  avg_per_user: number
  by_login_method: { name: string; value: number; count: number }[]
  by_day: { timestamp: number; total: number; revoked: number }[]
  forced_logout_users: number
}

interface SessionRow {
  sid_prefix: string
  user_id: number
  username: string
  user_group: string
  status: string
  login_method: string
  ip: string
  user_agent: string
  created_at: number
  last_active_at: number
  expires_at: number
  revoked_at: number
  revoked_reason: string
  user_auth_version: number
}

interface Anomalies {
  supported: boolean
  reason?: string
  window_days: number
  min_ips: number
  multi_ip_users?: { user_id: number; username: string; ip_count: number; session_count: number; first_seen: number; last_active: number; ips: string[] }[]
  shared_ips?: { ip: string; user_count: number; session_count: number; first_seen: number; last_active: number; usernames: string[] }[]
  revoked_reasons?: { reason: string; cnt: number }[]
  stale_sessions?: { user_id: number; username: string; session_count: number; oldest_active: number; ips: string[] }[]
}

export function RiskSessions() {
  const { token } = useAuth()
  const { showToast } = useToast()
  const apiUrl = import.meta.env.VITE_API_URL || ''

  const [overview, setOverview] = useState<Overview | null>(null)
  const [anomalies, setAnomalies] = useState<Anomalies | null>(null)
  const [rows, setRows] = useState<SessionRow[]>([])
  const [total, setTotal] = useState(0)
  const [days, setDays] = useState(7)
  const [status, setStatus] = useState('all')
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
      if (status !== 'all') query.set('status', status)
      if (keyword.trim()) query.set('keyword', keyword.trim())

      const [ovRes, anRes, listRes] = await Promise.all([
        fetch(`${apiUrl}/api/risk/sessions/overview?days=${days}`, { headers }),
        fetch(`${apiUrl}/api/risk/sessions/anomalies?days=${days}&min_ips=3&limit=20`, { headers }),
        fetch(`${apiUrl}/api/risk/sessions/list?${query.toString()}`, { headers }),
      ])
      const [ov, an, list] = await Promise.all([ovRes.json(), anRes.json(), listRes.json()])
      if (ov.success) setOverview(ov.data)
      if (an.success) setAnomalies(an.data)
      if (list.success) {
        setRows(list.data?.items || [])
        setTotal(Number(list.data?.total || 0))
      }
    } catch (e) {
      showToast('error', e instanceof Error ? e.message : '获取会话数据失败')
    } finally {
      setLoading(false)
      setRefreshing(false)
    }
  }, [apiUrl, headers, days, status, keyword, page, showToast])

  useEffect(() => { void load() }, [load])

  const fmtTs = (ts: number) => {
    if (!ts || ts <= 0) return '-'
    return new Date(ts * 1000).toLocaleString('zh-CN', {
      month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
    })
  }

  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const maxDay = Math.max(...(overview?.by_day || []).map(d => d.total || 0), 1)

  if (loading) {
    return <div className="flex items-center justify-center py-20"><Loader2 className="h-7 w-7 animate-spin text-muted-foreground" /></div>
  }

  if (overview && !overview.supported) {
    return (
      <Card className="glass-card mt-4">
        <CardContent className="py-16 flex flex-col items-center gap-3 text-center">
          <AlertTriangle className="h-9 w-9 text-amber-500" />
          <p className="font-medium">当前数据库不支持会话风控</p>
          <p className="text-sm text-muted-foreground max-w-lg">{overview.reason}</p>
        </CardContent>
      </Card>
    )
  }

  return (
    <div className="mt-4 space-y-4">
      <div className="flex items-center justify-between gap-3 flex-wrap">
        <p className="text-xs text-muted-foreground">
          基于 new-api v1.0.0 的 user_sessions 与 users.auth_version，识别多端登录、共享 IP 与僵尸会话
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

      <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-6 gap-3">
        <StatCard title="会话总数" value={overview?.total || 0} subValue={`人均 ${(overview?.avg_per_user || 0).toFixed(1)}`} icon={MonitorSmartphone} color="blue" variant="compact" />
        <StatCard title="活跃会话" value={overview?.active || 0} icon={ShieldX} color="emerald" variant="compact" />
        <StatCard title="已撤销" value={overview?.revoked || 0} subValue={`撤销中 ${overview?.revoking || 0}`} icon={UserX} color="rose" variant="compact" />
        <StatCard title="登录用户" value={overview?.users || 0} icon={Users} color="indigo" variant="compact" />
        <StatCard title="僵尸会话" value={overview?.stale_active || 0} subValue="7 天未活跃仍有效" icon={Clock} color="amber" variant="compact" />
        <StatCard title="被强制下线用户" value={overview?.forced_logout_users || 0} subValue="auth_version > 1" icon={AlertTriangle} color="purple" variant="compact" />
      </div>

      <div className="grid lg:grid-cols-2 gap-4">
        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-medium text-muted-foreground">登录方式分布</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            {(overview?.by_login_method || []).length === 0 && <p className="text-sm text-muted-foreground py-4 text-center">暂无数据</p>}
            {(overview?.by_login_method || []).map(m => {
              const max = Math.max(...(overview?.by_login_method || []).map(x => x.count || 0), 1)
              return (
                <div key={m.name} className="space-y-1">
                  <div className="flex items-center justify-between text-xs">
                    <span className="font-mono">{m.name}</span>
                    <span className="text-muted-foreground">{m.count}</span>
                  </div>
                  <div className="h-1.5 rounded-full bg-muted overflow-hidden">
                    <div className="h-full bg-primary/70 rounded-full" style={{ width: `${((m.count || 0) / max) * 100}%` }} />
                  </div>
                </div>
              )
            })}
          </CardContent>
        </Card>

        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-medium text-muted-foreground">会话创建趋势</CardTitle>
          </CardHeader>
          <CardContent>
            {(overview?.by_day || []).length === 0 ? (
              <p className="text-sm text-muted-foreground py-8 text-center">暂无趋势数据</p>
            ) : (
              <div className="flex items-end gap-1 h-28">
                {(overview?.by_day || []).map(d => (
                  <div key={d.timestamp} className="flex-1 h-full flex flex-col justify-end items-center gap-1 group relative">
                    <div className="w-full rounded-t bg-primary/30 relative overflow-hidden" style={{ height: `${Math.max(2, (d.total / maxDay) * 100)}%` }}>
                      <div className="absolute bottom-0 left-0 right-0 bg-rose-500/70" style={{ height: `${d.total > 0 ? (d.revoked / d.total) * 100 : 0}%` }} />
                    </div>
                    <span className="text-[9px] text-muted-foreground whitespace-nowrap">
                      {new Date(d.timestamp * 1000).toLocaleDateString('zh-CN', { month: '2-digit', day: '2-digit' })}
                    </span>
                    <div className="absolute bottom-full mb-2 hidden group-hover:block z-20 rounded-md border bg-popover px-2 py-1 text-[11px] shadow-lg whitespace-nowrap">
                      <div>总数 {d.total}</div>
                      <div>撤销 {d.revoked}</div>
                    </div>
                  </div>
                ))}
              </div>
            )}
            <div className="flex items-center gap-4 mt-2 text-[11px] text-muted-foreground">
              <span className="flex items-center gap-1"><span className="w-2.5 h-2.5 rounded-sm bg-primary/30 inline-block" />新建会话</span>
              <span className="flex items-center gap-1"><span className="w-2.5 h-2.5 rounded-sm bg-rose-500/70 inline-block" />已撤销</span>
            </div>
          </CardContent>
        </Card>
      </div>

      <div className="grid lg:grid-cols-2 gap-4">
        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-medium text-muted-foreground flex items-center gap-1.5">
              <Globe className="h-3.5 w-3.5" />多 IP 登录用户（≥3 个 IP）
            </CardTitle>
          </CardHeader>
          <CardContent className="p-0">
            <div className="max-h-64 overflow-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>用户</TableHead>
                    <TableHead className="text-right">IP 数</TableHead>
                    <TableHead className="text-right">会话数</TableHead>
                    <TableHead>IP 列表</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {(anomalies?.multi_ip_users || []).length === 0 && (
                    <TableRow><TableCell colSpan={4} className="text-center text-muted-foreground py-8">未发现</TableCell></TableRow>
                  )}
                  {(anomalies?.multi_ip_users || []).map(u => (
                    <TableRow key={u.user_id}>
                      <TableCell className="text-xs">{u.username || `#${u.user_id}`}</TableCell>
                      <TableCell className="text-right text-xs font-medium text-rose-600">{u.ip_count}</TableCell>
                      <TableCell className="text-right text-xs">{u.session_count}</TableCell>
                      <TableCell className="text-[11px] font-mono text-muted-foreground max-w-[240px] truncate" title={(u.ips || []).join(', ')}>
                        {(u.ips || []).join(', ')}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          </CardContent>
        </Card>

        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-medium text-muted-foreground flex items-center gap-1.5">
              <Users className="h-3.5 w-3.5" />共享登录 IP（多账号同 IP）
            </CardTitle>
          </CardHeader>
          <CardContent className="p-0">
            <div className="max-h-64 overflow-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>IP</TableHead>
                    <TableHead className="text-right">账号数</TableHead>
                    <TableHead className="text-right">会话数</TableHead>
                    <TableHead>账号</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {(anomalies?.shared_ips || []).length === 0 && (
                    <TableRow><TableCell colSpan={4} className="text-center text-muted-foreground py-8">未发现</TableCell></TableRow>
                  )}
                  {(anomalies?.shared_ips || []).map(s => (
                    <TableRow key={s.ip}>
                      <TableCell className="text-xs font-mono">{s.ip}</TableCell>
                      <TableCell className="text-right text-xs font-medium text-amber-600">{s.user_count}</TableCell>
                      <TableCell className="text-right text-xs">{s.session_count}</TableCell>
                      <TableCell className="text-[11px] text-muted-foreground max-w-[200px] truncate" title={(s.usernames || []).join(', ')}>
                        {(s.usernames || []).join(', ')}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          </CardContent>
        </Card>
      </div>

      <div className="grid lg:grid-cols-2 gap-4">
        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-medium text-muted-foreground">会话撤销原因</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            {(anomalies?.revoked_reasons || []).length === 0 && <p className="text-sm text-muted-foreground py-4 text-center">暂无撤销记录</p>}
            {(anomalies?.revoked_reasons || []).map(r => (
              <div key={r.reason} className="flex items-center justify-between text-sm">
                <span className="font-mono text-xs">{r.reason}</span>
                <Badge variant="secondary" className="text-[11px]">{r.cnt}</Badge>
              </div>
            ))}
          </CardContent>
        </Card>

        <Card className="glass-card">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-medium text-muted-foreground">长期未活跃但仍有效的会话</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            {(anomalies?.stale_sessions || []).length === 0 && <p className="text-sm text-muted-foreground py-4 text-center">未发现</p>}
            {(anomalies?.stale_sessions || []).map(s => (
              <div key={s.user_id} className="flex items-center justify-between text-sm">
                <span>{s.username || `#${s.user_id}`}</span>
                <span className="text-xs text-muted-foreground">
                  {s.session_count} 个会话 · 最早活跃 {fmtTs(s.oldest_active)}
                </span>
              </div>
            ))}
          </CardContent>
        </Card>
      </div>

      <Card className="glass-card">
        <CardHeader className="pb-3">
          <div className="flex items-center justify-between gap-3 flex-wrap">
            <CardTitle className="text-sm font-medium text-muted-foreground">会话列表</CardTitle>
            <div className="flex items-center gap-2">
              <div className="relative">
                <Search className="absolute left-2 top-1/2 -translate-y-1/2 h-3.5 w-3.5 text-muted-foreground" />
                <Input value={keyword} onChange={e => { setKeyword(e.target.value); setPage(1) }}
                  placeholder="用户名 / IP / UA" className="pl-7 h-8 w-48 text-xs" />
              </div>
              <Select value={status} onChange={e => { setStatus(e.target.value); setPage(1) }} className="h-8 w-28 text-xs">
                <option value="all">全部状态</option>
                <option value="active">active</option>
                <option value="revoking">revoking</option>
                <option value="revoked">revoked</option>
              </Select>
            </div>
          </div>
        </CardHeader>
        <CardContent>
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>SID</TableHead>
                  <TableHead>用户</TableHead>
                  <TableHead>状态</TableHead>
                  <TableHead>登录方式</TableHead>
                  <TableHead>IP</TableHead>
                  <TableHead>User-Agent</TableHead>
                  <TableHead>创建</TableHead>
                  <TableHead>最后活跃</TableHead>
                  <TableHead>撤销原因</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.length === 0 && (
                  <TableRow><TableCell colSpan={9} className="text-center text-muted-foreground py-8">暂无会话</TableCell></TableRow>
                )}
                {rows.map(r => (
                  <TableRow key={r.sid_prefix + r.created_at}>
                    <TableCell className="font-mono text-[11px] text-muted-foreground">{r.sid_prefix}</TableCell>
                    <TableCell className="text-xs">
                      <div>{r.username || `#${r.user_id}`}</div>
                      {r.user_group && <div className="text-[10px] text-muted-foreground">{r.user_group}</div>}
                    </TableCell>
                    <TableCell>
                      <span className={cn('px-2 py-0.5 rounded-full text-[11px] font-medium',
                        r.status === 'active' ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300'
                          : r.status === 'revoked' ? 'bg-rose-50 text-rose-700 dark:bg-rose-950 dark:text-rose-300'
                            : 'bg-amber-50 text-amber-700 dark:bg-amber-950 dark:text-amber-300')}>
                        {r.status}
                      </span>
                    </TableCell>
                    <TableCell className="text-xs font-mono">{r.login_method || '-'}</TableCell>
                    <TableCell className="text-xs font-mono">{r.ip || '-'}</TableCell>
                    <TableCell className="text-[11px] text-muted-foreground max-w-[180px] truncate" title={r.user_agent}>{r.user_agent || '-'}</TableCell>
                    <TableCell className="text-xs whitespace-nowrap">{fmtTs(r.created_at)}</TableCell>
                    <TableCell className="text-xs whitespace-nowrap">{fmtTs(r.last_active_at)}</TableCell>
                    <TableCell className="text-[11px] text-muted-foreground">{r.revoked_reason || '-'}</TableCell>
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
