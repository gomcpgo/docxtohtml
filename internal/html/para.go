package html

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gomcpgo/docxtohtml/internal/model"
	"github.com/gomcpgo/docxtohtml/internal/wml"
)

// element is an element around a piece of text.
type element struct{ tag, attrs string }

// segment is a piece of a paragraph with the elements around it, outermost
// first.
type segment struct {
	text   string
	br     bool
	img    string // the markup of a picture
	linked bool   // a picture in a link of its own
	skip   bool   // a picture that is left out
	within []element
	// drawn says that white space shows, since it is underlined or coloured.
	drawn bool
}

// looks returns the look that a paragraph has from the rules, and the one it
// should have.
func (w *writer) paraLooks(p *model.Paragraph, at place, it *item) (have, want look) {
	s := w.styles[p.Style]
	have, want = s.look, s.look
	if r := w.inCell; r != nil && it == nil && level(p) == 0 {
		for _, q := range r.props {
			have[q] = r.look[q]
		}
	}
	clear(want[firstPara:styleNumber])
	size := paragraphSize(p, s)
	want[fontSize] = points(size, 2)
	props := p.Props
	if it != nil {
		props.IndStart.V -= it.left
		if p.Number != nil {
			props.FirstLine = wml.Opt{V: it.text, Set: true}
		}
		if have[textIndent] == "" {
			have[textIndent] = length(wml.Opt{V: it.text})
		}
	}
	w.paraLook(&want, &props, s, size, at)
	return have, want
}

// paragraph writes a paragraph, which is in a list when it has an item. The
// element is that of its outline level, or else tag.
func (w *writer) paragraph(p *model.Paragraph, at place, it *item, tag string) {
	s := w.styles[p.Style]
	have, want := w.paraLooks(p, at, it)
	if it != nil {
		w.inItem(p, at, it, &have, &want)
	}

	dir := "ltr"
	if p.Props.Bidi == wml.On {
		dir = "rtl"
	}
	lang := w.paragraphLang(p)

	n := level(p)
	if tag == "" {
		tag = tagName(n)
	}
	w.body.WriteString("<" + tag + attribute("id", w.paraIDs[p]))
	if !w.owns(s, n) {
		w.body.WriteString(attribute("class", s.class))
	}
	if !sameLang(lang, w.lang) {
		w.body.WriteString(attribute("lang", lang))
	}
	if dir != w.dir {
		w.body.WriteString(attribute("dir", dir))
	}
	w.body.WriteString(styleAttributes(change(&have, &want)) + ">")
	if it != nil && it.box != "" {
		w.body.WriteString(it.box + " ")
	}

	segments := make([]segment, len(p.Inlines))
	dirs := directions(p.Inlines, dir)
	for i := range p.Inlines {
		in, seg := &p.Inlines[i], &segments[i]
		if in.Kind == model.Text {
			seg.text = in.Text
			w.format(seg, in, s, want[fontSize], dirs[i], lang)
			continue
		}
		// A break or a picture has no look, and stays inside what is around
		// it, but for a piece that has an id, which can be there once only.
		switch {
		case in.Kind == model.LineBreak:
			seg.br = true
		case in.Picture.Src == "":
			seg.skip = true
			continue
		default:
			seg.img = image(in.Picture)
		}
		if i > 0 {
			for _, e := range segments[i-1].within {
				if strings.HasPrefix(e.attrs, " id=") {
					break
				}
				seg.within = append(seg.within, e)
			}
		}
		// A picture is in its own link, which is outermost, and not in that of
		// the text before it.
		if seg.img != "" {
			a := element{"a", attribute("href", w.href(in.Link))}
			inLink := len(seg.within) > 0 && seg.within[0].tag == "a"
			sameLink := inLink && (seg.within[0] == a || strings.HasPrefix(seg.within[0].attrs, a.attrs+" "))
			seg.linked = a.attrs != ""
			switch {
			case seg.linked && !sameLink:
				seg.within = []element{a}
			case !seg.linked && inLink:
				seg.within = nil
			}
		}
	}
	// What ends before a break does not go on over it.
	for i := len(segments) - 1; i >= 0; i-- {
		if !segments[i].br && segments[i].img == "" {
			continue
		}
		var next []element
		if i+1 < len(segments) {
			next = segments[i+1].within
		}
		n := 0
		for n < len(next) && n < len(segments[i].within) && next[n] == segments[i].within[n] {
			n++
		}
		if segments[i].linked {
			n = max(n, 1)
		}
		segments[i].within = segments[i].within[:n]
	}
	w.text(segments)
	w.body.WriteString("</" + tag + ">")
}

