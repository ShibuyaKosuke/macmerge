package ui

import (
	"errors"
	"fmt"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/diff"
	"github.com/ShibuyaKosuke/macmerge/internal/folder"
	"github.com/ShibuyaKosuke/macmerge/internal/textfile"
)

type snapshot struct {
	left, right           []string
	leftDirty, rightDirty bool
}

// fileCompare はファイル比較ウィンドウ 1 つ分の状態。
type fileCompare struct {
	win                   fyne.Window
	leftPath, rightPath   string
	left, right           *textfile.File
	result                diff.Result
	opts                  diff.Options
	current, selected     int // 現在の差異ブロック・選択行（無いとき -1）
	leftDirty, rightDirty bool
	undo                  []snapshot
	unreadable            string // 読み込めず比較できないときの説明（比較できるときは空）
	askingL, askingR      bool   // 「ファイルが変更されています」の確認を表示中か

	list             *widget.List
	overview         *overviewBar
	detailL, detailR *widget.RichText
	status           *widget.Label
	headL, headR     *widget.Label
	saveL, saveR     *widget.Button
	undoBtn          *widget.Button
	mergeBtns        []*widget.Button // コピー操作のボタン
}

// ShowFileCompare はファイル比較ウィンドウを開く。
func ShowFileCompare(a fyne.App, leftPath, rightPath string) {
	fc := &fileCompare{leftPath: leftPath, rightPath: rightPath, current: -1, selected: -1}
	fc.win = a.NewWindow(filepath.Base(leftPath) + " ↔ " + filepath.Base(rightPath))
	fc.build()
	fc.reload()
	fc.win.Resize(fyne.NewSize(1200, 800))
	fc.win.Show()
}

func (fc *fileCompare) build() {
	fc.list = widget.NewList(
		func() int { return len(fc.result.Rows) },
		func() fyne.CanvasObject { return newRowWidget(fc) },
		func(id widget.ListItemID, o fyne.CanvasObject) { o.(*rowWidget).setRow(id) },
	)
	fc.list.OnSelected = func(id widget.ListItemID) { fc.selectRow(id) }
	fc.overview = newOverviewBar(fc)

	// ヘッダー（左右のパス・文字コード・保存ボタン）
	fc.headL, fc.headR = widget.NewLabel(""), widget.NewLabel("")
	fc.headL.Truncation = fyne.TextTruncateEllipsis
	fc.headR.Truncation = fyne.TextTruncateEllipsis
	fc.saveL = widget.NewButtonWithIcon("保存", theme.DocumentSaveIcon(), func() { fc.save(true) })
	fc.saveR = widget.NewButtonWithIcon("保存", theme.DocumentSaveIcon(), func() { fc.save(false) })
	header := container.NewGridWithColumns(2,
		container.NewBorder(nil, nil, nil, fc.saveL, fc.headL),
		container.NewBorder(nil, nil, nil, fc.saveR, fc.headR),
	)

	// ツールバー（ショートカットは WinMerge に合わせて ⌥+矢印）
	fc.undoBtn = widget.NewButtonWithIcon("元に戻す", theme.ContentUndoIcon(), fc.undoLast)
	ws := widget.NewCheck("空白を無視", func(b bool) { fc.opts.IgnoreWhitespace = b; fc.recompute(); fc.refreshAll() })
	cs := widget.NewCheck("大文字/小文字を無視", func(b bool) { fc.opts.IgnoreCase = b; fc.recompute(); fc.refreshAll() })
	fc.mergeBtns = []*widget.Button{
		widget.NewButtonWithIcon("右へ", theme.NavigateNextIcon(), func() { fc.copyCurrent(true) }),
		widget.NewButtonWithIcon("左へ", theme.NavigateBackIcon(), func() { fc.copyCurrent(false) }),
		widget.NewButton("すべて右へ", func() { fc.copyAll(true) }),
		widget.NewButton("すべて左へ", func() { fc.copyAll(false) }),
	}
	toolbar := container.NewHBox(
		widget.NewButtonWithIcon("前の差異", theme.MoveUpIcon(), fc.prev),
		widget.NewButtonWithIcon("次の差異", theme.MoveDownIcon(), fc.next),
		widget.NewSeparator(),
		fc.mergeBtns[0], fc.mergeBtns[1], fc.mergeBtns[2], fc.mergeBtns[3],
		fc.undoBtn,
		widget.NewSeparator(),
		ws, cs,
		layout.NewSpacer(),
		widget.NewButtonWithIcon("再読み込み", theme.ViewRefreshIcon(), fc.confirmReload),
	)

	// 下部の詳細ペイン（選択行を全文表示）
	fc.detailL, fc.detailR = widget.NewRichText(), widget.NewRichText()
	detail := container.NewVBox(
		container.NewBorder(nil, nil, widget.NewLabel("左"), nil, container.NewHScroll(fc.detailL)),
		container.NewBorder(nil, nil, widget.NewLabel("右"), nil, container.NewHScroll(fc.detailR)),
	)
	fc.status = widget.NewLabel("")

	fc.win.SetContent(container.NewBorder(
		container.NewVBox(toolbar, widget.NewSeparator(), header),
		container.NewVBox(widget.NewSeparator(), detail, widget.NewSeparator(), fc.status),
		nil, fc.overview,
		fc.list,
	))

	alt, cmd := fyne.KeyModifierAlt, fyne.KeyModifierShortcutDefault
	addShortcut(fc.win, fyne.KeyUp, alt, fc.prev)
	addShortcut(fc.win, fyne.KeyDown, alt, fc.next)
	addShortcut(fc.win, fyne.KeyRight, alt, func() { fc.copyCurrent(true) })
	addShortcut(fc.win, fyne.KeyLeft, alt, func() { fc.copyCurrent(false) })
	addShortcut(fc.win, fyne.KeyHome, alt, func() { fc.goTo(0) })
	addShortcut(fc.win, fyne.KeyEnd, alt, func() { fc.goTo(len(fc.result.Blocks) - 1) })
	addShortcut(fc.win, fyne.KeyZ, cmd, fc.undoLast)
	addShortcut(fc.win, fyne.KeyS, cmd, fc.saveAll)
	addShortcut(fc.win, fyne.KeyR, cmd, fc.confirmReload)
	addShortcut(fc.win, fyne.KeyW, cmd, fc.tryClose)

	// 未保存のまま閉じようとしたら確認する
	fc.win.SetCloseIntercept(fc.tryClose)
}

