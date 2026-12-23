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
go install github.com/ShibuyaKosuke/macmerge/cmd/macmerge-cli@latest
macmerge-cli --only-diff A B    # --json は不要（常に JSON）
```

| オプション | 内容 |
| --- | --- |
| `--only-diff` | 同一のファイルを出力しない |
| `--hunks` | 相違ファイルの行単位の差分も出力する（ディレクトリ比較時） |
| `--compact` | インデントなしの 1 行 JSON |
| `-h`, `--help` | ヘルプ |

オプションはパスの前後どちらに書いても構いません。`-` で始まるパスは `--` の後ろに書きます。

**終了コード**（`diff` コマンドと同じ）: `0` 差異なし / `1` 差異あり / `2` エラー（エラー内容は標準エラー出力）

### 出力例（ディレクトリ、`--only-diff --hunks`）

```json
{
  "type": "directory",
  "left": "/path/A",
  "right": "/path/B",
  "summary": { "total": 4, "identical": 1, "different": 1, "leftOnly": 1, "rightOnly": 1 },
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

- `status`: `identical` / `different` / `leftOnly` / `rightOnly`
- `path` はルートからの相対パス（区切りは `/`）。隠しファイル・隠しフォルダは対象外
- `summary` は `--only-diff` を付けても全件の集計
- ハンクの `start` は 1 始まりの行番号。`count` が 0 のときは「その行の前に挿入」の位置
- バイナリファイルは `"binary": true` になり、`hunks` は付かない
- 文字コード（Shift_JIS など）は自動判別して UTF-8 の JSON で出力

ファイル同士の場合は `"type": "file"` で、`identical`・`leftInfo`・`rightInfo`・`hunks` を返します。

## できること

### ファイル比較

- 左右に並べた差分表示（左右を 1 行ずつ描くので、スクロールは常に同期）
- 違う行は黄色、片側にしかない行は灰色、行の中で違う部分はオレンジ
- 左右どちらでも、その場で直接編集（入力するたびに差分も更新）。日本語入力の変換中の文字も、カーソルの位置に表示
- 長い行は横スクロール
- 右端の差異マップ（クリックでその差異へ移動）
- 下の詳細ペインで、カーソルのある行を左右並べて表示（400 文字を超える行は、違う部分のまわりだけ）
- 差異ごとに左右へコピー（各差異の先頭行にある中央の矢印ボタン）、全部まとめてコピー
- 元に戻す・やり直す（1,000 回まで。入力もコピーも対象で、続けて打った文字はまとめて戻る）、左右それぞれ保存
- 未保存のまま閉じる・再読み込みするときは確認
- 比較中に別のアプリがファイルを変更していたら、保存する前に確認（別ファイルに保存・変更後の内容を読み込む・上書き保存）
- 文字コード（UTF-8 / UTF-8 BOM 付き / Shift_JIS / EUC-JP / UTF-16）と改行コード（LF / CRLF）を自動判別し、同じ形式で保存。改行コードが混在しているファイルは、行ごとの改行コードを保つ
- シンボリックリンクはリンクのまま、リンク先に保存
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
| 保存 | ⌘S |
| 再読み込み | ⌘R |
| 閉じる | ⌘W |

⇧ を押しながら移動すると選択できます。クリックでカーソル移動、ドラッグで選択、ダブルクリックで単語、トリプルクリックで行を選びます。
`⌥←` `⌥→` は WinMerge と同じく差異のコピーなので、Mac のほかのアプリのような単語単位の移動には使えません。

### フォルダ比較

- サブフォルダを含めて再帰的に比較（隠しファイル・隠しフォルダは除外）
- 結果を「同一 / 相違 / 左のみ / 右のみ」で色分け
- ダブルクリック（または ⌘Return）でファイル比較を開く
- 左右へのコピー（上書き前に確認。左右が同じファイルを指すときはコピーしない）
- 「同一を隠す」で違いのあるものだけ表示

## ファイル構成

```
main.go                          エントリーポイント（--json なら CLI、それ以外は GUI）
cmd/macmerge-cli/                GUI なしの JSON 出力コマンド
internal/cli/                    JSON レポート作成・引数解析 ＋ テスト
internal/diff/                   行差分（Myers 法）・行内差分 ＋ テスト
internal/folder/                 フォルダ走査・比較・コピー ＋ テスト
internal/textfile/               読み込み・文字コード判別・保存
internal/edit/                   テキスト編集の計算（位置・置き換え） ＋ テスト
internal/ui/start.go             起動画面（ファイル選択・ドラッグ＆ドロップ）
internal/ui/filecompare.go       ファイル比較ウィンドウ（状態とマージ操作）
internal/ui/editor.go            文字カーソル・キー入力・マウスでの選択
internal/ui/history.go           編集の記録（元に戻す・やり直す）
internal/ui/ime_darwin.go / .m   macOS の日本語入力（変換中の表示と候補ウィンドウの位置）
internal/ui/rowwidget.go         差分 1 行を描くカスタムウィジェット
internal/ui/overview.go          右端の差異マップ
internal/ui/foldercompare.go     フォルダ比較ウィンドウ
FyneApp.toml / Icon.png          .app 化の設定とアイコン
```

## うまくいかないとき

- **日本語が □ で表示される**: 日本語を含むフォントを `FYNE_FONT` で指定してください。
  例: `FYNE_FONT=/path/to/NotoSansJP-Regular.ttf go run .`（.ttf / .otf を指定。.ttc は不可）
- **`go run` で cgo のエラー**: `xcode-select --install` で Xcode コマンドラインツールを入れてください。
- **ファイル選択ダイアログが Mac 標準のものではない**: Fyne の仕様です。Finder からウィンドウへドラッグ＆ドロップもできます。

## 今後の拡張候補

- 編集中の検索・置換、行番号への移動
- 3 ファイル比較（3-way マージ）
- シンタックスハイライト
- フォルダ比較のフィルタ（`*.o` や `node_modules` を除外など）、複数選択
- 画像比較、バイナリ比較
