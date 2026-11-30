# AGENTS.md — OwnCore.Ping Engineering Guide

本文档面向参与本仓库开发、重构与验收的 AI 编程智能体及工程师，定义 **OwnCore.Ping** 的技术栈基线、不可违背的核心工程不变量（Core Invariants）、包职责地图与标准验证流程。

---

## 1. 项目全景（Project Overview）

**OwnCore.Ping** 是一套 7×24 小时持续运行的网页版分布式服务器状态、网络质量与路由拓扑监测平台，采用 **主控中心（Center）+ 远端探测点（Probe）+ 目标机 Agent（Agent / Both）** 三角色架构：

1. **主控中心（`owncore-ping`）**：纯 Go 静态单文件 Web 服务（通过根目录 `webui.go` 的 `//go:embed all:frontend/dist` 内嵌 React SPA）、纯 Go SQLite WAL 持久化与三级自动降采样、WebSocket 节点中枢（`/ws/node`）、SSE 实时订阅推送（`/api/stream`）、可选本机探测引擎、告警规则引擎（6 类原生渠道）与受鉴权 `/admin` 管理后台。
2. **远端探测点（`owncore-agent --mode=probe`）**：部署于任意地域 VPS / 家宽服务器，执行 DNS / TCPing / 跨平台 ICMP Ping / 周期 Traceroute / 可选 HTTP 探测；主动出站 WebSocket/WSS 长连接同步至主控，断网时落盘至有界分段 JSONL 缓冲队列（`internal/spool`），恢复后按 `batch_id` 幂等补传。
3. **目标机 Agent（`owncore-agent --mode=agent` 或 `--mode=both`）**：超轻量独立二进制（零前端嵌入、零 SQLite 依赖），实时采集 CPU、负载、内存/Swap、磁盘、网卡实时速率与累计流量、在线时长与 TCP 连接数；`--mode=both` 同时兼任远端探测点。

### 技术栈基线

| 层级 | 关键技术与版本（以 `go.mod` / `frontend/package.json` 为准） |
| --- | --- |
| Go 工具链 | Module `owncore.ping`，`go 1.26`，全仓库严格 `CGO_ENABLED=0` |
| 持久化 | 纯 Go `modernc.org/sqlite`（WAL 模式 + `busy_timeout=5000` + `foreign_keys=ON`） |
| 通信与系统采集 | `github.com/coder/websocket`、`github.com/shirou/gopsutil/v4`、`github.com/oschwald/maxminddb-golang` |
| 安全与网络原语 | `golang.org/x/crypto`（`bcrypt`）、`golang.org/x/net`（Unix ICMP）、`golang.org/x/sys`（Win32 `iphlpapi.dll`） |
| 前端栈 | React `18` + TypeScript `5` + Vite `6` + Tailwind CSS `v4` (`@tailwindcss/vite`) |
| 前端图表与地图 | `lucide-react`、`recharts`、`d3-geo`、`topojson-client`、`world-atlas`（全离线渲染） |

---

## 2. 核心不变量（Core Invariants）

修改任何代码前必须确认不会破坏以下六项红线规则：

### 不变量 1：纯 Go 零 CGO 与双产物轻量化边界
- **全程 `CGO_ENABLED=0`**：全仓库所有 Go 包及测试必须可在 `CGO_ENABLED=0` 下直接构建与跨平台交叉编译（Windows amd64 / Linux amd64 / Linux arm64），禁止引入任何需要 C 编译器或 CGO 的依赖。
- **双产物严格解耦**：`cmd/owncore-agent` 绝对禁止导入 `modernc.org/sqlite`、`internal/store` 或根目录前端嵌入包（`webui.go`）。断网缓存必须使用零依赖的 `internal/spool` JSONL 分段队列。验收前必须通过 `go list -deps ./cmd/owncore-agent` 核验。
- **Linux 非 Root ICMP 优雅降级**：Windows 使用免提权 Win32 `iphlpapi.dll`；Linux/macOS 依次尝试无特权 DGRAM ICMP（`udp4`/`udp6`）-> 原始套接字（`CAP_NET_RAW`/root）-> 系统 `ping`/`traceroute` 命令解析回退，绝不因权限受限阻塞服务运行。

