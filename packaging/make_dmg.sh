#!/bin/bash
# 配布用の MacMerge.app（packaging/build_app.sh で作ったもの）を .dmg にまとめる。
# 開くと、アプリと「アプリケーション」フォルダへのリンクが並び、ドラッグして入れられる。
#
# 使い方: packaging/make_dmg.sh [アプリのあるフォルダ（既定: dist）]
# 環境変数 SIGN_IDENTITY がなければ、配らないと分かるように、名前に -unsigned を付ける。
set -euo pipefail
cd "$(dirname "$0")/.."
OUT="${1:-dist}"
APP="$OUT/MacMerge.app"
[ -d "$APP" ] || { echo "$APP がありません。先に packaging/build_app.sh を実行してください" >&2; exit 1; }
codesign --verify --deep --strict "$APP"
DMG="$OUT/MacMerge-mac-arm64.dmg"
[ -n "${SIGN_IDENTITY:-}" ] || DMG="$OUT/MacMerge-mac-arm64-unsigned.dmg"

WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
chmod 755 "$WORK"  # mktemp のフォルダは本人しか開けない。dmg の一番上のフォルダになるので直す
ditto "$APP" "$WORK/MacMerge.app"
cp "$APP/Contents/Resources/THIRD_PARTY_NOTICES.txt" "$WORK/ライセンス.txt"
ln -s /Applications "$WORK/Applications"
rm -f "$DMG"
hdiutil create -volname MacMerge -srcfolder "$WORK" -fs HFS+ -format ULMO -ov "$DMG"
hdiutil verify -quiet "$DMG"
if [ -n "${SIGN_IDENTITY:-}" ]; then codesign --force --timestamp --sign "$SIGN_IDENTITY" "$DMG"; fi
du -sh "$DMG"
echo "作成しました: $DMG"
