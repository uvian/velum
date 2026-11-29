#!/usr/bin/env bash
# 一键升级 Xray-core 基线版本（同时自动同步配套 xtls/reality 版本、重放补丁并跑全套验证）。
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
sed -i -E "s|^XRAY_VERSION \?= .*|XRAY_VERSION ?= ${NEW_VER}|" Makefile

echo "== 2. 清理旧 vendored 树并拉取新上游"
rm -rf third_party/xray/core third_party/xray/app third_party/xray/go.mod \
       third_party/reality/tls.go third_party/reality/go.mod
find third_party/xray -mindepth 1 -maxdepth 1 ! -name patches ! -name README.md -exec rm -rf {} +
find third_party/reality -mindepth 1 -maxdepth 1 ! -name patches -exec rm -rf {} +

make vendor XRAY_VERSION="$NEW_VER"

echo "== 3. 同步 go.mod 中的 xtls/reality 版本与依赖"
REALITY_VER=$(awk '/github\.com\/xtls\/reality / {print $2; exit}' third_party/xray/go.mod)
if [[ -n "$REALITY_VER" ]]; then
  sed -i -E "s|(github\.com/xtls/reality )[^ ]+|\1${REALITY_VER}|" go.mod
  echo "  synced github.com/xtls/reality -> ${REALITY_VER}"
fi
go mod tidy

echo "== 4. 运行全套验证（fmt + vet + race test + build + smoke + patch 幂等）"
bash scripts/verify.sh

echo "== 完成：已升级到 Xray-core ${NEW_VER}"
