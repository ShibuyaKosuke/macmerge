// Package cli はコマンドラインから比較結果を JSON で出力する。
// GUI（Fyne）には依存しないので、cgo なしでビルドできる。
package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ShibuyaKosuke/macmerge/internal/diff"
	"github.com/ShibuyaKosuke/macmerge/internal/folder"
	"github.com/ShibuyaKosuke/macmerge/internal/textfile"
)

// 終了コード（diff コマンドと同じ慣習）
const (
	ExitSame  = 0 // 差異なし
	ExitDiff  = 1 // 差異あり
	ExitError = 2 // エラー
)

const usage = `使い方:
  macmerge --json [オプション] <左> <右>

  <左> <右> にはディレクトリ 2 つ、またはファイル 2 つを指定します。
  比較結果を JSON で標準出力に書き出します。

オプション:
  --only-diff   同一のファイルを出力しない（ディレクトリ比較）
  --hunks       相違ファイルの行単位の差分も出力する（ディレクトリ比較）
  --compact     インデントなしの 1 行 JSON で出力する
  -h, --help    このヘルプを表示する

終了コード:
  0 = 差異なし / 1 = 差異あり / 2 = エラー（読めないフォルダやファイルがあり、比べきれなかったときも）
`

// Options はコマンドラインオプション。
type Options struct {
	OnlyDiff bool
	Hunks    bool
	Compact  bool
}

// FileInfo はファイル 1 つ分の情報。
type FileInfo struct {
	Size     *int64     `json:"size,omitempty"` // 読めず、分からないときは出力しない（0 バイトは出力する）
	Modified *time.Time `json:"modified,omitempty"`

	// ディレクトリ比較で、ファイル以外のものやリンクのときだけ出力する
	Kind    string `json:"kind,omitempty"`    // directory | broken（開けないリンク） | unreadableDirectory | unreadableFile
	Link    string `json:"link,omitempty"`    // リンクに書かれているリンク先
	ViaLink bool   `json:"viaLink,omitempty"` // 途中のディレクトリがリンク
}

// Side はハンクの片側。Start は 1 始まりの行番号、Count が 0 のときは Start の行の前に挿入される位置。
type Side struct {
	Start int      `json:"start"`
	Count int      `json:"count"`
	Lines []string `json:"lines"`
}

// Hunk は連続した差異 1 か所。
type Hunk struct {
	Left  Side `json:"left"`
	Right Side `json:"right"`
}

// LineEndings は左右の改行コードの違い。違いがあるときだけ出力する。
type LineEndings struct {
	Left           EOLInfo `json:"left"`
	Right          EOLInfo `json:"right"`
	DifferentLines int     `json:"differentLines"` // 左右で対応する行のうち、改行コードが違うものの数
}

// EOLInfo は片側の改行コードごとの行数と、最後の行が改行で終わっているか。
type EOLInfo struct {
	CRLF         int  `json:"crlf"`
	LF           int  `json:"lf"`
	FinalNewline bool `json:"finalNewline"`
}

// Encodings は左右の文字コードの違い。違いがあるときだけ出力する。
type Encodings struct {
	Left  EncodingInfo `json:"left"`
	Right EncodingInfo `json:"right"`
}

// EncodingInfo は片側の文字コードと、先頭に BOM があるか。
type EncodingInfo struct {
	Name string `json:"name"`
	BOM  bool   `json:"bom"`
}

// Item はディレクトリ比較の 1 ファイル分。
type Item struct {
	Path   string    `json:"path"`
	Status string    `json:"status"` // identical | different | leftOnly | rightOnly | unreadable（読めないフォルダやファイルがあり、比べられない）
	Left   *FileInfo `json:"left,omitempty"`
	Right  *FileInfo `json:"right,omitempty"`
	Binary bool      `json:"binary,omitempty"`
	Hunks  []Hunk    `json:"hunks,omitempty"`
	Error  string    `json:"error,omitempty"`

	Encodings   *Encodings   `json:"encodings,omitempty"`
	LineEndings *LineEndings `json:"lineEndings,omitempty"`
}

// Summary は件数の集計。
type Summary struct {
	Total     int `json:"total"`
	Identical int `json:"identical"`
	Different int `json:"different"`
	LeftOnly  int `json:"leftOnly"`
	RightOnly int `json:"rightOnly"`

	Unreadable int `json:"unreadable"` // 読めないフォルダやファイルがあり、比べられなかった数
}

// DirReport はディレクトリ比較の結果。
type DirReport struct {
	Type    string  `json:"type"` // "directory"
	Left    string  `json:"left"`
	Right   string  `json:"right"`
	Summary Summary `json:"summary"`
	Items   []Item  `json:"items"`
}

