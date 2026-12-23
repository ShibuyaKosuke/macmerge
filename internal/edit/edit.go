// Package edit は、行の配列で表したテキストの編集（位置の計算・置き換え）を行う。画面には依存しない。
package edit

import (
	"strings"
	"unicode"
)

// Pos はテキスト中の位置。Col は rune 単位で、行末は行の長さと等しい。
type Pos struct{ Line, Col int }

// Before は p が q より前にあるかを返す。
func (p Pos) Before(q Pos) bool { return p.Line < q.Line || p.Line == q.Line && p.Col < q.Col }

// Order は 2 つの位置を前後の順に並べる。
func Order(p, q Pos) (Pos, Pos) {
	if q.Before(p) {
		return q, p
	}
	return p, q
}

// Clamp は p を lines の範囲に収める。行が無いときは先頭になる。
func Clamp(lines []string, p Pos) Pos {
	if len(lines) == 0 || p.Line < 0 {
		return Pos{}
	}
	if p.Line >= len(lines) {
		return End(lines)
	}
	return Pos{p.Line, min(max(p.Col, 0), RuneLen(lines[p.Line]))}
}

// End はテキストの末尾の位置。
func End(lines []string) Pos {
	if len(lines) == 0 {
		return Pos{}
	}
	return Pos{len(lines) - 1, RuneLen(lines[len(lines)-1])}
}

// RuneLen は s の rune 数。
func RuneLen(s string) int { return len([]rune(s)) }

func lineAt(lines []string, i int) []rune {
	if i < 0 || i >= len(lines) {
		return nil
	}
	return []rune(lines[i])
}

// Replacement は、行 [Start, End) を Lines に置き換える編集。Caret は編集後のカーソル位置。
type Replacement struct {
	Start, End int
	Lines      []string
	Caret      Pos
}

// Replace は from から to までを text に置き換える編集を作る。lines は変更しない。
func Replace(lines []string, from, to Pos, text string) Replacement {
	from, to = Order(Clamp(lines, from), Clamp(lines, to))
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	head := string(lineAt(lines, from.Line)[:from.Col])
	tail := string(lineAt(lines, to.Line)[to.Col:])
	ins := strings.Split(text, "\n")
	last := len(ins) - 1
	caret := Pos{from.Line + last, RuneLen(ins[last])}
	if last == 0 {
		caret.Col += from.Col
	}

	r := Replacement{Start: from.Line, End: min(to.Line+1, len(lines)), Lines: ins, Caret: caret}
	// 書いてあった内容をすべて消したら、改行だけのファイルではなく空のファイルにする
	if text == "" && from == (Pos{}) && to == End(lines) && strings.Trim(Text(lines, from, to), "\n") != "" {
		r.Lines = nil
		return r
	}
	ins[0] = head + ins[0]
	ins[last] += tail
	return r
}

// Text は from から to までの文字列を返す（改行は \n）。
func Text(lines []string, from, to Pos) string {
	from, to = Order(Clamp(lines, from), Clamp(lines, to))
	if from.Line == to.Line {
		return string(lineAt(lines, from.Line)[from.Col:to.Col])
	}
	var b strings.Builder
	b.WriteString(string(lineAt(lines, from.Line)[from.Col:]))
	for i := from.Line + 1; i < to.Line; i++ {
		b.WriteByte('\n')
		b.WriteString(lines[i])
	}
	b.WriteByte('\n')
	b.WriteString(string(lineAt(lines, to.Line)[:to.Col]))
	return b.String()
}

// Left は 1 文字前の位置。行頭なら前の行の末尾。
func Left(lines []string, p Pos) Pos {
	if p.Col > 0 {
		return Pos{p.Line, PrevCluster(lineAt(lines, p.Line), p.Col)}
	}
	if p.Line > 0 {
		return Pos{p.Line - 1, RuneLen(lines[p.Line-1])}
	}
	return p
}

// Right は 1 文字後の位置。行末なら次の行の先頭。
func Right(lines []string, p Pos) Pos {
	r := lineAt(lines, p.Line)
	if p.Col < len(r) {
		return Pos{p.Line, NextCluster(r, p.Col)}
	}
	if p.Line < len(lines)-1 {
		return Pos{p.Line + 1, 0}
	}
	return p
}

// joinsPrev は、r[i] が前の文字と合わせて 1 文字に見えるか（濁点の結合文字、絵文字の修飾など）を返す。
func joinsPrev(r []rune, i int) bool {
	const zwj = 0x200D
	c := r[i]
	switch {
	case unicode.Is(unicode.Mn, c), unicode.Is(unicode.Me, c), c == zwj:
		return true
	case c >= 0xFE00 && c <= 0xFE0F, c >= 0x1F3FB && c <= 0x1F3FF: // 異体字セレクタ、肌の色
		return true
	case r[i-1] == zwj:
		return true
	case isRegional(c) && isRegional(r[i-1]): // 国旗は 2 つで 1 文字
		n := 0
		for j := i - 1; j >= 0 && isRegional(r[j]); j-- {
			n++
		}
		return n%2 == 1
	}
	return false
}

func isRegional(c rune) bool { return c >= 0x1F1E6 && c <= 0x1F1FF }

// NextCluster は、col の次の文字の始まりを返す。
func NextCluster(r []rune, col int) int {
	for col++; col < len(r) && joinsPrev(r, col); col++ {
	}
	return min(col, len(r))
}

// PrevCluster は、col の前の文字の始まりを返す。
func PrevCluster(r []rune, col int) int {
	for col--; col > 0 && joinsPrev(r, col); col-- {
	}
	return max(col, 0)
}

type class int

const (
	space class = iota
	word
	hiragana
	katakana
	han
	symbol
)

func classOf(c rune) class {
	switch {
	case unicode.IsSpace(c):
		return space
	case unicode.Is(unicode.Hiragana, c):
		return hiragana
	case unicode.Is(unicode.Katakana, c), c == 'ー':
		return katakana
	case unicode.Is(unicode.Han, c), c == '々':
		return han
	case c == '_', unicode.IsLetter(c), unicode.IsDigit(c), unicode.IsMark(c):
		return word
	}
	return symbol
}

// WordAt は、col にある単語の範囲を返す。日本語は文字の種類の変わり目で区切る。
func WordAt(s string, col int) (start, end int) {
	r := []rune(s)
	if len(r) == 0 {
		return 0, 0
	}
	col = min(max(col, 0), len(r)-1)
	c := classOf(r[col])
	start, end = col, col+1
	for start > 0 && classOf(r[start-1]) == c {
		start--
	}
	for end < len(r) && classOf(r[end]) == c {
		end++
	}
	return start, end
}
