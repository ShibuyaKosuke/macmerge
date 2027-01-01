#!/bin/bash
# 紹介ページ（site/）の画像を作り直す。画面を変えたときに、手元の Mac で実行して、できた画像をコミットする。
# 架空のファイルをアプリの画面で比べ、そのまま画像にする（internal/ui/siteimages_test.go）。
# 必要なもの: Go、cwebp（brew install webp）、Google Chrome
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
SITE_IMAGES="$work" go test -tags siteimages -count=1 -run '^TestSiteImages$' ./internal/ui
for name in main find folder; do
  cwebp -quiet -q 85 -m 6 "$work/$name.png" -o "site/images/$name.webp"
done
"${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}" --headless --user-data-dir="$work/chrome" \
  --allow-file-access-from-files --hide-scrollbars --window-size=1200,630 --virtual-time-budget=10000 \
  --screenshot="$PWD/site/images/og.png" "file://$PWD/site/og.html" 2>/dev/null
ls -l site/images
