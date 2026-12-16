package wml

import (
	"encoding/xml"
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/xmlstream"
)

// Style is one paragraph or character style.
type Style struct {
	ID, Name, Type string // Type is "paragraph" or "character"
	BasedOn        string
	Para           ParaProps
	Run            RunProps

	merged bool // Para and Run hold what the styles it is based on say too
}

// Styles is the style sheet of a document.
type Styles struct {
	Order []*Style // in the order of the file
	// Normal is the default paragraph style. It is never nil: a document
	// without one gets an empty one.
	Normal *Style

	byID map[string]*Style
	run  RunProps // the document defaults
	para ParaProps
}

// NewStyles returns the style sheet of a document that has none.
func NewStyles() *Styles {
	return &Styles{byID: map[string]*Style{}, Normal: &Style{Name: "Normal", Type: "paragraph"}}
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
			if st.Type != "paragraph" && st.Type != "character" {
				return x.Skip()
			}
			err := readStyle(x, st)
			if _, dup := s.byID[st.ID]; !dup {
				s.byID[st.ID] = st
				s.Order = append(s.Order, st)
				if st.Type == "paragraph" && !found && onOff(el, "default", Off) == On {
					s.Normal, found = st, true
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
	for _, base := range chain[1:] {
		st.Para.inherit(&base.Para)
		st.Run.inherit(&base.Run)
	}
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
	p.inherit(&s.Paragraph(p.Style).Para)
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
