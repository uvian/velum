# Changelog

本项目遵循 [Semantic Versioning](https://semver.org/)，面向官方原版 `cedar2025/Xboard`（零修改核心源码）与 `XTLS/Xray-core v26.11.9+`。

---

## [Unreleased]

后续规划（见 [`docs/STATUS.md` §10.5](docs/STATUS.md)）：
- 后量子纵深演进：待面板与主流客户端普及后支持 `REALITY mldsa65Seed` / `VLESS Encryption (mlkem768x25519plus)` 一键下发与订阅模板联动、服务端 ECH 下发评估。
- 上游持续追更与多节点集群级可观测性增强。

---

## [v0.2.2] - 2026-12-10

### Security & Fixed
- **P0 `go-resty` 重试日志 token 脱敏**：在 `internal/panel/client.go` 中为 `resty.Client` 注入基于 `slog` 的自定义 `redactedRestyLogger`（通过 `SetLogger` 接管重试 WARN/ERROR/DEBUG 日志），在落盘前统一经过 `scrub()` 与当前客户端 `token` / `machine_id`（含 URL 编码形式）脱敏，彻底拦截瞬时超时/RST 重试时默认 logger 向 stderr 打印原始 `?token=` URL 的泄露路径，并补充端到端重试单测（`TestRedactedRestyLoggerLevels`、`TestRestyRetryLogsRedactToken`、`TestRestyRetryExhaustedRedactsMachineAndToken`）。
- **P1 审计看板凭据回退与 Firefox 容器兼容（`AccessAudit v1.1.2`）**：
  - `dashboard.blade.php` 改为严格优先读取实时 `XBOARD_ACCESS_TOKEN`（`localStorage` / `sessionStorage`），所有管理接口（`/stats`、`/logs`、`/export`、`/purge`）统一经 `fetchWithAuth` 顺次尝试候选凭据；遇 `401/403` 自动清理失效的旧手动键 `access_audit_admin_token` 并回退重试，顶栏展示命中的凭据来源，失败时展示已尝试凭据链路与自动清理提示，并支持跨标签页 `storage` 事件失效旧缓存与「重新自动识别」。
  - `InjectAdminEntryMiddleware.php` 将左侧菜单与插件卡片的「审计看板」链接改为默认同标签页跳转（移除 `target="_blank"`，仍支持 `Ctrl`/中键新开），避免 Firefox 容器扩展下新开标签落入空白容器丢失 `XBOARD_ACCESS_TOKEN`；E2E `11e` 新增回归守卫。

### Added
- **P1 单用户并发连接数上限（`gate.max_conns_per_user`）与高并发限速压力验证**：
  - `internal/gate` 新增 `MaxConnsPerUser`（默认 `0` 不限，支持 YAML `gate.max_conns_per_user`、环境变量 `XBOARD_GATE_MAX_CONNS_PER_USER` 与 `SIGHUP` 不中断热调整），超限时返回 `gate.ErrConnLimit` 并暴露独立 Prometheus 指标 `xboard_core_conn_limit_rejects_total`，防止单用户 BT/多线程下载器耗尽节点端口与 FD。
  - 新增 48 协程高并发竞态压测（`TestGateHighConcurrencyStress`、`BenchmarkGateAdmitTrackRelease`）及 8 路并发流令牌桶限速精度集成测试（`TestMultiStreamRateLimitAccuracyAndConnLimit`，4 Mbps 目标实测稳态 499.98 KB/s，偏差 < 0.01%，8/8 流零饥饿且关闭后 `ActiveConns` 严格归零）。
- **P2 节点侧 ACME 自动证书管理（HTTP-01 / DNS-01，`internal/certmgr`）**：
  - 直接复用已引入的 `golang.org/x/crypto/acme`（零新增第三方云 SDK 依赖），按面板 `cert_config`（`cert_mode` / `mode` = `http` / `dns` / `self`）自动为非 REALITY TLS 节点（VLESS+TLS+xhttp / Trojan / AnyTLS / TUIC / Hysteria2）签发与续期 ECDSA P-256 证书，原子写盘（私钥 `0600`）并每 12 小时自动巡检续期后无缝重载内核，同时暴露 `xboard_core_cert_expiry_timestamp` 指标。
  - HTTP-01 仅在校验窗口期按需启动并立即释放临时监听端口；DNS-01 内置原生 **Cloudflare v4 API**（兼容 `CF_DNS_API_TOKEN` / `CF_API_KEY`+`CF_API_EMAIL`，支持泛域名）与标准 **`httpreq` webhook** 协议，方便对接任意 DNS 服务商。
- **P2 上游追更核查与后量子加密（PQC）评估**：
  - 核对截至 2026-12-10 上游状态：`XTLS/Xray-core v26.11.9` 与 `cedar2025/Xboard d826a3b` 仍为最新正式基线，无契约漂移；将后量子加密（`X25519MLKEM768`、`REALITY mldsa65Seed`、`VLESS Encryption mlkem768x25519plus` 与 ECH）生态评估写入 [`docs/STATUS.md` §10.5](docs/STATUS.md)。

---

## [v0.2.1] - 2026-11-30

### Fixed
- **Xboard 后台一键看板按钮兼容 Nginx 静态规则（PR #5，`AccessAudit v1.1.1`）**：将管理后台入口注入脚本由外部 `/plugin/access-audit/admin-entry.js` 路由改为在 `InjectAdminEntryMiddleware` 中直接内联 `<script data-access-audit-entry="1">`，彻底规避宝塔 / 1Panel / 标准 Laravel Nginx 配置中 `location ~ .*\.(js|css)$` 返回静态 404 的问题；同时增强侧边栏与插件卡片 DOM 选择器容错。

### Changed
- **插件发布包改为 `.zip`**：`.github/workflows/release.yml` 产物切换为 `xboard-plugin-AccessAudit.zip`（内含 `AccessAudit/config.json`），支持在 Xboard 后台「插件管理 → 上传插件」直接一键安装/覆盖升级。

---

## [v0.2.0] - 2026-11-30

### Added
- **主动域名/IP 拦截闭环（PR #4）**：
  - 面板插件 `AccessAudit v1.1.0` 新增 `block_rules` 配置（并兼容 `violation_rules` 行首 `block:` 前缀）与 `GET /api/v2/plugin/access-audit/rules`（复用 `server.v2` 鉴权，支持 ETag / 304）。
  - 节点端新增 `panel.Client.AuditRules` 定时增量拉取与防炸路由编译（坏正则、坏 CIDR、缺失 geodata 仅跳过告警绝不拖垮节点），拦截命中自动以 `action=block` 回流审计日志。
- **Xboard 管理后台一键跳转审计看板 & 现代化 UI 重构（零修改 Xboard 核心）**：
  - 新增 Octane 安全的 `InjectAdminEntryMiddleware`，自动在管理后台左侧导航栏（适配展开/折叠态）与插件卡片注入「审计看板」按钮（支持 `enable_admin_button` 开关，README 提供 Markdown 快捷链接兜底）。
  - 按 `cedar2025/xboard-admin-dist` 的 **shadcn/ui Slate** 令牌体系彻底重构 `dashboard.blade.php`：首帧无闪烁同步 `vite-ui-theme` 亮/暗主题、新增「返回 Xboard 后台」按钮、5 张 KPI 概览卡、纯原生零外部 CDN 交互式 SVG 趋势图、精确时间区间筛选、30s 自动刷新与页内清理弹窗/Toast。
  - `AdminAuditController::stats` 新增 30s Cache（支持 `nocache=1` 强刷）、`blocked_rows`、`active_block_rules` 及兼容 MariaDB/SQLite 的分桶 `timeline`。
- **REALITY `dest` 后台健康探活 & 可观测性扩展**：
  - 启动及每 6 小时异步验证 REALITY `dest` 的 TLS 1.3 握手、证书有效性与 `h2` ALPN，暴露 `xboard_core_reality_dest_ok`、`xboard_core_reality_dest_rtt_ms`、`xboard_core_audit_block_rules`、`xboard_core_build_info`。
  - 新增 `kernel.outbound_strategy`（`AsIs` / `UseIP` / `UseIPv4` / `UseIPv6` / `UseIPv4v6` / `UseIPv6v4`）配置项与环境变量 `XBOARD_OUTBOUND_STRATEGY`。
  - 新增 Prometheus + Grafana 监控模板 [`deploy/grafana-dashboard.json`](deploy/grafana-dashboard.json)。

### Fixed & Hardened
- **已有长连接动态调速**：`third_party/xray/app/usergate` 升级为引用计数令牌桶 + `fastRate` 免锁快路径，已建连接在 `0 <-> >0` 限速切换时实时生效且关闭后自动回收内存（同步更新 `0001-usergate.patch`）。
- **消除 Xray 访问日志刷屏**：非 `debug` 日志级别默认设置 `AccessLog: "none"`，防止刷爆 `journald` / Docker 日志并避免明文泄露目标域名。
- **修复 HTTP 304 下 `LastPullOK` 停滞**：每次拉取成功（含 304）均刷新 `xboard_core_last_pull_ok_timestamp`，消除 Prometheus 存活告警误报。
- **异步解耦审计上报**：`internal/audit` 改为有界异步发送 worker（队列上限 16、退出有界超时 3s），慢面板不再反压事件采集。
- **路由编译器修复**：`compilePanelRoute` 正确识别裸 IPv4/IPv6 与 `full:` / `regexp:` / `keyword:` / `domain:` 前缀。
- **WS 与机器模式加固**：握手响应头行长/数量上限、`opPing`/`opPong` 自动续期 `readIdle`、`ctx.Done()` 立即唤醒阻塞读、`signalWS` 杜绝丢失 `false`、`supervisor.reconcile` 互斥串行、停止等待 + `gate.RemoveNode`、`Kernel.Reload` 携带最新用户集、补齐 `finger()` 关键字段。
- **CI / E2E / 发版加固**：`release.yml` 通过 `-ldflags "-X main.version=${VERSION}"` 注入真实版本号；`e2e.yml` 去重 PR 双触发；`linux-e2e.sh` 增加 `apt-get` 3 次重试并新增断言 `11d`（主动拦截闭环）与 `11e`（后台入口注入与趋势接口），总计 **29/29 断言通过**。

---

## [v0.1.0] - 2026-11-29

### Added
- **Xboard 原生访问审计与 REALITY 兼容插件（`panel-plugin/AccessAudit v1.0.0`，PR #1）**：
  - 零侵入修改官方 `cedar2025/Xboard`：独立 MariaDB/InnoDB 表 `v2_access_audit_logs`、违规规则标红与异步 Telegram 告警（10 分钟去重）、每日 03:30 分批定时清理、CSV 导出与可视化看板。
  - `InjectClashMlkemMiddleware` 零源码侵入自动为 ClashMeta 订阅中的 REALITY 节点补齐 `support-x25519mlkem768: true`。
- **节点侧生产化核心能力（PR #1 / #2 / #3）**：
  - 防设备数激增闸门（IPv6 `/64` 聚合 + 活跃连接 1:1 追踪 + 短宽限期 `IdleGrace` + 空闲旧 IP LRU 驱逐 + 跨节点 `sync.devices` 融合）。
  - `RouteOnly=true` 入站域名嗅探（TLS SNI / HTTP Host / QUIC）与非阻塞窗口聚合 gzip 审计上报。
  - REALITY 过渡兼容开关 `kernel.reality_allow_legacy_x25519`（支持 `SIGHUP` 不中断热切换）。
  - 一键引导安装/升级/10 秒回滚脚本 [`scripts/install.sh`](scripts/install.sh)、零配置 `.env` 驱动的 [`docker-compose.yml`](docker-compose.yml) 与加固版 [`deploy/xboard-core.service`](deploy/xboard-core.service)。
  - 多架构静态二进制（`linux/amd64`, `linux/arm64`）、SHA256 校验、GHCR 多架构镜像及每周上游 `Xray-core` 自动追更流水线。

### Security & Stability Audit Fixes (Pre-v0.1.0, PR #2 / #3)
- 修复 `UpdateUsers` 走 `proxy.UserManager` 热更新与 UUID 轮换旧凭据吊销；
- 修复 `usergate.Limit` 在出站失败/XTLS-Vision splice 时的连接释放泄漏（`defer done()`）；
- 修复默认直连出站策略为 `AsIs`（Happy Eyeballs v2 自适应纯 IPv4 / 双栈宿主机）；
- 修复 `wsclient` 收到 `opClose` 时的 FD 泄漏、`validateRealityDest` SSRF 边界、令牌桶并发饥饿、流量上报失败丢计费流量；
- 修复插件看板存储型 XSS、CSV 公式注入、同步 Telegram 阻塞、Gzip Bomb、ReDoS 与 FQDN 尾部点绕过、布尔字符串解析及 MariaDB 索引对齐分批删除；
- 修复 `upstream-watch.yml` 命令注入与 `install.sh` 交互式 TTY / SIGPIPE / SHA256 校验问题。
