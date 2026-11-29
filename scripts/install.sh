#!/usr/bin/env bash
# xboard-core 一键引导式安装 / 升级 / 10 秒回滚 / 卸载脚本（Linux amd64 / arm64）
#
# 一键交互式引导安装（推荐，支持 systemd 原生服务 或 Docker Compose）：
#   curl -fsSL https://raw.githubusercontent.com/uvian/xboard-core/main/scripts/install.sh | sudo bash
#
# 常用子命令：
#   sudo bash install.sh --upgrade     # 仅升级二进制 / 镜像（保留现有配置，自动备份 .bak）
#   sudo bash install.sh --rollback    # 10 秒内回滚到上一个备份二进制
#   sudo bash install.sh --uninstall   # 卸载服务
#
# 无人值守示例（适合批量部署 / Ansible）：
#   curl -fsSL https://raw.githubusercontent.com/uvian/xboard-core/main/scripts/install.sh | \
#     sudo bash -s -- --yes --mode systemd --api-host https://ui.example.com --api-key 'TOKEN' --node-id 40 --audit true --legacy-x25519 false
set -euo pipefail

REPO="${XBOARD_CORE_REPO:-uvian/xboard-core}"
REPO_LOWER="$(printf '%s' "$REPO" | tr '[:upper:]' '[:lower:]')"
BIN_DST="/usr/local/bin/xboard-core"
BIN_BAK="/usr/local/bin/xboard-core.bak"
CFG_DIR="/etc/xboard-core"
LOG_DIR="/var/log/xboard-core"
SVC_DST="/etc/systemd/system/xboard-core.service"
DOCKER_DIR="/opt/xboard-core"
IMAGE="${XBOARD_CORE_IMAGE:-ghcr.io/${REPO_LOWER}:latest}"

ACTION="install"
MODE=""
VERSION="latest"
LOCAL_BIN=""
API_HOST=""
API_KEY=""
NODE_ID=""
MACHINE_ID=""
LEGACY_X25519=""
AUDIT_ENABLED=""
LOG_LEVEL="warning"
NON_INTERACTIVE=0
SKIP_VERIFY=0
TMP_DL_DIR=""

C_BOLD=$'\033[1m'
C_GREEN=$'\033[32m'
C_YELLOW=$'\033[33m'
C_RED=$'\033[31m'
C_RESET=$'\033[0m'

info() { printf '%s==> %s%s\n' "$C_BOLD" "$*" "$C_RESET"; }
ok()   { printf '%s✓ %s%s\n' "$C_GREEN" "$*" "$C_RESET"; }
warn() { printf '%s! %s%s\n' "$C_YELLOW" "$*" "$C_RESET"; }
die()  { printf '%s✗ %s%s\n' "$C_RED" "$*" "$C_RESET" >&2; exit 1; }

cleanup() {
  [[ -n "${TMP_DL_DIR:-}" && -d "${TMP_DL_DIR:-}" ]] && rm -rf "$TMP_DL_DIR" || true
}
trap cleanup EXIT

usage() {
  cat <<EOF
用法: sudo bash install.sh [选项]

操作模式:
  (默认)                     交互式引导安装（或配合 --yes 无人值守安装）
  --upgrade                  仅升级程序/容器镜像，保留现有配置
  --rollback                 回滚 systemd 二进制到 ${BIN_BAK}
  --uninstall                停止并卸载服务

安装选项:
  --mode systemd|docker      部署方式（默认交互选择，推荐 systemd）
  --version <tag|latest>     GitHub Release 版本号（默认 latest）
  --binary <path>            使用本地预编译二进制代替从 GitHub Releases 下载
  --api-host <url>           Xboard 面板地址（如 https://ui.example.com）
  --api-key <token>          Xboard 节点通讯密钥
  --node-id <id|id1,id2>     单个节点 ID，或逗号分隔多节点 ID（自动启用机器模式）
  --machine-id <id>          多节点机器模式时的 Machine ID（默认 1）
  --legacy-x25519 true|false REALITY 过渡兼容开关（默认 false）
  --audit true|false         分用户访问审计与面板上报（默认 true）
  --log-level <level>        日志级别（debug/info/warning/error，默认 warning）
  --skip-verify              跳过 SHA256SUMS.txt 校验（默认强制校验）
  --yes, -y                  非交互模式（缺失必填项将报错）
  -h, --help                 显示此帮助
EOF
}

