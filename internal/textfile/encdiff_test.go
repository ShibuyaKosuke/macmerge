package textfile

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// encoded は、s を enc で書いたファイルを作る。
func encoded(t *testing.T, s string, enc Encoding, bom bool) string {
	t.Helper()
	data := []byte(s)
	if c := enc.codec(); c != nil {
		var err error
		if data, err = c.NewEncoder().Bytes(data); err != nil {
			t.Fatal(err)
		}
	}
	if bom {
		data = append(bytes.Clone(utf8BOM), data...)
	}
	path := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func load(t *testing.T, path string) *File {
	t.Helper()
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestCompareEncoding(t *testing.T) {
	const text = "こんにちは\n日本語\n"
	utf8, utf8bom := encoded(t, text, UTF8, false), encoded(t, text, UTF8, true)
	sjis, euc := encoded(t, text, ShiftJIS, false), encoded(t, text, EUCJP, false)
	le, be := encoded(t, text, UTF16LE, false), encoded(t, text, UTF16BE, false)
	empty, emptyBOM := encoded(t, "", UTF8, false), encoded(t, "", UTF8, true)
	missing := filepath.Join(t.TempDir(), "missing")
	both, bom, none := EncodingDiff{Encoding: true}, EncodingDiff{BOM: true}, EncodingDiff{}
	for _, c := range []struct {
		name string
		l, r string
		want EncodingDiff
	}{
		{"同じ", utf8, utf8, none},
		{"BOM だけ", utf8, utf8bom, bom},
		{"Shift_JIS", utf8, sjis, both},
		{"BOM 付きと Shift_JIS", utf8bom, sjis, both},
		{"Shift_JIS と EUC-JP", sjis, euc, both},
		{"UTF-16", utf8, le, both},
		{"UTF-16 のバイト順", le, be, both},
		{"片側が空", empty, sjis, none},
		{"片側が無い", missing, utf8bom, none},
		{"空と BOM だけ", empty, emptyBOM, bom},
	} {
		l, r := load(t, c.l), load(t, c.r)
		if got := CompareEncoding(l, r); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
		if got := CompareEncoding(r, l); got != c.want {
			t.Errorf("%s（逆）: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// 文字コードの違うファイルへ写した文字が、保存して読み直しても同じになること。
// 表せない文字があるときは、置き換えずにエラーにし、ファイルを変えないこと
func TestCopyBetweenEncodings(t *testing.T) {
	// 短い EUC-JP は Shift_JIS と見分けられないことがあるので、「ん」を含む、見分けられる文を使う
	const text, orig = "表示こんにちは①～―ソ\n半角ｶﾅ\n", "書き換える前のほんぶん\n"
	encs := []Encoding{UTF8, ShiftJIS, EUCJP, UTF16LE, UTF16BE}
	for _, from := range encs {
		for _, to := range encs {
			src, dst := load(t, encoded(t, text, from, false)), load(t, encoded(t, orig, to, false))
			if src.Enc != from || dst.Enc != to {
				t.Fatalf("%v → %v: %v → %v と判別された", from, to, src.Enc, dst.Enc)
			}
			dst.Replace(0, 1, src.Chunk(0, len(src.Lines)))
			if err := dst.Save(); err != nil {
				t.Errorf("%v → %v: %v", from, to, err)
				continue
			}
			if got := load(t, dst.Path); got.Serialize() != text || got.Enc != to {
				t.Errorf("%v → %v: %v %q", from, to, got.Enc, got.Serialize())
			}
		}
	}

	for _, to := range []Encoding{ShiftJIS, EUCJP} {
		dst := load(t, encoded(t, orig, to, false))
		before, _ := os.ReadFile(dst.Path)
		dst.Replace(0, 1, Chunk{Lines: []string{"絵文字😀"}})
		if err := dst.Save(); err == nil || errors.Is(err, ErrChangedOnDisk) {
			t.Errorf("%v: 表せない文字を保存できてしまった（%v）", to, err)
		}
		if after, _ := os.ReadFile(dst.Path); !bytes.Equal(before, after) {
			t.Errorf("%v: 保存に失敗したのにファイルが変わった", to)
		}
	}
}
