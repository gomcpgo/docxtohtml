// Package html writes the model as a complete HTML file.
//
// The look of the named styles is in rules in the head, and an element has
// only what differs from the rules that apply to it. Both come from the same
// place: the formatting that a piece of text ends up with is turned into a
// look, a set of CSS values, and what is written is the difference between
// that look and the one the text would have anyway.
package html

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/gomcpgo/docxtohtml/internal/diag"
	"github.com/gomcpgo/docxtohtml/internal/model"
	"github.com/gomcpgo/docxtohtml/internal/wml"
)

// WarnBookmark is the kind of the warning about links that lead nowhere.
const WarnBookmark = "bookmark"

// WarnNumber is the kind of the warning about numbers that CSS cannot count.
const WarnNumber = "number"

// Meta is the document properties.
type Meta struct {
	Title, Author, Subject, Keywords, Description, ModifiedBy string
	Created, Modified                                         time.Time
}

// Config is what the writer needs besides the document.
type Config struct {
	Meta   Meta
	Styles *wml.Styles
	Theme  *wml.Theme
	// Fonts is what the document says of its fonts, by their names in lower
	// case.
	Fonts map[string]wml.FontInfo
	// Mode is the version of Word whose layout the document asks for, or 0.
	Mode int
	// MaxBytes caps the size of the HTML.
	MaxBytes int64
	Log      *diag.Log
}

type writer struct {
	Config
	normal    *wml.RunProps // the formatting of text in the style Normal
	eastAsian bool          // the document has East Asian text
	lang, dir string        // of the document

	styles    map[*wml.Style]*style
	looks     map[lookKey]look
	linkStyle *style // the character style of links, when one uses it

	wanted    map[string]bool             // bookmarks that links lead to, in lower case
	ids       map[string]string           // the id that stands for each bookmark, in lower case
	paraIDs   map[*model.Paragraph]string // the ids of paragraphs
	inlineIDs map[*model.Inline]string    // and of pieces of text
	missing   int                         // links to bookmarks that are not there

	links, marks, breaks bool             // the document has links, highlights, page breaks
	tables, borderless   bool             // and tables, of which some have no lines
	pad                  string           // in front of each line of the body, in a table's cells
	top                  string           // in front of the blocks that are not in a table
	figures              bool             // a picture alone in a paragraph is a figure here
	captioned            *model.Paragraph // the paragraph of the last figure with a caption
	cells                look             // that the rule gives every cell
	tableLooks           map[*model.Table]*tableLook
	tableClasses         map[string]*tableClass // by the ID of the style
	classOrder           []*tableClass
	inCell               *textRule // what the rules give paragraphs in the cell being written, or nil
	names                namer     // the classes

	// Lists, see plan.go.
	defs       map[*[wml.Levels]wml.Level]*listDef
	defOrder   []*listDef
	step       int                             // the indent of lists without a class, in twips
	outline    *listDef                        // the list whose numbers belong to styles, or nil
	numbers    map[*wml.Style]int              // the level of the number of a style, from 1
	items      map[*model.Paragraph]*item      // the paragraphs in lists
	wordStyles map[*model.Paragraph]*wml.Style // the styles of paragraphs that were given another
	schemes    []*listDef                      // the lists that have a class, once for each
	starts     map[start]bool
	checks     bool // there are lists with boxes to tick
	checkLeft  int
	texts      int        // numbers written as text
	open       []openItem // the lists that are open while writing
	itemLook   look       // what the paragraphs of items have, where Normal has something else
	itemProps  []prop     // the properties in which it differs
	listTop    int        // the space around the outermost lists, in twips
	listBottom int
	rule       *model.Paragraph // what a line across the page looks like, or nil

	// Pages, see pages.go.
	flows   []flow
	pages   []*namedPage
	plain   wml.Page         // of the first section
	shows   [2]model.Headers // the headers and footers of the body
	headers []*model.Header  // that are written

	body strings.Builder
}

// style is a paragraph or character style that the document uses.
type style struct {
	*wml.Style
	run   *wml.RunProps // of its text
	class string        // "" when it is the rule of an element only
	// look is the look of a paragraph in the style and of its text, or the
	// rule of a character style.
	look look
	tags [7]bool // the elements its paragraphs are: p and h1 to h6

	// complex says that its rule is written for complex scripts, since most
	// of its text is in them.
	complex             bool
	chars, complexChars int
	// uneven says that some text has another underline or strike than the
	// style. A browser draws those of a paragraph through all of its text,
	// so they are then written on the text and not in the rule.
	uneven bool
}