need_arg() {
  [[ $# -ge 2 && -n "${2:-}" ]] || die "参数 $1 缺少取值"
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --upgrade) ACTION="upgrade"; shift ;;
    --rollback) ACTION="rollback"; shift ;;
    --uninstall) ACTION="uninstall"; shift ;;
    --mode) need_arg "$@"; MODE="$2"; shift 2 ;;
    --version) need_arg "$@"; VERSION="$2"; shift 2 ;;
    --binary) need_arg "$@"; LOCAL_BIN="$2"; shift 2 ;;
    --api-host) need_arg "$@"; API_HOST="$2"; shift 2 ;;
    --api-key) need_arg "$@"; API_KEY="$2"; shift 2 ;;
    --node-id) need_arg "$@"; NODE_ID="$2"; shift 2 ;;
    --machine-id) need_arg "$@"; MACHINE_ID="$2"; shift 2 ;;
    --legacy-x25519) need_arg "$@"; LEGACY_X25519="$2"; shift 2 ;;
    --audit) need_arg "$@"; AUDIT_ENABLED="$2"; shift 2 ;;
    --log-level) need_arg "$@"; LOG_LEVEL="$2"; shift 2 ;;
    --skip-verify) SKIP_VERIFY=1; shift ;;
    --yes|-y) NON_INTERACTIVE=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *)
      if [[ -z "$LOCAL_BIN" && -f "$1" ]]; then
        LOCAL_BIN="$1"; MODE="systemd"; shift
      else
        die "未知参数: $1（用 --help 查看用法）"
      fi
      ;;
  esac
done

[[ "$(id -u)" -eq 0 ]] || die "请使用 root 或 sudo 运行本脚本"

has_tty() {
  (exec </dev/tty) 2>/dev/null
}

prompt() {
  local text="$1" default="${2:-}" ans=""
  if [[ "$NON_INTERACTIVE" -eq 1 ]] || ! has_tty; then
    printf '%s' "$default"
    return
  fi
  if [[ -n "$default" ]]; then
    printf '%s [%s]: ' "$text" "$default" >/dev/tty
  else
    printf '%s: ' "$text" >/dev/tty
  fi
  IFS= read -r ans </dev/tty || true
  [[ -n "$ans" ]] && printf '%s' "$ans" || printf '%s' "$default"
}

prompt_yn() {
  local text="$1" default="${2:-n}" ans=""
  local hint="[y/N]"
  [[ "$default" == "y" ]] && hint="[Y/n]"
  if [[ "$NON_INTERACTIVE" -eq 1 ]] || ! has_tty; then
    [[ "$default" == "y" ]] && echo "true" || echo "false"
    return
  fi
  printf '%s %s: ' "$text" "$hint" >/dev/tty
  IFS= read -r ans </dev/tty || true
  ans="${ans:-$default}"
  normalize_bool "$ans"
}

normalize_bool() {
  case "$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]')" in
    y|yes|true|1) echo "true" ;;
    n|no|false|0) echo "false" ;;
    *) die "布尔参数无效: $1（请填 true 或 false）" ;;
  esac
}

yaml_single_quote() {
  # 兼容 Bash 4.2+：使用变量保存单引号，避免反斜杠被保留
  local s="$1" q="'"
  printf "'%s'" "${s//$q/$q$q}"
}

dotenv_double_quote() {
  # Docker Compose .env 双引号安全转义：\ -> \\, " -> \", $ -> \$, 去除换行
  local s="$1"
  s="${s//$'\r'/}"
  s="${s//$'\n'/}"
  s="${s//\\/\\\\}"
  s="${s//\"/\\\"}"
  s="${s//\$/\\\$}"
  printf '"%s"' "$s"
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo "amd64" ;;
    aarch64|arm64) echo "arm64" ;;
    *) die "不支持的 CPU 架构: $(uname -m)（当前支持 amd64 / arm64）" ;;
  esac
}

