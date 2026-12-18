package wml

import (
	"encoding/xml"
	"strconv"
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/xmlstream"
)

// Style is one paragraph or character style.
type Style struct {
	ID, Name, Type string // Type is "paragraph", "character" or "table"
	BasedOn        string
	Para           ParaProps
	Run            RunProps
	Table          TableProps

	merged bool // Para and Run hold what the styles it is based on say too
	// plain is the indents without those of the list that the style is in.
	plain [2]Opt
}

// Styles is the style sheet of a document.
type Styles struct {
	Order []*Style // in the order of the file
	// Normal is the default paragraph style. It is never nil: a document
	// without one gets an empty one.
	Normal *Style

	byID  map[string]*Style
	table *Style   // the default table style, or nil
	run   RunProps // the document defaults
	para  ParaProps

	numbering *Numbering
}

// SetNumbering gives the styles the lists that some of them belong to. It
// has to come before anything is asked of them.
func (s *Styles) SetNumbering(n *Numbering) { s.numbering = n }

// NewStyles returns the style sheet of a document that has none.
func NewStyles() *Styles {
	return &Styles{byID: map[string]*Style{}, numbering: NoNumbering(), Normal: &Style{Name: "Normal", Type: "paragraph"}}
}

// ReadStyles reads the styles part. On an error it returns the styles read
// before it, which are still usable.
func ReadStyles(x *xmlstream.Reader) (*Styles, error) {
	s := NewStyles()
	if err := root(x); err != nil {
		return s, err
	}
	found := false
	err := Children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "docDefaults":
			return Children(x, func(el xml.StartElement) error {
				// w:rPrDefault and w:pPrDefault, each around its properties.
				return Children(x, func(el xml.StartElement) (err error) {
					switch el.Name.Local {
					case "rPr":
						s.run, err = ReadRunProps(x)
					case "pPr":
						s.para, err = ReadParaProps(x)
					default:
						err = x.Skip()
					}
					return err
				})
			})
		case "style":
			st := &Style{ID: Attr(el, "styleId"), Type: Attr(el, "type")}
			if st.Type == "" {
				st.Type = "paragraph"
			}
			if st.Type != "paragraph" && st.Type != "character" && st.Type != "numbering" && st.Type != "table" {
				return x.Skip()
			}
			err := readStyle(x, st)
			if _, dup := s.byID[st.ID]; !dup {
				s.byID[st.ID] = st
				if st.Type == "paragraph" || st.Type == "character" {
					s.Order = append(s.Order, st)
				}
				switch def := onOff(el, "default", Off) == On; {
				case st.Type == "paragraph" && !found && def:
					s.Normal, found = st, true
				case st.Type == "table" && s.table == nil && def:
					s.table = st
				}
			}
			return err
		}
		return x.Skip()
	})
	return s, err
}

func readStyle(x *xmlstream.Reader, st *Style) error {
	err := Children(x, func(el xml.StartElement) (err error) {
		switch el.Name.Local {
		case "name":
			st.Name = clip(strings.TrimSpace(Val(el)))
		case "basedOn":
			st.BasedOn = Val(el)
		case "pPr":
			st.Para, err = ReadParaProps(x)
			return err
		case "rPr":
			st.Run, err = ReadRunProps(x)
			return err
		case "tblPr":
			st.Table, err = ReadTableProps(x)
			return err
		}
		return x.Skip()
	})
	if n := st.Heading(); n != 0 && st.Para.Outline == 0 {
		// The built-in heading styles have their level by their name, which
		// is the same in every language, unlike their ID.
		st.Para.Outline = n
	}
	return err
}

// Heading returns N for a paragraph style with the built-in name
// "heading N", and 0 for any other.
func (st *Style) Heading() int {
	rest, ok := strings.CutPrefix(strings.ToLower(st.Name), "heading ")
	if ok && st.Type == "paragraph" && len(rest) == 1 && rest[0] >= '1' && rest[0] <= '9' {
		return int(rest[0] - '0')
	}
	return 0
}

// maxChain bounds how far a chain of w:basedOn is followed, which also ends
// a chain that loops.
const maxChain = 32

// merge completes a style with what the styles it is based on say. The
// nearest one that speaks wins, also for toggle properties.
func (s *Styles) merge(st *Style) {
	if st.merged {
		return
	}
	// The whole chain is read before anything is merged, so that a chain
	// that loops gives every style in it the same treatment.
	chain := []*Style{st}
	for base := s.Base(st); base != nil && len(chain) < maxChain; base = s.Base(base) {
		chain = append(chain, base)
		if base.merged {
			break
		}
	}
	st.merged = true
	// The indents of a list come after those of the style that puts its
	// paragraphs in the list, and before those of the styles it is based on.
	own := st.Para
	st.plain = [2]Opt{own.IndStart, own.FirstLine}
	num := s.NumPr(st.ID)
	if own.Num.HasID || own.Num.HasLevel {
		st.Para.indent(s.numbering.Level(num, s))
	}
	for _, base := range chain[1:] {
		if !base.merged && (base.Para.Num.HasID || base.Para.Num.HasLevel) {
			para := base.Para
			para.indent(s.numbering.Level(s.NumPr(base.ID), s))
			st.Para.inherit(&para)
			pick(&st.plain[0], base.Para.IndStart)
			pick(&st.plain[1], base.Para.FirstLine)
		} else {
			st.Para.inherit(&base.Para)
			if base.merged {
				pick(&st.plain[0], base.plain[0])
				pick(&st.plain[1], base.plain[1])
			} else {
				pick(&st.plain[0], base.Para.IndStart)
				pick(&st.plain[1], base.Para.FirstLine)
			}
		}
		st.Run.inherit(&base.Run)
	}
}

