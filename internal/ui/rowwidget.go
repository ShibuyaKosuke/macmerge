package ui

import (
	"image/color"
	"strconv"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/diff"
	"github.com/ShibuyaKosuke/macmerge/internal/edit"
)

const gutterWidth float32 = 60

// rowWidget は差分リストの 1 行（左ペイン・中央のマージボタン・右ペイン）。
// 左右を 1 行にまとめて描くので、スクロールは自動的に同期する。
type rowWidget struct {
	widget.BaseWidget
	fc      *fileCompare
	row     int
	toRight *gutterButton
	toLeft  *gutterButton
}

// gutterButton は中央のマージボタン。文字の上とは違い、マウスカーソルを矢印のままにする。
type gutterButton struct{ widget.Button }

func newGutterButton(icon fyne.Resource, f func()) *gutterButton {
	b := &gutterButton{widget.Button{Icon: icon, Importance: widget.LowImportance, OnTapped: f}}
	b.ExtendBaseWidget(b)
	return b
}

func (*gutterButton) Cursor() desktop.Cursor { return desktop.DefaultCursor }

func newRowWidget(fc *fileCompare) *rowWidget {
	r := &rowWidget{fc: fc, row: -1}
	r.toRight = newGutterButton(theme.NavigateNextIcon(), func() { r.copy(true) })
	r.toLeft = newGutterButton(theme.NavigateBackIcon(), func() { r.copy(false) })
	r.ExtendBaseWidget(r)
	return r
}

func (r *rowWidget) setRow(id int) {
	r.row = id
	r.Refresh()
}

func (r *rowWidget) copy(toRight bool) {
	if r.row >= 0 && r.row < len(r.fc.result.Rows) {
		r.fc.commitComposing()
		if r.row < len(r.fc.result.Rows) {
			r.fc.copyBlock(r.fc.result.Rows[r.row].Block, toRight)
		}
	}
}

// マウス操作は、行をまたいで選択できるように、一覧のほうで処理する。
func (r *rowWidget) MouseDown(ev *desktop.MouseEvent) { r.fc.list.mouseDown(ev) }
func (r *rowWidget) MouseUp(*desktop.MouseEvent)      {}
func (r *rowWidget) Dragged(ev *fyne.DragEvent)       { r.fc.list.dragged(ev) }
func (r *rowWidget) DragEnd()                         {}
func (r *rowWidget) Scrolled(ev *fyne.ScrollEvent)    { r.fc.list.scrolled(ev) }
func (r *rowWidget) Cursor() desktop.Cursor           { return desktop.TextCursor }

// 片側ペインの描画オブジェクト
type sideObjs struct {
	bg, hl *canvas.Rectangle
	num    *canvas.Text
	text   *canvas.Text
	marks  []*canvas.Rectangle // 検索で見つかったところ（足りなくなったら増やす）
	sel    *canvas.Rectangle   // 選択範囲
	under  *canvas.Rectangle   // 変換中の文字列の下線
	caret  *canvas.Rectangle
	tagBox *canvas.Rectangle // 行末の改行コードの印
	tag    *canvas.Text
}

func newSide() sideObjs {
	t := func() *canvas.Text {
		c := canvas.NewText("", color.Black)
		c.TextStyle = monoStyle
		return c
	}
	s := sideObjs{
		bg:  canvas.NewRectangle(color.Transparent),
		hl:  canvas.NewRectangle(colInline),
		num: t(), text: t(),
		sel:   canvas.NewRectangle(color.Transparent),
		under: canvas.NewRectangle(color.Transparent),
		caret: canvas.NewRectangle(color.Transparent),

		tagBox: canvas.NewRectangle(color.Transparent), tag: t(),
	}
	s.tagBox.StrokeWidth, s.tagBox.CornerRadius = 1, 3
	s.tag.Alignment = fyne.TextAlignCenter
	s.num.Alignment = fyne.TextAlignTrailing
	return s
}

func (s *sideObjs) objects() []fyne.CanvasObject {
	objs := []fyne.CanvasObject{s.bg, s.hl}
	for _, m := range s.marks {
		objs = append(objs, m)
	}
	return append(objs, s.sel, s.num, s.text, s.tagBox, s.tag, s.under, s.caret)
}

type rowRenderer struct {
	w           *rowWidget
	left, right sideObjs
	objs        []fyne.CanvasObject
}

func (r *rowWidget) CreateRenderer() fyne.WidgetRenderer {
	rr := &rowRenderer{w: r, left: newSide(), right: newSide()}
	rr.collect()
	return rr
}

func (rr *rowRenderer) collect() {
	rr.objs = append(rr.left.objects(), rr.right.objects()...)
	rr.objs = append(rr.objs, rr.w.toRight, rr.w.toLeft)
}