// FileReport はファイル比較の結果。
type FileReport struct {
	Type      string    `json:"type"` // "file"
	Left      string    `json:"left"`
	Right     string    `json:"right"`
	Identical bool      `json:"identical"`
	Binary    bool      `json:"binary,omitempty"`
	LeftInfo  *FileInfo `json:"leftInfo"`
	RightInfo *FileInfo `json:"rightInfo"`
	Hunks     []Hunk    `json:"hunks"`
	Error     string    `json:"error,omitempty"`

	Encodings   *Encodings   `json:"encodings,omitempty"`
	LineEndings *LineEndings `json:"lineEndings,omitempty"`

	unreadable bool // 読めないため、同じかどうか分からない（Error に理由がある）
}

// IsCLI は引数に --json があるか（GUI を起動せずに CLI として動くか）を返す。
func IsCLI(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--json" || a == "-json" {
			return true
		}
	}
	return false
}

// Run は CLI を実行して終了コードを返す。
func Run(args []string, stdout, stderr io.Writer) int {
	var opt Options
	var paths []string
	onlyPaths := false
	for _, a := range args {
		if onlyPaths || a == "-" || !strings.HasPrefix(a, "-") {
			paths = append(paths, a)
			continue
		}
		switch a {
		case "--":
			onlyPaths = true
		case "--json", "-json":
		case "--only-diff":
			opt.OnlyDiff = true
		case "--hunks":
			opt.Hunks = true
		case "--compact":
			opt.Compact = true
		case "-h", "--help":
			fmt.Fprint(stdout, usage)
			return ExitSame
		default:
			fmt.Fprintf(stderr, "不明なオプション: %s\n\n%s", a, usage)
			return ExitError
		}
	}
	if len(paths) != 2 {
		fmt.Fprint(stderr, usage)
		return ExitError
	}

	left, lerr := filepath.Abs(paths[0])
	right, rerr := filepath.Abs(paths[1])
	if lerr != nil || rerr != nil {
		fmt.Fprintln(stderr, "パスを解決できません")
		return ExitError
	}
	li, err := os.Stat(left)
	if err != nil {
		fmt.Fprintf(stderr, "左のパスが見つかりません: %s\n", left)
		return ExitError
	}
	ri, err := os.Stat(right)
	if err != nil {
		fmt.Fprintf(stderr, "右のパスが見つかりません: %s\n", right)
		return ExitError
	}
	if li.IsDir() != ri.IsDir() {
		fmt.Fprintln(stderr, "ディレクトリ同士、またはファイル同士を指定してください")
		return ExitError
	}

	var report any
	code := ExitSame
	if li.IsDir() {
		rep, err := CompareDirs(left, right, opt)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return ExitError
		}
		if rep.Summary.Total != rep.Summary.Identical {
			code = ExitDiff
		}
		if n := rep.Summary.Unreadable; n > 0 {
			fmt.Fprintf(stderr, "読めないフォルダやファイルがあるため、%d 件を比べられませんでした\n", n)
			code = ExitError
		}
		report = rep
	} else {
		rep := CompareFiles(left, right)
		if !rep.Identical {
			code = ExitDiff
		}
		if rep.unreadable {
			fmt.Fprintln(stderr, rep.Error)
			code = ExitError
		}
		report = rep
	}

	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	if !opt.Compact {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(report); err != nil {
		fmt.Fprintln(stderr, err)
		return ExitError
	}
	return code
}

func statusName(s folder.Status) string {
	switch s {
	case folder.Identical:
		return "identical"
	case folder.Different:
		return "different"
	case folder.LeftOnly:
		return "leftOnly"
	case folder.RightOnly:
		return "rightOnly"
	default:
		return "unreadable"
	}
}

// CompareDirs はディレクトリを比較してレポートを作る。left か right 自体を読めないときはエラーを返す。
func CompareDirs(left, right string, opt Options) (DirReport, error) {
	rep := DirReport{Type: "directory", Left: left, Right: right, Items: []Item{}}
	items, err := folder.Compare(left, right)
	if err != nil {
		return rep, err
	}
	for _, it := range items {
		rep.Summary.Total++
		switch it.Status {
		case folder.Identical:
			rep.Summary.Identical++
		case folder.Different:
			rep.Summary.Different++
		case folder.LeftOnly:
			rep.Summary.LeftOnly++
		case folder.RightOnly:
			rep.Summary.RightOnly++
		case folder.Unreadable:
			rep.Summary.Unreadable++
		}
		if opt.OnlyDiff && it.Status == folder.Identical {
			continue
		}

		item := Item{Path: it.Rel, Status: statusName(it.Status)}
		if it.HasLeft {
			item.Left = itemInfo(it.Left, it.LeftSize, it.LeftTime)
		}
		if it.HasRight {
			item.Right = itemInfo(it.Right, it.RightSize, it.RightTime)
		}
		item.Error = it.UnreadableReason()
		if opt.Hunks && it.Status == folder.Different && it.Left.Kind == folder.File && it.Right.Kind == folder.File {
			rel := filepath.FromSlash(it.Rel)
			d, err := compareText(filepath.Join(left, rel), filepath.Join(right, rel))
			item.Hunks, item.Encodings, item.LineEndings, item.Binary = d.hunks, d.enc, d.eol, d.binary
			if err != nil {
				item.Error = err.Error()
			}
		}
		rep.Items = append(rep.Items, item)
	}
	return rep, nil
}

