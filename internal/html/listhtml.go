package html

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/model"
	"github.com/gomcpgo/docxtohtml/internal/wml"
)

// openItem is a list that is being written, with its open item.
type openItem struct {
	tag    string
	blocks int  // in the item
	plain  bool // the last is a paragraph
}

// newLine begins a line in the lists that are open. Each is four spaces
// further in than the one around it.
func (w *writer) newLine(lists, more int) {
	w.body.WriteString("\n" + w.pad + strings.Repeat(" ", 4*lists+more))
}

// child makes room for a block in the open item. The first stands on the line
// of the item.
func (w *writer) child(paragraph bool) {
	o := &w.open[len(w.open)-1]
	if o.blocks > 0 {
		w.newLine(len(w.open)-1, 4)
	}
	o.blocks++
	o.plain = paragraph
}

func (w *writer) endItem() {
	if o := &w.open[len(w.open)-1]; o.blocks > 1 || !o.plain {
		w.newLine(len(w.open)-1, 2)
	}
	w.body.WriteString("</li>")
}

func (w *writer) beginItem(attrs string) {
	w.newLine(len(w.open)-1, 2)
	w.body.WriteString("<li" + attrs + ">")
	w.open[len(w.open)-1].blocks = 0
}

// closeLists ends the open lists but for n.
func (w *writer) closeLists(n int) {
	for len(w.open) > n {
		w.endItem()
		w.newLine(len(w.open)-1, 0)
		w.body.WriteString("</" + w.open[len(w.open)-1].tag + ">")
		w.open = w.open[:len(w.open)-1]
		if len(w.open) == 0 {
			w.body.WriteByte('\n')
		}
	}
}

// enter opens and closes lists up to the place of a paragraph.
func (w *writer) enter(it *item) {
	w.closeLists(it.keep)
	if !it.same && len(it.opens) == 0 {
		w.endItem()
		w.beginItem(it.attrs)
	}
	for _, l := range it.opens {
		if len(w.open) > 0 {
			w.child(false)
		} else {
			w.body.WriteString(w.pad)
		}
		w.body.WriteString("<" + l.tag + l.attrs + ">")
		w.open = append(w.open, openItem{tag: l.tag})
		w.beginItem(l.item)
	}
	w.child(true)
}

// inItem takes what the rules of lists say into account for the look of a
// paragraph in one.
func (w *writer) inItem(p *model.Paragraph, at place, it *item, have, want *look) {
	if w.plainItem(p) {
		for _, n := range w.itemProps {
			have[n] = w.itemLook[n]
		}
		want[wordContextual] = have[wordContextual] // the margins say it
	}
	// The list has the space around it, which is the space of its first and
	// last paragraph to Word.
	before, after := spacing(&p.Props, at)
	if it.first && before.V > 0 && before.V == w.listTop {
		want[marginTop] = have[marginTop]
	}
	if it.last && after.V > 0 && after.V == w.listBottom {
		want[marginBottom] = have[marginBottom]
	}
}

// plainItem reports whether the rule for the paragraphs of items is for a
// paragraph: that is one without a class.
func (w *writer) plainItem(p *model.Paragraph) bool {
	return p.Style == w.Styles.Normal && level(p) == 0
}

// styleLists finds what the paragraphs of items have in common, and the space
// around lists.
func (w *writer) styleLists(doc *model.Document) {
	if len(w.items) == 0 {
		return
	}
	props := []prop{textAlign, marginTop, marginBottom, lineHeight}
	values := make([]map[string]int, len(props))
	for i := range values {
		values[i] = map[string]int{}
	}
	type ends struct {
		first       *item
		top, bottom int
	}
	var lists []ends
	eachPara(doc.Blocks, func(blocks []model.Block, i int) {
		p := blocks[i].Para
		it := w.items[p]
		if it == nil {
			return
		}
		at := w.around(blocks, i)
		before, after := spacing(&p.Props, at)
		if it.first {
			lists = append(lists, ends{first: it, top: before.V})
		}
		if it.last {
			lists[len(lists)-1].bottom = after.V
		}
		if !w.plainItem(p) {
			return
		}
		_, want := w.paraLooks(p, at, it)
		for i, p := range props {
			// The edges of a list say nothing about what is between items.
			if p == marginTop && it.first || p == marginBottom && it.last {
				continue
			}
			values[i][want[p]]++
		}
	})
	w.itemLook = w.styles[w.Styles.Normal].look
	for i, p := range props {
		most := w.itemLook[p]
		for v, n := range values[i] {
			if n > values[i][most] || n == values[i][most] && n > 0 && v < most && most != w.itemLook[p] {
				most = v
			}
		}
		if most != w.itemLook[p] {
			w.itemLook[p] = most
			w.itemProps = append(w.itemProps, p)
		}
	}
	tops, bottoms := map[int]int{}, map[int]int{}
	for _, l := range lists {
		tops[l.top]++
		bottoms[l.bottom]++
	}
	w.listTop, w.listBottom = mostCommon(tops), mostCommon(bottoms)
	// A list with less space around it than most says so. One with more has it
	// on the paragraph, since the larger margin counts.
	for _, l := range lists {
		var decls []decl
		if l.top < w.listTop {
			decls = append(decls, decl{"margin-top", points(l.top, 20)})
		}
		if l.bottom < w.listBottom {
			decls = append(decls, decl{"margin-bottom", points(l.bottom, 20)})
		}
		l.first.opens[0].attrs += attribute("style", css(decls))
	}
}

