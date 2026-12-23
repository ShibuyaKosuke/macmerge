package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

const (
	bomMark  = "\xef\xbb\xbf"
	sjisText = "\x93\xfa\x96\x7b\x8c\xea\n" // 日本語
)

func TestEncodingDifferenceIsShown(t *testing.T) {
	for _, c := range []struct{ name, left, right, message, status string }{
		{"文字コード", "日本語\n", sjisText, "文字コードが違います（左は UTF-8、右は Shift_JIS）。", "文字コード"},
		{"BOM", "日本語\n", bomMark + "日本語\n", "BOM は右にだけあります（文字コードはどちらも UTF-8）。", "BOM"},
		{"英数字だけ", bomMark + "abc\n", "abc\n", "BOM は左にだけあります（文字コードはどちらも UTF-8）。", "BOM"},
		{"BOM 付きと Shift_JIS", bomMark + "日本語\n", sjisText, "文字コードが違います（左は UTF-8 BOM 付き、右は Shift_JIS）。", "文字コード"},
		{"改行も違う", "日本語\r\n", sjisText, "文字コードが違います（左は UTF-8、右は Shift_JIS）。", "文字コードと改行"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fc := openTest(t, c.left, c.right)
			if !fc.enc.box.Visible() || fc.enc.label.Text != c.message {
				t.Errorf("visible=%v message=%q", fc.enc.box.Visible(), fc.enc.label.Text)
			}
			if want := "文字の差異はありません（" + c.status + "に違いがあります）"; fc.status.Text != want {
				t.Errorf("status = %q, want %q", fc.status.Text, want)
			}
			if fc.eol.box.Visible() != strings.Contains(c.status, "改行") {
				t.Errorf("改行の知らせ: visible=%v", fc.eol.box.Visible())
			}
		})
	}
}

func TestEncodingBarIsHidden(t *testing.T) {
	for _, c := range [][2]string{
		{"日本語\n", "日本語\n"},
		{sjisText, sjisText},
		{"", sjisText},
		{binA, sjisText},
	} {
		if fc := openTest(t, c[0], c[1]); fc.enc.box.Visible() {
			t.Errorf("%q と %q で %q と出る", c[0], c[1], fc.enc.label.Text)
		}
	}
}

func TestEncodingIsNotCountedAsDifference(t *testing.T) {
	fc := openTest(t, "日本語\nx\n", sjisText+"y\n")
	if fc.status.Text != "差異 1 / 1" || !fc.enc.box.Visible() {
		t.Errorf("status = %q, visible = %v", fc.status.Text, fc.enc.box.Visible())
	}
}

func TestHeaderShowsBOM(t *testing.T) {
	fc := openTest(t, bomMark+"a\n", "a\n")
	if !strings.HasSuffix(fc.headL.Text, "[UTF-8 BOM 付き · LF]") || !strings.HasSuffix(fc.headR.Text, "[UTF-8 · LF]") {
		t.Errorf("見出し = %q / %q", fc.headL.Text, fc.headR.Text)
	}
}

// 差異をコピーして保存しても、文字は同じまま、コピー先の文字コードと BOM が保たれること
func TestCopyKeepsEncoding(t *testing.T) {
	fc := openTest(t, "日本語\n日本語\n", "x\n"+sjisText)
	fc.copyAll(true)
	if fc.status.Text != "文字の差異はありません（文字コードに違いがあります）" {
		t.Errorf("status = %q", fc.status.Text)
	}
	fc.saveAll()
	wantFile(t, fc.rightPath, sjisText+sjisText)

	fc = openTest(t, sjisText, bomMark+"x\n")
	fc.copyAll(true)
	fc.saveAll()
	wantFile(t, fc.rightPath, bomMark+"日本語\n")
}

// 文字コードと改行の知らせが両方出ても、重ならず、一覧も画面に収まること
func TestBothNoticesFit(t *testing.T) {
	fc := openEdit(t, strings.Repeat("日本語\r\n", 100), strings.Repeat(sjisText, 100))
	drv := fyne.CurrentApp().Driver()
	enc, eol, list := drv.AbsolutePositionForObject(fc.enc.box), drv.AbsolutePositionForObject(fc.eol.box), drv.AbsolutePositionForObject(fc.list)
	if enc.Y+fc.enc.box.Size().Height > eol.Y || eol.Y+fc.eol.box.Size().Height > list.Y {
		t.Errorf("重なっている: 文字コード %v、改行 %v、一覧 %v", enc.Y, eol.Y, list.Y)
	}
	if w := test.WidgetRenderer(fc.enc.label).MinSize().Height; fc.enc.box.Size().Height < w {
		t.Errorf("知らせの高さ = %v", fc.enc.box.Size().Height)
	}
}
