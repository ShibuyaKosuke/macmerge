package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) (string, string) {
	l, r := t.TempDir(), t.TempDir()
	write(t, filepath.Join(l, "same.txt"), "hello\n")
	write(t, filepath.Join(r, "same.txt"), "hello\n")
	write(t, filepath.Join(l, "src/main.go"), "a\nb\nc\n")
	write(t, filepath.Join(r, "src/main.go"), "a\nB\nc\nd\n")
	write(t, filepath.Join(l, "old.txt"), "x")
	write(t, filepath.Join(r, "new.txt"), "y")
	write(t, filepath.Join(l, "img.bin"), "\x00\x01")
	write(t, filepath.Join(r, "img.bin"), "\x00\x02")
	return l, r
}

func run(t *testing.T, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := Run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestDirectoryJSON(t *testing.T) {
	l, r := setup(t)
	code, out, stderr := run(t, "--json", l, r)
	if code != ExitDiff {
		t.Fatalf("code=%d stderr=%s", code, stderr)
	}
	var rep DirReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err, out)
	}
	want := Summary{Total: 5, Identical: 1, Different: 2, LeftOnly: 1, RightOnly: 1}
	if rep.Type != "directory" || rep.Summary != want || len(rep.Items) != 5 {
		t.Fatalf("got %+v", rep)
	}
	for _, it := range rep.Items {
		if len(it.Hunks) != 0 {
			t.Fatalf("hunks without --hunks: %+v", it)
		}
		if it.Path == "old.txt" && (it.Status != "leftOnly" || it.Left == nil || it.Right != nil) {
			t.Fatalf("old.txt: %+v", it)
		}
	}
}

func TestOnlyDiffAndHunks(t *testing.T) {
	l, r := setup(t)
	// オプションはパスの後ろに書いてもよい
	code, out, _ := run(t, l, r, "--json", "--only-diff", "--hunks", "--compact")
	if code != ExitDiff {
		t.Fatalf("code=%d", code)
	}
	if strings.Count(strings.TrimSpace(out), "\n") != 0 {
		t.Fatal("--compact should be one line")
	}
	var rep DirReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.Items) != 4 {
		t.Fatalf("items = %d", len(rep.Items))
	}
	for _, it := range rep.Items {
		switch it.Path {
		case "src/main.go":
			if len(it.Hunks) != 2 {
				t.Fatalf("hunks = %+v", it.Hunks)
			}
			h := it.Hunks[0]
			if h.Left.Start != 2 || h.Left.Count != 1 || h.Left.Lines[0] != "b" || h.Right.Lines[0] != "B" {
				t.Fatalf("hunk0 = %+v", h)
			}
			h = it.Hunks[1]
			if h.Left.Count != 0 || h.Left.Start != 4 || h.Right.Start != 4 || h.Right.Lines[0] != "d" {
				t.Fatalf("hunk1 = %+v", h)
			}
		case "img.bin":
			if !it.Binary || it.Hunks != nil {
				t.Fatalf("img.bin = %+v", it)
			}
		}
	}
}

func TestFileJSON(t *testing.T) {
	l, r := setup(t)
	code, out, _ := run(t, "--json", filepath.Join(l, "src/main.go"), filepath.Join(r, "src/main.go"))
	var rep FileReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
	if code != ExitDiff || rep.Type != "file" || rep.Identical || len(rep.Hunks) != 2 {
		t.Fatalf("code=%d rep=%+v", code, rep)
	}

	code, out, _ = run(t, "--json", filepath.Join(l, "same.txt"), filepath.Join(r, "same.txt"))
	if code != ExitSame || !strings.Contains(out, `"identical": true`) || !strings.Contains(out, `"hunks": []`) {
		t.Fatalf("code=%d out=%s", code, out)
	}
}

