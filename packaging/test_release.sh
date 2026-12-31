#!/bin/bash
# packaging/release_mac.sh のテスト。GitHub の Mac で動かす（キーチェーンを変えるので、手元では動かさない）。
#
# アプリの作成、署名、.dmg の作成は本物。証明書はその場で作る使い捨てのもの。
# Apple の証明書がないと動かない公証と Gatekeeper だけ、偽物の xcrun と spctl に置き換える。
set -euo pipefail
cd "$(dirname "$0")/.."
[ "${CI:-}" = true ] || { echo "CI でだけ動かします" >&2; exit 1; }

TMP=$(mktemp -d)
KEYCHAIN="$TMP/test.keychain-db"
trap 'security delete-keychain "$KEYCHAIN" 2>/dev/null || true; rm -rf "$TMP"' EXIT
DMG=dist/MacMerge-mac-arm64.dmg

# --- 使い捨ての証明書 ---
cat > "$TMP/cert.conf" <<'CONF'
[req]
distinguished_name = dn
x509_extensions = ext
prompt = no
[dn]
CN = macmerge test
[ext]
keyUsage = critical, digitalSignature
extendedKeyUsage = critical, codeSigning
CONF
/usr/bin/openssl req -x509 -newkey rsa:2048 -nodes -days 1 -config "$TMP/cert.conf" -keyout "$TMP/key.pem" -out "$TMP/cert.pem" 2>/dev/null
/usr/bin/openssl pkcs12 -export -inkey "$TMP/key.pem" -in "$TMP/cert.pem" -out "$TMP/cert.p12" -passout pass:test
security create-keychain -p test "$KEYCHAIN"
security unlock-keychain -p test "$KEYCHAIN"
security import "$TMP/cert.p12" -k "$KEYCHAIN" -P test -T /usr/bin/codesign > /dev/null
security set-key-partition-list -S apple-tool:,apple: -s -k test "$KEYCHAIN" > /dev/null
security list-keychains -d user -s "$KEYCHAIN" login.keychain-db

# --- 偽物の公証と Gatekeeper ---
mkdir "$TMP/bin"
cat > "$TMP/bin/xcrun" <<'FAKE'
#!/bin/bash
case "$1 ${2:-}" in
  'notarytool submit') echo "{\"id\":\"test-id\",\"status\":\"$FAKE_STATUS\"}" ;;
  'notarytool log') echo '{"issues":[{"message":"test issue"}]}' ;;
  'stapler staple' | 'stapler validate') ;;
  *) exec /usr/bin/xcrun "$@" ;;
esac
FAKE
cat > "$TMP/bin/spctl" <<'FAKE'
#!/bin/bash
printf 'test: accepted\nsource=%s\n' "$FAKE_SOURCE" >&2
FAKE
chmod +x "$TMP/bin/"*

export SIGN_IDENTITY='macmerge test' NOTARY_KEY="$TMP/key.pem" NOTARY_KEY_ID=test NOTARY_ISSUER=test
release() { # 公証の結果、Gatekeeper の判定
    FAKE_STATUS="$1" FAKE_SOURCE="$2" PATH="$TMP/bin:$PATH" packaging/release_mac.sh > "$TMP/log" 2>&1
}
fail() { echo "失敗: $*" >&2; sed 's/^/    /' "$TMP/log" >&2; exit 1; }
stopped() { # 理由が出て、配布用の .dmg が残っていないこと
    grep -q "$1" "$TMP/log" || fail "「${1}」が出ない"
    [ ! -e "$DMG" ] || fail "$DMG が残っている"
}

mkdir -p dist
: > "$DMG"  # 前に作った古いものが、成功したように見えないか
if release Invalid 'Notarized Developer ID'; then fail "公証に落ちたのに成功した"; fi
stopped '公証を受けられませんでした（Invalid）'
grep -q 'test issue' "$TMP/log" || fail "Apple の記録が出ない"
echo "ok: 公証に落ちたら、理由を出して止まる"

if release Accepted 'Developer ID'; then fail "公証なしと判定されたのに成功した"; fi
stopped '公証済みと判定されません'
echo "ok: 公証なしと判定されたら、.dmg を残さない"

release Accepted 'Notarized Developer ID' || fail "成功するはずが止まった"
[ -e "$DMG" ] || fail "$DMG がない"
codesign -dvv dist/MacMerge.app > "$TMP/log" 2>&1
grep -q 'flags=.*runtime' "$TMP/log" || fail "Hardened Runtime が有効でない"
grep -q '^Timestamp=' "$TMP/log" || fail "Apple の時刻の印がない"
grep -q '^Identifier=com.shibuyakosuke.macmerge$' "$TMP/log" || fail "アプリの ID が違う"
git diff --exit-code FyneApp.toml || fail "FyneApp.toml が変わったまま"
echo "ok: 公証に要る形で署名され、中のアプリが動く"

if packaging/check_mac_app.sh "$DMG" > "$TMP/log" 2>&1; then fail "本物の Gatekeeper に通ってしまった"; fi
grep 'rejected' "$TMP/log" || fail "本物の Gatekeeper まで進まない"
echo "ok: 本物の Gatekeeper は、公証のない .dmg を通さない"
rm -f "$DMG"
