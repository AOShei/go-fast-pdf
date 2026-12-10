// Package xps reads XPS and OpenXPS documents: packages (OPC) whose pages
// are fixed layouts of positioned glyph runs. A page is handed to the
// interpreter's place for such pages (extract.Fixed) as strings at their
// places, so that what is made of a PDF page is made of it.
//
// The container, its XML and its limits on decompression are those of
// go-fast-core (opc, xmlscan).
package xps

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"sync"
	"sync/atomic"

	gofastcore "github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-core/opc"
	"github.com/go-fast-docs/go-fast-core/xmlscan"
	"github.com/go-fast-docs/go-fast-pdf/internal/font"
)

// The namespaces of the two formats. Their markup is the same.
const (
	nsXPS     = "http://schemas.microsoft.com/xps/2005/06"
	nsOpenXPS = "http://schemas.openxps.org/oxps/v1.0"

	relCore = "http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties"

	// The content type of a font whose first 32 bytes are obfuscated.
	typeObfuscated = "application/vnd.ms-package.obfuscated-opentype"
)

// The media types of the two formats.
const (
	MIMEXPS     = "application/vnd.ms-xpsdocument"
	MIMEOpenXPS = "application/oxps"
)

const (
	spFixed = xmlscan.FirstSpace + iota
	spCompat
)

var spaces = map[string]xmlscan.Space{nsXPS: spFixed, nsOpenXPS: spFixed,
	"http://schemas.openxmlformats.org/markup-compatibility/2006": spCompat}

// scanOptions are the options the parts of the document are read with
// but the core properties, the structure parts and the relationships of
// a page (propOptions, structureOptions, signatureOptions, relsOptions),
// which are read with Markup too: comments, processing instructions and
// document type declarations are tokens, which next passes over
// (doctype.go). They are read without Spans, which costs the reading of
// every piece of text: an element that names a resource outside the
// package is known by the offset just past its start tag
// (Scanner.Offset, Place), which the scanner gives without it.
var scanOptions = xmlscan.Options{Spaces: spaces, Markup: true}

// Bounds on what a package may hold. They are far above what a document
// has and stand between a made-up package and the memory of the reader.
const (
	// maxDocuments bounds the fixed documents of a sequence.
	maxDocuments = 1 << 16
	// maxPages bounds the pages of a package.
	maxPages = 1 << 20
	// maxFonts bounds the fonts of a package that are read.
	maxFonts = 1 << 12
	// maxFontBytes bounds the font programs kept decoded, all together.
	maxFontBytes = 256 << 20
	// maxMembers bounds the members of the archive.
	maxMembers = 1 << 20
	// maxTargets bounds the addressable names of a package that are kept.
	maxTargets = 1 << 18
	// MaxName is the longest name of an element that is kept: a name cut
	// short names nothing.
	MaxName = 512
	// unbounded is the budget the package is left with once it is open:
	// more than can be read, so that it bounds nothing (Open).
	unbounded = math.MaxInt64 / 2
)

// ErrNotXPS is the error of an input that is no XPS document: not a zip
// archive, or one whose relationships name no fixed representation.
var ErrNotXPS = errors.New("not an XPS document")

// Limits bounds what reading a document may cost.
type Limits struct {
	// MaxDecodedBytes is the number of bytes that may be decompressed
	// from the package, over all its parts.
	MaxDecodedBytes int64
}