### 不变量 2：前后台权限与游客隐私脱敏红线
- **严禁泄露敏感凭据**：公开接口（`/api/bootstrap`、`/api/dashboard/*`、`/api/stream`）绝对禁止返回节点 `token_hash`、明文 Token、管理员密码哈希或告警通道秘钥（Webhook Token / Telegram Bot Token / SMTP 密码等）。`MonitorNode.TokenHash` 与 `AdminUser.PasswordHash` 固定 `json:"-"`。
- **服务端受控访问与脱敏**：
  - 开启 `require_login` 时，除认证与静态资源外的所有 `/api/dashboard/*` 与 `/api/stream` 接口必须在服务端校验有效 HMAC-SHA256 签名 `HttpOnly; SameSite=Lax` Cookie 会话。
  - `guest_privacy_mode` 默认开启（`true`），未登录访客默认处于隐私脱敏模式且绝不暴露任何具体 IPv4/IPv6 地址；必须在服务端对公开响应与实时 SSE 中的目标名称/域名、IP 地址、路由跳数 IP、告警详情与节点公网 IP 进行脱敏打码，不得仅依赖前端隐藏（已登录管理员可查看完整地址，并可在后台显式关闭该选项）。
- **管理接口强鉴权**：所有 `/api/admin/*` 接口强制要求已认证管理员会话；首次启动若未通过环境变量指定密码，自动生成随机强密码并仅打印一次在启动日志中。

### 不变量 3：幂等断网补传与告警防抖不风暴
- **批次幂等去重**：远端 Probe 重连补传必须携带稳定 `batch_id`；Center 端 `store.IngestProbeBatch` 必须在单一事务内检查并记录 `ingested_batches(batch_id)`，重复到达返回 `duplicate=true` 并回发 `batch_ack`，绝不重复写库或污染统计。
- **历史补传不触发瞬时告警**：携带 `historical: true` 的 `ProbeBatch` 仅执行幂等入库与快照刷新，严禁触发实时宕机、高延迟或丢包告警风暴。
- **防抖与冷却**：所有启用告警规则必须经由连续触发计数（`consecutive`）与冷却期（`cooldown_sec`）状态机评估，并在恢复且开启 `notify_recovery` 时发送 `resolved` 通知。
- **三级降采样一致性**：原始采样 `probe_samples`（默认 48h）-> 5 分钟聚合 `probe_rollup_5m`（默认 14d）-> 1 小时聚合 `probe_rollup_1h`（默认 90d）；时间序列与报表查询必须按时间跨度自动路由对应层级。

### 不变量 4：Linear / Notion / Apple 前端设计系统规范与严格零 Emoji
- **严格零 Emoji（Zero Emojis）**：仓库全部 Go 日志、API 文案、告警消息、Markdown 导出、安装脚本、文档与前端界面（文案、按钮、徽章、导航、国家标签、Toast、空状态）**严禁出现任何 Emoji 或国旗字符**。前端统一使用 `lucide-react` 1.5–1.75px 线性图标与几何状态圆点。
- **统一原语与动效体系**：
  - 所有页面统一复用 `frontend/src/components/ui.tsx` 原语（`SurfaceCard`、`PageHeader`、`SectionHeader`、`Button`、`ToggleSwitch`、`SegmentedControl`、`FieldInput`、`NumberField`、`FieldSelect`、`KpiTile`、`Badge`、`EmptyState`、`SettingRow`、`CheckBox`）。
  - 统一复用 `frontend/src/index.css` 的字体栈（Inter + JetBrains Mono + `num-tabular`）与微动效类，并完整保留 `@media (prefers-reduced-motion: reduce)` 无障碍降级。
- **克制中性色板与 1px 细线体系**：
  - 深色主题：主画布 `#09090B`，卡片表面 `#111114` / `#141418`，次级内嵌 `#18181C`，后台侧边栏 `#0C0C0F`，1px 描边 `border-white/[0.08]`。
  - 浅色主题：主画布 `#FBFBFD`，卡片表面 `#FFFFFF`，次级内嵌 `#F4F4F6`，后台侧边栏 `#F6F6F8`，1px 描边 `border-zinc-200/90`。
  - 语义色（emerald / amber / rose / blue / violet）仅用于指标数值、状态点与轻描边，禁止高饱和大色块。
