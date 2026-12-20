package body

import (
	"encoding/xml"
	"strconv"
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/model"
	"github.com/gomcpgo/docxtohtml/internal/wml"
)

// drawing is a w:drawing, or a w:pict of the older VML markup, while it is
// read, with the pictures in it.
type drawing struct {
	depth int
	vml   bool
	// The size of the drawing in EMU, and its alt text.
	width, height int
	alt           string
	// float is where it stands, when it floats, and axis the wp:positionH
	// or wp:positionV being read.
	float []string
	axis  string
	pics  []*picture
}

// picture is a pic:pic or a v:imagedata, with its own size, which counts in a
// group of pictures, and alt text.
type picture struct {
	model.Image
	direct bool // the only content of its drawing
}

const emuPerPoint = 12700

// drawingPart handles an element of DrawingML or VML inside a paragraph.
func (r *reader) drawingPart(p *para, el xml.StartElement) error {
	d := p.draw
	if d == nil {
		return nil
	}
	var pic *picture
	if n := len(d.pics); n > 0 {
		pic = d.pics[n-1]
	}
	switch el.Name.Space + " " + el.Name.Local {
	case nsDrawing + " anchor":
		if wml.Attr(el, "behindDoc") == "1" {
			d.float = append(d.float, "behind=1")
		}
		d.float = append(d.float, "anchor=1")
	case nsDrawing + " extent":
		d.width, d.height = emu(wml.Attr(el, "cx")), emu(wml.Attr(el, "cy"))
	case nsDrawing + " docPr":
		d.alt = wml.Attr(el, "descr")
	case nsDrawing + " positionH", nsDrawing + " positionV":
		d.axis = strings.ToLower(el.Name.Local[len("position"):])
		d.float = append(d.float, d.axis+"-from="+clip(wml.Attr(el, "relativeFrom")))
	case nsDrawing + " posOffset", nsDrawing + " align":
		s, err := r.chars()
		v := clip(strings.TrimSpace(s))
		if el.Name.Local == "posOffset" {
			v = points(emu(s))
		}
		d.float = append(d.float, d.axis+"="+v)
		return err
	case nsDrawing + " wrapSquare", nsDrawing + " wrapTight", nsDrawing + " wrapThrough", nsDrawing + " wrapTopAndBottom", nsDrawing + " wrapNone":
		d.float = append(d.float, "wrap="+strings.ToLower(el.Name.Local[len("wrap"):]))
	case nsA + " graphicData":
		if uri := wml.Attr(el, "uri"); strings.HasSuffix(uri, "/chart") || strings.HasSuffix(uri, "/diagram") {
			r.counts.objects++
		}
	case nsPicture + " pic":
		// A picture that is all of its drawing stands in a:graphicData,
		// which stands in wp:inline or wp:anchor, in w:drawing.
		d.pics = append(d.pics, &picture{direct: r.x.Depth() == d.depth+4})
	case nsPicture + " cNvPr":
		if pic != nil {
			pic.Alt = wml.Attr(el, "descr")
		}
	case nsA + " blip":
		if pic != nil {
			r.target(pic, wml.Attr(el, "embed"), wml.Attr(el, "link"))
		}
	case nsA + " srcRect":
		if pic != nil {
			pic.Crop = crop(el)
		}
	case nsA + " ext":
		if pic != nil && pic.Width == 0 {
			pic.Width, pic.Height = emu(wml.Attr(el, "cx")), emu(wml.Attr(el, "cy"))
		}
	case nsVML + " shape", nsVML + " rect", nsVML + " image":
		if d.vml && d.width == 0 {
			d.width, d.height, d.float = vmlStyle(wml.Attr(el, "style"))
			d.alt = wml.Attr(el, "alt")
		}
	case nsVML + " imagedata":
		if d.vml && len(d.pics) == 0 {
			pic := &picture{direct: true}
			r.target(pic, wml.Attr(el, "id"), "")
			d.pics = append(d.pics, pic)
		}
	}
	return nil
}

// target sets where a picture is, from the relationship ID of a picture in
// the package or of one outside it.
func (r *reader) target(pic *picture, embed, link string) {
	id := embed
	if id == "" {
		id = link
	}
	if img, ok := r.cfg.Images[id]; ok {
		pic.Part, pic.Link = img.Part, img.Link
	}
}

// endDrawing adds the pictures of a drawing to the paragraph.
func (r *reader) endDrawing(p *para) {
	d := p.draw
	p.draw = nil
	if !r.shown(p) {
		return
	}
	float := strings.Join(d.float, " ")
	for _, pic := range d.pics {
		if pic.Part == "" && pic.Link == "" {
			r.counts.lostPictures++
			continue
		}
		img := pic.Image
		if pic.direct || d.vml {
			img.Width, img.Height, img.Alt = d.width, d.height, d.alt
		}
		img.Float = float
		if float != "" {
			r.counts.floatingPictures++
		}
		r.add(p, piece{Inline: model.Inline{Kind: model.Picture, Picture: &img}})
	}
}

// emu reads a length in EMU.
func emu(s string) int {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0
	}
	return int(min(max(n, 0), 1<<40))
}

func points(emu int) string {
	return strconv.FormatFloat(float64(emu)/emuPerPoint, 'f', -1, 64) + "pt"
}

// crop returns the crop of a:srcRect, in thousandths of a percent from each
// side, as percents.
func crop(el xml.StartElement) string {
	var parts []string
	any := false
	for _, side := range []string{"l", "t", "r", "b"} {
		n, _ := strconv.Atoi(wml.Attr(el, side))
		n = min(max(n, -1000000), 1000000)
		any = any || n != 0
		parts = append(parts, strconv.FormatFloat(float64(n)/1000, 'f', -1, 64)+"%")
	}
	if !any {
		return ""
	}
	return strings.Join(parts, " ")
}

// vmlStyle reads the size of a VML shape in EMU from its style, and where it
// stands when it floats.
func vmlStyle(style string) (width, height int, float []string) {
	absolute := false
	var place []string
	for _, d := range strings.Split(style, ";") {
		name, value, _ := strings.Cut(d, ":")
		name, value = strings.TrimSpace(strings.ToLower(name)), strings.TrimSpace(value)
		switch name {
		case "width":
			width = vmlLength(value)
		case "height":
			height = vmlLength(value)
		case "position":
			absolute = value == "absolute"
		case "margin-left", "margin-top":
			place = append(place, name+"="+points(vmlLength(value)))
		case "mso-position-horizontal", "mso-position-vertical", "mso-position-horizontal-relative", "mso-position-vertical-relative":
			place = append(place, name+"="+clip(value))
		}
	}
	if absolute {
		float = place
	}
	return width, height, float
}

// vmlLength reads a length of CSS in VML, in EMU. Without a unit it is in
// pixels.
func vmlLength(s string) int {
	scale := 0.75 // points to a pixel
	for unit, pt := range map[string]float64{"pt": 1, "in": 72, "cm": 72 / 2.54, "mm": 72 / 25.4, "pc": 12, "px": 0.75} {
		if n, ok := strings.CutSuffix(s, unit); ok {
			s, scale = n, pt
			break
		}
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || f != f || f < 0 {
		return 0
	}
	return int(min(f*scale, 1<<20) * emuPerPoint)
}

// clip keeps what a value from the file may hold in an attribute of the HTML:
// letters and digits, at most 40 of them.
func clip(s string) string {
	s = strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.' {
			return c
		}
		return -1
	}, s)
	return s[:min(len(s), 40)]
}
