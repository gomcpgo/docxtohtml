package wml

import (
	"encoding/xml"

	"github.com/gomcpgo/docxtohtml/internal/xmlstream"
)

// Section is what w:sectPr says of a section: how it begins, and the page
// setup of its pages.
type Section struct {
	// Continuous reports that the section goes on on the page of the one
	// before it.
	Continuous bool
	Page       Page
	// Columns is the number of columns of text, 0 or 1 for one.
	Columns int
	// Numbering reports that the page numbers start anew or are not in
	// digits.
	Numbering bool
}

// Page is the setup of the pages of a section, in twips. What the file does
// not say is not Set.
type Page struct {
	Width, Height Opt
	Landscape     bool
	// Margins is the top, right, bottom and left margin, as on paper and not
	// as start and end.
	Margins        [4]Opt
	Header, Footer Opt
}

// ReadSection reads a w:sectPr.
func ReadSection(x *xmlstream.Reader) (Section, error) {
	var s Section
	err := Children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "type":
			s.Continuous = Val(el) == "continuous"
		case "pgSz":
			s.Page.Width, s.Page.Height = twips(el, "w"), twips(el, "h")
			s.Page.Landscape = Attr(el, "orient") == "landscape"
		case "pgMar":
			for i, side := range []string{"top", "right", "bottom", "left"} {
				// A negative top or bottom margin is one that the header or
				// footer does not push the text away from.
				if m := twips(el, side); m.Set {
					m.V = max(m.V, -m.V)
					s.Page.Margins[i] = m
				}
			}
			s.Page.Header, s.Page.Footer = twips(el, "header"), twips(el, "footer")
		case "cols":
			if n, ok := number(Attr(el, "num")); ok {
				s.Columns = n
			}
		case "pgNumType":
			_, start := find(el, "start")
			format := Attr(el, "fmt")
			s.Numbering = start || format != "" && format != "decimal"
		}
		return x.Skip()
	})
	return s, err
}
