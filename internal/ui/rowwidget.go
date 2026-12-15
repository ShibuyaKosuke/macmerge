package ui

import (
	"image/color"
	"strconv"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/diff"
)

const gutterWidth float32 = 60

// rowWidget は差分リストの 1 行（左ペイン・中央のマージボタン・右ペイン）。
// 左右を 1 行にまとめて描くので、スクロールは自動的に同期する。
type rowWidget struct {
	widget.BaseWidget
	fc      *fileCompare
	row     int
	toRight *widget.Button
	toLeft  *widget.Button
}

func newRowWidget(fc *fileCompare) *rowWidget {
	r := &rowWidget{fc: fc, row: -1}
	r.toRight = widget.NewButtonWithIcon("", theme.NavigateNextIcon(), func() { r.copy(true) })
	r.toLeft = widget.NewButtonWithIcon("", theme.NavigateBackIcon(), func() { r.copy(false) })
	r.toRight.Importance = widget.LowImportance
	r.toLeft.Importance = widget.LowImportance
	r.ExtendBaseWidget(r)
	return r
}

func (r *rowWidget) setRow(id int) {
	r.row = id
	r.Refresh()
}

func (r *rowWidget) copy(toRight bool) {
	if r.row >= 0 && r.row < len(r.fc.result.Rows) {
		r.fc.copyBlock(r.fc.result.Rows[r.row].Block, toRight)
	}
}

// 片側ペインの描画オブジェクト
type sideObjs struct {
	bg, hl         *canvas.Rectangle
	num            *canvas.Text
	pre, mid, post *canvas.Text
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
		num: t(), pre: t(), mid: t(), post: t(),
	}
	s.num.Alignment = fyne.TextAlignTrailing
	return s
}

func (s *sideObjs) objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{s.bg, s.hl, s.num, s.pre, s.mid, s.post}
}

type rowRenderer struct {
	w           *rowWidget
	left, right sideObjs
	objs        []fyne.CanvasObject
}

func (r *rowWidget) CreateRenderer() fyne.WidgetRenderer {
	rr := &rowRenderer{w: r, left: newSide(), right: newSide()}
	rr.objs = append(rr.objs, rr.left.objects()...)
	rr.objs = append(rr.objs, rr.right.objects()...)
	rr.objs = append(rr.objs, r.toRight, r.toLeft)
	return rr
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
	if id < 0 || id >= len(fc.result.Rows) {
		for _, o := range rr.objs {
			o.Hide()
		}
		return
	}
	for _, o := range rr.objs {
		o.Show()
	}

	row := fc.result.Rows[id]
	lt, lok, rt, rok := fc.texts(row)
	lt, rt = expandTabs(lt), expandTabs(rt)
	var hl, hr diff.Range
	if row.Kind == diff.Changed {
		hl, hr = diff.Inline(lt, rt)
	}
	isCur := row.Block >= 0 && row.Block == fc.current

	pw := (size.Width - gutterWidth) / 2
	rr.layoutSide(&rr.left, 0, pw, size.Height, row.Left, lt, lok, hl, background(row.Kind, lok, isCur))
	rr.layoutSide(&rr.right, pw+gutterWidth, pw, size.Height, row.Right, rt, rok, hr, background(row.Kind, rok, isCur))

	// 差異ブロックの先頭行にだけマージボタンを出す
	first := row.Block >= 0 && fc.result.Blocks[row.Block].Rows.Start == id
	bw := (gutterWidth - 6) / 2
	for i, b := range []*widget.Button{rr.w.toRight, rr.w.toLeft} {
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

func (rr *rowRenderer) layoutSide(s *sideObjs, x, w, h float32, lineIdx int, text string, ok bool, hl diff.Range, bg color.Color) {
	fg := themeColor(theme.ColorNameForeground)
	s.bg.FillColor = bg
	s.bg.Move(fyne.NewPos(x, 0))
	s.bg.Resize(fyne.NewSize(w, h))

	textH := measure("M").Height
	y := (h - textH) / 2
	numW := measure("000000").Width

	s.num.Color = themeColor(theme.ColorNamePlaceHolder)
	s.num.Text = ""
	if ok {
		s.num.Text = strconv.Itoa(lineIdx + 1)
	}
	s.num.Move(fyne.NewPos(x, y))
	s.num.Resize(fyne.NewSize(numW, textH))

	tx := x + numW + 10
	avail := x + w - tx - 4
	runes := []rune(text)
	if !ok {
		runes = nil
	}
	vis, truncated := fitRunes(runes, avail)

	start, end := clamp(hl.Start, len(vis)), clamp(hl.End, len(vis))
	if end < start {
		end = start
	}
	pre, mid, post := string(vis[:start]), string(vis[start:end]), string(vis[end:])
	if truncated {
		post += "…"
	}

	preW, midW := measure(pre).Width, measure(mid).Width
	for _, t := range []*canvas.Text{s.pre, s.mid, s.post} {
		t.Color = fg
		t.TextSize = textSize()
	}
	s.num.TextSize = textSize()
	s.pre.Text, s.mid.Text, s.post.Text = pre, mid, post
	s.pre.Move(fyne.NewPos(tx, y))
	s.mid.Move(fyne.NewPos(tx+preW, y))
	s.post.Move(fyne.NewPos(tx+preW+midW, y))
	for _, t := range []*canvas.Text{s.pre, s.mid, s.post} {
		t.Resize(t.MinSize())
	}

	if midW > 0 {
		s.hl.Move(fyne.NewPos(tx+preW, 1))
		s.hl.Resize(fyne.NewSize(midW, h-2))
	} else {
		s.hl.Hide()
	}
}

func clamp(v, hi int) int {
	if v < 0 {
		return 0
	}
	if v > hi {
		return hi
	}
	return v
}

// fitRunes は幅 avail に収まるよう文字列を切り詰める（末尾に … を付ける前提）。
func fitRunes(r []rune, avail float32) ([]rune, bool) {
	if len(r) == 0 || measure(string(r)).Width <= avail {
		return r, false
	}
	full := measure(string(r)).Width
	n := int(float32(len(r)) * avail / full)
	if n > len(r) {
		n = len(r)
	}
	for n > 0 && measure(string(r[:n])+"…").Width > avail {
		n--
	}
	return r[:n], true
}
