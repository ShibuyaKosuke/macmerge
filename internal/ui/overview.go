package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// overviewBar は右端の差異マップ。クリックした位置の差異へジャンプする。
type overviewBar struct {
	widget.BaseWidget
	fc *fileCompare
}

func newOverviewBar(fc *fileCompare) *overviewBar {
	o := &overviewBar{fc: fc}
	o.ExtendBaseWidget(o)
	return o
}

func (o *overviewBar) Tapped(e *fyne.PointEvent) {
	total := len(o.fc.result.Rows)
	h := o.Size().Height
	if total == 0 || h <= 0 {
		return
	}
	o.fc.list.commitComposing()
	o.fc.jumpNear(int(e.Position.Y / h * float32(total)))
}

func (o *overviewBar) CreateRenderer() fyne.WidgetRenderer {
	return &overviewRenderer{o: o, bg: canvas.NewRectangle(themeColor(theme.ColorNameInputBackground))}
}

type overviewRenderer struct {
	o     *overviewBar
	bg    *canvas.Rectangle
	marks []*canvas.Rectangle
}

func (r *overviewRenderer) MinSize() fyne.Size { return fyne.NewSize(14, 20) }
func (r *overviewRenderer) Destroy()           {}

func (r *overviewRenderer) Objects() []fyne.CanvasObject {
	objs := []fyne.CanvasObject{r.bg}
	for _, m := range r.marks {
		objs = append(objs, m)
	}
	return objs
}

func (r *overviewRenderer) Layout(size fyne.Size) {
	r.bg.Resize(size)
	fc := r.o.fc
	total := float32(max(len(fc.result.Rows), 1))
	for i, b := range fc.result.Blocks {
		if i >= len(r.marks) {
			break
		}
		y := float32(b.Rows.Start) / total * size.Height
		h := max(2, float32(b.Rows.Len())/total*size.Height)
		m := r.marks[i]
		m.Move(fyne.NewPos(2, y))
		m.Resize(fyne.NewSize(size.Width-4, h))
	}
}

func (r *overviewRenderer) Refresh() {
	fc := r.o.fc
	for len(r.marks) < len(fc.result.Blocks) {
		r.marks = append(r.marks, canvas.NewRectangle(colMarker))
	}
	r.marks = r.marks[:len(fc.result.Blocks)]
	for i, m := range r.marks {
		if i == fc.current {
			m.FillColor = colMarkerCur
		} else {
			m.FillColor = colMarker
		}
	}
	r.bg.FillColor = themeColor(theme.ColorNameInputBackground)
	r.Layout(r.o.Size())
	canvas.Refresh(r.o)
}
