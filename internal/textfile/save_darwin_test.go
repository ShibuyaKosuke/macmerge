//go:build cgo

package textfile

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func command(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return string(out)
}

// aclOf は、ls -le で見える ACL の行を返す（無ければ空）。
func aclOf(t *testing.T, path string) string {
	t.Helper()
	_, acl, _ := strings.Cut(strings.TrimSpace(command(t, "/bin/ls", "-lde", path)), "\n")
	return acl
}

func createdAt(t *testing.T, path string) time.Time {
	t.Helper()
	b := mustStat(t, path).Sys().(*syscall.Stat_t).Birthtimespec
	return time.Unix(b.Sec, b.Nsec)
}

// 保存しても、作成日と ACL が残ること。何度保存しても、リンクから保存しても同じ
func TestSaveKeepsCreatedAndACL(t *testing.T) {
	real := writeTemp(t, []byte("old\n"))
	// 更新日を過去にすると、作成日もその日になる
	want := time.Date(2020, 2, 3, 4, 5, 6, 0, time.Local)
	if err := os.Chtimes(real, want, want); err != nil {
		t.Fatal(err)
	}
	if got := createdAt(t, real); !got.Equal(want) {
		t.Skipf("作成日を変えられないディスク: %v", got)
	}
	command(t, "/bin/chmod", "+a", "everyone allow read,execute", real)
	command(t, "/bin/chmod", "+a", "everyone deny writeextattr", real)
	acl := aclOf(t, real)
	if strings.Count(acl, "everyone") != 2 {
		t.Fatalf("ACL を付けられない: %q", acl)
	}
	link := filepath.Join(filepath.Dir(real), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{real, real, link} {
		f, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		f.Lines = append(f.Lines, "new")
		if err := f.Save(); err != nil {
			t.Fatal(err)
		}
		if got := createdAt(t, real); !got.Equal(want) {
			t.Errorf("作成日 = %v, want %v", got, want)
		}
		if got := aclOf(t, real); got != acl {
			t.Errorf("ACL = %q, want %q", got, acl)
		}
	}
	if got := string(mustRead(t, real)); got != "old\nnew\nnew\nnew\n" {
		t.Errorf("中身 = %q", got)
	}
}

// ACL の無いファイルに、保存しただけでフォルダの ACL が付かないこと。新しいファイルには、いつもどおり付くこと
func TestSaveAddsNoInheritedACL(t *testing.T) {
	path := writeTemp(t, []byte("old\n"))
	dir := filepath.Dir(path)
	command(t, "/bin/chmod", "+a", "everyone allow read,file_inherit", dir)
	created := filepath.Join(dir, "created")
	for _, p := range []string{path, created} {
		f, err := Load(p)
		if err != nil {
			t.Fatal(err)
		}
		f.Lines = []string{"new"}
		if err := f.Save(); err != nil {
			t.Fatal(err)
		}
	}
	if got := aclOf(t, path); got != "" {
		t.Errorf("ACL が付いた: %q", got)
	}
	if got := aclOf(t, created); !strings.Contains(got, "inherited") {
		t.Errorf("新しいファイルの ACL = %q", got)
	}
}

// 削除を禁止する ACL の付いたファイルにも保存でき、作成日と ACL が残り、一時ファイルは残らないこと。
// 新しいファイルにも、フォルダから同じ ACL が自動で付くことがある
func TestSaveUndeletable(t *testing.T) {
	path := writeTemp(t, []byte("old\n"))
	dir := filepath.Dir(path)
	created := filepath.Join(dir, "created")
	t.Cleanup(func() { _ = exec.Command("/bin/chmod", "-RN", dir).Run() }) // 後片付けで消せるように
	command(t, "/bin/chmod", "+a", "everyone allow read", path)
	command(t, "/bin/chmod", "+a", "everyone deny delete", path)
	command(t, "/bin/chmod", "+a", "everyone deny delete,file_inherit,only_inherit", dir)
	if err := os.Rename(path, path+"-moved"); err == nil {
		t.Fatal("ACL が効いていない")
	}
	acl, want := aclOf(t, path), createdAt(t, path)
	for _, save := range []func(*File) error{(*File).Save, (*File).Overwrite} {
		for _, p := range []string{path, created} {
			f, err := Load(p)
			if err != nil {
				t.Fatal(err)
			}
			f.Lines, f.TrailingNewline = append(f.Lines, "new"), true
			if err := save(f); err != nil {
				t.Fatalf("%s: %v", filepath.Base(p), err)
			}
		}
	}
	if got := string(mustRead(t, path)); got != "old\nnew\nnew\n" {
		t.Errorf("中身 = %q", got)
	}
	if got := string(mustRead(t, created)); got != "new\nnew\n" {
		t.Errorf("新しいファイルの中身 = %q", got)
	}
	if got := createdAt(t, path); !got.Equal(want) {
		t.Errorf("作成日 = %v, want %v", got, want)
	}
	if got := aclOf(t, path); got != acl {
		t.Errorf("ACL = %q, want %q", got, acl)
	}
	if got := aclOf(t, created); !strings.Contains(got, "inherited deny delete") {
		t.Errorf("新しいファイルの ACL = %q", got)
	}
	if got, want := fileNames(t, dir), "created "+filepath.Base(path); got != want {
		t.Errorf("ファイル = %q, want %q", got, want)
	}
}