download_release_binary() {
  local dst="$1" arch base_url bin_name
  arch="$(detect_arch)"
  bin_name="xboard-core-linux-${arch}"
  if [[ "$VERSION" == "latest" ]]; then
    base_url="https://github.com/${REPO}/releases/latest/download"
  else
    base_url="https://github.com/${REPO}/releases/download/${VERSION}"
  fi
  command -v curl >/dev/null || die "缺少 curl，请先安装 curl"
  TMP_DL_DIR="$(mktemp -d)"

  info "正在下载 ${bin_name} (${VERSION})..."
  curl -fSL --retry 3 --connect-timeout 15 -o "${TMP_DL_DIR}/${bin_name}" "${base_url}/${bin_name}" \
    || die "下载失败：${base_url}/${bin_name}（如尚未发布 Release，请先打 tag 或用 --binary 指定本地二进制）"

  if [[ "$SKIP_VERIFY" -eq 0 ]]; then
    command -v sha256sum >/dev/null || die "缺少 sha256sum（如确定跳过校验可加 --skip-verify）"
    curl -fsSL --retry 2 --connect-timeout 10 -o "${TMP_DL_DIR}/SHA256SUMS.txt" "${base_url}/SHA256SUMS.txt" \
      || die "下载 SHA256SUMS.txt 失败，拒绝安装未校验二进制（如确定跳过可加 --skip-verify）"
    local expected actual
    expected="$(awk -v f="$bin_name" '$2 == f || $2 == "*"f {print $1; exit}' "${TMP_DL_DIR}/SHA256SUMS.txt")"
    [[ -n "$expected" ]] || die "SHA256SUMS.txt 中未找到 ${bin_name} 的校验值"
    actual="$(sha256sum "${TMP_DL_DIR}/${bin_name}" | awk '{print $1}')"
    [[ "$actual" == "$expected" ]] || die "SHA256 校验失败！期望=$expected 实际=$actual"
    ok "SHA256 校验通过 (${actual:0:12}...)"
  else
    warn "已按 --skip-verify 跳过 SHA256 校验"
  fi

  install -m 0755 "${TMP_DL_DIR}/${bin_name}" "$dst"
}

write_systemd_unit() {
  cat > "$SVC_DST" <<'UNIT'
[Unit]
Description=xboard-core (Xboard Xray-core node backend)
Documentation=https://github.com/uvian/xboard-core
After=network-online.target nss-lookup.target
Wants=network-online.target

[Service]
Type=simple
User=xboard-core
Group=xboard-core
# 纵深防御：关闭 Go runtime 侧 MPTCP（CVE-2026-98432）
Environment=GODEBUG=multipathtcp=0
WorkingDirectory=/etc/xboard-core
ExecStart=/usr/local/bin/xboard-core -c /etc/xboard-core/config.yaml
# SIGHUP 热重载日志级别与 REALITY 过渡兼容开关，不断开在线连接
ExecReload=/bin/kill -HUP $MAINPID
Restart=on-failure
RestartSec=3s
TimeoutStopSec=15s

# 最小权限与资源保护
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
LogsDirectory=xboard-core
ReadWritePaths=/var/log/xboard-core
LimitNOFILE=1048576
MemoryMax=1G

[Install]
WantedBy=multi-user.target
UNIT
  chmod 0644 "$SVC_DST"
}

do_rollback() {
  [[ -x "$BIN_BAK" ]] || die "未找到备份二进制 $BIN_BAK，无法回滚"
  info "回滚 xboard-core 到上一版本..."
  systemctl stop xboard-core || true
  cp -a "$BIN_BAK" "$BIN_DST"
  systemctl start xboard-core
  sleep 1
  systemctl --no-pager -n 10 status xboard-core || true
  ok "回滚完成"
}

do_uninstall() {
  if systemctl list-unit-files xboard-core.service >/dev/null 2>&1 && [[ -f "$SVC_DST" ]]; then
    info "停止并卸载 systemd 服务 xboard-core..."
    systemctl disable --now xboard-core || true
    rm -f "$SVC_DST" "$BIN_DST" "$BIN_BAK"
    systemctl daemon-reload
    ok "已移除 systemd 服务与二进制（配置文件保留在 ${CFG_DIR}/config.yaml）"
  fi
  if [[ -f "${DOCKER_DIR}/docker-compose.yml" ]] && command -v docker >/dev/null 2>&1; then
    info "停止并移除 Docker Compose 容器..."
    (cd "$DOCKER_DIR" && docker compose down) || true
    ok "已停止 Docker 容器（配置保留在 ${DOCKER_DIR}/.env）"
  fi
}

