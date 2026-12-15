package diff

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

func TestIdentical(t *testing.T) {
	r := Compute([]string{"a", "b"}, []string{"a", "b"}, Options{})
	if len(r.Blocks) != 0 || len(r.Rows) != 2 {
		t.Fatalf("got %+v", r)
	}
}

func TestChangedLine(t *testing.T) {
	r := Compute([]string{"a", "b", "c"}, []string{"a", "X", "c"}, Options{})
	if len(r.Blocks) != 1 || r.Blocks[0].Left != (Range{1, 2}) || r.Blocks[0].Right != (Range{1, 2}) {
		t.Fatalf("got %+v", r.Blocks)
	}
	if r.Rows[1].Kind != Changed {
		t.Fatalf("kind = %v", r.Rows[1].Kind)
	}
}

func TestInsertDelete(t *testing.T) {
	r := Compute([]string{"a", "b", "c"}, []string{"a", "c", "d"}, Options{})
	if len(r.Blocks) != 2 {
		t.Fatalf("blocks = %+v", r.Blocks)
	}
	if r.Rows[r.Blocks[0].Rows.Start].Kind != LeftOnly || r.Rows[r.Blocks[1].Rows.Start].Kind != RightOnly {
		t.Fatalf("rows = %+v", r.Rows)
	}
}

func TestEmptySides(t *testing.T) {
	if r := Compute(nil, []string{"a", "b"}, Options{}); len(r.Blocks) != 1 || len(r.Rows) != 2 {
		t.Fatalf("got %+v", r)
	}
	if r := Compute([]string{"a"}, nil, Options{}); r.Rows[0].Kind != LeftOnly {
		t.Fatalf("got %+v", r)
	}
	if r := Compute(nil, nil, Options{}); len(r.Rows) != 0 {
		t.Fatalf("got %+v", r)
	}
}

func TestIgnoreOptions(t *testing.T) {
	r := Compute([]string{"Hello  World"}, []string{"hello world"}, Options{IgnoreWhitespace: true, IgnoreCase: true})
	if len(r.Blocks) != 0 {
		t.Fatalf("got %+v", r.Blocks)
	}
}

func TestInline(t *testing.T) {
	l, r := Inline("let x = 1", "let x = 42")
	if l != (Range{8, 9}) || r != (Range{8, 10}) {
		t.Fatalf("got %v %v", l, r)
	}
	l, r = Inline("あいう", "あえう")
	if l != (Range{1, 2}) || r != (Range{1, 2}) {
		t.Fatalf("got %v %v", l, r)
	}
}

// ランダムな入力で「左にブロックを適用すると右になる」ことと、差分が最小に近いことを確認
func TestRandomRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	gen := func(n int) []string {
		s := make([]string, n)
		for i := range s {
			s[i] = fmt.Sprint(rng.Intn(5))
		}
		return s
	}
	for iter := 0; iter < 2000; iter++ {
		a, b := gen(rng.Intn(30)), gen(rng.Intn(30))
		r := Compute(a, b, Options{})
		var out []string
		for _, row := range r.Rows {
			if row.Right >= 0 {
				out = append(out, b[row.Right])
			}
			if row.Kind == Equal && a[row.Left] != b[row.Right] {
				t.Fatalf("equal row mismatch: %v %v", a, b)
			}
		}
		if strings.Join(out, ",") != strings.Join(b, ",") {
			t.Fatalf("right side not reconstructed: %v %v", a, b)
		}
		var lout []string
		for _, row := range r.Rows {
			if row.Left >= 0 {
				lout = append(lout, a[row.Left])
			}
		}
		if strings.Join(lout, ",") != strings.Join(a, ",") {
			t.Fatalf("left side not reconstructed: %v %v", a, b)
		}
		// 同一行数は LCS 長と一致するはず（最小差分）
		eq := 0
		for _, row := range r.Rows {
			if row.Kind == Equal {
				eq++
			}
		}
		if eq != lcs(a, b) {
			t.Fatalf("not minimal: eq=%d lcs=%d a=%v b=%v", eq, lcs(a, b), a, b)
		}
	}
}

func lcs(a, b []string) int {
	dp := make([][]int, len(a)+1)
	for i := range dp {
		dp[i] = make([]int, len(b)+1)
	}
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			if a[i-1] == b[j-1] {
				dp[i][j] = dp[i-1][j-1] + 1
			} else {
				dp[i][j] = max(dp[i-1][j], dp[i][j-1])
			}
		}
	}
	return dp[len(a)][len(b)]
}

func BenchmarkLargeFile(b *testing.B) {
	rng := rand.New(rand.NewSource(2))
	a := make([]string, 20000)
	for i := range a {
		a[i] = fmt.Sprintf("line %d %d", i, rng.Intn(1000))
	}
	c := append([]string(nil), a...)
	for i := 0; i < 300; i++ {
		c[rng.Intn(len(c))] = "changed"
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Compute(a, c, Options{})
	}
}