// NumPr returns the numbering a style gives its paragraphs: the nearest
// numbering instance and level stated along its chain of w:basedOn.
func (s *Styles) NumPr(id string) NumPr {
	var n NumPr
	st := s.byID[id]
	for i := 0; st != nil && i < maxChain && (!n.HasID || !n.HasLevel); i++ {
		if p := st.Para.Num; !n.HasID && p.HasID {
			n.ID, n.HasID = p.ID, true
		}
		if p := st.Para.Num; !n.HasLevel && p.HasLevel {
			n.Level, n.HasLevel = p.Level, true
		}
		st = s.Base(st)
	}
	return n
}

// Numbering returns the numbering of a paragraph, from its own properties or
// else from its style, and whether it is that of the style.
func (s *Styles) Numbering(p *ParaProps) (n NumPr, fromStyle bool) {
	style := s.NumPr(s.Paragraph(p.Style).ID)
	n = p.Num
	if !n.HasID {
		n.ID, n.HasID = style.ID, style.HasID
		if !n.HasLevel {
			n.Level, n.HasLevel = style.Level, style.HasLevel
		}
	}
	return n, n.ID == style.ID && n.Level == style.Level
}

// Derive returns a new style that looks like st, for paragraphs of which
// something else is true that only a style can say.
func (s *Styles) Derive(st *Style, name string) *Style {
	out := *st
	out.Name, out.BasedOn = name, st.ID
	for i := 1; s.byID[out.ID] != nil || out.ID == ""; i++ {
		out.ID = st.ID + "-" + strconv.Itoa(i)
	}
	s.byID[out.ID] = &out
	s.Order = append(s.Order, &out)
	return &out
}

// Base returns the style that a style is based on, or nil.
func (s *Styles) Base(st *Style) *Style {
	if b := s.byID[st.BasedOn]; b != nil && b.Type == st.Type && st.BasedOn != "" {
		return b
	}
	return nil
}

// Paragraph returns the paragraph style with the given ID, or Normal when the
// ID is empty or unknown.
func (s *Styles) Paragraph(id string) *Style {
	st := s.byID[id]
	if st == nil || st.Type != "paragraph" || id == "" {
		st = s.Normal
	}
	s.merge(st)
	return st
}

// Table returns what the table style with the given ID says of its tables,
// with what the styles it is based on say. An ID that is empty or unknown is
// the default table style.
func (s *Styles) Table(id string) TableProps {
	st := s.byID[id]
	if st == nil || st.Type != "table" || id == "" {
		st = s.table
	}
	var p TableProps
	for i := 0; st != nil && i < maxChain; i++ {
		p.Inherit(&st.Table)
		st = s.Base(st)
	}
	return p
}

// Character returns the character style with the given ID, or nil.
func (s *Styles) Character(id string) *Style {
	st := s.byID[id]
	if st == nil || st.Type != "character" || id == "" {
		return nil
	}
	s.merge(st)
	return st
}

// ResolvePara works out the properties of a paragraph from its own, its
// style's and the document defaults.
func (s *Styles) ResolvePara(p ParaProps) ParaProps {
	st := s.Paragraph(p.Style)
	base := st.Para
	switch num, fromStyle := s.Numbering(&p); {
	case num.HasID && num.ID == 0:
		base.IndStart, base.FirstLine = st.plain[0], st.plain[1]
	case !fromStyle:
		p.indent(s.numbering.Level(num, s))
	}
	p.inherit(&base)
	p.inherit(&s.para)
	return p
}

// ResolveRun works out the formatting of a run from its own properties, its
// character style, its paragraph's style and the document defaults.
//
// Bold, italic and some others are toggles (ECMA-376 Part 1, 17.7.3): direct
// formatting states the result outright, but a paragraph style and a
// character style that both turn one on cancel out. This is why text in the
// Strong style inside a bold heading is not bold in Word. The document
// defaults apply when no style speaks. The toggles of the result are On or
// Off, never Unset.
func (s *Styles) ResolveRun(para *Style, run RunProps) RunProps {
	out := run
	char := &RunProps{}
	if st := s.Character(run.Style); st != nil {
		char = &st.Run
	}
	s.merge(para)
	direct, fromChar, fromPara, defaults := run.toggles(), char.toggles(), para.Run.toggles(), s.run.toggles()
	for i, t := range out.toggles() {
		switch {
		case *direct[i] != Unset:
		case *fromChar[i] != Unset || *fromPara[i] != Unset:
			*t = Off
			if (*fromChar[i] == On) != (*fromPara[i] == On) {
				*t = On
			}
		case *defaults[i] == On:
			*t = On
		default:
			*t = Off
		}
	}
	out.inherit(char)
	out.inherit(&para.Run)
	out.inherit(&s.run)
	return out
}

// SetIndent gives a style other indents.
func (st *Style) SetIndent(start, firstLine int) {
	st.Para.IndStart, st.Para.FirstLine = Opt{start, true}, Opt{firstLine, true}
	st.plain = [2]Opt{st.Para.IndStart, st.Para.FirstLine}
}
