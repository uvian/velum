#!/usr/bin/env bash
# 升级 vendored Xray-core 与同步对应版本的 xtls/reality，运行全量验证与安全评估门禁。
# 用法：bash scripts/bump-xray.sh v26.12.1 [REPORT_MD]
set -euo pipefail

NEW_VER="${1:-}"
REPORT_MD="${2:-}"
if [[ -z "$NEW_VER" || ! "$NEW_VER" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "用法: bash scripts/bump-xray.sh <vX.Y.Z> [REPORT_MD]  (例如 v26.12.1)" >&2
  exit 1
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

OLD_VER="$(awk -F':=|\\?=' '/^XRAY_VERSION/ {gsub(/[ \t]/,"",$2); print $2; exit}' Makefile)"
echo "== 1. 更新 Makefile XRAY_VERSION: ${OLD_VER} -> ${NEW_VER}"
python3 - "$NEW_VER" <<'PY'
import re, sys
v = sys.argv[1]
with open("Makefile", "r", encoding="utf-8") as f:
    s = f.read()
s2, n = re.subn(r"^(XRAY_VERSION\s*\?=\s*).*$", r"\g<1>" + v, s, count=1, flags=re.M)
assert n == 1, "XRAY_VERSION not found in Makefile"
with open("Makefile", "w", encoding="utf-8") as f:
    f.write(s2)
PY

echo "== 2. 重新拉取 Xray-core ${NEW_VER} 与配套 REALITY 并严格应用补丁"
rm -rf third_party/xray/go.mod third_party/reality/go.mod
find third_party/xray -mindepth 1 -maxdepth 1 ! -name patches -exec rm -rf {} +
find third_party/reality -mindepth 1 -maxdepth 1 ! -name patches -exec rm -rf {} +
make vendor

REALITY_VER="$(awk '$1 == "github.com/xtls/reality" {print $2; exit}' third_party/xray/go.mod)"
if [[ -n "$REALITY_VER" ]]; then
  echo "== 3. 同步 go.mod 中 github.com/xtls/reality -> ${REALITY_VER}（不破坏 replace 指令）"
  go mod edit -require="github.com/xtls/reality@${REALITY_VER}"
fi

echo "== 4. 更新 go.sum 并运行全量验证（verify.sh）"
go mod tidy
bash scripts/verify.sh

echo "== 5. 运行内核升级安全性与兼容性评估门禁"
bash scripts/audit-xray-upgrade.sh "$OLD_VER" "$NEW_VER" "$REPORT_MD"

echo "== 完成：Xray-core 已通过验证与安全评估（${OLD_VER} -> ${NEW_VER}，REALITY=${REALITY_VER:-unchanged}）"
