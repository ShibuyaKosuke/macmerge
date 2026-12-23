package textfile

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func encodeAs(t *testing.T, s string, enc Encoding) []byte {
	t.Helper()
	data, err := enc.codec().NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mustLoad(t *testing.T, data []byte) *File {
	t.Helper()
	f, err := Load(writeTemp(t, data))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// 短い EUC-JP を Shift_JIS と読み違えないこと。はっきり分かるものは、確認も求めないこと
func TestShortEUCJP(t *testing.T) {
	for _, s := range []string{
		"こんにちは", "ありがとう。", "はい", "これはテストです。", "テスト", "データ", "カタカナとひらがな",
		"日本語", "東京都", "設定ファイル", "・項目その一\n・項目その二", "「確認」しました", "name = 確認する # メモ",
		"ﾊﾝｶｸと全角", "　字下げした文",
	} {
		f := mustLoad(t, encodeAs(t, s+"\nabc\n", EUCJP))
		if got := strings.Join(f.Lines, "\n"); f.Enc != EUCJP || got != s+"\nabc" {
			t.Errorf("%s: %v %q", s, f.Enc, got)
		}
	}
	for _, s := range []string{"こんにちは", "ありがとうございます。", "これはテストです。"} {
		if d := mustLoad(t, encodeAs(t, s, EUCJP)).Doubt(); d != nil {
			t.Errorf("%s: はっきりしているのに %+v", s, d)
		}
	}
}

// これまで正しく読めていた Shift_JIS は、半角カナだけの短いものも含めて、正しいままであること
func TestShiftJISStaysCorrect(t *testing.T) {
	for _, s := range []string{
		"ｱｲｳｴ", "ｶﾅ", "ﾃﾞｰﾀ", "ﾃｽﾄﾃﾞｽ", "ｺﾚﾊ､ﾃｽﾄﾃﾞｽ｡ ", "ﾌﾟﾘﾝﾀ", "ﾊﾟｽﾜｰﾄﾞ", "ﾌｧｲﾙ", "ｼｮﾘｹｯｶ", "ｳｫｰﾀｰ", "ｸｫｰﾄ", "ｷｬﾝｾﾙ",
		"｢ﾒﾆｭｰ｣", "･ｺｳﾓｸ1\n･ｺｳﾓｸ2", "ID,ｼﾒｲ,ｼﾞｭｳｼｮ\n1,ﾔﾏﾀﾞ ﾀﾛｳ,ﾄｳｷｮｳﾄ",
		"日本語", "漢字とｶﾅ", "表示", "自分", "実質", "示唆", "熙", "ソ能表",
	} {
		f := mustLoad(t, encodeAs(t, s+"\nabc\n", ShiftJIS))
		if got := strings.Join(f.Lines, "\n"); f.Enc != ShiftJIS || got != s+"\nabc" {
			t.Errorf("%s: %v %q", s, f.Enc, got)
		}
	}
	if d := mustLoad(t, encodeAs(t, "ID,ｼﾒｲ,ｼﾞｭｳｼｮ\n1,ﾔﾏﾀﾞ ﾀﾛｳ,ﾄｳｷｮｳﾄ\n", ShiftJIS)).Doubt(); d != nil {
		t.Errorf("はっきりしているのに %+v", d)
	}
}

// 見分けられない短いファイルに日本語を足して保存しても、2 つの文字コードが混ざらないこと
func TestDoubtfulFileIsNotMixed(t *testing.T) {
	data := encodeAs(t, "abc\n登録 x\n", EUCJP) // Shift_JIS だと「ﾅﾐﾏｿ x」
	f := mustLoad(t, data)
	d := f.Doubt()
	if f.Enc != ShiftJIS || d == nil || d.Other != EUCJP || d.Sample != "ﾅﾐﾏｿ x" || d.OtherSample != "登録 x" {
		t.Fatalf("%v %+v", f.Enc, d)
	}

	// 英数字の追加や行の削除は、どちらの文字コードでも同じバイト列になるので保存できる
	f.Replace(0, 1, Chunk{Lines: []string{"ABC", "def"}})
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	want := append([]byte("ABC\ndef\n"), encodeAs(t, "登録 x\n", EUCJP)...)
	if got := mustRead(t, f.Path); string(got) != string(want) {
		t.Fatalf("got % x, want % x", got, want)
	}

	// 日本語を足すと、確かめるまでは、どの方法でも保存しない
	f.Replace(0, 0, Chunk{Lines: []string{"表示する"}})
	_, copyErr := f.SaveCopy()
	for _, err := range []error{f.Save(), f.Overwrite(), copyErr} {
		if !errors.Is(err, ErrDoubtfulEncoding) {
			t.Errorf("err = %v", err)
		}
	}
	if got := mustRead(t, f.Path); string(got) != string(want) {
		t.Fatalf("断ったのに中身が変わった: % x", got)
	}

	// EUC-JP で読み直せば、日本語を足しても EUC-JP のまま保存できる
	g, err := LoadAs(f.Path, EUCJP)
	if err != nil || g.Doubt() != nil {
		t.Fatal(err, g.Doubt())
	}
	g.Replace(0, 0, Chunk{Lines: []string{"表示する"}})
	if err := g.Save(); err != nil {
		t.Fatal(err)
	}
	if got, want := mustRead(t, f.Path), encodeAs(t, "表示する\nABC\ndef\n登録 x\n", EUCJP); string(got) != string(want) {
		t.Errorf("got % x, want % x", got, want)
	}
}

func TestConfirmAllowsSave(t *testing.T) {
	f := mustLoad(t, encodeAs(t, "ﾅﾐﾏｿ\n", ShiftJIS))
	f.Replace(0, 0, Chunk{Lines: []string{"表示する"}})
	if err := f.Save(); !errors.Is(err, ErrDoubtfulEncoding) {
		t.Fatal(err)
	}
	f.Confirm()
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	if got, want := mustRead(t, f.Path), encodeAs(t, "表示する\nﾅﾐﾏｿ\n", ShiftJIS); string(got) != string(want) {
		t.Errorf("got % x, want % x", got, want)
	}
}

// 選べる文字コードは、読み込んでそのまま保存しても中身が変わらないものだけであること
func TestEncodings(t *testing.T) {
	for _, c := range []struct {
		name string
		data []byte
		want []Encoding
	}{
		{"英数字", []byte("abc\r\n"), []Encoding{UTF8, ShiftJIS, EUCJP, Latin1}},
		{"UTF-8", []byte("日本語\n"), nil}, // ほかに何が選べるかは中身による
		{"UTF-8 BOM", []byte("\xEF\xBB\xBFa\n"), []Encoding{UTF8}},
		{"UTF-16", []byte("\xFF\xFEa\x00"), []Encoding{UTF16LE}},
		{"Shift_JIS", encodeAs(t, "日本語\n", ShiftJIS), []Encoding{ShiftJIS, Latin1}},
		{"EUC-JP", encodeAs(t, "日本語\n", EUCJP), []Encoding{EUCJP, Latin1}},
		{"決めきれない", encodeAs(t, "登録\n", EUCJP), []Encoding{ShiftJIS, EUCJP, Latin1}},
	} {
		path := writeTemp(t, c.data)
		got, err := Encodings(path)
		if err != nil || c.want != nil && !slices.Equal(got, c.want) {
			t.Errorf("%s: %v %v", c.name, got, err)
		}
		for _, enc := range got {
			f, err := LoadAs(path, enc)
			if err != nil || f.Enc != enc {
				t.Errorf("%s を %v: %v %v", c.name, enc, f.Enc, err)
				continue
			}
			if data, err := f.encode(); err != nil || string(data) != string(c.data) {
				t.Errorf("%s を %v で保存すると % x (%v)", c.name, enc, data, err)
			}
		}
	}
	if _, err := Encodings(writeTemp(t, []byte("a\x00b"))); !errors.Is(err, ErrBinary) {
		t.Errorf("バイナリ: %v", err)
	}
	f, err := LoadAs(writeTemp(t, encodeAs(t, "日本語", EUCJP)), ShiftJIS)
	if !errors.Is(err, ErrWrongEncoding) || f.Save() == nil {
		t.Errorf("読めない文字コードなのに保存できる: %v", err)
	}
}

// リンク切れのリンクを、保存で普通のファイルに置き換えないこと
func TestSaveToBrokenLink(t *testing.T) {
	path := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink("nowhere", path); err != nil {
		t.Skip(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Lines = []string{"a"}
	if err := f.Save(); !errors.Is(err, ErrBrokenLink) {
		t.Errorf("err = %v", err)
	}
	if to, err := os.Readlink(path); to != "nowhere" {
		t.Errorf("リンクが変わった: %q %v", to, err)
	}
}
