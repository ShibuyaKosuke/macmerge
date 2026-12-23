package ui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/edit"
	"github.com/ShibuyaKosuke/macmerge/internal/textfile"
)

// eolBar は、左右の改行の違いを知らせる 1 行。違いがあるときだけ出す。
//
// 改行コードは全部の行で違うことが多く、差異に数えると文字の違いが埋もれる。
// そのため差異とは別にここで知らせ、行ごとの印は、どちらかが混在しているときだけ付ける。
type eolBar struct {
	fc      *fileCompare
	diff    textfile.EOLDiff
	box     *fyne.Container
	label   *widget.Label
	nextBtn *widget.Button
}

func newEOLBar(fc *fileCompare, do func(func()) func()) *eolBar {
	b := &eolBar{fc: fc, label: widget.NewLabel("")}
	b.label.Truncation = fyne.TextTruncateEllipsis
	b.nextBtn = widget.NewButtonWithIcon("次の行へ", theme.MoveDownIcon(), do(b.next))
	b.box = container.NewBorder(nil, nil,
		widget.NewIcon(theme.WarningIcon()),
		container.NewHBox(
			b.nextBtn,
			widget.NewButton("右の改行を左に合わせる", do(func() { b.align(true) })),
			widget.NewButton("左の改行を右に合わせる", do(func() { b.align(false) })),
		),
		b.label)
	b.box.Hide()
	return b
}

// sync は、今の内容に合わせて表示を更新する。
func (b *eolBar) sync() {
	b.diff = textfile.EOLDiff{}
	if b.fc.editable() {
		b.diff = textfile.CompareEOL(b.fc.left, b.fc.right, b.fc.result.Rows)
	}
	shown := b.box.Visible()
	if b.diff.Any() {
		b.label.SetText(b.message())
		setVisible(b.nextBtn, b.diff.PerLine())
	}
	setVisible(b.box, b.diff.Any())
	// ウィンドウを開く前は、一覧がまだ最小の大きさで、縮める余地が無い。開くときに並ぶので何もしない
	list := b.fc.list
	if shown != b.diff.Any() && list.Size().Height > list.MinSize().Height+b.box.MinSize().Height {
		b.fc.win.Content().Refresh() // この 1 行の分だけ、一覧の位置を変える
		list.scrollToCaret()
	}
}

func setVisible(o fyne.CanvasObject, on bool) {
	if on {
		o.Show()
	} else {
		o.Hide()
	}
}

func (b *eolBar) message() string {
	d, msg := b.diff, ""
	switch {
	case d.PerLine():
		msg = fmt.Sprintf("改行コードが %d 行で違います（左は %s、右は %s）。", d.Lines, d.Left, d.Right)
	case d.Lines > 0:
		msg = fmt.Sprintf("改行コードが違います（左は %s、右は %s）。", d.Left, d.Right)
	}
	if d.Final {
		msg += fmt.Sprintf("最後の改行は%sにだけあります。", pick(b.fc.left.TrailingNewline, "左", "右"))
	}
	return msg
}

// tag は、表示行 id の行末に出す印を返す（出さないときは空）。
func (b *eolBar) tag(id int, left bool) string {
	fc := b.fc
	if !b.diff.PerLine() || id >= len(fc.result.Rows) {
		return ""
	}
	row := fc.result.Rows[id]
	if !textfile.EOLDiffers(fc.left, fc.right, row) {
		return ""
	}
	return fc.file(left).EOLAt(pick(left, row.Left, row.Right)).String()
}

// next は、改行コードが違う次の行へ移る。最後まで来たら先頭に戻る。
func (b *eolBar) next() {
	fc, rows := b.fc, b.fc.result.Rows
	for i := range rows {
		row := rows[(max(fc.selected, -1)+1+i)%len(rows)]
		if textfile.EOLDiffers(fc.left, fc.right, row) {
			fc.list.goalX = -1
			fc.setCaret(caretAt(fc.caret.left, edit.Pos{Line: pick(fc.caret.left, row.Left, row.Right)}))
			return
		}
	}
}

// align は、片側の改行だけを反対側に合わせる（文字は変えない）。最後の行の改行の有無も合わせる。
func (b *eolBar) align(toRight bool) {
	fc := b.fc
	if !fc.editable() || !b.diff.Any() {
		return
	}
	src, dst := fc.file(toRight), fc.file(!toRight)
	pair := make([]int, len(dst.Lines))
	for i := range pair {
		pair[i] = -1
	}
	for _, r := range fc.result.Rows {
		s, d := pick(toRight, r.Left, r.Right), pick(toRight, r.Right, r.Left)
		if d >= 0 {
			pair[d] = s
		}
	}
	to := dst.ChunkWithEOLOf(src, pair)
	c := change{
		left: !toRight, new: to, old: dst.Replace(0, len(dst.Lines), to),
		oldNL: dst.TrailingNewline, newNL: src.TrailingNewline,
		oldRev: fc.side(!toRight).rev, newRev: fc.newRev(),
		before: fc.caret, after: fc.caret,
	}
	dst.TrailingNewline = src.TrailingNewline
	fc.push(c)
	fc.refreshAll() // 文字は変わらないので、比較し直さなくてよい
}
