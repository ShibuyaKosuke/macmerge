package ui

import (
	"fmt"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/folder"
)

var folderHeaders = []string{"名前", "フォルダ", "比較結果", "左の更新日時", "右の更新日時"}

// folderCompare はフォルダ比較ウィンドウ 1 つ分の状態。
type folderCompare struct {
	app           fyne.App
	win           fyne.Window
	left, right   string
	items         []folder.Item
	visible       []folder.Item
	hideIdentical bool
	selected      int          // visible 内の行（無いとき -1）
	background    func(func()) // 時間のかかる処理の動かし方（テストではその場で実行する）

	// ダブルクリックの判定用
	pressedAt  time.Time
	pressedPos fyne.Position
	pressedRow int
	opening    bool // ボタンを離したら pressedRow の比較を開く

	table    *widget.Table
	status   *widget.Label
	progress *widget.ProgressBarInfinite
}

// ShowFolderCompare はフォルダ比較ウィンドウを開く。
func ShowFolderCompare(a fyne.App, left, right string) {
	fv := &folderCompare{app: a, left: left, right: right, selected: -1, background: func(f func()) { go f() }}
	fv.win = a.NewWindow(filepath.Base(left) + " ↔ " + filepath.Base(right))
	fv.build()
	fv.win.Resize(fyne.NewSize(1100, 700))
	fv.win.Show()
	fv.rescan()
	redrawSoon(fv.win.Content()) // すぐに終わった比較の結果が、空の一覧のまま残らないようにする
}

// cellLabel はマウスの操作を表に伝えるラベル。クリックで選択、ダブルクリックで比較を開く。
//
// ラベルに DoubleTapped を持たせると、クリックをラベルが受け取ってしまい表の選択が働かない。
// Tapped を足しても、ダブルクリックの判定を待つぶん選択が遅れ、すぐコピーのボタンを押すと
// 間に合わない。そこで押した時点の通知だけを受け、ダブルクリックは folderCompare で判定する。
type cellLabel struct {
	widget.Label
	id     widget.TableCellID
	onDown func(id widget.TableCellID, pos fyne.Position)
	onUp   func()
}

func newCellLabel() *cellLabel {
	l := &cellLabel{}
	l.Truncation = fyne.TextTruncateEllipsis
	l.ExtendBaseWidget(l)
	return l
}

func (l *cellLabel) MouseDown(e *desktop.MouseEvent) {
	if e.Button == desktop.MouseButtonPrimary && l.onDown != nil {
		l.onDown(l.id, e.AbsolutePosition)
	}
}

func (l *cellLabel) MouseUp(e *desktop.MouseEvent) {
	if e.Button == desktop.MouseButtonPrimary && l.onUp != nil {
		l.onUp()
	}
}

func importance(s folder.Status) widget.Importance {
	switch s {
	case folder.Different:
		return widget.DangerImportance
	case folder.LeftOnly:
		return widget.WarningImportance
	case folder.RightOnly:
		return widget.HighImportance
	}
	return widget.MediumImportance
}

func formatTime(it folder.Item, left bool) string {
	if left && it.HasLeft {
		return it.LeftTime.Format("2006/01/02 15:04")
	}
	if !left && it.HasRight {
		return it.RightTime.Format("2006/01/02 15:04")
	}
	return ""
}

func (fv *folderCompare) build() {
	fv.table = widget.NewTableWithHeaders(
		func() (int, int) { return len(fv.visible), len(folderHeaders) },
		func() fyne.CanvasObject { return newCellLabel() },
		func(id widget.TableCellID, o fyne.CanvasObject) {
			l := o.(*cellLabel)
			l.id = id
			l.onDown, l.onUp = fv.mouseDown, fv.mouseUp
			if id.Row < 0 || id.Row >= len(fv.visible) {
				l.SetText("")
				return
			}
			it := fv.visible[id.Row]
			text := ""
			switch id.Col {
			case 0:
				text = it.Name()
			case 1:
				text = it.Dir()
			case 2:
				text = it.Status.String()
			case 3:
				text = formatTime(it, true)
			case 4:
				text = formatTime(it, false)
			}
			l.Importance = importance(it.Status)
			l.SetText(text)
		},
	)
	fv.table.ShowHeaderColumn = false
	fv.table.CreateHeader = func() fyne.CanvasObject {
		return widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	}
	fv.table.UpdateHeader = func(id widget.TableCellID, o fyne.CanvasObject) {
		if id.Col >= 0 && id.Col < len(folderHeaders) {
			o.(*widget.Label).SetText(folderHeaders[id.Col])
		}
	}
	for i, w := range []float32{280, 280, 90, 160, 160} {
		fv.table.SetColumnWidth(i, w)
	}
	fv.table.OnSelected = func(id widget.TableCellID) { fv.selected = id.Row }

	hide := widget.NewCheck("同一を隠す", func(b bool) {
		fv.hideIdentical = b
		fv.applyFilter()
	})
	toolbar := container.NewHBox(
		widget.NewButtonWithIcon("比較を開く", theme.DocumentIcon(), func() { fv.openRow(fv.selected) }),
		widget.NewButtonWithIcon("右へコピー", theme.NavigateNextIcon(), func() { fv.confirmCopy(true) }),
		widget.NewButtonWithIcon("左へコピー", theme.NavigateBackIcon(), func() { fv.confirmCopy(false) }),
		widget.NewSeparator(),
		hide,
		layout.NewSpacer(),
		widget.NewButtonWithIcon("再スキャン", theme.ViewRefreshIcon(), fv.rescan),
	)
	paths := widget.NewLabel(fv.left + "  ↔  " + fv.right)
	paths.Truncation = fyne.TextTruncateEllipsis

	fv.status = widget.NewLabel("")
	fv.progress = widget.NewProgressBarInfinite()
	fv.progress.Hide()

	fv.win.SetContent(container.NewBorder(
		container.NewVBox(toolbar, paths, widget.NewSeparator()),
		container.NewVBox(widget.NewSeparator(), fv.progress, fv.status),
		nil, nil,
		fv.table,
	))

	addShortcut(fv.win, fyne.KeyR, fyne.KeyModifierShortcutDefault, fv.rescan)
	addShortcut(fv.win, fyne.KeyReturn, fyne.KeyModifierShortcutDefault, func() { fv.openRow(fv.selected) })
}

