#!/usr/bin/env bash
# xboard-core 一键引导式安装 / 协议探测确认 / 同机多节点 / 升级 / 10 秒回滚 / 卸载脚本（Linux amd64 / arm64）
#
# 一键交互式引导安装（支持安装前实时拉取面板协议确认 + 同机多端口独立实例）：
#   curl -fsSL https://raw.githubusercontent.com/uvian/xboard-core/main/scripts/install.sh | sudo bash
#
# 常用子命令：
#   sudo bash install.sh --upgrade                     # 升级二进制/镜像并重启全部已部署实例（自动备份 .bak）
#   sudo bash install.sh --rollback                    # 10 秒内回滚到上一个备份二进制并重启全部实例
#   sudo bash install.sh --uninstall [--name <inst>]   # 卸载指定实例或全部实例
#
# 同机部署第二个不同端口节点示例（也可直接再次运行交互向导自动引导）：
#   curl -fsSL https://raw.githubusercontent.com/uvian/xboard-core/main/scripts/install.sh | \
#     sudo bash -s -- --name node-9 --api-host https://ui.example.com --api-key 'TOKEN' --node-id 9 --node-type trojan
#
# 无人值守示例（适合批量部署 / Ansible）：
#   curl -fsSL https://raw.githubusercontent.com/uvian/xboard-core/main/scripts/install.sh | \
#     sudo bash -s -- --yes --mode systemd --api-host https://ui.example.com --api-key 'TOKEN' --node-id 8 --node-type vless --audit true --legacy-x25519 false
set -euo pipefail

REPO="${XBOARD_CORE_REPO:-uvian/xboard-core}"
REPO_LOWER="$(printf '%s' "$REPO" | tr '[:upper:]' '[:lower:]')"
BIN_DST="/usr/local/bin/xboard-core"
BIN_BAK="/usr/local/bin/xboard-core.bak"
UPDATER_BIN="/usr/local/sbin/xboard-core-updater"
UPDATER_SVC="/etc/systemd/system/xboard-core-updater.service"
UPDATER_PATH="/etc/systemd/system/xboard-core-updater.path"
CFG_DIR="/etc/xboard-core"
LOG_DIR="/var/log/xboard-core"
STATE_DIR="/var/lib/xboard-core"
UPGRADE_TRIGGER="${STATE_DIR}/upgrade.want"
IMAGE="${XBOARD_CORE_IMAGE:-ghcr.io/${REPO_LOWER}:latest}"

ACTION="install"
MODE=""
VERSION="latest"
LOCAL_BIN=""
INSTANCE_NAME=""
INSTANCE_EXPLICIT=0
API_HOST=""
API_KEY=""
NODE_ID=""
NODE_TYPE=""
MACHINE_ID=""
API_LISTEN=""
SINGBOX_ENABLED=""
INSTALL_SINGBOX=0
AUTO_UPGRADE=""
LEGACY_X25519=""
AUDIT_ENABLED=""
LOG_LEVEL="warning"
NON_INTERACTIVE=0
SKIP_VERIFY=0
SKIP_PROBE=0
TMP_DL_DIR=""
STAGED_BIN=""

# 探测结果缓存
PROBED_OK=0
PROBED_PROTOCOL=""
PROBED_SECURITY=""
PROBED_NETWORK=""
PROBED_PORT=""
PROBED_SNI=""
PROBED_USERS=""
PROBED_KERNEL=""
PROBED_NEEDS_SINGBOX="false"
PROBED_API_MODE=""

# 实例派生的路径（由 resolve_instance_paths 填充）
SVC_NAME="xboard-core"
SVC_DST="/etc/systemd/system/xboard-core.service"
CFG_PATH="${CFG_DIR}/config.yaml"
AUDIT_LOG="${LOG_DIR}/audit.jsonl"
CERT_DIR="${STATE_DIR}/certs"
SINGBOX_DIR="${STATE_DIR}/singbox"
DOCKER_DIR="/opt/xboard-core"
CONTAINER_NAME="xboard-core"

C_BOLD=$'\033[1m'
C_GREEN=$'\033[32m'
C_YELLOW=$'\033[33m'
C_RED=$'\033[31m'
C_CYAN=$'\033[36m'
C_RESET=$'\033[0m'

info() { printf '%s==> %s%s\n' "$C_BOLD" "$*" "$C_RESET"; }
ok()   { printf '%s✓ %s%s\n' "$C_GREEN" "$*" "$C_RESET"; }
warn() { printf '%s! %s%s\n' "$C_YELLOW" "$*" "$C_RESET"; }
die()  { printf '%s✗ %s%s%s\n' "$C_RED" "$*" "" "$C_RESET" >&2; exit 1; }

cleanup() {
  [[ -n "${TMP_DL_DIR:-}" && -d "${TMP_DL_DIR:-}" ]] && rm -rf "$TMP_DL_DIR" || true
}
trap cleanup EXIT

usage() {
  cat <<EOF
用法: sudo bash install.sh [选项]

操作模式:
  (默认)                         交互式引导安装（实时探测面板协议确认，支持同机多实例）
  --status                       多实例统一状态总览 + 调用 xboard-core -doctor 全链路体检
  --upgrade                      升级程序/容器镜像（带 -smoke 预检与失败自动回滚）并重启全部实例
  --rollback                     回滚 systemd 二进制到 ${BIN_BAK} 并重启全部实例
  --enable-auto-upgrade          开启面板 AccessAudit 看板一键无感升级守卫（特权分离 systemd path）
  --disable-auto-upgrade         关闭面板一键无感升级守卫
  --install-singbox              仅下载安装最新稳定版官方 sing-box 到 /usr/local/bin/sing-box（子进程隔离）
  --uninstall                    停止并卸载服务（配合 --name 仅卸载单个实例）

安装选项:
  --mode systemd|docker          部署方式（默认交互选择，推荐 systemd）
  --name <instance>              实例名（默认 default；同机部署第二个节点可填如 node-9 / v6）
  --version <tag|latest>         GitHub Release 版本号（默认 latest）
  --binary <path>                使用本地预编译二进制代替从 GitHub Releases 下载
  --api-host <url>               Xboard 面板地址（如 https://ui.example.com）
  --api-key <token>              Xboard 节点通讯密钥（server_token）
  --node-id <id|id1,id2>         单个节点 ID，或逗号分隔多节点 ID（自动启用机器模式）
  --node-type <proto>            可选：显式限定面板协议（vless/trojan/vmess/shadowsocks/hysteria/tuic/anytls），
                                 走官方 V1 UniProxy 接口绕开历史迁移 code 撞号问题
  --machine-id <id>              多节点机器模式时的 Machine ID（默认 1）
  --api-listen <ip:port>         本地监控/健康检查监听地址（默认 127.0.0.1:8090，多实例自动顺延）
  --singbox true|false           是否启用 sing-box 子进程内核（hysteria/tuic/anytls 会自动开启）
  --auto-upgrade true|false      是否启用面板看板一键无感升级守卫（默认询问；含 SHA256+smoke+自动回滚）
  --legacy-x25519 true|false     REALITY 过渡兼容开关（默认 false）
  --audit true|false             分用户访问审计与面板上报（默认 true）
  --log-level <level>            日志级别（debug/info/warning/error，默认 warning）
  --skip-probe                   跳过安装前面板协议实时探测
  --skip-verify                  跳过 SHA256SUMS.txt 校验（默认强制校验）
  --yes, -y                      非交互模式（缺失必填项将报错）
  -h, --help                     显示此帮助
EOF
}

