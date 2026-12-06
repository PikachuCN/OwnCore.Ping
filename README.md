# OwnCore.Ping

**OwnCore.Ping** 是一款 7×24 小时持续运行的网页版分布式服务器状态、网络质量与路由拓扑监测平台。

项目采用 **Go 纯静态单文件后端（`CGO_ENABLED=0`）+ 分布式三角色探针架构 + React/Tailwind 极简桌面级 Web 界面**，支持从主控中心及遍布全球的远端探测点对目标服务器执行 DNS、TCPing、跨平台 ICMP Ping、周期 Traceroute（含离线 GeoIP/ASN 骨干网识别与绕路诊断）及可选 HTTP/HTTPS 探测，同时支持超轻量目标机 Agent 实时上报主机资源遥测。

---

## 核心特性

- **分布式三角色体系**：
  - **主控中心（`owncore-ping`）**：单文件内嵌前端 SPA、纯 Go SQLite WAL 持久化、WebSocket 节点中枢、SSE 实时推送、告警引擎与 `/admin` 管理后台。
  - **远端探测点（`owncore-agent --mode=probe`）**：主动出站 WebSocket/WSS 长连接（免暴露公网端口、支持 NAT 穿透），配置实时下发；内置有界 JSONL 磁盘 Spool 缓冲队列，断网持续探测并在重连后按 `batch_id` 幂等补传汇总。
  - **目标机 Agent（`owncore-agent --mode=agent` / `--mode=both`）**：零前端、零 SQLite 依赖的超轻量独立二进制，实时采集 CPU、Load、内存/Swap、磁盘、网卡实时速率与累计流量、TCP 连接数与在线时长。
- **三级自动降采样与秒级检索**：原始采样默认保留 48 小时 -> 5 分钟聚合保留 14 天 -> 1 小时聚合保留 90 天（后台可调），自动按查询跨度路由。
- **全离线路由拓扑地图与骨干网诊断**：内置 `d3-geo` + `world-atlas` 离线世界地图，支持多探针出发地枢纽与汇聚视图切换；自动识别 CN2 GIA / CN2 GT / 电信 163 / 联通 9929 / 移动 CMIN2 / NTT / IIJ / PCCW / Cloudflare / AWS / GCP 等骨干线路及跨洲绕路。
- **企业级告警与防抖**：支持宕机、延迟超限、丢包、路由漂移、绕路、节点离线及 CPU/内存/磁盘阈值规则，内置连续触发防抖、冷却期、恢复通知与 6 类原生渠道（Webhook、Telegram、飞书、钉钉、企业微信、SMTP 邮件）。
- **灵活访问控制与默认隐私脱敏**：默认公开只读监控大屏 + 受鉴权 `/admin` 后台；`guest_privacy_mode`（游客默认强制隐私脱敏）**默认开启**，未登录访客不暴露任何具体 IPv4/IPv6 地址（登录后可查看完整地址，管理员亦可在后台一键切换「游客默认强制隐私脱敏」或「全站强制登录」）。

---

## 系统架构

```text
                       +--------------------------------------+
                       |     Browser (Public Dashboard &      |
                       |          /admin Control Panel)       |
                       +------------------+-------------------+
                                          | HTTPS + SSE (/api/stream)
                                          v
+------------------------------------------------------------------------------+
|                  Center Server (owncore-ping, Single Binary)                 |
|  HTTP API + Embedded SPA | Node WS Hub (/ws/node) | Alert Engine | Scheduler |
|  Offline GeoIP/ASN MMDB  | Local Probe Engine     | SQLite WAL (3-tier)      |
+------------------------^-----------------------------------^-----------------+
                         | Outbound WS/WSS + BatchAck        | Outbound WS/WSS
       +-----------------+-----------------+                 +-----------------+
       |                                   |                                   |
+------+------------------------+  +-------+-----------------------+  +--------+------------------+
| Remote Probe (owncore-agent)  |  | Dual Node (owncore-agent)     |  | Target Agent              |
| --mode=probe                  |  | --mode=both                   |  | --mode=agent              |
| TCPing/ICMP/Trace/HTTP +Spool |  | Probe + Host Telemetry +Spool |  | CPU/Mem/Disk/Net/Load/TCP |
+-------------------------------+  +-------------------------------+  +---------------------------+
```