// mostCommon returns the number that is counted most, and of several the
// smallest.
func mostCommon(counts map[int]int) int {
	best, most := 0, 0
	for v, n := range counts {
		if n > most || n == most && v < best {
			best, most = v, n
		}
	}
	return best
}

// counter is the name of the counter for level k of a list.
func (d *listDef) counter(name string, k int) string {
	return name + "-" + strconv.Itoa(k-d.base+1)
}

// content is the value of the property content for the number of level k.
// after is text that follows it.
func (d *listDef) content(name string, k int, after string) string {
	if d.level[k].kind == "bullet" {
		return labelString(d.level[k].label + after)
	}
	var out []string
	parts := d.pattern(k)
	if n := len(parts); after != "" {
		if n > 0 && parts[n-1].text != "" {
			parts[n-1].text += after
		} else {
			parts = append(parts, part{text: after})
		}
	}
	for _, p := range parts {
		if p.text != "" {
			out = append(out, labelString(p.text))
			continue
		}
		kind := d.partKind(k, p.level)
		if kind == "" || kind == "decimal" {
			out = append(out, "counter("+d.counter(name, p.level)+")")
		} else {
			out = append(out, "counter("+d.counter(name, p.level)+", "+kind+")")
		}
	}
	return strings.Join(out, " ")
}

