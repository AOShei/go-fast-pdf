package extract

import (
	"github.com/AOShei/go-fast-pdf/internal/content"
	"github.com/AOShei/go-fast-pdf/internal/syntax"
)

// The images of a tiling pattern.
//
// A tiling pattern (ISO 32000-1, 8.7.3) paints an area with copies of a
// cell, a content stream of its own. An image drawn in the cell is an
// image of the page: it is listed once for each area the pattern fills,
// at the box of that area, as an image drawn there would be. Only the
// images of the cell are taken from it; its text and its paths are not
// read (they repeat, at places that the tiling makes).
//
// The pattern is the colour of what is filled: the name scn (or SCN for
// strokes, which paint no area and are not followed) gives after a
// Pattern colour space. The box of the area is that of the path built
// since the last painting, followed only while such a colour is in
// force.

// maxPatternCells bounds the patterns whose cell is read on one page:
// each is read once, and its images are listed again for every area it
// fills.
const maxPatternCells = 256

// trackPattern notes the box of the path being built, when the colour
// of a fill is a pattern: what the path operator op with its operands
// adds to it.
func (in *interp) trackPattern(op string, args []content.Operand) {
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
			add(a[0].Float(), a[1].Float())
		}
	case "c", "v", "y":
		n := 6
		if op != "c" {
			n = 4
		}
		if a := last(args, n); a != nil {
			for i := 0; i < n; i += 2 {
				add(a[i].Float(), a[i+1].Float())
			}
		}
	case "re":
		if a := last(args, 4); a != nil {
			x, y, w, h := a[0].Float(), a[1].Float(), a[2].Float(), a[3].Float()
			add(x, y)
			add(x+w, y)
			add(x, y+h)
			add(x+w, y+h)
		}
	}
}

// fillPattern lists the images of the tiling pattern that fills the
// path just painted, at its box, and ends the path.
func (in *interp) fillPattern() {
	box, have := in.pathBox, in.pathHave
	in.pathHave = false
	name := in.gs.fillPattern
	if !have || name == "" || in.patternFill != nil || !(box[2] > box[0]) || !(box[3] > box[1]) {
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
	fill := matrix{box[2] - box[0], 0, 0, box[3] - box[1], box[0], box[1]}
	// The images of a cell read before.
	if imgs, ok := in.patternImgs[pat.Obj]; ok && pat.Obj != 0 {
		for _, img := range imgs {
			in.placeImage(img, fill)
		}
		return
	}
	if len(in.patternImgs) >= maxPatternCells {
		return
	}
	first := len(in.images)
	in.patternFill = &fill
	follow := in.followPaths
	in.followPaths = false
	in.drawForm(pat)
	in.followPaths = follow
	in.patternFill = nil
	if pat.Obj != 0 {
		if in.patternImgs == nil {
			in.patternImgs = map[uint32][]Image{}
		}
		in.patternImgs[pat.Obj] = append([]Image(nil), in.images[first:]...)
	}
}

// placeImage lists an image of a pattern's cell again, at the box fill
// takes the unit square to.
func (in *interp) placeImage(img Image, fill matrix) {
	saved := in.gs.ctm
	in.gs.ctm = fill
	img.MCID = in.mcid
	in.addImage(img)
	in.gs.ctm = saved
}
