package gofastpdf

import (
	"testing"

	gofastcore "github.com/go-fast-docs/go-fast-core"

	"github.com/go-fast-docs/go-fast-pdf/internal/layout"
)

// A table of a tagged PDF that has no grid to give is a paragraph of the
// text of its cells, and a cell that links somewhere is a span over its
// text there. The grids that reach fill are bounded before the page is
// laid out, so no file makes one; the table is made here.
func TestTableWithoutGridKeepsCellLinks(t *testing.T) {
	pt := &pageTables{
		cells:     []int64{1, 2, 3},
		cellTable: []int32{0, 0, 0},
		grids: []*tableGrid{{
			cells: map[int64]gridCell{1: {0, 0, 1, 1}, 2: {0, 1, 1, 1}, 3: {1, 0, 1, 1}},
			// Two rows of this many columns are more than a table may be.
			rows: 2, cols: maxTableCells,
		}},
	}
	for _, c := range []struct {
		name  string
		hrefs []string
		want  []gofastcore.Span
	}{
		{"links", []string{"", "https://example.com/beta", "#page=2"},
			[]gofastcore.Span{{Start: 6, End: 16, Href: "https://example.com/beta"}, {Start: 17, End: 22, Href: "#page=2"}}},
		{"no links", nil, nil},
	} {
		lay := &layout.Result{Tables: []int32{0}, CellText: []string{"alpha", "beta gamma", "delta"},
			CellBox: make([]gofastcore.Rect, 3), CellHref: c.hrefs}
		blocks := []gofastcore.Block{{Kind: gofastcore.KindTable}}
		pt.fill(blocks, lay)
		b := blocks[0]
		if b.Kind != gofastcore.KindParagraph || b.Table != nil || b.Text != "alpha\nbeta gamma\ndelta" {
			t.Fatalf("%s: %s %q %v", c.name, b.Kind, b.Text, b.Table)
		}
		if len(b.Spans) != len(c.want) {
			t.Fatalf("%s: spans %+v, want %+v", c.name, b.Spans, c.want)
		}
		for i := range c.want {
			if b.Spans[i] != c.want[i] {
				t.Errorf("%s: span %d %+v, want %+v", c.name, i, b.Spans[i], c.want[i])
			}
		}
	}
}
