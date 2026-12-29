package ui

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/fileattr"
	"github.com/ShibuyaKosuke/macmerge/internal/folder"
)

var folderHeaders = []string{"名前", "フォルダ", "比較結果", "左の更新日時", "右の更新日時"}

// folderCompare はフォルダ比較ウィンドウ 1 つ分の状態。
type folderCompare struct {
	app           fyne.App
	win           fyne.Window
	left, right   string
	items         []folder.Item
	err           error // 左右のフォルダ自体を読めず、比べられなかった理由
	visible       []folder.Item
	hideIdentical bool
	selected      int          // visible 内の行（無いとき -1）
	background    func(func()) // 時間のかかる処理の動かし方（テストではその場で実行する）

	// ダブルクリックの判定用
	pressedAt  time.Time
	pressedPos fyne.Position
	pressedRow int
	opening    bool // ボタンを離したら pressedRow の比較を開く

	counts   string // 画面の下に出す件数
	table    *widget.Table
	failed   *widget.Label   // 比べられなかったとき、一覧の代わりに出す
	notice   *fyne.Container // 読めないフォルダやファイルがあることの知らせ。あるときだけ出す
	noticeOf *widget.Label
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
	case folder.Different, folder.Unreadable:
		return widget.DangerImportance
	case folder.LeftOnly:
		return widget.WarningImportance
	case folder.RightOnly:
		return widget.HighImportance
	}
	return widget.MediumImportance
}

