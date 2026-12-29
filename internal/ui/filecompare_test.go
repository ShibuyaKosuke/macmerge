package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/fileattr"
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

// 比較中にほかのアプリが保存した内容を、確認なしで上書きしないこと
func TestSaveDoesNotOverwriteExternalChange(t *testing.T) {
	fc := openTest(t, "L\n", "R\n")
	fc.copyCurrent(true)
	writeFile(t, fc.rightPath, "theirs\n")
	fc.saveAll()
	wantFile(t, fc.rightPath, "theirs\n")
	if !fc.rightDirty {
		t.Error("保存していないのに未保存の印が消えた")
	}
}

func writeFile(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// pressDialog は、表示中のダイアログのボタンを押す。
func pressDialog(t *testing.T, win fyne.Window, label string) {
	t.Helper()
	top := win.Canvas().Overlays().Top()
	if top == nil {
		t.Fatalf("ダイアログが出ていない（%q を押せない）", label)
	}
	for _, o := range test.LaidOutObjects(top) {
		if b, ok := o.(*widget.Button); ok && b.Text == label {
			test.Tap(b)
			return
		}
	}
	t.Fatalf("ボタン %q が見つからない", label)
}

// openConflict は、右へコピーしたあとに右のファイルが外で変更され、保存しようとした状態を作る。
func openConflict(t *testing.T) *fileCompare {
	t.Helper()
	fc := openTest(t, "same\nL\n", "same\nR\n")
	fc.copyCurrent(true)
	writeFile(t, fc.rightPath, "theirs 1\ntheirs 2\ntheirs 3\n")
	fc.saveAll()
	return fc
}

func TestConflictCancel(t *testing.T) {
	fc := openConflict(t)
	pressDialog(t, fc.win, "キャンセル")
	wantFile(t, fc.rightPath, "theirs 1\ntheirs 2\ntheirs 3\n")
	if !fc.rightDirty || fc.right.Lines[1] != "L" {
		t.Error("画面の変更が残っていない")
	}
	fc.saveAll() // もう一度保存すれば、また確認が出る
	pressDialog(t, fc.win, "キャンセル")
}

func TestConflictOverwrite(t *testing.T) {
	fc := openConflict(t)
	pressDialog(t, fc.win, "上書き保存")
	wantFile(t, fc.rightPath, "same\nL\n")
	if fc.dirty() {
		t.Error("保存したのに未保存の印が残っている")
	}
}

func TestConflictLoadThenUndo(t *testing.T) {
	fc := openConflict(t)
	pressDialog(t, fc.win, "変更後の内容を読み込む")
	if got := strings.Join(fc.right.Lines, ","); got != "theirs 1,theirs 2,theirs 3" || fc.rightDirty {
		t.Fatalf("lines=%s dirty=%v", got, fc.rightDirty)
	}
	fc.undoLast()
	if got := strings.Join(fc.right.Lines, ","); got != "same,L" || !fc.rightDirty {
		t.Fatalf("元に戻したあと: lines=%s dirty=%v", got, fc.rightDirty)
	}
	fc.saveAll() // 読み込んだ内容を見たあとなので、確認なしで保存できる
	wantFile(t, fc.rightPath, "same\nL\n")
}

// 読み込み直しても、反対側の未保存の変更は消えないこと
func TestConflictLoadKeepsOtherSide(t *testing.T) {
	fc := openTest(t, "1\nsame\n2\n", "a\nsame\nb\n")
	fc.copyBlock(0, true)
	fc.copyBlock(0, false)
	writeFile(t, fc.rightPath, "theirs\n")
	fc.save(false)
	pressDialog(t, fc.win, "変更後の内容を読み込む")
	if got := strings.Join(fc.left.Lines, ","); got != "1,same,b" || !fc.leftDirty {
		t.Errorf("左: lines=%s dirty=%v", got, fc.leftDirty)
	}
}

// 変更後のファイルがテキストとして読めないときは、画面の内容を残すこと
func TestConflictLoadUnreadable(t *testing.T) {
	fc := openTest(t, "L\n", "R\n")
	fc.copyCurrent(true)
	writeFile(t, fc.rightPath, binB)
	fc.saveAll()
	pressDialog(t, fc.win, "変更後の内容を読み込む")
	if fc.right.Lines[0] != "L" || !fc.rightDirty {
		t.Error("画面の変更が失われた")
	}
	wantFile(t, fc.rightPath, binB)
}

func TestConflictSaveCopy(t *testing.T) {
	fc := openConflict(t)
	pressDialog(t, fc.win, "別ファイルに保存")
	wantFile(t, fc.rightPath, "theirs 1\ntheirs 2\ntheirs 3\n")
	wantFile(t, fc.rightPath+"-macmerge-1", "same\nL\n")
	if !fc.rightDirty {
		t.Error("元のファイルには保存していないのに、未保存の印が消えた")
	}
}

// ⌘S を続けて押しても、確認が重ならないこと
func TestConflictAskedOnce(t *testing.T) {
	fc := openConflict(t)
	fc.saveAll()
	if n := len(fc.win.Canvas().Overlays().List()); n != 1 {
		t.Errorf("ダイアログの数 = %d, want 1", n)
	}
}

// 保存に失敗しても、編集した内容と未保存の印が残り、あとから保存し直せること
func TestFailedSaveKeepsEdits(t *testing.T) {
	fc := openTest(t, "a\nL\n", "a\nR\n")
	block := fc.rightPath + ".macmerge-tmp"
	if err := os.Mkdir(block, 0o755); err != nil { // 一時ファイルを作れなくして、失敗させる
		t.Fatal(err)
	}
	fc.copyCurrent(true)
	fc.saveAll()
	wantFile(t, fc.rightPath, "a\nR\n")
	if !fc.rightDirty || fc.saveR.Disabled() {
		t.Error("保存できていないのに、保存済みの扱いになった")
	}
	if got := fc.right.Serialize(); got != "a\nL\n" {
		t.Errorf("編集した内容が変わった: %q", got)
	}
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	fc.saveAll()
	wantFile(t, fc.rightPath, "a\nL\n")
	if fc.dirty() {
		t.Error("保存したのに、未保存の印が残った")
	}
}

// 中身は保存できて、ACL だけを戻せなかったときは、知らせたうえで、保存済みとして扱うこと
func TestSavedWithoutACL(t *testing.T) {
	fc := openTest(t, "a\n", "b\n")
	fc.copyAll(true)
	fc.saved(false, fmt.Errorf("%w（%w）", fileattr.ErrACLLost, os.ErrPermission))
	if fc.dirty() {
		t.Error("未保存のまま")
	}
	pressDialog(t, fc.win, "OK")
}

// openReadOnly は、右へコピーしたあと、書き込みが禁止されている右のファイルに保存しようとした状態を作る。
func openReadOnly(t *testing.T) *fileCompare {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("管理者は、書き込みを禁止したファイルにも書ける")
	}
	fc := openTest(t, "same\nL\n", "same\nR\n")
	if err := os.Chmod(fc.rightPath, 0o444); err != nil {
		t.Fatal(err)
	}
	fc.copyCurrent(true)
	fc.saveAll()
	fc.saveAll() // 続けて押しても、確認は重ならない
	if n := len(fc.win.Canvas().Overlays().List()); n != 1 {
		t.Fatalf("ダイアログの数 = %d, want 1", n)
	}
	return fc
}

