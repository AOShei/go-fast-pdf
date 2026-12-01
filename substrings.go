package gofastpdf

// substrings tells which of a set of strings, its patterns, occur in the
// texts it has been shown (Aho-Corasick): for the stored part, whether a
// value of the metadata packet says nothing that the document has said
// already (within). Looking each value up in every text said before
// takes time as the square of the packet: 64,000 values in four bags
// took 19 seconds. Here each text is read once, and each pattern is
// marked once, the first time it is seen: the time is that of the
// patterns and the texts.
type substrings struct {
	// The trie of the patterns, node 0 its root: the children of a node
	// are first and the siblings after it, each with its label; root
	// holds the root's children by their labels (0 for none), as most of
	// what a text reads from the root.
	first, sibling []int32
	label          []byte
	root           [256]int32
	// fail is the node of the longest proper suffix of a node's string
	// that is a node of the trie, and out the nearest node on that chain
	// that ends a pattern (-1 for none).
	fail, out []int32
	end       []bool // the node ends a pattern
	seen      []bool // the node's pattern has occurred in a text shown
	nodes     map[string]int32
	built     bool
}

// newSubstrings is an index for patterns of about size bytes in all.
func newSubstrings(size int) *substrings {
	s := &substrings{nodes: map[string]int32{}}
	s.first, s.sibling, s.label = make([]int32, 1, size+1), make([]int32, 1, size+1), make([]byte, 1, size+1)
	s.fail, s.out = make([]int32, 1, size+1), make([]int32, 1, size+1)
	s.end, s.seen = make([]bool, 1, size+1), make([]bool, 1, size+1)
	s.first[0], s.sibling[0], s.out[0] = -1, -1, -1
	return s
}

// add makes p a pattern. It is called before any text is shown.
func (s *substrings) add(p string) {
	if p == "" || s.built {
		return
	}
	if _, ok := s.nodes[p]; ok {
		return
	}
	n := int32(0)
	for i := 0; i < len(p); i++ {
		c := s.child(n, p[i])
		if c < 0 {
			c = int32(len(s.fail))
			s.first, s.sibling, s.label = append(s.first, -1), append(s.sibling, s.first[n]), append(s.label, p[i])
			s.first[n] = c
			if n == 0 {
				s.root[p[i]] = c
			}
			s.fail, s.out, s.end, s.seen = append(s.fail, 0), append(s.out, -1), append(s.end, false), append(s.seen, false)
		}
		n = c
	}
	s.end[n] = true
	s.nodes[p] = n
}

// child returns the child of node n by byte b, -1 for none.
func (s *substrings) child(n int32, b byte) int32 {
	if n == 0 {
		if c := s.root[b]; c > 0 {
			return c
		}
		return -1
	}
	for c := s.first[n]; c >= 0; c = s.sibling[c] {
		if s.label[c] == b {
			return c
		}
	}
	return -1
}

// build makes the links, breadth first: a node's links are those of
// nodes nearer the root.
func (s *substrings) build() {
	s.built = true
	queue := make([]int32, 0, len(s.fail))
	for c := s.first[0]; c >= 0; c = s.sibling[c] {
		queue = append(queue, c) // fail 0
	}
	for i := 0; i < len(queue); i++ {
		n := queue[i]
		for c := s.first[n]; c >= 0; c = s.sibling[c] {
			f := s.fail[n]
			for {
				if g := s.child(f, s.label[c]); g >= 0 {
					s.fail[c] = g
					break
				}
				if f == 0 {
					break
				}
				f = s.fail[f]
			}
			if g := s.fail[c]; s.end[g] {
				s.out[c] = g
			} else {
				s.out[c] = s.out[g]
			}
			queue = append(queue, c)
		}
	}
}

// show marks the patterns that occur in text. A node that is marked has
// every pattern on its chain of out links marked already, so the walk
// down a chain stops at the first that is.
func (s *substrings) show(text string) {
	if !s.built {
		s.build()
	}
	n := int32(0)
	for i := 0; i < len(text); i++ {
		for {
			if c := s.child(n, text[i]); c >= 0 {
				n = c
				break
			}
			if n == 0 {
				break
			}
			n = s.fail[n]
		}
		m := n
		if !s.end[m] {
			m = s.out[m]
		}
		for m > 0 && !s.seen[m] {
			s.seen[m] = true
			m = s.out[m]
		}
	}
}

// in reports whether pattern p has occurred in a text shown.
func (s *substrings) in(p string) bool {
	n, ok := s.nodes[p]
	return ok && s.seen[n]
}
