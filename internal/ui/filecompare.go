package ui

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/diff"
	"github.com/ShibuyaKosuke/macmerge/internal/edit"
	"github.com/ShibuyaKosuke/macmerge/internal/fileattr"
	"github.com/ShibuyaKosuke/macmerge/internal/folder"
	"github.com/ShibuyaKosuke/macmerge/internal/textfile"
)

// fileCompare はファイル比較ウィンドウ 1 つ分の状態。
type fileCompare struct {
	win                   fyne.Window
	leftPath, rightPath   string
	left, right           *textfile.File
	result                diff.Result
	opts                  diff.Options
	current, selected     int // 現在の差異ブロック・選択行（無いとき -1）
	leftDirty, rightDirty bool
	sideL, sideR          side // 左右それぞれの内容の版
	lastRev               int
	undo, redo            []change
	caret                 caret
	slow                  bool // 全体の比較に時間がかかるので、入力のたびには行わない
	gen                   int  // 比較結果が古くなったことを見分ける番号
	rescan                *time.Timer
	unreadable            string // 読み込めず比較できないときの説明（比較できるときは空）
	askingL, askingR      bool   // 保存する前の確認を表示中か
	chosenL, chosenR      *textfile.Encoding

	list             *editor
	find             *findBar
	jump             *gotoBar
	common           map[string]func() // 検索などの欄に入力しているときにも使えるショートカット
	doubtL, doubtR   *doubtBar
	enc              *encBar
	eol              *eolBar
	overview         *overviewBar
	detailL, detailR *widget.RichText
	shownL, shownR   *detail // 詳細ペインに今出している内容
	status           *widget.Label
	headL, headR     *widget.Label
	encL, encR       *widget.Button
	saveL, saveR     *widget.Button
	undoBtn, redoBtn *widget.Button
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
	fc.win.Canvas().Focus(fc.list) // すぐに入力できるようにする
	redrawSoon(fc.list)            // カーソルが見えるようにする
}