// paragraphSize returns the size of a paragraph in half-points. A browser
// makes every line at least as high as that size wants, and Word only as high
// as the text on it. So when all text is smaller than the style says, the
// size is that of the largest. The height of an empty paragraph comes from
// its mark.
func paragraphSize(p *model.Paragraph, s *style) int {
	size := 0
	for i := range p.Inlines {
		if in := &p.Inlines[i]; in.Kind == model.Text {
			size = max(size, fontHeight(in.Format, in.Format.IsComplex()))
		}
	}
	if size == 0 {
		return fontHeight(p.Mark, p.Mark.IsComplex())
	}
	return min(size, fontHeight(s.run, s.complex))
}

// styleAttributes writes declarations as the attributes of an element. Those
// that HTML has no property for are data-word- attributes.
func styleAttributes(decls []decl) string {
	var plain []decl
	data := ""
	for _, d := range decls {
		if name, ok := strings.CutPrefix(d.name, "--"); ok {
			data += attribute("data-"+name, d.value)
		} else {
			plain = append(plain, d)
		}
	}
	// The strings have single quotes inside an attribute. A quote that
	// belongs to a name is written as an escape, so that all of these are the
	// ends of strings.
	return attribute("style", strings.ReplaceAll(css(plain), `"`, "'")) + data
}

// paragraphLang returns the language of a paragraph: that of its text when it
// is all in one, or else the document's.
func (w *writer) paragraphLang(p *model.Paragraph) string {
	lang := ""
	for i := range p.Inlines {
		l := langOf(&p.Inlines[i])
		switch {
		case l == "":
		case lang == "":
			lang = l
		case !sameLang(l, lang):
			return w.lang
		}
	}
	if lang == "" {
		return w.lang
	}
	return lang
}

// directions returns for each piece of a paragraph its direction where it
// differs from the paragraph's, or "". Without it, punctuation and numbers at
// the edges of the piece would be put on the wrong side.
func directions(inlines []model.Inline, dir string) []string {
	out := make([]string, len(inlines))
	space := func(in *model.Inline) bool {
		return in.Kind == model.Text && strings.Trim(in.Text, " \u00A0") == ""
	}
	for i := range inlines {
		in := &inlines[i]
		switch {
		case in.Kind != model.Text || space(in):
		case in.Format.RTL == wml.On && dir == "ltr":
			out[i] = "rtl"
		case in.Format.RTL != wml.On && dir == "rtl" && !strings.ContainsFunc(in.Text, rightToLeft):
			out[i] = "ltr"
		}
	}
	// White space between two pieces of the same direction belongs to them.
	last := ""
	for i := 0; i < len(inlines); i++ {
		if !space(&inlines[i]) {
			last = out[i]
			continue
		}
		next := i + 1
		for next < len(inlines) && space(&inlines[next]) {
			next++
		}
		if next < len(inlines) && out[next] == last {
			for k := i; k < next; k++ {
				out[k] = last
			}
		}
		i = next - 1
	}
	return out
}

func rightToLeft(c rune) bool {
	return unicode.In(c, unicode.Arabic, unicode.Hebrew, unicode.Syriac, unicode.Thaana, unicode.Nko)
}

// look returns the look of a piece of text. A font for characters that the
// text does not have is that of the paragraph, so that it makes no
// difference.
func (w *writer) look(in *model.Inline, s *style) look {
	key := lookKey{in.Format, s, scriptOf(in.Text)}
	l, ok := w.looks[key]
	if !ok {
		f := *in.Format
		if !key.script.eastAsian {
			f.EastAsia = s.run.EastAsia
		} else if !key.script.other && !f.IsComplex() && !s.complex {
			f.Ascii, f.HAnsi = s.run.Ascii, s.run.HAnsi
		}
		l = w.textLook(&f, f.IsComplex())
		w.looks[key] = l
	}
	return l
}

