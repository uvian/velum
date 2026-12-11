# AccessAudit v1.3.0 — Xboard 分用户访问审计、可视化画像与一键升级插件

> 🔗 **快捷入口**：[一键打开用户访问审计看板](/plugin/access-audit/dashboard)

本插件面向官方原版 [`cedar2025/Xboard`](https://github.com/cedar2025/Xboard) 开发，**零修改 Xboard 核心源码与核心表**，升级面板零冲突。

## 核心能力

1. **多节点集群视图 + 用户访问环形/柱状可视化画像**：
   - 接收 `xboard-core` 节点端嗅探（TLS SNI / HTTP Host / QUIC）并窗口聚合后的 gzip 批量访问日志与版本/内核心跳元信息；
   - 复用 Xboard 原生 `server.v2` 中间件鉴权（无需额外密钥），并支持 `node_type` 精确归属节点 ID（兼容历史迁移防撞号）；
   - **多节点集群 Bento 状态条**：实时展示每台节点在线状态、版本/过期标示、协议端口与违规占比，点击卡片联动全页筛选；
   - **用户访问地址可视化画像**：选择任意活跃用户，支持 **环形占比图 / 水平柱状图 / 双图并排** 与 **主域名归并 / 完整主机名** 切换，直观洞察单用户高频域名、分布节点与源 IP `/64`；
   - 零外部 CDN、零内联事件处理（防 XSS）、同步 Xboard `vite-ui-theme` 亮/暗主题并兼容 Firefox 容器凭据自动回退；自动在 Xboard 管理后台左侧菜单与本插件卡片注入「审计看板」入口。
2. **跨节点异常预警 + 多渠道告警 + 看板一键封禁闭环**：
   - 自动检测周期内高频违规、近 1 小时突发访问及 **跨多节点并发异常**，在看板顶部弹出预警并支持一键查看用户环形画像或下钻明细；
   - 支持 **Telegram Bot + 企业微信 / 飞书（含签名）/ Discord / Bark / 通用 Webhook**（内置 SSRF 内网地址阻断、10 分钟去重与看板内一键测试推送）；
   - 热门域名、用户画像图例与明细日志均支持 **一键「封禁」**（`domain:` / `full:`），自动通过 `/rules`（ETag/304）同步到节点 Xray 路由层阻断（`action=block`）。
3. **版本与一键升级中心（面板插件 + 后端节点无感升级）**：
   - 自动检测官方最新稳定版 Release（忽略 Pre-release）；
   - **一键升级面板插件**：强制校验 `SHA256SUMS.txt` + Zip Slip/符号链接防护 + 自动备份旧版至 `storage/app/access-audit-backups/`（只读容器自动给出手动命令与下载链接）；
   - **一键下发全集群节点无感升级**：向开启了特权分离守卫（`install.sh --enable-auto-upgrade`）的节点下发严格语义版本 `vX.Y.Z`，节点自动完成 SHA-256 校验、`-smoke` 预检、平滑重启与 10 秒 `/healthz` 失败自动回滚。
4. **零侵入后量子（PQC）订阅增强**：
   - **ClashMeta / Mihomo REALITY**：自动为 `/api/v1/client/subscribe` 返回的 REALITY 节点补齐 `support-x25519mlkem768: true`；
   - **按 UA 精准注入后量子参数**：配合节点端 `xboard-core -keygen-pqc` 生成的 `pqc_subscription_overrides`，仅对支持后量子特性的现代客户端 UA 注入 `pqv` / `encryption`，老客户端原样返回零断连。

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
