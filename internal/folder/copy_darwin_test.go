//go:build cgo

package folder

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func chmod(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("/bin/chmod", args...).CombinedOutput(); err != nil {
		t.Fatalf("chmod %v: %v\n%s", args, err, out)
	}
}

// aclOf は、ls -le で見える ACL の行を返す（無ければ空）。
func aclOf(t *testing.T, path string) string {
	t.Helper()
	out, err := exec.Command("/bin/ls", "-lde", path).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	_, acl, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return acl
}

func createdAt(t *testing.T, path string) time.Time {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	b := info.Sys().(*syscall.Stat_t).Birthtimespec
	return time.Unix(b.Sec, b.Nsec)
}

func setTime(t *testing.T, path string, when time.Time) {
	t.Helper()
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

// 上書きしても、コピー先の作成日と ACL が残り、コピー元のものは付かないこと。
// コピー元の更新日が、コピー先の作成日より前でも後でも、削除を禁止する ACL が付いていても同じ
func TestCopyKeepsCreatedAndACL(t *testing.T) {
	created := time.Date(2020, 2, 3, 4, 5, 6, 0, time.Local)
	for name, acl := range map[string]string{"ACL なし": "", "ふつうの ACL": "everyone allow read", "削除を禁止する ACL": "everyone deny delete"} {
		for _, modified := range []time.Time{created.AddDate(-1, 0, 0), created.AddDate(1, 0, 0)} {
			t.Run(name+"/"+modified.Format("2006"), func(t *testing.T) {
				dir := t.TempDir()
				t.Cleanup(func() { _ = exec.Command("/bin/chmod", "-RN", dir).Run() }) // 後片付けで消せるように
				src, dst := filepath.Join(dir, "A", "f"), filepath.Join(dir, "B", "f")
				write(t, src, "new")
				write(t, dst, "old")
				setTime(t, src, modified)
				setTime(t, dst, created) // 更新日を過去にすると、作成日もその日になる
				if got := createdAt(t, dst); !got.Equal(created) {
					t.Skipf("作成日を変えられないディスク: %v", got)
				}
				chmod(t, "+a", "everyone deny writeextattr", src)
				chmod(t, "+a", "everyone allow execute,file_inherit,only_inherit", filepath.Dir(dst)) // 自動で付く分も、残さない
				if acl != "" {
					chmod(t, "+a", acl, dst)
				}
				before := aclOf(t, dst)
				if (before != "") != (acl != "") {
					t.Fatalf("ACL = %q", before)
				}
				for range 2 {
					if err := CopyFile(src, dst); err != nil {
						t.Fatal(err)
					}
				}
				info, err := os.Stat(dst)
				if err != nil || !info.ModTime().Equal(modified) || !SameContents(src, dst) {
					t.Errorf("更新日 = %v, want %v, %v", info.ModTime(), modified, err)
				}
				if got := createdAt(t, dst); !got.Equal(created) {
					t.Errorf("作成日 = %v, want %v", got, created)
				}
				if got := aclOf(t, dst); got != before {
					t.Errorf("ACL = %q, want %q", got, before)
				}
				if files, _ := os.ReadDir(filepath.Dir(dst)); len(files) != 1 {
					t.Errorf("余分なファイルが残った: %v", files)
				}
			})
		}
	}
}

// フォルダの設定で、新しいファイルに削除を禁止する ACL が自動で付くときも、コピーできて、その ACL が付くこと
func TestCopyNewFileInheritsUndeletable(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(func() { _ = exec.Command("/bin/chmod", "-RN", dir).Run() })
	src, dst := filepath.Join(dir, "A", "f"), filepath.Join(dir, "B", "f")
	write(t, src, "new")
	if err := os.Mkdir(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	chmod(t, "+a", "everyone deny delete,file_inherit,only_inherit", filepath.Dir(dst))
	if err := CopyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	if got := aclOf(t, dst); !strings.Contains(got, "inherited deny delete") {
		t.Errorf("ACL = %q", got)
	}
	if files, _ := os.ReadDir(filepath.Dir(dst)); len(files) != 1 || !SameContents(src, dst) {
		t.Errorf("中身が違うか、余分なファイルが残った: %v", files)
	}
}
