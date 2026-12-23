// Package textfile はテキストファイルを読み込み、文字コードと改行コードを保ったまま保存する。
package textfile

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/unicode"
)

// Encoding は対応している文字コード。
type Encoding int

const (
	UTF8 Encoding = iota
	ShiftJIS
	EUCJP
	UTF16LE
	UTF16BE
	Latin1
)

func (e Encoding) String() string {
	return [...]string{"UTF-8", "Shift_JIS", "EUC-JP", "UTF-16LE", "UTF-16BE", "Latin-1"}[e]
}

func (e Encoding) codec() encoding.Encoding {
	switch e {
	case ShiftJIS:
		return japanese.ShiftJIS
	case EUCJP:
		return japanese.EUCJP
	case UTF16LE:
		return unicode.UTF16(unicode.LittleEndian, unicode.UseBOM)
	case UTF16BE:
		return unicode.UTF16(unicode.BigEndian, unicode.UseBOM)
	case Latin1:
		return charmap.ISO8859_1
	}
	return nil // UTF-8 は変換不要
}

// ErrBinary はバイナリファイルを読もうとしたときのエラー。
var ErrBinary = errors.New("バイナリファイルのため、テキスト比較できません")

// ErrNotLoaded は読み込めなかったファイルを保存しようとしたときのエラー。
// 中身が分からないまま上書きすると元のデータが失われるため、保存は必ず断る。
var ErrNotLoaded = errors.New("読み込めなかったファイルのため、保存できません")

// ErrChangedOnDisk は、読み込んだあとにディスク上のファイルが変更されていたときのエラー。
var ErrChangedOnDisk = errors.New("開いたあとに、別のアプリで変更されています")

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// File は読み込んだテキストファイル。
type File struct {
	Path            string
	Exists          bool
	Lines           []string
	Enc             Encoding
	BOM             bool // UTF-8 の BOM 付きか
	CRLF            bool
	TrailingNewline bool

	loadFailed bool              // 読み込みに失敗し、Lines が実際の中身を表していない
	diskSum    [sha256.Size]byte // 最後に読み書きしたときのファイルの中身（Exists のときだけ有効）
}

// Loaded は中身を正しく読み込めたか（編集・保存してよいか）を返す。
func (f *File) Loaded() bool { return !f.loadFailed }

// LineEnding は改行コードの表示名。
func (f *File) LineEnding() string {
	if f.CRLF {
		return "CRLF"
	}
	return "LF"
}

// Load はファイルを読み込む。存在しないパスは空のファイルとして扱う（フォルダ比較の「片側のみ」用）。
// エラーのときも File を返すが、Loaded は false で、保存はできない。
func Load(path string) (*File, error) {
	f := &File{Path: path, TrailingNewline: true}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		f.loadFailed = true
		return f, err
	}
	f.Exists = true
	f.diskSum = sha256.Sum256(data)

	text, enc, bom, err := decode(data)
	if err != nil {
		f.loadFailed = true
		return f, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	f.Enc, f.BOM = enc, bom

	if strings.Contains(text, "\r\n") {
		f.CRLF = true
		text = strings.ReplaceAll(text, "\r\n", "\n")
	}
	lines := strings.Split(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
		f.TrailingNewline = true
	} else {
		f.TrailingNewline = false
	}
	f.Lines = lines
	return f, nil
}

func decode(data []byte) (string, Encoding, bool, error) {
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		return decodeUTF16(data, UTF16LE)
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		return decodeUTF16(data, UTF16BE)
	}

	head := data
	if len(head) > 8000 {
		head = head[:8000]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return "", UTF8, false, ErrBinary
	}

	if bytes.HasPrefix(data, utf8BOM) && utf8.Valid(data[3:]) {
		return string(data[3:]), UTF8, true, nil
	}
	if utf8.Valid(data) {
		return string(data), UTF8, false, nil
	}
	// 日本語の文字コードを順に試し、元のバイト列に戻せるものを採用する
	for _, enc := range []Encoding{ShiftJIS, EUCJP} {
		s, err := enc.codec().NewDecoder().Bytes(data)
		if err != nil || bytes.ContainsRune(s, utf8.RuneError) {
			continue
		}
		back, err := enc.codec().NewEncoder().Bytes(s)
		if err == nil && bytes.Equal(back, data) {
			return string(s), enc, false, nil
		}
	}
	s, err := Latin1.codec().NewDecoder().Bytes(data)
	return string(s), Latin1, false, err
}