func (fc *fileCompare) dirty() bool { return fc.leftDirty || fc.rightDirty }

func (fc *fileCompare) tryClose() {
	if !fc.dirty() {
		fc.win.Close()
		return
	}
	dialog.ShowConfirm("未保存の変更があります", "保存せずに閉じますか？", func(ok bool) {
		if ok {
			fc.win.Close()
		}
	}, fc.win)
}

// MARK: 読み込み・比較

func (fc *fileCompare) confirmReload() {
	if !fc.dirty() {
		fc.reload()
		return
	}
	dialog.ShowConfirm("再読み込み", "未保存の変更は失われます。よろしいですか？", func(ok bool) {
		if ok {
			fc.reload()
		}
	}, fc.win)
}

func (fc *fileCompare) reload() {
	var lerr, rerr error
	if fc.left, lerr = textfile.Load(fc.leftPath); lerr != nil {
		dialog.ShowError(lerr, fc.win)
	}
	if fc.right, rerr = textfile.Load(fc.rightPath); rerr != nil {
		dialog.ShowError(rerr, fc.win)
	}
	fc.unreadable = fc.describeUnreadable(lerr, rerr)
	fc.leftDirty, fc.rightDirty = false, false
	fc.undo = nil
	fc.current, fc.selected = -1, -1
	fc.recompute() // UnselectAll はリストを描き直すので、先に行の対応を作り直す
	fc.list.UnselectAll()
	fc.refreshAll()
	if len(fc.result.Blocks) > 0 {
		fc.goTo(0)
	}
}

// describeUnreadable は左右どちらかを読み込めなかったときに、画面下に出す説明を返す。
func (fc *fileCompare) describeUnreadable(lerr, rerr error) string {
	if lerr == nil && rerr == nil {
		return ""
	}
	for _, err := range []error{lerr, rerr} {
		if err != nil && !errors.Is(err, textfile.ErrBinary) {
			return "読み込めないファイルがあるため、比較できません"
		}
	}
	const msg = "バイナリファイルのため、行単位の比較とコピーはできません"
	switch {
	case !fc.left.Exists || !fc.right.Exists:
		return msg // フォルダ比較の「片側のみ」
	case folder.SameContents(fc.leftPath, fc.rightPath):
		return msg + "（内容は同一です）"
	default:
		return msg + "（内容は異なります）"
	}
}

