package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/textfile"
)

const (
	eucDoubt = "\xc5\xd0\xcf\xbf\n"                 // EUC-JP の「登録」。Shift_JIS だと「ﾅﾐﾏｿ」
	eucHyoji = "\xc9\xbd\xbc\xa8\xa4\xb9\xa4\xeb\n" // EUC-JP の「表示する」
	sjHyoji  = "\x95\x5c\x8e\xa6\x82\xb7\x82\xe9\n" // Shift_JIS の「表示する」
	doubtMsg = "右は Shift_JIS で「ﾅﾐﾏｿ」と読んでいますが、EUC-JP の「登録」かもしれません。"
)

// 読み違えたまま一部をコピーして保存しても、確かめるまではファイルが変わらないこと
func TestDoubtfulSaveAsks(t *testing.T) {
	open := func(t *testing.T) *fileCompare {
		fc := openTest(t, "表示する\n登録\n", eucDoubt)
		if !fc.doubtR.box.Visible() || fc.doubtL.box.Visible() || fc.doubtR.label.Text != doubtMsg {
			t.Fatalf("知らせ: %v %v %q", fc.doubtL.box.Visible(), fc.doubtR.box.Visible(), fc.doubtR.label.Text)
		}
		fc.change(false, 0, 0, []string{"表示する"}, fc.caret, typeOther)
		fc.saveAll()
		fc.saveAll() // 続けて押しても、確認は重ならない
		wantFile(t, fc.rightPath, eucDoubt)
		return fc
	}
	t.Run("キャンセル", func(t *testing.T) {
		fc := open(t)
		pressDialog(t, fc.win, "キャンセル")
		wantFile(t, fc.rightPath, eucDoubt)
		if fc.win.Canvas().Overlays().Top() != nil || !fc.rightDirty {
			t.Error("未保存のまま残っていない")
		}
	})
	t.Run("読み直す", func(t *testing.T) {
		fc := open(t)
		pressDialog(t, fc.win, "EUC-JP で読み直す")
		if fc.right.Lines[0] != "登録" || fc.rightDirty || fc.doubtR.box.Visible() || len(fc.undo) != 0 {
			t.Fatalf("%q dirty=%v undo=%d", fc.right.Lines, fc.rightDirty, len(fc.undo))
		}
		if len(fc.result.Blocks) != 1 {
			t.Errorf("差異 = %d, want 1", len(fc.result.Blocks))
		}
		fc.goTo(0)
		fc.copyCurrent(true)
		fc.saveAll()
		wantFile(t, fc.rightPath, eucHyoji+eucDoubt)
		fc.confirmReload() // 選んだ文字コードは、再読み込みしても変わらない
		if fc.right.Enc != textfile.EUCJP || fc.doubtR.box.Visible() {
			t.Errorf("再読み込みのあと: %v", fc.right.Enc)
		}
	})
	t.Run("そのまま", func(t *testing.T) {
		fc := open(t)
		pressDialog(t, fc.win, "Shift_JIS のまま保存")
		wantFile(t, fc.rightPath, sjHyoji+eucDoubt)
		if fc.doubtR.box.Visible() || fc.rightDirty {
			t.Error("確かめたあとも知らせが残っている")
		}
	})
	t.Run("外でも変更されていた", func(t *testing.T) {
		fc := open(t)
		writeFile(t, fc.rightPath, "theirs\n")
		pressDialog(t, fc.win, "Shift_JIS のまま保存")
		wantFile(t, fc.rightPath, "theirs\n")
		pressDialog(t, fc.win, "上書き保存")
		wantFile(t, fc.rightPath, sjHyoji+eucDoubt)
	})
}

func TestDoubtBarButtons(t *testing.T) {
	button := func(fc *fileCompare, text string) *widget.Button {
		for _, o := range test.LaidOutObjects(fc.doubtR.box) {
			if b, ok := o.(*widget.Button); ok && b.Text == text {
				return b
			}
		}
		t.Fatalf("%q が無い", text)
		return nil
	}
	fc := openTest(t, "登録\n", eucDoubt)
	test.Tap(button(fc, "EUC-JP で読み直す"))
	if fc.right.Enc != textfile.EUCJP || len(fc.result.Blocks) != 0 {
		t.Errorf("%v 差異 %d", fc.right.Enc, len(fc.result.Blocks))
	}
	fc = openTest(t, "x\n", eucDoubt)
	test.Tap(button(fc, "このままでよい"))
	fc.reload()
	if fc.right.Enc != textfile.ShiftJIS || fc.doubtR.box.Visible() {
		t.Errorf("%v 知らせ %v", fc.right.Enc, fc.doubtR.box.Visible())
	}
}

// 片側を読み直しても、反対側の未保存の変更と「元に戻す」が残ること
func TestRereadKeepsOtherSide(t *testing.T) {
	fc := openTest(t, "a\nb\n", eucDoubt+"x\n")
	fc.change(true, 0, 1, []string{"A"}, fc.caret, typeOther)
	fc.change(false, 1, 2, []string{"X"}, fc.caret, typeOther)
	fc.change(true, 1, 2, []string{"B"}, fc.caret, typeOther)
	fc.undoLast()
	fc.confirmReread(false, textfile.EUCJP)
	pressDialog(t, fc.win, "Yes")
	if got := strings.Join(fc.right.Lines, ","); got != "登録,x" || fc.rightDirty || !fc.leftDirty {
		t.Fatalf("%q dirty=%v/%v", got, fc.leftDirty, fc.rightDirty)
	}
	fc.redoLast()
	if got := strings.Join(fc.left.Lines, ","); got != "A,B" {
		t.Errorf("やり直す: %q", got)
	}
	fc.undoLast()
	fc.undoLast()
	if got := strings.Join(fc.left.Lines, ","); got != "a,b" || fc.dirty() {
		t.Errorf("元に戻す: %q dirty=%v", got, fc.dirty())
	}
}

// 選んだ文字コードで読めない中身に変わっていたら、自動の判別に戻ること
func TestChosenEncodingFallsBack(t *testing.T) {
	fc := openTest(t, "x\n", eucDoubt)
	fc.reread(false, textfile.EUCJP)
	writeFile(t, fc.rightPath, sjisText)
	fc.reload()
	if fc.right.Enc != textfile.ShiftJIS || fc.right.Lines[0] != "日本語" || fc.win.Canvas().Overlays().Top() != nil {
		t.Errorf("%v %q", fc.right.Enc, fc.right.Lines)
	}
}

func TestEncodingButton(t *testing.T) {
	fc := openEdit(t, "abc\n", eucDoubt)
	test.Tap(fc.encR)
	top := fc.win.Canvas().Overlays().Top()
	if top == nil {
		t.Fatal("一覧が出ない")
	}
	if fc = openTest(t, binA, "x\n"); !fc.encL.Disabled() || fc.encR.Disabled() {
		t.Error("バイナリでは選べず、テキストでは選べること")
	}
}