type lookKey struct {
	format *wml.RunProps
	style  *style
	script script
}

// script says which kinds of characters a text has.
type script struct{ eastAsian, other bool }

// Write returns the document as HTML.
func Write(ctx context.Context, doc *model.Document, cfg Config) (string, error) {
	normal := cfg.Styles.ResolveRun(cfg.Styles.Normal, wml.RunProps{}, nil)
	w := &writer{Config: cfg, normal: &normal,
		styles: map[*wml.Style]*style{}, looks: map[lookKey]look{}, wanted: map[string]bool{},
		ids: map[string]string{}, paraIDs: map[*model.Paragraph]string{}, inlineIDs: map[*model.Inline]string{},
		tableLooks: map[*model.Table]*tableLook{}, tableClasses: map[string]*tableClass{}, names: namer{}}
	w.sections(doc)
	// The headers and footers are written like the body.
	all := &model.Document{Blocks: doc.Blocks}
	for _, h := range w.headers {
		all.Blocks = slices.Concat(all.Blocks, []model.Block{{}}, h.Blocks)
	}
	w.eastAsian = hasEastAsian(all)
	w.plan(all)
	w.survey(all)
	w.nameBookmarks(all)
	w.nameStyles()
	w.namePages()
	w.styleLists(all)
	w.findRule(all)
	w.cells = cellRule(w.Styles.Table("").Table)
	w.styleTables(all.Blocks)
	w.decideClasses()

	if err := w.writeHeaders(ctx, w.shows, [2]bool{true, true}, true); err != nil {
		return "", err
	}

	for _, p := range w.flows {
		if p.page != nil {
			w.body.WriteString("<section" + attribute("class", p.page.name) + ">\n")
			w.pad, w.top = "  ", "  "
			if err := w.writeHeaders(ctx, p.shows, w.own(p.shows), false); err != nil {
				return "", err
			}
		}
		w.figures = true
		err := w.blocks(ctx, p.blocks, false)
		w.figures = false
		if err != nil {
			return "", err
		}
		if p.page != nil {
			w.body.WriteString("</section>\n")
			w.pad, w.top = "", ""
		}
	}
	w.Log.Count(WarnBookmark, "links to places that are not in the document were written as plain text", w.missing)
	out := w.head() + w.body.String() + "</body>\n</html>\n"
	if int64(len(out)) > w.MaxBytes {
		return "", w.tooLarge()
	}
	return out, nil
}

// around returns what is around the paragraph at i that bears on its look.
// The first paragraph of a cell is the first of what it stands in, and the
// last the last.
func (w *writer) around(blocks []model.Block, i int) place {
	para := blocks[i].Para
	at := place{first: i == 0, last: i == len(blocks)-1}
	if i > 0 && blocks[i-1].Para != nil {
		prev := blocks[i-1].Para
		at.stylePrev, at.boxPrev = w.wordStyle(prev) == w.wordStyle(para), joined(prev, para)
		_, after := spacing(&prev.Props, place{styleNext: at.stylePrev})
		at.above = after.V
	}
	if i+1 < len(blocks) && blocks[i+1].Para != nil {
		next := blocks[i+1].Para
		at.styleNext, at.boxNext = w.wordStyle(next) == w.wordStyle(para), joined(para, next)
	}
	return at
}

func (w *writer) tooLarge() error {
	return &diag.LimitError{What: "size of the HTML", Limit: w.MaxBytes}
}

// joined reports whether Word draws two paragraphs in one box: they have the
// same borders or shading, and the same indents.
func joined(a, b *model.Paragraph) bool {
	p, q := &a.Props, &b.Props
	boxed := p.Shading != (wml.Shading{})
	for _, side := range p.Borders {
		boxed = boxed || side.Shown()
	}
	return boxed && p.Borders == q.Borders && p.Shading == q.Shading && q.PageBreakBefore != wml.On &&
		p.IndStart.V == q.IndStart.V && p.IndEnd.V == q.IndEnd.V && min(p.FirstLine.V, 0) == min(q.FirstLine.V, 0)
}

