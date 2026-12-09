package gofastpdf_test

import (
	"bytes"
	"fmt"
	"testing"

	gofastcore "github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-pdf/internal/xpstest"
)

// TestXPSMalformedXML: XML that breaks a rule of XML the scanner reads
// past is read as written and said with input.repaired at severity
// warning, in go-fast-core's words (xmlscan's Malformed.Message): on the
// page for a page's parts, as the scanner's cuts are, and on the document
// for the parts that belong to no page.
func TestXPSMalformedXML(t *testing.T) {
	text := xpstest.Glyphs(96, 120, 16, "The text of the page.", "")
	seq := func(comment string) []byte {
		return []byte(fmt.Sprintf(`<FixedDocumentSequence xmlns="%s">%s<DocumentReference Source="/Documents/1/FixedDoc.fdoc"/></FixedDocumentSequence>`, xpstest.XPS, comment))
	}
	read := func(body, comment string) *gofastcore.Document {
		pkg := xpstest.Document(xpstest.XPS, xpstest.Page(xpstest.XPS, 816, 1056, body))
		return xpsExtract(t, nil, pkg.Add("FixedDocSeq.fdseq", seq(comment)).Bytes())
	}
	broken := read(`<Canvas Opacity="1"Tag="x">`+text+`</Canvas>`, `<!-- a -- b -->`)
	well := read(`<Canvas Opacity="1" Tag="x">`+text+`</Canvas>`, `<!-- a b -->`)

	w, ok := warning(broken.Parts[0].Warnings, gofastcore.WarnInputRepaired)
	if want := `1 place breaks the rules of XML, read as written: 1 attribute with no white space before it`; !ok || w.Message != want || w.Severity != gofastcore.SeverityWarning {
		t.Errorf("page: %+v, want %q", broken.Parts[0].Warnings, want)
	}
	w, ok = warning(broken.Warnings, gofastcore.WarnInputRepaired)
	if want := `1 place breaks the rules of XML, read as written: 1 comment holding "--"`; !ok || w.Message != want || w.Severity != gofastcore.SeverityWarning {
		t.Errorf("document: %+v, want %q", broken.Warnings, want)
	}
	for _, ws := range [][]gofastcore.Warning{well.Warnings, well.Parts[0].Warnings} {
		if w, ok := warning(ws, gofastcore.WarnInputRepaired); ok {
			t.Errorf("well-formed: %+v", w)
		}
	}
	wantBlocks(t, &broken.Parts[0], "paragraph: The text of the page.")
	wantBlocks(t, &well.Parts[0], "paragraph: The text of the page.")

	// The relationships part go-fast-core's package reads itself is
	// counted on the document too.
	pkg := xpstest.Document(xpstest.XPS, xpstest.Page(xpstest.XPS, 816, 1056, text))
	pkg.Add("_rels/.rels", bytes.Replace(pkg.Get("_rels/.rels"), []byte(`</Relationships>`), []byte(`]]></Relationships>`), 1))
	rels := xpsExtract(t, nil, pkg.Bytes())
	w, ok = warning(rels.Warnings, gofastcore.WarnInputRepaired)
	if want := `1 place breaks the rules of XML, read as written: 1 "]]>" in text`; !ok || w.Message != want || w.Severity != gofastcore.SeverityWarning {
		t.Errorf("relationships: %+v, want %q", rels.Warnings, want)
	}
	wantBlocks(t, &rels.Parts[0], "paragraph: The text of the page.")
}
