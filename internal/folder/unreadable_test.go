package folder

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// restrict は、テストの間だけフォルダのアクセス権を変える。アクセス権が効かない環境（root など）では飛ばす。
func restrict(t *testing.T, mode fs.FileMode, dirs ...string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root はどのフォルダも読める")
	}
	for _, dir := range dirs {
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	}
}

// 比べるフォルダ自体を読めないとき、空のフォルダとして比べないこと
func TestCompareUnreadableRoot(t *testing.T) {
	dir := t.TempDir()
	locked, empty, full := filepath.Join(dir, "locked"), filepath.Join(dir, "empty"), filepath.Join(dir, "full")
	write(t, filepath.Join(locked, "inner", "f"), "x")
	write(t, filepath.Join(full, "f"), "x")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	link := symlink(t, "locked", filepath.Join(dir, "link"))
	restrict(t, 0, locked)

	const reason = "のフォルダを読めません（読む権限がありません）: "
	for _, c := range []struct{ left, right, want string }{
		{locked, empty, "左" + reason + locked},
		{empty, locked, "右" + reason + locked},
		{full, link, "右" + reason + link},
		{filepath.Join(locked, "inner"), full, "左" + reason + filepath.Join(locked, "inner")},
		{locked, locked, "左" + reason + locked + "\n右" + reason + locked},
	} {
		items, err := Compare(c.left, c.right)
		if got := summary(items, err); got != c.want {
			t.Errorf("got %q\nwant %q", got, c.want)
		}
		if re := (*RootError)(nil); !errors.As(err, &re) || !errors.Is(err, fs.ErrPermission) || items != nil {
			t.Errorf("%v %v", items, err)
		}
	}
}

// 比べている間に消えたフォルダも、空として扱わないこと（アクセス権を使わないので root でも試せる）
func TestCompareMissingRoot(t *testing.T) {
	dir := t.TempDir()
	gone := filepath.Join(dir, "gone")
	if got, want := summary(Compare(gone, dir)), "左のフォルダを読めません（フォルダが見つかりません）: "+gone; got != want {
		t.Errorf("got %q", got)
	}
}

// 中のフォルダを読めないとき、その中のファイルを「左のみ」にしたり、フォルダを黙って飛ばしたりしないこと
func TestCompareUnreadableSubfolder(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "A"), filepath.Join(dir, "B")
	for _, p := range []string{"both/f", "in-right/deep/f", "in-right/g", "ok/f"} {
		write(t, filepath.Join(a, p), "x")
		write(t, filepath.Join(b, p), "x")
	}
	write(t, filepath.Join(a, "only", "f"), "x")
	write(t, filepath.Join(a, "file-here"), "x")
	write(t, filepath.Join(b, "file-here", "f"), "x")
	write(t, filepath.Join(b, ".hidden", "f"), "x")
	restrict(t, 0, filepath.Join(a, "both"), filepath.Join(b, "both"), filepath.Join(b, "in-right"),
		filepath.Join(a, "only"), filepath.Join(b, "file-here"), filepath.Join(b, ".hidden"))

	items, err := Compare(a, b)
	const want = "both:比較不可 file-here:比較不可 in-right:比較不可 in-right/deep/f:比較不可 in-right/g:比較不可 ok/f:同一 only:比較不可"
	if got := summary(items, err); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for i, want := range map[int]struct {
		left, right       Kind
		hasLeft, hasRight bool
		reason            string
	}{
		0: {UnreadableFolder, UnreadableFolder, true, true, "左のフォルダ both を読めません（読む権限がありません）。右のフォルダ both を読めません（読む権限がありません）。"},
		1: {File, UnreadableFolder, true, true, "右のフォルダ file-here を読めません（読む権限がありません）。"},
		2: {Folder, UnreadableFolder, true, true, "右のフォルダ in-right を読めません（読む権限がありません）。"},
		3: {File, Unknown, true, false, "右のフォルダ in-right を読めないため、この項目が右にあるか分かりません（読む権限がありません）。"},
		5: {File, File, true, true, ""},
		6: {UnreadableFolder, File, true, false, "左のフォルダ only を読めません（読む権限がありません）。"},
	} {
		it := items[i]
		if it.Left.Kind != want.left || it.Right.Kind != want.right || it.HasLeft != want.hasLeft || it.HasRight != want.hasRight {
			t.Errorf("%s: %+v", it.Rel, it)
		}
		if got := it.UnreadableReason(); got != want.reason {
			t.Errorf("%s: %q", it.Rel, got)
		}
	}
	// 左右を入れ替えても同じ
	if got := summary(Compare(b, a)); got != want {
		t.Errorf("逆: %s", got)
	}
}

// 名前の一覧だけを読めるフォルダでは、名前は分かるので、片側にしか無いファイルはそのまま「左のみ」と分かること
func TestCompareListOnlyFolder(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "A"), filepath.Join(dir, "B")
	for _, p := range []string{"s/f", "s/deep/g"} {
		write(t, filepath.Join(a, p), "x")
		write(t, filepath.Join(b, p), "x")
	}
	write(t, filepath.Join(a, "s", "new"), "x")
	restrict(t, 0o444, filepath.Join(b, "s"))

	items, err := Compare(a, b)
	if got := summary(items, err); got != "s/deep:比較不可 s/deep/g:比較不可 s/f:比較不可 s/new:左のみ" {
		t.Fatalf("%s", got)
	}
	if it := items[2]; it.Right.Kind != UnreadableFile || !it.HasRight || it.UnreadableReason() != "右の s/f の情報を読めません（読む権限がありません）。" {
		t.Errorf("%+v %s", it, it.UnreadableReason())
	}
	if _, err := Resolve(b, "s/new"); !errors.Is(err, ErrNoAccess) {
		t.Errorf("コピー先を調べられないのに %v", err)
	}
}

// 途中のフォルダがリンクで、リンク先を読めないときも、「左のみ」にしないこと
func TestCompareLinkToUnreadableFolder(t *testing.T) {
	dir := t.TempDir()
	a, b, s := filepath.Join(dir, "A"), filepath.Join(dir, "B"), filepath.Join(dir, "S")
	write(t, filepath.Join(a, "direct", "f"), "x")
	write(t, filepath.Join(a, "inside", "f"), "x")
	write(t, filepath.Join(a, "gone", "f"), "x")
	write(t, filepath.Join(s, "d", "f"), "x")
	write(t, filepath.Join(b, "z"), "x")
	symlink(t, "../S", filepath.Join(b, "direct"))
	symlink(t, "../S/d", filepath.Join(b, "inside"))
	symlink(t, "../nowhere", filepath.Join(b, "gone"))
	restrict(t, 0, s)

	items, err := Compare(a, b)
	const want = "direct:相違 direct/f:比較不可 gone:右のみ gone/f:左のみ inside:右のみ inside/f:比較不可 z:右のみ"
	if got := summary(items, err); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	for _, rel := range []string{"direct/f", "inside/f"} {
		if _, err := Resolve(b, rel); !errors.Is(err, ErrNoAccess) {
			t.Errorf("%s: %v", rel, err)
		}
	}
}

func TestReason(t *testing.T) {
	for want, err := range map[string]error{
		"読む権限がありません":   &fs.PathError{Op: "open", Path: "/x", Err: fs.ErrPermission},
		"フォルダが見つかりません": &fs.PathError{Op: "open", Path: "/x", Err: fs.ErrNotExist},
		"disk trouble": &fs.PathError{Op: "open", Path: "/x", Err: errors.New("disk trouble")},
	} {
		if got := Reason(err); got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}