do_upgrade() {
  if [[ -f "${DOCKER_DIR}/docker-compose.yml" && ! -f "$SVC_DST" ]]; then
    command -v docker >/dev/null || die "未找到 docker"
    info "升级 Docker 镜像 ${IMAGE}..."
    (cd "$DOCKER_DIR" && docker compose pull && docker compose up -d)
    ok "Docker 升级完成"
    return
  fi

  [[ -x "$BIN_DST" ]] && { info "备份现有二进制 -> ${BIN_BAK}"; cp -a "$BIN_DST" "$BIN_BAK"; }
  if [[ -n "$LOCAL_BIN" ]]; then
    [[ -x "$LOCAL_BIN" ]] || die "找不到可执行文件 ${LOCAL_BIN}"
    install -m 0755 "$LOCAL_BIN" "${BIN_DST}.new"
  else
    download_release_binary "${BIN_DST}.new"
  fi
  mv -f "${BIN_DST}.new" "$BIN_DST"
  [[ -f "$SVC_DST" ]] || write_systemd_unit
  systemctl daemon-reload
  systemctl restart xboard-core
  sleep 2
  systemctl is-active --quiet xboard-core && ok "升级完成，服务运行正常（回滚命令：curl -fsSL https://raw.githubusercontent.com/${REPO}/main/scripts/install.sh | sudo bash -s -- --rollback）" \
    || die "升级后启动失败，请执行 journalctl -u xboard-core -n 40 排查或使用 --rollback 回滚"
}

write_yaml_config() {
  local cfg_path="${CFG_DIR}/config.yaml"
  local quoted_host quoted_key
  quoted_host="$(yaml_single_quote "$API_HOST")"
  quoted_key="$(yaml_single_quote "$API_KEY")"

  if [[ "$NODE_ID" == *","* ]]; then
    local clean_ids
    clean_ids="$(printf '%s' "$NODE_ID" | tr -d ' ')"
    cat > "$cfg_path" <<YAML
log:
  level: ${LOG_LEVEL}

machine:
  enabled: true
  api_host: ${quoted_host}
  machine_id: ${MACHINE_ID:-1}
  node_ids: [${clean_ids}]
  token: ${quoted_key}

api:
  listen: 127.0.0.1:8090
  metrics: true

kernel:
  xray: true
  singbox: false
  allow_private_targets: false
  reality_allow_legacy_x25519: ${LEGACY_X25519}

gate:
  ipv6_prefix_len: 64
  idle_grace_sec: 30
  idle_evict_sec: 15
  sync_remote_devices: true

audit:
  enabled: ${AUDIT_ENABLED}
  report_to_panel: true
  flush_every_sec: 30
  local_file: /var/log/xboard-core/audit.jsonl
  local_max_mb: 16
YAML
  else
    cat > "$cfg_path" <<YAML
log:
  level: ${LOG_LEVEL}

node:
  api_host: ${quoted_host}
  node_id: ${NODE_ID}
  api_key: ${quoted_key}
  timeout: 15
  retry: 3
  pull_every: 60

api:
  listen: 127.0.0.1:8090
  metrics: true

kernel:
  xray: true
  singbox: false
  allow_private_targets: false
  reality_allow_legacy_x25519: ${LEGACY_X25519}

gate:
  ipv6_prefix_len: 64
  idle_grace_sec: 30
  idle_evict_sec: 15
  sync_remote_devices: true

audit:
  enabled: ${AUDIT_ENABLED}
  report_to_panel: true
  flush_every_sec: 30
  local_file: /var/log/xboard-core/audit.jsonl
  local_max_mb: 16
YAML
  fi
  # root 持有配置，xboard-core 仅组可读（0640），防止被攻破进程自改 config.yaml
  chown root:xboard-core "$cfg_path"
  chmod 0640 "$cfg_path"
}