// survey goes through the document for what has to be known before anything
// is written: the styles in use, the main language and direction, and the
// bookmarks that links lead to.
func (w *writer) survey(doc *model.Document) {
	langs := map[string]int{}
	rtl := 0
	w.use(w.Styles.Normal)
	for p := range model.Paragraphs(doc.Blocks) {
		if p == nil {
			continue
		}
		st := w.use(p.Style)
		st.tags[level(p)] = true
		if p.Props.Bidi == wml.On {
			rtl++
		} else {
			rtl--
		}
		for i := range p.Inlines {
			in := &p.Inlines[i]
			if in.Kind != model.Text {
				continue
			}
			if in.Link != (model.Link{}) {
				w.links = true
				w.wanted[strings.ToLower(in.Link.Bookmark)] = true
			}
			if w.underline(in.Format) != w.underline(st.run) || strike(in.Format) != strike(st.run) {
				st.uneven = true
			}
			if l := langOf(in); l != "" {
				langs[l] += len(in.Text)
			}
			st.count(in)
			if c := w.Styles.Character(in.Format.Style); c != nil {
				char := w.use(c)
				char.count(in)
				if in.Link != (model.Link{}) && strings.EqualFold(c.Name, "hyperlink") {
					w.linkStyle = char
				}
			}
		}
	}
	w.dir = "ltr"
	if rtl > 0 {
		w.dir = "rtl"
	}
	for l, n := range langs {
		if best := langs[w.lang]; n > best || n == best && l < w.lang {
			w.lang = l
		}
	}
	if w.lang == "" && plainLang(w.normal.Lang) {
		w.lang = w.normal.Lang
	}
}

func hasEastAsian(doc *model.Document) bool {
	for p := range model.Paragraphs(doc.Blocks) {
		if p == nil {
			continue
		}
		for i := range p.Inlines {
			if scriptOf(p.Inlines[i].Text).eastAsian {
				return true
			}
		}
	}
	return false
}

func (s *style) count(in *model.Inline) {
	s.chars += len(in.Text)
	if in.Format.IsComplex() {
		s.complexChars += len(in.Text)
	}
}

// nameBookmarks gives an id to every paragraph and piece of text that a
// bookmark starts at. One at the start of a paragraph is the paragraph's.
func (w *writer) nameBookmarks(doc *model.Document) {
	names := namer{}
	for p := range model.Paragraphs(doc.Blocks) {
		if p == nil {
			continue
		}
		var own []string
		for i := range p.Inlines {
			in := &p.Inlines[i]
			if i == 0 || in.Kind != model.Text {
				own = append(own, in.Marks...)
			} else if id := w.nameBookmark(names, in.Marks); id != "" {
				w.inlineIDs[in] = id
			}
		}
		if id := w.nameBookmark(names, append(own, p.Marks...)); id != "" {
			w.paraIDs[p] = id
		}
	}
}

// nameBookmark returns the one id for the bookmarks that start at a place, or
// "". Word adds bookmarks of its own, whose names start with an underscore.
// Those are kept only where a link leads to them.
func (w *writer) nameBookmark(names namer, marks []string) string {
	id := ""
	for _, m := range marks {
		key := strings.ToLower(m)
		if w.ids[key] != "" || m[0] == '_' && !w.wanted[key] {
			continue
		}
		if id == "" {
			id = names.id(m)
		}
		w.ids[key] = id
	}
	return id
}

// use returns what is kept of a style, which the document then uses.
func (w *writer) use(st *wml.Style) *style {
	s := w.styles[st]
	if s == nil {
		s = &style{Style: st, run: &st.Run}
		if st.Type == "paragraph" {
			run := w.Styles.ResolveRun(st, wml.RunProps{}, nil)
			s.run = &run
		}
		w.styles[st] = s
	}
	return s
}

// used returns the styles in use in the order of the file.
func (w *writer) used() []*style {
	var out []*style
	if w.Styles.Normal.ID == "" {
		out = append(out, w.styles[w.Styles.Normal]) // not in the file
	}
	for _, st := range w.Styles.Order {
		if s := w.styles[st]; s != nil && st.ID != "" {
			out = append(out, s)
		}
	}
	return out
}

// level returns the level of a paragraph that is a heading HTML has an
// element for, or 0.
func level(p *model.Paragraph) int {
	if n := p.Props.Outline; n <= 6 {
		return n
	}
	return 0
}