// 書き込みが禁止されているファイルは上書きせず、禁止を外せば、残っている内容をそのまま保存できること
func TestReadOnlyCancelThenSave(t *testing.T) {
	fc := openReadOnly(t)
	pressDialog(t, fc.win, "キャンセル")
	wantFile(t, fc.rightPath, "same\nR\n")
	if !fc.rightDirty || fc.right.Lines[1] != "L" {
		t.Error("画面の変更が残っていない")
	}
	if err := os.Chmod(fc.rightPath, 0o644); err != nil {
		t.Fatal(err)
	}
	fc.saveAll()
	wantFile(t, fc.rightPath, "same\nL\n")
	if fc.dirty() {
		t.Error("保存したのに、未保存の印が残った")
	}
}

func TestReadOnlySaveCopy(t *testing.T) {
	fc := openReadOnly(t)
	pressDialog(t, fc.win, "別ファイルに保存")
	wantFile(t, fc.rightPath, "same\nR\n")
	wantFile(t, fc.rightPath+"-macmerge-1", "same\nL\n")
	if !fc.rightDirty {
		t.Error("元のファイルには保存していないのに、未保存の印が消えた")
	}
}

// ほかのアプリの変更を上書きすると選んでも、書き込みが禁止されていれば上書きしないこと
func TestConflictOverwriteReadOnly(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("管理者は、書き込みを禁止したファイルにも書ける")
	}
	fc := openConflict(t)
	if err := os.Chmod(fc.rightPath, 0o444); err != nil {
		t.Fatal(err)
	}
	pressDialog(t, fc.win, "上書き保存")
	pressDialog(t, fc.win, "別ファイルに保存")
	wantFile(t, fc.rightPath, "theirs 1\ntheirs 2\ntheirs 3\n")
	wantFile(t, fc.rightPath+"-macmerge-1", "same\nL\n")
}