// editable は左右とも正しく読み込めていて、コピーや保存をしてよいかを返す。
func (fc *fileCompare) editable() bool { return fc.left.Loaded() && fc.right.Loaded() }

func (fc *fileCompare) recompute() {
	if fc.editable() {
		fc.result = diff.Compute(fc.left.Lines, fc.right.Lines, fc.opts)
	} else {
		fc.result = diff.Result{} // 空行どうしの比較として「差異なし」にしない
	}
	if fc.current >= len(fc.result.Blocks) {
		fc.current = len(fc.result.Blocks) - 1
	}
	if fc.selected >= len(fc.result.Rows) {
		fc.selected = -1
	}
}

// texts は行に対応する左右の文字列を返す。
func (fc *fileCompare) texts(r diff.Row) (lt string, lok bool, rt string, rok bool) {
	if r.Left >= 0 {
		lt, lok = fc.left.Lines[r.Left], true
	}
	if r.Right >= 0 {
		rt, rok = fc.right.Lines[r.Right], true
	}
	return
}

func (fc *fileCompare) refreshAll() {
	fc.list.Refresh()
	fc.overview.Refresh()
	fc.updateHeader()
	fc.updateDetail()
	fc.updateStatus()
}

func (fc *fileCompare) updateHeader() {
	head := func(f *textfile.File, dirty bool) string {
		mark := ""
		if dirty {
			mark = "● "
		}
		if !f.Loaded() {
			return f.Path + "（テキストとして読み込めません）"
		}
		if !f.Exists {
			return mark + f.Path + "（新規）"
		}
		return fmt.Sprintf("%s%s  [%s · %s]", mark, f.Path, f.Enc, f.LineEnding())
	}
	fc.headL.SetText(head(fc.left, fc.leftDirty))
	fc.headR.SetText(head(fc.right, fc.rightDirty))
	setEnabled(fc.saveL, fc.leftDirty)
	setEnabled(fc.saveR, fc.rightDirty)
	setEnabled(fc.undoBtn, len(fc.undo) > 0)
	for _, b := range fc.mergeBtns {
		setEnabled(b, fc.editable())
	}
}

func setEnabled(b *widget.Button, on bool) {
	if on {
		b.Enable()
	} else {
		b.Disable()
	}
}

func (fc *fileCompare) updateStatus() {
	n := len(fc.result.Blocks)
	switch {
	case fc.unreadable != "":
		fc.status.SetText(fc.unreadable)
	case n == 0:
		fc.status.SetText("✓ 差異はありません")
	case fc.current < 0:
		fc.status.SetText(fmt.Sprintf("差異 - / %d", n))
	default:
		fc.status.SetText(fmt.Sprintf("差異 %d / %d", fc.current+1, n))
	}
}

func (fc *fileCompare) detailRow() (diff.Row, bool) {
	if fc.selected >= 0 && fc.selected < len(fc.result.Rows) {
		return fc.result.Rows[fc.selected], true
	}
	if fc.current >= 0 && fc.current < len(fc.result.Blocks) {
		return fc.result.Rows[fc.result.Blocks[fc.current].Rows.Start], true
	}
	return diff.Row{}, false
}

func (fc *fileCompare) updateDetail() {
	row, ok := fc.detailRow()
	if !ok {
		fc.detailL.Segments, fc.detailR.Segments = nil, nil
		fc.detailL.Refresh()
		fc.detailR.Refresh()
		return
	}
	lt, lok, rt, rok := fc.texts(row)
	lt, rt = expandTabs(lt), expandTabs(rt)
	var hl, hr diff.Range
	if row.Kind == diff.Changed {
		hl, hr = diff.Inline(lt, rt)
	}
	fc.detailL.Segments = detailSegments(lt, lok, hl)
	fc.detailR.Segments = detailSegments(rt, rok, hr)
	fc.detailL.Refresh()
	fc.detailR.Refresh()
}

func detailSegments(text string, ok bool, hl diff.Range) []widget.RichTextSegment {
	base := widget.RichTextStyle{Inline: true, TextStyle: monoStyle, ColorName: theme.ColorNameForeground, SizeName: theme.SizeNameText}
	if !ok {
		s := base
		s.ColorName = theme.ColorNamePlaceHolder
		return []widget.RichTextSegment{&widget.TextSegment{Text: "（行なし）", Style: s}}
	}
	r := []rune(text)
	if hl.Len() <= 0 {
		return []widget.RichTextSegment{&widget.TextSegment{Text: text, Style: base}}
	}
	mid := base
	mid.ColorName = theme.ColorNameError
	mid.TextStyle = fyne.TextStyle{Monospace: true, Bold: true}
	return []widget.RichTextSegment{
		&widget.TextSegment{Text: string(r[:hl.Start]), Style: base},
		&widget.TextSegment{Text: string(r[hl.Start:hl.End]), Style: mid},
		&widget.TextSegment{Text: string(r[hl.End:]), Style: base},
	}
}

