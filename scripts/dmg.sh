#!/bin/bash
# 署名と公証を済ませた dmg を作る。用意と使い方は README の「配布用の dmg を作る」。
#
#   scripts/dmg.sh build        アプリを作り、署名、公証、確認まで済ませる
#   scripts/dmg.sh finish       公証が時間内に終わらなかったときの続き
#   scripts/dmg.sh check FILE   できた dmg を、ほかの Mac で開けるか確かめる
#
# 途中で失敗したら 0 以外で終わる。配布用の名前の dmg は、全部を確かめたあとにだけできる。
# macOS に入っている bash 3.2 で動くように書く（変数のすぐ後ろが日本語なら、${名前} と囲む）。
set -euo pipefail

profile="${NOTARY_PROFILE:-macmerge-notary}"
timeout="${NOTARY_TIMEOUT:-30m}"
suffix=-unnotarized # 公証を待っている dmg の名前に付ける

work=
mounted=
cleanup() {
  if [ -n "$mounted" ]; then hdiutil detach -quiet -force "$mounted" || true; fi
  if [ -n "$work" ]; then rm -rf "$work"; fi
}
trap cleanup EXIT

say() { echo "==> $*"; }
die() { echo "エラー: $*" >&2; exit 1; }
json() { plutil -extract "$1" raw -o - -; }

find_identity() {
  if [ -n "${SIGN_IDENTITY:-}" ]; then
    echo "$SIGN_IDENTITY"
    return
  fi
  local found
  found=$(security find-identity -v -p codesigning | grep '"Developer ID Application: ' || true)
  [ -n "$found" ] || die "Developer ID Application の証明書が、キーチェーンにありません（README の「最初の用意」）"
  if [ "$(echo "$found" | wc -l)" -gt 1 ]; then
    echo "$found" >&2
    die "証明書が複数あります。SIGN_IDENTITY に、使うものの 40 桁の英数字を指定してください"
  fi
  echo "$found" | awk '{print $2}'
}

# Gatekeeper の判定。署名だけで公証がないものや、判定が切ってある Mac の「accepted」は通さない
assess() {
  local out
  out=$(spctl --assess -vv "$@" 2>&1) || { echo "$out" >&2; return 1; }
  echo "$out"
  echo "$out" | grep -q '^source=Notarized Developer ID$'
}

check() {
  local dmg=$1 app
  [ -f "$dmg" ] || die "$dmg がありません"
  [ -n "$work" ] || work=$(mktemp -d)

  say "dmg の署名と公証を確かめています"
  codesign --verify --strict "$dmg" || die "dmg の署名が正しくありません"
  xcrun stapler validate "$dmg" || die "dmg に公証のチケットが付いていません"
  assess --type open --context context:primary-signature "$dmg" || die "dmg が Gatekeeper に通りません"

  say "中のアプリの署名と公証を確かめています"
  mkdir -p "$work/mnt"
  hdiutil attach -quiet -nobrowse -readonly -mountpoint "$work/mnt" "$dmg" || die "dmg を開けません"
  mounted=$work/mnt
  app=$mounted/MacMerge.app
  codesign --verify --deep --strict "$app" || die "アプリの署名が正しくありません"
  assess --type execute "$app" || die "アプリが Gatekeeper に通りません"
  hdiutil detach -quiet "$mounted" || hdiutil detach -quiet -force "$mounted"
  mounted=
}

