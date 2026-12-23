package textfile

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTemp(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// 読み込んでそのまま保存したら、元のバイト列に戻ること
func TestRoundTrip(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		enc  Encoding
	}{
		{"空", nil, UTF8},
		{"UTF-8 LF", []byte("あ\nb\n"), UTF8},
		{"末尾改行なし", []byte("a\nb"), UTF8},
		{"CRLF", []byte("a\r\nb\r\n"), UTF8},
		{"UTF-8 BOM", []byte("\xEF\xBB\xBFa\n"), UTF8},
		{"Shift_JIS", []byte("\x93\xfa\x96\x7b\x8c\xea\n"), ShiftJIS},
		{"EUC-JP", []byte("\xc6\xfc\xcb\xdc\xb8\xec\xa1\xa3\n"), EUCJP},
		{"UTF-16LE", []byte("\xFF\xFEa\x00\n\x00"), UTF16LE},
		{"UTF-16BE", []byte("\xFE\xFF\x00a\x00\n"), UTF16BE},
		{"Latin-1", []byte("caf\xe9\n"), Latin1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeTemp(t, c.data)
			f, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if f.Enc != c.enc {
				t.Errorf("文字コード = %v, want %v", f.Enc, c.enc)
			}
			if err := f.Save(); err != nil {
				t.Fatal(err)
			}
			if got := mustRead(t, path); !bytes.Equal(got, c.data) {
				t.Errorf("保存後 = %q, want %q", got, c.data)
			}
		})
	}
}

// テキストとして読めなかったファイルは、保存で上書きしないこと
func TestUnreadableFileIsNotOverwritten(t *testing.T) {
	cases := map[string][]byte{
		"NUL を含むバイナリ":        []byte("\x89PNG\x00\x01\x02"),
		"UTF-16 に不正なサロゲート":   []byte("\xFF\xFE\x00\xD8a\x00"),
		"UTF-16 のバイト数が奇数":    []byte("\xFF\xFEa\x00b"),
		"UTF-16BE に不正なサロゲート": []byte("\xFE\xFF\xDC\x00\x00a"),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			path := writeTemp(t, data)
			f, err := Load(path)
			if !errors.Is(err, ErrBinary) {
				t.Errorf("Load のエラー = %v, want ErrBinary", err)
			}
			if err := f.Save(); err == nil {
				t.Error("読めなかったファイルを保存できてしまう")
			}
			if got := mustRead(t, path); !bytes.Equal(got, data) {
				t.Errorf("中身が変わった: %q, want %q", got, data)
			}
		})
	}
}

// 読み込み自体に失敗した場合も同じ（権限なしの代わりに、読めないパスとしてフォルダを使う）
func TestReadErrorIsNotSavable(t *testing.T) {
	f, err := Load(t.TempDir())
	if err == nil {
		t.Fatal("エラーになるはず")
	}
	if err := f.Save(); !errors.Is(err, ErrNotLoaded) {
		t.Fatalf("Save のエラー = %v, want ErrNotLoaded", err)
	}
}

// 存在しないファイルは空として扱い、保存すると新しく作られる（フォルダ比較の「片側のみ」）
func TestMissingFileCanBeCreated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "new.txt")
	f, err := Load(path)
	if err != nil || f.Exists {
		t.Fatalf("err=%v exists=%v", err, f.Exists)
	}
	f.Lines = []string{"a"}
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, path); string(got) != "a\n" {
		t.Fatalf("got %q", got)
	}
}

// 読み込んだあとにほかのアプリが変更したファイルを、黙って上書きしないこと
func TestSaveRefusesWhenChangedOnDisk(t *testing.T) {
	path := writeTemp(t, []byte("old\n"))
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Lines = []string{"mine"}
	if err := os.WriteFile(path, []byte("theirs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(); !errors.Is(err, ErrChangedOnDisk) {
		t.Errorf("Save のエラー = %v, want ErrChangedOnDisk", err)
	}
	if got := mustRead(t, path); string(got) != "theirs\n" {
		t.Fatalf("ほかのアプリの内容が消えた: %q", got)
	}
}

// 開いたときに無かったファイルが、あとから作られていた場合も同じ
func TestSaveRefusesWhenCreatedOnDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.txt")
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Lines = []string{"mine"}
	if err := os.WriteFile(path, []byte("theirs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(); !errors.Is(err, ErrChangedOnDisk) {
		t.Errorf("Save のエラー = %v, want ErrChangedOnDisk", err)
	}
	if got := mustRead(t, path); string(got) != "theirs\n" {
		t.Fatalf("ほかのアプリの内容が消えた: %q", got)
	}
}

// 確認が要らない場合は、そのまま保存できること
func TestSaveWithoutConflict(t *testing.T) {
	cases := map[string]func(path string) error{
		"変更なし":       func(string) error { return nil },
		"日時だけ変わった":   func(p string) error { return os.Chtimes(p, time.Unix(1, 0), time.Unix(1, 0)) },
		"保存する内容と同じ":  func(p string) error { return os.WriteFile(p, []byte("mine\n"), 0o644) },
		"ファイルが消えていた": os.Remove,
	}
	for name, external := range cases {
		t.Run(name, func(t *testing.T) {
			path := writeTemp(t, []byte("old\n"))
			f, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			f.Lines = []string{"mine"}
			if err := external(path); err != nil {
				t.Fatal(err)
			}
			if err := f.Save(); err != nil {
				t.Fatal(err)
			}
			// 自分の保存を、ほかのアプリの変更と取り違えないこと
			f.Lines = []string{"mine 2"}
			if err := f.Save(); err != nil {
				t.Fatal(err)
			}
			if got := mustRead(t, path); string(got) != "mine 2\n" {
				t.Errorf("got %q", got)
			}
		})
	}
}

func TestOverwriteThenSave(t *testing.T) {
	path := writeTemp(t, []byte("old\n"))
	f, _ := Load(path)
	f.Lines = []string{"mine"}
	if err := os.WriteFile(path, []byte("theirs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := f.Overwrite(); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, path); string(got) != "mine\n" {
		t.Errorf("got %q", got)
	}
}

func TestSaveCopyNeverOverwrites(t *testing.T) {
	for name, wants := range map[string][2]string{
		"a.txt":   {"a-macmerge-1.txt", "a-macmerge-2.txt"},
		"noext":   {"noext-macmerge-1", "noext-macmerge-2"},
		".hidden": {".hidden-macmerge-1", ".hidden-macmerge-2"},
	} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte("old\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		f.Lines = []string{"mine"}
		for _, want := range wants {
			got, err := f.SaveCopy()
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Base(got) != want {
				t.Errorf("名前 = %s, want %s", filepath.Base(got), want)
			}
			if data := mustRead(t, got); string(data) != "mine\r\n" {
				t.Errorf("%s = %q", want, data)
			}
			if info, _ := os.Stat(got); info.Mode().Perm() != 0o600 {
				t.Errorf("%s の権限 = %v, want 0600", want, info.Mode().Perm())
			}
		}
		if data := mustRead(t, path); string(data) != "old\r\n" {
			t.Errorf("元のファイルが変わった: %q", data)
		}
	}
}
