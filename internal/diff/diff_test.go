package diff

import (
	"fmt"
	"math/rand"
	"slices"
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

// 編集のたびに Update を重ねても、行の対応が正しいままであること
func TestRandomUpdate(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	gen := func(n int) []string {
		s := make([]string, n)
		for i := range s {
			s[i] = []string{"a", "b", "A", " a", "c"}[rng.Intn(5)]
		}
		return s
	}
	for iter := 0; iter < 500; iter++ {
		o := Options{IgnoreCase: iter%2 == 0, IgnoreWhitespace: iter%3 == 0}
		sides := [2][]string{gen(rng.Intn(20)), gen(rng.Intn(20))}
		r := Compute(sides[0], sides[1], o)
		for step := 0; step < 30; step++ {
			k := rng.Intn(2)
			s := sides[k]
			start := rng.Intn(len(s) + 1)
			end := start + rng.Intn(min(3, len(s)-start)+1)
			ins := gen(rng.Intn(3))
			sides[k] = slices.Concat(s[:start], ins, s[end:])
			r = r.Update(sides[0], sides[1], k == 0, Range{start, end}, len(ins), o)
			checkResult(t, r, sides[0], sides[1], o)
		}
	}
}

// checkResult は、すべての行がちょうど 1 回ずつ順に並び、ブロックが差異の行と一致していることを確かめる。
func checkResult(t *testing.T, r Result, a, b []string, o Options) {
	t.Helper()
	i, j, blk := 0, 0, -1
	for n, row := range r.Rows {
		if row.Left >= 0 {
			if row.Left != i {
				t.Fatalf("行 %d: 左 = %d, want %d", n, row.Left, i)
			}
			i++
		}
		if row.Right >= 0 {
			if row.Right != j {
				t.Fatalf("行 %d: 右 = %d, want %d", n, row.Right, j)
			}
			j++
		}
		if row.Kind == Equal {
			if row.Block != -1 || normalize(a[row.Left], o) != normalize(b[row.Right], o) {
				t.Fatalf("行 %d: 同一の行がおかしい: %+v", n, row)
			}
			continue
		}
		if n == 0 || r.Rows[n-1].Kind == Equal {
			blk++
		}
		if row.Block != blk || n < r.Blocks[blk].Rows.Start || n >= r.Blocks[blk].Rows.End {
			t.Fatalf("行 %d: ブロックがおかしい: %+v", n, row)
		}
	}
	if i != len(a) || j != len(b) || blk != len(r.Blocks)-1 {
		t.Fatalf("足りない: 左 %d/%d 右 %d/%d ブロック %d/%d", i, len(a), j, len(b), blk+1, len(r.Blocks))
	}
	for _, k := range r.Blocks {
		if k.Rows.Len() != max(k.Left.Len(), k.Right.Len()) {
			t.Fatalf("ブロックの行数がおかしい: %+v", k)
		}
		if k.Left.Len() > 0 && r.Rows[k.Rows.Start].Left != k.Left.Start || k.Right.Len() > 0 && r.Rows[k.Rows.Start].Right != k.Right.Start {
			t.Fatalf("ブロックの範囲がおかしい: %+v", k)
		}
	}
}
