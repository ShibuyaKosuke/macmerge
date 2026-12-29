package folder

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCompare(t *testing.T) {
	l, r := t.TempDir(), t.TempDir()
	write(t, filepath.Join(l, "same.txt"), "hello")
	write(t, filepath.Join(r, "same.txt"), "hello")
	write(t, filepath.Join(l, "sub/diff.txt"), "aaa")
	write(t, filepath.Join(r, "sub/diff.txt"), "aab")
	write(t, filepath.Join(l, "left.txt"), "x")
	write(t, filepath.Join(r, "right.txt"), "y")
	write(t, filepath.Join(l, ".git/config"), "hidden")

	got := map[string]Status{}
	items, err := Compare(l, r)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		got[it.Rel] = it.Status
	}
	want := map[string]Status{
		"same.txt": Identical, "sub/diff.txt": Different,
		"left.txt": LeftOnly, "right.txt": RightOnly,
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %v want %v", k, got[k], v)
		}
	}

	if err := CopyFile(filepath.Join(l, "sub/diff.txt"), filepath.Join(r, "sub/diff.txt")); err != nil {
		t.Fatal(err)
	}
	if !SameContents(filepath.Join(l, "sub/diff.txt"), filepath.Join(r, "sub/diff.txt")) {
		t.Fatal("copy failed")
	}
}

func TestSameContentsLarge(t *testing.T) {
	d := t.TempDir()
	big := make([]byte, 200*1024)
	write(t, filepath.Join(d, "a"), string(big))
	big[150*1024] = 1
	write(t, filepath.Join(d, "b"), string(big))
	if SameContents(filepath.Join(d, "a"), filepath.Join(d, "b")) {
		t.Fatal("should differ")
	}
	if !SameContents(filepath.Join(d, "a"), filepath.Join(d, "a")) {
		t.Fatal("should match")
	}
}