// nameStyles works out the class and the look of every style in use.
func (w *writer) nameStyles() {
	names := w.names
	for _, s := range w.used() {
		s.complex = s.complexChars*2 > s.chars || s.chars == 0 && s.run.IsComplex()
		if w.needsClass(s) {
			s.class = names.class(s.Name)
		}
		if s.Type == "character" {
			s.look = w.characterLook(s.run, s.complex)
			continue
		}
		props := w.Styles.ResolvePara(wml.ParaProps{Style: s.ID}, nil)
		s.look = w.textLook(s.run, s.complex)
		w.paraLook(&s.look, &props, s, fontHeight(s.run, s.complex), place{})
		// The colour behind the text of a paragraph is written on the text.
		// In the rule it would be that of the paragraph.
		s.look[textBackground] = ""
		if s.uneven {
			s.look[textDecoration] = ""
		}
		if n := w.numbers[s.Style]; n > 0 {
			s.look[styleNumber] = w.outline.numberValue(n - 1)
		}
	}
}

// needsClass reports whether a style is written as a class, and not only as
// the rule of an element.
func (w *writer) needsClass(s *style) bool {
	if s.Type == "character" {
		return s != w.linkStyle // which is the rule for a
	}
	for n, used := range s.tags {
		if used && !w.owns(s, n) {
			return true
		}
	}
	return false
}

// owns reports whether the rule of an element, p or a heading, is the style's.
func (w *writer) owns(s *style, tag int) bool {
	if s.Style == w.Styles.Normal {
		return tag == 0
	}
	return tag != 0 && s.Heading() == tag
}

func tagName(level int) string {
	if level == 0 {
		return "p"
	}
	return "h" + string(rune('0'+level))
}

// langOf returns the language of a piece of text, or "" when it has no
// letters or its language is not known.
func langOf(in *model.Inline) string {
	if !strings.ContainsFunc(in.Text, unicode.IsLetter) {
		return ""
	}
	l := in.Format.Lang
	if in.Format.IsComplex() {
		l = in.Format.LangComplex
	} else if scriptOf(in.Text).eastAsian {
		l = in.Format.LangEastAsia
	}
	if !plainLang(l) {
		return ""
	}
	return l
}

func scriptOf(s string) script {
	var out script
	for _, c := range s {
		if c >= 0x1100 && (c <= 0x11FF || c >= 0x2E80 && c <= 0x9FFF || c >= 0xA960 && c <= 0xA97F || c >= 0xAC00 && c <= 0xD7FF ||
			c >= 0xF900 && c <= 0xFAFF || c >= 0xFE30 && c <= 0xFE4F || c >= 0xFF00 && c <= 0xFFEF || c >= 0x20000 && c <= 0x3FFFF) {
			out.eastAsian = true
		} else if c != ' ' {
			out.other = true
		}
	}
	return out
}

// head returns the file up to the start of the body's content.
func (w *writer) head() string {
	var sb strings.Builder
	sb.WriteString("<!DOCTYPE html>\n<html" + attribute("lang", w.lang))
	if w.dir == "rtl" {
		sb.WriteString(` dir="rtl"`)
	}
	sb.WriteString(">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"generator\" content=\"docxtohtml\">\n<meta name=\"dialect\" content=\"1\">\n")
	m := &w.Meta
	sb.WriteString("<title>" + escape(m.Title) + "</title>\n")
	date := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Format(time.RFC3339)
	}
	for _, v := range [][2]string{{"author", m.Author}, {"subject", m.Subject}, {"keywords", m.Keywords}, {"description", m.Description},
		{"created", date(m.Created)}, {"modified", date(m.Modified)}, {"last-modified-by", m.ModifiedBy}} {
		if v[1] != "" {
			sb.WriteString(`<meta name="` + v[0] + `"` + attribute("content", v[1]) + ">\n")
		}
	}
	var page strings.Builder
	w.pageRules(&page)
	if w.breaks {
		page.WriteString(".page-break { break-after: page }\n")
	}
	if page.Len() > 0 {
		sb.WriteString("<style data-part=\"page\">\n" + page.String() + "</style>\n")
	}
	sb.WriteString("<style data-part=\"styles\">\n")
	w.rules(&sb)
	sb.WriteString("</style>\n")
	w.listRules(&sb)
	sb.WriteString("</head>\n<body>\n")
	return sb.String()
}

