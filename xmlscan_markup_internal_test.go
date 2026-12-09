package gofastpdf

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/go-fast-docs/go-fast-core/xmlscan"
	"github.com/go-fast-docs/go-fast-pdf/internal/file"
	"github.com/go-fast-docs/go-fast-pdf/internal/pdftest"
)

// xmlScanBefore are the options the packets were read with before the
// scanner handed over comments, processing instructions and the document
// type declaration (Markup): it stopped at a declaration with an internal
// subset.
var xmlScanBefore = func() xmlscan.Options {
	o := xmlScanOptions
	o.Markup = false
	return o
}()

// scanned is all that a reading of a packet by xmlScan gives: its tokens,
// what its bounds cut, and what it notes and warns of on the file.
type scanned struct {
	tokens   []xmlToken
	cuts     []string
	notes    []file.XMLNotes
	warnings []string
}

func scanWith(t testing.TB, src string, opts *xmlscan.Options) scanned {
	t.Helper()
	f, err := file.Open(pdftest.OnePage("BT ET"), file.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	var out scanned
	x := &xmlScan{s: src, opts: opts, note: xmlNote{f, "the packet"},
		cut: func(b *file.Bound, id string, n, bytes int64) {
			out.cuts = append(out.cuts, fmt.Sprint(b.Key, id, n, bytes))
		}}
	for {
		tk := x.next()
		if tk.kind == tokEnd {
			break
		}
		out.tokens = append(out.tokens, tk)
	}
	out.notes = f.XMLNotes()
	for _, w := range f.Warnings() {
		out.warnings = append(out.warnings, w.Code+": "+w.Message)
	}
	return out
}

// hasDoctype reports whether src holds "<!DOCTYPE" in any case, which the
// scanner may read as a document type declaration.
func hasDoctype(src string) bool {
	return bytes.Contains(bytes.ToUpper([]byte(src)), []byte("<!DOCTYPE"))
}

// sameWithoutDoctype checks that a packet with no document type
// declaration is read the same with Markup, its comments and processing
// instructions passed over by xmlScan, as without it, where the scanner
// passed over them itself: the same tokens, text joined the same, the
// same cuts, notes and warnings.
func sameWithoutDoctype(t testing.TB, src string) bool {
	t.Helper()
	if hasDoctype(src) {
		return false
	}
	before, now := scanWith(t, src, &xmlScanBefore), scanWith(t, src, nil)
	if !reflect.DeepEqual(before, now) {
		t.Fatalf("%q read differently with Markup:\nbefore %+v\nnow    %+v", src, before, now)
	}
	return true
}

// The seeds of the fuzz targets that read packets, and markup that the
// scanner passes over itself without Markup, around and inside text.
var markupSeeds = []string{
	`<rdf:RDF><rdf:Description a:b="c &amp; d"><x:y><rdf:li>v &#x41;&#66;</rdf:li></x:y></rdf:Description></rdf:RDF>`,
	`<rdf:Description><p:q><![CDATA[x]]></p:q><!-- c --><?pi?><p:r/></rdf:Description>`,
	`<rdf:Description p:a='1' p:b="2"/><rdf:Description><p:c>&#1114112;&#xD800;&bogus;&</p:c>`,
	`<rdf:RDF xmlns:d="http://purl.org/dc/elements/1.1/"><rdf:Description xmlns:x="http://ns.adobe.com/xap/1.0/"><d:creator><rdf:Seq><rdf:li>a &amp; <![CDATA[b]]></rdf:li></rdf:Seq></d:creator><x:CreateDate>2025-10-21T15:09:24+02:00</x:CreateDate></rdf:Description></rdf:RDF>`,
	`<xfa:datasets><xfa:data><f><a>1</a><g><b>x &amp; y</b></g><c><value>p</value><value>q</value></c></f></xfa:data></xfa:datasets>`,
	`<xdp:xdp><template/><xfa:datasets><xfa:data><f><r><body xmlns="http://www.w3.org/1999/xhtml"><p>rich <b>text</b></p></body></r></f></xfa:data><dd:dataDescription/></xfa:datasets></xdp:xdp>`,
	`<xfa:datasets><xfa:data><f><a/><b></b><c>`,
	`<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?><x:xmpmeta xmlns:x="adobe:ns:meta/"><a>one<!-- c -->two<?pi x?>three</a></x:xmpmeta><?xpacket end="w"?>`,
	`<a>x<!-- -- -->y<!---->z<?xml version="1.0"?>w</a>`,
	`<!-- before --><?pi before?><a>t</a><!-- after -->text after<?pi?>`,
	`<a>x<![CDATA[c]]><!-- c -->y<![CDATA[d]]></a>`,
	`<a>text <!-- a comment that does not end`,
	`<a>text <?pi that does not end`,
	`<a>text <!- not a comment --> <! x> <!-</a>`,
	`<a>` + strings.Repeat("long text ", 20000) + `<!--` + strings.Repeat("c", 70000) + `-->` + strings.Repeat("more ", 20000) + `</a>`,
	`<a>&amp;<!-- c -->&lt;<?p?>&#65;</a>`,
	`<a>  <!-- c -->  </a><b>`,
	"<a>\x01<!--\x02-->\uFFFE<?p \x03?></a>",
	`<a><!--c--></b>t</a>`,
}

// TestXMLScanMarkupSame: reading with Markup changes nothing of a packet
// with no document type declaration (sameWithoutDoctype), over the seeds
// and the fuzz targets' corpus.
func TestXMLScanMarkupSame(t *testing.T) {
	seeds := append([]string(nil), markupSeeds...)
	for _, dir := range []string{"FuzzPacket", "FuzzXFAData", "FuzzXMLScanMarkup"} {
		files, _ := filepath.Glob(filepath.Join("testdata", "fuzz", dir, "*"))
		for _, name := range files {
			data, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			_, v, ok := strings.Cut(string(data), "string(")
			if !ok {
				t.Fatalf("%s: no string", name)
			}
			s, err := strconv.Unquote(strings.TrimSuffix(strings.TrimSpace(v), ")"))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			seeds = append(seeds, s)
		}
	}
	n := 0
	for _, src := range seeds {
		if sameWithoutDoctype(t, src) {
			n++
		}
	}
	if n < len(markupSeeds) {
		t.Fatalf("%d seeds compared", n)
	}
}

// FuzzXMLScanMarkup: sameWithoutDoctype over what the fuzzer makes.
func FuzzXMLScanMarkup(f *testing.F) {
	for _, s := range markupSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		sameWithoutDoctype(t, src)
	})
}

// TestXMLScanStopped: where the scanner stops before the end of a packet,
// input.stream_damaged says where and why, in the words of the options it
// read with; what was read before it is used. With the options the
// packets are read with, a document type declaration no longer stops it
// (TestXMLPacketDoctype), and nothing else does in a packet small enough
// to be read (packetMost): here, a token limit far lower than theirs.
func TestXMLScanStopped(t *testing.T) {
	opts := xmlScanOptions
	opts.MaxTokenBytes = 64
	src := `<a><b>before</b><c d="` + strings.Repeat("x", 100) + `">after</c></a>`
	got := scanWith(t, src, &opts)
	if len(got.tokens) != 4 || got.tokens[2].text != "before" {
		t.Errorf("tokens %+v", got.tokens)
	}
	want := fmt.Sprintf("input.stream_damaged: the packet could not be read to its end: at byte %d of its decoded text, a piece of markup is larger than the 64 bytes of one token; what was read before it is used", strings.Index(src, "<c"))
	if strings.Join(got.warnings, "\n") != want {
		t.Errorf("warnings:\n%s\nwant:\n%s", strings.Join(got.warnings, "\n"), want)
	}
}
