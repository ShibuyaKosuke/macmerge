package ui

import (
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
)

// 差分表示の色（ライト／ダークどちらでも見えるよう半透明）
var (
	colChanged    = color.NRGBA{R: 255, G: 214, B: 0, A: 70}
	colChangedCur = color.NRGBA{R: 255, G: 214, B: 0, A: 150}
	colMissing    = color.NRGBA{R: 128, G: 128, B: 128, A: 45}
	colMissingCur = color.NRGBA{R: 128, G: 128, B: 128, A: 100}
	colInline     = color.NRGBA{R: 255, G: 128, B: 0, A: 150}
	colMarker     = color.NRGBA{R: 255, G: 200, B: 0, A: 255}
	colFound      = color.NRGBA{R: 0, G: 170, B: 110, A: 80}
	colFoundEdge  = color.NRGBA{R: 0, G: 140, B: 90, A: 255}
	colMarkerCur  = color.NRGBA{R: 255, G: 110, B: 0, A: 255}
)

var monoStyle = fyne.TextStyle{Monospace: true}

func themeColor(name fyne.ThemeColorName) color.Color {
	s := fyne.CurrentApp().Settings()
	return s.Theme().Color(name, s.ThemeVariant())
}

func textSize() float32 { return theme.TextSize() }

func measure(s string) fyne.Size { return fyne.MeasureText(s, textSize(), monoStyle) }

// redrawSoon は o をもう一度描く。ウィンドウが出る途中の描画は捨てられることがあるため。
func redrawSoon(o fyne.CanvasObject) {
	fyne.NewAnimation(200*time.Millisecond, func(done float32) {
		if done == 1 {
			o.Refresh()
		}
	}).Start()
}

// addShortcut はウィンドウにキーボードショートカットを登録する。
func addShortcut(w fyne.Window, key fyne.KeyName, mod fyne.KeyModifier, f func()) {
	w.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: key, Modifier: mod}, func(fyne.Shortcut) { f() })
}
