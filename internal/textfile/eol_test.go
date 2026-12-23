package textfile

import (
	"testing"

	"github.com/ShibuyaKosuke/macmerge/internal/diff"
)

func loadText(t *testing.T, s string) *File {
	t.Helper()
	f, err := Load(writeTemp(t, []byte(s)))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestLineEnding(t *testing.T) {
	for s, want := range map[string]string{
		"a\nb\n":     "LF",
		"a\r\nb\r\n": "CRLF",
		"a\r\nb":     "CRLF",
		"a\r\nb\n":   "CRLF と LF が混在",
		"a":          "改行なし",
		"":           "改行なし",
		"a\rb\r":     "CR",
	} {
		if got := loadText(t, s).LineEnding(); got != want {
			t.Errorf("%q: %q, want %q", s, got, want)
		}
	}
}

func TestCompareEOL(t *testing.T) {
	cases := []struct {
		name, left, right string
		lines             int
		final, perLine    bool
	}{
		{"同じ", "a\nb\n", "a\nb\n", 0, false, false},
		{"全部違う", "a\r\nb\r\n", "a\nb\n", 2, false, false},
		{"混在と LF", "a\r\nb\nc\r\n", "a\nb\nc\n", 2, false, true},
		{"混在どうし", "a\r\nb\n", "a\nb\r\n", 2, false, true},
		{"最後の改行だけ", "a\nb", "a\nb\n", 0, true, false},
		{"両方", "a\r\nb", "a\nb\n", 1, true, false},
		{"どちらも最後の改行なし", "a\r\nb", "a\nb", 1, false, false},
		{"文字も違う", "a\r\nx\r\n", "a\ny\n", 2, false, false},
		{"片側にしかない行は数えない", "a\r\n", "a\r\nb\n", 0, false, false},
		{"空のファイル", "", "a", 0, false, false},
	}
	for _, c := range cases {
		l, r := loadText(t, c.left), loadText(t, c.right)
		d := CompareEOL(l, r, diff.Compute(l.Lines, r.Lines, diff.Options{}).Rows)
		if d.Lines != c.lines || d.Final != c.final || d.PerLine() != c.perLine || d.Any() != (c.lines > 0 || c.final) {
			t.Errorf("%s: %+v", c.name, d)
		}
	}
}

func TestChunkWithEOLOf(t *testing.T) {
	cases := []struct {
		name, from, to string
		pair           []int
		want           string
	}{
		{"全部", "a\r\nb\r\n", "a\nb\n", []int{0, 1}, "a\r\nb\r\n"},
		{"相手に無い行も、1 種類ならそろえる", "a\r\n", "a\nb\n", []int{0, -1}, "a\r\nb\r\n"},
		{"混在は行ごと、相手に無い行はそのまま", "a\r\nb\n", "a\nb\r\nc\r\n", []int{0, 1, -1}, "a\r\nb\nc\r\n"},
		{"相手の行に改行が無い", "a", "a\r\nb\r\n", []int{0, -1}, "a\r\nb\r\n"},
	}
	for _, c := range cases {
		from, f := loadText(t, c.from), loadText(t, c.to)
		f.Replace(0, len(f.Lines), f.ChunkWithEOLOf(from, c.pair))
		if got := f.Serialize(); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
