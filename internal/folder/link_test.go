package folder

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func symlink(t *testing.T, target, path string) string {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("リンクを作れない環境: %v", err)
	}
	return path
}

func summary(items []Item, err error) string {
	if err != nil {
		return err.Error()
	}
	var s []string
	for _, it := range items {
		s = append(s, fmt.Sprintf("%s:%v", it.Rel, it.Status))
	}
	return strings.Join(s, " ")
}

// 比較するフォルダ自体がシンボリックリンクでも、リンク先を直接指定したときと同じ結果になること
func TestCompareLinkedRoots(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "A"), filepath.Join(dir, "B")
	write(t, filepath.Join(a, "same.txt"), "x")
	write(t, filepath.Join(b, "same.txt"), "x")
	write(t, filepath.Join(a, "sub/diff.txt"), "1")
	write(t, filepath.Join(b, "sub/diff.txt"), "2")
	write(t, filepath.Join(a, "left.txt"), "x")
	write(t, filepath.Join(b, "right.txt"), "x")
	la := symlink(t, a, filepath.Join(dir, "la"))
	lb := symlink(t, "B", filepath.Join(dir, "lb")) // 相対パスのリンク
	lla := symlink(t, "la", filepath.Join(dir, "lla"))
	hidden := symlink(t, a, filepath.Join(dir, ".hidden"))

	const want = "left.txt:左のみ right.txt:右のみ same.txt:同一 sub/diff.txt:相違"
	for _, c := range [][2]string{{a, b}, {la, b}, {a, lb}, {la, lb}, {lla, lb}, {la + "/", b}, {hidden, b}} {
		if got := summary(Compare(c[0], c[1])); got != want {
			t.Errorf("%s と %s: %s", filepath.Base(c[0]), filepath.Base(c[1]), got)
		}
	}

	// コピーは、リンクを通してリンク先のフォルダに書かれ、リンクはリンクのまま残る
	if err := CopyFile(filepath.Join(la, "left.txt"), filepath.Join(lb, "new", "left.txt")); err != nil {
		t.Fatal(err)
	}
	if !SameContents(filepath.Join(a, "left.txt"), filepath.Join(b, "new", "left.txt")) {
		t.Error("リンク先のフォルダにコピーされていない")
	}
	if info, err := os.Lstat(lb); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Error("リンクが置き換わった")
	}
}

// リンク切れのフォルダは、空と取り違えずに比較をやめ、そこへのコピーはエラーになること
func TestBrokenLinkedRoot(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "A", "f.txt"), "x")
	broken := symlink(t, "nowhere", filepath.Join(dir, "broken"))
	loop := symlink(t, "loop", filepath.Join(dir, "loop"))
	for _, p := range []string{broken, loop} {
		if got := summary(Compare(filepath.Join(dir, "A"), p)); got != "右のフォルダを読めません（フォルダが見つかりません）: "+p {
			t.Errorf("%s: %s", filepath.Base(p), got)
		}
		if err := CopyFile(filepath.Join(dir, "A", "f.txt"), filepath.Join(p, "f.txt")); err == nil {
			t.Errorf("%s にコピーできてしまった", filepath.Base(p))
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "nowhere")); err == nil {
		t.Error("リンク切れの先にフォルダが作られた")
	}
}

// フォルダの中のリンクを一覧に出し、ファイルへのリンクは中身で、フォルダへのリンクはリンク先の場所で比べること
func TestCompareLinksInside(t *testing.T) {
	dir := t.TempDir()
	a, b, s := filepath.Join(dir, "A"), filepath.Join(dir, "B"), filepath.Join(dir, "S")
	write(t, filepath.Join(s, "one"), "1")
	write(t, filepath.Join(s, "one-too"), "1")
	write(t, filepath.Join(s, "two"), "2")
	write(t, filepath.Join(s, "d1", "x"), "x")
	write(t, filepath.Join(s, "d2", "x"), "x")
	pair := func(name, left, right string) { // "=" で始まるものは中身、それ以外はリンク先
		for root, v := range map[string]string{a: left, b: right} {
			if text, ok := strings.CutPrefix(v, "="); ok {
				write(t, filepath.Join(root, name), text)
			} else if v != "" {
				if err := os.MkdirAll(root, 0o755); err != nil {
					t.Fatal(err)
				}
				symlink(t, v, filepath.Join(root, name))
			}
		}
	}
	pair("01-file-link-same", "=1", "../S/one")
	pair("02-file-link-diff", "=1", "../S/two")
	pair("03-links-same-text", "../S/one", "../S/one-too")
	pair("04-links-diff-text", "../S/one", "../S/two")
	pair("05-link-only", "../S/one", "")
	pair("06-folder-links", "../S/d1", "../S/d1")
	pair("07-folder-links-diff", "../S/d1", "../S/d2")
	pair("08-folder-same-place", "../S/d1", s+"/d1")
	pair("09-folder-and-file", "../S/d1", "=1")
	pair("10-broken", "nowhere", "nowhere")
	pair("11-broken-diff", "nowhere", "=1")
	pair("12-loop", "12-loop", "12-loop")
	pair("13-up", "..", "..")
	pair("14-device", "/dev/null", "=")
	pair(".hidden", "../S/one", "")
	want := "01-file-link-same:同一 02-file-link-diff:相違 03-links-same-text:同一 04-links-diff-text:相違 " +
		"05-link-only:左のみ 06-folder-links:同一 07-folder-links-diff:相違 08-folder-same-place:同一 " +
		"09-folder-and-file:相違 10-broken:同一 11-broken-diff:相違 12-loop:同一 13-up:同一 14-device:相違"
	items, err := Compare(a, b)
	if got := summary(items, err); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	for i, k := range []Kind{File, File, File, File, File, Folder, Folder, Folder, Folder, Broken, Broken, Broken, Folder, Broken} {
		if items[i].Left.Kind != k {
			t.Errorf("%s の種類 = %v, want %v", items[i].Rel, items[i].Left.Kind, k)
		}
	}
	if it := items[1]; it.Left.Link != "" || it.Right.Link != "../S/two" || it.RightSize != 1 {
		t.Errorf("リンク先の情報: %+v", it)
	}
	// 親へ戻るリンクを、比較するフォルダに選んでも終わること
	if got := summary(Compare(filepath.Join(a, "13-up"), filepath.Join(b, "13-up"))); !strings.Contains(got, "S/d1/x:同一") {
		t.Errorf("up: %s", got)
	}
}

