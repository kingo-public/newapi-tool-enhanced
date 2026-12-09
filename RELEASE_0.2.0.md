# NewAPI-Tool v0.2.0 变更说明

> 目标：适配 **QuantumNous/new-api v1.0.0-rc.52**（2026-11-27 发布），并补齐订阅、缓存成本、请求追踪三类运营能力。
> 本版本不修改 new-api 源码，不改变其表结构，全部通过旁路只读查询实现。

## 一、兼容性修复（针对 rc.5x 结构变化）

| # | 问题 | 影响 | 修复 |
|---|---|---|---|
| 1 | `logs.channel_name` 在 rc.5x 变为只读虚拟字段（`gorm:"->"`），AutoMigrate 不再建列 | 风险中心「近期日志」「渠道排行」在全新库上会 `no such column` 直接 500 | 新增 `internal/service/log_schema.go`：按列探测决定 SQL 表达式，缺列时取空串并从主库 `channels.name` 按 `channel_id` 回填（风险中心 + 请求追踪均覆盖） |
| 2 | `information_schema` 在 MySQL 下返回大写列名（`TABLE_NAME`） | 结构探测结果为空，所有新模块误判「不支持」 | 查询显式 `AS table_name/column_name/data_type` 别名 |
| 3 | `is_stream` / `unlimited_quota` 在 PostgreSQL 是 `boolean` | `COALESCE(col, 0)` 在 PG 触发类型错误 | 去掉对布尔列的 `COALESCE`，交给 Go 侧 `toBool` 归一化 |
| 4 | `CAST(channel_id AS CHAR)` 在 PG 会截断为 1 字符 | 渠道维度下钻 key 变成首字符 | 直接返回数值列，由 Go 侧统一转字符串 |
| 5 | DECIMAL/NUMERIC 价格列在不同驱动下返回 `[]byte` / `string` | `toFloat64` 返回 0，MRR/收入全部为 0 | `toFloat64` 增加 `[]byte` / `string` 解析（`%g`） |
| 6 | 老库缺少 `quota_data.cache_read_tokens`、`logs.request_id` 等新列 | 新模块查询报错 | 全部新查询先做结构探测，缺列返回 `supported=false` + 具体原因 |
| 7 | 32 位额度列（`int`/`integer`） | new-api v1.0.0 启动时会被 `ensureUserQuotaColumns` 拒绝 | 兼容状态页检查 `quota`/`used_quota`/`aff_quota`/`aff_history` 的 `data_type`，给出迁移建议 |

## 二、新增功能

### 1. 订阅中心（`/subscriptions`）

- 读取 `subscription_plans` / `user_subscriptions` / `subscription_orders`
- 指标：MRR、ARR、活跃订阅、订阅用户数、近 30 天收入、额度使用率
- 套餐表：价格、周期、额度、重置周期、升降级分组、余额支付、额度溢出、Stripe/Creem/Waffo 商品 ID、活跃订阅数、月折算价值
- 用户订阅：额度使用率进度条、到期剩余天数、来源、分组变更快照
- 订单：状态、支付方式、支付渠道（`payment_provider`）、交易号
- 收入趋势：近 30 天按天柱状图
- MRR 口径：套餐价格按「30 天/月」折算（年付 ÷12、日付 ×30、自定义秒数按比例），可手工复算

### 2. 缓存成本洞察（`/cache-insights`）

- 基于 `quota_data.cache_read_tokens` / `cache_creation_tokens`
- 总览：缓存命中率、读写 token、总 token、消耗额度、估算节省额度与占比、活跃模型
- 维度下钻：模型 / 渠道 / 分组 / 节点 / 用户
- 按天趋势：总 token 与命中部分双色柱状
- 估算节省：`cache_read_tokens × ModelRatio × (1 − CacheRatio)`，倍率读取 `options` 表的 `ModelRatio` / `CacheRatio`，缺省 1 / 0.1

### 3. 请求追踪（`/api/request-trace/*`）

- 按 `request_id`、`upstream_request_id` 或 `log_id` 追踪
- 同一 `request_id` 的多条日志（重试 / 跨渠道）自动聚合成时间线
- 关联上下文：用户（额度、分组、请求数）、令牌（剩余额度、是否无限、过期时间）、渠道（类型、状态、优先级、权重）
- 解析 `logs.other` JSON（`cache_tokens`、`cache_write_tokens` 等）
- 最近日志列表支持按用户、模型、IP、错误、时间范围筛选