// decodeUTF16 は UTF-16 として読む。不正なデータは別の文字に置き換わってしまい、
// 保存すると中身が変わるので、元のバイト列に戻せないものはバイナリとして扱う。
func decodeUTF16(data []byte, enc Encoding) (string, Encoding, bool, error) {
	s, err := enc.codec().NewDecoder().Bytes(data)
	if err != nil {
		return "", enc, false, err
	}
	back, err := enc.codec().NewEncoder().Bytes(s)
	if err != nil || !bytes.Equal(back, data) {
		return "", enc, false, ErrBinary
	}
	return string(s), enc, false, nil
}

// Serialize は保存用の文字列を作る（文字コード変換前）。
func (f *File) Serialize() string {
	if len(f.Lines) == 0 {
		return ""
	}
	nl := "\n"
	if f.CRLF {
		nl = "\r\n"
	}
	s := strings.Join(f.Lines, nl)
	if f.TrailingNewline {
		s += nl
	}
	return s
}

// Save は元の文字コード・改行コードで保存する。
// 読み込んだあとにほかのアプリが変更していたら、何も書かずに ErrChangedOnDisk を返す。
func (f *File) Save() error {
	data, err := f.encode()
	if err != nil {
		return err
	}
	if err := f.checkDisk(data); err != nil {
		return err
	}
	return f.write(data)
}

// Overwrite は、ほかのアプリの変更があっても上書き保存する。
func (f *File) Overwrite() error {
	data, err := f.encode()
	if err != nil {
		return err
	}
	return f.write(data)
}

// SaveCopy は元のファイルに触らず、同じフォルダに新しい名前で保存して、そのパスを返す。
func (f *File) SaveCopy() (string, error) {
	data, err := f.encode()
	if err != nil {
		return "", err
	}
	ext := filepath.Ext(f.Path)
	stem := strings.TrimSuffix(f.Path, ext)
	if strings.HasSuffix(stem, string(filepath.Separator)) { // .bashrc のような名前は全体を語幹とみなす
		stem, ext = f.Path, ""
	}
	for i := 1; ; i++ {
		path := fmt.Sprintf("%s-macmerge-%d%s", stem, i, ext)
		out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue // 既にあるファイルは上書きしない
		}
		if err != nil {
			return "", err
		}
		if info, err := os.Stat(f.Path); err == nil {
			_ = out.Chmod(info.Mode().Perm())
		}
		_, err = out.Write(data)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(path)
			return "", err
		}
		return path, nil
	}
}

// checkDisk は、ディスク上のファイルが最後に読み書きしたときのままかを確かめる。
// 更新日時ではなく中身で比べるので、内容が同じなら変更とはみなさない。
// 消えている場合や、これから書く内容と同じ場合は、失うものがないので問題なしとする。
func (f *File) checkDisk(next []byte) error {
	now, err := os.ReadFile(f.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if f.Exists && sha256.Sum256(now) == f.diskSum || bytes.Equal(now, next) {
		return nil
	}
	return fmt.Errorf("%s: %w", filepath.Base(f.Path), ErrChangedOnDisk)
}

// encode は保存するバイト列を作る。
func (f *File) encode() ([]byte, error) {
	if f.loadFailed {
		return nil, fmt.Errorf("%s: %w", filepath.Base(f.Path), ErrNotLoaded)
	}
	text := f.Serialize()
	if c := f.Enc.codec(); c != nil {
		data, err := c.NewEncoder().Bytes([]byte(text))
		if err != nil {
			return nil, fmt.Errorf("%s で表せない文字が含まれているため保存できません: %w", f.Enc, err)
		}
		return data, nil
	}
	if f.BOM {
		return append(append([]byte{}, utf8BOM...), text...), nil
	}
	return []byte(text), nil
}

func (f *File) write(data []byte) error {
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o755); err != nil {
		return err
	}
	tmp := f.Path + ".macmerge-tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if info, err := os.Stat(f.Path); err == nil {
		_ = os.Chmod(tmp, info.Mode().Perm())
	}
	if err := os.Rename(tmp, f.Path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	f.Exists = true
	f.diskSum = sha256.Sum256(data)
	return nil
}

// LoadLines は文字コードを判別して行の配列を返す（CLI 用）。
func LoadLines(path string) ([]string, error) {
	f, err := Load(path)
	if err != nil {
		return nil, err
	}
	return f.Lines, nil
}