// Document is an open XPS or OpenXPS document.
type Document struct {
	pkg *opc.Package
	// OpenXPS is set for an OpenXPS document (ECMA-388); otherwise it is
	// XPS 1.0. The start part's relationship says which, never the name
	// of the file.
	OpenXPS bool
	// Pages are the pages of all fixed documents of the sequence, in
	// order.
	Pages []Page
	// PagesCut is the number of pages past maxPages, which are not read.
	PagesCut int
	// DocsCut is the number of fixed documents of the sequence past
	// maxDocuments, whose pages are not read; DocsMissing the number of
	// those it names that the package does not have.
	DocsCut, DocsMissing int
	// RelsCut is the number of fixed documents whose relationships the
	// limit on decompressed bytes cut, and RelsDamaged the number whose
	// relationships break off: the relationships before the cut or the
	// damage are kept, and an outline or signature definitions named
	// after it are not read.
	RelsCut, RelsDamaged int
	// Core is the name of the core properties part, "" for none.
	Core string
	// limit is the number of bytes that may be decompressed for the
	// document, which one page by itself may not pass either.
	limit int64
	// rest is what is left of the limit for the parts that belong to no
	// page and are read once the package is open: the outline, the core
	// properties, the signature definitions and the beginnings of images
	// (openRest).
	rest atomic.Int64
	// Docs are the fixed documents of the sequence, in order.
	Docs []Doc
	// targets are the names that the documents list as addressable, each
	// with the page it is on: by the document and the name.
	targets map[target]int32
	// TargetsCut is the number of such names past maxTargets, which are
	// not kept; LongTargets those longer than MaxName, with their bytes.
	TargetsCut                   int
	LongTargets, LongTargetBytes int64

	mu        sync.Mutex
	fonts     map[fontKey]*fontEntry
	programs  map[string]*program
	fontBytes int64
	fallback  map[string]*font.Font
	images    map[string]ImageInfo
	// imageBytes is what was read of the images to find their sizes.
	imageBytes int64
	// charRefs counts the character references to no character read in
	// the parts that belong to no page, and xmlCuts what the bounds of
	// the XML scanner cut of them and what it read past in them that
	// breaks a rule of XML (its Malformed).
	charRefs, invalidUTF8 int
	xmlCuts               xmlscan.Stats
	// doctypes are the document type declarations with an internal
	// subset passed over in those parts (Doctypes), and pkgDoctypes how
	// many the package passed over in each part it reads itself
	// (PackageDoctypes).
	doctypes    map[Place]bool
	pkgDoctypes map[string]int

	// What the signature definitions say, read once: by page.
	intentsOnce    sync.Once
	intents        map[int][]string
	intentsCut     bool
	intentsDamaged bool
	intentsSpent   bool
}

// Doc is one fixed document of the sequence.
type Doc struct {
	// Part is the name of the FixedDocument part.
	Part string
	// Structure is the name of its DocumentStructure part, "" for none.
	Structure string
	// Signatures is the name of its SignatureDefinitions part, "" for
	// none.
	Signatures string
}

// target is a name that a fixed document lists as addressable on one of
// its pages (LinkTarget).
type target struct {
	doc  int
	name string
}

// Page is one page of a document.
type Page struct {
	// Part is the name of the fixed page part.
	Part string
	// Doc is the fixed document the page is in, from 0.
	Doc int
}

type fontKey struct {
	part  string
	index int
}

type fontEntry struct {
	once sync.Once
	face *font.Face
}

// program is the font program of a part, read once whichever of its
// faces are used.
type program struct {
	once sync.Once
	data []byte // nil for one that cannot be read
	size int64  // the bytes of it that were read
}