need_arg() {
  [[ $# -ge 2 && -n "${2:-}" ]] || die "参数 $1 缺少取值"
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --status) ACTION="status"; shift ;;
    --upgrade) ACTION="upgrade"; shift ;;
    --rollback) ACTION="rollback"; shift ;;
    --uninstall) ACTION="uninstall"; shift ;;
    --enable-auto-upgrade) ACTION="enable-auto-upgrade"; shift ;;
    --disable-auto-upgrade) ACTION="disable-auto-upgrade"; shift ;;
    --install-singbox) ACTION="install-singbox"; shift ;;
    --mode) need_arg "$@"; MODE="$2"; shift 2 ;;
    --name) need_arg "$@"; INSTANCE_NAME="$2"; INSTANCE_EXPLICIT=1; shift 2 ;;
    --version) need_arg "$@"; VERSION="$2"; shift 2 ;;
    --binary) need_arg "$@"; LOCAL_BIN="$2"; shift 2 ;;
    --api-host) need_arg "$@"; API_HOST="$2"; shift 2 ;;
    --api-key) need_arg "$@"; API_KEY="$2"; shift 2 ;;
    --node-id) need_arg "$@"; NODE_ID="$2"; shift 2 ;;
    --node-type) need_arg "$@"; NODE_TYPE="$2"; shift 2 ;;
    --machine-id) need_arg "$@"; MACHINE_ID="$2"; shift 2 ;;
    --api-listen) need_arg "$@"; API_LISTEN="$2"; shift 2 ;;
    --singbox) need_arg "$@"; SINGBOX_ENABLED="$2"; shift 2 ;;
    --auto-upgrade) need_arg "$@"; AUTO_UPGRADE="$2"; shift 2 ;;
    --legacy-x25519) need_arg "$@"; LEGACY_X25519="$2"; shift 2 ;;
    --audit) need_arg "$@"; AUDIT_ENABLED="$2"; shift 2 ;;
    --log-level) need_arg "$@"; LOG_LEVEL="$2"; shift 2 ;;
    --skip-probe) SKIP_PROBE=1; shift ;;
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

normalize_node_type() {
  case "$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]' | tr -d '[:space:]')" in
    "") echo "" ;;
    vless) echo "vless" ;;
    vmess) echo "vmess" ;;
    trojan) echo "trojan" ;;
    ss|ss2022|shadowsocks) echo "shadowsocks" ;;
    hy2|hysteria2|hysteria) echo "hysteria" ;;
    tuic) echo "tuic" ;;
    anytls) echo "anytls" ;;
    *) die "不支持的 --node-type: $1（可选: vless/trojan/vmess/shadowsocks/hysteria/tuic/anytls）" ;;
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

json_str() {
  local json="$1" key="$2"
  if command -v jq >/dev/null 2>&1; then
    printf '%s' "$json" | jq -r --arg k "$key" '.[$k] // empty' 2>/dev/null || true
    return
  fi
  printf '%s' "$json" | sed -n "s/.*\"${key}\":\"\([^\"]*\)\".*/\1/p"
}

json_val() {
  local json="$1" key="$2"
  if command -v jq >/dev/null 2>&1; then
    printf '%s' "$json" | jq -r --arg k "$key" 'if has($k) then (.[$k] | tostring) else "" end' 2>/dev/null || true
    return
  fi
  printf '%s' "$json" | sed -n "s/.*\"${key}\":\([0-9a-zA-Z_-]*\).*/\1/p"
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo "amd64" ;;
    aarch64|arm64) echo "arm64" ;;
    *) die "不支持的 CPU 架构: $(uname -m)（当前支持 amd64 / arm64）" ;;
  esac
}

validate_instance_name() {
  local name="$1"
  if [[ -z "$name" || "$name" == "default" ]]; then
    return 0
  fi
  [[ "$name" =~ ^[a-zA-Z0-9][a-zA-Z0-9_-]{0,31}$ ]] \
    || die "实例名无效: ${name}（仅允许字母、数字、-、_，长度 1~32）"
}

resolve_instance_paths() {
  local name="${1:-default}"
  validate_instance_name "$name"
  if [[ -z "$name" || "$name" == "default" ]]; then
    INSTANCE_NAME="default"
    SVC_NAME="xboard-core"
    SVC_DST="/etc/systemd/system/xboard-core.service"
    CFG_PATH="${CFG_DIR}/config.yaml"
    AUDIT_LOG="${LOG_DIR}/audit.jsonl"
    CERT_DIR="${STATE_DIR}/certs"
    SINGBOX_DIR="${STATE_DIR}/singbox"
    DOCKER_DIR="/opt/xboard-core"
    CONTAINER_NAME="xboard-core"
  else
    INSTANCE_NAME="$name"
    SVC_NAME="xboard-core-${name}"
    SVC_DST="/etc/systemd/system/xboard-core-${name}.service"
    CFG_PATH="${CFG_DIR}/${name}.yaml"
    AUDIT_LOG="${LOG_DIR}/audit-${name}.jsonl"
    CERT_DIR="${STATE_DIR}/certs-${name}"
    SINGBOX_DIR="${STATE_DIR}/singbox-${name}"
    DOCKER_DIR="/opt/xboard-core-${name}"
    CONTAINER_NAME="xboard-core-${name}"
  fi
}

list_systemd_services() {
  local f base
  for f in /etc/systemd/system/xboard-core.service /etc/systemd/system/xboard-core-*.service; do
    [[ -f "$f" ]] || continue
    base="$(basename "$f" .service)"
    [[ "$base" == "xboard-core-updater" ]] && continue
    printf '%s\n' "$base"
  done
}

list_docker_dirs() {
  local d
  for d in /opt/xboard-core /opt/xboard-core-*; do
    [[ -f "${d}/docker-compose.yml" ]] || continue
    printf '%s\n' "$d"
  done
}

port_is_claimed() {
  local port="$1" exclude_cfg="${2:-}" exclude_env="${3:-}"
  if command -v ss >/dev/null 2>&1; then
    if ss -lnt 2>/dev/null | awk '{print $4}' | grep -Eq "(^|:)${port}$"; then
      return 0
    fi
  fi
  local f
  for f in "${CFG_DIR}"/*.yaml; do
    [[ -f "$f" ]] || continue
    [[ -n "$exclude_cfg" && "$f" == "$exclude_cfg" ]] && continue
    if grep -Eq "listen:[[:space:]]*['\"]?[^#]*:${port}(['\"]|[[:space:]]|$)" "$f" 2>/dev/null; then
      return 0
    fi
  done
  for f in /opt/xboard-core/.env /opt/xboard-core-*/.env; do
    [[ -f "$f" ]] || continue
    [[ -n "$exclude_env" && "$f" == "$exclude_env" ]] && continue
    if grep -Eq "^XBOARD_API_LISTEN=.*:${port}[\"']?$" "$f" 2>/dev/null; then
      return 0
    fi
  done
  return 1
}

pick_free_api_listen() {
  if [[ -n "$API_LISTEN" ]]; then
    return 0
  fi
  # 若覆盖重装已有实例，尽量沿用该实例原来的 api.listen
  if [[ -f "$CFG_PATH" ]]; then
    local existing=""
    existing="$(awk '/^[[:space:]]*listen:[[:space:]]*/ {gsub(/["'\''[:space:]]/, "", $2); print $2; exit}' "$CFG_PATH" 2>/dev/null || true)"
    if [[ -n "$existing" ]]; then
      API_LISTEN="$existing"
      return 0
    fi
  fi
  if [[ -f "${DOCKER_DIR}/.env" ]]; then
    local existing_env=""
    existing_env="$(awk -F= '/^XBOARD_API_LISTEN=/ {gsub(/["'\''[:space:]]/, "", $2); print $2; exit}' "${DOCKER_DIR}/.env" 2>/dev/null || true)"
    if [[ -n "$existing_env" ]]; then
      API_LISTEN="$existing_env"
      return 0
    fi
  fi
  if [[ "$INSTANCE_NAME" == "default" ]]; then
    API_LISTEN="127.0.0.1:8090"
    return 0
  fi
  local p
  for p in $(seq 8091 8190); do
    if ! port_is_claimed "$p" "$CFG_PATH" "${DOCKER_DIR}/.env"; then
      API_LISTEN="127.0.0.1:${p}"
      return 0
    fi
  done
  die "8091~8190 均已被占用，请通过 --api-listen 手动指定本地监控监听地址"
}

