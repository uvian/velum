# Changelog

本项目遵循 [Semantic Versioning](https://semver.org/)，面向官方原版 `cedar2025/Xboard`（零修改核心源码）与 `XTLS/Xray-core v26.11.9+`。

---

## [Unreleased]

后续规划（见 [`docs/STATUS.md` §10.5](docs/STATUS.md)）：
- 持续追踪上游 `XTLS/Xray-core` 与 `cedar2025/Xboard` 演进；
- 生产集群多核高吞吐 `iperf3` 基准档案与跨节点全局异常聚合策略。

---

## [v0.6.1] - 2026-12-13

### Fixed — Go 控制流与停机并发细节修复
- **修复 `xray.Node.Reload` 在 `EADDRINUSE` 重试退避期间未及时跳出外层循环**（[`internal/kernel/xray/node.go`](internal/kernel/xray/node.go)、[`internal/kernel/xray/reload_test.go`](internal/kernel/xray/reload_test.go)）：
  - 为重试循环补充 `retryLoop:` 标签并在 `ctx.Done()` 时执行 `break retryLoop`（同时在 `attempt == 0` 入口检查 `ctx.Err()` 并改用可释放的 `time.NewTimer`），确保取消信号到来时不再额外尝试 `core.New`/`startInstance`，而是立即按原有逻辑安全回滚旧配置。
- **修复 `singbox.Node.Close()` 在 `watchProcess` 重拉阻塞时可能等待最多 10 秒的问题**（[`internal/kernel/singbox/node.go`](internal/kernel/singbox/node.go)、[`internal/kernel/singbox/node_test.go`](internal/kernel/singbox/node_test.go)）：
  - 使用独立小锁 `lifeMu` 管理 `lifeCtx`/`lifeCancel`，使 `Close()` 在获取 `n.mu` 之前即可立即取消 `lifeCtx`，实时打断 `watchProcess` / `flushDebouncedRestart` 持锁期间的 `waitFor` 阻塞，保证 `Close()` 与 `Healthy()` 毫秒级返回且 `-race` 全绿。

---

## [v0.6.0] - 2026-12-13

### Fixed & Improved (Backend) — Xray 同端口平滑重载、sing-box 生产可用性与 Gate 分片高并发优化
- **Xray 同端口零中断 `Reload()` 与零残留流量丢失**（[`internal/kernel/xray/node.go`](internal/kernel/xray/node.go)、[`internal/kernel/xray/traffic.go`](internal/kernel/xray/traffic.go)、[`cmd/velum/main.go`](cmd/velum/main.go)）：
  - 在监听层引入 `SO_REUSEPORT`（Linux/Unix）支持同端口新实例先行启动、旧实例后行优雅关闭的蓝绿重载，彻底消除 ACME 续期证书、主动封禁规则更新、REALITY `shortIds` 变更时的 `address already in use` 冲突；配置非法时旧实例不受影响。
  - 引入待上账流量池 `pendingTraffic`：在 `Reload()` 切换前及 `UpdateUsers()` 删除用户/更换 UUID 前自动排空旧计数器增量，彻底杜绝上报周期内的残留流量丢失；新增真实监听同端口重载与删用户/换 UUID 流量不丢失回归测试（[`internal/kernel/xray/reload_test.go`](internal/kernel/xray/reload_test.go)）。
- **`sing-box` 子进程内核生产可用性全面补齐**（[`internal/kernel/singbox/`](internal/kernel/singbox/)）：
  - 按协议区分就绪探活（TCP 协议拨号校验，纯 UDP/QUIC 协议 `tuic` / `hysteria2` 采用进程存活 + 短窗口稳定校验），避免误杀正常启动的 QUIC 子进程。
  - 新增后台进程退出监听、状态实时同步（异常退出后 `Running()` 准确返回 `false` 供面板感知 `kernel_status=false`）与指数退避自动拉起；为 `UpdateUsers()` 增加防抖合并重启；限制 `tag.log` 单文件大小并采用尾部定长读取消除 `tail()` 内存风险。
  - 集成轻量 `experimental.v2ray_api`（回环 gRPC stats）实现 `kernel.TrafficSampler`（[`internal/kernel/singbox/stats.go`](internal/kernel/singbox/stats.go)），补齐 `sing-box` 节点分用户流量回传面板能力。
- **`Gate` 高并发热路径分片锁优化**（[`internal/gate/gate.go`](internal/gate/gate.go)、[`internal/gate/stress_test.go`](internal/gate/stress_test.go)）：
  - 将全局单锁拆分为 64 分片用户表 + 原子在线/连接计数，在保持 LRU 驱逐、跨节点设备同步与令牌桶限速语义完全不变的前提下大幅降低多核热路径锁竞争，`-race` 全绿。
- **容器最小权限与供应链安全加固**（[`Dockerfile`](Dockerfile)、[`docker-compose.yml`](docker-compose.yml)、[`.github/workflows/release.yml`](.github/workflows/release.yml)）：
  - 运行时切换为非特权 `velum` 用户并授予 `cap_net_bind_service`，优化 builder 阶段 Go 缓存分层；在 Release 流水线中为二进制、插件包、校验和与 GHCR 镜像补充 SLSA 构建溯源签名（`actions/attest-build-provenance`）。

### Security & Performance (`AccessAudit v1.5.0`) — SSRF 纵深防御与查询索引优化
- **Webhook SSRF 纵深防护**（[`panel-plugin/AccessAudit/Services/AlertDispatcher.php`](panel-plugin/AccessAudit/Services/AlertDispatcher.php)）：
  - 禁用 HTTP 30x 自动重定向（`allow_redirects=false` + `CURLOPT_FOLLOWLOCATION=false` + `CURLOPT_REDIR_PROTOCOLS=0`），通过 `CURLOPT_RESOLVE` 固定预先校验通过的公网 IP，彻底拦截 DNS Rebinding、双记录投毒、IPv4-mapped IPv6、CGNAT/云厂商 IMDS（`169.254.169.254` / `100.100.100.200`）与非 HTTP(S) 协议。
- **复合索引迁移**：新增 [`2026_12_13_000001_add_action_time_index_to_v2_access_audit_logs_table.php`](panel-plugin/AccessAudit/database/migrations/2026_12_13_000001_add_action_time_index_to_v2_access_audit_logs_table.php) 加速按动作与时间窗口分页查询；在 CI 中纳入独立 PHP 单测 [`scripts/test-access-audit.php`](scripts/test-access-audit.php)。

### Changed (`AccessAudit v1.5.0`) — 后台新标签页入口与 3-Tab 审计看板 UI/UX 重构
- **后台入口改为新标签页打开**（[`InjectAdminEntryMiddleware.php`](panel-plugin/AccessAudit/Middleware/InjectAdminEntryMiddleware.php)）：侧边栏入口与插件卡片按钮统一添加 `target="_blank" rel="noopener"`、外链 SVG 图标与提示标题。
- **3-Tab 顶层信息架构与交互重构**（[`dashboard.blade.php`](panel-plugin/AccessAudit/resources/views/dashboard.blade.php)）：
  - 拆分「总览与趋势 / 用户画像 / 访问明细」三大顶层视图（支持键盘 `←/→` 与 `1/2/3` 快捷键），彻底消除 `scrollIntoView` 突兀跳转；异常预警收起状态持久化至 `localStorage`。
  - **KPI 聚焦与显式下钻**：点击违规/拦截 KPI 卡停留在总览并聚焦趋势图对应系列；点击卡片右下角 `查看明细 →` 或从榜单/画像下钻时切换至目标 Tab 并展示上下文返回条（`← 返回总览` / `← 返回用户画像`）。
  - **顶栏精简分层**：高危操作（清理历史）与低频项收入「更多 ⋯」，运维入口归入「运维管理 ▾」，「导出 CSV」移至访问明细工具栏右侧。
  - **筛选双向同步与 URL 持久化**：修复 `resetFilters()` 与清除节点芯片时的节点状态失步；明细日志默认跟随顶部全局时间窗（`6h/24h/7d`）并支持自定义时间段切换；去重重复的动作下拉与违规勾选框；通过 `URLSearchParams` + `history.replaceState` 持久化当前 Tab、时间窗、节点、画像用户与日志筛选条件。
  - **可搜索 Combobox 与统一确认弹窗**：将用户选择器升级为支持实时搜索与键盘导航的 Combobox，空状态直接展示「高危违规 / 高频活跃 Top 5」快捷芯片；替换升级中心两处原生 `window.confirm` 为统一自定义确认 Modal；明细时间列支持相对时间显示与完整时间戳悬停提示。

---

## [v0.5.2] - 2026-12-11

### Fixed (P0 Hotfix) — 根治客户端开启 Mux/XUDP 导致的进程级 Panic 与优化 Linux 零拷贝计费
- **根治 `common/mux.(*Session).Close` 强类型断言引发的进程级 Panic**（[`third_party/xray/patches/0001-usergate.patch`](third_party/xray/patches/0001-usergate.patch)）：
  - **根因**：此前 `DefaultDispatcher.Dispatch` 调用 `usergate.Limit(ctx, inbound)` 将 `inbound.Reader` 替换为 `*usergate.countReader`，而 Xray 上游在关闭 Mux XUDP 会话时（`common/mux/session.go:190,193`）对 `s.input.(*pipe.Reader)` 执行强制类型断言，导致任意开启 Mux + UDP（XUDP）的客户端在会话关闭/切换时触发 `panic: interface conversion: buf.Reader is *usergate.countReader, not *pipe.Reader` 并终止整个 `velum` 进程。
  - **修复**：新增 `usergate.LimitPair(ctx, inbound, outbound, wrapStatWriter)` 专供 `DefaultDispatcher.Dispatch` 使用——**只包装 `inbound.Writer`（上行）与 `outbound.Writer`（下行），绝不替换 `inbound.Reader` 或 `outbound.Reader`**，两者永久保持原始 `*pipe.Reader`，与 Xray 上游 `getLink()` 仅包装 Writer 的架构不变量完全一致；同步将 `activeLinks` 升级为双向链接对，`KickUser`/`KickNode` 同时中断上下行管道。
- **附带保护 Linux VLESS-Vision 零拷贝 `splice` 流量计费与限速生效**：
  - `app/dispatcher/default.go` 新增 `wrapStatWriter` 将 `usergate` 写入包装插进 `*dispatcher.SizeStatWriter` 内层，确保外层保持 `*dispatcher.SizeStatWriter`，不破坏 `proxy/proxy.go:772` 的 Linux `splice` 用户流量统计；
  - 对配置了单用户限速（`rate > 0`）的连接自动设置 `CanSpliceCopy = 3` 避免内核 `splice` 绕过令牌桶，未限速用户继续享受完整零拷贝性能。
- **回归守卫**：在 `third_party/xray/app/usergate/usergate_test.go`（`TestLimitPairPreservesPipeReadersAndOuterStatWriter`）与 `internal/kernel/xray/hotupdate_test.go`（`TestXrayDispatchMuxXUDPCloseNoPanic`）中直接构造真实 Xray `DefaultDispatcher` + `mux.NewServerWorker` + 带 `GlobalID` 的 XUDP 会话并执行 `worker.Close()`，完整复现生产崩溃栈并在 `-race` 下验证零 panic。

---

## [v0.5.1] - 2026-12-11

### Fixed — `AccessAudit v1.4.1` 看板环形图/暗黑模式布局修复 & Shadowsocks 全模式兼容修复
- **修复 `AccessAudit` 看板环形图错位、暗黑模式卡片文字对比度与柱状排版（`AccessAudit v1.4.1`）**：
  - **环形图偏移根因修复**：`dashboard.blade.php` 此前在带有 SVG `transform="rotate(-90 110 110)"` 属性的 `<circle class="donut-arc">` 上同时叠加了 CSS `transform-origin: 110px 110px` 与悬停 `transform: scale(1.035)`，导致现代浏览器二次平移原点、整个圆环飞出画布并遮挡下方「违规命中排行」模块。现将全部扇区统一收拢至 `<g transform="rotate(-90 110 110)">` 组内，悬停动效改为平滑 `stroke-width: 24 -> 30`，同时按圆周精确归一化最小扇区弧长防止溢出 360°，经真实无头浏览器逐像素验证圆环中心偏移为 `0.00px`。
  - **视觉对齐与暗黑模式对比度修复**：为集群 Bento `<button class="node-bento">` 显式声明 `color: hsl(var(--foreground))` 并为亮/暗主题根补齐 `color-scheme`，修复暗黑模式下节点卡片标题继承黑色原生按钮字色的问题；统一「环形图 + 水平柱状排行」双栏等高（`align-items: stretch; min-height: 296px`），将柱状排行每条记录包裹在独立圆角子卡片中避免滚动时进度条与标题视觉脱离，新增圆环/图例/柱状双向联动高亮与带上选中 `UID` 的下钻筛选；为 `.grid-2` 补充 `align-items: start` 消除空拉伸，并在升级中心清晰区分「插件当前 `v1.4.1`」与「最新 Velum Release」。
- **全面修复 Shadowsocks（经典 AEAD 与 Shadowsocks-2022）协议接入与热更新**：
  - **修复经典 AEAD Shadowsocks 报错 `shadowsocks: cipher/server_key required`**：官方 `cedar2025/Xboard` 仅对 `2022-blake3-*` 生成 `server_key`，对经典 AEAD（`aes-128-gcm` / `aes-256-gcm` / `chacha20-ietf-poly1305` / `xchacha20-ietf-poly1305`）下发的 `server_key` 恒为 `null`。现按协议族分流：经典 AEAD 不再要求 `server_key`，按 Xray-core v26 多用户规范将 `"method"` 写入每个 client，热更新 `buildMemoryUser` 补齐 `shadowsocks.Account.CipherType`。
  - **修复 Shadowsocks-2022 多用户密钥派生与 0 用户启动陷阱**：对齐官方 Xboard `Helper::uuidToBase64($uuid, 16|32)`（同时兼容预编码 base64 密钥透传），彻底消除原样传入 36 位 UUID 触发 `ErrBadKey` 的问题；修复 0 用户启动时 Xray `infra/conf` 退化为单用户 `ServerConfig`（无法热更且存在单钥放行风险）的问题，强制构建 `MultiUserServerConfig`；对不支持多用户的 `2022-blake3-chacha20-poly1305` 给出明确提示。
  - **默认开启 `network: "tcp,udp"`**：修复经典 Shadowsocks 未显式声明 `network` 时 Xray 默认仅监听 TCP 导致 Shadowrocket 等客户端 UDP 转发/DNS/QUIC 不通的问题；在 `velum -smoke` 与单元测试（`-race`）中新增经典 AEAD 与 SS-2022（含 0 用户启动后热增/轮换/热删）全套回归用例。

---

## [v0.5.0] - 2026-12-10

### Changed — 项目整体更名为 **Velum**（拉丁语：风帆 / 帷幕）与现网零中断一键迁移
- **节点侧全面脱敏更名为 `Velum`**：
  - GitHub 仓库更名为 `uvian/velum`（旧链接由 GitHub 自动透明重定向），GHCR 容器镜像切至 `ghcr.io/uvian/velum`，Go 模块路径迁至 `github.com/uvian/velum`。
  - 主命令与运行资产全面去 `xboard-core` 化：二进制 `velum`（`/usr/local/bin/velum`）、特权分离升级器 `/usr/local/sbin/velum-updater`、systemd 服务 `velum.service` / `velum-<name>.service` / `velum-updater.path`、运行用户 `velum`、目录 `/etc/velum` / `/var/log/velum` / `/var/lib/velum`、Bearer Realm `velum`、发行资产 `velum-linux-{amd64,arm64}` 与 `velum-plugin-AccessAudit.zip`。
  - 环境变量主前缀切换为 `VELUM_*`（全量向后兼容回退旧 `XBOARD_*`），Prometheus 指标前缀切换为 `velum_*`（同步更新 [`deploy/grafana-dashboard.json`](deploy/grafana-dashboard.json) 与 [`deploy/prometheus-alerts.yml`](deploy/prometheus-alerts.yml)），节点心跳请求头切换为 `X-Velum-*`。
- **现网一键平滑迁移（`scripts/install.sh --migrate`）**：
  - 针对正在运行旧版 `xboard-core` 的生产宿主机，执行 `install.sh --migrate` 或 `install.sh --upgrade`（亦会在交互向导中自动识别）即可自动预检新二进制（`-smoke`）、平移全部 `/etc/xboard-core/*.yaml`（自动改写内部日志/证书/状态路径）与 ACME 证书/sing-box 目录、无缝切换至 `velum*.service`（含自动延续 `velum-updater.path`）并在 10 秒内校验全部 `/healthz`；若任一实例异常则自动回滚恢复原 `xboard-core` 服务，原 `/etc/xboard-core/` 配置文件始终保留作为备份。
- **`AccessAudit v1.4.0` 无破坏兼容升级**：
  - 保留面板插件代码标识 `access_audit`、数据库表 `v2_access_audit_logs` 与 `/api/v2/plugin/access-audit/*` 路由，确保现网面板历史审计数据与配置零破坏；
  - `ReportController` 同时兼容 `X-Velum-*` 与旧 `X-Xboard-Core-*` 心跳头，`ReleaseUpgradeService` 指向 `uvian/velum` 并自动兼容 `velum-plugin-AccessAudit.zip` 与旧版 zip 包名；看板品牌与一键命令同步更新为 `Velum`。

---

## [v0.4.0] - 2026-12-10

### Added — 多机无感运维、诊断与后量子工具链
- **多实例总览与零依赖全链路体检（`install.sh --status` / `xboard-core -doctor`）**：
  - `cmd/xboard-core/doctor.go` 新增 `-doctor [-c config.yaml | -all] [-json]`，一屏核验本机全部实例的配置、面板实时拉取延迟/协议/用户数、REALITY `dest` TLS 1.3 + `X25519MLKEM768` + 证书链字节数、宿主机时钟偏移（通过面板 HTTP `Date` 头计算，零外部 NTP 依赖，防止 REALITY >90s 拒连）、BBR/qdisc 状态、本地 `/healthz` + `/metrics` 与 `sing-box` 就绪度。
  - `scripts/install.sh --status` 输出本机全部 systemd/Docker 实例的统一状态表（状态/内存 RSS/重启次数/健康检查）并串联 `-doctor -all`。
- **后量子密钥套装一键生成（`xboard-core -keygen-pqc`）**：
  - `cmd/xboard-core/keygen.go` 零额外依赖使用 Go 1.27 标准库 `crypto/ecdh`、`crypto/mldsa`、`crypto/mlkem` 一键生成 REALITY X25519、`mldsa65Seed`/`pqv`、VLESS ML-KEM-768 `decryption`/`encryption` 以及可直接粘贴至 `AccessAudit` 的 `pqc_subscription_overrides` 规则（支持 `-json` 与 `-node-match`）。
- **特权分离无感节点升级（`upgrade.enabled` + `xboard-core-updater.path`）**：
  - 节点进程继续保持非 root 只读最小权限运行；开启 `install.sh --enable-auto-upgrade` 后，收到面板下发的严格稳定版本 `vX.Y.Z` 时仅向 `/var/lib/xboard-core/upgrade.want` 写入版本号（带 10 分钟防抖且拒绝降级与非法字符）。
  - 独立 root systemd path 单元 `/usr/local/sbin/xboard-core-updater` 强制从官方 GitHub Release 下载、校验 `SHA256SUMS.txt`、对新二进制执行 `-smoke` 多协议预检后才备份 `.bak` 替换并重启全部实例，若 10 秒内 `/healthz` 失败则自动回滚至 `.bak`。
- **官方 `sing-box` 按需自动安装（子进程隔离不膨胀主程序）**：
  - `scripts/install.sh` 探测到 `hysteria` / `tuic` / `anytls` 且宿主机缺少 `sing-box` 时，自动提示下载最新稳定版官方 `SagerNet/sing-box` 并自检安装至 `/usr/local/bin/sing-box`（亦支持 `--install-singbox` 单独执行），保持主二进制零依赖膨胀。
- **开箱即用 Prometheus Alertmanager 告警模板**：新增 [`deploy/prometheus-alerts.yml`](deploy/prometheus-alerts.yml)，覆盖进程离线、面板同步中断、0 用户、REALITY 伪装目标故障/缺 PQC、ACME 证书 14d/3d 临期、用户/节点并发限流、审计队列丢弃与重载失败等 11 条核心告警。

### Added — `AccessAudit v1.3.0` 集群视图、用户可视化画像与一键升级中心
- **多节点集群 Bento 状态视图**：节点随 `/rules` 与 `/report` 零额外请求携带 `X-Xboard-Core-{Version,Kernel,Protocol,Upgrade-Cap}` 元信息；`GET /admin/stats` 新增 `nodes` 集群列表（在线/空闲/离线、版本过期标示、协议端口、命中量、活跃用户、违规占比），看板借鉴 `routehelm` 高密度 Bento 卡片与清晰中文排版，点击节点卡片即可联动全页筛选。
- **用户访问地址可视化画像（环形图 + 柱状图 + 主域名归并）**：
  - 新增 `GET /admin/users`（可检索活跃用户选择器）与 `GET /admin/user-profile`（支持 `group_by=root_domain` 主域名归并与 `group_by=host` 完整主机名切换，返回 Top 12 + 其他占比、动作构成、活跃节点分布、源 IP `/64` 与用户时间轴）。
  - 看板新增纯原生交互式 SVG **环形占比图**（悬停高亮放大并实时更新中心读数、点击扇区下钻日志）与 **水平柱状排行图**（支持「环形+柱状 / 仅环形 / 仅柱状」自由切换及一键封禁），所有榜单/异常预警/日志行均支持一键直达用户画像。
- **跨节点异常聚合与多渠道告警推送**：`anomaly_alerts` 识别单用户跨 ≥2 台节点并发触发违规/突发并自动升级告警级别；新增 `AlertDispatcher` 支持 Telegram 与带 SSRF 内网防护的企业微信 / 飞书（含签名）/ Discord / Bark / 通用 Webhook，并在升级中心提供「测试告警推送」按钮。
- **版本与一键升级中心（`ReleaseUpgradeService`）**：
  - 看板内置「升级中心」弹窗，实时检测官方最新稳定版 Release，支持 **一键升级面板插件**（强制校验 `SHA256SUMS.txt` + Zip Slip & 符号链接防护 + 自动备份至 `storage/app/access-audit-backups/`；只读容器自动降级为可复制命令与下载链接）以及 **一键向节点集群下发目标升级版本**（`desired_version` 写入 `/rules` ETag 即时传播）。

### Security & CI — 内核强跟踪与安全稳定发布门禁
- **编译产物零已知漏洞清零（`govulncheck -mode=binary` 0 CVE）**：将 Go 基线升级至 `go 1.27.5` 并同步升级 `github.com/pion/dtls/v3 v3.1.16`、`golang.org/x/net v0.65.0`、`golang.org/x/crypto v0.61.0`，一举清除 `go1.27.0` 标准库与传递依赖中的 27 条已知 CVE（涵盖 HTTP/2 DoS、`crypto/tls` ECH、`crypto/x509`、DTLS 与 `openpgp`）；CI 与 `audit-xray-upgrade.sh` 升级为对最终编译二进制执行 `govulncheck -mode=binary` 强制门禁。
- **内核强跟踪与安全评估流水线**：新增 [`scripts/audit-xray-upgrade.sh`](scripts/audit-xray-upgrade.sh) 并全面升级 `scripts/bump-xray.sh` 与 `.github/workflows/upstream-watch.yml`：每日自动跟踪 `XTLS/Xray-core` 正式稳定版（严格过滤 Pre-release/Draft + 默认 72 小时稳定期观察，紧急 CVE 可手动 `force=true` 立即跟进），自动生成敏感集成面 diff、`REALITY` 关键符号检查、`scripts/verify.sh` 与 `govulncheck -mode=binary` 评估报告并提审 PR 触发全量 E2E，**绝不未经安全稳定评估直接发版**；同步监控 `cedar2025/Xboard` 节点契约 5 个核心文件变更。
- **E2E 回归守卫扩充至 32 项**：新增 `11g`（真面板复现 `code=2` 撞旧 Shadowsocks → 验证 `-probe -node-type vless` 与 `AccessAudit` 审计归属精确命中 REALITY 节点）与 `11h`（集群 `stats.nodes`、用户主域名归并画像、`desired_version` 升级下发传播、`-keygen-pqc` 与 `-doctor` 全链路校验）。

---

## [v0.3.1] - 2026-12-10

### Added — 面板协议实时探测确认、`node_type` 跨协议防撞号与同机多端口多实例
- **显式协议限定（`node.node_type` / `XBOARD_NODE_TYPE`）**：针对从旧版 V2board/Xboard 迁移的面板中「老节点 `code` 与新节点 `id` 相同，官方 V2 `ServerV2` 中间件忽略 `node_type` 且按 `code` 优先匹配导致跨协议拉错节点」的真实生产痛点，`internal/panel/client.go` 新增 `NewWithType()` 与 V1 UniProxy 自动切换（`/api/v1/server/UniProxy/{config,user,push,alive,status}`，自动携带 `node_type` 并拆分流量/在线/负载上报；计费 `push` 失败返回错误触发上层回滚，`alive`/`status` 失败仅告警防重复计费）。无需修改面板数据库或源码，即可精确命中任意协议节点（`vless` / `trojan` / `vmess` / `shadowsocks` / `hysteria` / `tuic` / `anytls`）。
- **内置 `-probe` 协议探测命令**：`xboard-core -probe [-c config.yaml | -api-host ... -node-id ... -node-type ...] [-json]` 直接复用节点内置 HTTP 客户端从面板拉取真实返回的协议、安全模式（`reality`/`tls`/`none`）、传输方式、监听端口、SNI、可用用户数与推荐内核（`xray`/`singbox`），零 Python/curl 依赖且不受 WAF `Python-urllib` 拦截。
- **引导式安装脚本 `scripts/install.sh` 全面升级**：
  - **安装前实时探测与交互确认**：写入配置前自动调用 `xboard-core -probe -json` 展示从面板实际拉取的协议/安全/端口/SNI/用户数，并做宿主机端口占用与 0 用户预警；若与面板配置不符，可当场在菜单中点选实际协议通过 `node_type` 重新拉取直至确认；针对 `hysteria`/`tuic`/`anytls` 自动开启 `kernel.singbox: true`，非 REALITY 节点自动跳过冗余的 `legacy_x25519` 询问。
  - **同机多端口多节点部署**：再次运行脚本检测到默认实例后，自动引导选择「新增独立节点实例（同机不同端口并跑）」或「覆盖重装默认实例」，并支持 `--name <inst>`、`--node-type <proto>`、`--api-listen <ip:port>`、`--singbox true|false`。每个实例自动隔离 systemd 服务（`xboard-core-<name>.service`）、配置文件（`/etc/xboard-core/<name>.yaml`）、审计日志、ACME 证书/sing-box 状态目录以及本地监控端口（自动顺延分配 `127.0.0.1:8091+`）；Docker 模式同样支持独立目录 `/opt/xboard-core-<name>` 与容器名；`--upgrade` / `--rollback` / `--uninstall` 全面适配多实例批量/单实例管理。
- **启动/重载关键摘要可见性**：即使在生产默认 `log.level: warning` 下，`runner.apply` 启动或重载内核后仍向 stderr 输出一行精简摘要（`xboard-core: started tag=... kernel=... protocol=... security=... network=... port=... users=... api=...`），排障一目了然。
- **`AccessAudit v1.2.1` 审计归属防撞号**：`ReportController::store()` 在请求携带 `node_type` 时同步通过 `ServerService::getServer($nodeId, $nodeType)` 精确定位真实节点 ID，防止历史迁移 `code` 撞号导致审计日志归属到旧协议节点。

---

## [v0.3.0] - 2026-12-10

### Added — 后量子（PQC）纵深防御
- **REALITY `dest` 后量子与证书体量探活**：`internal/kernel/xray/reality_probe.go` 新增 TLS 1.3 协商曲线检测（识别 `X25519MLKEM768`）与伪装目标证书链 DER 字节数采集（`>= 3500B` 为开启 `mldsa65Seed` 的推荐安全阈值），暴露 Prometheus 指标 `xboard_core_reality_dest_pqc`、`xboard_core_reality_dest_cert_bytes`，当开启 `mldsa65Seed` 但 `dest` 证书链过小时自动输出明确 `WARN` 告警。
- **服务端 ECH 支持（非 REALITY TLS 节点）**：兼容官方 Xboard `tls_settings.ech` 对象格式（`{"enabled":true,"key":"...","key_path":"..."}`）、独立 `ech_server_keys` / `echServerKeys` 以及节点本地兜底配置 `cert.ech_server_keys`（环境变量 `XBOARD_CERT_ECH_SERVER_KEYS`，支持标准 Base64、PEM `-----BEGIN ECH KEYS-----` 与 `@/path/to/ech.pem` 文件路径），构建期前置校验 `ECHKeySetList` 合法性。
- **`AccessAudit v1.2.0` 按客户端 UA 精准注入后量子参数**：在保留 Clash/Mihomo `support-x25519mlkem768: true` 自动注入的同时，新增 `inject_pqc_vless_uri` 与 `pqc_subscription_overrides`（`<节点关键词或 *> | pqv=<mldsa65Verify> | enc=<vlessEncryption>`），仅对现代 PQC 客户端 UA（v2rayN / v2rayNG / Shadowrocket / Hiddify / Happ / NekoBox / Streisand / Karing / Mihomo）注入 `pqv` 与 `encryption`，老客户端原样返回零断连。

### Fixed — 后量子语法兼容
- **修复 VLESS Post-Quantum `decryption` 校验**：`internal/kernel/xray/builder.go` 由字面量匹配修正为匹配真实上游 `Xray-core v26.x` 语法前缀 `mlkem768x25519plus.<mode>.<sec>s.<keys...>`，并在 `-smoke` 矩阵新增 `vless/tcp/pq-encryption` 冒烟用例。

### Security & Runtime Hardening
- **用户删除/封禁/到期/换密即时踢断存量连接**：在 `third_party/xray/app/usergate` 新增活跃链路注册表与 `KickUser(tag, email)` / `KickNode(tag)`（同步更新 `0001-usergate.patch`，侵入上游仅 `+20 -1` 行），`xray.Node.UpdateUsers` 删用户与 `Close()` 时立即中断该用户全部存量长连接，消除「面板已封禁/换 UUID 但旧连接长期存活」的安全窗口，并暴露 `xboard_core_kicked_conns_total` 指标。
- **单节点全局并发连接数上限（`gate.max_conns_per_node`）**：`internal/gate` 新增 O(1) 节点级活跃连接计数与 `MaxConnsPerNode` 上限（环境变量 `XBOARD_GATE_MAX_CONNS_PER_NODE`，支持 `SIGHUP` 不中断热调整），超限返回 `gate.ErrNodeConnLimit` 并记录 `xboard_core_node_conn_limit_rejects_total`。
- **本地监控与审计预览 API 可选 Bearer Token 鉴权**：新增 `api.token`（`XBOARD_API_TOKEN`，支持 `SIGHUP` 热轮换），使用 `crypto/subtle.ConstantTimeCompare` 保护 `/metrics` 与 `/audit/recent`（`/healthz` 保持放行），便于跨机 Prometheus 安全抓取。

### Added — `AccessAudit v1.2.0` 运营闭环与看板 UI 升级
- **异常行为预警与看板一键封禁 API**：
  - `GET /api/v2/plugin/access-audit/admin/stats` 新增 `anomaly_alerts`，自动识别周期内高频违规（`anomaly_threshold_violations`）与近 1 小时高频突发用户（`anomaly_threshold_hits`）。
  - 新增 `GET/POST /api/v2/plugin/access-audit/admin/block-rules` 接口，安全合并写入插件 `block_rules` 并自动刷新统计缓存，`xboard-core` 通过 ETag/304 增量同步生效。
- **审计看板 UI/UX 全面优化（`dashboard.blade.php`）**：
  - 新增顶部异常预警横幅（带一键下钻排查）、KPI 卡片微比例条与点击直达筛选、趋势图交互式图例开关与 `ResizeObserver` 自适应重绘；
  - 明细表新增快速分流标签（全部 / 仅违规 / 仅拦截 / 放行）、活跃筛选条件芯片、一键复制源 IP/域名、骨架屏加载、吸顶表头、`AbortController` 防并发乱序与全局快捷键（`/`、`r`、`Esc`）；
  - 热门域名与明细日志均支持一键「封禁」弹窗（可选 `domain:` 整域或 `full:` 精确主机）及「节点主动拦截规则管理」弹窗，保持零外部 CDN、零内联事件处理（防 XSS）与 Firefox 容器凭据回退兼容。

### Operations, CI & Evaluation
- **GitHub Actions 全面升级至 Node 24 原生版本**：`ci.yml`、`e2e.yml`、`release.yml`、`upstream-watch.yml` 全部升级至 `actions/checkout@v7`、`actions/setup-go@v7`、`actions/upload-artifact@v7` 及 `docker/*` Node 24 原生大版本，消除 Node 20 弃用告警；CI 新增 Dashboard JS 语法/XSS 卫生与 Grafana JSON 校验，E2E 新增断言 `11f`（一键封禁 CRUD + v0.3.0 指标）。
- **Grafana 监控模板升级**：[`deploy/grafana-dashboard.json`](deploy/grafana-dashboard.json) 补全 PQC 就绪度、伪装证书体量、ACME 证书剩余天数、存量连接踢断与用户/节点并发限流面板。
- **稳定性/安全性全面评估与原 `Xboard-Node` 量化对比**：新增 [`docs/EVALUATION-VS-XBOARD-NODE.md`](docs/EVALUATION-VS-XBOARD-NODE.md)，从依赖与 CVE（`govulncheck`）、二进制体积、内存与长稳实测、并发安全、PQC 与安全默认及替换适用边界给出完整量化评定。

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
