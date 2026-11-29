#!/usr/bin/env bash
# xboard-core 生产安装 / 升级 / 10 秒一键回滚脚本（Linux amd64 / arm64）
#
# 用法：
#   sudo bash scripts/install.sh [binary_path]   # 从本地编译产物安装或升级（自动备份旧版本）
#   sudo bash scripts/install.sh --rollback      # 10 秒内回滚到上一个备份版本
set -euo pipefail

BIN_DST="/usr/local/bin/xboard-core"
BIN_BAK="/usr/local/bin/xboard-core.bak"
CFG_DIR="/etc/xboard-core"
LOG_DIR="/var/log/xboard-core"
SVC_DST="/etc/systemd/system/xboard-core.service"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

[[ "$(id -u)" -eq 0 ]] || { echo "请使用 root 运行本脚本" >&2; exit 1; }

if [[ "${1:-}" == "--rollback" ]]; then
  [[ -x "$BIN_BAK" ]] || { echo "未找到备份二进制 $BIN_BAK，无法回滚" >&2; exit 1; }
  echo "== 回滚 xboard-core 到上一版本..."
  systemctl stop xboard-core || true
  cp -a "$BIN_BAK" "$BIN_DST"
  systemctl start xboard-core
  systemctl --no-pager status xboard-core
  echo "== 回滚完成"
  exit 0
fi

SRC_BIN="${1:-${ROOT}/bin/xboard-core}"
[[ -x "$SRC_BIN" ]] || { echo "找不到可执行文件 ${SRC_BIN}（先运行 make vendor && make build 或指定二进制路径）" >&2; exit 1; }

if ! id -u xboard-core >/dev/null 2>&1; then
  useradd --system --no-create-home --shell /usr/sbin/nologin xboard-core
fi

install -d -m 0750 -o xboard-core -g xboard-core "$CFG_DIR" "$LOG_DIR"

if [[ -x "$BIN_DST" ]]; then
  echo "== 备份现有二进制 -> $BIN_BAK"
  cp -a "$BIN_DST" "$BIN_BAK"
fi

echo "== 安装二进制 -> $BIN_DST"
install -m 0755 "$SRC_BIN" "${BIN_DST}.new"
mv -f "${BIN_DST}.new" "$BIN_DST"

if [[ ! -f "${CFG_DIR}/config.yaml" ]]; then
  install -m 0640 -o xboard-core -g xboard-core "${ROOT}/config.example.yaml" "${CFG_DIR}/config.yaml"
  echo "== 已生成初始配置 ${CFG_DIR}/config.yaml，请先编辑填入面板 ApiHost / NodeID / ApiKey"
fi

install -m 0644 "${ROOT}/deploy/xboard-core.service" "$SVC_DST"
systemctl daemon-reload
systemctl enable xboard-core

if grep -q '<server_token>' "${CFG_DIR}/config.yaml" 2>/dev/null; then
  echo "== 配置仍含占位符 <server_token>，暂不启动；编辑完成后运行: systemctl restart xboard-core"
else
  systemctl restart xboard-core
  sleep 1
  systemctl --no-pager status xboard-core
fi
echo "== 完成（如需回滚：sudo bash scripts/install.sh --rollback）"
