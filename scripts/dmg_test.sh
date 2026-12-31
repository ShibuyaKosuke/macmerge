#!/bin/bash
# scripts/dmg.sh のテスト。GitHub の Mac で動かす（キーチェーンを変えるので、手元では動かさない）。
#
# アプリの作成、署名、dmg の作成は本物。証明書はその場で作る使い捨てのもの。
# Apple の証明書がないと動かない公証と Gatekeeper だけ、偽物の xcrun と spctl に置き換える。
set -euo pipefail
cd "$(dirname "$0")/.."
[ "${CI:-}" = true ] || { echo "CI でだけ動かします" >&2; exit 1; }

tmp=$(mktemp -d)
keychain=$tmp/test.keychain-db
cleanup() {
  security delete-keychain "$keychain" 2>/dev/null || true
  rm -rf "$tmp"
}
trap cleanup EXIT

export SIGN_IDENTITY='macmerge test'
export STAPLE_RETRY_WAIT=0
export FAKE_STATUS=Accepted FAKE_SOURCE='Notarized Developer ID'
version=$(sed -n 's/^ *Version *= *"\(.*\)" *$/\1/p' FyneApp.toml)
dmg=MacMerge-$version-$(go env GOARCH).dmg
pending=${dmg%.dmg}-unnotarized.dmg

# --- 使い捨ての証明書 ---
cat >"$tmp/cert.conf" <<CONF
[req]
distinguished_name = dn
x509_extensions = ext
prompt = no
[dn]
CN = $SIGN_IDENTITY
[ext]
keyUsage = critical, digitalSignature
extendedKeyUsage = critical, codeSigning
CONF
/usr/bin/openssl req -x509 -newkey rsa:2048 -nodes -days 1 -config "$tmp/cert.conf" \
  -keyout "$tmp/key.pem" -out "$tmp/cert.pem" 2>/dev/null
/usr/bin/openssl pkcs12 -export -inkey "$tmp/key.pem" -in "$tmp/cert.pem" -out "$tmp/cert.p12" -passout pass:test
security create-keychain -p test "$keychain"
security unlock-keychain -p test "$keychain"
security import "$tmp/cert.p12" -k "$keychain" -P test -T /usr/bin/codesign >/dev/null
security set-key-partition-list -S apple-tool:,apple: -s -k test "$keychain" >/dev/null
# shellcheck disable=SC2046 # 1 行に 1 つずつのパスを、引数に分ける
security list-keychains -d user -s "$keychain" $(security list-keychains -d user | tr -d '"')

# --- 偽物の公証と Gatekeeper ---
mkdir "$tmp/bin"
cat >"$tmp/bin/xcrun" <<'FAKE'
#!/bin/bash
case "$1 $2" in
  'notarytool history') [ -z "${FAKE_NO_PROFILE:-}" ] ;;
  'notarytool submit') echo '{"id":"test-id","message":"Successfully uploaded file"}' ;;
  'notarytool wait') ;;
  'notarytool info') echo "{\"id\":\"test-id\",\"status\":\"$FAKE_STATUS\"}" ;;
  'notarytool log') echo '{"issues":[{"message":"test issue"}]}' ;;
  'stapler staple' | 'stapler validate') ;;
  *) echo "想定外の xcrun $*" >&2; exit 64 ;;
esac
FAKE
cat >"$tmp/bin/spctl" <<'FAKE'
#!/bin/bash
printf 'test: accepted\nsource=%s\n' "$FAKE_SOURCE" >&2
FAKE
chmod +x "$tmp/bin/"*
real_path=$PATH
export PATH="$tmp/bin:$PATH"

