# MacMerge (Go)

WinMerge 風のファイル／フォルダ比較・マージツールを Go + [Fyne](https://fyne.io) で作ったものです（MVP）。
WinMerge のコードは使っておらず、ゼロから書いています。

## 必要なもの

- Go 1.23 以降
- Xcode コマンドラインツール（Fyne は cgo を使うため）: `xcode-select --install`

## 動かし方

```bash
go mod tidy          # 最初に 1 回（go.sum を作る）
go run .             # 起動画面が開く
go run . a.txt b.txt # 2 つのファイルをすぐ比較（フォルダ 2 つでも可）
go test ./...        # テスト
```

PR を作るか PR に push すると、GitHub の Mac で同じテストとアプリのビルドが自動で動きます（README などの `.md` だけの変更では動きません）。

### .app にする

```bash
go install fyne.io/tools/cmd/fyne@latest   # fyne コマンド（初回のみ）
make app                                    # MacMerge.app ができる
make install                                # /Applications にコピー
```

ターミナルから `macmerge 左 右` で開けるようにするには:

```bash
ln -s /Applications/MacMerge.app/Contents/MacOS/macmerge /usr/local/bin/macmerge
```

（`.app` 内の実行ファイル名が違う場合は `ls /Applications/MacMerge.app/Contents/MacOS/` で確認してください）

## 配布用の dmg

`make app` で作るアプリは、自分の Mac で使うためのものです。配布用には、Developer ID の署名と Apple の公証を済ませた `MacMerge-mac-arm64.dmg`（Apple シリコン、macOS 13 以降）を作ります。
作り方は [stem-player](https://github.com/ShibuyaKosuke/stem-player) と同じで、release ブランチを切ると、GitHub の Mac が署名と公証をして Releases に置きます。

### 最初の用意（1 回だけ）

GitHub の Settings → Environments で環境 `release` を作り、Deployment branches and tags を `release/*` だけにして、次を登録します。
stem-player で使っているものと同じでかまいません（登録したシークレットは GitHub から読み出せないので、元のファイルから登録し直します）。

| 種類 | 名前 | 内容 |
| --- | --- | --- |
| シークレット | `MACOS_CERTIFICATE_P12` | Developer ID Application の証明書と秘密鍵の `.p12` を base64 にしたもの |
| シークレット | `MACOS_CERTIFICATE_PASSWORD` | その `.p12` のパスワード |
| シークレット | `NOTARY_KEY_P8` | App Store Connect の API キー（`.p8` ファイルの中身） |
| 変数 | `NOTARY_KEY_ID` | API キーのキー ID |
| 変数 | `NOTARY_ISSUER` | API キーの Issuer ID |

- `.p12` は、「キーチェーンアクセス」の「自分の証明書」で Developer ID Application を選び、書き出して作ります。`base64 -i 証明書.p12 | pbcopy` でコピーできます。
- `.p8` は、作ったときに 1 回しかダウンロードできません。なければ、App Store Connect の「ユーザとアクセス」→「統合」で新しいキーを作ります。
- 非公開のリポジトリで環境を使うには、GitHub Pro が必要です。

### 新しい版を公開する

1. `FyneApp.toml` の `Version` を上げて main に入れます。
2. その版の release ブランチを切ります。

   ```bash
   git switch main && git pull && git switch -c release/0.2.0 && git push -u origin release/0.2.0
   ```

3. GitHub Actions（「リリース」）が `.dmg` を作って確かめ、できたら、タグ（`v0.2.0`）を付けて Releases に置きます。

main に入れただけでは、何も公開されません。ブランチ名と `Version` が違うときと、その版が公開済みのときは止まります。途中で失敗したときは、release ブランチに直しを入れて push するとやり直します（直しは main にも入れてください）。
リポジトリが非公開のあいだは、Releases も自分にしか見えません。ほかの人には、ダウンロードした `.dmg` を渡します。

### 紹介ページ

`site/` が https://shibuyakosuke.github.io/macmerge/ のもとです。main に入れると GitHub Actions（「紹介ページ」）が公開し、ダウンロードボタンには最新のリリースの版と日時が入ります。
画面を変えたときは、`site/make_images.sh` で画面写真を撮り直してコミットします。

### 手元で作る

次の環境変数を付けて `make dmg` を実行すると、`dist/` に同じものができます。失敗したら、`.dmg` は残りません。

```bash
export SIGN_IDENTITY="Developer ID Application: …"
export NOTARY_KEY=AuthKey_….p8 NOTARY_KEY_ID=… NOTARY_ISSUER=…   # App Store Connect の API キー
make dmg
```

署名なしで中身だけ確かめるときは、`packaging/build_app.sh && packaging/make_dmg.sh` を使います（名前に `-unsigned` が付きます。配らないでください）。

## コマンドラインで使う（JSON 出力）

`--json` を付けると GUI を起動せず、比較結果を JSON で標準出力に書き出します。

```bash
macmerge --json A B                       # ディレクトリ A と B を比較
macmerge --json --only-diff --hunks A B   # 違うものだけ・行単位の差分付き
macmerge --json a.txt b.txt               # ファイル同士（行差分は常に付く）
macmerge --json A B | jq '.items[] | select(.status=="different") | .path'
```

GUI なしの単体コマンドもあります。Fyne に依存しないので cgo 不要で、Linux や CI でもビルドできます。

```bash
CGO_ENABLED=0 go install github.com/ShibuyaKosuke/macmerge/cmd/macmerge-cli@latest
macmerge-cli --only-diff A B    # --json は不要（常に JSON）
```

| オプション | 内容 |
| --- | --- |
| `--only-diff` | 同一のファイルを出力しない |
| `--hunks` | 相違ファイルの行単位の差分も出力する（ディレクトリ比較時） |
| `--compact` | インデントなしの 1 行 JSON |
| `-h`, `--help` | ヘルプ |

オプションはパスの前後どちらに書いても構いません。`-` で始まるパスは `--` の後ろに書きます。

**終了コード**（`diff` コマンドと同じ）: `0` 差異なし / `1` 差異あり / `2` エラー、または読めないフォルダやファイルがあり比べきれなかった（エラー内容は標準エラー出力）

### 出力例（ディレクトリ、`--only-diff --hunks`）

```json
{
  "type": "directory",
  "left": "/path/A",
  "right": "/path/B",
  "summary": { "total": 4, "identical": 1, "different": 1, "leftOnly": 1, "rightOnly": 1, "unreadable": 0 },
  "items": [
    { "path": "new.txt", "status": "rightOnly",
      "right": { "size": 2, "modified": "2026-12-15T11:44:27+09:00" } },
    { "path": "old.txt", "status": "leftOnly",
      "left": { "size": 2, "modified": "2026-12-15T11:44:27+09:00" } },
    { "path": "src/main.go", "status": "different",
      "left": { "size": 6, "modified": "..." }, "right": { "size": 8, "modified": "..." },
      "hunks": [
        { "left":  { "start": 2, "count": 1, "lines": ["b"] },
          "right": { "start": 2, "count": 1, "lines": ["B"] } },
        { "left":  { "start": 4, "count": 0, "lines": [] },
          "right": { "start": 4, "count": 1, "lines": ["d"] } }
      ] }
  ]
}
```

- `status`: `identical` / `different` / `leftOnly` / `rightOnly` / `unreadable`
- `unreadable` は、読めないフォルダやファイルがあって比べられなかったもの。理由が `error` に付き、終了コードは `2` になる。読めないフォルダは `kind` が `unreadableDirectory`、読めないファイルは `unreadableFile`（名前しか分からなければ、`size` と `modified` は付かない）。読めなくても、大きさが違えば `different`。片側にあるかどうか分からないファイルは、分かる側だけを出力する
- 比較するディレクトリ自体を読めないときは、JSON を出力せず、終了コード `2` を返す
- ファイル同士の比較でどちらかを読めないときは、理由が `error` に付き、終了コードは `2`（`identical` は `false` だが、違うとは限らない）
- `path` はルートからの相対パス（区切りは `/`）。隠しファイル・隠しフォルダは対象外
- リンクには `link`（書かれているリンク先）が付く。ファイルでなければ `kind` も付き、`directory` はフォルダ、`broken` は開けないリンク。途中のフォルダがリンクなら `viaLink` が `true`
- `summary` は `--only-diff` を付けても全件の集計
- ハンクの `start` は 1 始まりの行番号。`count` が 0 のときは「その行の前に挿入」の位置
- バイナリファイルは `"binary": true` になり、`hunks` は付かない
- 文字コード（Shift_JIS など）は自動判別して UTF-8 の JSON で出力
- 文字コードや BOM に違いがあるファイルには `encodings` が付く（ディレクトリ比較では `--hunks` を付けたとき）

```json
"encodings": {
  "left":  { "name": "UTF-8", "bom": true },
  "right": { "name": "Shift_JIS", "bom": false }
}
```

- 改行に違いがあるファイルには `lineEndings` が付く（ディレクトリ比較では `--hunks` を付けたとき）

```json
"lineEndings": {
  "left":  { "crlf": 3, "lf": 9, "finalNewline": true },
  "right": { "crlf": 0, "lf": 12, "finalNewline": true },
  "differentLines": 3
}
```

`crlf` と `lf` はその改行コードの行数、`finalNewline` は最後の行が改行で終わっているか、`differentLines` は左右で対応する行のうち改行コードが違うものの数です。
文字コード、BOM、改行だけが違うファイルは、`hunks` は空ですが、`identical` は `false`、`status` は `different`、終了コードは `1` です。

ファイル同士の場合は `"type": "file"` で、`identical`・`leftInfo`・`rightInfo`・`hunks` を返します。

## できること

### ファイル比較

- 左右に並べた差分表示（左右を 1 行ずつ描くので、スクロールは常に同期）
- 違う行は黄色、片側にしかない行は灰色、行の中で違う部分はオレンジ
- 左右どちらでも、その場で直接編集（入力するたびに差分も更新）。日本語入力の変換中の文字も、カーソルの位置に表示
- 検索と置換（⌘F）。左右のうち、カーソルのある側が対象
- 行番号への移動（⌘L）。左右どちらの行番号かを選べる
- 文字コードや BOM だけの違いは、差異の数には入れず、画面の上に 1 行で表示。差異をコピーしても、文字コードと BOM はコピー先のものを保つ
- 改行だけの違い（CRLF と LF、最後の改行の有無）は、差異の数には入れず、画面の上に 1 行で表示。混在しているファイルでは、違う行の行末に `CRLF` `LF` の印を付け、「次の行へ」で移動
- 「右の改行を左に合わせる」「左の改行を右に合わせる」で、文字を変えずに改行だけをそろえる
- 長い行は横スクロール
- 右端の差異マップ（クリックでその差異へ移動）
- 下の詳細ペインで、カーソルのある行を左右並べて表示（400 文字を超える行は、違う部分のまわりだけ）
- 差異ごとに左右へコピー（各差異の先頭行にある中央の矢印ボタン）、全部まとめてコピー。コピーするのは文字だけで、改行コードはコピー先のものを保つ
- 元に戻す・やり直す（1,000 回まで。入力もコピーも対象で、続けて打った文字はまとめて戻る）、左右それぞれ保存
- 未保存のまま閉じる・再読み込みするときは確認
- 比較中に別のアプリがファイルを変更していたら、保存する前に確認（別ファイルに保存・変更後の内容を読み込む・上書き保存）
- 書き込みが禁止されているファイル（ロック、アクセス権が「読み出しのみ」など）は上書きせず、別ファイルに保存するかを確認
- 保存しても、Finder のタグなどの属性、作成日、アクセス権（ACL を含む）は元のまま。削除を禁止する ACL の付いたファイルにも保存できる
- 文字コード（UTF-8 / UTF-8 BOM 付き / Shift_JIS / EUC-JP / UTF-16）と改行コード（LF / CRLF）を自動判別し、同じ形式で保存。改行コードが混在しているファイルは、行ごとの改行コードを保つ
- 文字コードを見分けられない短いファイルは、もう一方の読み方を画面の上に表示。日本語を足して保存しようとすると、どちらかを確かめるまで保存しない
- 「文字コード」ボタンで、左右それぞれ、別の文字コードで読み直せる。選べるのは、そのまま保存しても中身が変わらないものだけ
- シンボリックリンクはリンクのまま、リンク先に保存（見出しに「リンク」と表示）。リンク切れには保存しない
- オプション: 空白を無視、大文字/小文字を無視

| 操作 | ショートカット |
| --- | --- |
| 前の差異 / 次の差異 | ⌥↑ / ⌥↓ |
| 最初 / 最後の差異 | ⌥Home / ⌥End |
| 現在の差異を右へ / 左へコピー | ⌥→ / ⌥← |
| 元に戻す / やり直す | ⌘Z / ⇧⌘Z（⌘Y） |
| カット / コピー / ペースト / すべてを選択 | ⌘X / ⌘C / ⌘V / ⌘A |
| 行頭 / 行末へ | ⌘← / ⌘→ |
| ファイルの先頭 / 末尾へ | ⌘↑ / ⌘↓ |
| 単語 / 行頭までを消す | ⌥⌫ / ⌘⌫ |
| 選択した行の字下げ / 字上げ | Tab / ⇧Tab |
| 検索欄 / 置換欄を開く | ⌘F / ⌥⌘F |
| 次 / 前の一致へ | ⌘G / ⇧⌘G（F3 / ⇧F3） |
| 行番号へ移動 | ⌘L |
| 保存 | ⌘S |
| 再読み込み | ⌘R |
| 閉じる | ⌘W |

⇧ を押しながら移動すると選択できます。クリックでカーソル移動、ドラッグで選択、ダブルクリックで単語、トリプルクリックで行を選びます。
`⌥←` `⌥→` は WinMerge と同じく差異のコピーなので、Mac のほかのアプリのような単語単位の移動には使えません。

#### 検索と置換

⌘F で画面の上に検索と置換の欄が出ます。打つたびに見つかったところが緑色になり、件数が出ます。

- 対象は、カーソルのある側だけです。反対側をクリックするか、「左を検索」のボタンを押すと切り替わります。
- 検索欄で Enter を押すと次、⇧Enter で前の一致へ移ります。末尾まで探したら先頭に戻ります。
- 1 行の中の文字を選んで ⌘F を押すと、その文字を検索します。
- 「置換」（置換欄で Enter）は、選ばれている一致を置き換えて次へ移ります。
- 「すべて置換」は、1 回の ⌘Z でまとめて元に戻せます。保存するまで、ファイルは変わりません。
- 「選択範囲を置換」は、一覧で範囲を選んでから押します。
- 「単語単位」の区切りは、ダブルクリックで選ばれる範囲と同じです（日本語は文字の種類の変わり目）。
- 欄は Esc で閉じます。閉じたあとも ⌘G で続けて探せます。

「正規表現」は Go の [regexp](https://pkg.go.dev/regexp/syntax) の書き方で、1 行ずつ調べます（行をまたぐ検索、先読み・後読みはできません）。
置換欄では次の書き方が使えます。

| 書き方 | 内容 |
| --- | --- |
| `$1` `\1` `${1}` `${名前}` | かっこで囲んだ部分 |
| `$0` `$&` | 一致した全体 |
| `\n` / `\t` | 改行 / タブ |
| `$$` / `\\` | `$` / `\` そのもの |

#### 行番号への移動

⌘L（または右クリックの「行番号へ移動…」）で、画面の上に行番号の欄が出ます。番号を入れて Enter を押すと、その行の先頭へ移り、欄は閉じます。
WinMerge の Ctrl+G にあたりますが、⌘G は Mac のほかのアプリと同じく「次を検索」に使っています。

- 番号は、画面に出ている行番号です。左右で違うときは、カーソルのある側の番号とみなします。「左の行番号」のボタンを押すと、反対側に切り替わります。
- ファイルの外の番号を入れると、一番近い行（先頭か最後の行）へ移ります。
- 数字でないものを入れると、移動せずに欄が残ります。
- Esc を押すと、移動せずに閉じます。

### フォルダ比較

- サブフォルダを含めて再帰的に比較（隠しファイル・隠しフォルダは除外）
- 比較するフォルダは、シンボリックリンク（`/tmp` など）でもよい。中にあるリンクの扱いは下の表のとおり
- 結果を「同一 / 相違 / 左のみ / 右のみ / 比較不可」で色分け
- 権限がないなどで読めないフォルダは、空のフォルダと区別する。そのフォルダと、中にあるか分からないファイルは「比較不可」とし、行を選ぶと理由が画面の下に出る。コピーはしない
- 中身を読めないファイルも、大きさが同じで、同じか違うかが分からなければ「比較不可」とする
- 比較するフォルダ自体を読めないときは、一覧の代わりに理由を表示
- ダブルクリック（または ⌘Return）でファイル比較を開く
- 左右へのコピー（上書き前に確認。左右が同じファイルを指すときはコピーしない）
- コピーは、全部書き終えてから入れ替える。ディスクがいっぱいになるなど、途中で失敗しても、コピー先のファイルは元のまま残る（上書きでも、コピーするファイルと同じ大きさの空き容量が要る）
- 上書きしても、コピー先のファイルの Finder のタグ、作成日、アクセス権（ACL を含む）は元のまま。更新日時はコピー元と同じになる
- 「同一を隠す」で違いのあるものだけ表示

#### フォルダの中のシンボリックリンク

一覧では、名前のあとに「（右はリンク）」のように付きます。行を選ぶと、画面の下にリンク先が出ます。

| リンク先 | 比べるもの | ダブルクリック | コピー元のとき | コピー先のとき |
| --- | --- | --- | --- | --- |
| ファイル | リンク先の中身 | ファイル比較 | リンク先の中身をコピー | 場所を確かめてから、リンク先に書き込む（リンクは残る） |
| フォルダ | リンク先の場所だけ | 左右ともフォルダなら、その中を比較 | コピーしない | コピーしない |
| 開けない（リンク切れ、自分に戻るリンクなど） | リンク先の場所だけ | 開かない | コピーしない | コピーしない |

- フォルダへのリンクの中は、一覧に並べません（親へ戻るリンクで終わらなくなるため）。WinMerge は、設定を変えなければ中まで比べます。
- 片側が普通のフォルダで、反対側がフォルダへのリンクのときは、普通のフォルダにあるファイルだけ、リンク先の同じ名前のファイルと比べます。

## ファイル構成

```
main.go                          エントリーポイント（--json なら CLI、それ以外は GUI）
cmd/macmerge-cli/                GUI なしの JSON 出力コマンド
internal/cli/                    JSON レポート作成・引数解析 ＋ テスト
internal/diff/                   行差分（Myers 法）・行内差分 ＋ テスト
internal/folder/                 フォルダ走査・比較・コピー ＋ テスト
internal/fileattr/               ファイルを入れ替えるときの、タグ、持ち主、作成日、ACL の引き継ぎ
internal/textfile/               読み込み・文字コードの判別と読み直し・保存・文字コードと改行コードの比較 ＋ テスト
internal/edit/                   テキスト編集の計算（位置・置き換え・検索） ＋ テスト
internal/ui/start.go             起動画面（ファイル選択・ドラッグ＆ドロップ）
internal/ui/filecompare.go       ファイル比較ウィンドウ（状態とマージ操作）
internal/ui/editor.go            文字カーソル・キー入力・マウスでの選択
internal/ui/findbar.go           検索と置換の欄
internal/ui/gotobar.go           行番号への移動の欄
internal/ui/findentry.go         検索、置換、行番号の入力欄（日本語入力とショートカット）
internal/ui/encbar.go            文字コードと BOM の違いの表示
internal/ui/encpick.go           文字コードの選び直しと、決めきれないときの確認
internal/ui/eolbar.go            改行の違いの表示と、改行をそろえるボタン
internal/ui/history.go           編集の記録（元に戻す・やり直す）
internal/ui/ime_darwin.go / .m   macOS の日本語入力（変換中の表示と候補ウィンドウの位置）
internal/ui/rowwidget.go         差分 1 行を描くカスタムウィジェット
internal/ui/overview.go          右端の差異マップ
internal/ui/foldercompare.go     フォルダ比較ウィンドウ
packaging/                       配布用のアプリと .dmg の作成・署名・公証・確認
.github/workflows/mac-test.yml   GitHub の Mac で動かすテスト
.github/workflows/app.yml        packaging を変えた PR で、.dmg を作れるか確かめる
.github/workflows/release.yml    release ブランチから .dmg を作って Releases に置く
FyneApp.toml / Icon.png          .app 化の設定とアイコン
```

## うまくいかないとき

- **日本語が □ で表示される**: 日本語を含むフォントを `FYNE_FONT` で指定してください。
  例: `FYNE_FONT=/path/to/NotoSansJP-Regular.ttf go run .`（.ttf / .otf を指定。.ttc は不可）
- **`go run` で cgo のエラー**: `xcode-select --install` で Xcode コマンドラインツールを入れてください。
- **ファイル選択ダイアログが Mac 標準のものではない**: Fyne の仕様です。Finder からウィンドウへドラッグ＆ドロップもできます。

## 今後の拡張候補

- 3 ファイル比較（3-way マージ）
- シンタックスハイライト
- フォルダ比較のフィルタ（`*.o` や `node_modules` を除外など）、複数選択
- 画像比較、バイナリ比較

## ライセンス

[MIT](LICENSE)。使っているソフトウェアのライセンスは、配布用の `.dmg` の中の「ライセンス.txt」にあります。
