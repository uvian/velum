# AccessAudit — Xboard 分用户访问审计与 REALITY 兼容增强插件

本插件面向官方原版 [`cedar2025/Xboard`](https://github.com/cedar2025/Xboard) 开发，**零修改 Xboard 核心源码与核心表**，升级面板零冲突。

## 核心能力

1. **分用户访问网站日志入库与可视化审计**：
   - 接收 `xboard-core` 节点端嗅探（TLS SNI / HTTP Host / QUIC）并窗口聚合后的 gzip 批量访问日志；
   - 复用 Xboard 原生 `server.v2` 中间件鉴权（无需额外密钥）；
   - 专为 MariaDB/InnoDB 设计独立表 `v2_access_audit_logs` 与复合前缀索引，并自带每日凌晨分批清理定时任务。
2. **违规域名规则高亮与 Telegram 告警**：
   - 支持后缀/通配符（`*.example.com`）、关键词（`keyword:xxx`）、正则（`regex:...`）；
   - 命中记录自动标红，并可选通过 Xboard 现有 Telegram Bot 向管理员发送告警（10 分钟去重）。
3. **零侵入新版 Mihomo REALITY 订阅增强**：
   - 自动给 `/api/v1/client/subscribe` 返回的 ClashMeta REALITY 节点补齐 `support-x25519mlkem768: true`，无需改动官方 `ClashMeta.php`，新版 Mihomo 即可直连上游 `Xray-core v26.11.9+`。

## 安装与使用

1. 将本目录复制到 Xboard 的插件目录：
   ```bash
   cp -r panel-plugin/AccessAudit /path/to/xboard/plugins/AccessAudit
   ```
2. 登录 Xboard 管理后台 → **插件管理** → 找到「用户访问审计与 REALITY 兼容增强」→ 点击 **安装** 并 **启用**（自动执行 MariaDB 建表迁移）。
3. 在插件配置中设置保留天数、违规域名规则与开关。
4. 在节点端 `config.yaml` 中开启：
   ```yaml
   Audit:
     Enabled: true
     ReportToPanel: true
     FlushEverySec: 30
   ```
5. 访问可视化审计看板：
   ```text
   https://<你的面板域名>/plugin/access-audit/dashboard
   ```
   （与 Xboard 管理后台同域打开会自动复用管理员登录态。）
