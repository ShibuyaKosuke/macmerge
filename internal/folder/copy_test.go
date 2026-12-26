package folder

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"
	"time"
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

// snapshot は、フォルダの中の全部のファイル（隠しファイルも）の名前・中身・権限・更新日時。
func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var s strings.Builder
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		s.WriteString(strings.Join([]string{path, info.Mode().String(), info.ModTime().String(), string(data)}, " ") + "\n")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return s.String()
}

// 途中で失敗したら、コピー先は元のまま残り、書きかけのファイルも残らないこと
func TestCopyFailureKeepsOriginal(t *testing.T) {
	boom := errors.New("boom")
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "B", "dst")
	write(t, src, "new")
	write(t, dst, "important")
	if err := os.Chmod(dst, 0o640); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	half := func() io.Reader { return io.MultiReader(strings.NewReader("half of the new"), iotest.ErrReader(boom)) }

	old, err := checkDest(info, dst)
	if err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, dir)
	if err := replace(half(), info, dst, old); !errors.Is(err, boom) {
		t.Errorf("上書き: %v", err)
	}
	if err := replace(half(), info, filepath.Join(dir, "B", "new"), nil); !errors.Is(err, boom) {
		t.Errorf("新規: %v", err)
	}
	if after := snapshot(t, dir); after != before {
		t.Errorf("前:\n%s後:\n%s", before, after)
	}
}

// コピーしている間に、ほかのアプリが保存したり作ったりしたファイルを、消さないこと
func TestCopyKeepsConcurrentChange(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	write(t, src, "new")
	info, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(path string){
		"その場で保存": func(path string) { write(t, path, "theirs") },
		"入れ替えて保存": func(path string) {
			write(t, path+"~", "theirs")
			if err := os.Rename(path+"~", path); err != nil {
				t.Fatal(err)
			}
		},
	} {
		for _, exists := range []bool{true, false} {
			dst := filepath.Join(t.TempDir(), "dst")
			var old fs.FileInfo
			if exists {
				write(t, dst, "original")
				if old, err = checkDest(info, dst); err != nil {
					t.Fatal(err)
				}
			}
			during := readerFunc(func([]byte) (int, error) { change(dst); return 0, io.EOF })
			if err := replace(during, info, dst, old); !errors.Is(err, ErrDestChanged) {
				t.Errorf("%s（元のファイル %v）: %v", name, exists, err)
			}
			if got, _ := os.ReadFile(dst); string(got) != "theirs" {
				t.Errorf("%s（元のファイル %v）: %q", name, exists, got)
			}
			if files, _ := os.ReadDir(filepath.Dir(dst)); len(files) != 1 {
				t.Errorf("余分なファイルが残った: %v", files)
			}
		}
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// 上書きでは、コピー先の権限が残り、更新日時はコピー元と同じになること。新しいファイルの権限は、コピー元と同じになること
func TestCopyModeAndTime(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	write(t, src, "new")
	when := time.Date(2020, 1, 2, 3, 4, 5, 0, time.Local)
	if err := errors.Join(os.Chmod(src, 0o700), os.Chtimes(src, when, when)); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "B", "old")
	write(t, old, "old")
	if err := os.Chmod(old, 0o640); err != nil {
		t.Fatal(err)
	}
	for dst, mode := range map[string]fs.FileMode{old: 0o640, filepath.Join(dir, "B", "sub", "new"): 0o700} {
		if err := CopyFile(src, dst); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(dst)
		if err != nil || info.Mode() != mode || !info.ModTime().Equal(when) || !SameContents(src, dst) {
			t.Errorf("%s: %v %v %v", filepath.Base(dst), info.Mode(), info.ModTime(), err)
		}
		if files, _ := os.ReadDir(filepath.Dir(dst)); strings.HasPrefix(files[0].Name(), ".macmerge") {
			t.Errorf("一時ファイルが残った: %v", files)
		}
	}
}

// 書き込みを禁止したファイルは、入れ替えでも上書きしないこと
func TestCopyRefusesReadOnly(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("管理者は、書き込みを禁止したファイルにも書ける")
	}
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	write(t, src, "new")
	write(t, dst, "protected")
	if err := os.Chmod(dst, 0o444); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, dir)
	if err := CopyFile(src, dst); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("%v", err)
	}
	if after := snapshot(t, dir); after != before {
		t.Errorf("前:\n%s後:\n%s", before, after)
	}
}

func TestCopyErrorMessage(t *testing.T) {
	full := &fs.PathError{Op: "write", Path: "/x/.macmerge-1.tmp", Err: syscall.ENOSPC}
	for _, c := range []struct {
		err       error
		overwrite bool
		want      string
	}{
		{full, true, "空き容量が足りないため、コピーしませんでした。\nコピー先のファイルは元のままです"},
		{full, false, "空き容量が足りないため、コピーしませんでした。\nコピー先にファイルは作っていません"},
		{io.ErrUnexpectedEOF, true, "コピーできませんでした。\nコピー先のファイルは元のままです"},
	} {
		if got := copyError(c.err, c.overwrite); !strings.Contains(got.Error(), c.want) || strings.Contains(got.Error(), ".macmerge") {
			t.Errorf("%v", got)
		}
	}
}
