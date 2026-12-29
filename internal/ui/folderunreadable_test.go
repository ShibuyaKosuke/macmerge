package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShibuyaKosuke/macmerge/internal/folder"
)

func restrict(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root はどのフォルダも読める")
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o755) })
}

// 中のフォルダを読めないとき、それが一覧と知らせで分かり、読めるようにして再スキャンすると消えること
func TestUnreadableSubfolder(t *testing.T) {
	left, right := t.TempDir(), t.TempDir()
	for _, root := range []string{left, right} {
		if err := os.Mkdir(filepath.Join(root, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(root, "same"), "x")
		writeFile(t, filepath.Join(root, "sub", "f"), "x")
	}
	restrict(t, filepath.Join(right, "sub"), 0)
	fv := openFolderTest(t, left, right)

	var got []string
	for _, it := range fv.visible {
		got = append(got, it.Rel+linkNote(it)+it.Status.String())
	}
	if want := "same同一 sub（左はフォルダ、右は読めないフォルダ）比較不可 sub/f（右は読めないフォルダの中）比較不可"; strings.Join(got, " ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
	if !fv.notice.Visible() || !strings.Contains(fv.noticeOf.Text, "2 件を比べられませんでした") {
		t.Errorf("知らせ: %v %q", fv.notice.Visible(), fv.noticeOf.Text)
	}
	if want := "比較不可 2   相違 0   左のみ 0   右のみ 0   同一 1"; fv.status.Text != want {
		t.Errorf("status = %q", fv.status.Text)
	}

	windows := len(fv.app.Driver().AllWindows())
	const reason = "右のフォルダ sub を読めないため"
	selectRel(t, fv, "sub/f")
	if !strings.HasPrefix(fv.status.Text, reason) {
		t.Errorf("status = %q", fv.status.Text)
	}
	// 右に何があるか分からないので、コピーも比較もしない
	for _, act := range []func(){
		func() { fv.confirmCopy(true) }, func() { fv.confirmCopy(false) }, func() { fv.openRow(fv.selected) },
	} {
		act()
		if msg := dialogText(fv); !strings.Contains(msg, reason) {
			t.Errorf("dialog = %q", msg)
		}
		pressDialog(t, fv.win, "OK")
	}
	if n := len(fv.app.Driver().AllWindows()); n != windows {
		t.Errorf("ウィンドウ %d → %d", windows, n)
	}

	if err := os.Chmod(filepath.Join(right, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	fv.rescan()
	if want := "相違 0   左のみ 0   右のみ 0   同一 2"; fv.status.Text != want || fv.notice.Visible() {
		t.Errorf("status = %q, 知らせ = %v", fv.status.Text, fv.notice.Visible())
	}
}

// 「同一を隠す」にしても、比べられなかったものは隠さないこと
func TestHideIdenticalKeepsUnreadable(t *testing.T) {
	fv := openFolderTest(t, t.TempDir(), t.TempDir())
	fv.items = []folder.Item{{Rel: "a", Status: folder.Identical}, {Rel: "b", Status: folder.Unreadable}}
	fv.hideIdentical = true
	fv.applyFilter()
	if len(fv.visible) != 1 || fv.visible[0].Rel != "b" {
		t.Errorf("%+v", fv.visible)
	}
}

// 比べるフォルダ自体を読めないとき、空の一覧や 0 件ではなく理由を出し、読めるようになれば再スキャンで比べること
func TestUnreadableRoot(t *testing.T) {
	left, right := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(left, "f"), "x")
	restrict(t, left, 0)
	fv := openFolderTest(t, left, right)
	if fv.table.Visible() || !fv.failed.Visible() || fv.status.Text != "比較できませんでした" {
		t.Errorf("一覧 = %v, 理由 = %v, status = %q", fv.table.Visible(), fv.failed.Visible(), fv.status.Text)
	}
	for _, want := range []string{"左のフォルダを読めません（読む権限がありません）: " + left, "共有とアクセス権", "再スキャン"} {
		if !strings.Contains(fv.failed.Text, want) {
			t.Errorf("%q が無い: %s", want, fv.failed.Text)
		}
	}

	if err := os.Chmod(left, 0o755); err != nil {
		t.Fatal(err)
	}
	fv.rescan()
	if !fv.table.Visible() || fv.failed.Visible() || fv.status.Text != "相違 0   左のみ 1   右のみ 0   同一 0" {
		t.Errorf("一覧 = %v, 理由 = %v, status = %q", fv.table.Visible(), fv.failed.Visible(), fv.status.Text)
	}
}

// 開いたあとでフォルダが消えたときも、空のフォルダとして比べ直さないこと
func TestRootRemovedBeforeRescan(t *testing.T) {
	left, right := t.TempDir(), filepath.Join(t.TempDir(), "right")
	writeFile(t, filepath.Join(left, "f"), "x")
	if err := os.Mkdir(right, 0o755); err != nil {
		t.Fatal(err)
	}
	fv := openFolderTest(t, left, right)
	if err := os.Remove(right); err != nil {
		t.Fatal(err)
	}
	fv.rescan()
	if fv.table.Visible() || !strings.Contains(fv.failed.Text, "フォルダが見つかりません") || strings.Contains(fv.failed.Text, "アクセス権") {
		t.Errorf("一覧 = %v, 理由 = %s", fv.table.Visible(), fv.failed.Text)
	}
}

// ファイルだけを読めないとき、「相違」ではなく「比較不可」とし、理由を出して、コピーと比較を断ること
func TestUnreadableFileRow(t *testing.T) {
	left, right := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(left, "f"), "x")
	writeFile(t, filepath.Join(right, "f"), "x")
	restrict(t, filepath.Join(right, "f"), 0)
	fv := openFolderTest(t, left, right)
	if want := "比較不可 1   相違 0   左のみ 0   右のみ 0   同一 0"; fv.status.Text != want || !fv.notice.Visible() || linkNote(fv.visible[0]) != "（右は読めないファイル）" {
		t.Errorf("status = %q, 知らせ = %v, %s", fv.status.Text, fv.notice.Visible(), linkNote(fv.visible[0]))
	}

	const reason = "右の f を読めません（読む権限がありません）"
	selectRel(t, fv, "f")
	if !strings.HasPrefix(fv.status.Text, reason) {
		t.Errorf("status = %q", fv.status.Text)
	}
	for _, act := range []func(){
		func() { fv.confirmCopy(true) }, func() { fv.confirmCopy(false) }, func() { fv.openRow(fv.selected) },
	} {
		act()
		if msg := dialogText(fv); !strings.Contains(msg, reason) {
			t.Errorf("dialog = %q", msg)
		}
		pressDialog(t, fv.win, "OK")
	}

	if err := os.Chmod(filepath.Join(right, "f"), 0o644); err != nil {
		t.Fatal(err)
	}
	fv.rescan()
	if want := "相違 0   左のみ 0   右のみ 0   同一 1"; fv.status.Text != want || fv.notice.Visible() {
		t.Errorf("status = %q, 知らせ = %v", fv.status.Text, fv.notice.Visible())
	}
}