// 片側だけがフォルダへのリンクのとき、普通のフォルダの中のファイルを、リンク先の同じ名前のものと比べること
func TestCompareFolderWithLinkedFolder(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "A"), filepath.Join(dir, "B")
	write(t, filepath.Join(a, "sub", "deep", "same"), "1")
	write(t, filepath.Join(a, "sub", "diff"), "1")
	write(t, filepath.Join(a, "sub", "new"), "1")
	write(t, filepath.Join(dir, "S", "deep", "same"), "1")
	write(t, filepath.Join(dir, "S", "diff"), "2")
	write(t, filepath.Join(dir, "S", "only-in-link"), "x")
	write(t, filepath.Join(b, "f"), "x")
	symlink(t, "../S", filepath.Join(b, "sub"))
	const want = "f:%s sub:相違 sub/deep/same:同一 sub/diff:相違 sub/new:%s"
	got, err := Compare(a, b)
	if s := summary(got, err); s != fmt.Sprintf(want, "右のみ", "左のみ") {
		t.Errorf("%s", s)
	}
	if s := summary(Compare(b, a)); s != fmt.Sprintf(want, "左のみ", "右のみ") {
		t.Errorf("逆: %s", s)
	}
	if !got[3].Right.Via || got[3].Left.Via || got[1].Left.Kind != Folder || got[1].Left.Link != "" {
		t.Errorf("%+v %+v", got[1], got[3])
	}
}

// 書き込まれる本当の場所が分かり、書き込んではいけない場所は断ること
func TestResolve(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, s := filepath.Join(dir, "B"), filepath.Join(dir, "S")
	write(t, filepath.Join(b, "plain"), "x")
	write(t, filepath.Join(b, "folder", "x"), "x")
	write(t, filepath.Join(s, "f"), "shared")
	symlink(t, "../S/f", filepath.Join(b, "file-link"))
	symlink(t, "../S", filepath.Join(b, "folder-link"))
	symlink(t, "nowhere", filepath.Join(b, "broken"))
	symlink(t, "/dev/null", filepath.Join(b, "device"))
	root := symlink(t, "B", filepath.Join(dir, "root"))

	for rel, want := range map[string]Dest{
		"plain":             {b + "/plain", true, false},
		"new":               {b + "/new", false, false},
		"a/b/new":           {b + "/a/b/new", false, false},
		"file-link":         {s + "/f", true, true},
		"folder-link/f":     {s + "/f", true, true},
		"folder-link/a/new": {s + "/a/new", false, true},
	} {
		for _, r := range []string{b, root} { // ルートがリンクなのは、見えているとおりなので知らせない
			if got, err := Resolve(r, rel); err != nil || got != want {
				t.Errorf("%s: %+v %v, want %+v", rel, got, err, want)
			}
		}
	}
	for rel, want := range map[string]error{
		"folder": ErrNotFile, "folder-link": ErrNotFile, "device": ErrNotFile, "plain/x": ErrNotFolder,
		"broken": ErrBrokenLink, "broken/x": ErrBrokenLink,
	} {
		if d, err := Resolve(b, rel); !errors.Is(err, want) {
			t.Errorf("%s: %+v %v, want %v", rel, d, err, want)
		}
	}
	if _, err := os.Lstat(filepath.Join(b, "a")); err == nil {
		t.Error("調べただけなのにフォルダが作られた")
	}
}

// CopyFile は、リンクを通して黙ってリンク先を書き換えたり、リンク切れの先にファイルを作ったりしないこと
func TestCopyFileRefusesLinks(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	write(t, src, "new")
	write(t, filepath.Join(dir, "shared"), "shared")
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := symlink(t, "shared", filepath.Join(dir, "link"))
	broken := symlink(t, "nowhere", filepath.Join(dir, "broken"))
	for dst, want := range map[string]error{link: ErrLinkChanged, broken: ErrLinkChanged, filepath.Join(dir, "folder"): ErrNotFile} {
		if err := CopyFile(src, dst); !errors.Is(err, want) {
			t.Errorf("%s: %v", filepath.Base(dst), err)
		}
	}
	if got, _ := os.ReadFile(link); string(got) != "shared" {
		t.Errorf("リンク先が変わった: %q", got)
	}
	if _, err := os.Lstat(filepath.Join(dir, "nowhere")); err == nil {
		t.Error("リンク切れの先にファイルが作られた")
	}

	// コピー元がリンクのときは、リンク先の中身が普通のファイルとしてコピーされる
	dst := filepath.Join(dir, "copied")
	if err := CopyFile(link, dst); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(dst); err != nil || !info.Mode().IsRegular() || !SameContents(link, dst) {
		t.Errorf("%v %v", info, err)
	}
}