### 4. 版本与结构兼容（`/system` → `GET /api/system/compat`）

- 上游版本：读取 `NEWAPI_BASEURL/api/status`（兼容 `{success,data}` 与扁平两种返回）
- 结构快照：表数量、探测时间、探测错误
- 能力矩阵：19 项能力逐项标注 `full` / `partial` / `missing`，列出依赖与缺失项
- 64 位额度检查：逐列给出 `data_type` 与位宽判定
- 升级建议：不可达上游、32 位额度、缺表缺列、探测权限问题分别给出可执行建议

### 5. 风控中心增强（v1.0.0 新表驱动）

#### 5.1 会话风控（`/risk/sessions`）

- 数据源：`user_sessions`（主库）+ `users.auth_version`
- 总览：会话总数/活跃/撤销中/已撤销、登录用户、7 天未活跃僵尸会话、人均会话数、强制下线用户数
- 分布：按 `login_method`、按天新建与撤销趋势
- 异常：单账号多 IP（阈值可调）、共享登录 IP（多账号同 IP）、撤销原因 Top、长期未活跃仍有效的会话
- 列表：分页 + 状态/关键词筛选；`sid` 仅返回前 8 位，避免会话标识泄露

#### 5.2 操作审计（`/risk/audit`）

- 数据源：日志库 `audit_logs`（与 `logs` 同属 `LOG_DB`，支持独立日志库部署）
- 总览：事件量、成功/失败、失败率、涉及用户与 IP、分类分布、动作 Top20、认证方式分布、按天趋势、Top 用户/IP
- 安全事件：登录失败按用户/按 IP、高失败率操作者（≥5 事件且失败率≥50%）、敏感操作（`operation` / `security`）、访问令牌事件
- 列表：分页 + 分类/动作/用户/IP/关键词/只看失败筛选

#### 5.3 请求异常（`/risk/anomalies`）

- 重试风暴：按 `logs.request_id` 聚合，输出日志数、失败数、跨渠道数、时间跨度、消耗额度
- 渠道失败集中：窗口内按 `channel_id` 统计失败率与平均耗时，渠道名从主库回填
- 缓存只写不读：`quota_data` 中 `cache_creation_tokens > 0` 且 `cache_read_tokens = 0` 的模型

#### 5.4 风险评分（`/risk/score`）

把分散信号收敛成可解释的分数，替代「人工看多个页面再判断」：

| 规则 | 权重 | 数据源 | 命中条件 |
|---|---|---|---|
| 多 IP 访问 | 20 | logs | 窗口内 IP ≥ 5 |
| IP 爆发 | 10 | logs | IP ≥ 10（叠加） |
| 共享登录 IP | 15 | user_sessions | 与其它账号共用登录 IP |
| 令牌轮换 | 10 | logs | 令牌 ≥ 5 且平均每令牌请求 ≤ 10 |
| 高失败率 | 10 | logs | 失败率 ≥ 30% 且请求 ≥ 50 |
| 重试风暴 | 10 | logs | 同 request_id 多次调用 |
| 额度突增 | 15 | logs | 当前窗口 ≥ 上一窗口 3 倍且 ≥ 100000 |
| 夜间集中 | 10 | logs | 本地 0-6 点请求占比 ≥ 50% 且请求 ≥ 50 |
| 新号高消耗 | 20 | users | 注册 ≤ 3 天且消耗 ≥ 100000 |
| 登录失败 | 15 | audit_logs | 窗口内失败 ≥ 5 |
| 缓存只写不读 | 5 | quota_data | 写缓存 ≥ 1000 且命中为 0 |

- 总分封顶 100，等级：≥60 高危 / ≥35 中危 / ≥15 低危
- 每条命中返回 `evidence`（如「失败率 42.4%（28/66）」），前端详情弹窗逐条展示
- 端点：`GET /api/risk/score/users`（窗口/等级/最低分/分页）、`/user/:id`、`/rules`、`/export`（CSV，带 BOM）
- 自动排除面板白名单用户；夜间时段按 `TIMEZONE` 配置换算本地时间
- 只做只读评估，不自动封禁（处置仍由 AI 封禁 / 人工确认执行）

#### 5.5 处置工单与阈值持久化（`/risk/workflow`）