func TestIdenticalDirs(t *testing.T) {
	l, r := t.TempDir(), t.TempDir()
	write(t, filepath.Join(l, "a.txt"), "1")
	write(t, filepath.Join(r, "a.txt"), "1")
	if code, _, _ := run(t, "--json", l, r); code != ExitSame {
		t.Fatalf("code=%d", code)
	}
}

func TestErrors(t *testing.T) {
	l, r := setup(t)
	if code, _, _ := run(t, "--json", l); code != ExitError {
		t.Fatal("missing arg")
	}
	if code, _, _ := run(t, "--json", l, filepath.Join(r, "same.txt")); code != ExitError {
		t.Fatal("dir vs file")
	}
	if code, _, _ := run(t, "--json", l, "/no/such/dir"); code != ExitError {
		t.Fatal("not found")
	}
	if code, _, _ := run(t, "--json", "--bogus", l, r); code != ExitError {
		t.Fatal("unknown flag")
	}
}

func TestIsCLI(t *testing.T) {
	if !IsCLI([]string{"a", "b", "--json"}) || IsCLI([]string{"a", "b"}) || IsCLI([]string{"--", "--json"}) {
		t.Fatal("IsCLI")
	}
}

// 改行だけが違うときも終了コードは 1 のままで、何が違うかが lineEndings で分かること
func TestLineEndings(t *testing.T) {
	cases := []struct {
		name, left, right string
		want              *LineEndings
	}{
		{"全部違う", "a\r\nb\r\n", "a\nb\n", &LineEndings{EOLInfo{2, 0, true}, EOLInfo{0, 2, true}, 2}},
		{"混在", "a\r\nb\n", "a\nb\n", &LineEndings{EOLInfo{1, 1, true}, EOLInfo{0, 2, true}, 1}},
		{"最後の改行だけ", "a\nb", "a\nb\n", &LineEndings{EOLInfo{0, 1, false}, EOLInfo{0, 2, true}, 0}},
		{"文字だけ違う", "a\n", "b\n", nil},
	}
	for _, c := range cases {
		l, r := t.TempDir(), t.TempDir()
		write(t, filepath.Join(l, "f"), c.left)
		write(t, filepath.Join(r, "f"), c.right)

		code, out, _ := run(t, "--json", filepath.Join(l, "f"), filepath.Join(r, "f"))
		var file FileReport
		if err := json.Unmarshal([]byte(out), &file); err != nil {
			t.Fatal(err)
		}
		if code != ExitDiff || file.Identical || !reflect.DeepEqual(file.LineEndings, c.want) {
			t.Errorf("%s: code=%d %+v", c.name, code, file.LineEndings)
		}
		if c.want == nil && strings.Contains(out, "lineEndings") {
			t.Errorf("%s: 違いが無いのに出力される: %s", c.name, out)
		}

		code, out, _ = run(t, "--json", "--hunks", l, r)
		var dir DirReport
		if err := json.Unmarshal([]byte(out), &dir); err != nil {
			t.Fatal(err)
		}
		if code != ExitDiff || dir.Items[0].Status != "different" || !reflect.DeepEqual(dir.Items[0].LineEndings, c.want) {
			t.Errorf("%s（フォルダ）: code=%d %+v", c.name, code, dir.Items[0])
		}
	}
}