// MARK: 移動

func (fc *fileCompare) goTo(b int) {
	if b < 0 || b >= len(fc.result.Blocks) {
		return
	}
	fc.current = b
	row := fc.result.Blocks[b].Rows.Start
	fc.selected = row
	fc.list.ScrollTo(row)
	fc.list.Select(row)
	fc.refreshAll()
}

func (fc *fileCompare) next() {
	if len(fc.result.Blocks) > 0 {
		fc.goTo(min(fc.current+1, len(fc.result.Blocks)-1))
	}
}

func (fc *fileCompare) prev() {
	if len(fc.result.Blocks) == 0 {
		return
	}
	c := fc.current
	if c < 0 {
		c = len(fc.result.Blocks)
	}
	fc.goTo(max(c-1, 0))
}

func (fc *fileCompare) selectRow(id int) {
	if id < 0 || id >= len(fc.result.Rows) {
		return
	}
	fc.selected = id
	if b := fc.result.Rows[id].Block; b >= 0 {
		fc.current = b
	}
	fc.refreshAll()
}

func (fc *fileCompare) jumpNear(row int) {
	best, bestDist := -1, 0
	for i, b := range fc.result.Blocks {
		d := 0
		switch {
		case row < b.Rows.Start:
			d = b.Rows.Start - row
		case row >= b.Rows.End:
			d = row - b.Rows.End + 1
		}
		if best < 0 || d < bestDist {
			best, bestDist = i, d
		}
	}
	fc.goTo(best)
}

// MARK: マージ

func (fc *fileCompare) pushUndo() {
	fc.undo = append(fc.undo, snapshot{
		left:      append([]string(nil), fc.left.Lines...),
		right:     append([]string(nil), fc.right.Lines...),
		leftDirty: fc.leftDirty, rightDirty: fc.rightDirty,
	})
	if len(fc.undo) > 100 {
		fc.undo = fc.undo[1:]
	}
}

func (fc *fileCompare) undoLast() {
	if len(fc.undo) == 0 {
		return
	}
	s := fc.undo[len(fc.undo)-1]
	fc.undo = fc.undo[:len(fc.undo)-1]
	fc.left.Lines, fc.right.Lines = s.left, s.right
	fc.leftDirty, fc.rightDirty = s.leftDirty, s.rightDirty
	fc.recompute()
	fc.refreshAll()
}

func splice(s []string, r diff.Range, ins []string) []string {
	out := make([]string, 0, len(s)-r.Len()+len(ins))
	out = append(out, s[:r.Start]...)
	out = append(out, ins...)
	return append(out, s[r.End:]...)
}

func (fc *fileCompare) copyCurrent(toRight bool) {
	if fc.current >= 0 && fc.current < len(fc.result.Blocks) {
		fc.copyBlock(fc.current, toRight)
	}
}

func (fc *fileCompare) copyBlock(b int, toRight bool) {
	if b < 0 || b >= len(fc.result.Blocks) {
		return
	}
	blk := fc.result.Blocks[b]
	fc.pushUndo()
	if toRight {
		fc.right.Lines = splice(fc.right.Lines, blk.Right, fc.left.Lines[blk.Left.Start:blk.Left.End])
		fc.rightDirty = true
	} else {
		fc.left.Lines = splice(fc.left.Lines, blk.Left, fc.right.Lines[blk.Right.Start:blk.Right.End])
		fc.leftDirty = true
	}
	fc.recompute()
	// コピーした差異は消えるので、同じ番号 = 次の差異へ進む
	if len(fc.result.Blocks) == 0 {
		fc.current, fc.selected = -1, -1
		fc.list.UnselectAll()
		fc.refreshAll()
		return
	}
	fc.goTo(min(b, len(fc.result.Blocks)-1))
}

