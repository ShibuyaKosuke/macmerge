package edit

import (
	"fmt"
	"strings"
	"testing"
)

func find(t *testing.T, q Query) *Searcher {
	t.Helper()
	s, err := NewSearcher(q)
	if err != nil {
		t.Fatalf("%+v: %v", q, err)
	}
	return s
}

func never() bool { return false }

func TestSearchLine(t *testing.T) {
	cases := []struct {
		q    Query
		line string
		want string // 見つかった範囲を [ ] で囲んだもの
	}{
		{Query{Text: "ab"}, "abAB aB", "[ab][AB] [aB]"},
		{Query{Text: "ab", CaseSensitive: true}, "abAB aB", "[ab]AB aB"},
		{Query{Text: "aa"}, "aaaaa", "[aa][aa]a"},
		{Query{Text: "日本"}, "日本語と日本", "[日本]語と[日本]"},
		{Query{Text: "ａ"}, "Ａｂａ", "[Ａ]ｂ[ａ]"},
		{Query{Text: "é"}, "É é e", "[É] [é] e"},
		{Query{Text: "a.c"}, "abc a.c", "abc [a.c]"},
		{Query{Text: "é.*"}, "É.* éa", "[É.*] éa"},
		{Query{Text: "cat", Word: true}, "cat concat cat_1 Cat.", "[cat] concat cat_1 [Cat]."},
		{Query{Text: "aa", Word: true}, "aaaa aa", "aaaa [aa]"},
		{Query{Text: "東京", Word: true}, "東京都 東京に", "東京都 [東京]に"},
		{Query{Text: "()", Word: true}, "f()x", "f[()]x"},
		{Query{Text: "か"}, "か\u3099か", "か\u3099[か]"},
		{Query{Text: "\t"}, "\ta", "[\t]a"},
		{Query{Text: `a(b*)`, Regexp: true}, "aAbb", "[a][Abb]"},
		{Query{Text: `^`, Regexp: true}, "ab", "[]ab"},
		{Query{Text: `$`, Regexp: true}, "ab", "ab[]"},
		{Query{Text: `^`, Regexp: true}, "", "[]"},
		{Query{Text: `\bb`, Regexp: true}, "ab b", "ab [b]"},
		{Query{Text: `\d+`, Regexp: true, Word: true}, "a1 22", "a1 [22]"},
		{Query{Text: `あ.`, Regexp: true}, "いあう", "い[あう]"},
	}
	for _, c := range cases {
		s := find(t, c.q)
		r, at := []rune(c.line), 0
		got := ""
		ms := s.Line(c.line, 7)
		for _, m := range ms {
			if m.From.Line != 7 || m.To.Line != 7 {
				t.Errorf("行番号 = %v", m)
			}
			got += string(r[at:m.From.Col]) + "[" + string(r[m.From.Col:m.To.Col]) + "]"
			at = m.To.Col
		}
		if got += string(r[at:]); got != c.want {
			t.Errorf("%+v: %q, want %q", c.q, got, c.want)
		}
		if n := s.Count([]string{c.line}, never).Total(); n != len(ms) {
			t.Errorf("%+v: 数 = %d, want %d", c.q, n, len(ms))
		}
	}
}