func formatTime(it folder.Item, left bool) string {
	if left && it.HasLeft && !it.LeftTime.IsZero() {
		return it.LeftTime.Format("2006/01/02 15:04")
	}
	if !left && it.HasRight && !it.RightTime.IsZero() {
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
				text = it.Name() + linkNote(it)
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
	for i, w := range []float32{360, 250, 90, 160, 160} {
		fv.table.SetColumnWidth(i, w)
	}
	fv.table.OnSelected = func(id widget.TableCellID) {
		fv.selected = id.Row
		fv.updateStatus()
	}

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

	fv.failed = widget.NewLabel("")
	fv.failed.Wrapping = fyne.TextWrapWord
	fv.failed.Hide()
	fv.noticeOf = widget.NewLabel("")
	fv.noticeOf.Truncation = fyne.TextTruncateEllipsis
	fv.notice = container.NewBorder(nil, nil, widget.NewIcon(theme.WarningIcon()), nil, fv.noticeOf)
	fv.notice.Hide()

	fv.status = widget.NewLabel("")
	fv.status.Truncation = fyne.TextTruncateEllipsis
	fv.progress = widget.NewProgressBarInfinite()
	fv.progress.Hide()

	fv.win.SetContent(container.NewBorder(
		container.NewVBox(toolbar, paths, fv.notice, widget.NewSeparator()),
		container.NewVBox(widget.NewSeparator(), fv.progress, fv.status),
		nil, nil,
		fv.table, container.NewVBox(fv.failed), // 同じ場所に重ねて、どちらかだけを出す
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
		items, err := folder.Compare(left, right)
		fyne.Do(func() {
			fv.items, fv.err = items, err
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
	fv.counts = fmt.Sprintf("相違 %d   左のみ %d   右のみ %d   同一 %d",
		counts[folder.Different], counts[folder.LeftOnly], counts[folder.RightOnly], counts[folder.Identical])
	unreadable := counts[folder.Unreadable]
	if unreadable > 0 {
		fv.counts = fmt.Sprintf("比較不可 %d   ", unreadable) + fv.counts
		fv.noticeOf.SetText(fmt.Sprintf("読めないフォルダやファイルがあるため、%d 件を比べられませんでした。行を選ぶと、理由が画面の下に出ます。", unreadable))
	}
	if fv.err != nil {
		fv.counts = "比較できませんでした" // 0 件と出すと、違いが無いように見える
		fv.failed.SetText(failedText(fv.err))
	}
	setVisible(fv.table, fv.err == nil)
	setVisible(fv.failed, fv.err != nil)
	if on := unreadable > 0; fv.notice.Visible() != on {
		setVisible(fv.notice, on)
		fv.win.Content().Refresh() // この 1 行の分だけ、一覧の位置を変える
	}
	fv.updateStatus()
}

// failedText は、左右のフォルダ自体を読めなかったときに、一覧の代わりに出す文章。
func failedText(err error) string {
	text := "フォルダを読めないため、比較できませんでした。\n\n" + err.Error()
	if errors.Is(err, fs.ErrPermission) {
		text += "\n\nFinder の「情報を見る」の「共有とアクセス権」か、システム設定の「プライバシーとセキュリティ」で、このフォルダを読めるようにしてください。"
	}
	return text + "\n\n読めるようになったら「再スキャン」を押してください。"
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

// updateStatus は件数を出す。選んだ行を比べられなかったならその理由を、リンクがあればリンク先も出す。
func (fv *folderCompare) updateStatus() {
	text := fv.counts
	if it, ok := fv.selectedItem(); ok {
		if reason := it.UnreadableReason(); reason != "" {
			text = reason + "   |   " + text // 長いと後ろが切れるので、先に出す
		}
		for _, s := range []struct {
			name string
			e    folder.Entry
		}{{"左", it.Left}, {"右", it.Right}} {
			if s.e.Link != "" {
				text += fmt.Sprintf("   |   %sのリンク先: %s", s.name, s.e.Link)
			}
		}
		if it.Left.Link != "" && it.Right.Link != "" && it.Left.Kind == folder.Folder && it.Right.Kind == folder.Folder {
			text += "   |   リンク先の場所だけを比べています。中はダブルクリックで比べられます"
		}
	}
	fv.status.SetText(text)
}

// linkNote は、リンクや、読めないものの行の、名前のあとに付ける説明を返す（どちらでもなければ空）。
func linkNote(it folder.Item) string {
	kind := func(e folder.Entry) string {
		switch {
		case e.Kind == folder.UnreadableFolder:
			return "読めないフォルダ"
		case e.Kind == folder.UnreadableFile:
			return "読めないファイル"
		case e.Kind == folder.Unknown:
			return "読めないフォルダの中"
		case e.Via:
			return "リンク先の中"
		case e.Kind == folder.Broken:
			return "開けないリンク"
		case e.Kind == folder.Folder && e.Link != "":
			return "フォルダへのリンク"
		case e.Kind == folder.Folder:
			return "フォルダ"
		case e.Link != "":
			return "リンク"
		}
		return ""
	}
	l, r := kind(it.Left), kind(it.Right)
	switch {
	case l == "" && r == "":
		return ""
	case (!it.HasLeft || !it.HasRight) && it.Left.Kind != folder.Unknown && it.Right.Kind != folder.Unknown:
		return "（" + l + r + "）"
	case l == r:
		return "（左右とも" + l + "）"
	case r == "":
		return "（左は" + l + "）"
	case l == "":
		return "（右は" + r + "）"
	}
	return "（左は" + l + "、右は" + r + "）"
}

func (fv *folderCompare) selectedItem() (folder.Item, bool) {
	if fv.selected < 0 || fv.selected >= len(fv.visible) {
		return folder.Item{}, false
	}
	return fv.visible[fv.selected], true
}

// openRow はその行の比較を開く。左右ともフォルダなら、フォルダ比較を開く。
func (fv *folderCompare) openRow(row int) {
	if row < 0 || row >= len(fv.visible) {
		return
	}
	it := fv.visible[row]
	rel := filepath.FromSlash(it.Rel)
	left, right := filepath.Join(fv.left, rel), filepath.Join(fv.right, rel)
	switch {
	case it.Status == folder.Unreadable:
		dialog.ShowInformation("比較を開けません", it.Rel+"\n\n"+it.UnreadableReason(), fv.win)
	case it.Left.Kind == folder.File && it.Right.Kind == folder.File: // 片側に無いファイルも含む
		ShowFileCompare(fv.app, left, right)
	case it.HasLeft && it.HasRight && it.Left.Kind == folder.Folder && it.Right.Kind == folder.Folder:
		ShowFolderCompare(fv.app, left, right)
	default:
		dialog.ShowInformation("比較を開けません", it.Rel+linkNote(it)+"\n\n左右ともファイルか、左右ともフォルダのときだけ開けます。", fv.win)
	}
}

func (fv *folderCompare) confirmCopy(toRight bool) {
	it, ok := fv.selectedItem()
	if !ok {
		return
	}
	from, to, srcRoot, dstRoot, has, hasDst := "左", "右", fv.left, fv.right, it.HasLeft, it.HasRight
	src := it.Left
	if !toRight {
		from, to, srcRoot, dstRoot, has, hasDst, src = to, from, dstRoot, srcRoot, hasDst, has, it.Right
	}
	refuse := func(reason string) { dialog.ShowInformation("コピーできません", reason, fv.win) }
	switch {
	case it.Status == folder.Unreadable: // コピー先に何があるかを確かめられないときも含む
		refuse(it.Rel + "\n\n" + it.UnreadableReason())
		return
	case !has:
		refuse("コピー元のファイルがありません。")
		return
	case src.Kind == folder.Broken:
		refuse(fmt.Sprintf("%s の%sは、リンク先を開けないリンクです。", it.Rel, from))
		return
	case src.Kind == folder.Folder:
		refuse(fmt.Sprintf("%s の%sは、フォルダへのリンクか、フォルダです。\nコピーできるのはファイルだけです。", it.Rel, from))
		return
	}
	path := filepath.Join(srcRoot, filepath.FromSlash(it.Rel))
	dst, err := folder.Resolve(dstRoot, it.Rel)
	if err != nil {
		refuse(fmt.Sprintf("%s\n\n%s", it.Rel, err))
		return
	}
	if folder.SameFile(path, dst.Path) {
		dialog.ShowInformation("コピーは不要です", it.Rel+" は、左右が同じファイルを指しています。\nどちらを変更しても両方に反映されます。", fv.win)
		return
	}

	title, msg := "コピー", fmt.Sprintf("%s を%sへコピーします。", it.Rel, to)
	if src.Link != "" {
		msg += fmt.Sprintf("\n%sはリンクなので、リンク先の中身をコピーします。", from)
	}
	if dst.ViaLinks {
		msg += fmt.Sprintf("\n\n%sはリンクなので、リンク先の次の場所に書き込まれます。\n\n%s\n", to, dst.Path)
	}
	if dst.Exists {
		title = "上書きコピー"
		if !hasDst { // Mac では、大文字と小文字だけが違う名前も同じファイルになる
			msg += fmt.Sprintf("\n%sに、この行には出ていない同じ名前のファイルがあります（大文字と小文字だけが違う名前など）。", to)
		}
		msg += "\nそこにあるファイルの今の中身は、上書きされて失われます。"
	}
	dialog.ShowConfirm(title, msg, func(ok bool) {
		if !ok {
			return
		}
		if err := folder.CopyFile(path, dst.Path); err != nil {
			dialog.ShowError(err, fv.win)
			if !errors.Is(err, fileattr.ErrACLLost) { // 中身は書き換わっているので、一覧に反映する
				return
			}
		}
		fv.rescan()
	}, fv.win)
}
