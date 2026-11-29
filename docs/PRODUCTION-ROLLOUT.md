# 生产部署、灰度上线与持续升级指南

面向 **官方原版 `cedar2025/Xboard`（MariaDB）+ 纯 Xray REALITY 节点** 的零侵入生产落地手册。

---

## 1. 面板侧：安装原生审计与 REALITY 兼容插件（零修改 Xboard 核心源码）

1. 将本仓库插件目录复制到 Xboard 的 `plugins/` 目录：
   ```bash
   cp -r panel-plugin/AccessAudit /path/to/xboard/plugins/AccessAudit
   ```
2. 登录 Xboard 后台 → **插件管理** → 找到「用户访问审计与 REALITY 兼容增强」→ 点击 **安装** → **启用**。
   - 安装时自动在 MariaDB 中创建独立表 `v2_access_audit_logs`（InnoDB + utf8mb4 + 前缀复合索引），**不修改 Xboard 任何原有表**。
3. 在插件配置中确认以下关键项：
   - `启用访问审计入库`：`true`
   - `日志保留天数`：建议 `14`（内置 `schedule()` 每日凌晨 03:30 分批清理，防大事务锁表）
   - `违规域名规则`：按需填写（支持 `*.example.com`、`keyword:xxx`、`regex:...`）
   - `Clash/Mihomo REALITY 订阅自动注入 support-x25519mlkem768`：`true`（**零改动原版 `ClashMeta.php`**，让新版 Mihomo 直连上游 `Xray-core v26.11.9+`）
4. 打开可视化审计看板：
   ```text
   https://<你的面板域名>/plugin/access-audit/dashboard
   ```

---

## 2. 节点侧：编译、安装与 10 秒回滚

### 2.1 编译或下载 Release 二进制

```bash
make vendor
make build
# 产物：bin/xboard-core
```

### 2.2 一键部署为 systemd 服务（自动写入 `GODEBUG=multipathtcp=0` 与最小权限隔离）

```bash
sudo bash scripts/install.sh bin/xboard-core
sudo vim /etc/xboard-core/config.yaml
sudo systemctl restart xboard-core
sudo systemctl status xboard-core
```

关键配置建议（REALITY 生产节点）：

```yaml
Kernel:
  Xray: true
  Singbox: false
  AllowPrivateTargets: false
  # 默认 false 严格对齐上游 XTLS/REALITY（配合 AccessAudit 插件自动为新版 Mihomo 注入 ML-KEM768）；
  # 迁移过渡期可临时改为 true 并执行 `sudo systemctl reload xboard-core` (SIGHUP 不断流生效)，
  # 等全部用户刷新订阅后再改回 false。
  RealityAllowLegacyX25519: false

Gate:
  IPv6PrefixLen: 64        # 聚合 IPv6 隐私地址，彻底消除单机变多设备
  IdleGraceSec: 30         # 连接全关后短宽限期
  IdleEvictSec: 15         # 切网换 IP 时 LRU 驱逐空闲旧 IP
  SyncRemoteDevices: true  # 融合跨节点设备状态

Audit:
  Enabled: true
  ReportToPanel: true
  FlushEverySec: 30
```

### 2.3 出现任何异常：10 秒一键回滚

```bash
sudo bash scripts/install.sh --rollback
```

---

## 3. 上线前“三步灰度法”清单

| 阶段 | 范围与周期 | 核心观测项 | 通过判据 |
| :--- | :--- | :--- | :--- |
| **Step 1** | 1 台测试 VPS，跑 **72 小时** | `curl http://127.0.0.1:8090/metrics`、`curl http://127.0.0.1:8090/audit/recent` | 内存 RSS、Goroutine、FD 曲线平稳；新版 Mihomo 与 Shadowrocket 均正常建连；手机反复切 5G/Wi-Fi 与 IPv6 环境下无设备数虚高；审计看板可见真实访问域名且违规标红。 |
| **Step 2** | 1 台非核心生产 REALITY 节点，跑 **7 天** | 对比面板流量扣费、在线设备数曲线、MariaDB 写入延迟 | `xboard_core_audit_dropped_total` 接近 0；`xboard_core_active_conns` 与实际活跃流量一致；面板 `online_count` 在用户断线后 1 拍内清零不再残留 5 分钟。 |
| **Step 3** | 滚动替换其余节点 | 保留旧后端服务为 `disabled` 状态备份 | 逐台切换，每台观察 24 小时，异常随时回滚。 |

---

## 4. 持续升级（跟随 Xray-core 与 Go 安全更新）

- **自动追更**：仓库已配置 `.github/workflows/upstream-watch.yml`（每周一自动检测 `XTLS/Xray-core` 最新 Release），自动重放补丁、跑 `go test -race` 与 `govulncheck` 并创建升级 PR；合并前触发 `e2e` 工作流复验。
- **手工一键升级**：
  ```bash
  bash scripts/bump-xray.sh v26.12.1
  ```
  脚本会自动更新 `Makefile`、`third_party/xray`、同步配套 `third_party/reality` commit、`go mod tidy` 并跑完整 `scripts/verify.sh`。
