.PHONY: run test build cli app install tidy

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
