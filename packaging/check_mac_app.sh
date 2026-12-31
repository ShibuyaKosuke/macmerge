#!/bin/bash
# .dmg から取り出したアプリを確かめる。「配布用のアプリ」と「リリース」の両方で使う。
#
# 使い方: packaging/check_mac_app.sh <.dmg>
# 環境変数 SIGN_IDENTITY があれば、公証も確かめる（ダウンロードした人の Mac で、止められずに開けるか）。
set -euo pipefail
DMG="$1"
WORK=$(mktemp -d)
cleanup() {
    hdiutil detach -quiet "$WORK/dmg" 2>/dev/null || true
    rm -rf "$WORK/app"
    rmdir "$WORK/dmg" "$WORK" 2>/dev/null || true
}
trap cleanup EXIT

# 判定が切ってある Mac の「accepted」や、署名だけで公証がないものは通さない
assess() {
    local out
    out=$(spctl --assess -vv "$@" 2>&1) || { echo "$out" >&2; return 1; }
    echo "$out"
    grep -q '^source=Notarized Developer ID$' <<< "$out"
}

mkdir "$WORK/dmg" "$WORK/app"
hdiutil attach -quiet -nobrowse -readonly -mountpoint "$WORK/dmg" "$DMG"
[ -L "$WORK/dmg/Applications" ] && [ -s "$WORK/dmg/ライセンス.txt" ] || { echo ".dmg の中身が足りません" >&2; exit 1; }
APP="$WORK/app/MacMerge.app"
ditto "$WORK/dmg/MacMerge.app" "$APP"
hdiutil detach -quiet "$WORK/dmg"

codesign --verify --deep --strict "$APP"
if [ -n "${SIGN_IDENTITY:-}" ]; then
    codesign --verify --strict "$DMG"
    assess --type open --context context:primary-signature "$DMG" || { echo ".dmg が公証済みと判定されません" >&2; exit 1; }
    assess --type execute "$APP" || { echo "アプリが公証済みと判定されません" >&2; exit 1; }
fi

echo "== 起動して、ファイルを比べられるか"
printf 'a\nb\n' > "$WORK/app/1.txt"
printf 'a\nc\n' > "$WORK/app/2.txt"
STATUS=0
"$APP/Contents/MacOS/macmerge" --json --compact "$WORK/app/1.txt" "$WORK/app/2.txt" > "$WORK/app/out.json" || STATUS=$?
[ "$STATUS" = 1 ] || { echo "比較の終了コードが 1 ではなく $STATUS です" >&2; exit 1; }
grep -q '"identical":false' "$WORK/app/out.json"
echo "確かめました: $DMG"
