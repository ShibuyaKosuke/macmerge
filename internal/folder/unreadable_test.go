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

// ファイルだけを読めず、同じか違うかが分からないとき、「相違」や「同一」にしないこと
func TestCompareUnreadableFile(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "A"), filepath.Join(dir, "B")
	for _, name := range []string{"both", "left", "ok", "right", "size", "target"} {
		write(t, filepath.Join(a, name), "same")
		write(t, filepath.Join(b, name), "same")
	}
	write(t, filepath.Join(a, "diff"), "abc")
	write(t, filepath.Join(b, "diff"), "abd")
	write(t, filepath.Join(a, "only"), "x")
	write(t, filepath.Join(b, "size"), "longer")
	write(t, filepath.Join(a, "via"), "same")
	symlink(t, "target", filepath.Join(b, "via"))
	restrict(t, 0, filepath.Join(a, "both"), filepath.Join(b, "both"), filepath.Join(a, "left"), filepath.Join(b, "right"),
		filepath.Join(a, "only"), filepath.Join(b, "size"), filepath.Join(b, "target"))

	items, err := Compare(a, b)
	// 大きさの違うファイル（size）と、片側にしか無いファイル（only）は、中身を読めなくても分かる
	const want = "both:比較不可 diff:相違 left:比較不可 ok:同一 only:左のみ right:比較不可 size:相違 target:比較不可 via:比較不可"
	if got := summary(items, err); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for i, want := range map[int]struct {
		left, right Kind
		reason      string
	}{
		0: {UnreadableFile, UnreadableFile, "左の both を読めません（読む権限がありません）。右の both を読めません（読む権限がありません）。"},
		2: {UnreadableFile, File, "左の left を読めません（読む権限がありません）。"},
		5: {File, UnreadableFile, "右の right を読めません（読む権限がありません）。"},
		6: {File, File, ""},
		8: {File, UnreadableFile, "右の via を読めません（読む権限がありません）。"},
	} {
		it := items[i]
		if it.Left.Kind != want.left || it.Right.Kind != want.right || it.UnreadableReason() != want.reason {
			t.Errorf("%s: %+v %s", it.Rel, it, it.UnreadableReason())
		}
		if !it.HasLeft || !it.HasRight || it.LeftTime.IsZero() || it.RightTime.IsZero() {
			t.Errorf("%s: 分かっていることまで消えた: %+v", it.Rel, it)
		}
	}
	if it := items[8]; it.Right.Link != "target" {
		t.Errorf("リンク先が消えた: %+v", it.Right)
	}
}

// 比べている間に消えたり、読めなくなったりしたファイルを、「違う」としないこと（アクセス権を使わないので root でも試せる）
func TestCompareContentsErrors(t *testing.T) {
	dir := t.TempDir()
	file, gone := filepath.Join(dir, "f"), filepath.Join(dir, "gone")
	write(t, file, "x")
	if same, aerr, berr := CompareContents(file, gone); same || aerr != nil || !errors.Is(berr, fs.ErrNotExist) {
		t.Errorf("%v %v %v", same, aerr, berr)
	}
	// フォルダは、開けるが読めない
	if same, aerr, berr := CompareContents(dir, file); same || aerr == nil || berr != nil {
		t.Errorf("%v %v %v", same, aerr, berr)
	}
	e := Entry{}
	e.block("f", &fs.PathError{Op: "open", Path: "/x", Err: fs.ErrNotExist})
	if got := (Item{Left: e}).UnreadableReason(); got != "左の f を読めません（ファイルが見つかりません）。" {
		t.Errorf("%s", got)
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
	if it := items[2]; it.Right.Kind != UnreadableFile || !it.HasRight || it.UnreadableReason() != "右の s/f を読めません（読む権限がありません）。" {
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