// Open opens a document. The error is ErrNotXPS when the input is not
// one at all, and otherwise wraps an error of gofastcore.
func Open(r io.ReaderAt, size int64, lim Limits) (*Document, error) {
	// The package counts every byte it decompresses, whichever worker
	// asks for it, and so cannot say which page of a document is the one
	// that reaches a limit. What a page costs is therefore counted page
	// by page, in the order of the pages, by who puts the document
	// together (PageInfo.Decoded, Fonts): a document is then cut at the
	// same page for any number of workers. The package bounds what is
	// read to open it: its table of content types, its relationships,
	// the lists of its documents and pages. What belongs to no page and
	// is read after that is counted against what it left (rest).
	pkg, err := opc.Open(r, size, opc.Limits{MaxDecodedBytes: lim.MaxDecodedBytes, MaxMembers: maxMembers})
	if err != nil {
		switch {
		case errors.Is(err, opc.ErrNotZip):
			return nil, ErrNotXPS
		case errors.Is(err, opc.ErrBudget), errors.Is(err, opc.ErrTooManyParts):
			return nil, fmt.Errorf("%w: %v", gofastcore.ErrLimitExceeded, err)
		}
		return nil, fmt.Errorf("%w: %v", gofastcore.ErrMalformed, err)
	}
	d := &Document{pkg: pkg, fonts: map[fontKey]*fontEntry{}, programs: map[string]*program{}, limit: lim.MaxDecodedBytes}
	pkg.SetDoctypesFunc(d.notePackageDoctypes)
	rels, err := pkg.Rels("")
	if err != nil {
		return nil, partError("the relationships of the package", err)
	}
	start := ""
	for i := range rels {
		rel := &rels[i]
		if rel.External {
			continue
		}
		switch {
		case rel.Type == nsXPS+"/fixedrepresentation" && start == "":
			start = rel.Target
		case rel.Type == nsOpenXPS+"/fixedrepresentation" && start == "":
			start, d.OpenXPS = rel.Target, true
		case rel.Type == relCore && d.Core == "":
			d.Core = rel.Target
		}
	}
	if start == "" {
		return nil, ErrNotXPS
	}
	if !pkg.Has(start) {
		return nil, fmt.Errorf("%w: the package names %q as its document and has no such part", gofastcore.ErrMalformed, pkg.Label(start))
	}
	var s xmlscan.Scanner
	docs, err := d.sources(&s, start, "FixedDocumentSequence", "DocumentReference", maxDocuments, &d.DocsCut)
	if err != nil {
		return nil, err
	}
	for i, doc := range docs {
		d.Docs = append(d.Docs, Doc{Part: doc})
		if !pkg.Has(doc) {
			d.DocsMissing++ // a document that is not there has no pages
			continue
		}
		if err := d.document(&s, i); err != nil {
			return nil, err
		}
		// The structure the document declares, its outline, and its
		// signature definitions: what its relationships name before a cut
		// or damage is read, and the cut or the damage counted.
		rels, err := pkg.RelsWith(doc, &s)
		switch {
		case errors.Is(err, opc.ErrBudget):
			d.RelsCut++
		case err != nil:
			d.RelsDamaged++
		}
		for k := range rels {
			rel := &rels[k]
			if rel.External || !pkg.Has(rel.Target) {
				continue
			}
			switch rel.Type {
			case nsXPS + "/documentstructure", nsOpenXPS + "/documentstructure":
				if d.Docs[i].Structure == "" {
					d.Docs[i].Structure = rel.Target
				}
			case nsXPS + "/signature-definitions", nsOpenXPS + "/signature-definitions":
				if d.Docs[i].Signatures == "" {
					d.Docs[i].Signatures = rel.Target
				}
			}
		}
	}
	if len(d.Pages) == 0 {
		return nil, fmt.Errorf("%w: the document has no pages", gofastcore.ErrMalformed)
	}
	// From here on the package bounds nothing. Its count is one for all
	// workers: a part read for a page, a font that pages share, would
	// find it as the other workers had left it at that moment, and be
	// cut there or not by when it was read. A page counts what it reads
	// itself (counted), a font is counted with the first page that uses
	// it, and what belongs to no page is counted against rest.
	d.rest.Store(pkg.Budget())
	pkg.Restore(unbounded)
	return d, nil
}

// partError is the error of a part of the package itself that cannot be
// read: the document is not read without it.
func partError(what string, err error) error {
	if errors.Is(err, opc.ErrBudget) {
		return fmt.Errorf("%w: %s: %v", gofastcore.ErrLimitExceeded, what, err)
	}
	return fmt.Errorf("%w: %s: %v", gofastcore.ErrMalformed, what, err)
}

// sources reads the part name, whose root element is root, and returns
// the parts that the Source attributes of its elements item name, at
// most room of them; the rest are counted in cut.
func (d *Document) sources(s *xmlscan.Scanner, name, root, item string, room int, cut *int) ([]string, error) {
	closer, err := d.pkg.Scan(name, s, &scanOptions)
	if err != nil {
		return nil, partError(d.pkg.Label(name), err)
	}
	defer closer.Close()
	defer d.noteCuts(s)
	var out []string
	for {
		k := d.next(s, name)
		if k == xmlscan.EOF {
			break
		}
		if k != xmlscan.Start {
			continue
		}
		if s.Depth() == 1 && !s.Is(spFixed, root) {
			return nil, fmt.Errorf("%w: %s is not a %s", gofastcore.ErrMalformed, d.pkg.Label(name), root)
		}
		if !s.Is(spFixed, item) {
			continue
		}
		src, ok := s.Attr(xmlscan.NoSpace, "Source")
		if !ok || len(src) == 0 {
			continue
		}
		if len(out) >= room {
			if cut != nil {
				*cut++
			}
			continue
		}
		out = append(out, opc.Resolve(name, string(src)))
	}
	if err := s.Err(); err != nil {
		return nil, partError(d.pkg.Label(name), err)
	}
	return out, nil
}

