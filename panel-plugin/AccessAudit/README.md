# AccessAudit v1.2.1 — Xboard 分用户访问审计与 REALITY / PQC 增强插件

> 🔗 **快捷入口**：[一键打开用户访问审计看板](/plugin/access-audit/dashboard)

本插件面向官方原版 [`cedar2025/Xboard`](https://github.com/cedar2025/Xboard) 开发，**零修改 Xboard 核心源码与核心表**，升级面板零冲突。

## 核心能力

1. **分用户访问网站日志入库与现代化可视化看板**：
   - 接收 `xboard-core` 节点端嗅探（TLS SNI / HTTP Host / QUIC）并窗口聚合后的 gzip 批量访问日志；
   - 复用 Xboard 原生 `server.v2` 中间件鉴权（无需额外密钥），并支持 `node_type` 精确归属节点 ID（兼容历史迁移防撞号）；
   - 看板视觉与 Xboard 后台 shadcn/ui Slate 风格及亮/暗主题（`vite-ui-theme`）无缝统一，支持 Firefox/Chrome 容器凭据自动回退、快速分流标签（全部/仅违规/仅拦截/放行）、活跃筛选芯片、一键复制、骨架屏加载、吸顶表头、快捷键（`/`、`r`、`Esc`）与零外部依赖交互趋势图；
   - 零修改后台源码，自动在 Xboard 管理后台左侧菜单与本插件卡片注入「审计看板」一键跳转按钮（可在配置中开关）。
2. **异常行为预警 + 看板一键封禁闭环**：
   - 自动检测周期内高频违规用户与近 1 小时突发访问用户（阈值 `anomaly_threshold_violations` / `anomaly_threshold_hits` 可配置），在看板顶部弹出预警并支持一键下钻排查；
   - 热门域名与明细日志均支持 **一键「封禁」**（可选 `domain:` 整域含子域 或 `full:` 精确主机）以及 **在线主动拦截规则管理弹窗**（`GET/POST /api/v2/plugin/access-audit/admin/block-rules`）；
   - `block_rules`（及 `violation_rules` 行首 `block:`）通过 `/api/v2/plugin/access-audit/rules`（带 ETag/304）自动增量同步到 `xboard-core` 并在 Xray 路由层直接阻断（`action=block`）。
3. **零侵入后量子（PQC）订阅增强**：
   - **ClashMeta / Mihomo REALITY**：自动为 `/api/v1/client/subscribe` 返回的 REALITY 节点补齐 `support-x25519mlkem768: true`，无需改动官方 `ClashMeta.php`；
   - **按 UA 精准注入后量子参数（v1.2.0 新增）**：开启 `inject_pqc_vless_uri` 并配置 `pqc_subscription_overrides`（`<节点关键词或 *> | pqv=<mldsa65Verify> | enc=<vlessEncryption>`）后，仅对现代 PQC 客户端 UA（v2rayN / v2rayNG / Shadowrocket / Hiddify / Happ / NekoBox / Streisand / Karing / Mihomo）注入 `pqv` / `encryption`，老客户端原样返回零断连。

## 安装与升级

1. 将本目录复制到 Xboard 的插件目录：
   ```bash
   cp -r panel-plugin/AccessAudit /path/to/xboard/plugins/AccessAudit
   ```
2. 登录 Xboard 管理后台 → **插件管理** → 找到「用户访问审计与 REALITY/PQC 增强」→ 点击 **安装 / 升级** 并 **启用**（若使用 Octane 请重启面板容器使新路由与中间件生效）。
3. 刷新 Xboard 管理后台，即可在左侧菜单底部或本插件卡片上点击 **「审计看板」** 一键直达 `/plugin/access-audit/dashboard`。
4. 在节点端 `config.yaml` 中开启：
   ```yaml
   Audit:
     Enabled: true
     ReportToPanel: true
     FlushEverySec: 30
     BlockSyncEverySec: 300
   ```
