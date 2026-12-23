package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestEOLDifferenceIsShown(t *testing.T) {
	cases := []struct {
		name, left, right, message string
		perLine                    bool
	}{
		{"全部違う", "a\r\nb\r\n", "a\nb\n", "改行コードが違います（左は CRLF、右は LF）。", false},
		{"混在", "a\r\nb\nc\n", "a\nb\nc\n", "改行コードが 1 行で違います（左は CRLF 1 行・LF 2 行、右は LF）。", true},
		{"最後の改行だけ", "a\nb", "a\nb\n", "最後の改行は右にだけあります。", false},
		{"両方", "a\r\nb\r\n", "a\nb", "改行コードが違います（左は CRLF、右は LF）。最後の改行は左にだけあります。", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fc := openTest(t, c.left, c.right)
			if fc.status.Text != "文字の差異はありません（改行に違いがあります）" {
				t.Errorf("status = %q", fc.status.Text)
			}
			if !fc.eol.box.Visible() || fc.eol.label.Text != c.message || fc.eol.nextBtn.Visible() != c.perLine {
				t.Errorf("visible=%v next=%v message=%q", fc.eol.box.Visible(), fc.eol.nextBtn.Visible(), fc.eol.label.Text)
			}
		})
	}
}

func TestEOLBarIsHidden(t *testing.T) {
	for _, c := range [][2]string{
		{"a\r\nb\r\n", "a\r\nb\r\n"},
		{"a\nb\n", "a\nc\n"},
		{"", "a\r\n"},
		{binA, "a\r\n"},
	} {
		if fc := openTest(t, c[0], c[1]); fc.eol.box.Visible() {
			t.Errorf("%q と %q で %q と出る", c[0], c[1], fc.eol.label.Text)
		}
	}
}

// 改行コードが全部の行で違っても、差異の数は文字の違いだけを数えること
func TestEOLIsNotCountedAsDifference(t *testing.T) {
	fc := openTest(t, "a\r\nb\r\nc\r\n", "a\nX\nc\n")
	if fc.status.Text != "差異 1 / 1" || !fc.eol.box.Visible() {
		t.Errorf("status = %q, visible = %v", fc.status.Text, fc.eol.box.Visible())
	}
}

func TestEOLTags(t *testing.T) {
	fc := openTest(t, "a\r\nb\nc\r\n", "a\nb\nc\n")
	var got []string
	for i := range fc.result.Rows {
		got = append(got, fc.eol.tag(i, true)+"/"+fc.eol.tag(i, false))
	}
	if s := strings.Join(got, " "); s != "CRLF/LF / CRLF/LF" {
		t.Errorf("印 = %q", s)
	}
	fc = openTest(t, "a\r\nb\r\n", "a\nb\n") // 全部の行に付けても、分かることは増えない
	if s := fc.eol.tag(0, true); s != "" {
		t.Errorf("混在していないのに印 %q が付く", s)
	}
}

// 印は見える幅の中に収まり、長い行でも隠れないこと
func TestEOLTagIsVisible(t *testing.T) {
	long := strings.Repeat("x", 1000)
	fc := openEdit(t, "a\r\n"+long+"\r\nb\n", "a\n"+long+"\nb\n")
	n := 0
	for _, o := range test.LaidOutObjects(fc.list) {
		w, ok := o.(*rowWidget)
		if !ok || w.row > 1 {
			continue
		}
		r := test.WidgetRenderer(w).(*rowRenderer)
		pw := (w.Size().Width - gutterWidth) / 2
		for i, s := range []*sideObjs{&r.left, &r.right} {
			right := s.tagBox.Position().X + s.tagBox.Size().Width
			if !s.tag.Visible() || right > float32(i)*(pw+gutterWidth)+pw {
				t.Errorf("行 %d: visible=%v 右端=%v", w.row, s.tag.Visible(), right)
			}
			n++
		}
	}
	if n != 4 {
		t.Fatalf("調べた印 = %d, want 4", n)
	}
}

func TestEOLNext(t *testing.T) {
	fc := openEdit(t, "a\nb\r\nc\nd\r\n", "a\nb\nc\nd\n")
	for _, want := range []int{1, 3, 1} {
		test.Tap(fc.eol.nextBtn)
		if fc.caret.pos.Line != want {
			t.Errorf("行 = %d, want %d", fc.caret.pos.Line, want)
		}
	}
}

