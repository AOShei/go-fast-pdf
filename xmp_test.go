package gofastpdf_test

import (
	"strings"
	"testing"
	"time"

	gofastcore "github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-pdf/internal/pdftest"
)

// xmpDoc is a document of one page with a metadata packet whose
// rdf:Description holds body, and with info as its document
// information.
func xmpDoc(body, info string) synthDoc {
	return synthDoc{
		Objects: []string{pdftest.Stream("/Type /Metadata /Subtype /XML", xmpPacket(body))},
		Catalog: "/Metadata 1 0 R",
		Info:    info,
		Pages:   []synthPage{{Content: pdftest.TextPage("A page.")}},
	}
}

// xmpPacket is the metadata packet of xmpDoc.
func xmpPacket(body string) string {
	return `<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
    xmlns:d="http://purl.org/dc/elements/1.1/"
    xmlns:dc="http://example.com/not-dublin-core/"
    xmlns:pdf="http://ns.adobe.com/pdf/1.3/"
    xmlns:xmp="http://ns.adobe.com/xap/1.0/">` + body + `
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>
<?xpacket end="w"?>`
}

// The lists of the packet are the authors and the keywords; what the
// document information leaves out is taken from the packet.
func TestXMPMetadata(t *testing.T) {
	body := `
   <d:creator><rdf:Seq><rdf:li>First Author</rdf:li><rdf:li> Second Author </rdf:li><rdf:li> </rdf:li></rdf:Seq></d:creator>
   <d:subject><rdf:Bag><rdf:li>fish</rdf:li><rdf:li>chips, vinegar</rdf:li></rdf:Bag></d:subject>
   <pdf:Keywords>fish, chips, vinegar</pdf:Keywords>
   <d:description><rdf:Alt><rdf:li xml:lang="x-default">Fish &amp; <![CDATA[chips]]></rdf:li></rdf:Alt></d:description>
   <d:language><rdf:Bag><rdf:li>fr</rdf:li></rdf:Bag></d:language>
   <dc:title>Not a title: another namespace under the prefix dc</dc:title>
   <xmp:CreatorTool>Writer</xmp:CreatorTool>
   <xmp:CreateDate>2025-10-21T15:09:24+02:00</xmp:CreateDate>
   <xmp:MetadataDate>2025-10-21T15:09:24+02:00</xmp:MetadataDate>`
	doc := mustExtract(t, xmpDoc(body, "/Author (First Author) /Keywords (fish, chips)").bytes(), nil)
	md := doc.Metadata
	check := func(what string, got, want any) {
		t.Helper()
		if !equal(got, want) {
			t.Errorf("%s: got %q, want %q", what, got, want)
		}
	}
	check("authors", md.Authors, []string{"First Author", "Second Author"})
	check("keywords", md.Keywords, []string{"fish", "chips, vinegar"}) // as the list has them, not split further
	check("subject", md.Subject, "Fish & chips")
	check("language", md.Language, "fr")
	check("title", md.Title, "")
	check("application", md.Application, "Writer")
	want := time.Date(2025, 10, 21, 15, 9, 24, 0, time.FixedZone("", 2*3600))
	if !md.Created.Equal(want) || md.Created.Location().String() != "" {
		t.Errorf("created %v in %q", md.Created, md.Created.Location())
	}
	// Said once: what the information now has is not in the stored part.
	for _, p := range doc.Parts {
		for _, b := range p.Blocks {
			if strings.Contains(b.Text, "Second Author") || strings.Contains(b.Text, "chips") {
				t.Errorf("said again in the %s part: %q", p.Kind, b.Text)
			}
		}
	}

	t.Run("the information changed after the packet", func(t *testing.T) {
		doc := mustExtract(t, xmpDoc(body, "/Author (First Author) /Keywords (fish, chips) /ModDate (D:20260101000000Z)").bytes(), nil)
		md := doc.Metadata
		check("authors", md.Authors, []string{"First Author"})
		check("keywords", md.Keywords, []string{"fish, chips"})
	})

	t.Run("keywords as one string", func(t *testing.T) {
		doc := mustExtract(t, xmpDoc(`<pdf:Keywords>fish, chips</pdf:Keywords><pdf:Producer>A Producer</pdf:Producer>`, "").bytes(), nil)
		md := doc.Metadata
		check("keywords", md.Keywords, []string{"fish, chips"})
		check("producer", md.Extra["producer"], "A Producer")
		check("authors", md.Authors, []string(nil))
	})

	t.Run("a packet in another order of namespaces", func(t *testing.T) {
		// The prefix the packet gives the namespace does not matter.
		doc := mustExtract(t, xmpDoc(`<d:title><rdf:Alt><rdf:li xml:lang="x-default">The Title</rdf:li></rdf:Alt></d:title>`, "").bytes(), nil)
		check("title", doc.Metadata.Title, "The Title")
	})
}

func equal(a, b any) bool {
	switch a := a.(type) {
	case []string:
		b := b.([]string)
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}
	return a == b
}

// A packet does not change what is extracted from the pages.
func TestXMPLeavesPages(t *testing.T) {
	with := mustExtract(t, xmpDoc(`<d:creator><rdf:Seq><rdf:li>A</rdf:li></rdf:Seq></d:creator>`, "").bytes(), nil)
	if len(with.Parts) != 1 || len(with.Parts[0].Blocks) != 1 || with.Parts[0].Blocks[0].Text != "A page." {
		t.Errorf("%+v", with.Parts)
	}
}