extract_default_panel_creds() {
  # 同机部署第二个节点时，从默认实例尝试提取 api_host 与 api_key 作为便捷默认值（不回显明文密钥）
  local f=""
  if [[ -f "${CFG_DIR}/config.yaml" ]]; then
    f="${CFG_DIR}/config.yaml"
    DEFAULT_HOST="$(awk '/^[^[:space:]#]/ {sec=$1} (sec=="node:" || sec=="machine:") && /^[[:space:]]*api_host:[[:space:]]*/ {sub(/^[[:space:]]*api_host:[[:space:]]*/, ""); gsub(/^[\x27"]|[\x27"]$/, ""); print; exit}' "$f" 2>/dev/null || true)"
    DEFAULT_KEY="$(awk '/^[^[:space:]#]/ {sec=$1} (sec=="node:" || sec=="machine:") && /^[[:space:]]*(api_key|token):[[:space:]]*/ {sub(/^[[:space:]]*(api_key|token):[[:space:]]*/, ""); gsub(/^[\x27"]|[\x27"]$/, ""); gsub(/\x27\x27/, "\x27"); print; exit}' "$f" 2>/dev/null || true)"
  elif [[ -f "/opt/xboard-core/.env" ]]; then
    f="/opt/xboard-core/.env"
    DEFAULT_HOST="$(awk -F= '/^XBOARD_API_HOST=/ {sub(/^XBOARD_API_HOST=/, ""); gsub(/^"|"$/, ""); print; exit}' "$f" 2>/dev/null || true)"
    DEFAULT_KEY="$(awk -F= '/^XBOARD_API_KEY=/ {sub(/^XBOARD_API_KEY=/, ""); gsub(/^"|"$/, ""); gsub(/\\"/, "\""); gsub(/\\\$/, "$"); gsub(/\\\\/, "\\"); print; exit}' "$f" 2>/dev/null || true)"
  fi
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
  [[ -n "${TMP_DL_DIR:-}" && -d "${TMP_DL_DIR:-}" ]] || TMP_DL_DIR="$(mktemp -d)"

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

stage_binary() {
  if [[ -n "$STAGED_BIN" && -x "$STAGED_BIN" ]]; then
    return 0
  fi
  [[ -n "${TMP_DL_DIR:-}" && -d "${TMP_DL_DIR:-}" ]] || TMP_DL_DIR="$(mktemp -d)"
  if [[ -n "$LOCAL_BIN" ]]; then
    [[ -x "$LOCAL_BIN" ]] || die "找不到可执行文件 ${LOCAL_BIN}"
    install -m 0755 "$LOCAL_BIN" "${TMP_DL_DIR}/xboard-core"
  else
    download_release_binary "${TMP_DL_DIR}/xboard-core"
  fi
  STAGED_BIN="${TMP_DL_DIR}/xboard-core"
}

run_probe_once() {
  local probe_node_id="$1" probe_type="$2" probe_mach="$3"
  local raw="" err_file=""
  [[ -n "${TMP_DL_DIR:-}" && -d "${TMP_DL_DIR:-}" ]] || TMP_DL_DIR="$(mktemp -d)"
  err_file="${TMP_DL_DIR}/probe.err"

  local -a args=("-probe" "-json" "-api-host" "$API_HOST" "-node-id" "$probe_node_id")
  [[ -n "$probe_type" ]] && args+=("-node-type" "$probe_type")
  [[ -n "$probe_mach" ]] && args+=("-machine-id" "$probe_mach")

  if [[ "$MODE" == "docker" && -z "$LOCAL_BIN" ]]; then
    if ! raw="$(docker run --rm --network host -e XBOARD_API_KEY="$API_KEY" "$IMAGE" "${args[@]}" 2>"$err_file")"; then
      PROBE_ERR="$(cat "$err_file" 2>/dev/null || true)"
      return 1
    fi
  else
    stage_binary
    if ! raw="$(XBOARD_API_KEY="$API_KEY" "$STAGED_BIN" "${args[@]}" 2>"$err_file")"; then
      PROBE_ERR="$(cat "$err_file" 2>/dev/null || true)"
      return 1
    fi
  fi

  PROBED_JSON="$raw"
  PROBED_API_MODE="$(json_str "$raw" api_mode)"
  PROBED_PROTOCOL="$(json_str "$raw" protocol)"
  PROBED_SECURITY="$(json_str "$raw" security)"
  PROBED_NETWORK="$(json_str "$raw" network)"
  PROBED_PORT="$(json_val "$raw" server_port)"
  PROBED_SNI="$(json_str "$raw" sni)"
  PROBED_USERS="$(json_val "$raw" users)"
  PROBED_KERNEL="$(json_str "$raw" recommended_kernel)"
  PROBED_NEEDS_SINGBOX="$(json_val "$raw" needs_singbox)"
  PROBED_OK=1
  return 0
}

check_port_conflict() {
  local port="$1"
  [[ -n "$port" && "$port" != "0" ]] || return 0
  command -v ss >/dev/null 2>&1 || return 0
  local hits=""
  hits="$(ss -lntup 2>/dev/null | awk -v p="$port" '$5 ~ ("(:|\\])" p "$") {print $1, $5, $7}' | sort -u || true)"
  [[ -n "$hits" ]] || return 0
  if [[ "$INSTANCE_NAME" == "default" && -f "$SVC_DST" ]] && printf '%s' "$hits" | grep -q 'xboard-core'; then
    warn "端口 ${port} 当前正由现有 xboard-core 占用（覆盖重装后将自动平滑重启接管）。"
  else
    warn "端口 ${port} 当前已被占用："
    printf '%s\n' "$hits" | sed 's/^/    /'
    warn "若为本机其他节点或 Nginx/Caddy，请在面板为本节点配置不同端口，或先释放端口 ${port}。"
  fi
}

print_probe_summary() {
  local nid="$1"
  local mode_desc="$PROBED_API_MODE"
  [[ -n "$NODE_TYPE" ]] && mode_desc="${PROBED_API_MODE} (node_type=${NODE_TYPE})"
  printf '\n%s==> 面板实时探测结果（节点 #%s）:%s\n' "$C_CYAN" "$nid" "$C_RESET"
  printf '    接口模式 : %s\n' "${mode_desc:-v2}"
  printf '    协议类型 : %s\n' "${PROBED_PROTOCOL:-<unknown>}"
  printf '    安全模式 : %s\n' "${PROBED_SECURITY:-none}"
  printf '    传输方式 : %s\n' "${PROBED_NETWORK:-raw/default}"
  printf '    监听端口 : %s\n' "${PROBED_PORT:-0}"
  [[ -n "$PROBED_SNI" ]] && printf '    伪装/SNI : %s\n' "$PROBED_SNI"
  printf '    可用用户 : %s\n' "${PROBED_USERS:-0}"
  printf '    推荐内核 : %s\n' "${PROBED_KERNEL:-xray}"

  if [[ "${PROBED_USERS:-0}" == "0" ]]; then
    warn "面板返回可用用户数为 0！常见原因："
    warn "  1) Xboard 历史迁移导致旧节点的 code 与当前节点 id 撞号，拉到了错误协议的旧节点；"
    warn "  2) 该节点所属权限组下暂无有效（未过期/未封禁/有流量）用户。"
  fi
  check_port_conflict "$PROBED_PORT"
}