func rowHeight() float32 { return measure("Mg").Height + 4 }

func (rr *rowRenderer) MinSize() fyne.Size           { return fyne.NewSize(300, rowHeight()) }
func (rr *rowRenderer) Objects() []fyne.CanvasObject { return rr.objs }
func (rr *rowRenderer) Destroy()                     {}

func (rr *rowRenderer) Refresh() {
	rr.Layout(rr.w.Size())
	for _, o := range rr.objs {
		o.Refresh()
	}
}

func (rr *rowRenderer) Layout(size fyne.Size) {
	fc := rr.w.fc
	id := rr.w.row
	row, ok := fc.rowAt(id)
	if !ok {
		for _, o := range rr.objs {
			o.Hide()
		}
		return
	}
	for _, o := range rr.objs {
		o.Show()
	}

	lt, lok, rt, rok := fc.texts(row)
	var hl, hr diff.Range
	if row.Kind == diff.Changed {
		hl, hr = diff.Inline(lt, rt)
	}
	isCur := row.Block >= 0 && row.Block == fc.current

	pw := (size.Width - gutterWidth) / 2
	rr.layoutSide(&rr.left, true, 0, pw, size.Height, row.Left, lt, hl, background(row.Kind, lok, isCur))
	rr.layoutSide(&rr.right, false, pw+gutterWidth, pw, size.Height, row.Right, rt, hr, background(row.Kind, rok, isCur))

	// 差異ブロックの先頭行にだけマージボタンを出す
	first := row.Block >= 0 && fc.result.Blocks[row.Block].Rows.Start == id
	bw := (gutterWidth - 6) / 2
	for i, b := range []*gutterButton{rr.w.toRight, rr.w.toLeft} {
		if !first {
			b.Hide()
			continue
		}
		b.Resize(fyne.NewSize(bw, size.Height))
		b.Move(fyne.NewPos(pw+2+float32(i)*(bw+2), 0))
	}
}

func background(k diff.Kind, present, current bool) color.Color {
	switch {
	case k == diff.Equal:
		return color.Transparent
	case !present && current:
		return colMissingCur
	case !present:
		return colMissing // 相手側にしかない行
	case current:
		return colChangedCur
	default:
		return colChanged // 違いのある行
	}
}

// numberWidth は、行番号とその右のすき間の幅。
func numberWidth() float32 { return measure("000000").Width + 10 }

