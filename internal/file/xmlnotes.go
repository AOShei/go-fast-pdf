package file

import (
	"sort"

	"github.com/go-fast-docs/go-fast-core/xmlscan"
)

// xmlNoted is what the scanner of one XML packet of the file read that
// breaks the rules of XML (NoteXML).
type xmlNoted struct {
	label     string
	malformed xmlscan.Malformed
	lenient   int
}

// XMLNotes are the counts of the XML packets read of one kind, summed
// (XMLNotes).
type XMLNotes struct {
	// Label says what was read: "the XMP metadata".
	Label string
	// Malformed: the places that break a rule of XML which the scanner
	// read past, keeping what is written (xmlscan's Stats.Malformed).
	Malformed xmlscan.Malformed
	// Lenient: the places where the markup is not well formed that the
	// scanner read past as its Recover does (its Stats.Repairs, less the
	// references it counts in Malformed or reads as U+FFFD).
	Lenient int
}

// NoteXML keeps what the scanner s read of an XML packet of the file,
// called key, that breaks the rules of XML, under label, what the packet
// is. A packet read twice (one key) counts the most of any reading.
func (f *File) NoteXML(label, key string, s *xmlscan.Scanner) {
	st := &s.Stats
	m := st.Malformed
	lenient := st.Repairs - m[xmlscan.RuleAmpersand] - m[xmlscan.RuleCharRef] - m[xmlscan.RuleEntity] - st.CharRefsReplaced
	lenient = max(lenient, 0)
	if m.Total() == 0 && lenient == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.xmlNotes == nil {
		f.xmlNotes = map[string]*xmlNoted{}
	}
	n := f.xmlNotes[key]
	if n == nil {
		n = &xmlNoted{label: label}
		f.xmlNotes[key] = n
	}
	n.malformed.Most(&m)
	n.lenient = max(n.lenient, lenient)
}

// XMLNotes returns what the XML packets read so far break of the rules of
// XML, by label, in the order of the labels.
func (f *File) XMLNotes() []XMLNotes {
	f.mu.Lock()
	defer f.mu.Unlock()
	by := map[string]*XMLNotes{}
	for _, n := range f.xmlNotes {
		x := by[n.label]
		if x == nil {
			x = &XMLNotes{Label: n.label}
			by[n.label] = x
		}
		x.Malformed.Add(&n.malformed)
		x.Lenient += n.lenient
	}
	out := make([]XMLNotes, 0, len(by))
	for _, x := range by {
		out = append(out, *x)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}
