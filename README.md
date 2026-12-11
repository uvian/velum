# Velum

> *Velum*（拉丁语：风帆 / 帷幕）——轻量、隐蔽、可观测的现代代理节点后端（适配官方原版 [cedar2025/Xboard](https://github.com/cedar2025/Xboard) 零改源码部署，前身为 `xboard-core`）。

融合现代协议与内核直连架构（内核基线锁 **Xray-core v26.11.9**）与生产级运维层（WS 实时推送 / 机器模式 / ACME 自动证书 / 按需 `sing-box` 子进程隔离 / 后量子纵深防御 / 零侵入访问审计）。

> 文档：
> [CHANGELOG.md](CHANGELOG.md)（版本变更记录）·
> [docs/EVALUATION-VS-XBOARD-NODE.md](docs/EVALUATION-VS-XBOARD-NODE.md)（稳定性/安全评估与原 Xboard-Node 量化对比）·
> [docs/PRODUCTION-ROLLOUT.md](docs/PRODUCTION-ROLLOUT.md)（生产部署 / 三步灰度 / 持续升级手册）·
> [panel-plugin/AccessAudit/README.md](panel-plugin/AccessAudit/README.md)（Xboard 原生审计与 PQC/REALITY 插件）·
> [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)（架构与决策记录）·
> [docs/CONTRACT.md](docs/CONTRACT.md)（与面板的逐字段契约，含证据行号）·
> [docs/STATUS.md](docs/STATUS.md)（已实现 / 10 天实机验证 / 路线图）·
> [SECURITY.md](SECURITY.md)（威胁模型 / 安全默认值 / 攻击面与防护 / 部署清单）


## 快速部署（一键引导安装 / 平滑迁移 / Docker Compose）

### 方式 1：一键引导式安装脚本（推荐，支持 `systemd` 原生或 `Docker Compose`）

```bash
curl -fsSL https://raw.githubusercontent.com/uvian/velum/main/scripts/install.sh | sudo bash
```

按提示依次输入面板地址、通讯密钥与节点 ID 后，脚本会**先向面板实时拉取该节点的协议/安全模式/端口/可用用户数供你核对确认**（若因历史迁移 `code` 撞号拉错协议，可当场选择面板实际协议走官方 V1 UniProxy 接口精确匹配，无需改库），也支持**再次运行脚本在同一台机器上按不同端口并行部署多个独立节点实例**；同时内置运维命令：

```bash
# 旧版 xboard-core 现网一键平滑迁移至 Velum（自动平移配置/证书/多实例，10 秒 /healthz 失败自动回滚）
curl -fsSL https://raw.githubusercontent.com/uvian/velum/main/scripts/install.sh | sudo bash -s -- --migrate
# 多实例统一状态总览 + 全链路体检（协议/端口/REALITY PQC/时钟偏移/BBR/健康检查）
curl -fsSL https://raw.githubusercontent.com/uvian/velum/main/scripts/install.sh | sudo bash -s -- --status
# 开启面板 AccessAudit 看板一键无感升级守卫（特权分离 + SHA256 + -smoke 预检 + 失败自动回滚）
curl -fsSL https://raw.githubusercontent.com/uvian/velum/main/scripts/install.sh | sudo bash -s -- --enable-auto-upgrade
# 手动升级程序/镜像并重启全部实例（保留配置，自动备份 .bak，失败自动回滚）
curl -fsSL https://raw.githubusercontent.com/uvian/velum/main/scripts/install.sh | sudo bash -s -- --upgrade
# 10 秒回滚到上一个版本（自动恢复全部实例）
curl -fsSL https://raw.githubusercontent.com/uvian/velum/main/scripts/install.sh | sudo bash -s -- --rollback
# 同机部署第二个独立节点实例（不同端口，自动分配独立 systemd 服务与监控端口）
curl -fsSL https://raw.githubusercontent.com/uvian/velum/main/scripts/install.sh | \
  sudo bash -s -- --name node-9 --api-host https://ui.example.com --api-key 'YOUR_TOKEN' --node-id 9 --node-type trojan
# 无人值守批量部署（可选 --node-type 精确限定协议）
curl -fsSL https://raw.githubusercontent.com/uvian/velum/main/scripts/install.sh | \
  sudo bash -s -- --yes --mode systemd --api-host https://ui.example.com --api-key 'YOUR_TOKEN' --node-id 8 --node-type vless --audit true --legacy-x25519 false
# 本机全链路体检 / 协议探测 / 后量子密钥套装一键生成
sudo velum -doctor -all
sudo velum -probe -c /etc/velum/config.yaml
sudo velum -keygen-pqc -node-match "JP-Reality"
```

### 方式 2：Docker Compose（零配置文件 `.env` 驱动）

```bash
mkdir -p /opt/velum && cd /opt/velum
curl -fsSLO https://raw.githubusercontent.com/uvian/velum/main/docker-compose.yml
curl -fsSL https://raw.githubusercontent.com/uvian/velum/main/.env.example -o .env
nano .env   # 填入 VELUM_API_HOST / VELUM_API_KEY / VELUM_NODE_ID（自动兼容旧 XBOARD_* 变量）
docker compose up -d
```

> 面板端零侵入审计与 ClashMeta 订阅注入插件见 [panel-plugin/AccessAudit/README.md](panel-plugin/AccessAudit/README.md)。

## 目录

```
cmd/velum/                # 入口（node/machine 模式 / -probe / -doctor / -keygen-pqc / 无感升级触发器 / SIGHUP 热重载）
internal/config/          # YAML + 环境变量零配置加载与校验（VELUM_*，向后兼容 XBOARD_*）
internal/panel/           # 官方原版 Xboard V2 + V1 UniProxy(node_type) 契约（ETag + msgpack + gzip 审计 + 元信息心跳 + 全脱敏）
internal/kernel/          # 内核抽象（专注 Xray REALITY/PQC，sing-box 子进程按需隔离）
internal/kernel/xray/     # 配置构建（安全默认 + VLESS PQ + 服务端 ECH + dest PQC/证书体量探活 + 删用户即时断流）
internal/gate/            # 防激增设备数（IPv6 /64 聚合 + 活跃连接追踪 + LRU 驱逐）+ 单用户/单节点并发上限 + 限速
internal/certmgr/         # 节点侧 ACME 自动证书签发（HTTP-01 / DNS-01 Cloudflare & httpreq）与自动续期
internal/audit/           # 非阻塞分用户访问审计采集、窗口去重聚合与批量上报
internal/sysinfo/         # 面板 status 必填项（cpu/mem/swap/disk，零依赖）
internal/traffic/         # 每用户流量计数与上报
internal/metrics/         # Prometheus 指标（velum_*，含 PQC/证书/踢断/限流）+ 健康检查 + /audit/recent
third_party/xray/         # vendored Xray-core + 极简 usergate 补丁（含活跃连接即时踢断，源码不入库）
third_party/reality/      # vendored xtls/reality + 可开关 X25519 过渡兼容补丁（源码不入库）
panel-plugin/AccessAudit/ # 官方原版 Xboard 原生插件 v1.4.0（集群视图 + 用户环形/柱状画像 + Webhook + 插件/节点一键升级中心）
deploy/                   # 生产加固 systemd（velum.service）、Grafana 监控面板与 Prometheus Alertmanager 告警规则
Dockerfile                # 多阶段与预编译双目标镜像定义（linux/amd64, linux/arm64）
docker-compose.yml        # 开箱即用 host 网络模式 Compose 模板（配合 .env.example）
scripts/                  # vendor / patches / verify / bump-xray + audit-xray-upgrade / install(多实例+迁移+体检+无感升级) / linux-e2e
docs/                     # 架构决策记录、契约文档、量化评估报告与生产灰度清单
```

## 构建

依赖：Go 1.27.5+（`go.mod` 要求），git、GNU patch。

```bash
make vendor          # clone Xray-core v26.11.9 到 third_party/xray
make patches         # 打 patches/*.patch（幂等）
make build           # -> bin/velum
bash scripts/verify.sh   # gofmt + vet + test + build + smoke + vendored 单测 + 补丁幂等
```

没有 `make` 的机器（例如 Windows 上的 git-bash）直接跑 `bash scripts/verify.sh`，它与 `make verify` 等价；
`make vendor` 可用一条 `tar` 管道替代，见 Makefile 里的实现。

> Windows 注意：若 `%TEMP%` 不可写，go 会报 `creating work dir: ... Access is denied`，
> 构建前 `export TMP=D:/tmp TEMP=D:/tmp` 即可（`scripts/verify.sh` 支持 `GO_TMP` 变量）。

当前状态见 [`docs/STATUS.md`](docs/STATUS.md)：`go build ./...`、`go test ./...`、`-smoke`、`govulncheck -mode=binary`、
vendored `app/usergate` 与 `app/dispatcher` 单测以及 **32/32 E2E** 均已通过。

## 安全默认（不可被面板覆盖的硬约束）

1. 所有监听 socket `SetMultipathTCP(false)`（CVE-2026-98432），除非配置显式 `sockopt.tcpMptcp: true`。
2. 进程启动即 `debug.SetGCPercent` 之外还校验 `GODEBUG` 是否含 `multipathtcp=0`，缺失则 WARN 并继续；`install.sh` 与 `Dockerfile` 默认写入。
3. `allowInsecure` 在构建层被拒绝并翻译为 `pinnedPeerCertSha256` / `verifyPeerCertByName`。
4. `h2`/`http`/`h3`/`quic` 传输在构建层直接报错（上游已删除），不会静默降级成 tcp。
5. REALITY：`shortIds` 非空校验、`dest` 必填、`maxTimeDiff` 缺省 90s、可选 `mldsa65Seed`/`xver`/`limitFallback*`。
6. 不下发 `minClientVer`；若面板下发则记 WARN 并在 `/status` 暴露，避免 mihomo 系客户端被静默回落。

## 客户端要求（REALITY 节点）

Xray **v26.9.9** 起，REALITY 服务端默认只接受携带 **X25519MLKEM768** 密钥共享的 ClientHello
（`xtls/reality` `tls.go:233-235`），而 mihomo 默认把 MLKEM768 摘掉。本项目提供双层零侵入方案：

- **推荐（严格模式 + 原生插件）**：在官方原版 Xboard 中安装 [panel-plugin/AccessAudit](panel-plugin/AccessAudit) 原生插件（零修改核心源码），自动为 ClashMeta REALITY 订阅注入 `support-x25519mlkem768: true`，**mihomo v1.19.34+ 实测直连严格模式通过**。
- **过渡期（零断流开关）**：尚未要求全部用户刷新订阅前，可在节点侧临时开启 `kernel.reality_allow_legacy_x25519: true`（支持 `SIGHUP` 不断流热切换），待用户刷新订阅后再切回 `false`。
- **xray 系客户端**：无影响，原生发送 MLKEM768。