func TestSearcherErrors(t *testing.T) {
	for text, want := range map[string]string{
		"": "ありません", "(": "数が合って", "a)": "数が合って", "[a": "閉じられて", "*a": "繰り返す文字",
		`a\`: `\ で終わって`, "(?=a)": "対応していません", `\1`: "対応していません", "a{9999}": "読み取れません",
	} {
		if _, err := NewSearcher(Query{Text: text, Regexp: true}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
}

func TestNextPrev(t *testing.T) {
	lines := []string{"a b a", "", "xa", "b"}
	s := find(t, Query{Text: "a"})
	cases := []struct {
		from       Pos
		next, prev Pos // 一致の始まり
		nw, pw     bool
	}{
		{Pos{0, 0}, Pos{0, 0}, Pos{2, 1}, false, true},
		{Pos{0, 1}, Pos{0, 4}, Pos{0, 0}, false, false},
		{Pos{1, 0}, Pos{2, 1}, Pos{0, 4}, false, false},
		{Pos{3, 1}, Pos{0, 0}, Pos{2, 1}, true, false},
		{Pos{9, 9}, Pos{0, 0}, Pos{2, 1}, true, false},
	}
	for _, c := range cases {
		if m, w, ok := s.Next(lines, c.from, true); !ok || m.From != c.next || w != c.nw {
			t.Errorf("Next(%v) = %v %v %v", c.from, m, w, ok)
		}
		if m, w, ok := s.Prev(lines, c.from, true); !ok || m.From != c.prev || w != c.pw {
			t.Errorf("Prev(%v) = %v %v %v", c.from, m, w, ok)
		}
	}
	if _, _, ok := s.Next(nil, Pos{}, false); ok {
		t.Error("空のファイルで見つかった")
	}
	if _, _, ok := s.Prev(nil, Pos{}, false); ok {
		t.Error("空のファイルで見つかった")
	}
	none := find(t, Query{Text: "zzz"})
	if _, _, ok := none.Next(lines, Pos{}, false); ok {
		t.Error("無いのに見つかった")
	}
}

// 幅の無い一致でも、同じ場所で止まり続けずに 1 周できること
func TestNextEmptyMatch(t *testing.T) {
	lines := []string{"a", "", "b"}
	s := find(t, Query{Text: "$", Regexp: true})
	p, got := Pos{}, ""
	for range 4 {
		m, _, _ := s.Next(lines, p, true)
		got += fmt.Sprint(m.From.Line)
		p = m.To
	}
	if got != "0120" {
		t.Errorf("Next = %s", got)
	}
	p, got = Pos{2, 1}, ""
	for range 4 {
		m, _, _ := s.Prev(lines, p, true)
		got += fmt.Sprint(m.From.Line)
		p = m.From
	}
	if got != "1021" {
		t.Errorf("Prev = %s", got)
	}
}

func TestCount(t *testing.T) {
	s := find(t, Query{Text: "a"})
	lines := []string{"aa", "b", "xa"}
	if c := s.Count(lines, never); fmt.Sprint(c) != "[0 2 2 3]" || c.Total() != 3 {
		t.Errorf("Count = %v", c)
	}
	if s.Count(lines, func() bool { return true }) != nil || Counts(nil).Total() != 0 {
		t.Error("途中でやめられない")
	}
}

func TestReplaceMatches(t *testing.T) {
	re := func(s string) Query { return Query{Text: s, Regexp: true} }
	all := Pos{99, 0}
	cases := []struct {
		name     string
		q        Query
		in       string
		from, to Pos
		with     string
		want     string
		n        int
		caret    Pos
	}{
		{"すべて", Query{Text: "a"}, "a-A|b|xa|c", Pos{}, all, "aa", "aa-aa|b|xaa|c", 3, Pos{2, 3}},
		{"消す", Query{Text: "a"}, "a|b", Pos{}, all, "", "|b", 1, Pos{0, 0}},
		{"記号はそのまま", Query{Text: "a"}, "a", Pos{}, all, `$1\n$&`, `$1\n$&`, 1, Pos{0, 6}},
		{"無い", Query{Text: "z"}, "a", Pos{}, all, "x", "a", 0, Pos{}},
		{"範囲だけ", Query{Text: "a"}, "aaa|aaa|aaa", Pos{0, 1}, Pos{2, 1}, "x", "axx|xxx|xaa", 6, Pos{2, 1}},
		{"範囲からはみ出す一致は残す", Query{Text: "aa"}, "aaaa", Pos{0, 1}, Pos{0, 4}, "x", "aax", 1, Pos{0, 3}},
		{"入れ替え", re(`(\w+)=(\w+)`), "ab=cd, e=f", Pos{}, all, `$2=\1`, "cd=ab, f=e", 2, Pos{0, 10}},
		{"名前と全体", re(`(?P<k>\w+)`), "ab", Pos{}, all, `<$&${k}$0>`, "<ababab>", 1, Pos{0, 8}},
		{"行頭", re(`^`), "a||b", Pos{}, all, "> ", "> a|> |> b", 3, Pos{2, 2}},
		{"改行を入れる", re(`, `), "x|a, b, c|y", Pos{}, all, `,\n`, "x|a,|b,|c|y", 2, Pos{3, 0}},
		{"特別な文字", re(`a`), "a", Pos{}, all, `$$1\\1\t$x\d$`, "$1\\1\t$x\\d$", 1, Pos{0, 10}},
		{"一致しないかっこ", re(`(a)|(b)`), "ab", Pos{}, all, `[$1$2]`, "[a][b]", 2, Pos{0, 6}},
		{"2けた", re(`(a)`), "a", Pos{}, all, `$10`, "a0", 1, Pos{0, 2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := strings.Split(c.in, "|")
			r, err := find(t, c.q).Replace(in, c.from, c.to, c.with)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(apply(in, r.Replacement), "|"); got != c.want || r.Count != c.n || r.Caret != c.caret {
				t.Errorf("got %q %d %v, want %q %d %v", got, r.Count, r.Caret, c.want, c.n, c.caret)
			}
			if strings.Join(in, "|") != c.in {
				t.Error("元の行が変わった")
			}
			if len(r.Origin) != len(r.Lines) {
				t.Errorf("Origin = %v, Lines = %v", r.Origin, r.Lines)
			}
		})
	}
}

// 置き換えは、最初と最後に変わる行の間だけを差し替え、もとの行番号が分かること
func TestReplaceIsNarrow(t *testing.T) {
	in := []string{"x", "a,b", "y", "a", "z", "z"}
	r, _ := find(t, Query{Text: "a", Regexp: true}).Replace(in, Pos{}, End(in), `1\n2`)
	if r.Start != 1 || r.End != 4 || fmt.Sprint(r.Origin) != "[1 1 2 3 3]" {
		t.Errorf("[%d, %d) %v", r.Start, r.End, r.Origin)
	}
}

func TestReplaceUnknownGroup(t *testing.T) {
	s := find(t, Query{Text: "(a)", Regexp: true})
	for _, with := range []string{"$2", `\3`, "${x}", "${9}"} {
		if _, err := s.Replace([]string{"a"}, Pos{}, Pos{0, 1}, with); err == nil || !strings.Contains(err.Error(), "かっこ") {
			t.Errorf("%q: %v", with, err)
		}
	}
}

func BenchmarkCount(b *testing.B) {
	lines := make([]string, 200_000)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d: The quick brown fox jumps over 日本語の文章", i)
	}
	for _, q := range []Query{{Text: "Fox"}, {Text: "日本"}, {Text: "é"}, {Text: `fox \w+`, Regexp: true}} {
		s, _ := NewSearcher(q)
		b.Run(q.Text, func(b *testing.B) {
			for range b.N {
				s.Count(lines, never)
			}
		})
	}
}