func (fc *fileCompare) copyAll(toRight bool) {
	if !fc.editable() {
		return
	}
	fc.pushUndo()
	if toRight {
		fc.right.Lines = append([]string(nil), fc.left.Lines...)
		fc.rightDirty = true
	} else {
		fc.left.Lines = append([]string(nil), fc.right.Lines...)
		fc.leftDirty = true
	}
	fc.current, fc.selected = -1, -1
	fc.recompute() // UnselectAll はリストを描き直すので、先に行の対応を作り直す
	fc.list.UnselectAll()
	fc.refreshAll()
}

// MARK: 保存

func (fc *fileCompare) file(left bool) *textfile.File {
	if left {
		return fc.left
	}
	return fc.right
}

func (fc *fileCompare) save(left bool) {
	switch err := fc.file(left).Save(); {
	case errors.Is(err, textfile.ErrChangedOnDisk):
		fc.askChangedOnDisk(left)
	case err != nil:
		dialog.ShowError(err, fc.win)
	default:
		fc.markSynced(left)
		fc.updateHeader()
	}
}

// markSynced は、その側の画面の内容とファイルが同じになったことを記録する。
// 履歴のどの時点に戻してもファイルと違う内容になるので、履歴はすべて未保存として扱う。
func (fc *fileCompare) markSynced(left bool) {
	if left {
		fc.leftDirty = false
	} else {
		fc.rightDirty = false
	}
	for i := range fc.undo {
		if left {
			fc.undo[i].leftDirty = true
		} else {
			fc.undo[i].rightDirty = true
		}
	}
}

// askChangedOnDisk は、開いたあとに別のアプリが変更したファイルをどう保存するかを選んでもらう。
func (fc *fileCompare) askChangedOnDisk(left bool) {
	asking := &fc.askingR
	if left {
		asking = &fc.askingL
	}
	if *asking {
		return // ⌘S を続けて押しても、同じ確認を重ねない
	}
	*asking = true

	msg := widget.NewLabel(filepath.Base(fc.file(left).Path) + " は、開いたあとに別のアプリで変更されています。まだ保存していません。\n\n" +
		"・別ファイルに保存: この画面の内容を新しいファイルに保存します。元のファイルは変わりません。\n" +
		"・変更後の内容を読み込む: この画面の内容を置き換えます。「元に戻す」で戻せます。\n" +
		"・上書き保存: 別のアプリの変更は失われます。")
	d := dialog.NewCustomWithoutButtons("ファイルが変更されています", msg, fc.win)
	button := func(label string, imp widget.Importance, f func()) fyne.CanvasObject {
		b := widget.NewButton(label, func() {
			d.Hide()
			f()
		})
		b.Importance = imp
		return b
	}
	d.SetButtons([]fyne.CanvasObject{
		button("キャンセル", widget.MediumImportance, func() {}),
		button("上書き保存", widget.DangerImportance, func() { fc.overwrite(left) }),
		button("変更後の内容を読み込む", widget.MediumImportance, func() { fc.loadFromDisk(left) }),
		button("別ファイルに保存", widget.HighImportance, func() { fc.saveCopy(left) }),
	})
	d.SetOnClosed(func() { *asking = false })
	d.Show()
}

func (fc *fileCompare) overwrite(left bool) {
	if err := fc.file(left).Overwrite(); err != nil {
		dialog.ShowError(err, fc.win)
		return
	}
	fc.markSynced(left)
	fc.updateHeader()
}

// loadFromDisk は片側だけを読み込み直す。反対側の未保存の変更はそのまま残し、
// 置き換える前の内容には「元に戻す」で戻れるようにする。
func (fc *fileCompare) loadFromDisk(left bool) {
	f, err := textfile.Load(fc.file(left).Path)
	if err != nil {
		dialog.ShowError(err, fc.win) // 読めないときは、画面の内容を残す
		return
	}
	fc.pushUndo()
	if left {
		fc.left = f
	} else {
		fc.right = f
	}
	fc.markSynced(left)
	fc.current, fc.selected = -1, -1
	fc.recompute()
	fc.list.UnselectAll()
	fc.refreshAll()
}

// saveCopy は別ファイルに保存する。元のファイルにはまだ保存していないので、未保存の印は残す。
func (fc *fileCompare) saveCopy(left bool) {
	path, err := fc.file(left).SaveCopy()
	if err != nil {
		dialog.ShowError(err, fc.win)
		return
	}
	dialog.ShowInformation("別ファイルに保存しました", filepath.Base(path)+"\n元のファイルは変更していません。", fc.win)
}

func (fc *fileCompare) saveAll() {
	if fc.leftDirty {
		fc.save(true)
	}
	if fc.rightDirty {
		fc.save(false)
	}
}
