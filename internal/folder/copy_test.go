package folder

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// 左右が同じ実体を指すとき、コピーで中身を空にしないこと
func TestCopyFileOntoItself(t *testing.T) {
	link := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Skipf("リンクを作れない環境: %v", err)
		}
	}
	cases := map[string]func(t *testing.T, dir, src string) (dst string){
		"同じパス": func(t *testing.T, dir, src string) string { return src },
		"書き方の違う同じパス": func(t *testing.T, dir, src string) string {
			return dir + "/A/sub/../sub/./f.txt"
		},
		"フォルダへのシンボリックリンク": func(t *testing.T, dir, src string) string {
			link(t, os.Symlink(filepath.Join(dir, "A"), filepath.Join(dir, "B")))
			return filepath.Join(dir, "B", "sub", "f.txt")
		},
		"途中のフォルダがリンク": func(t *testing.T, dir, src string) string {
			write(t, filepath.Join(dir, "B", "other.txt"), "x")
			link(t, os.Symlink(filepath.Join(dir, "A", "sub"), filepath.Join(dir, "B", "sub")))
			return filepath.Join(dir, "B", "sub", "f.txt")
		},
		"入れ子で、内側が外側へのリンク": func(t *testing.T, dir, src string) string {
			link(t, os.Symlink(filepath.Join(dir, "A"), filepath.Join(dir, "A", "inner")))
			return filepath.Join(dir, "A", "inner", "sub", "f.txt")
		},
		"ファイルへのシンボリックリンク": func(t *testing.T, dir, src string) string {
			dst := filepath.Join(dir, "link.txt")
			link(t, os.Symlink(src, dst))
			return dst
		},
		"ハードリンク": func(t *testing.T, dir, src string) string {
			dst := filepath.Join(dir, "hard.txt")
			link(t, os.Link(src, dst))
			return dst
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			src := filepath.Join(dir, "A", "sub", "f.txt")
			write(t, src, "important")
			dst := setup(t, dir, src)
			for _, p := range [][2]string{{src, dst}, {dst, src}} {
				if err := CopyFile(p[0], p[1]); !errors.Is(err, ErrSameFile) {
					t.Errorf("CopyFile のエラー = %v, want ErrSameFile", err)
				}
				if got, _ := os.ReadFile(src); string(got) != "important" {
					t.Fatalf("中身が変わった: %q", got)
				}
			}
		})
	}
}

// 片方がもう片方の中にあるフォルダどうしでも、別のファイルなら普通にコピーできること
func TestCopyBetweenNestedFolders(t *testing.T) {
	outer := t.TempDir()
	inner := filepath.Join(outer, "inner")
	write(t, filepath.Join(outer, "f.txt"), "outer version")
	write(t, filepath.Join(inner, "f.txt"), "in")
	if err := CopyFile(filepath.Join(outer, "f.txt"), filepath.Join(inner, "f.txt")); err != nil {
		t.Fatal(err)
	}
	// 短い内容で上書きしても、前の内容の残りが付かないこと
	write(t, filepath.Join(outer, "f.txt"), "x")
	if err := CopyFile(filepath.Join(outer, "f.txt"), filepath.Join(inner, "f.txt")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(inner, "f.txt")); string(got) != "x" {
		t.Fatalf("got %q", got)
	}
}
