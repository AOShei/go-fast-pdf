package gofastpdf

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// TestSubstringsAsWithin: the index tells what within tells, for values
// and lists of them made of a small alphabet, so that they occur in each
// other often, as texts are said one after another.
func TestSubstringsAsWithin(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	word := func() string {
		b := make([]byte, 1+rng.IntN(5))
		for i := range b {
			b[i] = "abc, ;"[rng.IntN(6)]
		}
		return strings.TrimSpace(string(b))
	}
	for round := range 300 {
		values := make([]string, 1+rng.IntN(40))
		for i := range values {
			values[i] = word()
		}
		said := []string{word(), word()}
		idx := newSubstrings(0)
		for _, v := range values {
			idx.add(v)
			for item := range strings.FieldsFuncSeq(v, listSep) {
				idx.add(strings.TrimSpace(item))
			}
		}
		for _, k := range said {
			idx.show(k)
		}
		for i, v := range values {
			if v == "" {
				continue
			}
			if got, want := idx.within(v), within(v, said); got != want {
				t.Fatalf("round %d: %q in %q: index %v, within %v", round, v, said, got, want)
			}
			if i%3 == 0 { // a value said, as a kept value is
				joined := v + "; " + word()
				said = append(said, joined)
				idx.show(joined)
			}
		}
	}
}

// FuzzSubstrings: whatever the patterns and texts, the index ends and
// tells what a search of each text tells.
func FuzzSubstrings(f *testing.F) {
	f.Add("abc\x00bc\x00c", "xabcx\x00bb")
	f.Fuzz(func(t *testing.T, patterns, texts string) {
		idx := newSubstrings(len(patterns))
		ps := strings.Split(patterns, "\x00")
		for _, p := range ps {
			idx.add(p)
		}
		ts := strings.Split(texts, "\x00")
		for _, x := range ts {
			idx.show(x)
		}
		for _, p := range ps {
			want := false
			for _, x := range ts {
				want = want || p != "" && strings.Contains(x, p)
			}
			if got := idx.in(p); got != want {
				t.Fatalf("%q in %q: %v, want %v", p, ts, got, want)
			}
		}
	})
}
