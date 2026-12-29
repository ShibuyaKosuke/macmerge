package fileattr

import (
	"errors"
	"maps"
	"syscall"
	"testing"
)

type fakeACL string

func (a fakeACL) deniesDelete() bool { return a == "削除禁止" }
func (fakeACL) free()                {}

type fakeFile struct {
	data string
	acl  fakeACL // 空なら、付いていない
}

// fakeDisk は、Mac のように、削除を禁止したファイルの移動と入れ替えを断る。
type fakeDisk struct {
	files map[string]fakeFile
	fail  func(op string) error // 途中で失敗させる
	log   []string
}

func (d *fakeDisk) do(op string) error {
	d.log = append(d.log, op)
	if d.fail != nil {
		return d.fail(op)
	}
	return nil
}

func (d *fakeDisk) ops() ops {
	return ops{
		getACL: func(path string) (acl, error) {
			if err := d.do("get " + path); err != nil {
				return nil, err
			}
			if a := d.files[path].acl; a != "" {
				return a, nil
			}
			return nil, nil
		},
		setACL: func(path string, a acl) error {
			f, ok := d.files[path]
			if !ok {
				return syscall.ENOENT
			}
			f.acl = ""
			if a != nil {
				f.acl = a.(fakeACL)
			}
			if err := d.do("set " + path + " " + string(f.acl)); err != nil {
				return err
			}
			d.files[path] = f
			return nil
		},
		rename: func(from, to string) error {
			if err := d.do("rename"); err != nil {
				return err
			}
			if d.files[from].acl.deniesDelete() || d.files[to].acl.deniesDelete() {
				return syscall.EACCES
			}
			d.files[to] = d.files[from]
			delete(d.files, from)
			return nil
		},
	}
}

// 入れ替えたあとも、上書きなら元のファイルの ACL が、新しいファイルならフォルダから自動で付いた ACL が残ること
func TestReplaceKeepsACL(t *testing.T) {
	acls := []fakeACL{"", "ふつう", "削除禁止"}
	for _, inherited := range acls {
		d := &fakeDisk{files: map[string]fakeFile{"tmp": {"new", inherited}}}
		if err := replace(d.ops(), "tmp", "dst", false); err != nil {
			t.Errorf("新規（%s）: %v", inherited, err)
		}
		if want := map[string]fakeFile{"dst": {"new", inherited}}; !maps.Equal(d.files, want) {
			t.Errorf("新規 = %v, want %v", d.files, want)
		}
		for _, old := range acls {
			d := &fakeDisk{files: map[string]fakeFile{"tmp": {"new", inherited}, "dst": {"old", old}}}
			if err := replace(d.ops(), "tmp", "dst", true); err != nil {
				t.Errorf("上書き（%s、自動 %s）: %v", old, inherited, err)
			}
			if want := map[string]fakeFile{"dst": {"new", old}}; !maps.Equal(d.files, want) {
				t.Errorf("上書き = %v, want %v", d.files, want)
			}
		}
	}
}

// ふつうの ACL では、元のファイルの ACL を一度も外さないこと
func TestReplaceTouchesOnlyUndeletable(t *testing.T) {
	d := &fakeDisk{files: map[string]fakeFile{"tmp": {"new", ""}, "dst": {"old", "ふつう"}}}
	d.fail = func(op string) error {
		if op == "set dst " {
			t.Error("元のファイルの ACL を外した")
		}
		return nil
	}
	if err := replace(d.ops(), "tmp", "dst", true); err != nil {
		t.Fatal(err)
	}
}

// どの操作で失敗しても、中身が元のままなら ACL も元のままで、入れ替わっていれば ErrACLLost で分かること
func TestReplaceFailures(t *testing.T) {
	boom := errors.New("boom")
	for _, old := range []fakeACL{"", "ふつう", "削除禁止"} {
		dry := &fakeDisk{files: map[string]fakeFile{"tmp": {"new", ""}, "dst": {"old", old}}}
		if err := replace(dry.ops(), "tmp", "dst", true); err != nil {
			t.Fatal(err)
		}
		for i, step := range dry.log {
			n := 0
			d := &fakeDisk{files: map[string]fakeFile{"tmp": {"new", ""}, "dst": {"old", old}}}
			d.fail = func(string) error {
				if n++; n == i+1 {
					return boom
				}
				return nil
			}
			err := replace(d.ops(), "tmp", "dst", true)
			switch dst := d.files["dst"]; {
			case errors.Is(err, ErrACLLost):
				if dst.data != "new" {
					t.Errorf("%s「%s」: 中身 = %q", old, step, dst.data)
				}
			case err != nil:
				if dst != (fakeFile{"old", old}) {
					t.Errorf("%s「%s」: 元のファイルが変わった: %v", old, step, dst)
				}
			case dst.data != "new": // ACL に対応していないディスクでは、ACL なしで入れ替える
				t.Errorf("%s「%s」: 成功なのに中身 = %q", old, step, dst.data)
			}
			if undeletable := old == "削除禁止" && (step == "set tmp " || step == "set dst "); errors.Is(err, ErrUndeletable) != undeletable {
				t.Errorf("%s「%s」: %v", old, step, err)
			}
		}
	}
}

// 入れ替えにも、ACL の付け直しにも失敗したら、両方の理由を伝えること
func TestReplaceRestoreFails(t *testing.T) {
	d := &fakeDisk{files: map[string]fakeFile{"tmp": {"new", ""}, "dst": {"old", "削除禁止"}}}
	d.fail = func(op string) error {
		switch op {
		case "rename":
			return syscall.EACCES
		case "set dst 削除禁止":
			return syscall.EIO
		}
		return nil
	}
	err := replace(d.ops(), "tmp", "dst", true)
	if !errors.Is(err, syscall.EACCES) || !errors.Is(err, syscall.EIO) || errors.Is(err, ErrACLLost) || d.files["dst"].data != "old" {
		t.Errorf("%v %v", err, d.files)
	}
}