func (fc *fileCompare) build() {
	fc.list = newEditor(fc)
	fc.find = newFindBar(fc)
	fc.jump = newGotoBar(fc)
	fc.common = map[string]func(){}
	fc.overview = newOverviewBar(fc)

	// ボタンやショートカットの操作は、変換中の文字列を確定してから行い、終わったら入力に戻る
	do := func(f func()) func() {
		return func() {
			fc.commitComposing()
			f()
			fc.win.Canvas().Focus(fc.list)
		}
	}

	fc.doubtL, fc.doubtR = newDoubtBar(fc, true, do), newDoubtBar(fc, false, do)
	fc.enc = newEncBar(fc)
	fc.eol = newEOLBar(fc, do)

	// ヘッダー（左右のパス・文字コード・保存ボタン）
	fc.headL, fc.headR = widget.NewLabel(""), widget.NewLabel("")
	fc.headL.Truncation = fyne.TextTruncateEllipsis
	fc.headR.Truncation = fyne.TextTruncateEllipsis
	fc.saveL = widget.NewButtonWithIcon("保存", theme.DocumentSaveIcon(), do(func() { fc.save(true) }))
	fc.saveR = widget.NewButtonWithIcon("保存", theme.DocumentSaveIcon(), do(func() { fc.save(false) }))
	fc.encL = widget.NewButton("文字コード", func() { fc.commitComposing(); fc.showEncodings(true, fc.encL) })
	fc.encR = widget.NewButton("文字コード", func() { fc.commitComposing(); fc.showEncodings(false, fc.encR) })
	header := container.NewGridWithColumns(2,
		container.NewBorder(nil, nil, nil, container.NewHBox(fc.encL, fc.saveL), fc.headL),
		container.NewBorder(nil, nil, nil, container.NewHBox(fc.encR, fc.saveR), fc.headR),
	)

	// ツールバー（ショートカットは WinMerge に合わせて ⌥+矢印）
	fc.undoBtn = widget.NewButtonWithIcon("元に戻す", theme.ContentUndoIcon(), do(fc.undoLast))
	fc.redoBtn = widget.NewButtonWithIcon("やり直す", theme.ContentRedoIcon(), do(fc.redoLast))
	ws := widget.NewCheck("空白を無視", func(b bool) { fc.opts.IgnoreWhitespace = b; do(fc.optionsChanged)() })
	cs := widget.NewCheck("大文字/小文字を無視", func(b bool) { fc.opts.IgnoreCase = b; do(fc.optionsChanged)() })
	fc.mergeBtns = []*widget.Button{
		widget.NewButtonWithIcon("右へ", theme.NavigateNextIcon(), do(func() { fc.copyCurrent(true) })),
		widget.NewButtonWithIcon("左へ", theme.NavigateBackIcon(), do(func() { fc.copyCurrent(false) })),
		widget.NewButton("すべて右へ", do(func() { fc.copyAll(true) })),
		widget.NewButton("すべて左へ", do(func() { fc.copyAll(false) })),
	}
	toolbar := container.NewHBox(
		widget.NewButtonWithIcon("前の差異", theme.MoveUpIcon(), do(fc.prev)),
		widget.NewButtonWithIcon("次の差異", theme.MoveDownIcon(), do(fc.next)),
		widget.NewSeparator(),
		fc.mergeBtns[0], fc.mergeBtns[1], fc.mergeBtns[2], fc.mergeBtns[3],
		fc.undoBtn, fc.redoBtn,
		widget.NewSeparator(),
		ws, cs,
		layout.NewSpacer(),
		widget.NewButtonWithIcon("", theme.SearchIcon(), func() { fc.find.open(false) }),
		widget.NewButtonWithIcon("再読み込み", theme.ViewRefreshIcon(), do(fc.confirmReload)),
	)

	// 下部の詳細ペイン（選択行を全文表示）
	fc.detailL, fc.detailR = widget.NewRichText(), widget.NewRichText()
	detail := container.NewVBox(
		container.NewBorder(nil, nil, widget.NewLabel("左"), nil, container.NewHScroll(fc.detailL)),
		container.NewBorder(nil, nil, widget.NewLabel("右"), nil, container.NewHScroll(fc.detailR)),
	)
	fc.status = widget.NewLabel("")

	fc.win.SetContent(container.NewBorder(
		container.NewVBox(toolbar, widget.NewSeparator(), header, fc.doubtL.box, fc.doubtR.box, fc.enc.box, fc.eol.box, fc.find.box, fc.jump.box),
		container.NewVBox(widget.NewSeparator(), detail, widget.NewSeparator(), fc.status),
		nil, fc.overview,
		fc.list,
	))

	fc.list.addShortcuts()
	alt, cmd := fyne.KeyModifierAlt, fyne.KeyModifierShortcutDefault
	fc.everywhere(fyne.KeyUp, alt, fc.prev)
	fc.everywhere(fyne.KeyDown, alt, fc.next)
	fc.shortcut(fyne.KeyRight, alt, func() { fc.copyCurrent(true) })
	fc.shortcut(fyne.KeyLeft, alt, func() { fc.copyCurrent(false) })
	fc.shortcut(fyne.KeyHome, alt, func() { fc.goTo(0) })
	fc.shortcut(fyne.KeyEnd, alt, func() { fc.goTo(len(fc.result.Blocks) - 1) })
	fc.shortcut(fyne.KeyZ, cmd|fyne.KeyModifierShift, fc.redoLast)
	fc.everywhere(fyne.KeyS, cmd, fc.saveAll)
	fc.everywhere(fyne.KeyR, cmd, fc.confirmReload)
	fc.everywhere(fyne.KeyW, cmd, fc.tryClose)
	fc.everywhere(fyne.KeyF, cmd, func() { fc.find.open(false) })
	fc.everywhere(fyne.KeyF, cmd|alt, func() { fc.find.open(true) })
	fc.everywhere(fyne.KeyG, cmd, func() { fc.find.step(true) })
	fc.everywhere(fyne.KeyG, cmd|fyne.KeyModifierShift, func() { fc.find.step(false) })
	fc.everywhere(fyne.KeyL, cmd, fc.jump.open)
	// ⌘Z と ⌘Y は、Fyne が専用のショートカットとして送ってくる
	fc.register(&fyne.ShortcutUndo{}, fc.undoLast)
	fc.register(&fyne.ShortcutRedo{}, fc.redoLast)

	// 未保存のまま閉じようとしたら確認する
	fc.win.SetCloseIntercept(func() {
		fc.commitComposing()
		fc.tryClose()
	})
	fc.win.SetOnClosed(func() { // 閉じたあとに、比較や検索の結果を画面に反映しない
		fc.gen++
		fc.find.job.Add(1)
	})
}

