// Package diff は行単位の差分（Myers 法）と行内差分を計算する。
package diff

import (
	"strings"
	"unicode"
)

// Options は比較オプション。
type Options struct {
	IgnoreWhitespace bool
	IgnoreCase       bool
}

// Kind は 1 行の比較結果。
type Kind int

const (
	Equal     Kind = iota // 同一行
	Changed               // 両側に行があり内容が違う
	LeftOnly              // 左にだけある行
	RightOnly             // 右にだけある行
)

// Range は半開区間 [Start, End)。
type Range struct{ Start, End int }

// Len は区間の長さ。
func (r Range) Len() int { return r.End - r.Start }

// Row は画面に並べる 1 行（左右ペア）。Left / Right / Block は無いとき -1。
type Row struct {
	Left, Right int
	Kind        Kind
	Block       int
}

// Block は連続した差異のかたまり（WinMerge の「差異」1 個に相当）。
type Block struct {
	Left, Right Range // 各ファイルの行範囲
	Rows        Range // Result.Rows 内の範囲
}

// Result は比較結果。
type Result struct {
	Rows   []Row
	Blocks []Block
}

// maxEditDistance を超えるほど違うファイルは、残りを丸ごと置き換えとして扱う（メモリ保護）。
const maxEditDistance = 4000

func normalize(s string, o Options) string {
	if o.IgnoreWhitespace {
		s = strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, s)
	}
	if o.IgnoreCase {
		s = strings.ToLower(s)
	}
	return s
}

// Compute は a（左）と b（右）の行差分を計算する。
func Compute(a, b []string, o Options) Result {
	na, nb := a, b
	if o.IgnoreWhitespace || o.IgnoreCase {
		na = make([]string, len(a))
		for i, s := range a {
			na[i] = normalize(s, o)
		}
		nb = make([]string, len(b))
		for i, s := range b {
			nb[i] = normalize(s, o)
		}
	}
	removed, inserted := editScript(na, nb)

	var res Result
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		ls, rs := i, j
		for i < len(a) && (removed[i] || j >= len(b)) {
			i++
		}
		for j < len(b) && (inserted[j] || i >= len(a)) {
			j++
		}
		if i > ls || j > rs {
			lc, rc := i-ls, j-rs
			blockID := len(res.Blocks)
			rowStart := len(res.Rows)
			for k := 0; k < max(lc, rc); k++ {
				row := Row{Left: -1, Right: -1, Block: blockID}
				if k < lc {
					row.Left = ls + k
				}
				if k < rc {
					row.Right = rs + k
				}
				switch {
				case row.Left >= 0 && row.Right >= 0:
					row.Kind = Changed
				case row.Left >= 0:
					row.Kind = LeftOnly
				default:
					row.Kind = RightOnly
				}
				res.Rows = append(res.Rows, row)
			}
			res.Blocks = append(res.Blocks, Block{
				Left:  Range{ls, i},
				Right: Range{rs, j},
				Rows:  Range{rowStart, len(res.Rows)},
			})
		} else {
			res.Rows = append(res.Rows, Row{Left: i, Right: j, Kind: Equal, Block: -1})
			i++
			j++
		}
	}
	return res
}

// editScript は a から削除する行・b に挿入する行の印を返す。
func editScript(a, b []string) (removed, inserted []bool) {
	removed = make([]bool, len(a))
	inserted = make([]bool, len(b))

	// 共通の先頭・末尾を除いて計算量を減らす
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	ma, mb := a[pre:len(a)-suf], b[pre:len(b)-suf]

	rm, in, ok := myers(ma, mb)
	if !ok { // 違いすぎる: 中間部分を丸ごと置き換え扱い
		for k := range ma {
			removed[pre+k] = true
		}
		for k := range mb {
			inserted[pre+k] = true
		}
		return
	}
	for _, k := range rm {
		removed[pre+k] = true
	}
	for _, k := range in {
		inserted[pre+k] = true
	}
	return
}

type window struct {
	base int
	vals []int
}

func (w window) at(i int) int { return w.vals[i-w.base] }

// myers は Myers の O(ND) アルゴリズム。削除行・挿入行のインデックスを返す。
func myers(a, b []string) (removed, inserted []int, ok bool) {
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil, nil, true
	}
	maxD := n + m
	off := maxD + 1
	v := make([]int, 2*maxD+3)
	var trace []window

	found := false
	for d := 0; d <= maxD && !found; d++ {
		if d > maxEditDistance {
			return nil, nil, false
		}
		lo, hi := off-d-1, off+d+2
		trace = append(trace, window{base: lo, vals: append([]int(nil), v[lo:hi]...)})
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				x = v[off+k+1]
			} else {
				x = v[off+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[off+k] = x
			if x >= n && y >= m {
				found = true
				break
			}
		}
	}

	x, y := n, m
	for d := len(trace) - 1; d > 0; d-- {
		w := trace[d]
		k := x - y
		var prevK int
		if k == -d || (k != d && w.at(off+k-1) < w.at(off+k+1)) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := w.at(off + prevK)
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			x--
			y--
		}
		if x == prevX {
			inserted = append(inserted, prevY)
		} else {
			removed = append(removed, prevX)
		}
		x, y = prevX, prevY
	}
	return removed, inserted, true
}

// Inline は 2 行の共通の先頭・末尾を除いた「違う部分」の範囲（rune 単位）を返す。
func Inline(a, b string) (Range, Range) {
	x, y := []rune(a), []rune(b)
	p := 0
	for p < len(x) && p < len(y) && x[p] == y[p] {
		p++
	}
	s := 0
	for s < len(x)-p && s < len(y)-p && x[len(x)-1-s] == y[len(y)-1-s] {
		s++
	}
	return Range{p, len(x) - s}, Range{p, len(y) - s}
}