func TestEOLAlign(t *testing.T) {
	cases := []struct{ name, left, right, alignedRight, alignedLeft string }{
		{"全部違う", "a\r\nb\r\n", "a\nb\n", "a\r\nb\r\n", "a\nb\n"},
		{"混在", "a\r\nb\nc\n", "a\nb\nc\n", "a\r\nb\nc\n", "a\nb\nc\n"},
		{"最後の改行", "a\nb", "a\nb\n", "a\nb", "a\nb\n"},
		{"文字の違いは残す", "a\r\nL\r\n", "a\nR\n+\n", "a\r\nR\r\n+\r\n", "a\nL\n"},
	}
	for _, c := range cases {
		for _, toRight := range []bool{true, false} {
			t.Run(c.name, func(t *testing.T) {
				fc := openTest(t, c.left, c.right)
				path, orig, want := fc.rightPath, c.right, c.alignedRight
				if !toRight {
					path, orig, want = fc.leftPath, c.left, c.alignedLeft
				}
				blocks := len(fc.result.Blocks)
				fc.eol.align(toRight)
				if fc.eol.box.Visible() || len(fc.result.Blocks) != blocks {
					t.Errorf("そろえたあと: message=%q 差異=%d", fc.eol.label.Text, len(fc.result.Blocks))
				}
				fc.saveAll()
				wantFile(t, path, want)
				fc.undoLast() // 1 回で元に戻る
				if !fc.eol.box.Visible() || !fc.dirty() {
					t.Error("元に戻したのに、違いか未保存の印が出ない")
				}
				fc.saveAll()
				wantFile(t, path, orig)
				fc.redoLast()
				fc.saveAll()
				wantFile(t, path, want)
			})
		}
	}
}

// コピーは文字だけを写し、写した先の改行コードを保つこと
func TestCopyKeepsEOL(t *testing.T) {
	for _, all := range []bool{true, false} {
		fc := openTest(t, "a\r\nL\r\nL2\r\nc\r\n", "a\nR\nc\n")
		if all {
			fc.copyAll(true)
		} else {
			fc.copyCurrent(true)
		}
		if !fc.eol.box.Visible() {
			t.Error("改行コードは違うままなのに、知らせが消えた")
		}
		fc.saveAll()
		wantFile(t, fc.rightPath, "a\nL\nL2\nc\n")
	}
}

// 文字が同じときの一括コピーで、何も変わらないのに未保存の印を付けないこと
func TestCopyAllWithSameText(t *testing.T) {
	fc := openTest(t, "a\r\n", "a\n")
	fc.copyAll(true)
	if fc.dirty() || len(fc.undo) != 0 {
		t.Error("何も変わらないのに未保存になった")
	}
}

// 知らせが出たり消えたりしても、カーソルのある行が画面の外に出ないこと
func TestEOLBarKeepsCaretVisible(t *testing.T) {
	text := strings.Repeat("x\n", 200)
	fc := openEdit(t, text+"end", text+"end\n")
	fc.eol.align(true)
	put(fc, true, 200, 0)
	fc.undoLast() // 知らせが出て、一覧が短くなる
	put(fc, true, 200, 0)
	fc.eol.align(true)
	top := fc.list.GetScrollOffset()
	y := float32(fc.selected)*fc.list.rowPitch() - top
	if y < 0 || y+rowHeight() > fc.list.Size().Height+1 {
		t.Errorf("カーソルの行 y=%v、一覧の高さ=%v", y, fc.list.Size().Height)
	}
}

// 知らせが出るファイルを開いたときも、最初の行（最初の差異）が見えていること
func TestEOLBarOnOpen(t *testing.T) {
	same := strings.Repeat("x\n", 50)
	for _, c := range []struct {
		left, right string
		row         int
	}{
		{strings.ReplaceAll(same, "\n", "\r\n"), same, 0},
		{strings.ReplaceAll(same, "\n", "\r\n"), "x\nx\nx\nx\nY\n" + same[10:], 4},
	} {
		fc := openTest(t, c.left, c.right)
		fc.win.Resize(fyne.NewSize(1200, 800)) // ShowFileCompare と同じ順番
		if y := float32(fc.selected)*fc.list.rowPitch() - fc.list.GetScrollOffset(); fc.selected != c.row || y < 0 {
			t.Errorf("行 %d の位置 = %v", fc.selected, y)
		}
	}
}