install_systemd() {
  if ! id -u xboard-core >/dev/null 2>&1; then
    useradd --system --no-create-home --shell /usr/sbin/nologin xboard-core
  fi
  install -d -m 0750 -o root -g xboard-core "$CFG_DIR"
  install -d -m 0750 -o xboard-core -g xboard-core "$LOG_DIR"

  if [[ -x "$BIN_DST" ]]; then
    info "备份现有二进制 -> ${BIN_BAK}"
    cp -a "$BIN_DST" "$BIN_BAK"
  fi

  if [[ -n "$LOCAL_BIN" ]]; then
    [[ -x "$LOCAL_BIN" ]] || die "找不到可执行文件 ${LOCAL_BIN}"
    install -m 0755 "$LOCAL_BIN" "${BIN_DST}.new"
  else
    download_release_binary "${BIN_DST}.new"
  fi
  mv -f "${BIN_DST}.new" "$BIN_DST"

  write_yaml_config
  write_systemd_unit
  systemctl daemon-reload
  systemctl enable xboard-core
  systemctl restart xboard-core

  sleep 2
  if systemctl is-active --quiet xboard-core; then
    ok "xboard-core (systemd) 启动成功！"
    if command -v curl >/dev/null && curl -fsS --max-time 3 http://127.0.0.1:8090/healthz >/dev/null 2>&1; then
      ok "健康检查 /healthz 正常"
    fi
    cat <<EOF

常用运维命令：
  查看状态：  sudo systemctl status xboard-core
  实时日志：  sudo journalctl -u xboard-core -f
  修改配置：  sudo nano ${CFG_DIR}/config.yaml
  不断流热切：sudo systemctl reload xboard-core   （热重载 log.level 与 reality_allow_legacy_x25519）
  查看指标：  curl -s http://127.0.0.1:8090/metrics | grep xboard_core_
  近期审计：  curl -s http://127.0.0.1:8090/audit/recent
  一键回滚：  curl -fsSL https://raw.githubusercontent.com/${REPO}/main/scripts/install.sh | sudo bash -s -- --rollback
EOF
  else
    warn "服务未能保持运行，最近日志如下："
    journalctl -u xboard-core -n 25 --no-pager || true
    exit 1
  fi
}

install_docker() {
  if ! command -v docker >/dev/null 2>&1; then
    die "未检测到 docker，请先安装 Docker（curl -fsSL https://get.docker.com | sh）或选择 systemd 原生部署"
  fi
  docker compose version >/dev/null 2>&1 || die "未检测到 docker compose 插件（docker compose version 失败）"

  mkdir -p "${DOCKER_DIR}/logs"
  cat > "${DOCKER_DIR}/docker-compose.yml" <<YAML
services:
  xboard-core:
    image: ${IMAGE}
    container_name: xboard-core
    restart: unless-stopped
    network_mode: host
    security_opt:
      - no-new-privileges:true
    cap_drop:
      - ALL
    cap_add:
      - NET_BIND_SERVICE
    mem_limit: 1g
    ulimits:
      nofile:
        soft: 1048576
        hard: 1048576
    env_file:
      - path: .env
        required: false
    environment:
      GODEBUG: multipathtcp=0
    volumes:
      - ./logs:/var/log/xboard-core
    healthcheck:
      test: ["CMD", "wget", "-qO-", "http://127.0.0.1:8090/healthz"]
      interval: 30s
      timeout: 5s
      retries: 3
      start_period: 10s
YAML

  local env_file="${DOCKER_DIR}/.env"
  {
    printf "XBOARD_API_HOST=%s\n" "$(dotenv_double_quote "$API_HOST")"
    printf "XBOARD_API_KEY=%s\n" "$(dotenv_double_quote "$API_KEY")"
    if [[ "$NODE_ID" == *","* ]]; then
      printf "XBOARD_MACHINE_ENABLED=true\n"
      printf "XBOARD_MACHINE_ID=%s\n" "${MACHINE_ID:-1}"
      printf "XBOARD_NODE_IDS=%s\n" "$(printf '%s' "$NODE_ID" | tr -d ' ')"
    else
      printf "XBOARD_NODE_ID=%s\n" "$NODE_ID"
    fi
    printf "XBOARD_REALITY_ALLOW_LEGACY_X25519=%s\n" "$LEGACY_X25519"
    printf "XBOARD_AUDIT_ENABLED=%s\n" "$AUDIT_ENABLED"
    printf "XBOARD_AUDIT_REPORT_TO_PANEL=true\n"
    printf "XBOARD_AUDIT_LOCAL_FILE=/var/log/xboard-core/audit.jsonl\n"
    printf "XBOARD_LOG_LEVEL=%s\n" "$LOG_LEVEL"
  } > "$env_file"
  chmod 0600 "$env_file"

  info "拉取镜像并启动容器 (${DOCKER_DIR})..."
  (cd "$DOCKER_DIR" && docker compose pull && docker compose up -d)
  sleep 2
  ok "xboard-core (Docker Compose) 已启动！"
  cat <<EOF

常用运维命令（目录：${DOCKER_DIR}）：
  查看日志：  cd ${DOCKER_DIR} && docker compose logs -f --tail=50
  更新镜像：  cd ${DOCKER_DIR} && docker compose pull && docker compose up -d
  修改配置：  nano ${DOCKER_DIR}/.env && cd ${DOCKER_DIR} && docker compose up -d
  查看指标：  curl -s http://127.0.0.1:8090/metrics | grep xboard_core_
EOF
}

