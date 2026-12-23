package edit

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Query は検索の条件。
type Query struct {
	Text          string
	CaseSensitive bool // 大文字と小文字を区別する
	Word          bool // 単語として独立しているものだけを探す
	Regexp        bool // Text を正規表現として読む（Go の regexp の書き方。1 行ずつ調べる）
}

// Match は見つかった場所。1 行の中に収まり、正規表現によっては幅が無いこともある。
type Match struct{ From, To Pos }

// Empty は幅の無い一致（正規表現の ^ など）かを返す。
func (m Match) Empty() bool { return m.From == m.To }

// Searcher は 1 つの条件で検索と置換を行う。中身は変わらないので、裏で動く処理からも使える。
type Searcher struct {
	query Query
	fold  bool           // text は ASCII の小文字で、大文字と小文字を区別しない
	re    *regexp.Regexp // nil なら text をそのまま探す
	text  string
}

// NewSearcher は検索の準備をする。Text が空、または正規表現として読めないときはエラーを返す。
func NewSearcher(q Query) (*Searcher, error) {
	s := &Searcher{query: q, text: q.Text}
	if q.Text == "" {
		return nil, errors.New("検索する文字列がありません")
	}
	expr := q.Text
	if !q.Regexp {
		switch {
		case q.CaseSensitive || strings.ToLower(q.Text) == q.Text && strings.ToUpper(q.Text) == q.Text:
			return s, nil // 日本語や数字のように、大文字と小文字の無い文字だけ
		case isASCII(q.Text):
			s.text, s.fold = strings.ToLower(q.Text), true
			return s, nil
		}
		expr = regexp.QuoteMeta(q.Text)
	}
	if !q.CaseSensitive {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, describeSyntax(err)
	}
	s.re = re
	return s, nil
}

func isASCII(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r >= utf8.RuneSelf }) < 0
}

func describeSyntax(err error) error {
	var e *syntax.Error
	if !errors.As(err, &e) {
		return errors.New("正規表現を読み取れません")
	}
	switch e.Code {
	case syntax.ErrMissingParen, syntax.ErrUnexpectedParen:
		return errors.New("正規表現の ( と ) の数が合っていません")
	case syntax.ErrMissingBracket:
		return errors.New("正規表現の [ が閉じられていません")
	case syntax.ErrMissingRepeatArgument, syntax.ErrInvalidRepeatOp:
		return fmt.Errorf("正規表現の %s の前に、繰り返す文字がありません", e.Expr)
	case syntax.ErrTrailingBackslash:
		return errors.New("正規表現が \\ で終わっています")
	case syntax.ErrInvalidPerlOp, syntax.ErrInvalidEscape:
		return fmt.Errorf("正規表現の %s には対応していません", e.Expr)
	}
	return fmt.Errorf("正規表現の %s を読み取れません", e.Expr)
}

// next は、line のバイト位置 at 以降で最初の一致を返す（単語の条件は調べない）。
func (s *Searcher) next(line string, at int) (from, to int, ok bool) {
	i := -1
	if s.fold {
		i = indexFold(line[at:], s.text)
	} else {
		i = strings.Index(line[at:], s.text)
	}
	if i < 0 {
		return 0, 0, false
	}
	return at + i, at + i + len(s.text), true
}

// indexFold は、ASCII の小文字だけの sub を、大文字と小文字を区別せずに探す。
func indexFold(s, sub string) int {
	lower := func(c byte) byte {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		return c
	}
next:
	for i := 0; i+len(sub) <= len(s); i++ {
		for j := 0; j < len(sub); j++ {
			if lower(s[i+j]) != sub[j] {
				continue next
			}
		}
		return i
	}
	return -1
}

// spans は 1 行の中の一致を、regexp と同じ形（バイト位置の組。続きは部分一致）で順に返す。
func (s *Searcher) spans(line string) [][]int {
	var out [][]int
	if s.re != nil {
		out = s.re.FindAllStringSubmatchIndex(line, -1)
		if s.query.Word {
			out = slices.DeleteFunc(out, func(m []int) bool { return m[0] == m[1] || !isWord(line, m[0], m[1]) })
		}
		return out
	}
	for at := 0; at <= len(line); {
		from, to, ok := s.next(line, at)
		if !ok {
			break
		}
		if s.query.Word && !isWord(line, from, to) || splitsCluster(line, to) {
			_, n := utf8.DecodeRuneInString(line[from:])
			at = from + n
			continue
		}
		out = append(out, []int{from, to})
		at = to
	}
	return out
}

