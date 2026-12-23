package folder

import (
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

func summary(items []Item) string {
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

// リンク切れのフォルダは空として扱い、そこへのコピーはエラーになること
func TestBrokenLinkedRoot(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "A", "f.txt"), "x")
	broken := symlink(t, "nowhere", filepath.Join(dir, "broken"))
	loop := symlink(t, "loop", filepath.Join(dir, "loop"))
	for _, p := range []string{broken, loop} {
		if got := summary(Compare(filepath.Join(dir, "A"), p)); got != "f.txt:左のみ" {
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

// 自分や親へ戻るリンクがあっても終わること。フォルダの中のリンクは比較の対象にしない
func TestCompareLinksInside(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "A"), filepath.Join(dir, "B")
	write(t, filepath.Join(a, "f.txt"), "x")
	write(t, filepath.Join(b, "f.txt"), "x")
	up := symlink(t, "..", filepath.Join(a, "up"))
	self := symlink(t, a, filepath.Join(a, "self"))
	symlink(t, "f.txt", filepath.Join(a, "file-link"))
	symlink(t, "nowhere", filepath.Join(a, "broken"))

	for _, left := range []string{a, self} { // self は、自分を含むフォルダへのリンク
		if got := summary(Compare(left, b)); got != "f.txt:同一" {
			t.Errorf("%s: %s", filepath.Base(left), got)
		}
	}
	if got := summary(Compare(up, dir)); got != "A/f.txt:同一 B/f.txt:同一" {
		t.Errorf("up: %s", got)
	}
}