把评分从「看一眼」推进到「可跟踪的处置流程」：

- **阈值持久化**：12 项阈值（多 IP、IP 爆发、令牌轮换、失败率、最小样本、重试风暴、额度突增倍数/下限、夜间占比、新号天数、登录失败、缓存写入）可在线修改，评分与规则清单立即按新阈值渲染
- **定时扫描**：`StartRiskWorkflowScheduler` 每 60 秒检查一次，到期后按配置窗口扫描；可在页面关闭自动扫描或手动「立即扫描」（`force=true` 忽略开关）
- **工单去重**：`ticket_key = user:{id}:{window}`；冷却期内同一用户不重复开单；已处置/已忽略的工单在冷却期内也不重开
- **处置流**：`open → acked → resolved / ignored`，记录备注、处理人、首次/最近命中时间与命中次数
- **统计**：待处理、高危待处理、今日新增、处置率、按状态/等级分布
- **存储隔离**：SQLite `DATA_DIR/risk-workflow.db`（`risk_tickets` + `risk_workflow_config`），完全不触碰 new-api 表；并发扫描由进程内互斥锁保护

### 6. 后端新增探测包 `internal/compat`

- `Detect(m)`：MySQL / PostgreSQL / SQLite 三套方言的整库表+列+类型快照，按连接缓存 3 分钟
- `DetectManager(m)`：支持独立日志库（`LOG_SQL_DSN`）单独探测
- `ProbeUpstream(baseURL)`：上游版本探测，缓存 30 秒
- `Invalidate()` / `InvalidateUpstream()`：手动刷新（兼容页「重新探测」）