// document reads the FixedDocument part of document i: its pages, and
// the names it lists as addressable on each.
func (d *Document) document(s *xmlscan.Scanner, i int) error {
	name := d.Docs[i].Part
	closer, err := d.pkg.Scan(name, s, &scanOptions)
	if err != nil {
		return partError(d.pkg.Label(name), err)
	}
	defer closer.Close()
	defer d.noteCuts(s)
	page := int32(-1) // the page whose PageContent is open
	for {
		k := d.next(s, name)
		if k == xmlscan.EOF {
			break
		}
		if k != xmlscan.Start {
			continue
		}
		if s.Depth() == 1 && !s.Is(spFixed, "FixedDocument") {
			return fmt.Errorf("%w: %s is not a FixedDocument", gofastcore.ErrMalformed, d.pkg.Label(name))
		}
		switch {
		case s.Is(spFixed, "PageContent"):
			page = -1
			src, ok := s.Attr(xmlscan.NoSpace, "Source")
			if !ok || len(src) == 0 {
				continue
			}
			if len(d.Pages) >= maxPages {
				d.PagesCut++
				continue
			}
			page = int32(len(d.Pages))
			d.Pages = append(d.Pages, Page{Part: opc.Resolve(name, string(src)), Doc: i})
		case s.Is(spFixed, "LinkTarget") && page >= 0:
			v, ok := s.Attr(xmlscan.NoSpace, "Name")
			if !ok || len(v) == 0 {
				continue
			}
			if len(v) > MaxName {
				d.LongTargets++
				d.LongTargetBytes += int64(len(v))
				continue
			}
			if len(d.targets) >= maxTargets {
				d.TargetsCut++
				continue
			}
			if d.targets == nil {
				d.targets = map[target]int32{}
			}
			// The first page that lists a name has it.
			key := target{i, string(v)}
			if _, ok := d.targets[key]; !ok {
				d.targets[key] = page
			}
		}
	}
	if err := s.Err(); err != nil {
		return partError(d.pkg.Label(name), err)
	}
	return nil
}

// Package returns the package of the document.
func (d *Document) Package() *opc.Package { return d.pkg }

// MIME returns the media type of the document's format.
func (d *Document) MIME() string {
	if d.OpenXPS {
		return MIMEOpenXPS
	}
	return MIMEXPS
}

// face returns the font of a FontUri written in the part source: the
// program of the part it names, the face its fragment numbers when the
// program is a collection. It is nil for a font that cannot be read.
// part is the name of the part, which fontBytesOf takes.
//
// A part is read once, whatever fragments name it; a program that is
// not a collection has one face, whatever the fragment says.
func (d *Document) face(source string, uri []byte) (face *font.Face, part string) {
	target, index := string(uri), 0
	if i := strings.IndexByte(target, '#'); i >= 0 {
		for _, c := range target[i+1:] {
			if c < '0' || c > '9' || index > 1<<16 {
				index = 0
				break
			}
			index = index*10 + int(c-'0')
		}
		target = target[:i]
	}
	part = opc.Resolve(source, target)
	prog := d.program(part)
	if prog == nil || prog.data == nil {
		return nil, part
	}
	if !bytes.HasPrefix(prog.data, []byte("ttcf")) {
		index = 0
	}
	key := fontKey{part, index}
	d.mu.Lock()
	e := d.fonts[key]
	if e == nil {
		if len(d.fonts) >= maxFonts {
			d.mu.Unlock()
			return nil, part
		}
		e = &fontEntry{}
		d.fonts[key] = e
	}
	d.mu.Unlock()
	e.once.Do(func() { e.face = font.NewFace(prog.data, key.index) })
	return e.face, part
}

// program returns the font program of the part, read the first time it
// is asked for; nil past maxFonts parts.
func (d *Document) program(part string) *program {
	d.mu.Lock()
	p := d.programs[part]
	if p == nil {
		if len(d.programs) >= maxFonts {
			d.mu.Unlock()
			return nil
		}
		p = &program{}
		d.programs[part] = p
	}
	d.mu.Unlock()
	p.once.Do(func() { p.data, p.size = d.readProgram(part) })
	return p
}

// fontBytesOf returns how many bytes were read of the font program of
// the part named part (face), once it has been read.
func (d *Document) fontBytesOf(part string) int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p := d.programs[part]; p != nil {
		return p.size
	}
	return 0
}