// commitComposing は、どの部品で変換していても、変換中の文字列を確定する。
func (fc *fileCompare) commitComposing() {
	fc.list.commitComposing()
	fc.find.query.commitComposing()
	fc.find.with.commitComposing()
	fc.jump.number.commitComposing()
}

// everywhere は、検索などの欄に入力しているときにも使えるショートカットを登録する。
func (fc *fileCompare) everywhere(key fyne.KeyName, mod fyne.KeyModifier, f func()) {
	fc.shortcut(key, mod, f)
	fc.common[(&desktop.CustomShortcut{KeyName: key, Modifier: mod}).ShortcutName()] = f
}

func (fc *fileCompare) shortcut(key fyne.KeyName, mod fyne.KeyModifier, f func()) {
	fc.register(&desktop.CustomShortcut{KeyName: key, Modifier: mod}, f)
}

// register はショートカットを登録する。入力中はウィンドウに届かないので、両方に登録する。
func (fc *fileCompare) register(s fyne.Shortcut, f func()) {
	run := func(fyne.Shortcut) { f() }
	fc.win.Canvas().AddShortcut(s, run)
	fc.list.shortcuts.AddShortcut(s, run)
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
	if fc.left, lerr = fc.load(true); lerr != nil {
		dialog.ShowError(lerr, fc.win)
	}
	if fc.right, rerr = fc.load(false); rerr != nil {
		dialog.ShowError(rerr, fc.win)
	}
	fc.unreadable = fc.describeUnreadable(lerr, rerr)
	fc.undo, fc.redo = nil, nil
	fc.markSynced(true)
	fc.markSynced(false)
	fc.current = -1
	fc.recompute()
	fc.setCaret(caretAt(true, edit.Pos{}))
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
func (fc *fileCompare) editable() bool {
	return fc.left != nil && fc.right != nil && fc.left.Loaded() && fc.right.Loaded()
}

// slowCompare より長くかかる比較は、入力のたびには行わず、入力が止まってから裏で行う。
const slowCompare = 8 * time.Millisecond

// recompute は全体を比較し直す。
func (fc *fileCompare) recompute() {
	fc.gen++
	start := time.Now()
	if fc.editable() {
		fc.result = diff.Compute(fc.left.Lines, fc.right.Lines, fc.opts)
	} else {
		fc.result = diff.Result{} // 空行どうしの比較として「差異なし」にしない
	}
	fc.slow = time.Since(start) > slowCompare
	fc.clampRows()
}

func (fc *fileCompare) clampRows() {
	if fc.current >= len(fc.result.Blocks) {
		fc.current = len(fc.result.Blocks) - 1
	}
	if fc.selected >= len(fc.result.Rows) {
		fc.selected = -1
	}
}

// updateDiff は、片側の行 edited を n 行に置き換えたあとの比較結果を作る。
func (fc *fileCompare) updateDiff(left bool, edited diff.Range, n int) {
	const wide = 2000 // これより広い変更は、まわりだけを調べても速くならない
	if !fc.slow || max(edited.Len(), n) > wide {
		fc.recompute()
	} else {
		fc.gen++
		fc.result = fc.result.Update(fc.left.Lines, fc.right.Lines, left, edited, n, fc.opts)
		fc.rescanLater()
	}
	fc.current = -1 // 編集で差異の番号が変わるので、カーソルのある差異を選び直す（setCaret）
	fc.selected = -1
}

// rescanLater は、入力が止まったら全体を比較し直す。待っている間も入力できるように、裏で計算する。
func (fc *fileCompare) rescanLater() {
	if fc.rescan != nil {
		fc.rescan.Stop()
	}
	gen := fc.gen
	fc.rescan = time.AfterFunc(300*time.Millisecond, func() {
		fyne.Do(func() {
			if fc.gen != gen {
				return
			}
			l, r, opts := slices.Clone(fc.left.Lines), slices.Clone(fc.right.Lines), fc.opts
			go func() {
				start := time.Now()
				res := diff.Compute(l, r, opts)
				slow := time.Since(start) > slowCompare
				fyne.Do(func() {
					if fc.gen == gen { // 計算中に編集されていたら使わない
						fc.slow = slow
						fc.replaceResult(res)
					}
				})
			}()
		})
	})
}

// replaceResult は、同じ内容を比較し直した結果に差し替える。カーソルの行が画面の上で動かないようにする。
func (fc *fileCompare) replaceResult(res diff.Result) {
	if equalRows(res) < equalRows(fc.result) {
		return // 違いが多すぎて、全体をひとまとめの差異にした結果。今の対応のほうが細かい
	}
	old := fc.selected
	fc.result = res
	fc.current, fc.selected = -1, -1
	fc.syncRow()
	if old >= 0 && fc.selected >= 0 {
		fc.list.scrollBy(float32(fc.selected-old) * fc.list.rowPitch())
	}
	fc.refreshAll()
}

func equalRows(r diff.Result) int {
	n := len(r.Rows)
	for _, b := range r.Blocks {
		n -= b.Rows.Len()
	}
	return n
}

func (fc *fileCompare) optionsChanged() {
	fc.recompute()
	fc.syncRow()
	fc.refreshAll()
}

// MARK: カーソル

func (fc *fileCompare) lines(left bool) []string { return fc.file(left).Lines }

// rowCount は一覧に並べる行数。両方とも空でも、入力できるように 1 行は出す。
func (fc *fileCompare) rowCount() int {
	if fc.editable() {
		return max(len(fc.result.Rows), 1)
	}
	return len(fc.result.Rows)
}

// rowAt は表示行 id の内容を返す。
func (fc *fileCompare) rowAt(id int) (diff.Row, bool) {
	if id >= 0 && id < len(fc.result.Rows) {
		return fc.result.Rows[id], true
	}
	return diff.Row{Left: -1, Right: -1, Kind: diff.Equal, Block: -1}, id == 0 && fc.editable()
}

// caretRow は、カーソルのある表示行を返す。その側に行が 1 つも無いときは先頭。
func (fc *fileCompare) caretRow() int {
	for i, r := range fc.result.Rows {
		if pick(fc.caret.left, r.Left, r.Right) == fc.caret.pos.Line {
			return i
		}
	}
	return min(len(fc.result.Rows), 1) - 1
}

// placeCaret はカーソルを動かす（描き直しはしない）。
func (fc *fileCompare) placeCaret(c caret) {
	lines := fc.lines(c.left)
	c.pos, c.anchor = edit.Clamp(lines, c.pos), edit.Clamp(lines, c.anchor)
	fc.caret = c
}

// syncRow は、選択行と現在の差異を、カーソルの位置に合わせる。
func (fc *fileCompare) syncRow() {
	fc.selected = fc.caretRow()
	if row, ok := fc.rowAt(fc.selected); ok && row.Block >= 0 {
		fc.current = row.Block
	}
}

// setCaret はカーソルを動かし、見えるところまでスクロールして描き直す。
func (fc *fileCompare) setCaret(c caret) {
	fc.placeCaret(c)
	fc.syncRow()
	fc.list.scrollToCaret()
	fc.refreshAll()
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
	fc.syncDirty()
	fc.doubtL.sync()
	fc.doubtR.sync()
	fc.enc.sync()
	fc.eol.sync() // 行末の印は、この結果をもとに描く
	fc.list.Refresh()
	fc.overview.Refresh()
	fc.updateHeader()
	fc.updateDetail()
	fc.updateStatus()
	fc.find.sync()
	fc.jump.sync()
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
		link := ""
		if f.IsLink {
			link = "リンク · " // 保存すると、リンク先のファイルが変わる
		}
		return fmt.Sprintf("%s%s  [%s%s · %s]", mark, f.Path, link, f.Format(), f.LineEnding())
	}
	fc.headL.SetText(head(fc.left, fc.leftDirty))
	fc.headR.SetText(head(fc.right, fc.rightDirty))
	setEnabled(fc.encL, fc.left.Loaded() && fc.left.Exists)
	setEnabled(fc.encR, fc.right.Loaded() && fc.right.Exists)
	setEnabled(fc.saveL, fc.leftDirty)
	setEnabled(fc.saveR, fc.rightDirty)
	setEnabled(fc.undoBtn, len(fc.undo) > 0)
	setEnabled(fc.redoBtn, len(fc.redo) > 0)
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
	n, others := len(fc.result.Blocks), fc.otherDiffs()
	switch {
	case fc.unreadable != "":
		fc.status.SetText(fc.unreadable)
	case n == 0 && len(others) > 0:
		fc.status.SetText(fmt.Sprintf("文字の差異はありません（%sに違いがあります）", strings.Join(others, "と")))
	case n == 0:
		fc.status.SetText("✓ 差異はありません")
	case fc.current < 0:
		fc.status.SetText(fmt.Sprintf("差異 - / %d", n))
	default:
		fc.status.SetText(fmt.Sprintf("差異 %d / %d", fc.current+1, n))
	}
}