---

## 快速启动

### 方式一：单文件直接运行

```powershell
# 1. 构建前端与双产物（Windows + Linux）
.\scripts\build.ps1

# 2. 启动主控中心（默认监听 :8080，数据保存在 ./data）
.\build\owncore-ping.exe --addr :8080 --data-dir ./data
```

首次启动时，若未设置 `OWNCORE_ADMIN_PASS`，系统将自动创建默认管理员 `admin` 并在启动日志中打印一次性随机强密码。访问 `http://localhost:8080` 查看监控大屏，访问 `http://localhost:8080/admin` 登录后台。

### 方式二：Docker Compose / GHCR 预构建镜像部署

```bash
# 方式 A：直接使用 GitHub Container Registry 预构建镜像（支持 linux/amd64、linux/arm64）
docker pull ghcr.io/pikachucn/owncore-ping:latest
docker pull ghcr.io/pikachucn/owncore-agent:latest

# 方式 B：本地构建并启动（建议使用环境变量预设管理员密码）
OWNCORE_ADMIN_USER=admin OWNCORE_ADMIN_PASS=ChangeMe2026! docker compose up -d --build
```

`docker-compose.yml` 已默认挂载 `./data:/app/data` 并配置 `net.ipv4.ping_group_range` 以支持非特权 ICMP 探测。

---

## 自动版本号与 GitHub 自动发布

仓库以根目录 `VERSION` 为版本号单一事实来源，并与 `internal/version/version.go`、`frontend/package.json`、`frontend/package-lock.json` 保持自动同步。

### 每次提交自动递增版本号（本地 Hook + GitHub Actions 双重保障）

1. **启用本地 Git Hooks**（克隆仓库后执行一次即可）：

```powershell
# Windows (PowerShell)
.\scripts\install-hooks.ps1

# Linux / macOS
./scripts/install-hooks.sh
```

启用后，每次 `git commit` 会自动递增修订号（如 `1.0.0` -> `1.0.1`）并将同步后的版本文件一并纳入当次提交：
- 提交信息包含 `[minor]` 时递增次版本号（如 `1.0.1` -> `1.1.0`）
- 提交信息包含 `[major]` 时递增主版本号（如 `1.1.0` -> `2.0.0`）
- 提交信息包含 `[skip version]` / `[skip bump]` 或设置环境变量 `SKIP_VERSION_BUMP=1` 时跳过递增
- `git commit --amend`、合并、变基等操作会自动跳过，避免重复递增

2. **GitHub Actions 兜底递增**：若通过 GitHub 网页端提交、合并 PR 或未启用本地 Hook 的环境直接推送到 `main`，`.github/workflows/auto-version.yml` 会自动检测并在版本号未递增时补增后推回 `main`。

### 推送版本自动编译与发布

推送 `v*` 版本标签（或在 GitHub Actions 中手动触发 `Release` 工作流）后，`.github/workflows/release.yml` 会自动执行：

1. **全量校验**：前端构建、`CGO_ENABLED=0 go vet`、`go test` 与 `owncore-agent` 零 SQLite/前端依赖边界核验。
2. **全平台静态编译**：自动编译并打包 `owncore-ping` 与 `owncore-agent` 的 7 平台产物（Linux `amd64`/`arm64`/`armv7`、Windows `amd64`/`arm64`、macOS `amd64`/`arm64`），附带独立 `owncore-agent` 直链可执行文件及 `SHA256SUMS.txt`。
3. **多架构 Docker 镜像发布**：自动编译 `Dockerfile` 与 `Dockerfile.agent`，构建 `linux/amd64` + `linux/arm64` 多架构镜像并推送至 GHCR（`ghcr.io/<owner>/owncore-ping` 与 `ghcr.io/<owner>/owncore-agent`）。
4. **自动发布 GitHub Release**：汇总变更日志、Docker 拉取命令与全平台产物自动发布。

使用一键发布脚本打标并推送：

```powershell
# Windows: 按当前 VERSION 打 vX.Y.Z 标签并推送触发发布（支持 -Bump minor / -Version 1.2.0 / -DryRun）
.\scripts\release.ps1

# Linux / macOS
./scripts/release.sh
```

