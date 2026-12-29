package ui

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"golang.org/x/text/width"

	"github.com/ShibuyaKosuke/macmerge/internal/edit"
)

// gotoBar は行番号への移動の欄。左右で行番号が違うので、どちらの行番号かを選べる（WinMerge と同じ）。
type gotoBar struct {
	fc      *fileCompare
	box     *fyne.Container
	sideBtn *widget.Button
	number  *findEntry
	goBtn   *widget.Button
	label   *widget.Label

	left      bool // どちらの行番号か
	caretLeft bool // 最後に確かめたときに、カーソルのあった側
}

func newGotoBar(fc *fileCompare) *gotoBar {
	b := &gotoBar{fc: fc, left: true, label: widget.NewLabel("")}
	b.number = newFindEntry(fc)
	b.number.SetPlaceHolder("行番号")
	b.number.changed = b.sync
	b.number.submit = func(bool) { b.jump() }
	b.number.escape = b.close

	b.sideBtn = widget.NewButton("", func() {
		fc.commitComposing()
		b.left = !b.left
		b.sync()
		fc.win.Canvas().Focus(b.number)
	})
	b.goBtn = widget.NewButton("移動", func() {
		fc.commitComposing()
		b.jump()
	})
	b.label.Truncation = fyne.TextTruncateEllipsis
	room := canvas.NewRectangle(color.Transparent) // 番号が隠れない幅を取る
	room.SetMinSize(fyne.NewSize(120, 0))
	b.box = container.NewBorder(nil, nil,
		container.NewHBox(b.sideBtn, container.NewStack(room, b.number), b.goBtn),
		widget.NewButtonWithIcon("", theme.CancelIcon(), b.close),
		b.label)
	b.box.Hide()
	return b
}

// open は欄を出す。カーソルのある側の、今の行番号を入れておく。
func (b *gotoBar) open() {
	fc := b.fc
	if !fc.editable() {
		return
	}
	fc.commitComposing()
	b.left, b.caretLeft = fc.caret.left, fc.caret.left
	if !b.box.Visible() {
		b.box.Show()
		fc.win.Content().Refresh() // 欄の分だけ、一覧を下げる
	}
	b.number.SetText(strconv.Itoa(fc.caret.pos.Line + 1))
	b.sync()
	fc.win.Canvas().Focus(b.number)
	b.number.selectAll() // 打つと入れ替わる
}

func (b *gotoBar) close() {
	if !b.box.Visible() {
		return
	}
	fc := b.fc
	fc.commitComposing()
	b.box.Hide()
	fc.win.Content().Refresh()
	fc.win.Canvas().Focus(fc.list)
}

// line は、入力された行番号を、その側にある行（0 から数える）に直す。ファイルの外の番号は、一番近い行にする。
// ok は移動できるか、clamped は番号がファイルの外だったか。
func (b *gotoBar) line() (n int, clamped, ok bool) {
	last := len(b.fc.lines(b.left)) - 1
	s := width.Narrow.String(strings.TrimSpace(b.number.value())) // 日本語入力のままの「１２」も受け付ける
	if last < 0 || s == "" || strings.Trim(s, "0123456789") != "" {
		return 0, false, false
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return last, true, true // 桁が多すぎる
	}
	n--
	return clamp(n, last), n < 0 || n > last, true
}

// jump は、入力された行番号へ移って欄を閉じる。移動できないときは、理由を出したまま残す。
func (b *gotoBar) jump() {
	fc := b.fc
	if !fc.editable() {
		return
	}
	n, _, ok := b.line()
	if !ok {
		fc.win.Canvas().Focus(b.number)
		b.number.selectAll()
		return
	}
	b.close()
	fc.list.goalX = -1
	c := caretAt(b.left, edit.Pos{Line: n})
	fc.placeCaret(c)
	fc.syncRow()
	fc.list.centerRow(fc.selected)
	fc.setCaret(c)
}

// sync は、カーソルのある側や内容が変わったあとに、欄の表示を合わせる。
func (b *gotoBar) sync() {
	fc := b.fc
	if !b.box.Visible() {
		return
	}
	if !fc.editable() {
		b.close()
		return
	}
	if b.caretLeft != fc.caret.left { // 反対側をクリックしたら、そちらの行番号にする
		b.left, b.caretLeft = fc.caret.left, fc.caret.left
	}
	b.sideBtn.SetText(pick(b.left, "左の行番号", "右の行番号"))
	b.label.SetText(b.describe())
}

func (b *gotoBar) describe() string {
	total := len(b.fc.lines(b.left))
	n, clamped, ok := b.line()
	switch {
	case total == 0:
		return pick(b.left, "左", "右") + "には行がありません"
	case !ok:
		return fmt.Sprintf("1 から %d の数字を入れてください", total)
	case clamped:
		return fmt.Sprintf("番号は 1 から %d までなので、%d 行目へ移ります", total, n+1)
	default:
		return fmt.Sprintf("全 %d 行", total)
	}
}
