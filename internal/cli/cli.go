// Package cli はコマンドラインから比較結果を JSON で出力する。
// GUI（Fyne）には依存しないので、cgo なしでビルドできる。
package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ShibuyaKosuke/macmerge/internal/diff"
	"github.com/ShibuyaKosuke/macmerge/internal/folder"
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
  0 = 差異なし / 1 = 差異あり / 2 = エラー
`

// Options はコマンドラインオプション。
type Options struct {
	OnlyDiff bool
	Hunks    bool
	Compact  bool
}

// Loader はテキストファイルを行の配列として読む関数（文字コード判別は呼び出し側で差し替え可能）。
type Loader func(path string) ([]string, error)

// FileInfo はファイル 1 つ分の情報。
type FileInfo struct {
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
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

// Item はディレクトリ比較の 1 ファイル分。
type Item struct {
	Path   string    `json:"path"`
	Status string    `json:"status"` // identical | different | leftOnly | rightOnly
	Left   *FileInfo `json:"left,omitempty"`
	Right  *FileInfo `json:"right,omitempty"`
	Binary bool      `json:"binary,omitempty"`
	Hunks  []Hunk    `json:"hunks,omitempty"`
	Error  string    `json:"error,omitempty"`
}

// Summary は件数の集計。
type Summary struct {
	Total     int `json:"total"`
	Identical int `json:"identical"`
	Different int `json:"different"`
	LeftOnly  int `json:"leftOnly"`
	RightOnly int `json:"rightOnly"`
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

// Run は CLI を実行して終了コードを返す。load が nil なら UTF-8 として読む。
func Run(args []string, stdout, stderr io.Writer, load Loader) int {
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
	if load == nil {
		load = LoadUTF8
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
		rep := CompareDirs(left, right, opt, load)
		if rep.Summary.Total != rep.Summary.Identical {
			code = ExitDiff
		}
		report = rep
	} else {
		rep := CompareFiles(left, right, load)
		if !rep.Identical {
			code = ExitDiff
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
	default:
		return "rightOnly"
	}
}

// CompareDirs はディレクトリを比較してレポートを作る。
func CompareDirs(left, right string, opt Options, load Loader) DirReport {
	rep := DirReport{Type: "directory", Left: left, Right: right, Items: []Item{}}
	for _, it := range folder.Compare(left, right) {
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
		}
		if opt.OnlyDiff && it.Status == folder.Identical {
			continue
		}

		item := Item{Path: it.Rel, Status: statusName(it.Status)}
		if it.HasLeft {
			item.Left = &FileInfo{Size: it.LeftSize, Modified: it.LeftTime}
		}
		if it.HasRight {
			item.Right = &FileInfo{Size: it.RightSize, Modified: it.RightTime}
		}
		if opt.Hunks && it.Status == folder.Different {
			rel := filepath.FromSlash(it.Rel)
			hunks, binary, err := fileHunks(filepath.Join(left, rel), filepath.Join(right, rel), load)
			item.Hunks, item.Binary = hunks, binary
			if err != nil {
				item.Error = err.Error()
			}
		}
		rep.Items = append(rep.Items, item)
	}
	return rep
}

// CompareFiles はファイル 2 つを比較してレポートを作る（行単位の差分付き）。
func CompareFiles(left, right string, load Loader) FileReport {
	rep := FileReport{Type: "file", Left: left, Right: right, Hunks: []Hunk{}}
	rep.LeftInfo = fileInfo(left)
	rep.RightInfo = fileInfo(right)
	rep.Identical = folder.SameContents(left, right)
	if rep.Identical {
		return rep
	}
	hunks, binary, err := fileHunks(left, right, load)
	rep.Binary = binary
	if hunks != nil {
		rep.Hunks = hunks
	}
	if err != nil {
		rep.Error = err.Error()
	}
	return rep
}

func fileInfo(path string) *FileInfo {
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return &FileInfo{Size: st.Size(), Modified: st.ModTime()}
}

func fileHunks(left, right string, load Loader) ([]Hunk, bool, error) {
	if isBinary(left) || isBinary(right) {
		return nil, true, nil
	}
	a, err := load(left)
	if err != nil {
		return nil, false, err
	}
	b, err := load(right)
	if err != nil {
		return nil, false, err
	}
	res := diff.Compute(a, b, diff.Options{})
	hunks := make([]Hunk, 0, len(res.Blocks))
	for _, blk := range res.Blocks {
		hunks = append(hunks, Hunk{Left: side(a, blk.Left), Right: side(b, blk.Right)})
	}
	return hunks, false, nil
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

// LoadUTF8 はファイルを UTF-8 として読み、行に分ける（CRLF・BOM・末尾改行に対応）。
func LoadUTF8(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return SplitLines(string(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))), nil
}

// SplitLines はテキストを行の配列にする。
func SplitLines(s string) []string {
	if s == "" {
		return []string{}
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