// otherDiffs は、差異に数えない違いの種類を返す。
func (fc *fileCompare) otherDiffs() []string {
	var kinds []string
	if fc.enc.diff.Encoding {
		kinds = append(kinds, "文字コード")
	}
	if fc.enc.diff.BOM {
		kinds = append(kinds, "BOM")
	}
	if fc.eol.diff.Any() {
		kinds = append(kinds, "改行")
	}
	return kinds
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

// detail は、詳細ペインの片側に出す内容。
type detail struct {
	text string
	ok   bool // 行があるか
	hl   diff.Range
}

func (fc *fileCompare) updateDetail() {
	row, ok := fc.detailRow()
	if !ok {
		fc.showDetail(true, nil)
		fc.showDetail(false, nil)
		return
	}
	lt, lok, rt, rok := fc.texts(row)
	var hl, hr diff.Range
	if row.Kind == diff.Changed {
		hl, hr = diff.Inline(lt, rt)
	}
	fc.showDetail(true, &detail{lt, lok, hl})
	fc.showDetail(false, &detail{rt, rok, hr})
}

// showDetail は、内容が変わったときだけ描き直す。RichText は長い文字列に時間がかかり、入力が遅れるため。
func (fc *fileCompare) showDetail(left bool, d *detail) {
	rich, shown := pick(left, fc.detailL, fc.detailR), pick(left, &fc.shownL, &fc.shownR)
	if d == nil {
		*shown, rich.Segments = nil, nil
		rich.Refresh()
		return
	}
	if *shown != nil && **shown == *d {
		return
	}
	*shown = d
	rich.Segments = detailSegments(clipDetail(*d))
	rich.Refresh()
}

// clipDetail は、とても長い行を、違う部分のまわりだけに切り詰める。タブは表示用に展開する。
func clipDetail(d detail) (string, bool, diff.Range) {
	const limit, lead = 400, 100
	r := []rune(d.text)
	from, to := 0, len(r)
	if len(r) > limit {
		from = min(max(d.hl.Start-lead, 0), len(r)-limit)
		to = from + limit
	}
	head, tail := "", ""
	if from > 0 {
		head = "…"
	}
	if to < len(r) {
		tail = "…"
	}
	a, b := clampBetween(d.hl.Start, from, to), clampBetween(d.hl.End, from, to)
	pre, mid := head+expandTabs(string(r[from:a])), expandTabs(string(r[a:b]))
	start := edit.RuneLen(pre)
	return pre + mid + expandTabs(string(r[b:to])) + tail, d.ok, diff.Range{Start: start, End: start + edit.RuneLen(mid)}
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
	row := fc.result.Blocks[b].Rows.Start
	left := fc.caret.left
	fc.list.goalX = -1
	fc.placeCaret(caretAt(left, fc.list.posAt(left, row, 0)))
	fc.list.scrollToCaret()
	fc.current, fc.selected = b, row // この側に行が無い差異でも、差異のほうを選ぶ
	fc.list.ScrollTo(row)
	fc.refreshAll()
}

func (fc *fileCompare) next() {
	n := len(fc.result.Blocks)
	if n == 0 {
		return
	}
	b := fc.current + 1
	if fc.current < 0 && fc.selected >= 0 { // 差異の外にいるときは、カーソルより下で最初の差異
		b = sort.Search(n, func(i int) bool { return fc.result.Blocks[i].Rows.Start > fc.selected })
	}
	fc.goTo(min(b, n-1))
}

func (fc *fileCompare) prev() {
	n := len(fc.result.Blocks)
	if n == 0 {
		return
	}
	b := fc.current
	if b < 0 {
		b = n
		if fc.selected >= 0 {
			b = sort.Search(n, func(i int) bool { return fc.result.Blocks[i].Rows.Start > fc.selected })
		}
	}
	fc.goTo(max(b-1, 0))
}

func (fc *fileCompare) selectRow(id int) {
	if row, ok := fc.rowAt(id); !ok {
		fc.syncRow() // 最後の行より下をクリックした
	} else {
		fc.selected = min(id, len(fc.result.Rows)-1)
		if row.Block >= 0 {
			fc.current = row.Block
		}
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
	from, to := blk.Left, blk.Right
	if !toRight {
		from, to = to, from
	}
	src := fc.lines(toRight)[from.Start:from.End]
	// 離れたところにあるカーソルまで画面が戻らないように、コピーする差異へ動かしておく
	fc.placeCaret(caretAt(fc.caret.left, edit.Pos{Line: pick(fc.caret.left, blk.Left, blk.Right).Start}))
	fc.change(!toRight, to.Start, to.End, src, fc.caret, typeOther)
	// コピーした差異は消えるので、同じ番号 = 次の差異へ進む
	if n := len(fc.result.Blocks); n > 0 {
		fc.goTo(min(b, n-1))
	}
}

func (fc *fileCompare) copyAll(toRight bool) {
	if !fc.editable() || slices.Equal(fc.lines(true), fc.lines(false)) {
		return // 文字が同じなら、写すものは無い（改行コードはコピーでは変えない）
	}
	fc.change(!toRight, 0, len(fc.lines(!toRight)), fc.lines(toRight), fc.caret, typeOther)
}

// MARK: 保存

func (fc *fileCompare) file(left bool) *textfile.File {
	if left {
		return fc.left
	}
	return fc.right
}

func (fc *fileCompare) save(left bool) {
	fc.saved(left, fc.file(left).Save())
}

// saved は、保存した結果に合わせて画面を変える。保存できなかったときは、理由に合わせて、どうするかを選んでもらう。
func (fc *fileCompare) saved(left bool, err error) {
	switch {
	case errors.Is(err, textfile.ErrReadOnly):
		fc.askReadOnly(left)
	case errors.Is(err, textfile.ErrChangedOnDisk):
		fc.askChangedOnDisk(left)
	case errors.Is(err, textfile.ErrDoubtfulEncoding):
		fc.askEncoding(left)
	case err != nil && !errors.Is(err, fileattr.ErrACLLost):
		dialog.ShowError(err, fc.win)
	default:
		if err != nil { // 中身は保存できている
			dialog.ShowError(err, fc.win)
		}
		fc.markSynced(left)
		fc.updateHeader()
	}
}

// askChangedOnDisk は、開いたあとに別のアプリが変更したファイルをどう保存するかを選んでもらう。
func (fc *fileCompare) askChangedOnDisk(left bool) {
	msg := widget.NewLabel(filepath.Base(fc.file(left).Path) + " は、開いたあとに別のアプリで変更されています。まだ保存していません。\n\n" +
		"・別ファイルに保存: この画面の内容を新しいファイルに保存します。元のファイルは変わりません。\n" +
		"・変更後の内容を読み込む: この画面の内容を置き換えます。「元に戻す」で戻せます。\n" +
		"・上書き保存: 別のアプリの変更は失われます。")
	fc.choose("ファイルが変更されています", msg, left,
		choice{"キャンセル", widget.MediumImportance, func() {}},
		choice{"上書き保存", widget.DangerImportance, func() { fc.overwrite(left) }},
		choice{"変更後の内容を読み込む", widget.MediumImportance, func() { fc.loadFromDisk(left) }},
		choice{"別ファイルに保存", widget.HighImportance, func() { fc.saveCopy(left) }},
	)
}

func (fc *fileCompare) overwrite(left bool) {
	fc.saved(left, fc.file(left).Overwrite())
}

// askReadOnly は、書き込みが禁止されているファイルの代わりに、別のファイルに保存するかを選んでもらう。
func (fc *fileCompare) askReadOnly(left bool) {
	msg := widget.NewLabel(filepath.Base(fc.file(left).Path) + " は、書き込みが禁止されています。まだ保存していません。\n\n" +
		"・別ファイルに保存: この画面の内容を新しいファイルに保存します。元のファイルは変わりません。\n" +
		"・元のファイルに保存したいとき: 「キャンセル」を押し、Finder の「情報を見る」でロックを外すか、\n" +
		"　アクセス権を「読み/書き」に変えてから、もう一度保存してください。")
	fc.choose("書き込みが禁止されています", msg, left,
		choice{"キャンセル", widget.MediumImportance, func() {}},
		choice{"別ファイルに保存", widget.HighImportance, func() { fc.saveCopy(left) }},
	)
}

// loadFromDisk は片側だけを読み込み直す。反対側の未保存の変更はそのまま残し、
// 置き換える前の内容には「元に戻す」で戻れるようにする。
func (fc *fileCompare) loadFromDisk(left bool) {
	f, err := fc.load(left)
	if err != nil {
		dialog.ShowError(err, fc.win) // 読めないときは、画面の内容を残す
		return
	}
	old := fc.file(left)
	c := change{
		left: left, old: old.Chunk(0, len(old.Lines)), new: f.Chunk(0, len(f.Lines)),
		oldNL: old.TrailingNewline, newNL: f.TrailingNewline,
		oldRev: fc.side(left).rev, newRev: fc.newRev(),
		before: fc.caret, after: fc.caret,
	}
	*pick(left, &fc.left, &fc.right) = f
	fc.push(c)
	fc.markSynced(left)
	fc.recompute()
	fc.current = -1
	fc.setCaret(fc.caret)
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