// 文字コードや BOM だけが違うときも終了コードは 1 のままで、何が違うかが encodings で分かること
func TestEncodings(t *testing.T) {
	const sjis = "\x93\xfa\x96\x7b\x8c\xea\n" // 日本語
	utf8, bom := EncodingInfo{"UTF-8", false}, EncodingInfo{"UTF-8", true}
	cases := []struct {
		name, left, right string
		want              *Encodings
	}{
		{"文字コード", "日本語\n", sjis, &Encodings{utf8, EncodingInfo{"Shift_JIS", false}}},
		{"BOM", "\xef\xbb\xbfa\n", "a\n", &Encodings{bom, utf8}},
		{"UTF-16", "a\n", "\xff\xfea\x00\n\x00", &Encodings{utf8, EncodingInfo{"UTF-16LE", true}}},
		{"文字だけ違う", "a\n", "b\n", nil},
	}
	for _, c := range cases {
		l, r := t.TempDir(), t.TempDir()
		write(t, filepath.Join(l, "f"), c.left)
		write(t, filepath.Join(r, "f"), c.right)

		code, out, _ := run(t, "--json", filepath.Join(l, "f"), filepath.Join(r, "f"))
		var file FileReport
		if err := json.Unmarshal([]byte(out), &file); err != nil {
			t.Fatal(err)
		}
		if code != ExitDiff || file.Identical || !reflect.DeepEqual(file.Encodings, c.want) {
			t.Errorf("%s: code=%d %+v", c.name, code, file.Encodings)
		}
		if strings.Contains(out, "encodings") != (c.want != nil) || strings.Contains(out, "lineEndings") {
			t.Errorf("%s: %s", c.name, out)
		}

		code, out, _ = run(t, "--json", "--hunks", l, r)
		var dir DirReport
		if err := json.Unmarshal([]byte(out), &dir); err != nil {
			t.Fatal(err)
		}
		if code != ExitDiff || dir.Items[0].Status != "different" || !reflect.DeepEqual(dir.Items[0].Encodings, c.want) {
			t.Errorf("%s（フォルダ）: code=%d %+v", c.name, code, dir.Items[0])
		}
	}
}

// 両側がフォルダへのリンクのとき、「差異なし」で終わらないこと
func TestLinkedDirs(t *testing.T) {
	l, r := setup(t)
	dir := t.TempDir()
	ll, lr := filepath.Join(dir, "l"), filepath.Join(dir, "r")
	if err := errors.Join(os.Symlink(l, ll), os.Symlink(r, lr)); err != nil {
		t.Skip(err)
	}
	_, want, _ := run(t, "--json", l, r)
	code, got, _ := run(t, "--json", ll, lr)
	got = strings.NewReplacer(ll, l, lr, r).Replace(got)
	if code != ExitDiff || got != want {
		t.Errorf("code=%d\n%s\nwant\n%s", code, got, want)
	}
}

// 中にあるリンクも、リンクと分かる形で出力すること
func TestLinksInsideDirs(t *testing.T) {
	dir := t.TempDir()
	l, r := filepath.Join(dir, "l"), filepath.Join(dir, "r")
	err := errors.Join(os.Mkdir(l, 0o755), os.Mkdir(r, 0o755),
		os.WriteFile(filepath.Join(l, "f"), []byte("1\n"), 0o644), os.WriteFile(filepath.Join(dir, "s"), []byte("2\n"), 0o644))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Symlink("../s", filepath.Join(r, "f")), os.Symlink("no", filepath.Join(l, "gone")), os.Symlink("..", filepath.Join(r, "up"))); err != nil {
		t.Skip(err)
	}
	code, out, _ := run(t, "--json", "--hunks", l, r)
	var rep DirReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil || code != ExitDiff || len(rep.Items) != 3 {
		t.Fatalf("code=%d %v %s", code, err, out)
	}
	f, gone, up := rep.Items[0], rep.Items[1], rep.Items[2]
	if f.Status != "different" || len(f.Hunks) != 1 || f.Left.Link != "" || f.Right.Link != "../s" || f.Right.Kind != "" {
		t.Errorf("f: %+v %+v", f, f.Right)
	}
	if gone.Status != "leftOnly" || gone.Left.Kind != "broken" || gone.Left.Link != "no" {
		t.Errorf("gone: %+v", gone.Left)
	}
	if up.Status != "rightOnly" || up.Right.Kind != "directory" || up.Right.Link != ".." {
		t.Errorf("up: %+v", up.Right)
	}
}

