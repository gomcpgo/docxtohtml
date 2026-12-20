// Package wml reads the formatting of a Word document: what w:rPr and w:pPr
// elements state, the styles, the theme, and the few settings that bear on
// them. It also works out the formatting that results where several of them
// speak about the same text.
package wml

import (
	"encoding/xml"
	"io"
	"strconv"
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/xmlstream"
)

// NS is the WordprocessingML namespace, in its Transitional form. The XML
// reader has already turned the Strict form into it.
const NS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"

// Tri is an on/off property that may be left unsaid.
type Tri int8

const (
	Unset Tri = iota
	On
	Off
)

// Opt is a number that may be left unsaid.
type Opt struct {
	V   int
	Set bool
}

// Bool turns the w:val attribute of an on/off element into a Tri. The element
// being there with no value means on (ECMA-376 Part 1, 17.17.4).
func Bool(el xml.StartElement) Tri { return onOff(el, "val", On) }

// onOff reads an on/off attribute, which is missing when it has no value.
func onOff(el xml.StartElement, name string, missing Tri) Tri {
	v, ok := find(el, name)
	if !ok {
		return missing
	}
	switch v {
	case "0", "false", "off":
		return Off
	}
	return On
}

func find(el xml.StartElement, local string) (string, bool) {
	for _, a := range el.Attr {
		if a.Name.Local == local {
			return a.Value, true
		}
	}
	return "", false
}

// Attr returns the attribute of an element with the given local name.
func Attr(el xml.StartElement, local string) string {
	v, _ := find(el, local)
	return v
}

// Val returns the w:val attribute of an element.
func Val(el xml.StartElement) string { return Attr(el, "val") }

// maxMeasure bounds every measure read, in whatever unit it has. The largest
// page Word allows is 31680 twips wide.
const maxMeasure = 1 << 20

