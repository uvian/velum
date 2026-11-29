#!/usr/bin/env bash
# 升级 vendored Xray-core 与同步对应版本的 xtls/reality，并跑全量验证。
# 用法：bash scripts/bump-xray.sh v26.12.1
set -euo pipefail

NEW_VER="${1:-}"
if [[ -z "$NEW_VER" || ! "$NEW_VER" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "用法: bash scripts/bump-xray.sh <vX.Y.Z>  (例如 v26.12.1)" >&2
  exit 1
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

echo "== 1. 更新 Makefile XRAY_VERSION -> ${NEW_VER}"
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

echo "== 2. 重新拉取 Xray-core ${NEW_VER} 与配套 REALITY 并打补丁"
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

echo "== 完成：Xray-core 已平滑升级到 ${NEW_VER}（REALITY=${REALITY_VER:-unchanged}）"
