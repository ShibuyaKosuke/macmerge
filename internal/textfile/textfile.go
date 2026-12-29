// Package textfile はテキストファイルを読み込み、文字コードと改行コードを保ったまま保存する。
package textfile

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/ShibuyaKosuke/macmerge/internal/fileattr"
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

// ErrBrokenLink は、リンク先の無いシンボリックリンクに保存しようとしたときのエラー。
var ErrBrokenLink = errors.New("リンク先が見つからないリンクのため、保存できません")

// ErrReadOnly は、書き込みが禁止されているファイルに保存しようとしたときのエラー。
var ErrReadOnly = errors.New("書き込みが禁止されているため、保存できません")

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// File は読み込んだテキストファイル。
type File struct {
	Path            string
	Exists          bool
	IsLink          bool // シンボリックリンク（保存すると、リンク先のファイルが変わる）
	Lines           []string
	Enc             Encoding
	BOM             bool // UTF-8 の BOM 付きか
	CRLF            bool // 改行コード（混在しているときは多いほう）
	TrailingNewline bool

	// 改行コードが混在しているときだけ、行ごとに CRLF かどうかを持つ（混在していなければ nil）。
	// 触っていない行の改行コードが、保存で変わらないようにするため。
	crlf []bool

	doubt *Doubt // 文字コードを決めきれなかったとき（はっきりしていれば nil）

	loadFailed bool              // 読み込みに失敗し、Lines が実際の中身を表していない
	diskSum    [sha256.Size]byte // 最後に読み書きしたときのファイルの中身（Exists のときだけ有効）
}

// Loaded は中身を正しく読み込めたか（編集・保存してよいか）を返す。
func (f *File) Loaded() bool { return !f.loadFailed }

// Load はファイルを読み込む。存在しないパスは空のファイルとして扱う（フォルダ比較の「片側のみ」用）。
// エラーのときも File を返すが、Loaded は false で、保存はできない。
func Load(path string) (*File, error) { return loadWith(path, decode) }