---

## 接入远端探针与目标机 Agent

1. 登录 `/admin` -> **探针与 Agent** -> 点击**新增节点**，选择角色（`probe` / `agent` / `both`）并填写节点地域与经纬度。
2. 创建完成后在弹窗中直接复制对应平台的部署命令（Linux systemd / Windows PowerShell / Docker）。一键安装脚本默认直接从 GitHub Releases（`https://github.com/PikachuCN/OwnCore.Ping/releases`）拉取对应架构预编译二进制并自动校验 `SHA256SUMS.txt`（支持指定版本、配置 GitHub 加速代理，或在离线内网环境切换为主控本地 `/downloads` 目录）；Docker Compose 默认使用 `ghcr.io/pikachucn/owncore-agent` 多架构镜像。
3. 需要下线或卸载节点时，可在 `/admin` -> **探针与 Agent** 页面点击节点行的**卸载**按钮向在线标准安装节点下发远程一键卸载指令，或点击**一键卸载代码**复制 Linux systemd（`/api/uninstall/agent.sh`）、Windows PowerShell（`/api/uninstall/agent.ps1`）、离线直执行代码及 Docker 清理命令。也可手动运行：

```bash
# 远端探测点模式（含断网本地 Spool 缓冲）
./owncore-agent \
  --server wss://ping.example.com/ws/node \
  --token ocp_your_node_token \
  --mode probe \
  --spool-dir ./spool \
  --spool-max-mb 32

# 目标主机监控 + 兼任探测点模式
./owncore-agent \
  --server wss://ping.example.com/ws/node \
  --token ocp_your_node_token \
  --mode both
```

---

## 环境变量说明

### 主控中心（`owncore-ping`）

| 变量名 | 默认值 | 说明 |
| --- | --- | --- |
| `OWNCORE_ADDR` | `:8080` | HTTP 监听地址 |
| `OWNCORE_DATA_DIR` | `./data` | SQLite 数据库与 GeoIP 数据目录 |
| `OWNCORE_AGENT_RELEASE_URL` | `https://github.com/PikachuCN/OwnCore.Ping/releases` | Agent 一键安装脚本默认使用的 GitHub Releases 基础地址 |
| `OWNCORE_DOWNLOADS_DIR` | `./build` | 可选：本地 `/downloads/` 目录路径（当安装源切换为主控本地目录时使用） |
| `OWNCORE_ADMIN_USER` | `admin` | 首次启动引导管理员用户名 |
| `OWNCORE_ADMIN_PASS` | （随机生成） | 首次启动引导管理员密码（留空则打印随机密码） |

### 远端探针 / Agent（`owncore-agent`）

| 变量名 | 默认值 | 说明 |
| --- | --- | --- |
| `OWNCORE_SERVER` | - | 主控 WebSocket 地址（例如 `wss://host/ws/node`） |
| `OWNCORE_TOKEN` | - | 后台生成的节点 Bearer Token |
| `OWNCORE_MODE` | `both` | 运行模式：`probe`、`agent`、`both` |
| `OWNCORE_SPOOL_DIR` | `./spool` | 断网本地 JSONL 缓冲目录 |
| `OWNCORE_SPOOL_MAX_MB` | `32` | 断网缓冲最大磁盘占用（MB） |

---

## 离线 GeoIP / ASN 数据库配置

登录 `/admin` -> **安全与 GeoIP**，可一键从内置多路镜像在线下载 `country.mmdb` 与 `GeoLite2-ASN.mmdb`，或在离线环境中直接上传本地 `.mmdb` 文件并热重载生效。未加载 MMDB 时系统自动启用启发式骨干识别兜底，不影响基础探测。

---

## 本地开发与验证

```powershell
# 后端纯 Go 静态检查与全量测试
$env:CGO_ENABLED = "0"
go vet ./...
go test -count=1 ./...

# 前端开发服务器（支持 ?demo=1 离线预览）
npm --prefix frontend install
npm --prefix frontend run dev

# 生产构建（前端 + Windows/Linux 双二进制）
.\scripts\build.ps1
```
