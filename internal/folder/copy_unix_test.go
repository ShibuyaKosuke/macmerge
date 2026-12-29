//go:build darwin || linux

package folder

import (
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// limitFileSize は、このテストの間、size バイトより先の書き込みを失敗させる（ディスクがいっぱいになる代わり）。
// go test が裏で書く記録（数百 KB）も止まるとテストが失敗するので、size はそれより十分大きくする。
func limitFileSize(t *testing.T, size uint64) {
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
	t.Cleanup(func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
			t.Error(err)
		}
		signal.Reset(syscall.SIGXFSZ)
	})
}

// 書き込みが途中で本当に失敗しても、コピー先が元のまま残ること
func TestCopyFileWriteFails(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	write(t, src, strings.Repeat("new\n", 400_000))
	write(t, filepath.Join(dir, "B", "dst"), "important")
	before := snapshot(t, dir)
	limitFileSize(t, 1<<20)
	for _, name := range []string{"dst", "new"} {
		if err := CopyFile(src, filepath.Join(dir, "B", name)); !errors.Is(err, syscall.EFBIG) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if snapshot(t, dir) != before {
		t.Error("コピー先が変わったか、余分なファイルが残った")
	}
}

// 上書きしても、コピー先に付いていた Finder のタグなどが残ること
func TestCopyKeepsAttrs(t *testing.T) {
	const name = "user.macmerge-test"
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	write(t, src, "new")
	write(t, dst, "old")
	if err := unix.Setxattr(dst, name, []byte("tag"), 0); err != nil {
		t.Skipf("拡張属性を使えない環境: %v", err)
	}
	if err := unix.Setxattr(src, name+"-src", []byte("x"), 0); err != nil {
		t.Fatal(err)
	}
	if err := CopyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 16)
	if n, err := unix.Getxattr(dst, name, buf); err != nil || string(buf[:n]) != "tag" {
		t.Errorf("%q %v", buf, err)
	}
	if _, err := unix.Getxattr(dst, name+"-src", buf); err == nil {
		t.Error("コピー元の属性が付いた")
	}
	if got, _ := os.ReadFile(dst); string(got) != "new" {
		t.Errorf("%q", got)
	}
}
