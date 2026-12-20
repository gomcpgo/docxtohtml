package html

import (
	"context"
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
	// shows is the headers and the footers that it shows.
	shows [2]model.Headers
}

// namedPage is a page setup other than that of the first section.
type namedPage struct {
	name string
	page wml.Page
}

// sections works out the flows of the document. Sections with the setup and
// the headers of the first one are written in the body. Each other setup has
// a name, and so has the setup of a section with headers of its own: in HTML
// a section without them shows those of the body, and in Word those of the
// section before it. Sections next to each other with the same setup and
// headers are joined, and a section that begins on a new page then begins
// after a page break. A continuous section with the setup of the one before it
// goes on in it.
func (w *writer) sections(doc *model.Document) {
	first := doc.Sections[0]
	plain := first.Page
	w.shows = [2]model.Headers{first.Header, first.Footer}
	// What a section without headers of its own shows: that of the body,
	// but for the first page, which is the first of the body only.
	base := w.shows
	base[0][1], base[1][1] = nil, nil
	w.addHeaders(w.shows, [2]bool{true, true})

	named := map[wml.Page]*namedPage{}
	start, columns, numbering := 0, 0, 0
	for i, s := range doc.Sections {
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
		// A section that says nothing of its page is taken to have the
		// first one's.
		if s.Page == (wml.Page{}) {
			s.Page = plain
		}
		shows := [2]model.Headers{s.Header, s.Footer}
		n := len(w.flows)
		switch {
		case i == 0:
			shows = base
		case n > 0 && s.Continuous && w.setup(w.flows[n-1]) == s.Page:
			shows = w.flows[n-1].shows
		}
		var page *namedPage
		if s.Page != plain || shows != base {
			if page = named[s.Page]; page == nil {
				page = &namedPage{page: s.Page}
				named[s.Page] = page
				w.pages = append(w.pages, page)
			}
		}
		if n > 0 && w.flows[n-1].page == page && w.flows[n-1].shows == shows {
			last := &w.flows[n-1]
			if !s.Continuous {
				blocks = slices.Concat([]model.Block{{}}, blocks)
			}
			last.blocks = slices.Concat(last.blocks, blocks)
			continue
		}
		w.flows = append(w.flows, flow{blocks: blocks, page: page, shows: shows})
		w.addHeaders(shows, w.own(shows))
	}
	w.plain = plain
	w.Log.Count(WarnColumns, "sections in columns were written in one column", columns)
	w.Log.Count(WarnPageNumbers, "sections whose page numbers start anew or are not in digits were numbered on in digits", numbering)
}

func (w *writer) setup(f flow) wml.Page {
	if f.page == nil {
		return w.plain
	}
	return f.page.page
}

// own reports for headers and for footers whether a section shows others
// than one without its own.
func (w *writer) own(shows [2]model.Headers) (own [2]bool) {
	for k := range shows {
		own[k] = shows[k] != model.Headers{w.shows[k][0], nil, w.shows[k][2]}
	}
	return own
}

// addHeaders keeps the headers and footers that are written, once each.
func (w *writer) addHeaders(shows [2]model.Headers, own [2]bool) {
	for k := range shows {
		for _, h := range shows[k] {
			if own[k] && h != nil && !slices.Contains(w.headers, h) {
				w.headers = append(w.headers, h)
			}
		}
	}
}

// writeHeaders writes the headers and footers of the body or of a section,
// where it has its own. One that a section has for most pages is written also
// where it is none, since without it the section would show the body's.
func (w *writer) writeHeaders(ctx context.Context, shows [2]model.Headers, own [2]bool, body bool) error {
	pad := w.top
	for k, tag := range []string{"header", "footer"} {
		if !own[k] {
			continue
		}
		for kind, h := range shows[k] {
			if h == nil && (kind > 0 || body) {
				continue
			}
			attrs := map[int]string{1: ` data-page="first"`, 2: ` data-page="even"`}[kind]
			w.body.WriteString(pad + "<" + tag + attrs + " hidden>")
			if h == nil || len(h.Blocks) == 0 {
				w.body.WriteString("</" + tag + ">\n")
				continue
			}
			w.body.WriteByte('\n')
			w.pad, w.top = pad+"  ", pad+"  "
			err := w.blocks(ctx, h.Blocks, false)
			w.pad, w.top = pad, pad
			if err != nil {
				return err
			}
			w.body.WriteString(pad + "</" + tag + ">\n")
		}
	}
	return nil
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
		decls := css(pageDecls(p.page))
		if decls != "" {
			decls += " "
		}
		sb.WriteString("@page " + p.name + " { " + decls + "}\n")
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