// measure reads a measure in twips or in half-points: a whole number, or a
// number with a unit, which the Strict form allows (ECMA-376 Part 1, 22.9.2.15).
// perPoint is the number of units in a point.
func measure(s string, perPoint float64) Opt {
	s = strings.TrimSpace(s)
	scale := 1.0
	if len(s) > 2 {
		if pt, ok := map[string]float64{"pt": 1, "in": 72, "cm": 72 / 2.54, "mm": 72 / 25.4, "pc": 12, "pi": 12}[s[len(s)-2:]]; ok {
			s, scale = s[:len(s)-2], pt*perPoint
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f != f {
		return Opt{}
	}
	f = min(max(f*scale, -maxMeasure), maxMeasure)
	if f < 0 {
		return Opt{int(f - 0.5), true}
	}
	return Opt{int(f + 0.5), true}
}

func twips(el xml.StartElement, names ...string) Opt {
	for _, name := range names {
		if v, ok := find(el, name); ok {
			if n := measure(v, 20); n.Set {
				return n
			}
		}
	}
	return Opt{}
}

// Font is what w:rFonts says about one kind of script: a name, or a font of
// the theme, which wins when both are there.
type Font struct{ Name, Theme string }

// Color is a colour as written: a w:val of "auto" or six hexadecimal digits,
// and the colour of the theme it stands for, which wins.
type Color struct{ Val, Theme, Tint, Shade string }

func readColor(el xml.StartElement, val, theme, tint, shade string) Color {
	return Color{Attr(el, val), Attr(el, theme), Attr(el, tint), Attr(el, shade)}
}

// Shading is a w:shd: a pattern of Color on Fill.
type Shading struct {
	Pattern     string
	Color, Fill Color
}

func readShading(el xml.StartElement) Shading {
	return Shading{
		Pattern: Val(el),
		Color:   readColor(el, "color", "themeColor", "themeTint", "themeShade"),
		Fill:    readColor(el, "fill", "themeFill", "themeFillTint", "themeFillShade"),
	}
}

// Vertical alignment of a run.
const (
	VertUnset = iota
	VertBaseline
	VertSuperscript
	VertSubscript
)

// RunProps is the formatting that a w:rPr element states. What it does not
// state has its zero value.
type RunProps struct {
	Style string // w:rStyle: the ID of a character style

	Ascii, HAnsi, EastAsia, Complex Font
	Size, SizeCS                    Opt // in half-points
	Color                           Color
	Highlight                       string
	Shading                         Shading

	// These are toggles (ECMA-376 Part 1, 17.7.3).
	Bold, BoldCS, Italic, ItalicCS  Tri
	Caps, SmallCaps, Strike, Vanish Tri
	DStrike                         Tri // not a toggle
	RTL, CS                         Tri // the run is right-to-left, or complex-script text
	Underline                       string
	UnderlineColor                  Color
	Spacing                         Opt // between letters, in twips
	Position                        Opt // above the line, in half-points
	Vert                            int
	Lang, LangEastAsia, LangComplex string
}

// IsComplex reports whether the run takes its font, size, bold and italic
// from the properties for complex scripts.
func (p *RunProps) IsComplex() bool { return p.RTL == On || p.CS == On }

func pick[T comparable](v *T, base T) {
	var zero T
	if *v == zero {
		*v = base
	}
}

// inherit fills in what p leaves unsaid from base.
func (p *RunProps) inherit(base *RunProps) {
	pick(&p.Ascii, base.Ascii)
	pick(&p.HAnsi, base.HAnsi)
	pick(&p.EastAsia, base.EastAsia)
	pick(&p.Complex, base.Complex)
	pick(&p.Size, base.Size)
	pick(&p.SizeCS, base.SizeCS)
	pick(&p.Color, base.Color)
	pick(&p.Highlight, base.Highlight)
	pick(&p.Shading, base.Shading)
	for i, t := range p.toggles() {
		pick(t, *base.toggles()[i])
	}
	pick(&p.DStrike, base.DStrike)
	pick(&p.RTL, base.RTL)
	pick(&p.CS, base.CS)
	if p.Underline == "" {
		p.Underline, p.UnderlineColor = base.Underline, base.UnderlineColor
	}
	pick(&p.Spacing, base.Spacing)
	pick(&p.Position, base.Position)
	pick(&p.Vert, base.Vert)
	pick(&p.Lang, base.Lang)
	pick(&p.LangEastAsia, base.LangEastAsia)
	pick(&p.LangComplex, base.LangComplex)
}

// Over returns p with what it leaves unsaid from base.
func (p RunProps) Over(base *RunProps) RunProps {
	p.inherit(base)
	return p
}

func (p *RunProps) toggles() [8]*Tri {
	return [8]*Tri{&p.Bold, &p.BoldCS, &p.Italic, &p.ItalicCS, &p.Caps, &p.SmallCaps, &p.Strike, &p.Vanish}
}

// maxName bounds the names of fonts, styles and languages that are kept.
// Word allows 31 characters for a font and 253 for a style.
const maxName = 300

func clip(s string) string {
	if len(s) > maxName {
		return strings.ToValidUTF8(s[:maxName], "")
	}
	return s
}

// ReadRunProps reads a w:rPr element whose start tag has just been read.
func ReadRunProps(x *xmlstream.Reader) (RunProps, error) {
	var p RunProps
	err := Children(x, func(el xml.StartElement) error { return p.read(x, el) })
	return p, err
}

// read reads one property, whose start tag has just been read.
func (p *RunProps) read(x *xmlstream.Reader, el xml.StartElement) error {
	switch el.Name.Local {
	case "rStyle":
		p.Style = Val(el)
	case "rFonts":
		for slot, f := range map[string]*Font{"ascii": &p.Ascii, "hAnsi": &p.HAnsi, "eastAsia": &p.EastAsia, "cs": &p.Complex} {
			theme := slot + "Theme"
			if slot == "cs" {
				theme = "cstheme"
			}
			*f = Font{clip(strings.TrimSpace(Attr(el, slot))), Attr(el, theme)}
		}
	case "sz":
		p.Size = size(el)
	case "szCs":
		p.SizeCS = size(el)
	case "color":
		p.Color = readColor(el, "val", "themeColor", "themeTint", "themeShade")
	case "highlight":
		p.Highlight = Val(el)
	case "shd":
		p.Shading = readShading(el)
	case "b":
		p.Bold = Bool(el)
	case "bCs":
		p.BoldCS = Bool(el)
	case "i":
		p.Italic = Bool(el)
	case "iCs":
		p.ItalicCS = Bool(el)
	case "caps":
		p.Caps = Bool(el)
	case "smallCaps":
		p.SmallCaps = Bool(el)
	case "strike":
		p.Strike = Bool(el)
	case "dstrike":
		p.DStrike = Bool(el)
	case "vanish":
		p.Vanish = Bool(el)
	case "rtl":
		p.RTL = Bool(el)
	case "cs":
		p.CS = Bool(el)
	case "u":
		if p.Underline = Val(el); p.Underline == "" {
			p.Underline = "single"
		}
		p.UnderlineColor = readColor(el, "color", "themeColor", "themeTint", "themeShade")
	case "spacing":
		p.Spacing = measure(Val(el), 20)
	case "position":
		p.Position = measure(Val(el), 2)
	case "vertAlign":
		switch Val(el) {
		case "superscript":
			p.Vert = VertSuperscript
		case "subscript":
			p.Vert = VertSubscript
		default:
			p.Vert = VertBaseline
		}
	case "lang":
		p.Lang, p.LangEastAsia, p.LangComplex = clip(Val(el)), clip(Attr(el, "eastAsia")), clip(Attr(el, "bidi"))
	}
	return x.Skip()
}

// size reads a font size in half-points. Word allows 1 to 1638 points.
func size(el xml.StartElement) Opt {
	n := measure(Val(el), 2)
	if n.V < 1 {
		return Opt{}
	}
	n.V = min(n.V, 3276)
	return n
}

// Border is one side of a border.
type Border struct {
	Style string
	Size  int // in eighths of a point
	Space int // to the text, in points
	Color Color
}

// Shown reports whether there is a line to see.
func (b Border) Shown() bool { return b.Style != "" && b.Style != "nil" && b.Style != "none" }

// The sides of a paragraph's border.
const (
	Top = iota
	Start
	Bottom
	End
	Between
	sides
)

// Tab is a tab stop.
type Tab struct {
	Pos           int // in twips
	Align, Leader string
}

// NumPr is the numbering that a w:numPr element states.
type NumPr struct {
	ID, Level       int // an ID of 0 takes away the numbering of the style
	HasID, HasLevel bool
}

// ParaProps is what a w:pPr element states. What it does not state has its
// zero value.
type ParaProps struct {
	Style   string // w:pStyle: the ID of a paragraph style
	Outline int    // w:outlineLvl plus one: 1 to 9 for a heading, 10 for body text

	Bidi      Tri
	Align     string
	IndStart  Opt // in twips, as all measures here
	IndEnd    Opt
	FirstLine Opt // negative for a hanging indent

	Before, After         Opt
	BeforeAuto, AfterAuto Tri
	Line                  Opt // in twips, or in 240ths of a line when LineRule is "auto"
	LineRule              string
	Contextual            Tri

	KeepNext, KeepLines, PageBreakBefore, Widow Tri

	Borders [sides]Border
	Shading Shading
	Tabs    []Tab

	// MarkDeleted reports that the paragraph mark is a tracked deletion or
	// was moved away: with the change accepted, this paragraph runs on into
	// the next.
	MarkDeleted bool
	// Mark is the formatting of the paragraph mark.
	Mark RunProps
	// DropCap reports that the paragraph is a drop cap, which belongs to
	// the start of the next paragraph.
	DropCap bool
	// Num is the list that the paragraph says it is in.
	Num NumPr
	// Section is the section that ends with this paragraph, or nil.
	Section *Section
	// Changed reports that a tracked change of the formatting or of the
	// paragraph mark is recorded.
	Changed bool
}

// inherit fills in what p leaves unsaid from base. What a paragraph says
// about itself only, such as its mark, is not inherited.
func (p *ParaProps) inherit(base *ParaProps) {
	pick(&p.Outline, base.Outline)
	pick(&p.Bidi, base.Bidi)
	pick(&p.Align, base.Align)
	pick(&p.IndStart, base.IndStart)
	pick(&p.IndEnd, base.IndEnd)
	pick(&p.FirstLine, base.FirstLine)
	pick(&p.Before, base.Before)
	pick(&p.After, base.After)
	pick(&p.BeforeAuto, base.BeforeAuto)
	pick(&p.AfterAuto, base.AfterAuto)
	if !p.Line.Set {
		p.Line, p.LineRule = base.Line, base.LineRule
	}
	pick(&p.Contextual, base.Contextual)
	pick(&p.KeepNext, base.KeepNext)
	pick(&p.KeepLines, base.KeepLines)
	pick(&p.PageBreakBefore, base.PageBreakBefore)
	pick(&p.Widow, base.Widow)
	for i := range p.Borders {
		pick(&p.Borders[i], base.Borders[i])
	}
	pick(&p.Shading, base.Shading)
	p.Tabs = mergeTabs(p.Tabs, base.Tabs)
}

// maxTabs bounds the tab stops of a paragraph. Word allows 64.
const maxTabs = 64

// mergeTabs adds the tab stops of base to those of tabs, in order of their
// place. A stop of the kind "clear" takes away the one at its place.
func mergeTabs(tabs, base []Tab) []Tab {
	if len(base) == 0 {
		return tabs
	}
	if len(tabs) == 0 {
		return base
	}
	out := make([]Tab, 0, len(tabs)+len(base))
	for len(tabs) > 0 || len(base) > 0 {
		switch {
		case len(base) == 0 || len(tabs) > 0 && tabs[0].Pos <= base[0].Pos:
			if len(base) > 0 && base[0].Pos == tabs[0].Pos {
				base = base[1:]
			}
			out, tabs = append(out, tabs[0]), tabs[1:]
		default:
			out, base = append(out, base[0]), base[1:]
		}
	}
	return out[:min(len(out), maxTabs)]
}

// ReadParaProps reads a w:pPr element whose start tag has just been read.
func ReadParaProps(x *xmlstream.Reader) (ParaProps, error) {
	var p ParaProps
	err := Children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "pStyle":
			p.Style = Val(el)
		case "outlineLvl":
			if n := measure(Val(el), 1); n.Set && n.V >= 0 && n.V <= 9 {
				p.Outline = n.V + 1
			}
		case "bidi":
			p.Bidi = Bool(el)
		case "jc":
			p.Align = Val(el)
		case "ind":
			p.IndStart, p.IndEnd = twips(el, "start", "left"), twips(el, "end", "right")
			// A hanging indent wins over one of the first line
			// (ECMA-376 Part 1, 17.3.1.12).
			if h := twips(el, "hanging"); h.Set {
				p.FirstLine = Opt{-h.V, true}
			} else {
				p.FirstLine = twips(el, "firstLine")
			}
		case "spacing":
			p.Before, p.After = twips(el, "before"), twips(el, "after")
			p.BeforeAuto, p.AfterAuto = onOff(el, "beforeAutospacing", Unset), onOff(el, "afterAutospacing", Unset)
			if p.Line = twips(el, "line"); p.Line.Set {
				if p.LineRule = Attr(el, "lineRule"); p.LineRule == "" {
					p.LineRule = "auto"
				}
			}
		case "contextualSpacing":
			p.Contextual = Bool(el)
		case "keepNext":
			p.KeepNext = Bool(el)
		case "keepLines":
			p.KeepLines = Bool(el)
		case "pageBreakBefore":
			p.PageBreakBefore = Bool(el)
		case "widowControl":
			p.Widow = Bool(el)
		case "shd":
			p.Shading = readShading(el)
		case "pBdr":
			return Children(x, func(b xml.StartElement) error {
				if side, ok := map[string]int{"top": Top, "left": Start, "start": Start, "bottom": Bottom, "right": End, "end": End, "between": Between}[b.Name.Local]; ok {
					p.Borders[side] = readBorder(b)
				}
				return x.Skip()
			})
		case "tabs":
			return Children(x, func(t xml.StartElement) error {
				if pos := twips(t, "pos"); t.Name.Local == "tab" && pos.Set && len(p.Tabs) < maxTabs {
					stop := Tab{pos.V, Val(t), Attr(t, "leader")}
					// Word writes them in order. One out of order is put
					// where it belongs.
					i := len(p.Tabs)
					for i > 0 && p.Tabs[i-1].Pos > stop.Pos {
						i--
					}
					p.Tabs = append(p.Tabs[:i:i], append([]Tab{stop}, p.Tabs[i:]...)...)
				}
				return x.Skip()
			})
		case "framePr":
			d := Attr(el, "dropCap")
			p.DropCap = d == "drop" || d == "margin"
		case "numPr":
			return Children(x, func(n xml.StartElement) error {
				switch n.Name.Local {
				case "numId":
					p.Num.ID, p.Num.HasID = number(Val(n))
				case "ilvl":
					p.Num.Level, p.Num.HasLevel = number(Val(n))
				}
				return x.Skip()
			})
		case "sectPr":
			s, err := ReadSection(x)
			p.Section = &s
			return err
		case "pPrChange":
			p.Changed = true
		case "rPr":
			// The formatting of the paragraph mark.
			return Children(x, func(m xml.StartElement) error {
				switch m.Name.Local {
				case "del", "moveFrom":
					p.MarkDeleted, p.Changed = true, true
				case "ins", "moveTo":
					p.Changed = true
				default:
					return p.Mark.read(x, m)
				}
				return x.Skip()
			})
		}
		return x.Skip()
	})
	return p, err
}

func readBorder(el xml.StartElement) Border {
	b := Border{Style: Val(el), Color: readColor(el, "color", "themeColor", "themeTint", "themeShade")}
	b.Size = min(max(measure(Attr(el, "sz"), 8).V, 0), 96*8)
	b.Space = min(max(measure(Attr(el, "space"), 1).V, 0), 31)
	return b
}

// Children calls f for each child element in the WordprocessingML namespace
// of the element whose start tag was read last, then reads to its end. f must
// read or skip the child.
func Children(x *xmlstream.Reader, f func(xml.StartElement) error) error {
	depth := x.Depth()
	for {
		tok, err := x.Token()
		if err != nil {
			if err == io.EOF {
				return io.ErrUnexpectedEOF
			}
			return err
		}
		switch el := tok.(type) {
		case xml.EndElement:
			if x.Depth() < depth {
				return nil
			}
		case xml.StartElement:
			if el.Name.Space != NS {
				err = x.Skip()
			} else {
				err = f(el)
			}
			if err != nil {
				return err
			}
		}
	}
}
