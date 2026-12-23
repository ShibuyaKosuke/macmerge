package edit

import (
	"slices"
	"strings"
	"testing"
)

// apply は編集を行の配列に反映する（呼び出し側がすることと同じ）。
func apply(lines []string, r Replacement) []string {
	return slices.Replace(slices.Clone(lines), r.Start, r.End, r.Lines...)
}

func TestReplace(t *testing.T) {
	cases := []struct {
		name     string
		in       string // 行の区切りは |
		from, to Pos
		text     string
		want     string
		caret    Pos
	}{
		{"1文字入れる", "abc", Pos{0, 1}, Pos{0, 1}, "あ", "aあbc", Pos{0, 2}},
		{"選択を置き換える", "abc", Pos{0, 2}, Pos{0, 1}, "XY", "aXYc", Pos{0, 3}},
		{"改行で分ける", "abc|z", Pos{0, 1}, Pos{0, 1}, "\n", "a|bc|z", Pos{1, 0}},
		{"行をつなぐ", "ab|cd|e", Pos{0, 2}, Pos{1, 0}, "", "abcd|e", Pos{0, 2}},
		{"複数行を貼る", "ab|cd", Pos{0, 1}, Pos{1, 1}, "1\r\n2\r3", "a1|2|3d", Pos{2, 1}},
		{"行末の改行つきで貼る", "ab", Pos{0, 0}, Pos{0, 0}, "x\n", "x|ab", Pos{1, 0}},
		{"範囲外は収める", "ab", Pos{5, 9}, Pos{5, 9}, "c", "abc", Pos{0, 3}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := strings.Split(c.in, "|")
			r := Replace(in, c.from, c.to, c.text)
			if got := strings.Join(apply(in, r), "|"); got != c.want || r.Caret != c.caret {
				t.Errorf("got %q %v, want %q %v", got, r.Caret, c.want, c.caret)
			}
			if strings.Join(in, "|") != c.in {
				t.Error("元の行が変わった")
			}
		})
	}
}

func TestReplaceEmptyText(t *testing.T) {
	r := Replace(nil, Pos{}, Pos{}, "x\ny")
	if got := apply(nil, r); !slices.Equal(got, []string{"x", "y"}) || r.Caret != (Pos{1, 1}) {
		t.Errorf("空のファイルに入力: %q %v", got, r.Caret)
	}
	if got := apply(nil, Replace(nil, Pos{}, Pos{}, "")); strings.Join(got, "|") != "" {
		t.Errorf("空のまま: %q", got)
	}
	in := []string{"a", "b"}
	if got := apply(in, Replace(in, Pos{}, End(in), "")); len(got) != 0 {
		t.Errorf("すべて消す: %q, want 空のファイル", got)
	}
	in = []string{"", ""}
	if got := apply(in, Replace(in, Pos{}, Pos{1, 0}, "")); !slices.Equal(got, []string{""}) {
		t.Errorf("空行を1つ消す: %q", got)
	}
}

func TestText(t *testing.T) {
	in := []string{"あいう", "x", "かきく"}
	if got := Text(in, Pos{2, 1}, Pos{0, 1}); got != "いう\nx\nか" {
		t.Errorf("got %q", got)
	}
	if got := Text(in, Pos{0, 1}, Pos{0, 2}); got != "い" {
		t.Errorf("got %q", got)
	}
}

// 結合文字や絵文字の途中にカーソルが入らないこと
func TestClusters(t *testing.T) {
	for _, s := range []string{"か\u3099", "👍🏽", "👨‍👩‍👧", "🇯🇵", "❤️", "漢", "e\u0301"} {
		line := "a" + s + "🇯🇵b"
		n := RuneLen(s)
		lines := []string{line}
		if got := Right(lines, Pos{0, 1}); got.Col != 1+n {
			t.Errorf("%q: Right = %d, want %d", s, got.Col, 1+n)
		}
		if got := Left(lines, Pos{0, 1 + n}); got.Col != 1 {
			t.Errorf("%q: Left = %d, want 1", s, got.Col)
		}
	}
}

func TestMoveAcrossLines(t *testing.T) {
	in := []string{"ab", "c"}
	if got := Right(in, Pos{0, 2}); got != (Pos{1, 0}) {
		t.Error(got)
	}
	if got := Left(in, Pos{1, 0}); got != (Pos{0, 2}) {
		t.Error(got)
	}
	if got := Left(in, Pos{}); got != (Pos{}) {
		t.Error(got)
	}
	if got := Right(in, Pos{1, 1}); got != (Pos{1, 1}) {
		t.Error(got)
	}
	if got := Right(nil, Pos{}); got != (Pos{}) {
		t.Error(got)
	}
}

func TestWordAt(t *testing.T) {
	const s = "foo_1 = 比較画面のデーター(x)"
	for col, want := range map[int]string{0: "foo_1", 4: "foo_1", 5: " ", 9: "比較画面", 12: "の", 14: "データー", 99: ")"} {
		a, b := WordAt(s, col)
		if got := string([]rune(s)[a:b]); got != want {
			t.Errorf("%d: %q, want %q", col, got, want)
		}
	}
	if a, b := WordAt("", 0); a != 0 || b != 0 {
		t.Error("空行")
	}
}
