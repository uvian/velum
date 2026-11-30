# AccessAudit — Xboard 分用户访问审计与 REALITY 兼容增强插件

> 🔗 **快捷入口**：[一键打开用户访问审计看板](/plugin/access-audit/dashboard)

本插件面向官方原版 [`cedar2025/Xboard`](https://github.com/cedar2025/Xboard) 开发，**零修改 Xboard 核心源码与核心表**，升级面板零冲突。

## 核心能力

1. **分用户访问网站日志入库与现代化可视化看板**：
   - 接收 `xboard-core` 节点端嗅探（TLS SNI / HTTP Host / QUIC）并窗口聚合后的 gzip 批量访问日志；
   - 复用 Xboard 原生 `server.v2` 中间件鉴权（无需额外密钥）；
   - 看板视觉与 Xboard 后台 shadcn/ui Slate 风格及亮/暗主题（`vite-ui-theme`）无缝统一，内置零外部依赖交互趋势图、Top 排行下钻、时间区间筛选、CSV 安全导出与在线清理；
   - 零修改后台源码，自动在 Xboard 管理后台左侧菜单与本插件卡片注入「审计看板」一键跳转按钮（可在配置中开关）。
2. **违规域名告警 + 节点侧主动拦截闭环**：
   - 支持后缀/通配符（`*.example.com`）、精确（`full:a.com`）、关键词（`keyword:xxx`）、正则（`regex:` / `regexp:`）、IP/CIDR；
   - `violation_rules` 命中自动标红并可选推送 Telegram 告警（10 分钟去重）；
   - `block_rules`（或在 `violation_rules` 行首加 `block:`）通过 `/api/v2/plugin/access-audit/rules`（带 ETag/304）自动同步到 `xboard-core` 并在 Xray 路由层直接阻断（`action=block`）。
3. **零侵入新版 Mihomo REALITY 订阅增强**：
   - 自动给 `/api/v1/client/subscribe` 返回的 ClashMeta REALITY 节点补齐 `support-x25519mlkem768: true`，无需改动官方 `ClashMeta.php`，新版 Mihomo 即可直连上游 `Xray-core v26.11.9+`。

## 安装与升级

1. 将本目录复制到 Xboard 的插件目录：
   ```bash
   cp -r panel-plugin/AccessAudit /path/to/xboard/plugins/AccessAudit
   ```
2. 登录 Xboard 管理后台 → **插件管理** → 找到「用户访问审计与 REALITY 兼容增强」→ 点击 **安装 / 升级** 并 **启用**（若使用 Octane 请重启面板容器使新路由与中间件生效）。
3. 刷新 Xboard 管理后台，即可在左侧菜单底部或本插件卡片上点击 **「审计看板」** 一键直达 `/plugin/access-audit/dashboard`。
4. 在节点端 `config.yaml` 中开启：
   ```yaml
   Audit:
     Enabled: true
     ReportToPanel: true
     FlushEverySec: 30
     BlockSyncEverySec: 300
   ```
