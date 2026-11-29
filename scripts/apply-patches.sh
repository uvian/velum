#!/usr/bin/env bash
# 把 third_party/xray/patches/*.patch 与 third_party/reality/patches/*.patch 依次幂等应用。
#
# 用 GNU patch 而不是 git apply：vendored 目录没有 .git（它是外层仓库的普通子目录），
# 而 `patch --forward` 天然幂等——已应用的 hunk 会被跳过，不必靠 reverse 探测。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
command -v patch >/dev/null || { echo "error: 需要 GNU patch（git for Windows 自带）" >&2; exit 1; }

apply_dir() {
  local dir="$1"
  local sentinel="$2"
  [[ -e "${dir}/${sentinel}" ]] || { echo "error: ${dir} 未 vendored（缺少 ${sentinel}），先运行 make vendor" >&2; exit 1; }

  shopt -s nullglob
  local patches=("${dir}"/patches/*.patch)
  if [[ ${#patches[@]} -eq 0 ]]; then
    echo "no patches found at ${dir}"
    return 0
  fi

  for p in "${patches[@]}"; do
    local name
    name="$(basename "$p")"
    if patch -p1 -d "${dir}" --forward --dry-run <"$p" >/dev/null 2>&1; then
      if ! patch -p1 -d "${dir}" --forward --no-backup-if-mismatch <"$p" >/dev/null; then
        echo "FAILED: $name 应用失败（上游结构已变？）" >&2
        echo "  下一步：在 ${dir} 里手工合并，再用 git 生成新补丁覆盖 patches/$name" >&2
        exit 2
      fi
      echo "applied  ${name} (${dir#"${ROOT}/"})"
    elif patch -p1 -d "${dir}" --forward --dry-run --reverse <"$p" >/dev/null 2>&1; then
      echo "skipped  ${name} (already applied at ${dir#"${ROOT}/"})"
    else
      echo "error: ${name} 既不能应用也不能反应用 —— 上游结构已变，需 rebase 补丁" >&2
      exit 2
    fi
  done
  echo "done: ${#patches[@]} patch(es) at ${dir}"
}

apply_dir "${ROOT}/third_party/xray" "core"
apply_dir "${ROOT}/third_party/reality" "tls.go"
