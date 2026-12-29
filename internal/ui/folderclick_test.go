package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/folder"
)

// openClickTest は、n 個の違うファイルがあるフォルダ比較を表示した状態にする。
func openClickTest(t *testing.T, n int) *folderCompare {
	t.Helper()
	left, right := t.TempDir(), t.TempDir()
	for i := range n {
		name := fmt.Sprintf("f%02d.txt", i)
		for dir, s := range map[string]string{left: "L\n", right: "R\n"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	app := test.NewTempApp(t)
	app.Settings().SetTheme(theme.DefaultTheme())
	fv := &folderCompare{app: app, left: left, right: right, selected: -1}
	fv.win = app.NewWindow("test")
	fv.build()
	fv.items, fv.err = folder.Compare(left, right)
	fv.applyFilter()
	fv.win.Resize(fyne.NewSize(1100, 700)) // 行がそろってから配置する（先だとスクロールできる範囲が決まらない）
	return fv
}

// walk は、画面に出ている部品を奥から手前の順にたどる。visit が false を返した部品の中には入らない。
func walk(o fyne.CanvasObject, parent fyne.Position, visit func(o fyne.CanvasObject, abs fyne.Position) bool) {
	abs := parent.Add(o.Position())
	if !o.Visible() || !visit(o, abs) {
		return
	}
	var children []fyne.CanvasObject
	switch c := o.(type) {
	case *fyne.Container:
		children = c.Objects
	case fyne.Widget:
		children = test.WidgetRenderer(c).Objects()
	}
	for _, child := range children {
		walk(child, abs, visit)
	}
}

// objectAt は、実際のアプリと同じく、その位置でクリックに反応する一番手前の部品と、その左上の位置を返す。
func objectAt(fv *folderCompare, pos fyne.Position) (found fyne.CanvasObject, origin fyne.Position) {
	walk(fv.win.Content(), fyne.Position{}, func(o fyne.CanvasObject, abs fyne.Position) bool {
		s := o.Size()
		if pos.X < abs.X || pos.Y < abs.Y || pos.X >= abs.X+s.Width || pos.Y >= abs.Y+s.Height {
			return false
		}
		switch o.(type) {
		case fyne.Tappable, fyne.SecondaryTappable, fyne.DoubleTappable, fyne.Focusable, desktop.Mouseable:
			found, origin = o, abs
		}
		return true
	})
	return found, origin
}

// click は、マウスで 1 回クリックしたときにアプリが受け取る操作を再現する。
func click(fv *folderCompare, pos fyne.Position, button desktop.MouseButton) {
	o, origin := objectAt(fv, pos)
	if m, ok := o.(desktop.Mouseable); ok {
		e := &desktop.MouseEvent{Button: button}
		e.AbsolutePosition = pos
		e.Position = pos.Subtract(origin)
		m.MouseDown(e)
		m.MouseUp(e)
	}
	if b, ok := o.(fyne.Tappable); ok && button == desktop.MouseButtonPrimary {
		b.Tapped(&fyne.PointEvent{AbsolutePosition: pos})
	}
}

// centerOf は、その文字を表示しているセルまたはボタンの中心位置を返す。
func centerOf(t *testing.T, fv *folderCompare, text string) fyne.Position {
	t.Helper()
	var center fyne.Position
	found := false
	walk(fv.win.Content(), fyne.Position{}, func(o fyne.CanvasObject, abs fyne.Position) bool {
		got := ""
		switch w := o.(type) {
		case *cellLabel:
			got = w.Text
		case *widget.Button:
			got = w.Text
		}
		if got == text {
			center, found = abs.Add(fyne.NewPos(o.Size().Width/2, o.Size().Height/2)), true
		}
		return true
	})
	if !found {
		t.Fatalf("%q が見つからない", text)
	}
	return center
}

func TestClickSelectsRow(t *testing.T) {
	fv := openClickTest(t, 5)
	for _, i := range []int{2, 0, 4, 4} {
		click(fv, centerOf(t, fv, fmt.Sprintf("f%02d.txt", i)), desktop.MouseButtonPrimary)
		if fv.selected != i {
			t.Errorf("選択行 = %d, want %d", fv.selected, i)
		}
	}
}

// どの列をクリックしても、その行が選ばれること
func TestClickAnyColumn(t *testing.T) {
	fv := openClickTest(t, 1)
	for _, text := range []string{"f00.txt", ".", "相違"} {
		fv.applyFilter() // 選択を外す
		click(fv, centerOf(t, fv, text), desktop.MouseButtonPrimary)
		if fv.selected != 0 {
			t.Errorf("%q をクリックしても選択されない", text)
		}
	}
}

// クリックで選んだ行を、マウスだけで左右へコピーできること
func TestClickThenCopyButton(t *testing.T) {
	for _, label := range []string{"右へコピー", "左へコピー"} {
		fv := openClickTest(t, 3)
		click(fv, centerOf(t, fv, "f01.txt"), desktop.MouseButtonPrimary)
		click(fv, centerOf(t, fv, label), desktop.MouseButtonPrimary)
		if fv.win.Canvas().Overlays().Top() == nil {
			t.Errorf("%q を押しても確認が出ない", label)
		}
	}
}

func TestRightClickDoesNotSelect(t *testing.T) {
	fv := openClickTest(t, 1)
	click(fv, centerOf(t, fv, "f00.txt"), desktop.MouseButtonSecondary)
	if fv.selected != -1 {
		t.Errorf("右クリックで選択された: %d", fv.selected)
	}
}

// クリックのあと、矢印キーとスペースキーで隣の行を選べること
func TestKeyboardAfterClick(t *testing.T) {
	fv := openClickTest(t, 5)
	click(fv, centerOf(t, fv, "f01.txt"), desktop.MouseButtonPrimary)
	focused := fv.win.Canvas().Focused()
	if focused != fv.table {
		t.Fatalf("フォーカスが表に移っていない: %T", focused)
	}
	focused.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	focused.TypedKey(&fyne.KeyEvent{Name: fyne.KeySpace})
	if fv.selected != 2 {
		t.Errorf("選択行 = %d, want 2", fv.selected)
	}
}

// スクロールしたあとは、使い回されたセルでも表示どおりの行が選ばれること
func TestClickAfterScroll(t *testing.T) {
	fv := openClickTest(t, 60)
	test.Scroll(fv.win.Canvas(), centerOf(t, fv, "f05.txt"), 0, -500)
	click(fv, centerOf(t, fv, "f18.txt"), desktop.MouseButtonPrimary)
	if fv.selected != 18 {
		t.Errorf("選択行 = %d, want 18", fv.selected)
	}
}

// 続けて 2 回クリックすると、1 回目に選んだ行の比較が開くこと
func TestDoubleClickOpensFile(t *testing.T) {
	fv := openClickTest(t, 60)
	pos := centerOf(t, fv, "f02.txt")
	before := len(fv.app.Driver().AllWindows())
	click(fv, pos, desktop.MouseButtonPrimary)
	click(fv, pos, desktop.MouseButtonPrimary)
	wantOpened(t, fv, before, "f02.txt")
	click(fv, pos, desktop.MouseButtonPrimary) // 3 回目では重ねて開かない
	wantOpened(t, fv, before, "f02.txt")
}

// 下端で一部だけ見えている行は、1 回目のクリックで全体が見える位置まで動く。
// 2 回目に別の行がカーソルの下に来ても、1 回目の行が開くこと
func TestDoubleClickPartlyVisibleRow(t *testing.T) {
	fv := openClickTest(t, 60)
	bottom := fv.table.Position().Y + fv.table.Size().Height
	pos := fyne.NewPos(100, bottom-2)
	name := rowName(fv, pos)
	before := len(fv.app.Driver().AllWindows())
	click(fv, pos, desktop.MouseButtonPrimary)
	if next := rowName(fv, pos); next == name {
		t.Fatalf("1 回目のクリックで行が動いていない（%s）ので、この確認になっていない", next)
	}
	click(fv, pos, desktop.MouseButtonPrimary)
	wantOpened(t, fv, before, name)
}

func wantOpened(t *testing.T, fv *folderCompare, before int, name string) {
	t.Helper()
	windows := fv.app.Driver().AllWindows()
	if len(windows) != before+1 {
		t.Fatalf("%s: 開いたウィンドウの数 = %d, want 1", name, len(windows)-before)
	}
	if got := windows[len(windows)-1].Title(); got != name+" ↔ "+name {
		t.Errorf("開いたファイル = %q, want %s", got, name)
	}
}

// rowName は、その位置に表示されている行のファイル名を返す。
func rowName(fv *folderCompare, pos fyne.Position) string {
	if o, _ := objectAt(fv, pos); o != nil {
		if l, ok := o.(*cellLabel); ok {
			return l.Text
		}
	}
	return ""
}

// 間をあけた 2 回のクリックや、別の行への続けてのクリックでは開かないこと
func TestSeparateClicksDoNotOpen(t *testing.T) {
	fv := openClickTest(t, 5)
	before := len(fv.app.Driver().AllWindows())
	click(fv, centerOf(t, fv, "f01.txt"), desktop.MouseButtonPrimary)
	click(fv, centerOf(t, fv, "f03.txt"), desktop.MouseButtonPrimary)
	time.Sleep(fv.app.Driver().DoubleTapDelay() + 50*time.Millisecond)
	click(fv, centerOf(t, fv, "f03.txt"), desktop.MouseButtonPrimary)
	if n := len(fv.app.Driver().AllWindows()); n != before {
		t.Errorf("比較が開いた: ウィンドウ %d → %d", before, n)
	}
	if fv.selected != 3 {
		t.Errorf("選択行 = %d, want 3", fv.selected)
	}
}
