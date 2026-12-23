package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

// openTest は 2 つのファイルを作り、ファイル比較ウィンドウを開いた状態にする。
func openTest(t *testing.T, left, right string) *fileCompare {
	t.Helper()
	dir := t.TempDir()
	fc := &fileCompare{
		leftPath:  filepath.Join(dir, "left"),
		rightPath: filepath.Join(dir, "right"),
		current:   -1, selected: -1,
	}
	for path, s := range map[string]string{fc.leftPath: left, fc.rightPath: right} {
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app := test.NewTempApp(t)
	app.Settings().SetTheme(theme.DefaultTheme()) // テスト用テーマには等幅の太字フォントが無い
	fc.win = app.NewWindow("test")
	fc.build()
	fc.reload()
	return fc
}

func wantFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s = %q, want %q", filepath.Base(path), got, want)
	}
}

const (
	binA = "\x89PNG\x00AAAA"
	binB = "\x89PNG\x00BBBBBB"
)

func TestBinaryIsNeverEmptied(t *testing.T) {
	cases := []struct{ name, left, right string }{
		{"両方バイナリ", binA, binB},
		{"左だけバイナリ", binA, "text\n"},
		{"右だけバイナリ", "text\n", binB},
		{"空ファイルとバイナリ", "", binB},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fc := openTest(t, c.left, c.right)
			if strings.Contains(fc.status.Text, "差異はありません") {
				t.Errorf("違うファイルなのに %q と表示される", fc.status.Text)
			}
			for _, toRight := range []bool{true, false} {
				fc.copyAll(toRight)
				fc.copyBlock(0, toRight)
				fc.saveAll()
				fc.save(true)
				fc.save(false)
			}
			if fc.dirty() {
				t.Error("変更できないはずなのに未保存の印が付いた")
			}
			wantFile(t, fc.leftPath, c.left)
			wantFile(t, fc.rightPath, c.right)
		})
	}
}

func TestIdenticalBinaryIsReportedAsSame(t *testing.T) {
	fc := openTest(t, binA, binA)
	if !strings.Contains(fc.status.Text, "内容は同一") {
		t.Errorf("status = %q", fc.status.Text)
	}
}

// 比較オプションを切り替えても、読めなかったファイルが「差異なし」に戻らないこと
func TestBinaryStatusSurvivesOptionChange(t *testing.T) {
	fc := openTest(t, binA, binB)
	fc.opts.IgnoreWhitespace = true
	fc.recompute()
	fc.refreshAll()
	if strings.Contains(fc.status.Text, "差異はありません") {
		t.Errorf("status = %q", fc.status.Text)
	}
}

// バイナリがテキストに置き換わったあと再読み込みすれば、ふつうに編集できること
func TestReloadAfterBinaryBecomesText(t *testing.T) {
	fc := openTest(t, "a\n", binB)
	if err := os.WriteFile(fc.rightPath, []byte("b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fc.reload()
	fc.copyAll(true)
	fc.saveAll()
	wantFile(t, fc.rightPath, "a\n")
}

func TestUndoAfterSaveCanBeSaved(t *testing.T) {
	for _, toRight := range []bool{true, false} {
		fc := openTest(t, "a\nL\n", "a\nR\n")
		target, orig, merged := fc.rightPath, "a\nR\n", "a\nL\n"
		if !toRight {
			target, orig, merged = fc.leftPath, merged, orig
		}
		fc.copyCurrent(toRight)
		fc.saveAll()
		wantFile(t, target, merged)
		if fc.dirty() {
			t.Error("保存直後なのに未保存の印が付いている")
		}

		fc.undoLast()
		if !fc.dirty() {
			t.Error("画面とファイルが違うのに、未保存の印が付かない")
		}
		btn := fc.saveR
		if !toRight {
			btn = fc.saveL
		}
		if btn.Disabled() {
			t.Error("保存ボタンが押せない")
		}
		fc.saveAll()
		wantFile(t, target, orig)
	}
}

// 保存していなければ、元に戻すと未保存の印も消えること
func TestUndoWithoutSaveClearsDirty(t *testing.T) {
	fc := openTest(t, "a\nL\n", "a\nR\n")
	fc.copyCurrent(true)
	fc.undoLast()
	if fc.dirty() {
		t.Error("元の内容に戻したのに未保存の印が残る")
	}
}

// 片側だけ保存したあとの「元に戻す」は、保存していない側の印に影響しないこと
func TestUndoAfterSavingOneSide(t *testing.T) {
	fc := openTest(t, "1\nL\n", "2\nR\n")
	fc.copyCurrent(true)
	fc.save(false)
	fc.undoLast()
	if fc.leftDirty || !fc.rightDirty {
		t.Errorf("leftDirty=%v rightDirty=%v, want false true", fc.leftDirty, fc.rightDirty)
	}
}

// 行数が減る側への一括コピーや再読み込みで、古い行番号を参照して落ちないこと
func TestCopyAllToLongerSide(t *testing.T) {
	fc := openTest(t, "a\n", "1\n2\n3\n4\n")
	fc.copyAll(true)
	fc.saveAll()
	wantFile(t, fc.rightPath, "a\n")
}

func TestReloadAfterFileShrinks(t *testing.T) {
	fc := openTest(t, "a\n", "1\n2\n3\n4\n")
	if err := os.WriteFile(fc.rightPath, []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fc.reload()
	if n := len(fc.result.Rows); n != 1 {
		t.Errorf("行数 = %d, want 1", n)
	}
}