// readProgram reads the font program of a part: no more of it than
// font.MaxFaceBytes, than what is left of maxFontBytes, or than one byte
// past the limit on decompressed bytes, which says that the program is
// longer than a document may decompress (the page that uses it is the
// one at which the document ends). size is what was read. A program
// that the limit cuts is not used: what is past the limit is not read,
// and the tables of a program cut short say the wrong widths.
func (d *Document) readProgram(part string) (data []byte, size int64) {
	d.mu.Lock()
	room := maxFontBytes - d.fontBytes
	d.mu.Unlock()
	most := min(int64(font.MaxFaceBytes), room)
	if d.limit < math.MaxInt64/2 {
		most = min(most, d.limit+1)
	}
	if most <= 0 {
		return nil, 0
	}
	rc, err := d.pkg.Open(part)
	if err != nil {
		return nil, 0
	}
	defer rc.Close()
	// Counted with the first page that uses the font, in page order
	// (PageInfo.Fonts), whichever page reads it: it is read the same
	// way for every page.
	data, err = io.ReadAll(io.LimitReader(rc, most))
	size = int64(len(data))
	if d.limit < math.MaxInt64/2 && size > d.limit {
		return nil, size
	}
	if err != nil && len(data) < 64 {
		return nil, size
	}
	d.mu.Lock()
	d.fontBytes += size
	over := d.fontBytes > maxFontBytes
	d.mu.Unlock()
	if over {
		return nil, size
	}
	// The first 32 bytes of an obfuscated font are combined with the
	// identifier that is the name of its part. The content type says
	// which fonts are; a program that is one as it stands is left alone,
	// and one that is not is tried the other way, whatever the type says.
	if !sfnt(data) || d.pkg.ContentType(part) == typeObfuscated {
		if clear := deobfuscate(data, part); sfnt(clear) {
			data = clear
		}
	}
	return data, size
}

// errSpent is the error of a part that is longer than a document may be.
var errSpent = errors.New("the limit on decompressed bytes was reached")

// limitCut reports whether err, of opening or reading a part, is the
// limit on decompressed bytes reached rather than damage.
func limitCut(err error) bool {
	return errors.Is(err, opc.ErrBudget) || errors.Is(err, errSpent)
}

// counted reads a part for a page and counts what it reads to the page,
// up to a bound.
type counted struct {
	r     io.Reader
	n     *int64
	left  int64
	spent *bool
}

func (c *counted) Read(p []byte) (int, error) {
	if c.left <= 0 {
		*c.spent = true
		return 0, errSpent
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	*c.n += int64(n)
	c.left -= int64(n)
	return n, err
}

// rested reads a part that belongs to no page and counts what it reads
// against what is left for such parts (Document.rest). Past that it
// hands on what there was room for, with opc.ErrBudget, as a part read
// through the package is cut by its budget.
type rested struct {
	io.ReadCloser
	rest *atomic.Int64
}

func (r *rested) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	if n > 0 {
		if left := r.rest.Add(-int64(n)); left < 0 {
			return max(n+int(max(left, -int64(n))), 0), opc.ErrBudget
		}
	}
	return n, err
}

// openRest opens a part that belongs to no page (rested).
func (d *Document) openRest(name string) (io.ReadCloser, error) {
	rc, err := d.pkg.Open(name)
	if err != nil {
		return nil, err
	}
	return &rested{rc, &d.rest}, nil
}

// scanRest is the package's Scan for a part that belongs to no page
// (rested). The caller closes the closer when it is done.
func (d *Document) scanRest(name string, s *xmlscan.Scanner, opts *xmlscan.Options) (io.Closer, error) {
	rc, err := d.openRest(name)
	if err != nil {
		return nil, err
	}
	s.Reset(rc, d.pkg.Window(name, opts))
	return scanned{rc, s}, nil
}

// scanned closes a part and hands the window of its scanner back.
type scanned struct {
	io.Closer
	s *xmlscan.Scanner
}

func (r scanned) Close() error {
	r.s.Release()
	return r.Closer.Close()
}

// released closes a part and hands the window of its scanner back,
// once what the scanner counted of the part is counted to the page.
type released struct {
	io.Closer
	s    *xmlscan.Scanner
	info *PageInfo
}

func (r released) Close() error {
	r.info.CharRefs += r.s.Stats.CharRefsReplaced
	r.info.InvalidUTF8 += r.s.Stats.InvalidUTF8
	addCuts(&r.info.XMLCuts, &r.s.Stats)
	r.s.Release()
	return r.Closer.Close()
}

// scan opens the part name for the page that info describes and returns
// a scanner over it: what is read of it is counted to the page, which
// may read no more than a document may in all; past that the reading
// ends and the page is marked spent.
func (d *Document) scan(name string, s *xmlscan.Scanner, opts *xmlscan.Options, info *PageInfo) (io.Closer, error) {
	rc, err := d.pkg.Open(name)
	if err != nil {
		info.Spent = info.Spent || errors.Is(err, opc.ErrBudget)
		return nil, err
	}
	left := int64(math.MaxInt64)
	if info.limit < math.MaxInt64/2 {
		left = info.limit + 1 - info.Decoded
	}
	s.Reset(&counted{r: rc, n: &info.Decoded, left: left, spent: &info.Spent}, d.pkg.Window(name, opts))
	return released{rc, s, info}, nil
}