// 読めないフォルダがあるとき、「差異なし」や「左だけにある」と報告せず、エラーの終了コードを返すこと
func TestUnreadableDirs(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root はどのフォルダも読める")
	}
	l, r := t.TempDir(), t.TempDir()
	write(t, filepath.Join(l, "s", "f"), "x")
	write(t, filepath.Join(r, "s", "f"), "x")
	write(t, filepath.Join(l, "same"), "x")
	write(t, filepath.Join(r, "same"), "x")
	chmod := func(path string, mode os.FileMode) {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o755) })
	}

	chmod(filepath.Join(r, "s"), 0)
	code, out, stderr := run(t, "--json", "--only-diff", "--hunks", l, r)
	var rep DirReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
	if code != ExitError || !strings.Contains(stderr, "2 件を比べられませんでした") {
		t.Errorf("code = %d, stderr = %q", code, stderr)
	}
	if want := (Summary{Total: 3, Identical: 1, Unreadable: 2}); rep.Summary != want {
		t.Errorf("summary = %+v", rep.Summary)
	}
	if len(rep.Items) != 2 {
		t.Fatalf("%s", out)
	}
	dir, file := rep.Items[0], rep.Items[1]
	if dir.Path != "s" || dir.Status != "unreadable" || dir.Left.Kind != "directory" || dir.Right.Kind != "unreadableDirectory" || !strings.Contains(dir.Error, "右のフォルダ s を読めません") {
		t.Errorf("%+v", dir)
	}
	if file.Path != "s/f" || file.Status != "unreadable" || file.Left == nil || file.Right != nil || !strings.Contains(file.Error, "右にあるか分かりません") {
		t.Errorf("%+v", file)
	}

	// 名前しか分からないファイルに、大きさ 0 などのうその値を付けない
	chmod(filepath.Join(r, "s"), 0o444)
	_, out, _ = run(t, "--json", "--compact", "--only-diff", l, r)
	if !strings.Contains(out, `"right":{"kind":"unreadableFile"}`) {
		t.Errorf("%s", out)
	}

	// 比べるディレクトリ自体を読めないときは、中身が無いもの同士でも「差異なし」にしない
	chmod(r, 0)
	code, out, stderr = run(t, "--json", r, t.TempDir())
	if code != ExitError || out != "" || !strings.Contains(stderr, "左のフォルダを読めません（読む権限がありません）") {
		t.Errorf("code = %d, out = %q, stderr = %q", code, out, stderr)
	}
}

// 中身を読めず、同じか違うかが分からないファイルを、「差異あり」と報告せず、エラーの終了コードを返すこと
func TestUnreadableFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root はどのファイルも読める")
	}
	l, r := t.TempDir(), t.TempDir()
	lf, rf := filepath.Join(l, "f"), filepath.Join(r, "f")
	write(t, lf, "x")
	write(t, rf, "x")
	if err := os.Chmod(rf, 0); err != nil {
		t.Fatal(err)
	}

	code, out, stderr := run(t, "--json", "--hunks", l, r)
	var dir DirReport
	if err := json.Unmarshal([]byte(out), &dir); err != nil {
		t.Fatal(err)
	}
	if code != ExitError || !strings.Contains(stderr, "1 件を比べられませんでした") || dir.Summary != (Summary{Total: 1, Unreadable: 1}) {
		t.Errorf("code = %d, stderr = %q, %+v", code, stderr, dir.Summary)
	}
	it := dir.Items[0]
	if it.Status != "unreadable" || it.Left.Kind != "" || it.Right.Kind != "unreadableFile" || it.Right.Size == nil || *it.Right.Size != 1 || !strings.Contains(it.Error, "右の f を読めません") {
		t.Errorf("%s", out)
	}

	code, out, stderr = run(t, "--json", lf, rf)
	var file FileReport
	if err := json.Unmarshal([]byte(out), &file); err != nil {
		t.Fatal(err)
	}
	if code != ExitError || file.Identical || file.Error == "" || !strings.Contains(stderr, rf) {
		t.Errorf("code = %d, stderr = %q, %s", code, stderr, out)
	}
}
