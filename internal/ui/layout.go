package ui

import (
	"sort"
	"strings"
	"unicode"

	"github.com/ShibuyaKosuke/macmerge/internal/edit"
)

// lineLayout は 1 行の文字の並び。画面上の横位置と、行の中の位置（rune 単位）を対応させる。
type lineLayout struct {
	runes []rune
	start []int     // 各文字の始まり。最後の要素は行の長さ
	x     []float32 // start と同じ添字の横位置。最後の要素は行の幅
}

// layoutCache は行ごとの計算結果を使い回す。カーソルを動かすたびに文字幅を測り直さないため。
type layoutCache struct {
	size  float32 // 計算したときの文字サイズ
	lines map[string]*lineLayout
	runes int                // lines に入っている文字数の合計
	width map[string]float32 // 1 文字の幅
}

func (c *layoutCache) reset() {
	*c = layoutCache{size: textSize(), lines: map[string]*lineLayout{}, width: map[string]float32{}}
}

func (c *layoutCache) line(s string) *lineLayout {
	if c.lines == nil || c.size != textSize() {
		c.reset()
	}
	if l, ok := c.lines[s]; ok {
		return l
	}
	r := []rune(s)
	if c.runes += len(r); len(c.lines) > 1000 || c.runes > 1_000_000 { // とても長い行でメモリを使いすぎない
		clear(c.lines)
		c.runes = len(r)
	}
	l := &lineLayout{runes: r, start: []int{0}, x: []float32{0}}
	prev := blank // 空白以外の、直前の文字
	for i, x := 0, float32(0); i < len(r); {
		next := edit.NextCluster(r, i)
		ch, before := string(r[i:next]), ""
		if unicode.IsSpace(r[i]) {
			before = prev // 空白は直前の文字と同じフォントで描かれ、フォントによって幅が違う
		} else {
			prev = ch
		}
		w, ok := c.width[before+ch]
		if !ok {
			w = measure(before+expandTabs(ch)).Width - measure(before).Width
			c.width[before+ch] = w
		}
		x += w
		i = next
		l.start, l.x = append(l.start, i), append(l.x, x)
	}
	c.lines[s] = l
	return l
}

func (l *lineLayout) width() float32 { return l.x[len(l.x)-1] }

// index は col を含む文字の番号。
func (l *lineLayout) index(col int) int {
	return max(sort.SearchInts(l.start, col+1)-1, 0)
}

// colX は、行の中の位置 col の横位置。
func (l *lineLayout) colX(col int) float32 { return l.x[l.index(col)] }

// xCol は、横位置 x に一番近い文字の境目。
func (l *lineLayout) xCol(x float32) int {
	i := sort.Search(len(l.x), func(i int) bool { return l.x[i] >= x })
	switch {
	case i == len(l.x):
		i--
	case i > 0 && x-l.x[i-1] < l.x[i]-x:
		i--
	}
	return l.start[i]
}

// visible は、横位置 from から幅 w の中に全体が見える文字の範囲（start の添字）を返す。
func (l *lineLayout) visible(from, w float32) (i, j int) {
	const eps = 0.01
	i = sort.Search(len(l.x), func(i int) bool { return l.x[i] >= from-eps })
	i = min(i, len(l.x)-1)
	j = sort.Search(len(l.x), func(j int) bool { return l.x[j] > from+w+eps }) - 1
	return i, max(i, j)
}

// text は start の添字 [i, j) の文字列（表示用にタブを展開したもの）。
func (l *lineLayout) text(i, j int) string {
	if i >= j {
		return ""
	}
	return expandTabs(string(l.runes[l.start[i]:l.start[j]]))
}

// blank は、英数字と同じフォントで描かれる、見えない文字（空白文字だと、続く日本語のフォントで描かれる）。
// 日本語で始まる文字列は少し下にずれて描かれるので、先頭に付けて高さをそろえる。
const blank = "\uFFFC"

func expandTabs(s string) string { return strings.ReplaceAll(s, "\t", "    ") }
