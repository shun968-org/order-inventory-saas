#!/usr/bin/env bash
set -euo pipefail

# backend のパッケージの依存の向きを検査する。
#
# 決まり(CLAUDE.md の「アーキテクチャ」):
# - パッケージは業務ごとに切る(cmd/api、internal/... の各パッケージ)。
# - 依存は内向き。業務のパッケージ同士は互いを呼ばない(許可した組だけが例外)。
# - package main は cmd/ の下だけに置く。
#
# 使い方: scripts/check-go-layering.sh

root="$(cd "$(dirname "$0")/.." && pwd)"
dir="$root/backend"
module="example.com/order-inventory-saas"

violations=0
report() {
  echo "NG: $1" >&2
  violations=$((violations + 1))
}

# パッケージごとに、import してよい同じモジュール内のパッケージ(空白区切り)。
# 空なら、同じモジュール内のパッケージはどれも import してはいけない。
allowed_for() {
  case "$1" in
    internal/platform)  echo "" ;;
    internal/audit)     echo "internal/platform" ;;
    internal/tenant)    echo "internal/audit internal/platform" ;;
    internal/user)      echo "internal/audit internal/platform" ;;
    internal/customer)  echo "internal/audit internal/platform" ;;
    internal/product)   echo "internal/audit internal/platform" ;;
    internal/inventory) echo "internal/audit internal/platform" ;;
    internal/order)     echo "internal/audit internal/platform" ;;
    internal/shipping)  echo "internal/audit internal/platform" ;;
    internal/billing)   echo "internal/audit internal/platform" ;;
    internal/dashboard) echo "internal/platform" ;;
    internal/notify)    echo "internal/platform" ;;
    internal/auth)      echo "internal/user" ;;
    internal/bootstrap) echo "internal/audit internal/tenant internal/user" ;;
    internal/httpapi)   echo "internal/audit internal/auth internal/billing internal/customer internal/dashboard internal/inventory internal/order internal/platform internal/product internal/shipping internal/user" ;;
    cmd/api)            echo "internal/audit internal/auth internal/billing internal/bootstrap internal/customer internal/dashboard internal/httpapi internal/inventory internal/order internal/platform internal/product internal/shipping internal/tenant internal/user" ;;
    cmd/notify)         echo "internal/notify internal/platform" ;;
    *)                  echo "__unknown__" ;;
  esac
}

# import ブロックの中から、このモジュールの import を「ファイル:行 パッケージ」で出す。
# 1 行だけの import(import "example.com/...")も拾う。
internal_imports() {
  awk -v module="$module" '
    /^import \(/ { in_block = 1; next }
    in_block && /^\)/ { in_block = 0; next }
    in_block && $0 ~ "\"" module "/" {
      line = $0
      sub(/^[ \t]*/, "", line)
      sub(/[ \t]*\/\/.*$/, "", line)
      gsub(/"/, "", line)
      sub(module "/", "", line)
      print FILENAME ":" FNR " " line
    }
    !in_block && /^import .*"/ && $0 ~ "\"" module "/" {
      line = $0
      sub(/^import[ \t]+/, "", line)
      sub(/[ \t]*\/\/.*$/, "", line)
      gsub(/"/, "", line)
      sub(module "/", "", line)
      print FILENAME ":" FNR " " line
    }
  ' "$1"
}

while IFS= read -r file; do
  rel="${file#"$dir"/}"
  pkgdir="$(dirname "$rel")"

  # package main は cmd/ の下だけ。
  if grep -q '^package main$' "$file" && [[ "$pkgdir" != cmd/* ]]; then
    report "$rel: package main は cmd/ の下にだけ置く"
  fi

  # internal/ と cmd/ の下のファイルは、上の表にあるパッケージのどれかに入れる。
  if [[ "$pkgdir" == internal/* || "$pkgdir" == cmd/* ]]; then
    allowed="$(allowed_for "$pkgdir")"
    if [[ "$allowed" == "__unknown__" ]]; then
      report "$rel: 知らないパッケージ($pkgdir)。決まりの表に足すこと"
      continue
    fi
  else
    allowed="$(allowed_for "$pkgdir")"
    [[ "$allowed" == "__unknown__" ]] && continue
  fi

  while IFS= read -r entry; do
    [[ -z "$entry" ]] && continue
    where="${entry%% *}"
    where="${where#"$dir"/}"
    target="${entry##* }"
    # 同じパッケージ内のファイルは対象外(import に現れないが念のため)。
    [[ "$target" == "$pkgdir" ]] && continue
    ok=0
    for a in $allowed; do
      [[ "$a" == "$target" ]] && ok=1
    done
    if [[ "$ok" -eq 0 ]]; then
      report "$where: $pkgdir から $target を import している(許可: ${allowed:-なし})"
    fi
  done < <(internal_imports "$file")
done < <(find "$dir" -name '*.go' -not -path '*/vendor/*' | sort)

if [[ "$violations" -gt 0 ]]; then
  echo "" >&2
  echo "依存の向きは CLAUDE.md の「アーキテクチャ」を参照する。" >&2
  exit 1
fi
echo "OK: Go のパッケージの依存の向きに違反はない"