// splitsCluster は、at で区切ると 1 つに見える文字が分かれるか（「か」と濁点の結合文字など）を返す。
func splitsCluster(line string, at int) bool {
	if at >= len(line) || line[at] < utf8.RuneSelf {
		return false
	}
	next, _ := utf8.DecodeRuneInString(line[at:])
	prev, _ := utf8.DecodeLastRuneInString(line[:at])
	return !isRegional(next) && joinsPrev([]rune{prev, next}, 1)
}

// isWord は、[from, to) の両端が単語の境目かを返す。境目はダブルクリックで選ぶ単語と同じ。
func isWord(line string, from, to int) bool {
	return isBoundary(line, from) && isBoundary(line, to)
}

func isBoundary(line string, at int) bool {
	if at <= 0 || at >= len(line) {
		return true
	}
	prev, _ := utf8.DecodeLastRuneInString(line[:at])
	next, _ := utf8.DecodeRuneInString(line[at:])
	p, n := classOf(prev), classOf(next)
	return p != n || p == symbol || p == space
}

// Line は、行 line（n 行目）の中の一致を順に返す。
func (s *Searcher) Line(line string, n int) []Match {
	spans := s.spans(line)
	if len(spans) == 0 {
		return nil
	}
	out := make([]Match, len(spans))
	at, col := 0, 0
	colOf := func(b int) int {
		col += utf8.RuneCountInString(line[at:b])
		at = b
		return col
	}
	for i, m := range spans {
		from := colOf(m[0])
		out[i] = Match{Pos{n, from}, Pos{n, colOf(m[1])}}
	}
	return out
}

// Next は from 以降で最初の一致を返す。末尾まで無ければ先頭から探し、wrapped を true にする。
// skipEmpty なら、from にある幅の無い一致は飛ばす（同じ場所で止まり続けないため）。
func (s *Searcher) Next(lines []string, from Pos, skipEmpty bool) (m Match, wrapped, ok bool) {
	from = Clamp(lines, from)
	for i := from.Line; i < len(lines); i++ {
		for _, m := range s.Line(lines[i], i) {
			if !m.From.Before(from) && !(skipEmpty && m.Empty() && m.From == from) {
				return m, false, true
			}
		}
	}
	for i := 0; i <= from.Line && i < len(lines); i++ {
		if ms := s.Line(lines[i], i); len(ms) > 0 {
			return ms[0], true, true
		}
	}
	return Match{}, false, false
}

// Prev は to までに終わる最後の一致を返す。先頭まで無ければ末尾から探し、wrapped を true にする。
func (s *Searcher) Prev(lines []string, to Pos, skipEmpty bool) (m Match, wrapped, ok bool) {
	to = Clamp(lines, to)
	for i := min(to.Line, len(lines)-1); i >= 0; i-- {
		for _, m := range slices.Backward(s.Line(lines[i], i)) {
			if !to.Before(m.To) && !(skipEmpty && m.Empty() && m.From == to) {
				return m, false, true
			}
		}
	}
	for i := len(lines) - 1; i >= to.Line; i-- {
		if ms := s.Line(lines[i], i); len(ms) > 0 {
			return ms[len(ms)-1], true, true
		}
	}
	return Match{}, false, false
}

// Counts は一致の数。total[i] は i 行目より前にある数で、最後の要素が全体の数。
type Counts []int

// Count は一致を数える。stop が true を返したら、途中でやめて nil を返す。
func (s *Searcher) Count(lines []string, stop func() bool) Counts {
	out := make(Counts, len(lines)+1)
	for i, line := range lines {
		if i%64 == 0 && stop() {
			return nil
		}
		out[i+1] = out[i] + len(s.spans(line))
	}
	return out
}

// Total は全体の数。
func (c Counts) Total() int {
	if len(c) == 0 {
		return 0
	}
	return c[len(c)-1]
}

// Replaced は Searcher.Replace の結果。
type Replaced struct {
	Replacement       // 行 [Start, End) を Lines に置き換える編集。Caret は最後に置き換えた文字列の直後
	Origin      []int // Lines の各行が、もとは何行目だったか
	Count       int   // 置き換えた数（0 なら、ほかの値に意味は無い）
}