## 三、API 变更

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/subscriptions/overview` | 订阅总览（MRR/ARR/收入/状态分布/支付渠道） |
| GET | `/api/subscriptions/plans` | 套餐列表 |
| GET | `/api/subscriptions/list` | 用户订阅分页（status/plan_id/user_id/keyword/时间） |
| GET | `/api/subscriptions/orders` | 订单分页 |
| GET | `/api/subscriptions/revenue-trend` | 收入趋势（days/granularity） |
| GET | `/api/cache-insights/overview` | 缓存总览 |
| GET | `/api/cache-insights/breakdown` | 维度下钻（model/channel/group/node/user） |
| GET | `/api/cache-insights/trend` | 缓存趋势 |
| GET | `/api/request-trace/search` | 单请求追踪 |
| GET | `/api/request-trace/recent` | 最近带 request_id 的日志 |
| GET | `/api/system/compat` | 版本与结构兼容（`?refresh=true` 强制重探） |
| POST | `/api/system/compat/refresh` | 同上，POST 形式 |
| GET | `/api/risk/sessions/overview` | 会话风控总览 |
| GET | `/api/risk/sessions/list` | 会话分页列表 |
| GET | `/api/risk/sessions/anomalies` | 多 IP / 共享 IP / 撤销原因 / 僵尸会话 |
| GET | `/api/risk/audit/overview` | 审计总览与分布 |
| GET | `/api/risk/audit/list` | 审计事件分页 |
| GET | `/api/risk/audit/security-events` | 登录失败、高失败率操作者、敏感操作 |
| GET | `/api/risk/anomalies/retry-storms` | 重试风暴 |
| GET | `/api/risk/anomalies/channel-failures` | 渠道失败率 |
| GET | `/api/risk/anomalies/cache-anomalies` | 缓存只写不读 |
| GET | `/api/risk/score/users` | 风险评分榜（window / level / min_score） |
| GET | `/api/risk/score/user/:id` | 单用户评分明细与证据 |
| GET | `/api/risk/score/rules` | 规则清单、权重与等级阈值 |
| GET | `/api/risk/score/export` | 评分 CSV 导出 |
| GET/POST | `/api/risk/workflow/config` | 读取/保存扫描配置与阈值 |
| POST | `/api/risk/workflow/scan` | 立即扫描（`force=true` 忽略开关） |
| GET | `/api/risk/workflow/tickets` | 工单分页（status/level/keyword） |
| POST | `/api/risk/workflow/tickets/:id` | 更新状态/备注/处理人 |
| GET | `/api/risk/workflow/stats` | 工单统计与处置率 |

`/api/health` 的 `version` 字段同步为 `0.2.0`。

## 四、验证记录

环境：MySQL 8.4.11、PostgreSQL 16（含「旧库 → rc.52 结构升级」两种场景）、Chromium 无头渲染。

| 验证项 | 结果 |
|---|---|
| `go build ./...` / `go vet ./...` | 通过 |
| `go test ./...` | 通过（新增 19 个用例：折算口径、订阅汇总、分页、缓存命中率、追踪聚合、能力矩阵、64 位判定、上游解析、handler 端到端） |
| MySQL 真实库 | 订阅 MRR `$55` / ARR `$660` / 收入 `$360`；缓存命中率 `50.5%`；追踪 2 条重试链正确 |
| PostgreSQL 旧库（无缓存列、无 upstream 列） | 订阅正常；缓存洞察返回 `supported=false` 并给出原因；追踪走 `logs.channel_name` 正常 |
| PostgreSQL 升级到 rc.52 后 | 能力矩阵 `full 14 / partial 1 / missing 4`；passkey 因 `aa_guid`→`aaguid` 正确判定 `partial` |
| `logs` 无 `channel_name` | 渠道名从主库回填正确（openai-main / claude-main） |
| 上游 `/api/status` | 正确解析 `v1.0.0-rc.52` |
| 前端 `tsc --noEmit` + `vite build` | 通过 |
| 无头浏览器四页渲染 | 无 console error，无 NaN/undefined 展示 |
| 风控·会话（MySQL） | 7 会话/5 活跃/2 撤销/3 用户；单账号 3 IP、3 组共享 IP、撤销原因与僵尸会话全部命中 |
| 风控·审计（MySQL） | 9 事件/5 失败/55.6%；登录失败按用户与 IP 聚合正确，敏感操作 3 条、令牌事件 2 条 |
| 风控·异常（MySQL） | `req-storm` 4 条日志/3 失败/跨 2 渠道/50s 跨度；渠道失败率 75% 与 20% 排序正确；`o1-preview` 只写不读命中 |
| 风控·前端渲染 | 会话风控/操作审计/异常检测三页无 console error，列表与概览时间窗口一致 |
| 风控·评分（MySQL） | alice 100 分高危（7 项命中：7 IP/共享 IP/42.4% 失败/重试风暴/60.6% 夜间/新号 1 天/6 次登录失败），bob 15 分低危（共享 IP），carol 正常；CSV 表头与 BOM 正确 |
| 风控·评分详情 | 单用户接口与列表分数一致，11 条规则元数据完整，详情弹窗逐条展示证据 |
| 风控·工单（MySQL） | 首次扫描 `created=1`（alice 100 分）；冷却期内重扫 `skipped=1`；处置后 `resolved`、处置率 100%；把冷却设为 0 后重扫正确重开（`updated=1`） |
| 风控·阈值持久化 | 保存 `min_score=60`、`multi_ip=4`、`failure_rate=20` 后重读一致，规则清单同步渲染新阈值 |
| 风控·工单前端 | `/risk/workflow` 渲染零 console error，配置面板 12 项阈值可编辑，工单状态流转与统计卡正确 |

## 五、升级步骤

1. 更新镜像或代码后重启中间件（无需重启 new-api）。
2. 打开「兼容状态」页，点「重新探测」，确认：
   - 上游版本与线上一致；
   - 64 位额度为「符合要求」；
   - 需要的模块为「完整支持」。
3. 订阅 / 缓存洞察首次打开若显示「不支持」，按页面提示检查对应表或列是否存在。
4. 缓存洞察依赖 new-api 开启「数据看板导出」（`DATA_EXPORT`），否则 `quota_data` 无数据。

## 六、已知边界

- 订阅 MRR 采用固定 30 天/月折算，跨币种不做汇率换算（按币种分别汇总，指标卡取金额最大的币种）。
- 缓存节省为估算值，未考虑分组倍率（`group_ratio`）与阶梯计价。
- `perf_metrics`、`task_plugins` 等新表目前仅做能力探测，未提供独立页面。
- 操作审计的时间窗口按 `created_at` 过滤；若 `audit_logs` 未建索引，大表首查可能较慢（建议在 `created_at` 上建索引，new-api 默认已有 `idx_audit_time_event`）。
- ClickHouse 日志库不做结构探测，按 new-api 固定 DDL 假定 `request_id` / `upstream_request_id` 存在。
