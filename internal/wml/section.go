package wml

import (
	"encoding/xml"
	"slices"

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
	// Headers and Footers are the relationship IDs of the parts that the
	// section names for each kind of page, in the order of PageKinds, or "".
	Headers, Footers [3]string
	// TitlePage reports that the first page has headers of its own.
	TitlePage bool
}

// PageKinds is the kinds of pages that headers and footers are for.
var PageKinds = [3]string{"default", "first", "even"}

// Page is the setup of the pages of a section, in twips. What the file does
// not say is not Set.
type Page struct {
	Width, Height Opt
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
		case "headerReference", "footerReference":
			refs := &s.Headers
			if el.Name.Local == "footerReference" {
				refs = &s.Footers
			}
			kind := Attr(el, "type")
			if kind == "odd" { // as some programs write the default
				kind = "default"
			}
			if i := slices.Index(PageKinds[:], kind); i >= 0 {
				refs[i] = Attr(el, "id")
			}
		case "titlePg":
			s.TitlePage = onOff(el, "val", On) == On
		case "pgNumType":
			_, start := find(el, "start")
			format := Attr(el, "fmt")
			s.Numbering = start || format != "" && format != "decimal"
		}
		return x.Skip()
	})
	return s, err
}