// Replace は、from から to までに全体が入っている一致を、すべて置き換える編集を作る。lines は変更しない。
// 置き換えた結果にもう一度一致しても、繰り返し置き換えることはしない。
func (s *Searcher) Replace(lines []string, from, to Pos, with string) (Replaced, error) {
	expand, err := s.template(with)
	if err != nil {
		return Replaced{}, err
	}
	from, to = Order(Clamp(lines, from), Clamp(lines, to))
	var r Replaced
	for i := from.Line; i <= to.Line && i < len(lines); i++ {
		line := lines[i]
		var b strings.Builder
		at, hit := 0, false
		spans := s.spans(line)
		var cols []Match
		if i == from.Line || i == to.Line { // 途中の行は、行全体が範囲に入る
			cols = s.Line(line, i)
		}
		for j, m := range spans {
			if cols != nil && (cols[j].From.Before(from) || to.Before(cols[j].To)) {
				continue
			}
			b.WriteString(line[at:m[0]])
			expand(&b, line, m)
			at, hit = m[1], true
			r.Count++
			head := b.String()
			n := strings.Count(head, "\n")
			r.Caret = Pos{len(r.Lines) + n, RuneLen(head[strings.LastIndexByte(head, '\n')+1:])}
		}
		if !hit {
			if r.Count > 0 {
				r.Lines, r.Origin = append(r.Lines, line), append(r.Origin, i)
			}
			continue
		}
		if len(r.Lines) == 0 {
			r.Start = i
		}
		b.WriteString(line[at:])
		for _, l := range strings.Split(b.String(), "\n") {
			r.Lines, r.Origin = append(r.Lines, l), append(r.Origin, i)
		}
		r.End = i + 1
	}
	if r.Count == 0 {
		return Replaced{}, nil
	}
	// 最後に置き換えた行より後ろは、変わっていないので含めない
	for r.Origin[len(r.Origin)-1] >= r.End {
		r.Lines, r.Origin = r.Lines[:len(r.Lines)-1], r.Origin[:len(r.Origin)-1]
	}
	r.Caret.Line += r.Start
	return r, nil
}

// template は、置き換える文字列を読み取る。正規表現のときだけ、次の書き方に対応する。
//
//	$1 \1 ${1} ${名前}  かっこで囲んだ部分    $0 $& \0  一致した全体
//	\t  タブ    \n  改行    $$  $ そのもの    \\  \ そのもの
func (s *Searcher) template(with string) (func(b *strings.Builder, line string, m []int), error) {
	if !s.query.Regexp {
		return func(b *strings.Builder, _ string, _ []int) { b.WriteString(with) }, nil
	}
	type part struct {
		text  string
		group int // -1 なら text
	}
	var parts []part
	text := func(t string) { parts = append(parts, part{t, -1}) }
	groups := s.re.NumSubexp()
	group := func(n int, ref string) error {
		if n < 0 || n > groups {
			return fmt.Errorf("置換後の %s にあたるかっこが、検索する正規表現にありません", ref)
		}
		parts = append(parts, part{"", n})
		return nil
	}
	for with != "" {
		i := strings.IndexAny(with, `$\`)
		if i < 0 || i == len(with)-1 {
			text(with)
			break
		}
		text(with[:i])
		mark, rest := with[i], with[i+1:]
		c := rest[0]
		var err error
		n := 1 // 読んだ長さ（$ や \ のあと）
		switch {
		case c == mark:
			text(string(mark))
		case unicode.IsDigit(rune(c)):
			if len(rest) > 1 && c != '0' && unicode.IsDigit(rune(rest[1])) {
				if two, _ := strconv.Atoi(rest[:2]); two <= groups {
					n = 2 // $12 は、かっこが 12 個あるときだけ 12 番目
				}
			}
			num, _ := strconv.Atoi(rest[:n])
			err = group(num, string(mark)+rest[:n])
		case mark == '$' && c == '&':
			err = group(0, "$&")
		case mark == '$' && c == '{' && strings.Contains(rest, "}"):
			n = strings.IndexByte(rest, '}') + 1
			name := rest[1 : n-1]
			num, e := strconv.Atoi(name)
			if e != nil {
				num = s.re.SubexpIndex(name)
			}
			err = group(num, "$"+rest[:n])
		case mark == '\\' && c == 't':
			text("\t")
		case mark == '\\' && c == 'n':
			text("\n")
		default:
			text(string(mark))
			n = 0
		}
		if err != nil {
			return nil, err
		}
		with = rest[n:]
	}
	return func(b *strings.Builder, line string, m []int) {
		for _, p := range parts {
			switch {
			case p.group < 0:
				b.WriteString(p.text)
			case m[2*p.group] >= 0:
				b.WriteString(line[m[2*p.group]:m[2*p.group+1]])
			}
		}
	}, nil
}