# 公証の結果を待ち、チケットを付けて確かめてから、配布用の名前にする
finish() {
  local pending=$1 id status out i
  id=$(cat "$pending.id")
  out=${pending%"$suffix.dmg"}.dmg

  say "Apple の公証を待っています（$timeout まで）"
  # 待つのに失敗しても、公証に落ちたとは限らないので、結果は次の info で見る
  xcrun notarytool wait "$id" --keychain-profile "$profile" --timeout "$timeout" || true
  status=$(xcrun notarytool info "$id" --keychain-profile "$profile" --output-format json | json status) ||
    die "公証の結果を読めませんでした。あとで make dmg-finish を実行してください"

  case $status in
    Accepted) ;;
    'In Progress')
      die "公証がまだ終わっていません。このファイルは配らずに、あとで make dmg-finish を実行してください: $pending" ;;
    *)
      xcrun notarytool log "$id" --keychain-profile "$profile" >&2 || true
      rm -f "$pending" "$pending.id"
      die "公証に通りませんでした（${status}）。理由は上の記録の issues にあります" ;;
  esac

  say "公証のチケットを付けています"
  # 公証の直後は、チケットがまだ配られていないことがある
  for i in 1 2 3 4 5; do
    if xcrun stapler staple "$pending"; then break; fi
    [ "$i" -lt 5 ] || die "公証は通りましたが、チケットを付けられません。あとで make dmg-finish を実行してください"
    sleep "${STAPLE_RETRY_WAIT:-15}"
  done

  check "$pending"
  mv "$pending" "$out"
  rm -f "$pending.id"
  say "できました: $out"
}

build() {
  local identity version name pending app id
  command -v fyne >/dev/null || die "fyne コマンドがありません（README の「.app にする」）"
  version=$(sed -n 's/^ *Version *= *"\(.*\)" *$/\1/p' FyneApp.toml)
  [ -n "$version" ] || die "FyneApp.toml の Version を読めません"
  name=MacMerge-$version-$(go env GOARCH)
  [ ! -e "$name.dmg" ] || die "$name.dmg はもうあります。FyneApp.toml の Version を上げるか、消してからやり直してください"

  # 時間のかかるビルドより先に、証明書と公証の用意を確かめる
  identity=$(find_identity)
  xcrun notarytool history --keychain-profile "$profile" >/dev/null ||
    die "公証に使う「${profile}」が使えません（README の「最初の用意」）"
  if grep -q '^ *ID *= *"com\.example\.' FyneApp.toml; then
    echo "注意: アプリの ID が見本の com.example のままです。配り始めたあとに変えると、別のアプリの扱いになります" >&2
  fi

  rm -rf MacMerge.app
  make app

  work=$(mktemp -d)
  app=$work/dmg/MacMerge.app
  mkdir "$work/dmg"
  ditto MacMerge.app "$app"
  ln -s /Applications "$work/dmg/Applications"

  say "アプリに署名しています"
  codesign --force --options runtime --timestamp --sign "$identity" "$app"
  codesign --verify --deep --strict "$app"

  say "dmg を作って署名しています"
  pending=$name$suffix.dmg
  rm -f MacMerge-*"$suffix.dmg" MacMerge-*"$suffix.dmg.id"
  hdiutil create -quiet -volname MacMerge -srcfolder "$work/dmg" -fs HFS+ -format UDZO "$work/$pending"
  codesign --timestamp --sign "$identity" "$work/$pending"

  say "Apple に送っています"
  id=$(xcrun notarytool submit "$work/$pending" --keychain-profile "$profile" --no-wait --output-format json | json id) ||
    die "Apple に送れませんでした"
  [ -n "$id" ] || die "公証の受付番号を読めませんでした"
  mv "$work/$pending" "$pending"
  echo "$id" >"$pending.id"
  finish "$pending"
}

case ${1:-} in
  build)
    cd "$(dirname "$0")/.."
    build ;;
  finish)
    cd "$(dirname "$0")/.."
    ids=$(ls MacMerge-*"$suffix.dmg.id" 2>/dev/null || true)
    [ -n "$ids" ] || die "公証を待っている dmg はありません"
    finish "${ids%.id}" ;;
  check)
    [ -n "${2:-}" ] || die "dmg のファイル名を指定してください"
    check "$2"
    say "ほかの Mac でも開ける dmg です: $2" ;;
  *)
    die "使い方: $0 build | finish | check FILE" ;;
esac