// format works out the elements around a piece of text: a link, a span with
// all that has no element of its own, and then those that have. size is the
// font size of the paragraph.
func (w *writer) format(seg *segment, in *model.Inline, s *style, size, dir, lang string) {
	f := in.Format
	want, have := w.look(in, s), s.look
	have[fontSize] = size

	if href := w.href(in.Link); href != "" {
		a := attribute("href", href)
		if w.linkStyle != nil {
			rule := look{textColor: w.linkStyle.look[textColor], textDecoration: w.linkStyle.look[textDecoration]}
			if d := rule[textDecoration]; d != "" && d != want[textDecoration] {
				// What is inside cannot take away a line that the link draws
				// through it.
				a += attribute("style", "text-decoration: none")
				rule[textDecoration] = ""
			}
			have = have.over(&rule)
		}
		seg.within = append(seg.within, element{"a", a})
	}

	attrs := attribute("id", w.inlineIDs[in])
	var decls []decl
	if c := w.Styles.Character(f.Style); c != nil && w.styles[c].class != "" {
		char := w.styles[c]
		attrs += attribute("class", char.class)
		rule := char.look
		if d := rule[textDecoration]; d != "" && d != want[textDecoration] {
			decls = append(decls, declare(textDecoration, ""))
			rule[textDecoration] = ""
		}
		have = have.over(&rule)
	}
	if l := langOf(in); l != "" && !sameLang(l, lang) {
		attrs += attribute("lang", l)
	}
	attrs += attribute("dir", dir)

	var inner []element
	for p := range firstPara {
		switch {
		case want[p] == have[p]:
		case p == fontWeight && want[p] != "":
			inner = append(inner, element{"strong", ""})
		case p == fontStyle && want[p] != "":
			inner = append(inner, element{"em", ""})
		case p == textDecoration:
			inner = append(inner, w.lines(f)...)
		case p == textBackground && highlights[f.Highlight] != "":
			w.marks = true
			e := element{tag: "mark"}
			if want[p] != markColor {
				e.attrs = attribute("style", css([]decl{declare(p, want[p])}))
			}
			inner = append(inner, e)
		default:
			decls = append(decls, declare(p, want[p]))
		}
	}
	attrs += styleAttributes(decls)
	if f.Position.V != 0 {
		attrs += attribute("data-word-position", points(f.Position.V, 2))
	}
	if attrs != "" {
		seg.within = append(seg.within, element{"span", attrs})
	}
	seg.within = append(seg.within, inner...)
	switch f.Vert {
	case wml.VertSuperscript:
		seg.within = append(seg.within, element{"sup", ""})
	case wml.VertSubscript:
		seg.within = append(seg.within, element{"sub", ""})
	}
	if in.Field != "" {
		seg.within = append(seg.within, element{"span", attribute("data-field", in.Field)})
	}
	seg.drawn = want[textDecoration] != "" || want[textBackground] != ""
}

// lines returns the elements for the underline and the strike of some text.
func (w *writer) lines(f *wml.RunProps) []element {
	var out []element
	add := func(tag, plain, value string) {
		if value == "" {
			return
		}
		e := element{tag: tag}
		if value != plain {
			e.attrs = attribute("style", "text-decoration: "+value)
		}
		out = append(out, e)
	}
	if add("u", "underline", w.underline(f)); len(out) > 0 && underlines[f.Underline].near {
		out[0].attrs += attribute("data-word-underline", f.Underline)
	}
	add("s", "line-through", strike(f))
	return out
}

// href returns the address of a link, or "" when it leads nowhere.
func (w *writer) href(l model.Link) string {
	if l.URL != "" || l.Bookmark == "" {
		return l.URL
	}
	if id := w.ids[strings.ToLower(l.Bookmark)]; id != "" {
		return "#" + id
	}
	w.missing++
	return ""
}

// text writes the pieces of a paragraph. Elements that two neighbours share
// stay open between them.
func (w *writer) text(segments []segment) {
	out := &w.body
	var open []element
	end := func(n int) {
		for len(open) > n {
			out.WriteString("</" + open[len(open)-1].tag + ">")
			open = open[:len(open)-1]
		}
	}
	lineStart, ended := true, true // the last thing written is a line break
	for i, seg := range segments {
		if seg.skip {
			continue
		}
		same := 0
		for same < len(open) && same < len(seg.within) && open[same] == seg.within[same] {
			same++
		}
		end(same)
		for _, e := range seg.within[same:] {
			out.WriteString("<" + e.tag + e.attrs + ">")
			open = append(open, e)
		}
		if seg.br {
			out.WriteString("<br>")
			lineStart, ended = true, true
			continue
		}
		ended = false
		if seg.img != "" {
			out.WriteString(seg.img)
			lineStart = false
			continue
		}
		// What comes after this piece matters to a space at its end.
		next := rune(0)
		if i+1 < len(segments) && !segments[i+1].br {
			next, _ = utf8.DecodeRuneInString(segments[i+1].text)
		}
		lineStart = writeText(out, seg.text, next, lineStart, seg.drawn)
	}
	end(0)
	// A browser does not show the last line break of a paragraph, and gives a
	// paragraph with nothing in it no height.
	if ended {
		out.WriteString("<br>")
	}
}

// writeText writes text with every space that Word shows: a browser shows
// several as one, and none at the start of a line. next is the character
// after the text, or 0 at the end of a line. It returns whether the line is
// still at its start.
func writeText(out *strings.Builder, s string, next rune, lineStart, drawn bool) bool {
	text := []rune(s)
	for i, c := range text {
		after := next
		if i+1 < len(text) {
			after = text[i+1]
		}
		switch {
		case c == '\t': // a tab of the document
			out.WriteString("&emsp;")
		case !allowed(c):
			continue
		case c == ' ' && (lineStart || after == ' ' || after == 0 && drawn), c == '\u00A0':
			out.WriteString("&nbsp;")
		case c == '\u00AD':
			out.WriteString("&shy;")
		case c == '&':
			out.WriteString("&amp;")
		case c == '<':
			out.WriteString("&lt;")
		case c == '>':
			out.WriteString("&gt;")
		default:
			out.WriteRune(c)
		}
		lineStart = false
	}
	return lineStart
}