func loadWith(path string, decode func([]byte) (string, Encoding, bool, error)) (*File, error) {
	f := &File{Path: path, TrailingNewline: true}
	if info, err := os.Lstat(path); err == nil {
		f.IsLink = info.Mode()&os.ModeSymlink != 0
	}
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
	f.doubt = findDoubt(data, enc)

	lines := strings.Split(text, "\n")
	last := len(lines) - 1
	crlf := make([]bool, last) // 最後の要素の後ろに改行は無い
	n := 0
	for i := range crlf {
		if s, ok := strings.CutSuffix(lines[i], "\r"); ok {
			lines[i], crlf[i] = s, true
			n++
		}
	}
	f.CRLF = n > 0 && n*2 >= last
	f.TrailingNewline = lines[last] == ""
	if f.TrailingNewline {
		lines = lines[:last]
	} else {
		crlf = append(crlf, f.CRLF)
	}
	if n > 0 && n < last {
		f.crlf = crlf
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
	// 日本語の文字コードのうち、元のバイト列に戻せるものを採用する。両方とも戻せるときは、自然に読めるほうにする
	sjis, isSJIS := lossless(data, ShiftJIS)
	euc, isEUC := lossless(data, EUCJP)
	if isSJIS && isEUC {
		enc, _ := guessJapanese(data)
		isSJIS = enc == ShiftJIS
	}
	switch {
	case isSJIS:
		return sjis, ShiftJIS, false, nil
	case isEUC:
		return euc, EUCJP, false, nil
	}
	s, err := Latin1.codec().NewDecoder().Bytes(data)
	return string(s), Latin1, false, err
}

// lossless は data を enc として読む。読めない文字があるか、元のバイト列に戻せないときは false を返す。
func lossless(data []byte, enc Encoding) (string, bool) {
	if enc == EUCJP && !maybeEUC(data) {
		return "", false
	}
	s, err := enc.codec().NewDecoder().Bytes(data)
	if err != nil || bytes.ContainsRune(s, utf8.RuneError) {
		return "", false
	}
	back, err := enc.codec().NewEncoder().Bytes(s)
	return string(s), err == nil && bytes.Equal(back, data)
}

// maybeEUC は、バイトの並びが EUC-JP としてありうるかを返す。大きな Shift_JIS のファイルを、すぐに除くため。
func maybeEUC(data []byte) bool {
	high := func(i int) bool { return i < len(data) && data[i] >= 0xA1 && data[i] <= 0xFE }
	for i := 0; i < len(data); i++ {
		switch b := data[i]; {
		case b < 0x80:
			continue
		case b == 0x8F && high(i+1):
			i++
		case b != 0x8E && !high(i):
			return false
		}
		if i++; !high(i) {
			return false
		}
	}
	return true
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
	var b strings.Builder
	for i, s := range f.Lines {
		b.WriteString(s)
		if i == len(f.Lines)-1 && !f.TrailingNewline {
			break
		}
		if f.crlfAt(i) {
			b.WriteByte('\r')
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func (f *File) crlfAt(i int) bool {
	if f.crlf != nil {
		return f.crlf[i]
	}
	return f.CRLF
}

// Chunk は連続した行と、その改行コード。
type Chunk struct {
	Lines []string
	crlf  []bool // nil なら、入れる場所に合わせて決める
}

// Chunk は [start, end) の行を取り出す。
func (f *File) Chunk(start, end int) Chunk {
	c := Chunk{Lines: slices.Clone(f.Lines[start:end]), crlf: make([]bool, end-start)}
	for i := range c.crlf {
		c.crlf[i] = f.crlfAt(start + i)
	}
	return c
}

// ChunkFrom は、lines の i 行目に、今の origin[i] 行目と同じ改行コードを付ける。
// 1 行が何行かに分かれても、ほかの行の改行コードがずれないようにするため。
func (f *File) ChunkFrom(lines []string, origin []int) Chunk {
	c := Chunk{Lines: lines, crlf: make([]bool, len(lines))}
	for i := range c.crlf {
		c.crlf[i] = f.crlfAt(origin[i])
	}
	return c
}

// Replace は [start, end) の行を c に置き換え、置き換える前の行を返す。
// 返した Chunk を同じ場所に入れ直せば、改行コードも含めて元に戻る。
// 行を変えるときは、行ごとの改行コードがずれないように必ずこれを使う。
func (f *File) Replace(start, end int, c Chunk) Chunk {
	old := f.Chunk(start, end)
	crlf := c.crlf
	if crlf == nil {
		crlf = f.inheritCRLF(start, old, len(c.Lines))
	}
	if f.crlf == nil && slices.Contains(crlf, !f.CRLF) {
		f.crlf = slices.Repeat([]bool{f.CRLF}, len(f.Lines))
	}
	if f.crlf != nil {
		f.crlf = slices.Replace(f.crlf, start, end, crlf...)
	}
	f.Lines = slices.Replace(f.Lines, start, end, c.Lines...)
	return old
}

// inheritCRLF は、old を n 行に置き換えるときの改行コードを決める。
// 残る行は元のまま、増えた行はすぐ上の行（無ければ下の行）に合わせる。
func (f *File) inheritCRLF(start int, old Chunk, n int) []bool {
	out := make([]bool, n)
	for i := range out {
		switch {
		case i < len(old.crlf):
			out[i] = old.crlf[i]
		case i > 0:
			out[i] = out[i-1]
		case start > 0:
			out[i] = f.crlfAt(start - 1)
		case start < len(f.Lines):
			out[i] = f.crlfAt(start)
		default:
			out[i] = f.CRLF
		}
	}
	if n > 0 && n < len(old.crlf) { // 行をつないだときは、最後の行の改行が残る
		out[n-1] = old.crlf[len(old.crlf)-1]
	}
	return out
}

// macToWindows は、Mac の日本語入力が使う文字と、Shift_JIS などで同じ文字にあたるものの対応。
// 見た目は同じでも Unicode の番号が違い、そのままでは保存できない。
var macToWindows = strings.NewReplacer(
	"\u301C", "\uFF5E", // 〜 波ダッシュ
	"\u2212", "\uFF0D", // − マイナス
	"\u2016", "\u2225", // ‖ 二重線
	"\u2014", "\u2015", // — ダッシュ
	"\u00A2", "\uFFE0", // ¢
	"\u00A3", "\uFFE1", // £
	"\u00AC", "\uFFE2", // ¬
)

// Normalize は、入力や貼り付けの文字列を、このファイルに保存できる形にそろえる。
func (f *File) Normalize(s string) string {
	s = strings.ReplaceAll(s, "\x00", "") // NUL があると、次に開くときバイナリとみなされる
	if f.Enc == ShiftJIS || f.Enc == EUCJP {
		s = macToWindows.Replace(s)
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

// Overwrite は、ほかのアプリの変更があっても上書き保存する。書き込みが禁止されているファイルには、保存しない。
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
			_ = out.Chmod(info.Mode().Perm() | 0o200) // 元が書き込み禁止でも、新しいファイルは編集できるようにする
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
	if f.doubt != nil && f.doubt.touched(f.Lines) {
		return nil, fmt.Errorf("%s: %w", filepath.Base(f.Path), ErrDoubtfulEncoding)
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
	path := f.Path
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real // シンボリックリンクを普通のファイルに置き換えず、リンク先に書く
	} else if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), ErrBrokenLink)
	}
	if err := checkWritable(path); err != nil {
		return err
	}
	if err := replaceFile(path, data); err != nil {
		return saveError(err)
	}
	f.Exists = true
	f.diskSum = sha256.Sum256(data)
	return nil
}

// checkWritable は、path に書き込んでよいかを、何も変えずに確かめる。無いファイルは、これから作るので問題なしとする。
// 入れ替えは、書き込みを禁止したファイルでもできてしまうので、開いて確かめる。
func checkWritable(path string) error {
	out, err := os.OpenFile(path, os.O_WRONLY, 0)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("%s: %w", filepath.Base(path), ErrReadOnly)
	case err != nil:
		return err
	}
	return out.Close()
}

// replaceFile は、data を同じフォルダの一時ファイルに全部書けてから、path と入れ替える。
// 途中で失敗したときは、path は元のまま残し、書きかけの一時ファイルは消す。
// 今あるファイルの持ち主、権限、拡張属性（Finder のタグなど）、作成日、ACL は、そのまま引き継ぐ。
func replaceFile(path string, data []byte) (err error) {
	tmp := path + ".macmerge-tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			out.Close() // 閉じたあとなら、何も起きない
			_ = os.Remove(tmp)
		}
	}()
	old, statErr := os.Stat(path)
	if statErr == nil {
		if err := fileattr.Keep(path, old, tmp); err != nil {
			return err
		}
		_ = out.Chmod(old.Mode().Perm())
	}
	if _, err := out.Write(data); err != nil {
		return err
	}
	// ネットワーク上のディスクなどでは、空きが足りないことが、書き終えてから分かる。入れ替える前に確かめる
	if err := out.Sync(); err != nil && !errors.Is(err, errors.ErrUnsupported) && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOTTY) {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if statErr == nil {
		if err := fileattr.KeepCreatedAndACL(path, old, tmp); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, path); err != nil {
		fileattr.DropACL(tmp)
		return err
	}
	return nil
}

// saveError は、空き容量が足りないときのエラーを、理由とファイルの状態が分かる文にする。
func saveError(err error) error {
	if !errors.Is(err, syscall.ENOSPC) && !errors.Is(err, syscall.EDQUOT) {
		return err
	}
	if pe := (*fs.PathError)(nil); errors.As(err, &pe) {
		err = pe.Err // もう無い一時ファイルの名前は見せない
	}
	return fmt.Errorf("空き容量が足りないため、保存しませんでした。\n元のファイルは変わっていません。画面の内容も残っています。\n空きを作ってから、もう一度保存してください。\n\n（%w）", err)
}
