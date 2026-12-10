package gofastpdf_test

import (
	"encoding/json"
	"strings"
	"testing"

	gofastcore "github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-pdf/internal/pdftest"
)

// pageLabelDoc has six pages: two in lower-case Roman numerals, two in
// digits from 3 (each its own number), and two in digits from 7 with a
// prefix; the third page holds a ruled table and the sixth has a file
// attached to it. catalog is the catalog's /PageLabels, or none.
func pageLabelDoc(catalog string) synthDoc {
	xs, ys := []int{72, 200, 300, 400}, []int{700, 680, 660, 640}
	rows := []row{
		{true, []string{"Station", "Depth", "Count"}},
		{false, []string{"North Bay", "12.5", "140"}},
		{false, []string{"South Cove", "8.0", "97"}},
	}
	pages := pagesOf(6, visibleLines)
	pages[2] = synthPage{Content: ruledGrid(xs, ys) + ruledCells(xs, ys, rows), Fonts: boldFont}
	pages[5].Extra = "/Annots [<< /Type /Annot /Subtype /FileAttachment /Rect [10 10 30 30] /FS 2 0 R >>]"
	return synthDoc{
		Font: fontCourier,
		Objects: []string{
			pdftest.Stream("/Type /EmbeddedFile /Subtype /text#2Fplain /Params << /Size 11 >>", "hello world"),
			"<< /Type /Filespec /F (notes.txt) /UF (notes.txt) /EF << /F 1 0 R >> >>",
		},
		Catalog: catalog,
		Pages:   pages,
	}
}

// TestPageLabelOnEveryPlace: every place on a page the file labels has
// the page's label (Loc.PageLabel), as pageLabels writes it: every
// block, every row of a table and a file attached to the page; a label
// that is the page's number too. The part's name is as before: the
// label where it is not the number. A file with no page labels gives
// none.
func TestPageLabelOnEveryPlace(t *testing.T) {
	data := pageLabelDoc("/PageLabels << /Nums [0 << /S /r >> 2 << /S /D /St 3 >> 4 << /S /D /P (A-) /St 7 >>] >>").bytes()
	labels := []string{"i", "ii", "3", "4", "A-7", "A-8"}
	names := []string{"i", "ii", "", "", "A-7", "A-8"}
	for _, workers := range []int{1, 4} {
		doc := mustExtract(t, data, &gofastcore.Options{Workers: workers})
		if len(doc.Parts) != len(labels) {
			t.Fatalf("%d parts", len(doc.Parts))
		}
		rows := 0
		for i, p := range doc.Parts {
			if p.Name != names[i] {
				t.Errorf("page %d is named %q, want %q", p.Number, p.Name, names[i])
			}
			if len(p.Blocks) == 0 {
				t.Errorf("page %d has no blocks", p.Number)
			}
			for j, b := range p.Blocks {
				if b.Loc.PageLabel != labels[i] {
					t.Errorf("page %d, block %d (%s %.20q): page label %q, want %q", p.Number, j, b.Kind, b.Text, b.Loc.PageLabel, labels[i])
				}
				if b.Table == nil {
					continue
				}
				for r, l := range b.Table.RowLocs {
					rows++
					if l.PageLabel != labels[i] {
						t.Errorf("page %d, block %d, row %d: page label %q, want %q", p.Number, j, r, l.PageLabel, labels[i])
					}
				}
			}
		}
		if rows != 3 {
			t.Errorf("%d rows placed, want the table's 3", rows)
		}
		if len(doc.Children) != 1 || doc.Children[0].Source.Origin == nil {
			t.Fatalf("%d children", len(doc.Children))
		}
		if o := doc.Children[0].Source.Origin; o.Part != 6 || o.Loc.PageLabel != "A-8" {
			t.Errorf("the attached file stands on part %d, page label %q", o.Part, o.Loc.PageLabel)
		}
		if err := doc.Validate(); err != nil {
			t.Error(err)
		}
		enc, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(enc), `"page_label":"ii"`) {
			t.Errorf("the JSON has no page_label ii")
		}
		var text strings.Builder
		if err := doc.WriteText(&text, &gofastcore.RenderOptions{LocMarkers: true}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text.String(), "page_label=A-7") {
			t.Errorf("the text's places have no page_label=A-7:\n%s", text.String())
		}
	}

	// No page labels: no place has one.
	doc := mustExtract(t, pageLabelDoc("").bytes(), nil)
	for _, p := range doc.Parts {
		for j, b := range p.Blocks {
			if b.Loc.PageLabel != "" {
				t.Errorf("page %d, block %d: page label %q", p.Number, j, b.Loc.PageLabel)
			}
			if b.Table != nil {
				for r, l := range b.Table.RowLocs {
					if l.PageLabel != "" {
						t.Errorf("page %d, row %d: page label %q", p.Number, r, l.PageLabel)
					}
				}
			}
		}
	}
	if o := doc.Children[0].Source.Origin; o == nil || o.Loc.PageLabel != "" {
		t.Errorf("the attached file's place %+v", o)
	}
	if enc, _ := json.Marshal(doc); strings.Contains(string(enc), "page_label") {
		t.Errorf("the JSON of a file with no page labels has page_label")
	}
}

// TestPageLabelTooLong: a label longer than 256 bytes stays the part's
// name but is not written with every block of its page, and the page
// says so (limit.exceeded); one of 256 bytes is given.
func TestPageLabelTooLong(t *testing.T) {
	for _, n := range []int{255, 256} {
		prefix := strings.Repeat("p", n)
		doc := mustExtract(t, synthDoc{
			Catalog: "/PageLabels << /Nums [0 << /P (" + prefix + ") /S /D >>] >>",
			Pages:   pagesOf(2, visibleLines),
		}.bytes(), nil)
		for _, p := range doc.Parts {
			label := prefix + string(rune('0'+p.Number)) // pages 1 and 2

			long := len(label) > 256
			if p.Name != label {
				t.Errorf("%d: page %d is named %.20q (%d bytes)", n, p.Number, p.Name, len(p.Name))
			}
			for j, b := range p.Blocks {
				if want := map[bool]string{false: label, true: ""}[long]; b.Loc.PageLabel != want {
					t.Errorf("%d: page %d, block %d: page label of %d bytes, want %d", n, p.Number, j, len(b.Loc.PageLabel), len(want))
				}
			}
			w, ok := warning(p.Warnings, gofastcore.WarnLimitExceeded)
			if ok != long {
				t.Errorf("%d: page %d: warnings %+v", n, p.Number, p.Warnings)
			}
			if long && (w.Severity != gofastcore.SeverityError || w.Message != "the page's label is longer than 256 bytes and is not given as the page label of the blocks on the page (257 bytes)") {
				t.Errorf("%d: page %d: %+v", n, p.Number, w)
			}
		}
	}
}