# --- 確かめる道具 ---
fail() { echo "失敗: $*" >&2; sed 's/^/    /' "$tmp/log" >&2; exit 1; }
reset() { rm -rf MacMerge.app MacMerge-*.dmg MacMerge-*.dmg.id; }
# 失敗で終わり、理由が出て、配布用の名前の dmg が残らないこと
must_fail() {
  local want=$1
  shift
  if "$@" >"$tmp/log" 2>&1; then fail "成功してしまった: $*"; fi
  grep -q "$want" "$tmp/log" || fail "「${want}」が出ない: $*"
  [ ! -e "$dmg" ] || fail "$dmg が残っている: $*"
}
must_pass() { "$@" >"$tmp/log" 2>&1 || fail "$*"; }
ok() { echo "ok: $*"; }

reset
must_fail 'キーチェーンにありません' env SIGN_IDENTITY= scripts/dmg.sh build
ok 証明書がなければ、作り始めずに止まる

must_fail 'が使えません' env PATH="$real_path" NOTARY_PROFILE=macmerge-no-such-profile scripts/dmg.sh build
ok 公証の用意がなければ、作り始めずに止まる（本物の notarytool）
[ ! -e MacMerge.app ] || fail '止まる前にアプリを作っている'

must_fail '公証に通りませんでした' env FAKE_STATUS=Invalid scripts/dmg.sh build
grep -q 'test issue' "$tmp/log" || fail 'Apple の記録が出ない'
[ ! -e "$pending" ] || fail '公証に落ちた dmg が残っている'
ok 公証に落ちたら、理由を出して dmg を消す

must_fail 'まだ終わっていません' env FAKE_STATUS='In Progress' scripts/dmg.sh build
[ -e "$pending" ] || fail '続きに使う dmg がない'
must_fail 'dmg が Gatekeeper に通りません' env FAKE_SOURCE='Developer ID' scripts/dmg.sh finish
ok 公証が終わらないうちや、公証なしと判定されたら、配布用の名前にしない
must_pass scripts/dmg.sh finish
[ -e "$dmg" ] && [ ! -e "$pending" ] && [ ! -e "$pending.id" ] || fail '続きから終わらせても、名前が変わらない'
ok 続きから終わらせられる

must_pass scripts/dmg.sh check "$dmg"
if PATH=$real_path scripts/dmg.sh check "$dmg" >"$tmp/log" 2>&1; then fail '本物の判定に通ってしまった'; fi
mkdir "$tmp/xcrun-only"
cp "$tmp/bin/xcrun" "$tmp/xcrun-only/"
if PATH=$tmp/xcrun-only:$real_path scripts/dmg.sh check "$dmg" >"$tmp/log" 2>&1; then fail '本物の Gatekeeper に通ってしまった'; fi
grep -q 'dmg が Gatekeeper に通りません' "$tmp/log" || fail '本物の Gatekeeper まで進まない'
sed 's/^/    /' "$tmp/log" # 本物の spctl の答えを、記録に残す
ok 本物の判定では、公証のない dmg を通さない

if scripts/dmg.sh build >"$tmp/log" 2>&1; then fail '同じ版を上書きした'; fi
grep -q 'もうあります' "$tmp/log" || fail '同じ版があると出ない'
ok 同じ版の dmg を上書きしない

# --- できた dmg の中身 ---
hdiutil attach -quiet -nobrowse -readonly -mountpoint "$tmp/mnt" "$dmg"
codesign -dvv "$tmp/mnt/MacMerge.app" >"$tmp/log" 2>&1
ls "$tmp/mnt" >>"$tmp/log"
"$tmp/mnt/MacMerge.app/Contents/MacOS/"* --json README.md README.md >"$tmp/json" 2>>"$tmp/log" || fail '署名したアプリが動かない'
hdiutil detach -quiet "$tmp/mnt"
grep -q 'flags=.*runtime' "$tmp/log" || fail 'Hardened Runtime が有効でない'
grep -q '^Timestamp=' "$tmp/log" || fail 'Apple の時刻印がない'
grep -q '^Applications$' "$tmp/log" || fail 'アプリケーションフォルダへの近道がない'
grep -q '"identical": true' "$tmp/json" || fail '署名したアプリの比較結果がおかしい'
ok "公証に要る設定で署名され、署名したアプリが動く"
reset
