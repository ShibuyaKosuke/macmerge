#!/bin/bash
# 署名と公証を済ませ、確かめた dist/MacMerge-mac-arm64.dmg を作る。
# GitHub の「リリース」と、手元の make dmg の両方で使う。失敗したら、この名前の .dmg は残さない。
#
# 必要な環境変数:
#   SIGN_IDENTITY（「Developer ID Application: …」）
#   NOTARY_KEY（.p8 ファイルの場所）、NOTARY_KEY_ID、NOTARY_ISSUER（App Store Connect の API キー）
set -euo pipefail
cd "$(dirname "$0")/.."
for name in SIGN_IDENTITY NOTARY_KEY NOTARY_KEY_ID NOTARY_ISSUER; do
    [ -n "${!name:-}" ] || { echo "環境変数 $name がありません（README の「配布用の dmg」）" >&2; exit 1; }
done
[ -f "$NOTARY_KEY" ] || { echo "NOTARY_KEY のファイルがありません" >&2; exit 1; }

DMG=dist/MacMerge-mac-arm64.dmg
rm -f "$DMG"
trap '[ $? = 0 ] || rm -f "$DMG"' EXIT
packaging/build_app.sh dist
packaging/notarize.sh dist/MacMerge.app
packaging/make_dmg.sh dist
packaging/notarize.sh "$DMG"
packaging/check_mac_app.sh "$DMG"
echo "配布できます: $DMG"