func (rr *rowRenderer) layoutSide(s *sideObjs, left bool, x, w, h float32, line int, text string, hl diff.Range, bg color.Color) {
	fc, e := rr.w.fc, rr.w.fc.list
	present := line >= 0
	s.bg.FillColor = bg
	if rr.w.row == max(fc.selected, 0) && bg == color.Transparent && fc.editable() {
		s.bg.FillColor = themeColor(theme.ColorNameHover) // カーソルのある行
	}
	s.bg.Move(fyne.NewPos(x, 0))
	s.bg.Resize(fyne.NewSize(w, h))

	textH := measure("M").Height
	y := (h - textH) / 2

	s.num.Color = themeColor(theme.ColorNamePlaceHolder)
	s.num.TextSize = textSize()
	s.num.Text = ""
	if present {
		s.num.Text = strconv.Itoa(line + 1)
	}
	s.num.Move(fyne.NewPos(x, y))
	s.num.Resize(fyne.NewSize(numberWidth()-10, textH))

	tx := x + numberWidth()
	avail := x + w - tx - 4
	c := fc.caret
	hasCaret := fc.editable() && left == c.left &&
		(present && line == c.pos.Line || len(fc.lines(left)) == 0 && rr.w.row == 0)

	// 変換中の文字列は、カーソルの位置に差し込んで見せる
	composing := pick(hasCaret, e.composing, "")
	under, col := diff.Range{}, c.pos.Col
	if composing != "" {
		r := []rune(text)
		n := edit.RuneLen(composing)
		text = string(r[:col]) + composing + string(r[col:])
		under = diff.Range{Start: col, End: col + n}
		col += n
		hl = diff.Range{}
	}

	l := e.layouts.line(text)
	i, j := l.visible(e.hscroll, avail)
	end := ""
	if j < len(l.x)-1 { // 右に続きがある
		end = "…"
		i, j = l.visible(e.hscroll, avail-measure(end).Width)
	}
	// 行の中の範囲 [from, to) を、画面に見えている部分の横位置に直す
	span := func(from, to int) (float32, float32) {
		a, b := clampBetween(l.index(from), i, j), clampBetween(l.index(to), i, j)
		return tx + l.x[a] - e.hscroll, l.x[b] - l.x[a]
	}
	box := func(r *canvas.Rectangle, col color.Color, x, y, w, h float32) {
		if w <= 0 {
			r.Hide()
			return
		}
		r.FillColor = col
		r.Move(fyne.NewPos(x, y))
		r.Resize(fyne.NewSize(w, h))
	}

	s.text.Color = themeColor(theme.ColorNameForeground)
	s.text.TextSize = textSize()
	s.text.Text = blank + l.text(i, j) + end
	s.text.Move(fyne.NewPos(tx+l.x[i]-e.hscroll-measure(blank).Width, y))
	s.text.Resize(s.text.MinSize())

	hx, hw := span(hl.Start, hl.End)
	box(s.hl, colInline, hx, 1, hw, h-2)

	var found []edit.Match
	if present && left == c.left && composing == "" {
		found = fc.find.matches(text)
	}
	rr.layoutMarks(s, found, func(m edit.Match, mark *canvas.Rectangle) bool {
		if a := l.index(m.From.Col); a >= j && a > i || l.index(m.To.Col) < i {
			return false // 見えていないところにある
		}
		x, w := span(m.From.Col, m.To.Col)
		if m.Empty() {
			w = 2 // 正規表現の ^ など、幅の無い一致
		}
		box(mark, colFound, x, 1, w, h-2)
		return w > 0
	})

	var sx, sw float32
	if from, to := c.selection(); left == c.left && from != to && present && line >= from.Line && line <= to.Line && composing == "" {
		first, last := 0, len(l.runes)
		if line == from.Line {
			first = from.Col
		}
		if line == to.Line {
			last = to.Col
		}
		sx, sw = span(first, last)
		if line < to.Line && end == "" {
			sw += measure("0").Width / 2 // 改行も選択していることを示す
		}
	}
	box(s.sel, themeColor(theme.ColorNameSelection), sx, 0, sw, h)

	ux, uw := span(under.Start, under.End)
	box(s.under, themeColor(theme.ColorNameForeground), ux, h-2, uw, 1)

	cx := l.colX(col) - e.hscroll
	show := hasCaret && e.focused && cx >= -1 && cx <= avail+2
	box(s.caret, themeColor(theme.ColorNameForeground), tx+cx-1, 0, pick[float32](show, 2, 0), h)

	s.layoutTag(fc.eol.tag(rr.w.row, left), tx, l.width()-e.hscroll, avail, h, pick(show, cx, -1))
}

// layoutTag は、改行コードの印を文字のすぐ後ろに置く。長い行では、見落とさないように右端に重ねる。
// caretX は文字カーソルの横位置（無ければ負）。印がカーソルに重なるときは、入力の邪魔なので出さない。
func (s *sideObjs) layoutTag(tag string, x, textEnd, avail, h, caretX float32) {
	const gap = 6
	size := textSize() * 0.75
	w := fyne.MeasureText(tag, size, monoStyle).Width + 8
	at := max(min(textEnd+gap, avail-w), 0)
	if tag == "" || caretX > at-2 {
		s.tagBox.Hide()
		s.tag.Hide()
		return
	}
	s.tag.Text, s.tag.TextSize, s.tag.Color = tag, size, themeColor(theme.ColorNameForeground)
	s.tagBox.FillColor, s.tagBox.StrokeColor = themeColor(theme.ColorNameBackground), themeColor(theme.ColorNamePrimary)
	th := s.tag.MinSize().Height
	s.tagBox.Move(fyne.NewPos(x+at, (h-th)/2))
	s.tagBox.Resize(fyne.NewSize(w, th))
	s.tag.Move(fyne.NewPos(x+at, (h-th)/2))
	s.tag.Resize(fyne.NewSize(w, th))
}

// layoutMarks は、見つかったところに印を置く。place は、見えないところの印なら false を返す。
func (rr *rowRenderer) layoutMarks(s *sideObjs, found []edit.Match, place func(edit.Match, *canvas.Rectangle) bool) {
	n, grown := 0, false
	for _, m := range found {
		if n == len(s.marks) {
			r := canvas.NewRectangle(colFound)
			r.StrokeColor, r.StrokeWidth, r.CornerRadius = colFoundEdge, 1, 2
			s.marks = append(s.marks, r)
			grown = true
		}
		if place(m, s.marks[n]) {
			s.marks[n].Show()
			n++
		}
	}
	for _, r := range s.marks[n:] {
		r.Hide()
	}
	if grown {
		rr.collect()
	}
}

func clampBetween(v, lo, hi int) int { return max(lo, min(v, hi)) }

func clamp(v, hi int) int {
	if v < 0 {
		return 0
	}
	if v > hi {
		return hi
	}
	return v
}
