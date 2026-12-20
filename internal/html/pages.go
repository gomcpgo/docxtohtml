package html

import (
	"slices"
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/model"
	"github.com/gomcpgo/docxtohtml/internal/wml"
)

// WarnColumns is the kind of the warning about text in columns.
const WarnColumns = "columns"

// WarnPageNumbers is the kind of the warning about page numbers that HTML
// does not have.
const WarnPageNumbers = "page-numbers"

// flow is sections of the document that are written in one place: in the
// body, or in a <section> with a page of its own.
type flow struct {
	blocks []model.Block
	page   *namedPage // nil for the pages of the first section
}

// namedPage is a page setup other than that of the first section.
type namedPage struct {
	name string
	page wml.Page
}

// sections works out the flows of the document. Sections with the setup of
// the first one are written in the body, each other setup has a name, and
// sections next to each other with the same setup are joined. A section that
// begins on a new page then begins after a page break.
func (w *writer) sections(doc *model.Document) {
	plain := doc.Sections[0].Page
	named := map[wml.Page]*namedPage{}
	start, columns, numbering := 0, 0, 0
	for _, s := range doc.Sections {
		blocks := doc.Blocks[start:s.End]
		start = s.End
		if s.Columns > 1 {
			columns++
		}
		if s.Numbering {
			numbering++
		}
		if len(blocks) == 0 {
			continue
		}
		var page *namedPage
		if s.Page != plain {
			if page = named[s.Page]; page == nil {
				page = &namedPage{page: s.Page}
				named[s.Page] = page
				w.pages = append(w.pages, page)
			}
		}
		if n := len(w.flows); n > 0 && w.flows[n-1].page == page {
			last := &w.flows[n-1]
			if !s.Continuous {
				blocks = slices.Concat([]model.Block{{}}, blocks)
			}
			last.blocks = slices.Concat(last.blocks, blocks)
			continue
		}
		w.flows = append(w.flows, flow{blocks: blocks, page: page})
	}
	w.plain = plain
	w.Log.Count(WarnColumns, "sections in columns were written in one column", columns)
	w.Log.Count(WarnPageNumbers, "sections whose page numbers start anew or are not in digits were numbered on in digits", numbering)
}

// namePages gives each named page its name: the orientation where that
// differs from the first section's, or else "page-setup".
func (w *writer) namePages() {
	for _, p := range w.pages {
		name := "page-setup"
		if wide := landscape(p.page); wide != landscape(w.plain) {
			name = map[bool]string{true: "landscape", false: "portrait"}[wide]
		}
		p.name = w.names.unique(name)
	}
}

func landscape(p wml.Page) bool { return p.Width.V > p.Height.V }

// pageRules writes the rules of the pages, or nothing when the first section
// has no setup and there are no other pages.
func (w *writer) pageRules(sb *strings.Builder) {
	if plain := pageDecls(w.plain); len(plain) > 0 {
		sb.WriteString("@page { " + css(plain) + " }\n")
	}
	for _, p := range w.pages {
		sb.WriteString("@page " + p.name + " { " + css(pageDecls(p.page)) + " }\n")
		sb.WriteString("section." + p.name + " { page: " + p.name + " }\n")
	}
}

// papers is the sizes of paper that CSS has a name for, in twips.
var papers = []struct {
	name          string
	width, height int
}{{"A5", 8391, 11906}, {"A4", 11906, 16838}, {"A3", 16838, 23811}, {"letter", 12240, 15840}, {"legal", 12240, 20160}}

// defaultDistance is the distance of headers and footers from the edge of the
// paper where HTML does not say, 1.25cm.
const defaultDistance = 708

// pageDecls returns what the rule of a page says. A paper that CSS has a name
// for is given by its name.
func pageDecls(p wml.Page) []decl {
	var decls []decl
	if p.Width.Set && p.Height.Set && p.Width.V > 0 && p.Height.V > 0 {
		size := points(p.Width.V, 20) + " " + points(p.Height.V, 20)
		near := func(a, b int) bool { return a-b <= 20 && b-a <= 20 }
		for _, paper := range papers {
			switch {
			case near(p.Width.V, paper.width) && near(p.Height.V, paper.height):
				size = paper.name
			case near(p.Width.V, paper.height) && near(p.Height.V, paper.width):
				size = paper.name + " landscape"
			}
		}
		decls = append(decls, decl{"size", size})
	}
	m := p.Margins
	switch {
	case !m[0].Set || !m[1].Set || !m[2].Set || !m[3].Set:
		for i, side := range []string{"top", "right", "bottom", "left"} {
			if m[i].Set {
				decls = append(decls, decl{"margin-" + side, points(m[i].V, 20)})
			}
		}
	case m[0] == m[2] && m[1] == m[3]:
		v := points(m[0].V, 20)
		if m[1] != m[0] {
			v += " " + points(m[1].V, 20)
		}
		decls = append(decls, decl{"margin", v})
	default:
		decls = append(decls, decl{"margin", points(m[0].V, 20) + " " + points(m[1].V, 20) + " " + points(m[2].V, 20) + " " + points(m[3].V, 20)})
	}
	if p.Header.Set && p.Header.V != defaultDistance {
		decls = append(decls, decl{"--header-distance", points(max(p.Header.V, 0), 20)})
	}
	if p.Footer.Set && p.Footer.V != defaultDistance {
		decls = append(decls, decl{"--footer-distance", points(max(p.Footer.V, 0), 20)})
	}
	return decls
}