// noteRefs counts what the scanner read as U+FFFD in a part that
// belongs to no page: character references to no character, and bytes
// that are part of no character.
func (d *Document) noteRefs(s *xmlscan.Scanner) {
	if refs, invalid := s.Stats.CharRefsReplaced, s.Stats.InvalidUTF8; refs > 0 || invalid > 0 {
		d.mu.Lock()
		d.charRefs += refs
		d.invalidUTF8 += invalid
		d.mu.Unlock()
	}
	d.noteCuts(s)
}

// noteCuts counts what the bounds of the scanner cut of a part that
// belongs to no page, and what it read past that breaks a rule of XML.
func (d *Document) noteCuts(s *xmlscan.Scanner) {
	if s.Stats.Cuts() > 0 || s.Stats.Malformed.Total() > 0 {
		d.mu.Lock()
		addCuts(&d.xmlCuts, &s.Stats)
		d.mu.Unlock()
	}
}

// XMLCuts returns what the bounds of the XML scanner cut of the parts
// that belong to no page and have been read so far, and what it read
// past in them that breaks a rule of XML (its Malformed), with what
// go-fast-core's package read itself breaks of those rules: the table of
// content types and the relationships parts read so far, a page's too
// (opc's Package.Malformed).
func (d *Document) XMLCuts() xmlscan.Stats {
	d.mu.Lock()
	st := d.xmlCuts
	d.mu.Unlock()
	if d.pkg != nil {
		m := d.pkg.Malformed()
		st.Malformed.Add(&m)
	}
	return st
}

// addCuts adds the cuts that src counts to dst, every count that
// xmlscan.Stats.Cuts adds up (Stats.AddCuts), and what breaks a rule of
// XML (Stats.Malformed).
func addCuts(dst, src *xmlscan.Stats) {
	dst.AddCuts(src)
	dst.Malformed.Add(&src.Malformed)
}

// Unmapped returns how many character references to no character, and
// how many bytes that are part of no character, were read as U+FFFD in
// the parts of the document that belong to no page and have been read so
// far: its properties, its outline, its signature definitions.
func (d *Document) Unmapped() (refs, invalid int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.charRefs, d.invalidUTF8
}

// sfnt reports whether data begins as a TrueType or OpenType program
// does.
func sfnt(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	switch string(data[:4]) {
	case "\x00\x01\x00\x00", "OTTO", "ttcf", "true":
		return true
	}
	return false
}

// deobfuscate returns the font program data of the part name with its
// first 32 bytes restored: they are combined with the 16 bytes that the
// 32 hexadecimal digits of the name's last segment spell, the last of
// them first, twice over. data is returned as it is when the name is no
// such identifier.
func deobfuscate(data []byte, name string) []byte {
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.IndexByte(name, '.'); i >= 0 {
		name = name[:i]
	}
	var key [16]byte
	n := 0
	for i := 0; i < len(name); i++ {
		c := name[i]
		var v byte
		switch {
		case c >= '0' && c <= '9':
			v = c - '0'
		case c >= 'a' && c <= 'f':
			v = c - 'a' + 10
		case c >= 'A' && c <= 'F':
			v = c - 'A' + 10
		case c == '-' || c == '{' || c == '}':
			continue
		default:
			return data
		}
		if n >= 32 {
			return data
		}
		if n%2 == 0 {
			key[n/2] = v << 4
		} else {
			key[n/2] |= v
		}
		n++
	}
	if n != 32 || len(data) < 32 {
		return data
	}
	out := append([]byte(nil), data...)
	for i := 0; i < 16; i++ {
		out[i] ^= key[15-i]
		out[i+16] ^= key[15-i]
	}
	return out
}

// unknownFont returns the font of the text set in a font that cannot be
// read, one for each name: the text is read all the same, from what the
// page says it is.
func (d *Document) unknownFont(name string) *font.Font {
	d.mu.Lock()
	defer d.mu.Unlock()
	f := d.fallback[name]
	if f == nil {
		if d.fallback == nil {
			d.fallback = map[string]*font.Font{}
		}
		if len(d.fallback) >= maxFonts {
			name = ""
			if f = d.fallback[name]; f != nil {
				return f
			}
		}
		f = font.NewPlaced("", 0.25, false, false)
		d.fallback[name] = f
	}
	return f
}
