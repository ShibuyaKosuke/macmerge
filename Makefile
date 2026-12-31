.PHONY: run test build cli app install dmg dmg-finish dmg-check tidy

tidy:            ## 依存関係を取得（最初に 1 回）
	go mod tidy

run:             ## 開発中の起動
	go run .

test:            ## テスト
	go test ./...

build:           ## 実行ファイル macmerge を作る
	go build -o macmerge .

cli:             ## GUI なしの macmerge-cli を作る（cgo 不要）
	CGO_ENABLED=0 go build -o macmerge-cli ./cmd/macmerge-cli

app:             ## MacMerge.app を作る（fyne コマンドが必要）
	fyne package --target darwin --release

install: app     ## /Applications へコピー
	rm -rf /Applications/MacMerge.app
	cp -R MacMerge.app /Applications/

dmg:             ## 署名と公証を済ませた、配布用の dmg を作る（証明書が必要）
	scripts/dmg.sh build

dmg-finish:      ## 公証が時間内に終わらなかったときの続き
	scripts/dmg.sh finish

dmg-check:       ## できた dmg を確かめる: make dmg-check DMG=ファイル
	scripts/dmg.sh check "$(DMG)"
