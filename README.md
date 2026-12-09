感谢 Linux Do社区！
<p align="center">
  <img src="./docs/images/banner.svg" alt="newapi-tool banner" width="100%" />
</p>

<p align="center">
  <img alt="Docs" src="https://img.shields.io/badge/docs-%E4%B8%AD%E6%96%87-E05243?style=for-the-badge" />
  <img alt="Go" src="https://img.shields.io/badge/Go-1.25.6-00ADD8?style=for-the-badge&logo=go&logoColor=white" />
  <img alt="Gin" src="https://img.shields.io/badge/Gin-1.11-008ECF?style=for-the-badge" />
  <img alt="React" src="https://img.shields.io/badge/React-19-61DAFB?style=for-the-badge&logo=react&logoColor=111827" />
  <img alt="Vite" src="https://img.shields.io/badge/Vite-8-646CFF?style=for-the-badge&logo=vite&logoColor=white" />
  <img alt="Database" src="https://img.shields.io/badge/DB-PostgreSQL%20%7C%20MySQL-4169E1?style=for-the-badge&logo=postgresql&logoColor=white" />
  <img alt="Redis" src="https://img.shields.io/badge/Cache-Redis%20%7C%20Memory-DC382D?style=for-the-badge&logo=redis&logoColor=white" />
  <img alt="Docker" src="https://img.shields.io/badge/Docker-Ready-2496ED?style=for-the-badge&logo=docker&logoColor=white" />
  <img alt="Port" src="https://img.shields.io/badge/Port-1145-0EA5E9?style=for-the-badge" />
</p>

# NewAPI-Tool Enhanced | NewAPI 增强管理中间件（二开版）

