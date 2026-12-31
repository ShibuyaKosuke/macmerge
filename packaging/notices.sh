#!/bin/bash
# 配布用のアプリに入れる、使っているソフトウェアとライセンスの一覧を書き出す（packaging/build_app.sh から呼ぶ）。
# 実際にアプリに入るパッケージを go に聞くので、依存を変えても直さなくてよい。
set -euo pipefail
cd "$(dirname "$0")/.."
export GOOS=darwin GOARCH=arm64 CGO_ENABLED=1

show() { # 名前と版、フォルダ
    local files
    files=$(find "$2" -type f -not -path '*/testdata/*' \( -iname 'licen[cs]e*' -o -iname 'copying*' -o -iname 'notice*' \) | LC_ALL=C sort)
    [ -n "$files" ] || { echo "ライセンスが見つかりません: $1" >&2; exit 1; }
    printf '\n\n======== %s ========\n' "$1"
    while IFS= read -r f; do printf '\n-- %s --\n\n' "${f#"$2"/}"; cat "$f"; done <<< "$files"
}

echo "MacMerge に含まれるソフトウェアとライセンス"
printf '\n\n======== %s ========\n\n' "Go $(go env GOVERSION)"
cat "$(go env GOROOT)/LICENSE"
MODULES=$(go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}	{{.Dir}}{{end}}{{end}}' . | sort -u)
while IFS=$'\t' read -r name dir; do
    if [ -n "$name" ]; then show "$name" "$dir"; fi
done <<< "$MODULES"