- **前后台布局分界**：前台监控采用单行精简顶栏 + 全幅主画布（无左侧边栏，含视角切换器与 4 核心视图 Tab）；`/admin` 管理后台采用经典 `228px` 左侧侧边栏。

### 不变量 5：全链路中文本地化
- 面向中文用户，世界路由地图枢纽、Tooltip、国家胶囊、筛选器、路由路径、告警通知与稳定性汇报统一使用简洁中文国家名（`geoCoords.ts` + `CountryBadge labelMode="zh"`），禁止在 Windows 浏览器裸露国旗 Emoji 或无语义的两位国家代码。

### 不变量 6：新增功能必须独立提交中文 Git
- **逐功能独立提交**：每完成一个新功能的开发与验收后，必须单独执行一次 Git 提交（`git commit`），禁止遗漏提交或将多个不相关的新功能混杂在同一提交中。
- **中文提交规范**：Commit Message 必须使用简洁、准确的中文说明本次新增功能（推荐 `feat: <中文功能描述>` 格式），且同样严格遵守零 Emoji 规范。

---

## 3. 包边界与关键文件地图（Package Boundaries & File Map）

依赖方向严格单向：
**`cmd/*` -> `internal/server` -> `internal/{hub,scheduler,alert}` -> `internal/{store,network,geo,telemetry,spool}` -> `internal/{model,protocol}`**。

### Go 后端与双二进制入口

| 路径 | 职责与边界 | 关键文件 |
| --- | --- | --- |
| `internal/model/` | 全平台共享领域模型、常量、默认配置与综合稳定性评分公式，无外部 I/O 依赖 | `types.go`、`types_test.go` |
| `internal/protocol/` | Center <-> Probe/Agent JSON-over-WebSocket 强类型消息帧与泛型解码助手 | `messages.go`、`messages_test.go` |
| `internal/store/` | 纯 Go SQLite WAL 持久化、迁移、节点/服务器/告警 CRUD、批次幂等去重、三级降采样与清理、智能路由时间序列查询、稳定性汇报聚合与管理员 bcrypt/HMAC 会话鉴权 | `sqlite.go`、`migrations.go`、`nodes.go`、`servers.go`、`metrics.go`、`alerts.go`、`auth.go`、`store_test.go` |
| `internal/geo/` | 离线 MaxMind Country/ASN MMDB 热重载、多镜像下载校验、本地上传导入与国内外骨干网运营商标签识别 | `geoip.go`、`carrier.go`、`downloader.go`、`geo_test.go` |
| `internal/network/` | DNS + TCPing、HTTP/HTTPS 探测、Windows `iphlpapi.dll` 与 Unix 跨平台 ICMP/Traceroute、源点感知绕路诊断与路径签名 | `tcping.go`、`http_probe.go`、`icmp_windows.go`、`icmp_unix.go`、`route_analysis.go`、`prober.go`、`network_test.go` |
| `internal/telemetry/` | 基于 `gopsutil/v4` 的跨平台静态主机元信息与动态 CPU/内存/磁盘/网卡速率/连接数采集 | `collector.go`、`collector_test.go` |
| `internal/spool/` | 面向 `owncore-agent` 的有界分段 JSONL 断网持久化缓冲队列（零 SQLite 依赖） | `spool.go`、`spool_test.go` |
| `internal/alert/` | 有状态告警规则评估引擎（防抖/冷却/恢复/历史补传过滤）与 6 类通知分发器（Webhook/Telegram/飞书/钉钉/企业微信/SMTP） | `engine.go`、`notifiers.go`、`alert_test.go` |
| `internal/hub/` | 节点 WebSocket 中枢（`/ws/node` Bearer 鉴权、心跳保活、`config_sync` 下发、幂等入库、即时追踪调度）与前端 SSE 广播器 | `hub.go`、`hub_test.go` |
| `internal/scheduler/` | 受 `monitoring_enabled` 控制的本机探针循环、周期降采样归档与超时离线节点扫描 | `scheduler.go` |
| `internal/server/` | HTTP API 路由（公开只读 + 隐私脱敏、认证、`/admin` CRUD、一键安装脚本渲染、嵌入式 SPA fallback） | `server.go`、`middleware.go`、`public_api.go`、`admin_api.go`、`install_scripts.go`、`server_test.go` |
| `webui.go` | 根目录静态嵌入桥接（`//go:embed all:frontend/dist`），仅供 `cmd/owncore-ping` 使用 | `webui.go` |
| `cmd/owncore-ping/` | 主控中心单文件入口：加载配置/环境变量、初始化 SQLite/GeoIP/Hub/Alert/Scheduler/HTTP 服务与优雅停机 | `main.go` |
| `cmd/owncore-agent/` | 超轻量独立探针/目标机 Agent 入口：支持 `agent`/`probe`/`both` 模式、指数退避重连与断网 Spool 补传 | `main.go` |