probe_and_confirm() {
  [[ "$SKIP_PROBE" -eq 0 ]] || return 0

  if [[ "$MODE" == "docker" && -z "$LOCAL_BIN" ]]; then
    command -v docker >/dev/null 2>&1 || die "未检测到 docker，请先安装 Docker 或选择 systemd 部署"
    info "预拉取镜像用于面板协议探测 (${IMAGE})..."
    docker pull "$IMAGE" >/dev/null || die "拉取镜像失败：${IMAGE}"
  else
    stage_binary
  fi

  # 机器模式：逐个探测节点 ID（官方 V2 机器模式严格按 id 查询，不会撞 code）
  if [[ "$NODE_ID" == *","* ]]; then
    local clean_ids id
    clean_ids="$(printf '%s' "$NODE_ID" | tr -d ' ')"
    IFS=',' read -r -a _ids <<< "$clean_ids"
    local any_sb=0
    for id in "${_ids[@]}"; do
      info "正在探测机器模式节点 #${id}..."
      if run_probe_once "$id" "" "${MACHINE_ID:-1}"; then
        print_probe_summary "$id"
        [[ "$PROBED_NEEDS_SINGBOX" == "true" ]] && any_sb=1
      else
        warn "探测节点 #${id} 失败: ${PROBE_ERR:-unknown error}"
      fi
    done
    [[ "$any_sb" -eq 1 && -z "$SINGBOX_ENABLED" ]] && SINGBOX_ENABLED="true"
    if [[ "$NON_INTERACTIVE" -eq 0 ]] && has_tty; then
      local ok_go
      ok_go="$(prompt_yn "以上节点探测结果是否确认继续安装？" "y")"
      [[ "$ok_go" == "true" ]] || die "用户取消安装"
    fi
    return 0
  fi

  # 单节点模式：探测 + 交互确认 + 协议不匹配时一键按 node_type 重拉
  while true; do
    info "正在从面板拉取节点 #${NODE_ID}${NODE_TYPE:+ (node_type=${NODE_TYPE})} 配置进行核验..."
    if run_probe_once "$NODE_ID" "$NODE_TYPE" ""; then
      print_probe_summary "$NODE_ID"
      if [[ "$NON_INTERACTIVE" -eq 1 ]] || ! has_tty; then
        ok "非交互模式：面板协议核验完成（protocol=${PROBED_PROTOCOL} port=${PROBED_PORT} users=${PROBED_USERS}）"
        break
      fi
      local confirmed
      confirmed="$(prompt_yn "以上协议与端口是否与你在面板上配置的节点一致？" "y")"
      if [[ "$confirmed" == "true" ]]; then
        break
      fi
    else
      warn "面板拉取失败：${PROBE_ERR:-unknown error}"
      if [[ "$NON_INTERACTIVE" -eq 1 ]] || ! has_tty; then
        die "面板协议探测失败（如确认配置无误且需离线跳过，可加 --skip-probe）"
      fi
    fi

    printf '\n%s提示：若面板是从旧版迁移而来，V2 接口会优先匹配旧节点 code 导致跨协议拉错节点。%s\n' "$C_YELLOW" "$C_RESET" >/dev/tty
    printf '选择该节点在面板上的实际协议类型，将通过官方 V1 UniProxy 接口按协议精确拉取：\n' >/dev/tty
    printf '  1) vless        (VLESS / REALITY / Vision / XHTTP)\n' >/dev/tty
    printf '  2) trojan       (Trojan / TLS / REALITY)\n' >/dev/tty
    printf '  3) vmess        (VMess)\n' >/dev/tty
    printf '  4) shadowsocks  (Shadowsocks / SS2022)\n' >/dev/tty
    printf '  5) hysteria     (Hysteria2，需 sing-box)\n' >/dev/tty
    printf '  6) tuic         (TUIC，需 sing-box)\n' >/dev/tty
    printf '  7) anytls       (AnyTLS，需 sing-box)\n' >/dev/tty
    printf '  8) 重新输入 节点 ID / 面板密钥（恢复默认 V2 探测）\n' >/dev/tty
    printf '  0) 取消安装\n' >/dev/tty
    local sel
    sel="$(prompt "请选择 (0-8)" "1")"
    case "$sel" in
      1) NODE_TYPE="vless" ;;
      2) NODE_TYPE="trojan" ;;
      3) NODE_TYPE="vmess" ;;
      4) NODE_TYPE="shadowsocks" ;;
      5) NODE_TYPE="hysteria" ;;
      6) NODE_TYPE="tuic" ;;
      7) NODE_TYPE="anytls" ;;
      8)
        NODE_TYPE=""
        NODE_ID="$(prompt "节点 ID" "$NODE_ID")"
        [[ "$(printf '%s' "$NODE_ID" | tr -d ' ')" =~ ^[0-9]+$ ]] || die "节点 ID 必须为正整数"
        local new_key=""
        new_key="$(prompt "通讯密钥（直接回车保持不变）" "")"
        [[ -n "$new_key" ]] && API_KEY="$new_key"
        ;;
      0) die "用户取消安装" ;;
      *) warn "无效选项: ${sel}" ;;
    esac
  done
}

write_systemd_unit() {
  cat > "$SVC_DST" <<UNIT
[Unit]
Description=xboard-core (${INSTANCE_NAME}) (Xboard Xray-core node backend)
Documentation=https://github.com/uvian/xboard-core
After=network-online.target nss-lookup.target
Wants=network-online.target

[Service]
Type=simple
User=xboard-core
Group=xboard-core
# 纵深防御：关闭 Go runtime 侧 MPTCP（CVE-2026-98432）
Environment=GODEBUG=multipathtcp=0
WorkingDirectory=${CFG_DIR}
ExecStart=${BIN_DST} -c ${CFG_PATH}
# SIGHUP 热重载日志级别、出站策略、并发上限与 REALITY 过渡兼容开关，不断开在线连接
ExecReload=/bin/kill -HUP \$MAINPID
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
StateDirectory=xboard-core
ReadWritePaths=${LOG_DIR} ${STATE_DIR}
LimitNOFILE=1048576
MemoryMax=1G

[Install]
WantedBy=multi-user.target
UNIT
  chmod 0644 "$SVC_DST"
}

