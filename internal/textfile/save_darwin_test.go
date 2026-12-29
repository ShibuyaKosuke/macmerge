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

// 削除を禁止する ACL があると入れ替えられない。そのときも、元のファイルが残り、一時ファイルは残らないこと
func TestSaveUndeletable(t *testing.T) {
	path := writeTemp(t, []byte("old\n"))
	command(t, "/bin/chmod", "+a", "everyone deny delete", path)
	t.Cleanup(func() { _ = exec.Command("/bin/chmod", "-N", path).Run() })
	acl, names := aclOf(t, path), fileNames(t, filepath.Dir(path))
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Lines = []string{"new"}
	want := "old\n"
	if err := f.Save(); err == nil {
		want = "new\n"
	}
	if got := string(mustRead(t, path)); got != want {
		t.Errorf("中身 = %q, want %q", got, want)
	}
	if got := aclOf(t, path); got != acl {
		t.Errorf("ACL = %q, want %q", got, acl)
	}
	if got := fileNames(t, filepath.Dir(path)); got != names {
		t.Errorf("ファイル = %q, want %q", got, names)
	}
}