### Web 前端（`frontend/`）

| 路径 | 职责与边界 |
| --- | --- |
| `frontend/src/index.css` | Tailwind v4 入口、深浅双主题色板、Inter/JetBrains Mono、`num-tabular` 与微动效定义 |
| `frontend/src/components/ui.tsx` | 全站统一 UI 原语单一事实来源 |
| `frontend/src/components/TopNavBar.tsx` | 前台单行精简顶栏（品牌、状态胶囊、视角切换器、4 视图 Tab、快捷搜索、脱敏/主题/后台入口） |
| `frontend/src/components/WorldRouteMap.tsx` | 全离线 `d3-geo` + `world-atlas` 多源路由拓扑地图（动态出发地枢纽 + 汇聚线路） |
| `frontend/src/components/CommandPalette.tsx` | `Ctrl+K` 全局快捷检索面板 |
| `frontend/src/pages/dashboard/` | 前台 4 核心视图：`TopologyView`、`MonitorView`、`AgentsView`、`StabilityReportView` |
| `frontend/src/pages/admin/` | 受保护 `/admin` 后台：`AdminLoginPage`、`AdminLayout`、`AdminControlPage`、`AdminServersPage`、`AdminNodesPage`、`AdminAlertsPage`、`AdminSystemPage` |

---

## 4. 构建、测试与验证命令（Build, Test & Verification）

所有 Go 命令必须在 `CGO_ENABLED=0` 下执行（PowerShell 示例）：

```powershell
# 1. Go 静态检查（必须 0 警告 0 报错）
$env:CGO_ENABLED = "0"
go vet ./...

# 2. 全量 Go 单元测试与集成测试
$env:CGO_ENABLED = "0"
go test -count=1 ./...

# 3. 核验 owncore-agent 零 SQLite 依赖红线
$env:CGO_ENABLED = "0"
go list -deps ./cmd/owncore-agent | Select-String "modernc.org/sqlite"

# 4. 前端严格 TypeScript 检查与生产构建
npm --prefix frontend run build

# 5. 一键构建 Windows + Linux 双产物
.\scripts\build.ps1
```

> **Windows 沙箱环境已知说明**：在受限沙箱环境下，`internal/network` 调用 Win32 `iphlpapi.dll`（`IcmpCreateFile`）或监听本地回环端口的测试可能因权限策略被拦截，非网络纯逻辑测试（`model`、`protocol`、`store`、`spool`、`geo`、`alert` 等）必须 100% 通过。

---

## 5. 提交前自检清单（Pre-Flight Checklist）

在完成开发并汇报结果前，逐项核验：

1. **零 Emoji 审计**：新增或修改的代码字符串、日志、告警模板、文档及 UI 文案均不含任何 Emoji 或国旗字符。
2. **零 CGO 与轻量化边界**：`CGO_ENABLED=0` 下全量 `go vet` / `go test` 与 Windows + Linux 双端交叉编译全绿；`cmd/owncore-agent` 未间接引入 `modernc.org/sqlite` 或 `webui.go`。
3. **安全与隐私核验**：公开接口无 Token/密码/渠道密钥泄露，未登录且开启 `guest_privacy_mode` 时主机与 IP 已在服务端脱敏。
4. **前端编译与双主题实机验收**：`npm --prefix frontend run build` 0 报错；涉及 UI 改动时，在 `1440x900` 桌面视口与窄屏下核验深色与浅色双主题，确认零重叠、零溢出、零控制台报错。
5. **新增功能中文 Git 提交核验**：每项新增功能在验收通过后均已完成独立的中文 Git 提交（Commit Message 使用规范中文且不含 Emoji）。