case "$ACTION" in
  rollback) do_rollback; exit 0 ;;
  uninstall) do_uninstall; exit 0 ;;
  upgrade) do_upgrade; exit 0 ;;
esac

info "xboard-core 引导式安装向导（Xray-core v26.11.9 · 适配官方原版 Xboard）"

if [[ -z "$MODE" ]]; then
  if [[ "$NON_INTERACTIVE" -eq 1 ]] || ! has_tty; then
    MODE="systemd"
  else
    printf '\n请选择部署方式:\n' >/dev/tty
    printf '  1) systemd 原生服务（推荐：内存 ~15 MiB，支持 SIGHUP 不断流热切与 10 秒回滚）\n' >/dev/tty
    printf '  2) Docker Compose 容器部署（零配置文件 .env 驱动，host 网络模式）\n' >/dev/tty
    choice="$(prompt "请输入选项 (1/2)" "1")"
    [[ "$choice" == "2" ]] && MODE="docker" || MODE="systemd"
  fi
fi

[[ "$MODE" == "systemd" || "$MODE" == "docker" ]] || die "--mode 仅支持 systemd 或 docker"

[[ -n "$API_HOST" ]] || API_HOST="$(prompt "1) Xboard 面板地址（如 https://ui.example.com）" "")"
API_HOST="${API_HOST%/}"
[[ "$API_HOST" =~ ^https?://[^[:space:]]+$ ]] || die "面板地址格式无效（需以 http:// 或 https:// 开头）"

[[ -n "$API_KEY" ]] || API_KEY="$(prompt "2) Xboard 节点通讯密钥（server_token）" "")"
[[ -n "$API_KEY" ]] || die "通讯密钥不能为空"

[[ -n "$NODE_ID" ]] || NODE_ID="$(prompt "3) 节点 ID（单个如 40；多节点机器模式填逗号分隔如 40,41）" "")"
[[ "$(printf '%s' "$NODE_ID" | tr -d ' ')" =~ ^[0-9]+(,[0-9]+)*$ ]] || die "节点 ID 格式无效（需为正整数或逗号分隔整数）"

if [[ "$NODE_ID" == *","* ]]; then
  [[ -n "$MACHINE_ID" ]] || MACHINE_ID="$(prompt "   检测到多节点，请输入 Machine ID" "1")"
  [[ "$MACHINE_ID" =~ ^[0-9]+$ ]] || die "Machine ID 必须为正整数"
fi

if [[ -z "$LEGACY_X25519" ]]; then
  LEGACY_X25519="$(prompt_yn "4) 是否临时开启 REALITY 旧订阅过渡兼容（reality_allow_legacy_x25519）？" "n")"
else
  LEGACY_X25519="$(normalize_bool "$LEGACY_X25519")"
fi

if [[ -z "$AUDIT_ENABLED" ]]; then
  AUDIT_ENABLED="$(prompt_yn "5) 是否开启分用户访问域名审计并上报到面板 AccessAudit 插件？" "y")"
else
  AUDIT_ENABLED="$(normalize_bool "$AUDIT_ENABLED")"
fi

case "$LOG_LEVEL" in
  debug|info|warning|error) ;;
  *) die "--log-level 仅支持 debug / info / warning / error" ;;
esac

echo
info "配置摘要：mode=${MODE} api_host=${API_HOST} node_id=${NODE_ID} legacy_x25519=${LEGACY_X25519} audit=${AUDIT_ENABLED}"

if [[ "$MODE" == "docker" ]]; then
  install_docker
else
  install_systemd
fi