// CompareFiles はファイル 2 つを比較してレポートを作る（行単位の差分付き）。
func CompareFiles(left, right string) FileReport {
	rep := FileReport{Type: "file", Left: left, Right: right, Hunks: []Hunk{}}
	rep.LeftInfo = fileInfo(left)
	rep.RightInfo = fileInfo(right)
	same, lerr, rerr := folder.CompareContents(left, right)
	if err := errors.Join(lerr, rerr); err != nil {
		rep.Error, rep.unreadable = err.Error(), true
		return rep
	}
	if rep.Identical = same; same {
		return rep
	}
	d, err := compareText(left, right)
	rep.Encodings, rep.LineEndings, rep.Binary = d.enc, d.eol, d.binary
	if d.hunks != nil {
		rep.Hunks = d.hunks
	}
	if err != nil {
		rep.Error = err.Error()
	}
	return rep
}

func itemInfo(e folder.Entry, size int64, mod time.Time) *FileInfo {
	kind := map[folder.Kind]string{
		folder.Folder: "directory", folder.Broken: "broken",
		folder.UnreadableFolder: "unreadableDirectory", folder.UnreadableFile: "unreadableFile",
	}[e.Kind]
	info := &FileInfo{Kind: kind, Link: e.Link, ViaLink: e.Via}
	if !mod.IsZero() {
		info.Size, info.Modified = &size, &mod
	}
	return info
}

func fileInfo(path string) *FileInfo {
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	size, mod := st.Size(), st.ModTime()
	return &FileInfo{Size: &size, Modified: &mod}
}

// textDiff は、違うファイル 2 つをテキストとして比べた結果。
type textDiff struct {
	hunks  []Hunk
	enc    *Encodings
	eol    *LineEndings
	binary bool
}

func compareText(left, right string) (textDiff, error) {
	if isBinary(left) || isBinary(right) {
		return textDiff{binary: true}, nil
	}
	a, err := textfile.Load(left)
	if err != nil {
		return textDiff{}, err
	}
	b, err := textfile.Load(right)
	if err != nil {
		return textDiff{}, err
	}
	res := diff.Compute(a.Lines, b.Lines, diff.Options{})
	hunks := make([]Hunk, 0, len(res.Blocks))
	for _, blk := range res.Blocks {
		hunks = append(hunks, Hunk{Left: side(a.Lines, blk.Left), Right: side(b.Lines, blk.Right)})
	}
	return textDiff{hunks: hunks, enc: encodings(a, b), eol: lineEndings(a, b, res.Rows)}, nil
}

func encodings(a, b *textfile.File) *Encodings {
	if !textfile.CompareEncoding(a, b).Any() {
		return nil
	}
	return &Encodings{
		Left:  EncodingInfo{a.Enc.String(), a.HasBOM()},
		Right: EncodingInfo{b.Enc.String(), b.HasBOM()},
	}
}

func lineEndings(a, b *textfile.File, rows []diff.Row) *LineEndings {
	d := textfile.CompareEOL(a, b, rows)
	if !d.Any() {
		return nil
	}
	return &LineEndings{
		Left:           EOLInfo{d.Left.CRLF, d.Left.LF, a.TrailingNewline},
		Right:          EOLInfo{d.Right.CRLF, d.Right.LF, b.TrailingNewline},
		DifferentLines: d.Lines,
	}
}

func side(lines []string, r diff.Range) Side {
	return Side{
		Start: r.Start + 1,
		Count: r.Len(),
		Lines: append(make([]string, 0, r.Len()), lines[r.Start:r.End]...),
	}
}

// isBinary は先頭 8000 バイトに NUL があればバイナリとみなす（UTF-16 の BOM 付きは除く）。
func isBinary(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 8000)
	n, _ := io.ReadFull(f, buf)
	buf = buf[:n]
	if bytes.HasPrefix(buf, []byte{0xFF, 0xFE}) || bytes.HasPrefix(buf, []byte{0xFE, 0xFF}) {
		return false
	}
	return bytes.IndexByte(buf, 0) >= 0
}
