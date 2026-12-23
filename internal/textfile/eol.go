package textfile

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ShibuyaKosuke/macmerge/internal/diff"
)

// EOL は 1 行の終わりの改行コード。
type EOL int

const (
	NoEOL EOL = iota // 改行の無い最後の行
	LF
	CRLF
)

func (e EOL) String() string { return [...]string{"改行なし", "LF", "CRLF"}[e] }

// EOLAt は i 行目の改行コードを返す。
func (f *File) EOLAt(i int) EOL {
	switch {
	case i == len(f.Lines)-1 && !f.TrailingNewline:
		return NoEOL
	case f.crlfAt(i):
		return CRLF
	}
	return LF
}

// EOLs はファイルの中の改行コードの数。
type EOLs struct{ CRLF, LF int }

// EOLs は改行コードを数える。
func (f *File) EOLs() EOLs {
	var n EOLs
	for i := range f.Lines {
		switch f.EOLAt(i) {
		case CRLF:
			n.CRLF++
		case LF:
			n.LF++
		}
	}
	return n
}

// Mixed は改行コードが混在しているかを返す。
func (n EOLs) Mixed() bool { return n.CRLF > 0 && n.LF > 0 }

// Uniform は、すべての行の改行コードが同じとき、それを返す（混在なら NoEOL）。
func (n EOLs) Uniform() EOL {
	switch {
	case n.CRLF > 0 && n.LF == 0:
		return CRLF
	case n.LF > 0 && n.CRLF == 0:
		return LF
	}
	return NoEOL
}

func (n EOLs) String() string {
	if n.Mixed() {
		return fmt.Sprintf("CRLF %d 行・LF %d 行", n.CRLF, n.LF)
	}
	return n.Uniform().String()
}

// LineEnding は改行コードの表示名。
func (f *File) LineEnding() string {
	n := f.EOLs()
	if n.Mixed() {
		return "CRLF と LF が混在"
	}
	if n.Uniform() == NoEOL && slices.ContainsFunc(f.Lines, func(s string) bool { return strings.Contains(s, "\r") }) {
		return "CR" // 古い Mac の形式。行には分けていない
	}
	return n.Uniform().String()
}

// EOLDiff は、左右の改行コードの違い。文字の差異とは別に数える。
type EOLDiff struct {
	Left, Right EOLs
	Lines       int  // 左右で対応する行のうち、改行コードが違うものの数
	Final       bool // ファイルの最後の改行が、片側にだけある
}

// Any は違いがあるかを返す。
func (d EOLDiff) Any() bool { return d.Lines > 0 || d.Final }

// PerLine は、どちらかが混在していて、行ごとに見ないと違いが分からないかを返す。
func (d EOLDiff) PerLine() bool { return d.Lines > 0 && (d.Left.Mixed() || d.Right.Mixed()) }

// EOLDiffers は、表示行 r の左右の改行コードが違うかを返す。
// 片側にしかない行と、改行の無い最後の行は数えない（最後の改行は EOLDiff.Final で分かる）。
func EOLDiffers(l, r *File, row diff.Row) bool {
	if row.Left < 0 || row.Right < 0 {
		return false
	}
	a, b := l.EOLAt(row.Left), r.EOLAt(row.Right)
	return a != b && a != NoEOL && b != NoEOL
}

// CompareEOL は、行の対応 rows をもとに、左右の改行コードを比べる。
func CompareEOL(l, r *File, rows []diff.Row) EOLDiff {
	d := EOLDiff{Left: l.EOLs(), Right: r.EOLs()}
	for _, row := range rows {
		if EOLDiffers(l, r, row) {
			d.Lines++
		}
	}
	// 空のファイルには最後の行が無いので、改行の有無は比べない
	d.Final = len(l.Lines) > 0 && len(r.Lines) > 0 && l.TrailingNewline != r.TrailingNewline
	return d
}

// ChunkWithEOLOf は、全部の行を、改行コードだけを from に合わせて取り出す。
// pair[i] は i 行目に対応する from の行（無ければ -1）。対応する改行が無い行は、
// from の改行コードが 1 種類ならそれに合わせ、混在していればそのままにする。
func (f *File) ChunkWithEOLOf(from *File, pair []int) Chunk {
	c := f.Chunk(0, len(f.Lines))
	uniform := from.EOLs().Uniform()
	for i := range c.crlf {
		e := uniform
		if pair[i] >= 0 && from.EOLAt(pair[i]) != NoEOL {
			e = from.EOLAt(pair[i])
		}
		if e != NoEOL {
			c.crlf[i] = e == CRLF
		}
	}
	return c
}
