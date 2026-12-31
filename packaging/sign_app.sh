#!/bin/bash
# 配布用の MacMerge.app に署名する（packaging/build_app.sh から呼ぶ）。
#
# 使い方: packaging/sign_app.sh <アプリ>
# 環境変数 SIGN_IDENTITY: 「Developer ID Application: …」。なければ ad-hoc で署名する（公証は受けられない）。
set -euo pipefail
APP="$1"
IDENTITY="${SIGN_IDENTITY:--}"

if [ "$IDENTITY" = "-" ]; then
    echo "== 署名（ad-hoc）"
    codesign --force --sign - "$APP"
else
    echo "== 署名（${IDENTITY}）"
    # 公証には、Hardened Runtime と時刻の印が要る。中のプログラムは 1 つだけなので、アプリごと署名すればよい
    codesign --force --options runtime --timestamp --sign "$IDENTITY" "$APP"
fi
codesign --verify --deep --strict "$APP"
