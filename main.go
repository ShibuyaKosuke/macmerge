// MacMerge: WinMerge 風のファイル／フォルダ比較・マージツール（Go + Fyne）
//
//	macmerge                       起動画面を開く
//	macmerge 左 右                  2 つのファイル（またはフォルダ）を GUI で比較
//	macmerge --json [オプション] 左 右  比較結果を JSON で出力（GUI は起動しない）
package main

import (
	"os"

	"fyne.io/fyne/v2/app"

	"github.com/ShibuyaKosuke/macmerge/internal/cli"
	"github.com/ShibuyaKosuke/macmerge/internal/textfile"
	"github.com/ShibuyaKosuke/macmerge/internal/ui"
)

func main() {
	if cli.IsCLI(os.Args[1:]) {
		os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr, textfile.LoadLines))
	}
	a := app.NewWithID("com.example.macmerge")
	ui.ShowStart(a, os.Args[1:])
	a.Run()
}
