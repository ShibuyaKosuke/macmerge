//go:build darwin || linux

package textfile

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// limitFileSize は、size バイトより先の書き込みを失敗させる（ディスクがいっぱいになる代わり）。
// 返した関数を呼ぶか、テストが終わると、元に戻る。
// go test が裏で書く記録（数百 KB）も止まるとテストが失敗するので、size はそれより十分大きくする。
func limitFileSize(t *testing.T, size uint64) (restore func()) {
	t.Helper()
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
		t.Skip(err)
	}
	signal.Ignore(syscall.SIGXFSZ)
	limit := old
	limit.Cur = size
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Skip(err)
	}
	restore = func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() {
		restore()
		signal.Reset(syscall.SIGXFSZ)
	})
	return restore
}

func fileNames(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return strings.Join(names, " ")
}

// 書き込みが途中で失敗したとき、元のファイルと編集中の内容が残り、一時ファイルは残らないこと。
// 書き込めるようになったら、そのまま保存し直せること
func TestSaveFailsHalfway(t *testing.T) {
	saves := map[string]func(*File) error{"保存": (*File).Save, "上書き保存": (*File).Overwrite}
	for name, save := range saves {
		for _, kind := range []string{"元のファイルがある", "新しいファイル", "リンク"} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "f")
				orig := "important\n"
				switch kind {
				case "元のファイルがある":
					if err := os.WriteFile(path, []byte(orig), 0o640); err != nil {
						t.Fatal(err)
					}
				case "リンク":
					if err := os.WriteFile(filepath.Join(dir, "real"), []byte(orig), 0o640); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink("real", path); err != nil {
						t.Fatal(err)
					}
				}
				before := fileNames(t, dir)
				f, err := Load(path)
				if err != nil {
					t.Fatal(err)
				}
				edited := strings.Repeat("new\n", 400_000)
				f.Lines, f.TrailingNewline = strings.Split(strings.TrimSuffix(edited, "\n"), "\n"), true

				restore := limitFileSize(t, 1<<20)
				if err := save(f); !errors.Is(err, syscall.EFBIG) {
					t.Fatalf("err = %v", err)
				}
				if got := fileNames(t, dir); got != before {
					t.Errorf("ファイル = %q, want %q", got, before)
				}
				if kind != "新しいファイル" && string(mustRead(t, path)) != orig {
					t.Error("元のファイルが変わった")
				}
				if f.Serialize() != edited {
					t.Error("編集中の内容が変わった")
				}

				restore()
				if err := f.Save(); err != nil {
					t.Fatal(err)
				}
				if string(mustRead(t, path)) != edited {
					t.Error("保存し直した内容が違う")
				}
			})
		}
	}
}

// 書き込みが禁止されているファイルには、保存も上書き保存もせず、編集中の内容を残すこと。
// 禁止を外せば、そのまま保存し直せること
func TestSaveRefusesReadOnly(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("管理者は、書き込みを禁止したファイルにも書ける")
	}
	for name, save := range map[string]func(*File) error{"保存": (*File).Save, "上書き保存": (*File).Overwrite} {
		for _, link := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/リンク=%v", name, link), func(t *testing.T) {
				real := writeTemp(t, []byte("protected\n"))
				path := real
				if link {
					path = filepath.Join(filepath.Dir(real), "link")
					if err := os.Symlink(real, path); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.Chmod(real, 0o444); err != nil {
					t.Fatal(err)
				}
				before, names := mustStat(t, real), fileNames(t, filepath.Dir(real))
				f, err := Load(path)
				if err != nil {
					t.Fatal(err)
				}
				f.Lines = []string{"mine"}
				if err := save(f); !errors.Is(err, ErrReadOnly) {
					t.Fatalf("err = %v, want ErrReadOnly", err)
				}
				after := mustStat(t, real)
				if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) || string(mustRead(t, real)) != "protected\n" {
					t.Error("元のファイルが変わった")
				}
				if got := fileNames(t, filepath.Dir(real)); got != names {
					t.Errorf("ファイル = %q, want %q", got, names)
				}

				// 別ファイルには保存でき、その新しいファイルは編集できる
				copied, err := f.SaveCopy()
				if err != nil {
					t.Fatal(err)
				}
				if string(mustRead(t, copied)) != "mine\n" || mustStat(t, copied).Mode().Perm() != 0o644 {
					t.Errorf("別ファイル: %q %v", mustRead(t, copied), mustStat(t, copied).Mode())
				}

				if err := os.Chmod(real, 0o644); err != nil {
					t.Fatal(err)
				}
				if err := save(f); err != nil {
					t.Fatal(err)
				}
				if string(mustRead(t, real)) != "mine\n" {
					t.Error("保存し直した内容が違う")
				}
			})
		}
	}
}

func mustStat(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

// 保存しても、Finder のタグなどの拡張属性と権限が残ること。何度保存しても、リンクから保存しても同じ
func TestSaveKeepsAttrs(t *testing.T) {
	attrs := map[string]string{"user.macmerge-tag": "赤\n6\x00bin", "user.macmerge-empty": "", "user.macmerge-long": strings.Repeat("x", 2000)}
	real := writeTemp(t, []byte("old\n"))
	for name, value := range attrs {
		if err := unix.Setxattr(real, name, []byte(value), 0); err != nil {
			t.Skipf("拡張属性を使えない環境: %v", err)
		}
	}
	if err := os.Chmod(real, 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(filepath.Dir(real), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{real, link} {
		f, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		for i, save := range []func(*File) error{(*File).Save, (*File).Overwrite} {
			want := fmt.Sprint(filepath.Base(path), i)
			f.Lines = []string{want}
			if err := save(f); err != nil {
				t.Fatal(err)
			}
			if got := string(mustRead(t, real)); got != want+"\n" {
				t.Errorf("中身 = %q, want %q", got, want)
			}
			if mode := mustStat(t, real).Mode(); mode != 0o640 {
				t.Errorf("権限 = %v", mode)
			}
			for name, value := range attrs {
				buf := make([]byte, 4096)
				n, err := unix.Getxattr(real, name, buf)
				if err != nil || string(buf[:n]) != value {
					t.Errorf("%s: %q %v", name, buf[:max(n, 0)], err)
				}
			}
		}
	}
}
