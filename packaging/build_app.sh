#!/bin/bash
# 配布用の MacMerge.app を作って署名する（macOS、Apple シリコン）。
#
# 使い方: packaging/build_app.sh [出力先のフォルダ（既定: dist）]
# 必要なもの: Go、fyne コマンド、Xcode のコマンドラインツール
set -euo pipefail
cd "$(dirname "$0")/.."
OUT="${1:-dist}"
APP="$OUT/MacMerge.app"
VERSION=$(sed -n 's/^ *Version *= *"\(.*\)" *$/\1/p' FyneApp.toml)
[ -n "$VERSION" ] || { echo "FyneApp.toml の Version を読めません" >&2; exit 1; }
[ "$(go env GOARCH)" = arm64 ] || { echo "Apple シリコンの Mac で作ってください" >&2; exit 1; }

echo "== MacMerge.app $VERSION を $OUT に作ります"
WORK=$(mktemp -d)
# fyne は作るたびに FyneApp.toml の Build を増やすので、元に戻す
cp FyneApp.toml "$WORK/"
trap 'cp "$WORK/FyneApp.toml" FyneApp.toml; rm -rf "$WORK"' EXIT
rm -rf MacMerge.app "$APP"
mkdir -p "$OUT"
make app
mv MacMerge.app "$APP"

PLIST="$APP/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleVersion $VERSION" "$PLIST"
# fyne は 10.11 と書くが、Go 1.27 で作ったものは macOS 13 以降でしか動かない
/usr/libexec/PlistBuddy -c "Set :LSMinimumSystemVersion 13.0" "$PLIST"
packaging/notices.sh > "$APP/Contents/Resources/THIRD_PARTY_NOTICES.txt"

packaging/sign_app.sh "$APP"
echo "作成しました: $APP"
