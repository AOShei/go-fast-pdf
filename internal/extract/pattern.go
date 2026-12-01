package extract

import (
	"github.com/AOShei/go-fast-pdf/internal/content"
	"github.com/AOShei/go-fast-pdf/internal/syntax"
)

// The images of a tiling pattern.
//
// A tiling pattern (ISO 32000-1, 8.7.3) paints an area with copies of a
// cell, a content stream of its own. An image drawn in the cell is an
// image of the page: it is listed once on the page, at the box of the
// largest area the pattern fills there, as an image drawn there would be. Only the
// images of the cell are taken from it; its text and its paths are not
// read (they repeat, at places that the tiling makes).
//
// The pattern is the colour of what is filled: the name scn (or SCN for
// strokes, which paint no area and are not followed) gives after a
// Pattern colour space. The box of the area is that of the path built
// since the last painting, followed only while such a colour is in
// force.

// maxPatternCells bounds the patterns whose cell is read on one page:
// each is read once, and its images take in every area it fills.
const maxPatternCells = 256

// trackPattern notes the box of the path being built, when the colour
// of a fill is a pattern: what the path operator op with its operands
// adds to it.
func (in *interp) trackPattern(scan *content.Scanner, op string, args []content.Operand) {
	if in.gs.fillPattern == "" {
		return
	}
	add := func(x, y float64) {
		c := in.gs.ctm
		px, py := finite(c[0]*x+c[2]*y+c[4]), finite(c[1]*x+c[3]*y+c[5])
		if !in.pathHave {
			in.pathBox, in.pathHave = [4]float64{px, py, px, py}, true
			return
		}
		b := &in.pathBox
		b[0], b[1], b[2], b[3] = min(b[0], px), min(b[1], py), max(b[2], px), max(b[3], py)
	}
	switch op {
	case "m", "l":
		if a := last(args, 2); a != nil {
			add(scan.Float(a[0]), scan.Float(a[1]))
		}
	case "c", "v", "y":
		n := 6
		if op != "c" {
			n = 4
		}
		if a := last(args, n); a != nil {
			for i := 0; i < n; i += 2 {
				add(scan.Float(a[i]), scan.Float(a[i+1]))
			}
		}
	case "re":
		if a := last(args, 4); a != nil {
			x, y, w, h := scan.Float(a[0]), scan.Float(a[1]), scan.Float(a[2]), scan.Float(a[3])
			add(x, y)
			add(x+w, y)
			add(x, y+h)
			add(x+w, y+h)
		}
	}
}

// fillPattern lists the images of the tiling pattern that fills the
// path just painted, and ends the path. A pattern's images are listed
// once on a page, at the box of the largest area it fills there: a
// pattern that fills the bars of a chart, or the rules of a table, with
// a texture is one image of the page, not one for each bar; and a box
// around all the areas would cover what is between them (a table drawn
// with such rules would be under a picture).
func (in *interp) fillPattern() {
	box, have := in.pathBox, in.pathHave
	in.pathHave = false
	name := in.gs.fillPattern
	if !have || name == "" || in.patternFill != nil || !(box[2] >= box[0]) || !(box[3] >= box[1]) {
		return
	}
	pats := in.f.Resolve(in.rs[in.level].dict.Get("Pattern"))
	pat := in.f.Resolve(pats.Get(name))
	if pat.Kind != syntax.Stream {
		return
	}
	if t, _ := in.f.Resolve(pat.Get("PatternType")).Integer(); t != 1 {
		return // a shading has no images
	}
	// A pattern that has filled before: its images move to this area if
	// it is the largest.
	if at, ok := in.patternAt[pat.Obj]; ok && pat.Obj != 0 {
		for i := at[0]; i < at[1] && i < len(in.images); i++ {
			img := &in.images[i]
			if r := img.Rect; (box[2]-box[0])*(box[3]-box[1]) > r[2]*r[3] { // x, y, width, height
				fill := matrix{box[2] - box[0], 0, 0, box[3] - box[1], box[0], box[1]}
				img.Rect, img.Quad = [4]float64{box[0], box[1], box[2] - box[0], box[3] - box[1]}, fill.quad([4]float64{0, 0, 1, 1})
			}
		}
		return
	}
	if len(in.patternAt) >= maxPatternCells {
		return
	}
	first := len(in.images)
	fill := matrix{box[2] - box[0], 0, 0, box[3] - box[1], box[0], box[1]}
	in.patternFill = &fill
	follow := in.followPaths
	in.followPaths = false
	in.drawForm(pat)
	in.followPaths = follow
	in.patternFill = nil
	// An image that another pattern of the page tiles already (a chart
	// gives each bar a pattern of its own, of one image) is that image:
	// it moves to this area if it is the larger, and is not listed again.
	kept := first
	for i := first; i < len(in.images); i++ {
		img := in.images[i]
		if at, ok := in.patternImage[img.Obj]; ok && img.Obj != 0 {
			if r := in.images[at].Rect; img.Rect[2]*img.Rect[3] > r[2]*r[3] {
				in.images[at].Rect, in.images[at].Quad = img.Rect, img.Quad
			}
			continue
		}
		if img.Obj != 0 {
			if in.patternImage == nil {
				in.patternImage = map[int64]int{}
			}
			in.patternImage[img.Obj] = kept
		}
		in.images[kept] = img
		kept++
	}
	clear(in.images[kept:])
	in.images = in.images[:kept]
	if pat.Obj != 0 {
		if in.patternAt == nil {
			in.patternAt = map[uint32][2]int{}
		}
		in.patternAt[pat.Obj] = [2]int{first, kept}
	}
}