func (fv *folderCompare) rescan() {
	fv.progress.Show()
	fv.progress.Start()
	fv.status.SetText("比較中…")
	left, right := fv.left, fv.right
	fv.background(func() {
		items := folder.Compare(left, right)
		fyne.Do(func() {
			fv.items = items
			fv.progress.Stop()
			fv.progress.Hide()
			fv.applyFilter()
		})
	})
}

func (fv *folderCompare) applyFilter() {
	fv.visible = fv.visible[:0]
	for _, it := range fv.items {
		if fv.hideIdentical && it.Status == folder.Identical {
			continue
		}
		fv.visible = append(fv.visible, it)
	}
	fv.selected = -1
	fv.table.UnselectAll()
	fv.table.Refresh()

	counts := map[folder.Status]int{}
	for _, it := range fv.items {
		counts[it.Status]++
	}
	fv.status.SetText(fmt.Sprintf("相違 %d   左のみ %d   右のみ %d   同一 %d",
		counts[folder.Different], counts[folder.LeftOnly], counts[folder.RightOnly], counts[folder.Identical]))
}

// mouseDown は 1 回目の押下でセルを選び、2 回目（ダブルクリック）なら 1 回目の行を開く準備をする。
// 端で一部だけ見えている行は、選ぶと全体が見える位置までスクロールする。2 回目には別の行が
// カーソルの下に来ていることがあるので、行ではなく画面上の位置で同じ場所かを判断する。
func (fv *folderCompare) mouseDown(id widget.TableCellID, pos fyne.Position) {
	const slop = 4
	d := pos.Subtract(fv.pressedPos)
	near := d.X >= -slop && d.X <= slop && d.Y >= -slop && d.Y <= slop
	if near && time.Since(fv.pressedAt) <= fv.app.Driver().DoubleTapDelay() {
		fv.pressedAt = time.Time{} // 3 回目を次のダブルクリックに数えない
		fv.opening = true
		return
	}
	fv.pressedAt, fv.pressedPos, fv.pressedRow = time.Now(), pos, id.Row
	fv.table.Select(id)
	fv.win.Canvas().Focus(fv.table) // 続けて矢印キーで動かせるようにする
}

func (fv *folderCompare) mouseUp() {
	if fv.opening {
		fv.opening = false
		fv.openRow(fv.pressedRow)
	}
}

func (fv *folderCompare) openRow(row int) {
	if row < 0 || row >= len(fv.visible) {
		return
	}
	rel := filepath.FromSlash(fv.visible[row].Rel)
	ShowFileCompare(fv.app, filepath.Join(fv.left, rel), filepath.Join(fv.right, rel))
}

func (fv *folderCompare) confirmCopy(toRight bool) {
	if fv.selected < 0 || fv.selected >= len(fv.visible) {
		return
	}
	it := fv.visible[fv.selected]
	if (toRight && !it.HasLeft) || (!toRight && !it.HasRight) {
		dialog.ShowInformation("コピーできません", "コピー元のファイルがありません。", fv.win)
		return
	}
	rel := filepath.FromSlash(it.Rel)
	src, dst := filepath.Join(fv.left, rel), filepath.Join(fv.right, rel)
	if !toRight {
		src, dst = dst, src
	}
	if folder.SameFile(src, dst) {
		dialog.ShowInformation("コピーは不要です", it.Rel+" は、左右が同じファイルを指しています。\nどちらを変更しても両方に反映されます。", fv.win)
		return
	}
	side := "左"
	if toRight {
		side = "右"
	}
	msg := fmt.Sprintf("%s を%sへコピーします。\n同名のファイルがある場合は上書きされます。", it.Rel, side)
	dialog.ShowConfirm("上書きコピー", msg, func(ok bool) {
		if !ok {
			return
		}
		if err := folder.CopyFile(src, dst); err != nil {
			dialog.ShowError(err, fv.win)
			return
		}
		fv.rescan()
	}, fv.win)
}