// rules writes the rules of the styles: Normal first, which all others start
// from, then the headings, then the classes.
func (w *writer) rules(sb *strings.Builder) {
	rule := func(selector string, decls []decl) {
		if len(decls) > 0 {
			sb.WriteString(selector + " { " + css(decls) + " }\n")
		}
	}
	base := &w.styles[w.Styles.Normal].look
	// A browser has margins of its own for these elements, so the rule says
	// what they are even where they are none.
	rule("p, h1, h2, h3, h4, h5, h6", change(&look{marginTop: "?", marginBottom: "?"}, base))

	// What each element has before the rule of a class.
	heading := *base
	heading[fontWeight] = "bold"
	elements := [7]*look{base, &heading, &heading, &heading, &heading, &heading, &heading}
	for _, s := range w.used() {
		if n := s.Heading(); n > 0 && n <= 6 && s.tags[n] && elements[n] == &heading {
			to := s.look
			to[wordBasedOn] = w.basedOn(s)
			rule(tagName(n), change(&heading, &to))
			elements[n] = &s.look
		}
	}
	for _, s := range w.used() {
		if s.class == "" {
			continue
		}
		to := s.look
		to[wordBasedOn] = w.basedOn(s)
		if s.Name != "" && wordName(s.class) != s.Name && !strings.EqualFold(s.Name, s.class) {
			to[styleName] = cssString(s.Name)
		}
		var decls []decl
		for p := range nProps {
			says := s.Type == "character" && to[p] != ""
			if s.Type == "paragraph" {
				// The rule has to come out right on every element that has
				// the class, over what the element has already.
				for n, used := range s.tags {
					says = says || (used || n == 0) && elements[n][p] != to[p]
				}
			}
			if says {
				decls = append(decls, declare(p, to[p]))
			}
		}
		if len(decls) == 0 {
			// A class always has a rule.
			decls = []decl{{propInfo[styleName].name, cssString(s.Name)}}
		}
		rule("."+s.class, decls)
	}
	switch {
	case w.linkStyle != nil:
		l := &w.linkStyle.look
		c := l[textColor]
		if c == "" {
			c = "inherit"
		}
		rule("a", []decl{{"color", c}, declare(textDecoration, l[textDecoration])})
	case w.links:
		rule("a", []decl{{"color", "inherit"}, {"text-decoration", "none"}})
	}
	if w.rule != nil {
		rule("hr", w.ruleLook(w.rule))
	}
	if w.tables {
		rule("table", []decl{{"border-collapse", "collapse"}})
		// A browser has a padding of its own for cells.
		rule("td, th", append([]decl{{"padding", "0"}}, change(&look{}, &w.cells)...))
		rule("th", []decl{{"font-weight", "normal"}, {"text-align", "start"}})
	}
	if w.borderless {
		rule("table.borderless td, table.borderless th", []decl{{"border", "none"}})
	}
	for _, c := range w.classOrder {
		w.classRules(c, rule)
	}
	if w.marks {
		rule("mark", []decl{{"background-color", markColor}, {"color", "inherit"}})
	}
}

// basedOn returns the name of the style that a style is based on, or "" when
// that is Normal, which every style starts from.
func (w *writer) basedOn(s *style) string {
	b := w.Styles.Base(s.Style)
	if b == nil || b == w.Styles.Normal || b.Name == "" || strings.EqualFold(b.Name, "Default Paragraph Font") {
		return ""
	}
	return cssString(b.Name)
}

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

// escape writes text for an attribute value or for the content of the title,
// on one line.
func escape(s string) string {
	return escaper.Replace(strings.Map(func(c rune) rune {
		switch {
		case c == '\n', c == '\r', c == '\t':
			return ' '
		case !allowed(c):
			return -1
		}
		return c
	}, s))
}

// allowed reports whether HTML may have a character. It may not have control
// characters, nor those that Unicode says are not characters.
func allowed(c rune) bool {
	return !(c < 0x20 || c >= 0x7F && c < 0xA0 || c&0xFFFE == 0xFFFE || c >= 0xFDD0 && c <= 0xFDEF)
}

// attribute writes an attribute with a space before it, or nothing when it
// has no value.
func attribute(name, value string) string {
	if value == "" {
		return ""
	}
	return " " + name + `="` + escape(value) + `"`
}
