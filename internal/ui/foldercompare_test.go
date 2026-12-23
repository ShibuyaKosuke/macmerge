package ui

import (
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/ShibuyaKosuke/macmerge/internal/folder"
)

func openFolderTest(t *testing.T, left, right string) *folderCompare {
	t.Helper()
	app := test.NewTempApp(t)
	app.Settings().SetTheme(theme.DefaultTheme())
	fv := &folderCompare{app: app, left: left, right: right, selected: -1, background: func(f func()) { f() }}
	fv.win = app.NewWindow("test")
	fv.build()
	fv.items = folder.Compare(left, right)
	fv.applyFilter()
	return fv
}

// 左右が同じ実体なら、上書きの確認ではなく「コピーは不要です」を出し、中身を変えないこと
func TestFolderCopySameFile(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "A")
	if err := os.Mkdir(a, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(a, "f.txt")
	writeFile(t, file, "important")
	link := filepath.Join(dir, "B")
	if err := os.Symlink(a, link); err != nil {
		t.Skip(err)
	}
	for _, right := range []string{a, link} {
		fv := openFolderTest(t, a, right)
		fv.selected = 0
		fv.confirmCopy(true)
		pressDialog(t, fv.win, "OK")
		wantFile(t, file, "important")
	}
}

func TestFolderCopy(t *testing.T) {
	left, right := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(left, "f.txt"), "L")
	writeFile(t, filepath.Join(right, "f.txt"), "R longer")
	fv := openFolderTest(t, left, right)
	fv.selected = 0
	fv.confirmCopy(true)
	pressDialog(t, fv.win, "Yes")
	wantFile(t, filepath.Join(right, "f.txt"), "L")
	if got := fv.items[0].Status; got != folder.Identical {
		t.Errorf("コピー後の比較結果 = %v, want 同一", got)
	}
}