> **本项目是 [james-6-23/new_api_tools](https://github.com/james-6-23/new_api_tools) 的 MIT 二开分支**，面向 new-api `v1.0.0-rc.52` 补齐了兼容层，并新增订阅中心、缓存成本洞察、请求追踪、版本兼容矩阵，以及「会话风控 / 操作审计 / 请求异常 / 风险评分 / 处置工单」组成的风控闭环。
>
> - 上游基线：`james-6-23/new_api_tools`（README 声明 MIT）
> - 本分支版本：`v0.2.0`，变更明细见 [RELEASE_0.2.0.md](./RELEASE_0.2.0.md)
> - 许可：MIT（见 [LICENSE](./LICENSE)），保留上游版权声明
> - 与上游 new-api 的关系：本工具是**独立旁路进程**，不包含也不修改 new-api 源码；new-api 自身为 AGPL-3.0，其义务不受本项目 MIT 影响

**NewAPI-Tool** 是面向 [QuantumNous/new-api](https://github.com/QuantumNous/new-api) 的增强管理中间件。它以旁路方式连接 NewAPI 数据库和缓存服务，把仪表盘、充值审计、兑换码管理、风控分析、模型监控和运维配置集中到一个独立管理后台中。

它的核心原则是**零侵入运行**：不修改 NewAPI 源码，不改变 NewAPI 原有表结构，不接管 NewAPI 主服务流量；只在管理员需要审计、分析、批量处理或扩展运营能力时提供额外工作台。

## 项目信息

| 项目 | 说明 |
|---|---|
| 项目定位 | NewAPI 的增强管理层，用于可视化、审计、风控和后台运维 |
| 本项目 | 二开版（Enhanced），基于 [james-6-23/new_api_tools](https://github.com/james-6-23/new_api_tools) |
| 上游项目 | [QuantumNous/new-api](https://github.com/QuantumNous/new-api) |
| 运行方式 | 独立容器 / 独立进程，连接 NewAPI 现有数据库 |
| 默认端口 | `1145` |
| 后端栈 | Go `1.25.6`、Gin `1.11`、sqlx、Redis、SQLite 辅助缓存 |
| 前端栈 | React `19`、Vite `8`、TypeScript、Tailwind CSS、ECharts |
| 数据库 | 生产优先 PostgreSQL / MySQL，查询字段以导出的真实 schema 为准 |
| 上游兼容 | 面向 [QuantumNous/new-api](https://github.com/QuantumNous/new-api) `v1.0.0-rc.52`，同时兼容旧库（结构探测 + 自动降级） |
| 部署入口 | `install.sh` 一键部署，或 `docker-compose.yml` 手动部署 |
| 镜像 | `ghcr.io/kingo-public/newapi-tool-enhanced:latest`（GitHub Actions 自动构建，amd64 + arm64） |
| 版本 | `v0.2.0`（新增模块与兼容层） |

## 二开版新增了什么

相对上游 `new_api_tools`，本分支的改动集中在两块：

**A. new-api v1.0.0-rc.52 兼容层**

- `logs.channel_name` 在 rc.5x 变为只读虚拟字段、新库不再有该列：改为列探测 + 从 `channels` 回填，修复风险中心/请求追踪在新库上的 `no such column`
- MySQL `information_schema` 大写列名、PostgreSQL `boolean` 列 `COALESCE`、`CAST(... AS CHAR)` 截断、DECIMAL 金额解析等跨库问题逐项修正
- `users` 额度列 32/64 位检查，`quota_data` 缓存列、`logs.request_id`、`tokens` 新列全部按存在性降级
- 新增「兼容状态」页：上游 `/api/status` 版本 + 19 项能力矩阵 + 升级建议

**B. 新增业务模块**

| 模块 | 说明 |
|---|---|
| 订阅中心 | 套餐 / 用户订阅 / 订单，MRR、ARR、额度使用率、支付渠道分布、收入趋势 |
| 缓存成本洞察 | 基于 `cache_read_tokens` / `cache_creation_tokens` 的命中率与多维下钻，按 `ModelRatio` / `CacheRatio` 估算节省 |
| 请求追踪 | 按 `request_id` / `upstream_request_id` 还原重试链，补齐用户、令牌、渠道上下文 |
| 会话风控 | 多端登录、共享登录 IP、撤销原因、僵尸会话、强制下线用户 |
| 操作审计 | 登录失败排行、高失败率操作者、敏感操作、访问令牌事件（读日志库 `audit_logs`） |
| 请求异常 | 重试风暴、渠道失败率、缓存只写不读 |
| 风险评分 | 11 条确定性规则聚合成 0-100 分与等级，每条命中带证据，支持 CSV 导出 |
| 处置工单 | 阈值持久化 + 定时扫描自动开单 + 冷却去重 + 确认/处置/忽略，数据落在工具自己的 SQLite |

## 能力速览

| 模块 | 能力 |
|---|---|
| 统一仪表盘 | 汇总用户、令牌、渠道、模型、兑换码、请求趋势、活跃用户和系统规模。 |
| 充值审计 | 查询全量充值记录，按状态、渠道、时间和用户维度筛选，提供财务汇总、支付分布、漏斗和异常分析。 |
| 兑换码管理 | 批量生成兑换码，支持固定/随机额度、前缀、过期时间、高级筛选、复制和批量删除。 |
| 风控中心 | 查看高频请求、额度消耗、关联账号、同 IP 注册、Token 轮换、封禁记录和用户风险画像。 |
| 会话风控 | 读取 `user_sessions`：多端登录、单账号多 IP、共享登录 IP、撤销原因、7 天未活跃的僵尸会话，以及 `users.auth_version` 反映的强制下线用户。 |
| 操作审计 | 读取日志库 `audit_logs`：按分类/动作/用户/IP 检索，登录失败排行、高失败率操作者、敏感操作（`operation` / `security`）与访问令牌事件。 |
| 请求异常 | 用 `logs.request_id` 聚合重试风暴（同一请求多次上游调用）、渠道失败率排行，以及 `quota_data` 中「只写不读」的缓存浪费。 |
| 风险评分 | 11 条确定性规则（多 IP / IP 爆发 / 共享 IP / 令牌轮换 / 高失败率 / 重试风暴 / 额度突增 / 夜间集中 / 新号高消耗 / 登录失败 / 缓存只写不读）聚合成 0-100 分与高危/中危/低危等级，每条命中都带证据，支持筛选与 CSV 导出。 |
| 处置工单 | 阈值可持久化（12 项），定时扫描把达标用户自动开单，同一用户按冷却期去重；支持确认/处置/忽略、备注与处理人，统计待处理量与处置率。数据落在工具自己的 SQLite（`DATA_DIR/risk-workflow.db`），不写 new-api 表。 |
| 联合违规广播 | 接入独立 `newapi-tool-AbuseHub`，同步外部通报，本地匹配 email / OAuth / LinuxDo / IP 等身份线索，由管理员人工复核。 |
| IP 与日志分析 | 对大表 `logs` 做缓存化统计，提供 IP 分布、共享 IP、用户请求排行、模型使用和同步状态。 |
| 模型监控 | 配置模型状态看板、时间窗口、展示主题、刷新间隔、分组和可公开嵌入的模型状态页。 |
| 用户与令牌运维 | 用户列表、封禁/解封、软删除清理、令牌统计、分组预览和自动分组任务。 |
| 订阅中心 | 读取 `subscription_plans` / `user_subscriptions` / `subscription_orders`，提供 MRR/ARR 折算、套餐能力（余额支付、额度溢出、升降级分组）、订阅到期与额度使用率、订单与支付渠道分布。 |
| 缓存成本洞察 | 基于 `quota_data` 的 `cache_read_tokens` / `cache_creation_tokens`，按模型、渠道、分组、节点、用户下钻缓存命中率，并按 `ModelRatio` / `CacheRatio` 估算节省额度。 |
| 请求追踪 | 用 `logs.request_id` / `upstream_request_id` 还原单请求全链路（含重试链），补齐用户、令牌、渠道上下文并解析 `other` JSON。 |
| 兼容状态 | 探测上游 `/api/status` 版本、本库表/列能力矩阵、`users` 额度列位宽（32/64 位），输出可执行的升级建议。 |

## 架构边界

- **零侵入**：NewAPI-Tool 只作为增强管理层运行，不要求改动 `new-api/` 源码。
- **不改 NewAPI schema**：所有涉及 NewAPI 数据表的查询和写入都遵循现有字段、类型和索引语义。
- **审计优先**：核心能力以查询、可视化、复核和运维辅助为主，批量写操作只覆盖明确的管理场景。
- **面向生产数据规模**：`logs` 等大表查询采用索引、缓存、超时和估算策略，避免无意义全表扫描。
- **双部署形态**：生产环境可用 PostgreSQL + Redis，单机或测试场景也可使用 SQLite / Memory 相关轻量缓存能力。

## 快速部署

### 方式一：一键脚本（推荐）

> 脚本会从 `ghcr.io/kingo-public/newapi-tool-enhanced` 拉取镜像（也可用 `IMAGE_REPO` / `IMAGE_TAG` 覆盖）。

如果 NewAPI 已部署在 Linux 服务器上，可以使用一键脚本自动检测环境并部署：

```bash
bash <(curl -sSL https://raw.githubusercontent.com/kingo-public/newapi-tool-enhanced/main/install.sh)
```

脚本会自动定位 NewAPI 安装目录、读取数据库配置、生成必要密钥、设置管理员密码、配置 Docker 网络并启动服务。部署完成后访问：

```text
http://your-server-ip:1145
```

> 镜像：`ghcr.io/kingo-public/newapi-tool-enhanced:latest`，由 GitHub Actions 在每次 `main` 更新或 `v*` tag 时自动构建（多架构 manifest，amd64 / arm64）。

### 方式二：Docker Compose 手动部署

适用于熟悉 Docker 的用户或非标准环境：

```bash
git clone https://github.com/kingo-public/newapi-tool-enhanced.git
cd new_api_tools
cp .env.example .env
vim .env
docker-compose up -d
```

### 方式三：直接使用预构建镜像（推荐自建部署）

镜像由 GitHub Actions 在每次 `main` 更新或 `v*` tag 时自动构建，多架构 manifest（`linux/amd64` + `linux/arm64`）：

```bash
docker run -d --name newapi-tools \
  -p 1145:80 \
  -e SQL_DSN='user:pass@tcp(127.0.0.1:3306)/new-api?charset=utf8mb4&parseTime=True' \
  -e ADMIN_PASSWORD='change-me' \
  -e JWT_SECRET_KEY='请替换为32位以上随机串' \
  -e NEWAPI_BASEURL='http://127.0.0.1:3000' \
  -v "$(pwd)/data:/app/data" \
  ghcr.io/kingo-public/newapi-tool-enhanced:latest
```

标签策略：

| 标签 | 触发 |
|---|---|
| `latest` | `main` 分支每次构建 |
| `v0.2.1` / `0.2.1`、`v0.2` / `0.2` | 推送 `v*` tag（两种写法都生成） |
| `176432c` | 每次提交的短哈希（可精确回滚） |

`data/` 目录用于保存工具自有数据（GeoIP 库、风控工单 SQLite），建议挂载持久化。

### 日志分库（LOG_SQL_DSN）自动兼容

部分 NewAPI fork 支持 `LOG_SQL_DSN`，把 `logs` 表整张分离到**独立日志数据库**（MySQL、PostgreSQL 或 ClickHouse）。这种部署下主库的 `logs` 表会被冻结、不再更新——本工具若只连主库，则**仪表盘流量分析、使用日志、模型监控、风控 / IP 分析全部显示为 0**（其余如用户、令牌、兑换码数据正常）。

**无需任何额外操作**：上面的一键脚本 / `deploy.sh` 会自动检测 NewAPI 是否启用了 `LOG_SQL_DSN`，若启用则自动解析、做容器名 / 网络改写、写入工具 `.env` 并把工具容器接入日志库网络。NewAPI 未启用时则跳过（日志查询回落主库，行为不变）。

```bash
# 一键脚本已涵盖日志库；重新运行即可让已部署实例补上日志库连接
bash <(curl -sSL https://raw.githubusercontent.com/kingo-public/newapi-tool-enhanced/main/install.sh)
```

> 单独修复 / 不想整体重部署时，也可只跑日志库脚本：
> ```bash
> bash <(curl -sSL https://raw.githubusercontent.com/kingo-public/newapi-tool-enhanced/main/setup-log-db.sh)         # 检测并配置
> bash <(curl -sSL https://raw.githubusercontent.com/kingo-public/newapi-tool-enhanced/main/setup-log-db.sh) --print # 仅预览，不改动
> ```
> 即使日志库一时连不上，后端也只会**降级为读主库**（日志暂时为空），不会崩溃。

## 配置说明

推荐优先使用 `SQL_DSN` 配置完整数据库连接串；设置了 `SQL_DSN` 后，分离式 `DB_*` 配置会作为兼容兜底。

| 变量名 | 说明 | 示例/默认值 |
|---|---|---|
| `FRONTEND_PORT` | 对外访问端口 | `1145` |
| `FRONTEND_BIND` | 端口绑定网卡；生产反代时建议绑定本机 | `0.0.0.0` / `127.0.0.1` |
| `ADMIN_PASSWORD` | 管理后台登录密码 | 必填 |
| `API_KEY` | 前后端内部 API Key | 部署脚本自动生成 |
| `JWT_SECRET` | JWT 签名密钥 | 部署脚本自动生成 |
| `JWT_EXPIRE_HOURS` | JWT 过期时间（小时） | `24` |
| `SQL_DSN` | 推荐的完整数据库连接串 | `host=... port=5432 user=...` |
| `LOG_SQL_DSN` | 日志专用库连接串（支持 MySQL、PostgreSQL 和 ClickHouse；留空则日志查询回落主库）。建议用 `setup-log-db.sh` 自动生成 | `clickhouse://user:pass@host:9000/logs` / 可选 |
| `DB_ENGINE` | 兼容旧版分离配置的数据库类型 | `postgres` / `mysql` |
| `DB_DNS` | 数据库主机或容器服务名 | `postgres` |
| `DB_PORT` | 数据库端口 | `5432` / `3306` |
| `DB_NAME` | 数据库名称 | `new-api` |
| `DB_USER` | 数据库用户名 | `postgres` |
| `DB_PASSWORD` | 数据库密码 | 必填 |
| `DB_MAX_OPEN_CONNS` | 数据库最大打开连接数 | `50` |
| `DB_MAX_IDLE_CONNS` | 数据库最大空闲连接数 | `15` |
| `NEWAPI_NETWORK` | NewAPI 所在 Docker 网络 | `new-api_default` |
| `NEWAPI_BASEURL` | NewAPI 内部地址，用于需要回调上游的功能 | 可选 |
| `REDIS_PASSWORD` | 内置 Redis 密码 | 留空或自定义 |
| `TIMEZONE` | 服务时区 | `Asia/Shanghai` |
| `LOG_LEVEL` | 日志级别 | `info` |
| `DOWNLOAD_GEOIP` | 部署脚本是否下载 GeoIP（IP 定位用，约 70MB；可选，默认交互询问且默认跳过） | `0` 跳过 / `1` 下载 |
| `SKIP_GEOIP_DOWNLOAD` | 设为 `1` 时强制跳过 GeoIP 下载 | 可选 |

## 联合违规广播接入

联合违规广播 Hub 独立部署在 `newapi-tool-AbuseHub/` 目录，默认使用 SQLite 和 `8888` 端口。Hub 管理员在 `/admin/` 创建命名密钥后，会得到一次性 `Secret`；密钥名称就是 NewAPI-Tool 侧的节点名称。

NewAPI-Tool 接入流程：

1. 进入前端「联合违规广播 → 接入状态」页，填写 Hub URL（推荐使用 `/v1/live` 后缀）、节点名称、密钥、拉取间隔，并勾选「启用拉取」后保存。
2. 配置变更立即生效，不需要重启后端进程。
3. 点击「连接 Hub」，Hub 收到心跳后会把该密钥激活为已连接节点。

之后 NewAPI-Tool 会定时拉取 `GET /v1/reports`，并把收到的通报写入本地 SQLite 缓存（`DATA_DIR/abuse-broadcast.db`），不修改 NewAPI 原有表结构。

## 本地开发

后端：

```bash
cd backend
go mod download
go run ./cmd/server
```

前端：

```bash
cd frontend
npm install
npm run dev
```

## API 端点

主要端点分组：

| 分组 | 端点 |
|---|---|
| 健康检查 | `GET /api/health`、`GET /api/health/db` |
| 认证 | `POST /api/auth/login`、`POST /api/auth/logout` |
| 仪表盘 | `GET /api/dashboard/*` |
| 充值 | `GET /api/top-ups`、`GET /api/top-ups/analytics/*` |
| 兑换码 | `GET /api/redemptions`、`POST /api/redemptions/generate` |
| 风控 | `GET /api/risk/*`、`GET /api/ip/*`、`POST /api/ai-ban/*` |
| 会话风控 | `GET /api/risk/sessions/overview`、`/list`、`/anomalies` |
| 操作审计 | `GET /api/risk/audit/overview`、`/list`、`/security-events` |
| 请求异常 | `GET /api/risk/anomalies/retry-storms`、`/channel-failures`、`/cache-anomalies` |
| 风险评分 | `GET /api/risk/score/users`、`/user/:id`、`/rules`、`/export` |
| 处置工单 | `GET/POST /api/risk/workflow/config`、`POST /api/risk/workflow/scan`、`GET /api/risk/workflow/tickets`、`POST /api/risk/workflow/tickets/:id`、`GET /api/risk/workflow/stats` |
| 联合广播 | `GET /api/abuse-broadcast/*`、`POST /api/abuse-broadcast/*` |
| 模型状态 | `GET /api/model-status/*`、`GET /api/embed/model-status/*` |
| 用户与令牌 | `GET /api/users`、`GET /api/tokens`、`GET /api/auto-group/*` |
| 存储与系统 | `GET /api/storage/*`、`GET /api/system/*`、`GET /api/system/compat`、`POST /api/system/compat/refresh` |
| 订阅中心 | `GET /api/subscriptions/overview`、`/plans`、`/list`、`/orders`、`/revenue-trend` |
| 缓存洞察 | `GET /api/cache-insights/overview`、`/breakdown`、`/trend` |
| 请求追踪 | `GET /api/request-trace/search`、`GET /api/request-trace/recent` |

## 上游版本兼容（new-api v1.0.0-rc.5x）

new-api 在 v1.0.0 系列里持续新增表与列，本工具通过**运行时结构探测**适配，不需要人工改 SQL：

| 变化 | 工具处理 |
|---|---|
| `logs.channel_name` 变为只读虚拟字段（`gorm:"->"`），新库不再有该列 | 先探测列是否存在；缺失时退回空串，再从主库 `channels` 表按 `channel_id` 回填名称（风险中心、请求追踪均已覆盖） |
| `logs.request_id` / `upstream_request_id` 新增 | 请求追踪按列存在性启用；老日志库返回 `supported=false` 并说明原因 |
| `quota_data` 新增 `cache_read_tokens`、`cache_creation_tokens`、`channel_id`、`token_id`、`node_name`、`use_group` | 缓存洞察据此做命中率与多维下钻；缺列时整体降级而不是报错 |
| `users` 额度列要求 64 位（`bigint`） | 兼容状态页检查 `quota` / `used_quota` / `aff_quota` / `aff_history` 的 `data_type`，32 位时给出迁移建议 |
| 新增 `audit_logs`、`system_tasks`、`system_instances`、`user_sessions`、`perf_metrics`、`task_plugins`、`user_access_tokens` 等表 | 能力矩阵逐项标注 `full` / `partial` / `missing`，缺表只影响对应模块 |
| `audit_logs` 与 `logs` 同属 `LOG_DB`（日志库） | 操作审计走 `database.GetLog()`，支持 `LOG_SQL_DSN` 独立部署；缺表时页面显示原因而不是 500 |
| `user_sessions.status` 取值 `active` / `revoking` / `revoked` | 会话风控按状态归一化统计，`revoked_reason` 直接聚合展示 |
| `subscription_plans` 新增 `allow_balance_pay`、`allow_wallet_overflow`、`downgrade_group`、`waffo_pancake_product_id` | 订阅中心按列存在性渲染，老库自动隐藏新增字段 |

检查入口：管理后台「兼容状态」页，或 `GET /api/system/compat?refresh=true`。该接口会同时返回上游版本（读取 `NEWAPI_BASEURL/api/status`）、表数量、能力矩阵与升级建议。

## 数据来源说明

本项目依赖 NewAPI 既有数据结构。涉及 NewAPI 数据访问、字段含义、列类型和索引时，应优先参考仓库内的真实生产库导出：

```text
pgsql_schema_export_20260505/
```

其中 `structure.txt` 用于快速确认表和列，`schema.sql` 用于查看完整建表、索引和默认值。`new-api/` 是上游 NewAPI 源码的只读参考目录，不应在本项目提交对它的改动。

## 贡献与支持

欢迎提交 Issue 和 Pull Request。改动数据库查询时，请同时确认 PostgreSQL / MySQL 的 SQL 差异，并避免对 NewAPI 原表结构做侵入式变更。

## License

本项目以 **MIT License** 发布，全文见 [LICENSE](./LICENSE)。

- 上游归属与变更声明见 [NOTICE](./NOTICE)
- 本分支新增代码同样以 MIT 授权，可自由修改、商用、闭源分发，只需保留版权与许可声明
- **上游 new-api 是 AGPL-3.0**：本工具不包含其源码，仅通过数据库与 HTTP 交互，因此不构成衍生作品；但如果你同时修改并对外提供 new-api 服务，那部分仍需遵守 AGPL-3.0（或向官方购买商业授权）

## 致谢

- [QuantumNous/new-api](https://github.com/QuantumNous/new-api)：被管理的上游项目
- [james-6-23/new_api_tools](https://github.com/james-6-23/new_api_tools)：本分支的上游基线
- [songquanpeng/one-api](https://github.com/songquanpeng/one-api)：new-api 的上游