do_rollback() {
  [[ -x "$BIN_BAK" ]] || die "未找到备份二进制 $BIN_BAK，无法回滚"
  local -a units=()
  if [[ "$INSTANCE_EXPLICIT" -eq 1 ]]; then
    resolve_instance_paths "$INSTANCE_NAME"
    [[ -f "$SVC_DST" ]] || die "未找到服务单元 ${SVC_DST}"
    units=("$SVC_NAME")
  else
    mapfile -t units < <(list_systemd_services)
    [[ ${#units[@]} -gt 0 ]] || units=("xboard-core")
  fi

  info "回滚 xboard-core 二进制到上一版本（影响实例：${units[*]}）..."
  local u
  for u in "${units[@]}"; do
    systemctl stop "$u" || true
  done
  cp -a "$BIN_BAK" "$BIN_DST"
  for u in "${units[@]}"; do
    systemctl start "$u"
  done
  sleep 1
  for u in "${units[@]}"; do
    systemctl --no-pager -n 8 status "$u" || true
  done
  ok "回滚完成"
}

do_uninstall() {
  if [[ "$INSTANCE_EXPLICIT" -eq 1 ]]; then
    resolve_instance_paths "$INSTANCE_NAME"
    if [[ -f "$SVC_DST" ]]; then
      info "停止并卸载 systemd 服务 ${SVC_NAME}..."
      systemctl disable --now "$SVC_NAME" || true
      rm -f "$SVC_DST"
      systemctl daemon-reload
      ok "已移除 ${SVC_NAME}（配置保留在 ${CFG_PATH}）"
    fi
    if [[ -f "${DOCKER_DIR}/docker-compose.yml" ]] && command -v docker >/dev/null 2>&1; then
      info "停止并移除 Docker Compose 实例 (${DOCKER_DIR})..."
      (cd "$DOCKER_DIR" && docker compose down) || true
      ok "已停止 Docker 实例（配置保留在 ${DOCKER_DIR}/.env）"
    fi
    local remaining
    remaining="$(list_systemd_services | wc -l | tr -d ' ')"
    if [[ "$remaining" == "0" ]]; then
      systemctl disable --now xboard-core-updater.path 2>/dev/null || true
      rm -f "$UPDATER_PATH" "$UPDATER_SVC" "$UPDATER_BIN" "$UPGRADE_TRIGGER" "$BIN_DST" "$BIN_BAK"
      systemctl daemon-reload 2>/dev/null || true
      ok "已无剩余 systemd 实例，已清理二进制与自动升级守卫"
    fi
    return 0
  fi

  local -a units=() ddirs=()
  mapfile -t units < <(list_systemd_services)
  mapfile -t ddirs < <(list_docker_dirs)

  if [[ ${#units[@]} -gt 1 && "$NON_INTERACTIVE" -eq 0 ]] && has_tty; then
    printf '\n检测到以下 systemd 实例：\n' >/dev/tty
    local i=1
    for u in "${units[@]}"; do
      printf '  %d) %s\n' "$i" "$u" >/dev/tty
      i=$((i + 1))
    done
    printf '  a) 卸载全部实例\n' >/dev/tty
    local ans
    ans="$(prompt "请选择要卸载的序号或输入 a 全部卸载" "a")"
    if [[ "$ans" != "a" && "$ans" != "A" ]]; then
      [[ "$ans" =~ ^[0-9]+$ && "$ans" -ge 1 && "$ans" -le ${#units[@]} ]] || die "无效序号: $ans"
      local picked="${units[$((ans - 1))]}"
      local inst="${picked#xboard-core-}"
      [[ "$picked" == "xboard-core" ]] && inst="default"
      INSTANCE_EXPLICIT=1
      INSTANCE_NAME="$inst"
      do_uninstall
      return 0
    fi
  fi

  local u d
  for u in "${units[@]}"; do
    info "停止并卸载 systemd 服务 ${u}..."
    systemctl disable --now "$u" || true
    rm -f "/etc/systemd/system/${u}.service"
  done
  if [[ ${#units[@]} -gt 0 ]]; then
    systemctl disable --now xboard-core-updater.path 2>/dev/null || true
    rm -f "$UPDATER_PATH" "$UPDATER_SVC" "$UPDATER_BIN" "$UPGRADE_TRIGGER" "$BIN_DST" "$BIN_BAK"
    systemctl daemon-reload
    ok "已移除全部 systemd 服务、升级守卫与二进制（配置文件保留在 ${CFG_DIR}/）"
  fi
  for d in "${ddirs[@]}"; do
    if command -v docker >/dev/null 2>&1; then
      info "停止并移除 Docker Compose 实例 (${d})..."
      (cd "$d" && docker compose down) || true
      ok "已停止 Docker 实例（配置保留在 ${d}/.env）"
    fi
  done
}

install_singbox_binary() {
  local arch tag ver tarball url
  arch="$(detect_arch)"
  command -v curl >/dev/null || die "缺少 curl"
  command -v tar >/dev/null || die "缺少 tar"
  [[ -n "${TMP_DL_DIR:-}" && -d "${TMP_DL_DIR:-}" ]] || TMP_DL_DIR="$(mktemp -d)"

  info "正在查询最新稳定版官方 SagerNet/sing-box..."
  tag="$(curl -fsSL --retry 2 --connect-timeout 15 "https://api.github.com/repos/SagerNet/sing-box/releases/latest" \
    | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
  [[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "未能获取到合法的 sing-box 稳定版本号（got=${tag:-empty}）"
  ver="${tag#v}"
  tarball="sing-box-${ver}-linux-${arch}.tar.gz"
  url="https://github.com/SagerNet/sing-box/releases/download/${tag}/${tarball}"

  info "正在下载官方 sing-box ${tag} (${arch})..."
  curl -fSL --retry 3 --connect-timeout 15 -o "${TMP_DL_DIR}/${tarball}" "$url" \
    || die "下载 sing-box 失败：${url}"
  tar -xzf "${TMP_DL_DIR}/${tarball}" -C "${TMP_DL_DIR}"
  local bin_src="${TMP_DL_DIR}/sing-box-${ver}-linux-${arch}/sing-box"
  [[ -x "$bin_src" ]] || die "解压包中未找到 sing-box 可执行文件"
  "$bin_src" version >/dev/null || die "sing-box 自检失败，拒绝安装"
  install -m 0755 "$bin_src" /usr/local/bin/sing-box
  ok "官方 sing-box ${tag} 已安装至 /usr/local/bin/sing-box（子进程隔离，不影响 xboard-core 主二进制安全边界）"
}

install_updater_units() {
  install -d -m 0750 -o xboard-core -g xboard-core "$STATE_DIR"
  cat > "$UPDATER_BIN" <<UPDATER
#!/usr/bin/env bash
# xboard-core 特权分离无感升级执行器（仅接受严格 vX.Y.Z 稳定版，强制 SHA256 + -smoke 预检 + 10 秒 /healthz 失败自动回滚）
set -euo pipefail

REPO="${REPO}"
BIN_DST="${BIN_DST}"
BIN_BAK="${BIN_BAK}"
TRIGGER_FILE="${UPGRADE_TRIGGER}"

[[ -f "\$TRIGGER_FILE" ]] || exit 0
TARGET_VER="\$(tr -d '[:space:]' < "\$TRIGGER_FILE" || true)"
rm -f "\$TRIGGER_FILE"

if [[ ! "\$TARGET_VER" =~ ^v[0-9]+\.[0-9]+\.[0-9]+\$ ]]; then
  echo "xboard-core-updater: rejected invalid target version: \${TARGET_VER}" >&2
  exit 0
fi

CUR_VER=""
if [[ -x "\$BIN_DST" ]]; then
  CUR_VER="\$("\$BIN_DST" -version 2>/dev/null | tr -d '[:space:]' || true)"
  [[ "\$CUR_VER" == v* ]] || CUR_VER="v\${CUR_VER}"
fi
if [[ "\$CUR_VER" == "\$TARGET_VER" ]]; then
  echo "xboard-core-updater: already at \${TARGET_VER}"
  exit 0
fi

case "\$(uname -m)" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "xboard-core-updater: unsupported arch \$(uname -m)" >&2; exit 1 ;;
esac

TMP_DIR="\$(mktemp -d)"
trap 'rm -rf "\$TMP_DIR"' EXIT
BIN_NAME="xboard-core-linux-\${ARCH}"
BASE_URL="https://github.com/\${REPO}/releases/download/\${TARGET_VER}"

echo "xboard-core-updater: downloading \${BIN_NAME} (\${TARGET_VER})..."
curl -fSL --retry 3 --connect-timeout 15 -o "\${TMP_DIR}/\${BIN_NAME}" "\${BASE_URL}/\${BIN_NAME}"
curl -fsSL --retry 2 --connect-timeout 10 -o "\${TMP_DIR}/SHA256SUMS.txt" "\${BASE_URL}/SHA256SUMS.txt"

EXPECTED="\$(awk -v f="\$BIN_NAME" '\$2 == f || \$2 == "*"f {print \$1; exit}' "\${TMP_DIR}/SHA256SUMS.txt")"
[[ -n "\$EXPECTED" ]] || { echo "xboard-core-updater: checksum missing for \${BIN_NAME}" >&2; exit 1; }
ACTUAL="\$(sha256sum "\${TMP_DIR}/\${BIN_NAME}" | awk '{print \$1}')"
[[ "\$ACTUAL" == "\$EXPECTED" ]] || { echo "xboard-core-updater: SHA256 mismatch!" >&2; exit 1; }

chmod 0755 "\${TMP_DIR}/\${BIN_NAME}"
"\${TMP_DIR}/\${BIN_NAME}" -version >/dev/null
"\${TMP_DIR}/\${BIN_NAME}" -smoke >/dev/null

[[ -x "\$BIN_DST" ]] && cp -a "\$BIN_DST" "\$BIN_BAK"
install -m 0755 "\${TMP_DIR}/\${BIN_NAME}" "\${BIN_DST}.new"
mv -f "\${BIN_DST}.new" "\$BIN_DST"

mapfile -t UNITS < <(for f in /etc/systemd/system/xboard-core.service /etc/systemd/system/xboard-core-*.service; do
  [[ -f "\$f" ]] || continue
  b="\$(basename "\$f" .service)"
  [[ "\$b" == "xboard-core-updater" ]] && continue
  printf '%s\n' "\$b"
done)

for u in "\${UNITS[@]}"; do
  systemctl restart "\$u" || true
done

FAILED=0
for _ in \$(seq 1 5); do
  sleep 2
  FAILED=0
  for u in "\${UNITS[@]}"; do
    if ! systemctl is-active --quiet "\$u"; then
      FAILED=1
      break
    fi
    cfg="/etc/xboard-core/config.yaml"
    [[ "\$u" != "xboard-core" ]] && cfg="/etc/xboard-core/\${u#xboard-core-}.yaml"
    listen="\$(awk '/^[[:space:]]*listen:[[:space:]]*/ {gsub(/["'\''[:space:]]/, "", \$2); print \$2; exit}' "\$cfg" 2>/dev/null || true)"
    if [[ -n "\$listen" ]] && command -v curl >/dev/null 2>&1; then
      if ! curl -fsS --max-time 2 "http://\${listen}/healthz" >/dev/null 2>&1; then
        FAILED=1
        break
      fi
    fi
  done
  [[ "\$FAILED" -eq 0 ]] && break
done

if [[ "\$FAILED" -ne 0 ]]; then
  echo "xboard-core-updater: health check failed after upgrade to \${TARGET_VER}; rolling back to \${BIN_BAK}!" >&2
  if [[ -x "\$BIN_BAK" ]]; then
    cp -a "\$BIN_BAK" "\$BIN_DST"
    for u in "\${UNITS[@]}"; do
      systemctl restart "\$u" || true
    done
  fi
  exit 1
fi
echo "xboard-core-updater: upgraded all instances (\${UNITS[*]}) to \${TARGET_VER} successfully."
UPDATER
  chmod 0750 "$UPDATER_BIN"
  chown root:root "$UPDATER_BIN"

  cat > "$UPDATER_SVC" <<USVC
[Unit]
Description=xboard-core privilege-separated seamless upgrader
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=${UPDATER_BIN}
TimeoutStartSec=180s
USVC
  chmod 0644 "$UPDATER_SVC"

  cat > "$UPDATER_PATH" <<UPATH
[Unit]
Description=Watch xboard-core panel-requested upgrade trigger

[Path]
PathExists=${UPGRADE_TRIGGER}
Unit=xboard-core-updater.service

[Install]
WantedBy=multi-user.target
UPATH
  chmod 0644 "$UPDATER_PATH"
  systemctl daemon-reload
  systemctl enable --now xboard-core-updater.path
}

toggle_auto_upgrade() {
  local want="$1" # true | false
  local -a cfgs=()
  for f in "${CFG_DIR}"/*.yaml; do
    [[ -f "$f" ]] && cfgs+=("$f")
  done
  if [[ "$want" == "true" ]]; then
    if ! id -u xboard-core >/dev/null 2>&1; then
      die "未检测到 xboard-core 安装，请先安装服务"
    fi
    install_updater_units
    for f in "${cfgs[@]}"; do
      if grep -Eq '^upgrade:' "$f"; then
        sed -i -E '/^upgrade:/,/^[^[:space:]]/ s/^([[:space:]]*enabled:[[:space:]]*)(true|false)/\1true/' "$f"
      else
        printf '\nupgrade:\n  enabled: true\n  trigger_file: %s\n' "$UPGRADE_TRIGGER" >> "$f"
      fi
    done
    local u ufile need_reload=0
    while IFS= read -r u; do
      [[ -n "$u" ]] || continue
      ufile="/etc/systemd/system/${u}.service"
      if [[ -f "$ufile" ]] && ! grep -Fq "$STATE_DIR" "$ufile"; then
        if grep -Eq '^ReadWritePaths=' "$ufile"; then
          sed -i -E "s|^(ReadWritePaths=.*)$|\1 ${STATE_DIR}|" "$ufile"
        else
          sed -i -E "/^ProtectSystem=/a StateDirectory=xboard-core\nReadWritePaths=${STATE_DIR}" "$ufile"
        fi
        need_reload=1
      fi
    done < <(list_systemd_services)
    [[ "$need_reload" -eq 1 ]] && systemctl daemon-reload
    while IFS= read -r u; do
      [[ -n "$u" ]] && systemctl restart "$u" || true
    done < <(list_systemd_services)
    ok "已开启面板 AccessAudit 一键无感升级守卫（xboard-core-updater.path 已启用，全部实例已重载）"
  else
    systemctl disable --now xboard-core-updater.path 2>/dev/null || true
    rm -f "$UPDATER_PATH" "$UPDATER_SVC" "$UPDATER_BIN" "$UPGRADE_TRIGGER"
    systemctl daemon-reload 2>/dev/null || true
    for f in "${cfgs[@]}"; do
      if grep -Eq '^upgrade:' "$f"; then
        sed -i -E '/^upgrade:/,/^[^[:space:]]/ s/^([[:space:]]*enabled:[[:space:]]*)(true|false)/\1false/' "$f"
      fi
    done
    local u
    while IFS= read -r u; do
      [[ -n "$u" ]] && systemctl restart "$u" || true
    done < <(list_systemd_services)
    ok "已关闭面板一键无感升级守卫"
  fi
}

do_status() {
  info "xboard-core 多实例状态总览"
  local bin_ver="未安装"
  [[ -x "$BIN_DST" ]] && bin_ver="$("$BIN_DST" -version 2>/dev/null || echo unknown)"
  local updater_st="disabled"
  systemctl is-active --quiet xboard-core-updater.path 2>/dev/null && updater_st="armed"
  printf '  二进制版本 : %s (%s)\n' "$bin_ver" "$BIN_DST"
  printf '  无感升级守卫: %s\n' "$updater_st"
  printf '  sing-box   : %s\n\n' "$(command -v sing-box 2>/dev/null || echo '未安装')"

  local -a units=() ddirs=()
  mapfile -t units < <(list_systemd_services)
  mapfile -t ddirs < <(list_docker_dirs)

  if [[ ${#units[@]} -gt 0 ]]; then
    printf '%-24s %-10s %-10s %-8s %-18s %-8s\n' "SERVICE" "STATE" "MEMORY" "RESTARTS" "API_LISTEN" "HEALTHZ"
    printf '%-24s %-10s %-10s %-8s %-18s %-8s\n' "------------------------" "----------" "----------" "--------" "------------------" "--------"
    local u st mem_b mem_h rst cfg listen hz
    for u in "${units[@]}"; do
      st="$(systemctl is-active "$u" 2>/dev/null || true)"
      mem_b="$(systemctl show "$u" -p MemoryCurrent --value 2>/dev/null || echo 0)"
      if [[ "$mem_b" =~ ^[0-9]+$ && "$mem_b" -gt 0 ]]; then
        mem_h="$((mem_b / 1048576))MiB"
      else
        mem_h="-"
      fi
      rst="$(systemctl show "$u" -p NRestarts --value 2>/dev/null || echo 0)"
      cfg="${CFG_DIR}/config.yaml"
      [[ "$u" != "xboard-core" ]] && cfg="${CFG_DIR}/${u#xboard-core-}.yaml"
      listen="$(awk '/^[[:space:]]*listen:[[:space:]]*/ {gsub(/["'\''[:space:]]/, "", $2); print $2; exit}' "$cfg" 2>/dev/null || echo '-')"
      hz="fail"
      if [[ "$listen" != "-" ]] && command -v curl >/dev/null 2>&1 && curl -fsS --max-time 2 "http://${listen}/healthz" >/dev/null 2>&1; then
        hz="ok"
      fi
      printf '%-24s %-10s %-10s %-8s %-18s %-8s\n' "$u" "$st" "$mem_h" "$rst" "$listen" "$hz"
    done
    echo
  fi

  if [[ ${#ddirs[@]} -gt 0 ]] && command -v docker >/dev/null 2>&1; then
    info "Docker Compose 实例："
    local d
    for d in "${ddirs[@]}"; do
      printf '  %s: ' "$d"
      (cd "$d" && docker compose ps --format '{{.Name}} ({{.Status}})' 2>/dev/null | tr '\n' ' ') || true
      echo
    done
    echo
  fi

  if [[ -x "$BIN_DST" ]]; then
    "$BIN_DST" -doctor -all -dir "$CFG_DIR" || true
  fi
}

do_upgrade() {
  local -a units=() ddirs=()
  if [[ "$INSTANCE_EXPLICIT" -eq 1 ]]; then
    resolve_instance_paths "$INSTANCE_NAME"
    [[ -f "$SVC_DST" ]] && units=("$SVC_NAME")
    [[ -f "${DOCKER_DIR}/docker-compose.yml" ]] && ddirs=("$DOCKER_DIR")
  else
    mapfile -t units < <(list_systemd_services)
    mapfile -t ddirs < <(list_docker_dirs)
  fi

  if [[ ${#units[@]} -eq 0 && ${#ddirs[@]} -gt 0 ]]; then
    command -v docker >/dev/null || die "未找到 docker"
    local d
    for d in "${ddirs[@]}"; do
      info "升级 Docker 实例 (${d})..."
      (cd "$d" && docker compose pull && docker compose up -d)
      ok "Docker 实例升级完成: ${d}"
    done
    return 0
  fi

  stage_binary
  info "执行新版本升级前 -smoke 多协议自检..."
  "$STAGED_BIN" -smoke >/dev/null || die "新版本 -smoke 预检未通过，已中止升级（现网不受影响）"
  ok "新版本 -smoke 预检通过 ($("$STAGED_BIN" -version 2>/dev/null || echo unknown))"

  [[ -x "$BIN_DST" ]] && { info "备份现有二进制 -> ${BIN_BAK}"; cp -a "$BIN_DST" "$BIN_BAK"; }
  install -m 0755 "$STAGED_BIN" "${BIN_DST}.new"
  mv -f "${BIN_DST}.new" "$BIN_DST"

  if [[ ${#units[@]} -eq 0 ]]; then
    resolve_instance_paths "default"
    write_systemd_unit
    units=("xboard-core")
  fi
  systemctl daemon-reload

  local u failed=0
  for u in "${units[@]}"; do
    info "重启服务 ${u}..."
    systemctl restart "$u"
  done
  sleep 2
  for u in "${units[@]}"; do
    if systemctl is-active --quiet "$u"; then
      ok "服务 ${u} 升级并启动正常"
    else
      warn "服务 ${u} 启动失败，请检查：journalctl -u ${u} -n 40"
      failed=1
    fi
  done
  if [[ "$failed" -ne 0 && -x "$BIN_BAK" ]]; then
    warn "检测到升级后异常，正在自动回滚至 ${BIN_BAK}..."
    cp -a "$BIN_BAK" "$BIN_DST"
    for u in "${units[@]}"; do
      systemctl restart "$u" || true
    done
    die "升级验证失败，已自动回滚到上一版本"
  fi
  if [[ ${#ddirs[@]} -gt 0 ]] && command -v docker >/dev/null 2>&1; then
    local d
    for d in "${ddirs[@]}"; do
      info "同步升级 Docker 实例 (${d})..."
      (cd "$d" && docker compose pull && docker compose up -d)
    done
  fi
  [[ "$failed" -eq 0 ]] || die "部分实例升级后未能保持运行，可使用 --rollback 回滚"
  ok "全部实例升级完成（回滚命令：curl -fsSL https://raw.githubusercontent.com/${REPO}/main/scripts/install.sh | sudo bash -s -- --rollback）"
}

write_yaml_config() {
  local quoted_host quoted_key node_type_line=""
  quoted_host="$(yaml_single_quote "$API_HOST")"
  quoted_key="$(yaml_single_quote "$API_KEY")"
  if [[ -n "$NODE_TYPE" ]]; then
    node_type_line="  node_type: $(yaml_single_quote "$NODE_TYPE")"$'\n'
  fi

  if [[ "$NODE_ID" == *","* ]]; then
    local clean_ids
    clean_ids="$(printf '%s' "$NODE_ID" | tr -d ' ')"
    cat > "$CFG_PATH" <<YAML
log:
  level: ${LOG_LEVEL}

machine:
  enabled: true
  api_host: ${quoted_host}
  machine_id: ${MACHINE_ID:-1}
  node_ids: [${clean_ids}]
  token: ${quoted_key}

api:
  listen: ${API_LISTEN}
  metrics: true

kernel:
  xray: true
  singbox: ${SINGBOX_ENABLED}
  singbox_dir: ${SINGBOX_DIR}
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
  local_file: ${AUDIT_LOG}
  local_max_mb: 16

cert:
  dir: ${CERT_DIR}

upgrade:
  enabled: ${AUTO_UPGRADE}
  trigger_file: ${UPGRADE_TRIGGER}
YAML
  else
    cat > "$CFG_PATH" <<YAML
log:
  level: ${LOG_LEVEL}

node:
  api_host: ${quoted_host}
  node_id: ${NODE_ID}
${node_type_line}  api_key: ${quoted_key}
  timeout: 15
  retry: 3
  pull_every: 60

api:
  listen: ${API_LISTEN}
  metrics: true

kernel:
  xray: true
  singbox: ${SINGBOX_ENABLED}
  singbox_dir: ${SINGBOX_DIR}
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
  local_file: ${AUDIT_LOG}
  local_max_mb: 16

cert:
  dir: ${CERT_DIR}

upgrade:
  enabled: ${AUTO_UPGRADE}
  trigger_file: ${UPGRADE_TRIGGER}
YAML
  fi
  # root 持有配置，xboard-core 仅组可读（0640），防止被攻破进程自改配置
  chown root:xboard-core "$CFG_PATH"
  chmod 0640 "$CFG_PATH"
}

install_systemd() {
  if ! id -u xboard-core >/dev/null 2>&1; then
    useradd --system --no-create-home --shell /usr/sbin/nologin xboard-core
  fi
  install -d -m 0750 -o root -g xboard-core "$CFG_DIR"
  install -d -m 0750 -o xboard-core -g xboard-core "$LOG_DIR"
  install -d -m 0750 -o xboard-core -g xboard-core "$STATE_DIR" "$CERT_DIR" "$SINGBOX_DIR"

  stage_binary
  if [[ -x "$BIN_DST" ]]; then
    info "备份现有二进制 -> ${BIN_BAK}"
    cp -a "$BIN_DST" "$BIN_BAK"
  fi
  install -m 0755 "$STAGED_BIN" "${BIN_DST}.new"
  mv -f "${BIN_DST}.new" "$BIN_DST"

  write_yaml_config
  write_systemd_unit
  if [[ "$AUTO_UPGRADE" == "true" ]]; then
    install_updater_units
  fi
  systemctl daemon-reload
  systemctl enable "$SVC_NAME"
  systemctl restart "$SVC_NAME"

  sleep 2
  if systemctl is-active --quiet "$SVC_NAME"; then
    ok "${SVC_NAME} (systemd) 启动成功！"
    if command -v curl >/dev/null && curl -fsS --max-time 3 "http://${API_LISTEN}/healthz" >/dev/null 2>&1; then
      ok "健康检查 http://${API_LISTEN}/healthz 正常"
    fi
    journalctl -u "$SVC_NAME" -n 8 --no-pager 2>/dev/null | grep -E 'xboard-core:|Xray|WARN|ERROR' || true
    cat <<EOF

常用运维命令（实例：${SVC_NAME}）：
  全机总览体检：sudo bash <(curl -fsSL https://raw.githubusercontent.com/${REPO}/main/scripts/install.sh) --status
  直接体检：    sudo xboard-core -doctor -all
  生成 PQC 密钥：sudo xboard-core -keygen-pqc
  实时日志：    sudo journalctl -u ${SVC_NAME} -f
  修改配置：    sudo nano ${CFG_PATH}
  不断流热切：  sudo systemctl reload ${SVC_NAME}
  同机加节点：  再次运行本安装脚本（选择“新增独立节点实例”）即可部署第二个不同端口节点
  一键回滚：    curl -fsSL https://raw.githubusercontent.com/${REPO}/main/scripts/install.sh | sudo bash -s -- --rollback
EOF
  else
    warn "服务 ${SVC_NAME} 未能保持运行，最近日志如下："
    journalctl -u "$SVC_NAME" -n 25 --no-pager || true
    exit 1
  fi
}

install_docker() {
  if ! command -v docker >/dev/null 2>&1; then
    die "未检测到 docker，请先安装 Docker（curl -fsSL https://get.docker.com | sh）或选择 systemd 原生部署"
  fi
  docker compose version >/dev/null 2>&1 || die "未检测到 docker compose 插件（docker compose version 失败）"

  mkdir -p "${DOCKER_DIR}/logs" "${DOCKER_DIR}/certs"
  cat > "${DOCKER_DIR}/docker-compose.yml" <<YAML
services:
  ${CONTAINER_NAME}:
    image: ${IMAGE}
    container_name: ${CONTAINER_NAME}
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
      - ./certs:/var/lib/xboard-core/certs
    healthcheck:
      test: ["CMD", "wget", "-qO-", "http://${API_LISTEN}/healthz"]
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
      if [[ -n "$NODE_TYPE" ]]; then
        printf "XBOARD_NODE_TYPE=%s\n" "$NODE_TYPE"
      fi
    fi
    printf "XBOARD_API_LISTEN=%s\n" "$API_LISTEN"
    printf "XBOARD_KERNEL_SINGBOX=%s\n" "$SINGBOX_ENABLED"
    printf "XBOARD_REALITY_ALLOW_LEGACY_X25519=%s\n" "$LEGACY_X25519"
    printf "XBOARD_AUDIT_ENABLED=%s\n" "$AUDIT_ENABLED"
    printf "XBOARD_AUDIT_REPORT_TO_PANEL=true\n"
    printf "XBOARD_AUDIT_LOCAL_FILE=/var/log/xboard-core/audit.jsonl\n"
    printf "XBOARD_CERT_DIR=/var/lib/xboard-core/certs\n"
    printf "XBOARD_LOG_LEVEL=%s\n" "$LOG_LEVEL"
  } > "$env_file"
  chmod 0600 "$env_file"

  info "拉取镜像并启动容器 (${DOCKER_DIR})..."
  (cd "$DOCKER_DIR" && docker compose pull && docker compose up -d)
  sleep 2
  ok "${CONTAINER_NAME} (Docker Compose) 已启动！"
  cat <<EOF

常用运维命令（目录：${DOCKER_DIR}）：
  查看日志：  cd ${DOCKER_DIR} && docker compose logs -f --tail=50
  更新镜像：  cd ${DOCKER_DIR} && docker compose pull && docker compose up -d
  修改配置：  nano ${DOCKER_DIR}/.env && cd ${DOCKER_DIR} && docker compose up -d
  查看指标：  curl -s http://${API_LISTEN}/metrics | grep xboard_core_
  同机加节点：再次运行本安装脚本（选择“新增独立节点实例”）即可部署第二个不同端口节点
EOF
}

case "$ACTION" in
  status) do_status; exit 0 ;;
  rollback) do_rollback; exit 0 ;;
  uninstall) do_uninstall; exit 0 ;;
  upgrade) do_upgrade; exit 0 ;;
  enable-auto-upgrade) toggle_auto_upgrade "true"; exit 0 ;;
  disable-auto-upgrade) toggle_auto_upgrade "false"; exit 0 ;;
  install-singbox) install_singbox_binary; exit 0 ;;
esac

info "xboard-core 引导式安装向导（Xray-core v26.11.9 · 适配官方原版 Xboard）"

if [[ -z "$MODE" ]]; then
  if [[ "$NON_INTERACTIVE" -eq 1 ]] || ! has_tty; then
    MODE="systemd"
  else
    printf '\n请选择部署方式:\n' >/dev/tty
    printf '  1) systemd 原生服务（推荐：内存 ~15 MiB，支持同机多实例、SIGHUP 不断流热切与 10 秒回滚）\n' >/dev/tty
    printf '  2) Docker Compose 容器部署（零配置文件 .env 驱动，host 网络模式）\n' >/dev/tty
    choice="$(prompt "请输入选项 (1/2)" "1")"
    [[ "$choice" == "2" ]] && MODE="docker" || MODE="systemd"
  fi
fi

[[ "$MODE" == "systemd" || "$MODE" == "docker" ]] || die "--mode 仅支持 systemd 或 docker"

# 检测是否已有实例，支持同机部署多个不同端口的独立节点
WANT_NEW_INSTANCE=0
DEFAULT_HOST=""
DEFAULT_KEY=""
if [[ "$INSTANCE_EXPLICIT" -eq 0 ]]; then
  has_existing=0
  if [[ "$MODE" == "systemd" && ( -f "${CFG_DIR}/config.yaml" || -f "/etc/systemd/system/xboard-core.service" ) ]]; then
    has_existing=1
  elif [[ "$MODE" == "docker" && -f "/opt/xboard-core/docker-compose.yml" ]]; then
    has_existing=1
  fi
  if [[ "$has_existing" -eq 1 && "$NON_INTERACTIVE" -eq 0 ]] && has_tty; then
    extract_default_panel_creds
    printf '\n%s检测到本机已安装 xboard-core：%s\n' "$C_YELLOW" "$C_RESET" >/dev/tty
    if [[ "$MODE" == "systemd" ]]; then
      list_systemd_services | sed 's/^/    - /' >/dev/tty || true
    else
      list_docker_dirs | sed 's/^/    - /' >/dev/tty || true
    fi
    printf '  1) 新增一个独立节点实例（同机不同端口并跑，保留现有实例不动）\n' >/dev/tty
    printf '  2) 覆盖重装默认实例 xboard-core\n' >/dev/tty
    inst_choice="$(prompt "请选择 (1/2)" "1")"
    if [[ "$inst_choice" == "1" ]]; then
      WANT_NEW_INSTANCE=1
    else
      INSTANCE_NAME="default"
    fi
  else
    INSTANCE_NAME="default"
  fi
fi

[[ -n "$NODE_TYPE" ]] && NODE_TYPE="$(normalize_node_type "$NODE_TYPE")"

if [[ -z "$API_HOST" ]]; then
  API_HOST="$(prompt "1) Xboard 面板地址（如 https://ui.example.com）" "$DEFAULT_HOST")"
fi
API_HOST="${API_HOST%/}"
[[ "$API_HOST" =~ ^https?://[^[:space:]]+$ ]] || die "面板地址格式无效（需以 http:// 或 https:// 开头）"

if [[ -z "$API_KEY" ]]; then
  if [[ -n "$DEFAULT_KEY" && "$NON_INTERACTIVE" -eq 0 ]] && has_tty; then
    entered_key="$(prompt "2) Xboard 节点通讯密钥（server_token，直接回车复用现有实例密钥）" "")"
    API_KEY="${entered_key:-$DEFAULT_KEY}"
  else
    API_KEY="$(prompt "2) Xboard 节点通讯密钥（server_token）" "")"
  fi
fi
[[ -n "$API_KEY" ]] || die "通讯密钥不能为空"

[[ -n "$NODE_ID" ]] || NODE_ID="$(prompt "3) 节点 ID（单个如 8；多节点机器模式填逗号分隔如 8,9）" "")"
[[ "$(printf '%s' "$NODE_ID" | tr -d ' ')" =~ ^[0-9]+(,[0-9]+)*$ ]] || die "节点 ID 格式无效（需为正整数或逗号分隔整数）"

if [[ "$NODE_ID" == *","* ]]; then
  [[ -n "$MACHINE_ID" ]] || MACHINE_ID="$(prompt "   检测到多节点，请输入 Machine ID" "1")"
  [[ "$MACHINE_ID" =~ ^[0-9]+$ ]] || die "Machine ID 必须为正整数"
fi

if [[ "$WANT_NEW_INSTANCE" -eq 1 && -z "$INSTANCE_NAME" ]]; then
  first_id="${NODE_ID%%,*}"
  first_id="$(printf '%s' "$first_id" | tr -d ' ')"
  suggested="node-${first_id}"
  if [[ -f "/etc/systemd/system/xboard-core-${suggested}.service" || -f "/opt/xboard-core-${suggested}/docker-compose.yml" ]]; then
    suggested="node-${first_id}-2"
  fi
  INSTANCE_NAME="$(prompt "   新实例名称（将创建服务 xboard-core-<名称> 与独立配置）" "$suggested")"
fi
resolve_instance_paths "${INSTANCE_NAME:-default}"
pick_free_api_listen

# 关键：在写入配置前实时向面板拉取一次节点配置，供用户确认协议与端口一致
probe_and_confirm

if [[ -z "$SINGBOX_ENABLED" ]]; then
  if [[ "$PROBED_NEEDS_SINGBOX" == "true" ]]; then
    SINGBOX_ENABLED="true"
  else
    SINGBOX_ENABLED="false"
  fi
else
  SINGBOX_ENABLED="$(normalize_bool "$SINGBOX_ENABLED")"
fi

if [[ "$SINGBOX_ENABLED" == "true" && "$MODE" == "systemd" ]] && ! command -v sing-box >/dev/null 2>&1; then
  warn "当前协议 (${PROBED_PROTOCOL:-hysteria/tuic/anytls}) 需要外部 sing-box 子进程，系统暂未检测到 sing-box。"
  dl_sb="$(prompt_yn "   是否现在自动下载安装最新稳定版官方 SagerNet/sing-box 到 /usr/local/bin/sing-box？" "y")"
  if [[ "$dl_sb" == "true" ]]; then
    install_singbox_binary
  else
    warn "已跳过安装 sing-box，请稍后执行 --install-singbox 或手动安装后重启 ${SVC_NAME}。"
  fi
fi

if [[ -z "$LEGACY_X25519" ]]; then
  if [[ "$PROBED_OK" -eq 1 && "$PROBED_SECURITY" != "reality" ]]; then
    LEGACY_X25519="false"
  else
    LEGACY_X25519="$(prompt_yn "4) 是否临时开启 REALITY 旧订阅过渡兼容（reality_allow_legacy_x25519）？" "n")"
  fi
else
  LEGACY_X25519="$(normalize_bool "$LEGACY_X25519")"
fi

if [[ -z "$AUDIT_ENABLED" ]]; then
  AUDIT_ENABLED="$(prompt_yn "5) 是否开启分用户访问域名审计并上报到面板 AccessAudit 插件？" "y")"
else
  AUDIT_ENABLED="$(normalize_bool "$AUDIT_ENABLED")"
fi

if [[ -z "$AUTO_UPGRADE" ]]; then
  if [[ "$MODE" == "systemd" ]]; then
    AUTO_UPGRADE="$(prompt_yn "6) 是否开启面板 AccessAudit 看板一键无感升级守卫（特权分离 + SHA256 + -smoke 预检 + 失败自动回滚）？" "y")"
  else
    AUTO_UPGRADE="false"
  fi
else
  AUTO_UPGRADE="$(normalize_bool "$AUTO_UPGRADE")"
fi

case "$LOG_LEVEL" in
  debug|info|warning|error) ;;
  *) die "--log-level 仅支持 debug / info / warning / error" ;;
esac

echo
info "配置摘要：instance=${INSTANCE_NAME} mode=${MODE} api_host=${API_HOST} node_id=${NODE_ID}${NODE_TYPE:+ node_type=${NODE_TYPE}} api_listen=${API_LISTEN} singbox=${SINGBOX_ENABLED} auto_upgrade=${AUTO_UPGRADE} legacy_x25519=${LEGACY_X25519} audit=${AUDIT_ENABLED}"

if [[ "$MODE" == "docker" ]]; then
  install_docker
else
  install_systemd
fi
