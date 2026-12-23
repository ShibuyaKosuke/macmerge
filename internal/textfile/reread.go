package textfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// ErrDoubtfulEncoding は、文字コードを決めきれないファイルに日本語を書き足して保存しようとしたときのエラー。
// 読み違えたまま保存すると、1 つのファイルに 2 つの文字コードが混ざるため、先に確かめてもらう。
var ErrDoubtfulEncoding = errors.New("文字コードを確かめるまで、保存できません")

// ErrWrongEncoding は、指定した文字コードでは読めないときのエラー。
var ErrWrongEncoding = errors.New("この文字コードでは読めません")

// Doubt は、別の文字コードとしても読めるファイルの、もう一方の読み方。
type Doubt struct {
	Other               Encoding
	Sample, OtherSample string // 同じ場所を、今の文字コードと Other で読んだもの

	lines map[string]bool // 読み込んだときの、英数字以外を含む行
}

// Doubt は、文字コードを決めきれていないときに、もう一方の読み方を返す。はっきりしていれば nil。
func (f *File) Doubt() *Doubt { return f.doubt }

// Confirm は、今の文字コードで正しいと確かめたことを記録する。
func (f *File) Confirm() { f.doubt = nil }

// touched は、読み込んだときに無かった日本語の行があるかを返す。
// 英数字は、どちらの文字コードでも同じバイト列なので、書き足しても混ざらない。
func (d *Doubt) touched(lines []string) bool {
	return slices.ContainsFunc(lines, func(s string) bool { return !isASCII(s) && !d.lines[s] })
}

// findDoubt は、data を enc と読んだ判断が確かかを調べる。
func findDoubt(data []byte, enc Encoding) *Doubt {
	if enc != ShiftJIS && enc != EUCJP {
		return nil
	}
	other := EUCJP
	if enc == EUCJP {
		other = ShiftJIS
	}
	if _, sure := guessJapanese(data); sure {
		return nil
	}
	b, ok := lossless(data, other)
	if !ok {
		return nil
	}
	a, _ := lossless(data, enc)
	d := &Doubt{Other: other, lines: map[string]bool{}}
	al, bl := splitLines(a), splitLines(b)
	for i, s := range al {
		if isASCII(s) {
			continue
		}
		if len(d.lines) == 0 {
			d.Sample, d.OtherSample = sample(s), sample(bl[i])
		}
		d.lines[s] = true
	}
	return d
}

func splitLines(s string) []string {
	lines := strings.Split(s, "\n")
	for i := range len(lines) - 1 { // 最後の要素の後ろに改行は無い
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

func isASCII(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r >= utf8.RuneSelf }) < 0
}

// sample は、行の中の最初の日本語から、画面に出す分だけを取り出す。
func sample(s string) string {
	const limit = 12
	i := strings.IndexFunc(s, func(r rune) bool { return r >= utf8.RuneSelf })
	r := []rune(s[max(i, 0):])
	if len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return string(r)
}

// LoadAs は、文字コードを自動で判別せず、enc としてファイルを読み込む。
// enc では元のバイト列に戻せないときは ErrWrongEncoding を返す。
func LoadAs(path string, enc Encoding) (*File, error) {
	f, err := loadWith(path, func(data []byte) (string, Encoding, bool, error) { return decodeAs(data, enc) })
	f.Confirm()
	return f, err
}

func decodeAs(data []byte, enc Encoding) (string, Encoding, bool, error) {
	if !slices.Contains(readable(data), enc) {
		return "", enc, false, fmt.Errorf("%s: %w", enc, ErrWrongEncoding)
	}
	switch enc {
	case UTF8, UTF16LE, UTF16BE:
		return decode(data) // BOM や中身から、必ずその文字コードと判別される
	case Latin1:
		s, err := Latin1.codec().NewDecoder().Bytes(data)
		return string(s), Latin1, false, err
	}
	s, _ := lossless(data, enc)
	return s, enc, false, nil
}

// Encodings は、中身を変えずに読める文字コードを返す。
func Encodings(path string) ([]Encoding, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	encs := readable(data)
	if len(encs) == 0 {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), ErrBinary)
	}
	return encs, nil
}

func readable(data []byte) []Encoding {
	_, enc, bom, err := decode(data)
	switch {
	case err != nil:
		return nil
	case bom || enc == UTF16LE || enc == UTF16BE: // BOM があるので、ほかの文字コードではない
		return []Encoding{enc}
	}
	var out []Encoding
	if utf8.Valid(data) {
		out = append(out, UTF8)
	}
	for _, enc := range []Encoding{ShiftJIS, EUCJP} {
		if _, ok := lossless(data, enc); ok {
			out = append(out, enc)
		}
	}
	return append(out, Latin1)
}