// TestXMPScannerCuts: what a bound of the XML scanner cuts of the packet
// is said, in the scanner's words, once: here elements nested deeper
// than it reads apart.
func TestXMPScannerCuts(t *testing.T) {
	body := `<d:title><rdf:Alt><rdf:li>A title</rdf:li></rdf:Alt></d:title>` +
		strings.Repeat("<pdf:x>", 600) + "deep" + strings.Repeat("</pdf:x>", 600)
	doc := mustExtract(t, xmpDoc(body, "").bytes(), nil)
	if doc.Metadata.Title != "A title" {
		t.Errorf("title %q", doc.Metadata.Title)
	}
	var got []string
	for _, w := range doc.Warnings {
		if w.Code == gofastcore.WarnLimitExceeded {
			got = append(got, w.Message)
		}
	}
	if len(got) != 1 || got[0] != "bounds of the XML scanner reached: 91 elements nested too deep read as part of their ancestor" {
		t.Errorf("limit.exceeded: %q", got)
	}
}

// storedTexts is the text of each block of the stored part of a
// document, in order.
func storedTexts(doc *gofastcore.Document) []string {
	var out []string
	for _, p := range doc.Parts {
		if p.Kind == gofastcore.PartStored {
			for _, b := range p.Blocks {
				out = append(out, b.Attrs[gofastcore.AttrStored]+" "+b.Text)
			}
		}
	}
	return out
}

// TestMetadataValuesKept: every value the document information and the
// metadata packet state is in the output, once (PDF-R7). An entry of the
// file's own making is kept whatever it says: a place named in the
// title, a person who is also an author, an amount, a yes, a telephone
// number, one letter. A value of the packet is left out only where the
// metadata holds it in the field its property fills.
func TestMetadataValuesKept(t *testing.T) {
	doc := mustExtract(t, xmpDoc(`
   <d:title><rdf:Alt><rdf:li xml:lang="fr-FR">Titre fran&#231;ais</rdf:li><rdf:li xml:lang="x-default">English title</rdf:li></rdf:Alt></d:title>
   <d:creator><rdf:Seq><rdf:li>Jean Dupont</rdf:li><rdf:li>Marie Curie</rdf:li></rdf:Seq></d:creator>
   <xmp:Rating>3</xmp:Rating>`,
		"/Title (Rapport annuel de la Ville de Lyon) /Client (Lyon) /Reviewer (Marie Curie) /Total (1234.56) /Approved (yes) /Phone (+33 1 23 45 67 89) /Grade (a) /Status (Final)").bytes(), nil)
	want := []string{
		"custom_property Client: Lyon",
		"custom_property Reviewer: Marie Curie",
		"custom_property Total: 1234.56",
		"custom_property Approved: yes",
		"custom_property Phone: +33 1 23 45 67 89",
		"custom_property Grade: a",
		"custom_property Status: Final",
		// The title of the information is the document's title: the
		// packet's two are another statement, and kept.
		"custom_xml d:title: Titre français; English title",
		"custom_xml xmp:Rating: 3",
	}
	if got := storedTexts(doc); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the stored part:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if md := doc.Metadata; md.Title != "Rapport annuel de la Ville de Lyon" || strings.Join(md.Authors, "|") != "Jean Dupont|Marie Curie" {
		t.Errorf("metadata %+v", md)
	}
}

// TestUnreadableDatesKept: a date of the document information or of the
// metadata packet that is not a date is kept as written in
// Metadata.Extra, under the name of its entry or property in lower case,
// and the document says so (input.repaired); a date with more after it
// than a date is one too. Its field of the metadata is not filled from
// it (PDF-R29).
func TestUnreadableDatesKept(t *testing.T) {
	doc := mustExtract(t, xmpDoc(`
   <xmp:CreateDate>2023:11:05 10:00:00</xmp:CreateDate>
   <xmp:ModifyDate>2024-02-01T08:00:00Z</xmp:ModifyDate>`,
		"/CreationDate (garbage date) /ModDate (2017124)").bytes(), nil)
	md := doc.Metadata
	for key, want := range map[string]string{"creationdate": "garbage date", "moddate": "2017124", "createdate": "2023:11:05 10:00:00"} {
		if got := md.Extra[key]; got != want {
			t.Errorf("Extra[%q] = %q, want %q", key, got, want)
		}
	}
	if !md.Created.IsZero() || !md.Modified.Equal(time.Date(2024, 2, 1, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("created %v, modified %v", md.Created, md.Modified)
	}
	repaired := 0
	for _, w := range doc.Warnings {
		if w.Code == gofastcore.WarnInputRepaired && strings.Contains(w.Message, "is not a date that can be read") {
			repaired++
			if w.Severity != gofastcore.SeverityInfo {
				t.Errorf("%+v", w)
			}
		}
	}
	if repaired != 3 {
		t.Errorf("%d warnings for the dates: %+v", repaired, doc.Warnings)
	}
	// The packet's date kept in Extra is not said again in the stored
	// part.
	for _, s := range storedTexts(doc) {
		if strings.Contains(s, "CreateDate") {
			t.Errorf("in the stored part: %q", s)
		}
	}

	// Dates that are dates: nothing kept, nothing said.
	doc = mustExtract(t, xmpDoc(``, "/CreationDate (D:20080612094827-04'00') /ModDate (D:20230130144106Z00'00'\000)").bytes(), nil)
	if len(doc.Metadata.Extra) != 0 || doc.Metadata.Created.IsZero() || doc.Metadata.Modified.IsZero() {
		t.Errorf("metadata %+v", doc.Metadata)
	}
	for _, w := range doc.Warnings {
		if w.Code == gofastcore.WarnInputRepaired {
			t.Errorf("%+v", w)
		}
	}
}