// set is the value of counter-reset or counter-set that puts some levels
// where they are before their first item.
func (d *listDef) set(name string, levels []int) string {
	var out []string
	for _, k := range levels {
		s := d.counter(name, k)
		if n := d.resetTo(k); n != 0 {
			s += " " + strconv.Itoa(n)
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// below returns the levels up to last that start again after an item at k.
func (d *listDef) below(k, last int) []int {
	var out []int
	for m := k + 1; m <= last; m++ {
		if d.levels[m].RestartsAfter(m, k) && d.level[m].kind != "bullet" {
			out = append(out, m)
		}
	}
	return out
}

// counts is the declarations that count at level k.
func (d *listDef) counts(name string, k, last int) []decl {
	out := []decl{{"counter-increment", d.counter(name, k)}}
	if below := d.below(k, last); len(below) > 0 {
		out = append(out, decl{"counter-set", d.set(name, below)})
	}
	return out
}

// end is the last level that the rules of a list are for: the deepest in use,
// and for a list with a name all that it has.
func (d *listDef) end() int {
	last := d.last
	if d.isKnown("clauses") || d.isKnown("outline") {
		for last < 2 && d.levels[last+1].Defined {
			last++
		}
	}
	return last
}

// schemeRules returns the rules of a list that has a class.
func (w *writer) schemeRules(d *listDef, class string) string {
	var sb strings.Builder
	rule := func(selector string, decls ...decl) {
		if len(decls) > 0 {
			sb.WriteString(selector + " { " + css(decls) + " }\n")
		}
	}
	outer, last := d.tag(d.base)+"."+class, d.end()
	var levels, kinds []string
	var ordered []int
	for k := d.base; k <= last; k++ {
		levels = append(levels, d.numberValue(k))
		kinds = append(kinds, d.tag(k))
		if d.tag(k) == "ol" {
			ordered = append(ordered, k)
		}
	}
	list := func(k int) string { return outer + strings.Join(prefixed(kinds[1:k-d.base+1]), "") }

	rule(outer, decl{"--levels", strings.Join(levels, ", ")})
	for k := d.base; k <= last; k++ {
		rule(list(k), decl{"list-style", "none"}, decl{"padding-inline-start", points(d.width(w, k-d.base), 20)})
	}
	rule(outer+" li", decl{"position", "relative"})
	indented := slices.ContainsFunc(d.level[d.base:last+1], func(u levelUse) bool { return u.text != 0 })
	before := []decl{{"position", "absolute"}}
	if indented {
		before = append(before, decl{"text-indent", "0"})
	}
	rule(outer+" li::before", before...)
	if len(ordered) > 0 {
		rule(outer+":not([data-continue])", decl{"counter-reset", d.set(class, ordered)})
	}
	normal := w.textLook(w.normal, false)
	for k := d.base; k <= last; k++ {
		u := &d.level[k]
		var decls []decl
		if d.tag(k) == "ol" {
			decls = d.counts(class, k, last)
		}
		if indented {
			decls = append(decls, decl{"text-indent", points(u.text, 20)})
		}
		rule(list(k)+" > li", decls...)
		decls = []decl{{"inset-inline-start", points(u.first, 20)}}
		l := w.textLook(u.format, u.format.IsComplex())
		for p := range firstPara {
			if l[p] != normal[p] {
				decls = append(decls, declare(p, l[p]))
			}
		}
		content := d.content(class, k, "")
		if content == "" {
			content = `""`
		}
		rule(list(k)+" > li::before", append(decls, decl{"content", content})...)
	}
	rule(outer+" li[data-no-number]", decl{"counter-increment", "none"}, decl{"counter-set", "none"})
	rule(outer+" li[data-no-number]::before", decl{"content", "none"})
	return sb.String()
}

// around is a margin above and below.
func around(top, bottom int) string {
	if top == 0 && bottom == 0 {
		return "0"
	}
	return points(top, 20) + " 0 " + points(bottom, 20)
}

func prefixed(tags []string) []string {
	var out []string
	for _, t := range tags {
		out = append(out, " > li > "+t)
	}
	return out
}

// listRules writes the part of the head for lists and for the numbers of
// styles, if there are any.
func (w *writer) listRules(sb *strings.Builder) {
	var out strings.Builder
	rule := func(selector string, decls ...decl) {
		if len(decls) > 0 {
			out.WriteString(selector + " { " + css(decls) + " }\n")
		}
	}
	if len(w.items) > 0 {
		normal := w.styles[w.Styles.Normal].look
		normal[lineHeight] = w.itemLook[lineHeight] // so that they stand on the lines of the items
		decls := []decl{{"margin", around(w.listTop, w.listBottom)}, {"padding-inline-start", points(w.step, 20)}}
		// The numbers are not in a paragraph, and have its look from here.
		for _, p := range []prop{fontFamily, fontSize, fontWeight, fontStyle, textColor, lineHeight} {
			if normal[p] != "" {
				decls = append(decls, declare(p, normal[p]))
			}
		}
		rule("ul, ol", decls...)
		rule("ol ol:where(:not([type]))", decl{"list-style-type", "lower-alpha"})
		rule("ol ol ol:where(:not([type]))", decl{"list-style-type", "lower-roman"})
		rule("li > ul, li > ol", decl{"margin", "0"})
		rule("li[data-no-number]", decl{"list-style", "none"}, decl{"counter-increment", "list-item 0"})
		decls = nil
		for _, p := range w.itemProps {
			decls = append(decls, declare(p, w.itemLook[p]))
		}
		rule("li > p:not([class])", decls...)
	}
	if w.checks {
		rule("ul.checklist", decl{"list-style", "none"}, decl{"padding-inline-start", points(w.checkLeft, 20)})
	}
	for _, d := range w.schemes {
		out.WriteString(w.schemeRules(d, d.class))
		for _, s := range w.startsOf(d) {
			level := d.base
			selector := d.tag(level) + "." + d.class
			for level < s.level {
				level++
				selector += " > li > " + d.tag(level)
			}
			selector += fmt.Sprintf(`[start="%d"]`, s.at)
			if s.level > d.base {
				rule(selector, decl{"counter-set", d.counter(d.class, s.level) + " " + strconv.Itoa(s.at-1)})
				continue
			}
			reset := []string{d.counter(d.class, d.base) + " " + strconv.Itoa(s.at-1)}
			var rest []int
			for k := d.base + 1; k <= d.end(); k++ {
				if d.tag(k) == "ol" {
					rest = append(rest, k)
				}
			}
			if len(rest) > 0 {
				reset = append(reset, d.set(d.class, rest))
			}
			rule(selector, decl{"counter-reset", strings.Join(reset, " ")})
		}
	}
	w.numberRules(rule)
	if out.Len() > 0 {
		sb.WriteString("<style data-part=\"lists\">\n" + out.String() + "</style>\n")
	}
}

func (w *writer) startsOf(d *listDef) []start {
	var out []start
	for s := range w.starts {
		if s.class == d.class {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b start) int {
		if a.level != b.level {
			return a.level - b.level
		}
		return a.at - b.at
	})
	return out
}

// numberRules writes the rules that count the numbers of styles.
func (w *writer) numberRules(rule func(string, ...decl)) {
	d := w.outline
	if d == nil {
		return
	}
	const name = "number"
	var all []string
	for k := 0; k <= d.last; k++ {
		s := d.counter(name, k)
		if n := d.from[k]; n != 0 {
			s += " " + strconv.Itoa(n)
		}
		all = append(all, s)
	}
	rule("body", decl{"counter-reset", strings.Join(all, " ")})
	numbered := map[int]bool{} // the headings whose element has a number
	for _, s := range w.used() {
		if n := s.Heading(); n > 0 && n <= 6 && s.tags[n] && w.numbers[s.Style] > 0 {
			numbered[n] = true
		}
	}
	for _, s := range w.used() {
		var selectors []string
		if n := s.Heading(); n > 0 && n <= 6 && s.tags[n] {
			selectors = append(selectors, tagName(n))
		}
		if s.class != "" {
			selectors = append(selectors, "."+s.class)
		}
		n := w.numbers[s.Style]
		for _, selector := range selectors {
			if n == 0 {
				for tag, used := range s.tags {
					if used && numbered[tag] && selector[0] == '.' {
						rule(selector, decl{"counter-increment", "none"}, decl{"counter-set", "none"})
						rule(selector+"::before", decl{"content", "none"})
						break
					}
				}
				continue
			}
			k, u := n-1, &d.level[n-1]
			decls := d.counts(name, k, d.last)
			if len(decls) == 1 && selector[0] == '.' {
				decls = append(decls, decl{"counter-set", "none"}) // over that of the element
			}
			var before []decl
			if !u.inText {
				decls = append(decls, decl{"position", "relative"})
				pad := 0
				if b := s.Para.Borders[wml.Start]; b.Shown() {
					pad = b.Space * 20
				}
				before = []decl{{"position", "absolute"}, {"inset-inline-start", points(pad+u.first, 20)}, {"text-indent", "0"}}
			}
			rule(selector, decls...)
			l, text := w.textLook(u.format, u.format.IsComplex()), w.textLook(s.run, s.complex)
			for p := range firstPara {
				if l[p] != text[p] {
					before = append(before, declare(p, l[p]))
				}
			}
			after := ""
			if u.inText && d.levels[k].Suffix != "nothing" {
				after = " "
			}
			rule(selector+"::before", append(before, decl{"content", d.content(name, k, after)})...)
		}
	}
}

// A line across the page is an empty paragraph with a border below it.

func (w *writer) line(p *model.Paragraph) bool {
	b := &p.Props.Borders
	return len(p.Inlines) == 0 && len(p.Marks) == 0 && w.items[p] == nil && p.Number == nil && p.Props.PageBreakBefore != wml.On &&
		b[wml.Bottom].Shown() && !b[wml.Top].Shown() && !b[wml.Start].Shown() && !b[wml.End].Shown() && p.Props.Shading == (wml.Shading{})
}

// findRule finds what the lines of the document look like. Others than most
// of them stay paragraphs.
func (w *writer) findRule(doc *model.Document) {
	most, best := map[string]int{}, 0
	for p := range model.Paragraphs(doc.Blocks) {
		if p != nil && w.line(p) {
			key := css(w.ruleLook(p))
			if most[key]++; most[key] > best {
				best, w.rule = most[key], p
			}
		}
	}
}

func (w *writer) isRule(p *model.Paragraph) bool {
	return w.rule != nil && w.line(p) && css(w.ruleLook(p)) == css(w.ruleLook(w.rule))
}

// ruleLook returns the look of a line. It stands where the border of the
// empty paragraph does, below a line of no text.
func (w *writer) ruleLook(p *model.Paragraph) []decl {
	size := fontHeight(p.Mark, p.Mark.IsComplex())
	before, after := spacing(&p.Props, place{})
	height := int(w.lineOf(w.fontName(p.Mark, p.Mark.IsComplex())) * float64(size) * 10)
	out := []decl{{"border", "none"}, {"border-bottom", w.border(p.Props.Borders[wml.Bottom])},
		{"margin", around(before.V+height+p.Props.Borders[wml.Bottom].Space*20, after.V)}}
	if p.Props.IndStart.V != 0 {
		out = append(out, decl{"margin-inline-start", points(p.Props.IndStart.V, 20)})
	}
	return out
}
