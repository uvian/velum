# 生产部署、灰度上线与持续升级指南

面向 **官方原版 `cedar2025/Xboard`（MariaDB）+ 纯 Xray REALITY 节点** 的零侵入生产落地手册。

---

## 1. 面板侧：安装原生审计与 REALITY 兼容插件（零修改 Xboard 核心源码）

1. **推荐（Web 后台一键上传 `.zip`）**：从 GitHub Release 下载最新 `xboard-plugin-AccessAudit.zip`（`v1.1.1+`），进入 Xboard 管理后台 → **插件管理** → 点击 **「上传插件」** 自动安装或覆盖升级（无需 SSH）。
   - 或手动复制到插件目录：`cp -r panel-plugin/AccessAudit /path/to/xboard/plugins/AccessAudit`。
2. 点击 **安装** → **启用**（若面板使用 Octane，安装/升级后重启一次面板容器使新路由与中间件生效）。
   - 安装时自动在 MariaDB 中创建独立表 `v2_access_audit_logs`（InnoDB + utf8mb4 + 前缀复合索引），**不修改 Xboard 任何原有表**。
   - **注意**：升级请直接上传覆盖，不要点击「卸载」（卸载会触发迁移 `down()` 删除历史审计表）。
3. 在插件配置中确认以下关键项：
   - `启用访问审计入库`：`true`
   - `在 Xboard 后台注入「审计看板」快捷按钮`：`true`（零改源码，强刷后台即可在左侧导航栏与本插件卡片一键直达看板）
   - `日志保留天数`：建议 `14`（内置 `schedule()` 每日凌晨 03:30 分批清理，防大事务锁表）
   - `违规域名规则`（`violation_rules`）：按需填写（支持 `*.example.com`、`full:a.com`、`keyword:xxx`、`regex:...`；行首加 `block:` 可同时下发节点主动拦截）
   - `节点主动拦截规则`（`block_rules`）：独立填写需要节点直接在 Xray 路由层阻断（`action=block`）的域名 / IP / CIDR
   - `Clash/Mihomo REALITY 订阅自动注入 support-x25519mlkem768`：`true`（**零改动原版 `ClashMeta.php`**，让新版 Mihomo 直连上游 `Xray-core v26.11.9+`）
4. 打开可视化审计看板（支持与 Xboard 后台 `vite-ui-theme` 亮/暗主题同步）：
   ```text
   https://<你的面板域名>/plugin/access-audit/dashboard
   ```

---

## 2. 节点侧：一键引导部署、升级与 10 秒回滚

### 2.1 一键引导安装 / 升级（推荐，支持 `systemd` 或 `Docker Compose`）

```bash
# 首次交互式安装（自动下载对应架构 Release 二进制 + SHA256 校验 + 写入加固 systemd 服务）
curl -fsSL https://raw.githubusercontent.com/uvian/xboard-core/main/scripts/install.sh | sudo bash

# 平滑升级到最新版（保留配置，自动备份旧二进制到 .bak）
curl -fsSL https://raw.githubusercontent.com/uvian/xboard-core/main/scripts/install.sh | sudo bash -s -- --upgrade
```

也可直接克隆源码自行构建（`make vendor && make build`），或使用零配置 `.env` 驱动的 [`docker-compose.yml`](../docker-compose.yml) 启动容器。

关键配置建议（REALITY 生产节点，`/etc/xboard-core/config.yaml`）：

```yaml
Log:
  Level: warning             # 生产推荐 warning（非 debug 自动关闭 Xray stdout 访问日志防刷屏）

Kernel:
  Xray: true
  Singbox: false
  AllowPrivateTargets: false
  OutboundStrategy: AsIs     # 默认 AsIs（Happy Eyeballs 自适应纯 IPv4/双栈），可选 UseIPv4/UseIPv6 等
  # 默认 false 严格对齐上游 XTLS/REALITY（配合 AccessAudit 插件自动为新版 Mihomo 注入 ML-KEM768）；
  # 迁移过渡期可临时改为 true 并执行 `sudo systemctl reload xboard-core` (SIGHUP 不断流生效)，
  # 等全部用户刷新订阅后再改回 false。
  RealityAllowLegacyX25519: false

Gate:
  IPv6PrefixLen: 64          # 聚合 IPv6 隐私地址，彻底消除单机变多设备
  IdleGraceSec: 30           # 连接全关后短宽限期
  IdleEvictSec: 15           # 切网换 IP 时 LRU 驱逐空闲旧 IP
  SyncRemoteDevices: true    # 融合跨节点设备状态

Audit:
  Enabled: true
  ReportToPanel: true
  FlushEverySec: 30
  BlockSyncEverySec: 300     # 定时拉取面板主动拦截规则（带 ETag/304）
  LocalFile: /var/log/xboard-core/audit.jsonl  # 可选本地 JSONL 滚动备份
```

### 2.2 出现任何异常：10 秒一键回滚

```bash
curl -fsSL https://raw.githubusercontent.com/uvian/xboard-core/main/scripts/install.sh | sudo bash -s -- --rollback
```

### 2.3 监控接入（Prometheus + Grafana）

节点在 `127.0.0.1:8090/metrics` 暴露标准 Prometheus 指标（含 `xboard_core_build_info`、`xboard_core_active_conns`、`xboard_core_last_pull_ok_timestamp`、`xboard_core_reality_dest_ok`、`xboard_core_reality_dest_rtt_ms`、`xboard_core_audit_block_rules` 等），可直接导入仓库内置模板 [`deploy/grafana-dashboard.json`](../deploy/grafana-dashboard.json)。

---

## 3. 上线前“三步灰度法”清单

| 阶段 | 范围与周期 | 核心观测项 | 通过判据 |
| :--- | :--- | :--- | :--- |
| **Step 1** | 1 台测试 VPS，跑 **72 小时** | `curl http://127.0.0.1:8090/metrics`、`curl http://127.0.0.1:8090/audit/recent` | 内存 RSS、Goroutine、FD 曲线平稳；`reality_dest_ok=1`；新版 Mihomo 与 Shadowrocket 均正常建连；手机反复切 5G/Wi-Fi 与 IPv6 环境下无设备数虚高；审计看板可见真实访问域名且主动拦截生效。 |
| **Step 2** | 1 台非核心生产 REALITY 节点，跑 **7 天+** | 对比面板流量扣费、在线设备数曲线、MariaDB 写入延迟 | `NRestarts=0`；`xboard_core_audit_dropped_total=0`；`last_pull_ok_timestamp` 在 304 期间持续刷新；面板 `online_count` 在用户断线后 1 拍内清零不再残留 5 分钟。（已在 Debian 12 实机完成 10+ 天连续验证，见 `docs/STATUS.md` §10.3。） |
| **Step 3** | 滚动替换其余节点 | 保留旧后端服务为 `disabled` 状态备份 | 逐台切换，每台观察 24 小时，异常随时回滚。 |

---

## 4. 持续升级（跟随 Xray-core 与 Go 安全更新）

- **自动追更**：仓库已配置 `.github/workflows/upstream-watch.yml`（每周一自动检测 `XTLS/Xray-core` 最新 Release），自动重放补丁、跑 `go test -race` 与 `govulncheck` 并创建升级 PR；合并前触发 `e2e` 工作流复验。
- **手工一键升级**：
  ```bash
  bash scripts/bump-xray.sh v26.12.1
  ```
  脚本会自动更新 `Makefile`、`third_party/xray`、同步配套 `third_party/reality` commit、`go mod tidy` 并跑完整 `scripts/verify.sh`。
