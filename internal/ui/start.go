// Package ui は Fyne で作った画面。
package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// ShowStart は起動画面（左右のファイル／フォルダを選ぶ画面）を開く。
// args に既存のパスが 2 つあれば、そのまま比較を開く。
func ShowStart(a fyne.App, args []string) {
	w := a.NewWindow("MacMerge")

	left := widget.NewEntry()
	left.SetPlaceHolder("左のファイルまたはフォルダ")
	right := widget.NewEntry()
	right.SetPlaceHolder("右のファイルまたはフォルダ")

	pathRow := func(label string, e *widget.Entry) fyne.CanvasObject {
		buttons := container.NewHBox(
			widget.NewButtonWithIcon("ファイル…", theme.FileIcon(), func() { pickFile(w, e) }),
			widget.NewButtonWithIcon("フォルダ…", theme.FolderOpenIcon(), func() { pickFolder(w, e) }),
		)
		return container.NewBorder(nil, nil, widget.NewLabelWithStyle(label, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), buttons, e)
	}

	compare := widget.NewButtonWithIcon("比較", theme.ConfirmIcon(), func() {
		openCompare(a, w, left.Text, right.Text)
	})
	compare.Importance = widget.HighImportance
	swap := widget.NewButtonWithIcon("入れ替え", theme.ViewRefreshIcon(), func() {
		l := left.Text
		left.SetText(right.Text)
		right.SetText(l)
	})

	title := widget.NewLabelWithStyle("MacMerge", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	hint := widget.NewLabel("比較するファイルまたはフォルダを選ぶか、このウィンドウへドラッグ＆ドロップしてください。")
	hint.Wrapping = fyne.TextWrapWord

	w.SetContent(container.NewPadded(container.NewVBox(
		title, hint,
		pathRow("左", left),
		pathRow("右", right),
		container.NewHBox(swap, layout.NewSpacer(), compare),
	)))

	// Finder からのドラッグ＆ドロップ: 2 つ同時なら左右に、1 つなら空いている側へ
	w.SetOnDropped(func(_ fyne.Position, uris []fyne.URI) {
		switch {
		case len(uris) >= 2:
			left.SetText(uris[0].Path())
			right.SetText(uris[1].Path())
		case len(uris) == 1:
			if left.Text == "" {
				left.SetText(uris[0].Path())
			} else {
				right.SetText(uris[0].Path())
			}
		}
	})

	addShortcut(w, fyne.KeyReturn, fyne.KeyModifierShortcutDefault, compare.OnTapped)
	w.Resize(fyne.NewSize(760, 520)) // ファイル選択ダイアログがウィンドウ内に収まる大きさ
	w.CenterOnScreen()
	w.Show()

	var paths []string
	for _, p := range args {
		if _, err := os.Stat(p); err == nil {
			paths = append(paths, p)
		}
	}
	if len(paths) >= 2 {
		left.SetText(paths[0])
		right.SetText(paths[1])
		openCompare(a, w, paths[0], paths[1])
	}
}

func pickFile(w fyne.Window, e *widget.Entry) {
	d := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err == nil && r != nil {
			e.SetText(r.URI().Path())
			r.Close()
		}
	}, w)
	d.Resize(fyne.NewSize(720, 480))
	d.Show()
}

func pickFolder(w fyne.Window, e *widget.Entry) {
	d := dialog.NewFolderOpen(func(u fyne.ListableURI, err error) {
		if err == nil && u != nil {
			e.SetText(u.Path())
		}
	}, w)
	d.Resize(fyne.NewSize(720, 480))
	d.Show()
}

func expandHome(p string) string {
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func openCompare(a fyne.App, parent fyne.Window, l, r string) {
	l, r = expandHome(l), expandHome(r)
	li, err := os.Stat(l)
	if err != nil {
		dialog.ShowError(fmt.Errorf("左のパスが見つかりません: %s", l), parent)
		return
	}
	ri, err := os.Stat(r)
	if err != nil {
		dialog.ShowError(fmt.Errorf("右のパスが見つかりません: %s", r), parent)
		return
	}
	if li.IsDir() != ri.IsDir() {
		dialog.ShowError(fmt.Errorf("ファイル同士、またはフォルダ同士を選んでください"), parent)
		return
	}
	if li.IsDir() {
		ShowFolderCompare(a, l, r)
	} else {
		ShowFileCompare(a, l, r)
	}
}
