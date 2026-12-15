// macmerge-cli: GUI なしの比較コマンド。常に JSON を出力する。
// Fyne に依存しないので cgo 不要・Linux や CI でもビルドできる。
//
//	macmerge-cli [--only-diff] [--hunks] [--compact] <左> <右>
package main

import (
	"os"

	"github.com/ShibuyaKosuke/macmerge/internal/cli"
	"github.com/ShibuyaKosuke/macmerge/internal/textfile"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr, textfile.LoadLines))
}
