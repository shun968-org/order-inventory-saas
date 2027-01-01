#!/usr/bin/env bash
set -euo pipefail

# frontend/src の feature の分け方の決まりを検査する。
#
# 決まり(CLAUDE.md の「アーキテクチャ」):
# - feature 同士は互いを import しない(features/<a> から features/<b> を import しない)。
# - api/(共通の API クライアント)は features/ と components/ を import しない。
# - components/(複数の画面で使う部品)は features/ を import しない。
# - test/(MSW のテスト用のサーバー)は features/ と components/ を import しない。
#
# 使い方: scripts/check-web-layering.sh

root="$(cd "$(dirname "$0")/.." && pwd)"
dir="$root/frontend/src"

# まだ frontend/src が無い段階では検査する対象がない。
if [[ ! -d "$dir" ]]; then
  echo "OK: frontend/src がまだ無いため検査を飛ばす"
  exit 0
fi

violations=0
report() {
  echo "NG: $1" >&2
  violations=$((violations + 1))
}

# 相対パスを src からのパスに直す(拡張子と末尾の /index を除く)。
resolve() {
  local from_dir="$1" spec="$2"
  python3 - "$from_dir" "$spec" <<'PY'
import os, sys
from_dir, spec = sys.argv[1], sys.argv[2]
path = os.path.normpath(os.path.join(from_dir, spec))
for ext in ('.ts', '.tsx'):
    if path.endswith(ext):
        path = path[: -len(ext)]
        break
for suffix in ('/index',):
    if path.endswith(suffix):
        path = path[: -len(suffix)]
print(path)
PY
}

while IFS= read -r f; do
  rel="${f#"$dir"/}"
  file_dir="$(dirname "$rel")"
  # 相対 import の行だけを「行番号 指定」で取り出す。
  while IFS= read -r hit; do
    [[ -z "$hit" ]] && continue
    lineno="${hit%%:*}"
    spec="$(printf '%s' "$hit" | sed -E "s/.*from ['\"]//; s/['\"].*//")"
    target="$(resolve "$file_dir" "$spec")"
    where="$rel:$lineno"

    case "$rel" in
      features/*/*)
        from_feature="${rel#features/}"
        from_feature="${from_feature%%/*}"
        if [[ "$target" == features/* ]]; then
          to_feature="${target#features/}"
          to_feature="${to_feature%%/*}"
          if [[ "$to_feature" != "$from_feature" ]]; then
            report "$where: features/$from_feature から features/$to_feature を import している(feature 同士は互いを import しない)"
          fi
        fi
        ;;
      api/*)
        if [[ "$target" == features/* || "$target" == components/* ]]; then
          report "$where: api/ から $target を import している(api/ は共通の通信部分だけを持つ)"
        fi
        ;;
      components/*)
        if [[ "$target" == features/* ]]; then
          report "$where: components/ から $target を import している(components/ は複数の画面で使う部品だけを置く)"
        fi
        ;;
      test/*)
        if [[ "$target" == features/* || "$target" == components/* ]]; then
          report "$where: test/ から $target を import している(test/ はテストの土台だけを持つ)"
        fi
        ;;
    esac
  done < <(grep -nE "from ['\"]\.\.?/" "$f" || true)
done < <(find "$dir" \( -name '*.ts' -o -name '*.tsx' \) | sort)

if [[ "$violations" -gt 0 ]]; then
  echo "" >&2
  echo "feature の分け方は CLAUDE.md の「アーキテクチャ」を参照する。" >&2
  exit 1
fi
echo "OK: Web の feature の分け方に違反はない"
