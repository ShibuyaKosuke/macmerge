//go:build darwin || linux

package textfile

import (
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// limitFileSize は、size バイトより先の書き込みを失敗させる（ディスクがいっぱいになる代わり）。
// 返した関数を呼ぶか、テストが終わると、元に戻る。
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
				edited := strings.Repeat("new\n", 50_000)
				f.Lines, f.TrailingNewline = strings.Split(strings.TrimSuffix(edited, "\n"), "\n"), true

				restore := limitFileSize(t, 64<<10)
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
