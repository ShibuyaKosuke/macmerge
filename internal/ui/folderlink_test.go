package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/folder"
)

// openLinks は、リンクを含むフォルダ dir/A と dir/B の比較を開く。
func openLinks(t *testing.T) (fv *folderCompare, dir string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"A/sub", "B", "S/d"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for path, s := range map[string]string{
		"A/a-file": "new", "S/f": "shared", "A/b-broken": "new", "A/sub/f": "new", "A/sub/g": "new", "S/d/x": "x",
	} {
		writeFile(t, filepath.Join(dir, path), s)
	}
	for path, to := range map[string]string{
		"B/a-file": "../S/f", "B/b-broken": "nowhere", "A/c-folder": "../S/d", "B/c-folder": "../S/d", "B/sub": "../S",
	} {
		if err := os.Symlink(to, filepath.Join(dir, path)); err != nil {
			t.Skip(err)
		}
	}
	return openFolderTest(t, filepath.Join(dir, "A"), filepath.Join(dir, "B")), dir
}

func selectRel(t *testing.T, fv *folderCompare, rel string) {
	t.Helper()
	for i, it := range fv.visible {
		if it.Rel == rel {
			fv.table.Select(widget.TableCellID{Row: i})
			return
		}
	}
	t.Fatalf("%s が一覧に無い", rel)
}

// dialogText は、表示中のダイアログの文章を返す。出ていなければ空。
func dialogText(fv *folderCompare) string {
	top := fv.win.Canvas().Overlays().Top()
	if top == nil {
		return ""
	}
	var s []string
	for _, o := range test.LaidOutObjects(top) {
		if l, ok := o.(*widget.Label); ok {
			s = append(s, l.Text)
		}
	}
	return strings.Join(s, "\n")
}

func TestLinksAreListed(t *testing.T) {
	fv, _ := openLinks(t)
	var got []string
	for _, it := range fv.visible {
		got = append(got, it.Rel+linkNote(it)+it.Status.String())
	}
	want := []string{
		"a-file（右はリンク）相違", "b-broken（右は開けないリンク）相違", "c-folder（左右ともフォルダへのリンク）同一",
		"sub（左はフォルダ、右はフォルダへのリンク）相違", "sub/f（右はリンク先の中）相違", "sub/g左のみ",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	selectRel(t, fv, "a-file")
	if !strings.Contains(fv.status.Text, "右のリンク先: ../S/f") {
		t.Errorf("status = %q", fv.status.Text)
	}
	selectRel(t, fv, "sub/g")
	if strings.Contains(fv.status.Text, "リンク") {
		t.Errorf("status = %q", fv.status.Text)
	}
}

// リンクを通ってほかの場所が書き換わるコピーは、その場所を見せ、やめれば何も変わらないこと
func TestCopyThroughLinkTellsWhere(t *testing.T) {
	for _, c := range []struct{ rel, dest, before string }{
		{"a-file", "S/f", "shared"}, {"sub/f", "S/f", "shared"}, {"sub/g", "S/g", ""},
	} {
		t.Run(c.rel, func(t *testing.T) {
			fv, dir := openLinks(t)
			dest := filepath.Join(dir, c.dest)
			selectRel(t, fv, c.rel)
			fv.confirmCopy(true)
			msg := dialogText(fv)
			if !strings.Contains(msg, dest) || strings.Contains(msg, "上書きされて失われます") != (c.before != "") {
				t.Errorf("確認の文章: %s", msg)
			}
			pressDialog(t, fv.win, "No")
			if data, _ := os.ReadFile(dest); string(data) != c.before {
				t.Fatalf("やめたのに %q になった", data)
			}
			selectRel(t, fv, c.rel)
			fv.confirmCopy(true)
			pressDialog(t, fv.win, "Yes")
			wantFile(t, dest, "new")
			for _, link := range []string{"B/a-file", "B/sub"} {
				if info, err := os.Lstat(filepath.Join(dir, link)); err != nil || info.Mode()&os.ModeSymlink == 0 {
					t.Errorf("%s がリンクではなくなった", link)
				}
			}
		})
	}
}

// コピー元がリンクなら、リンク先の中身をコピーすると伝えること
func TestCopyFromLink(t *testing.T) {
	fv, dir := openLinks(t)
	selectRel(t, fv, "a-file")
	fv.confirmCopy(false)
	if msg := dialogText(fv); !strings.Contains(msg, "右はリンクなので、リンク先の中身をコピーします") || strings.Contains(msg, dir) {
		t.Errorf("確認の文章: %s", msg)
	}
	pressDialog(t, fv.win, "Yes")
	wantFile(t, filepath.Join(dir, "A/a-file"), "shared")
}

// コピーできないリンクは、理由を出して、何も変えないこと
func TestCopyRefusesLinks(t *testing.T) {
	for _, c := range []struct {
		rel     string
		toRight bool
		reason  string
	}{
		{"b-broken", true, "コピー先が開けないリンク"}, {"b-broken", false, "リンク先を開けないリンク"},
		{"c-folder", true, "コピーできるのはファイルだけ"}, {"sub", true, "コピーできるのはファイルだけ"}, {"sub", false, "コピーできるのはファイルだけ"},
	} {
		fv, dir := openLinks(t)
		selectRel(t, fv, c.rel)
		fv.confirmCopy(c.toRight)
		if msg := dialogText(fv); !strings.Contains(msg, c.reason) {
			t.Errorf("%s: %s", c.rel, msg)
		}
		pressDialog(t, fv.win, "OK")
		if _, err := os.Lstat(filepath.Join(dir, "B/nowhere")); err == nil {
			t.Error("リンク切れの先にファイルが作られた")
		}
	}
}

func TestOpenLinkRows(t *testing.T) {
	fv, _ := openLinks(t)
	for rel, title := range map[string]string{"a-file": "a-file ↔ a-file", "sub/f": "f ↔ f"} {
		before := len(fv.app.Driver().AllWindows())
		selectRel(t, fv, rel)
		fv.openRow(fv.selected)
		windows := fv.app.Driver().AllWindows()
		if len(windows) != before+1 || windows[len(windows)-1].Title() != title {
			t.Errorf("%s: ウィンドウ %d → %d", rel, before, len(windows))
		}
	}
	selectRel(t, fv, "b-broken")
	fv.openRow(fv.selected)
	if msg := dialogText(fv); !strings.Contains(msg, "開けないリンク") {
		t.Errorf("dialog = %q", msg)
	}
}

// 一覧では片側にしか無くても、書き込む先にファイルがあれば（Mac の大文字小文字違いなど）、上書きすると伝えること
func TestCopyWarnsAboutUnlistedFile(t *testing.T) {
	left, right := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(left, "f"), "L")
	fv := openFolderTest(t, left, right)
	writeFile(t, filepath.Join(right, "f"), "R") // 一覧に出たあとで作られた
	fv.selected = 0
	if fv.items[0].Status != folder.LeftOnly {
		t.Fatal(fv.items[0].Status)
	}
	fv.confirmCopy(true)
	if msg := dialogText(fv); !strings.Contains(msg, "この行には出ていない同じ名前") || !strings.Contains(msg, "失われます") {
		t.Errorf("確認の文章: %s", msg)
	}
}
