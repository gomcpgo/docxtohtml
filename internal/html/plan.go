package html

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gomcpgo/docxtohtml/internal/model"
	"github.com/gomcpgo/docxtohtml/internal/wml"
)

// plan works out for every paragraph of a list where it goes in the lists of
// HTML, and which styles have a number. It changes the model where a
// paragraph gets another style or has its number as text.
func (w *writer) plan(doc *model.Document) {
	w.items = map[*model.Paragraph]*item{}
	w.wordStyles = map[*model.Paragraph]*wml.Style{}
	w.starts = map[start]bool{}
	w.define(doc)
	w.numberStyles(doc)
	w.chooseStep()
	w.styleItems(doc)

	p := planner{writer: w, counts: map[string]*[wml.Levels]int{}, lastOf: map[string]*wml.AbstractNum{}, byRules: map[string]string{}}
	for i, f := range w.flows {
		// A browser counts the lists in a section apart, as in a cell.
		if i > 0 && (f.page != nil || w.flows[i-1].page != nil) {
			p.apart()
		}
		p.blocks(f.blocks)
	}
	for _, h := range w.headers {
		p.apart()
		p.blocks(h.Blocks)
	}
	p.end()
	w.Log.Count(WarnNumber, "numbers that CSS cannot count were written as text", w.texts)
}

// chooseStep finds the indent of the lists that need no class, which is that
// of most of them.
func (w *writer) chooseStep() {
	w.step = step
	most := map[int]int{}
	for _, d := range w.defOrder {
		if d != w.outline && d.indent() > 0 && w.canBePlain(d) {
			for _, n := range d.level[d.base].indents {
				most[d.indent()] += n
			}
		}
	}
	for left, n := range most {
		if n > most[w.step] || n == most[w.step] && left < w.step && n > 0 {
			w.step = left
		}
	}
	for _, d := range w.defOrder {
		d.plain = d != w.outline && w.canBePlain(d) && d.indent() == w.step
	}
}

// listParagraph is the style that Word gives the items of any list. That an
// item is one needs no class in HTML.
const listParagraph = "list paragraph"

// styleItems takes the style for items of lists away from them, and the
// indents of lists from the styles that are for items only.
func (w *writer) styleItems(doc *model.Document) {
	others := map[*wml.Style]bool{}
	var styles []*wml.Style
	for p := range model.Paragraphs(doc.Blocks) {
		if p == nil {
			continue
		}
		inList := p.Number != nil && w.defs[p.Number.Levels] != w.outline || w.ticked(p) != ""
		if !inList {
			others[p.Style] = true
			continue
		}
		if w.unstyle(p); w.wordStyles[p] == nil && p.Style != w.Styles.Normal && !slices.Contains(styles, p.Style) {
			styles = append(styles, p.Style)
		}
	}
	for _, st := range styles {
		if !others[st] {
			st.SetIndent(0, 0)
		}
	}
}

// unstyle takes the style for items away from a paragraph of a list, unless
// its text looks different from that of Normal.
func (w *writer) unstyle(p *model.Paragraph) {
	if !strings.EqualFold(p.Style.Name, listParagraph) {
		return
	}
	run := w.Styles.ResolveRun(p.Style, wml.RunProps{}, nil)
	if w.textLook(&run, false) == w.textLook(w.normal, false) {
		w.wordStyles[p], p.Style = p.Style, w.Styles.Normal
	}
}

func ptr[T any](v T) *T { return &v }

// The boxes of a check list, and how HTML writes them.
var boxes = map[string]string{
	"\u2610": `<input type="checkbox">`, "\u2611": `<input type="checkbox" checked>`, "\u2612": `<input type="checkbox" checked>`,
}

// ticked returns the box to tick that an item without a number begins with,
// or "". A paragraph with several is a choice in a form.
func (w *writer) ticked(p *model.Paragraph) string {
	if p.Number != nil || len(p.Inlines) == 0 || !strings.EqualFold(w.wordStyle(p).Name, listParagraph) {
		return ""
	}
	text := p.Inlines[0].Text
	c, n := utf8.DecodeRuneInString(text)
	box := boxes[string(c)]
	if box == "" || p.Inlines[0].Link != (model.Link{}) {
		return ""
	}
	rest := text[n:]
	for i := 1; rest == "" && i < len(p.Inlines) && p.Inlines[i].Kind == model.Text; i++ {
		rest = p.Inlines[i].Text
	}
	if c, _ := utf8.DecodeRuneInString(rest); !strings.ContainsRune(" \u00A0\t", c) {
		return ""
	}
	for i := range p.Inlines {
		t := p.Inlines[i].Text
		if i == 0 {
			t = text[n:]
		}
		for _, c := range t {
			if boxes[string(c)] != "" {
				return ""
			}
		}
	}
	return box
}

// wordStyle returns the style that a paragraph has in Word.
func (w *writer) wordStyle(p *model.Paragraph) *wml.Style {
	if st := w.wordStyles[p]; st != nil {
		return st
	}
	return p.Style
}

// planner goes through the document with the lists that are open, and with
// the counters as a browser has them.
type planner struct {
	*writer
	def  *listDef // of the open lists, or nil
	open []openList
	// counts holds the counters of each class, which stay for a list that
	// goes on, and plain the last number of the lists without a class, by
	// depth, with the list it is from.
	counts map[string]*[wml.Levels]int
	plain  [wml.Levels]struct {
		list  *wml.AbstractNum
		count int
	}
	lastOf  map[string]*wml.AbstractNum // the list that each class was used for last
	byRules map[string]string           // classes by their rules
	class   int                         // the number of classes so far
	prev    *item                       // the paragraph before, when it is in a list
}

// openList is one of the lists that are open.
type openList struct {
	left  int  // where the text of its open item stands
	want  int  // and where the text of most of its items does
	count int  // of the items of a list without a class
	real  bool // the open item has content of its own
}

// blocks goes through blocks in the order of the text.
func (p *planner) blocks(blocks []model.Block) {
	for _, b := range blocks {
		switch {
		case b.Para != nil:
			p.paragraph(b.Para)
		case b.Table != nil:
			p.apart()
			for _, row := range b.Table.Rows {
				for _, c := range row.Cells {
					p.blocks(c.Blocks)
					p.apart()
				}
			}
		default:
			p.end()
		}
	}
}

// apart ends the lists at the edge of a table or a cell. A browser counts the
// lists inside a cell apart from those outside it, so no list goes on over
// such an edge: one that Word counts on starts at its number instead.
func (p *planner) apart() {
	p.end()
	clear(p.counts)
	clear(p.lastOf)
	clear(p.plain[:])
}

func (p *planner) end() {
	p.close(0)
	p.def = nil
	if p.prev != nil {
		p.prev.last = true
	}
	p.prev = nil
}

// close ends all lists but n.
func (p *planner) close(n int) {
	for i := len(p.open) - 1; i >= n; i-- {
		if p.def != nil && p.def.plain && p.def.tag(p.def.base+i) == "ol" {
			p.plain[i].list, p.plain[i].count = p.def.list, p.open[i].count
		}
	}
	p.open = p.open[:min(n, len(p.open))]
}

func (p *planner) paragraph(para *model.Paragraph) {
	n := para.Number
	if n != nil && p.defs[n.Levels] == p.outline {
		p.end()
		return
	}
	var it *item
	switch {
	case n != nil:
		it = p.number(para, n)
	case p.ticked(para) != "":
		it = p.tick(para)
	default:
		it = p.inside(para)
	}
	if it == nil {
		p.end()
		return
	}
	it.first = p.prev == nil || it.keep == 0
	if it.first && p.prev != nil {
		p.prev.last = true
	}
	p.items[para], p.prev = it, it
}

// inside puts a paragraph without a number into the item whose text it stands
// below.
func (p *planner) inside(para *model.Paragraph) *item {
	if p.def == nil || level(para) > 0 || para.Props.PageBreakBefore == wml.On {
		return nil
	}
	for i := len(p.open) - 1; i >= 0; i-- {
		if o := &p.open[i]; o.real && o.left > 0 && o.left == para.Props.IndStart.V && para.Props.FirstLine.V >= 0 {
			p.close(i + 1)
			p.unstyle(para)
			return &item{keep: i + 1, same: true, left: o.left, text: p.def.level[p.def.base+i].text}
		}
	}
	return nil
}

// tick makes an item of a check list.
func (p *planner) tick(para *model.Paragraph) *item {
	left := para.Props.IndStart.V
	if !p.checks {
		p.checks, p.checkLeft = true, left
	}
	it := &item{left: p.checkLeft, box: p.ticked(para)}
	if shift := left - p.checkLeft; shift != 0 {
		it.attrs = attribute("style", "margin-inline-start: "+points(shift, 20))
		it.left = left
	}
	if p.def == checkList && len(p.open) == 1 {
		it.keep = 1
	} else {
		p.end()
		p.def, p.open = checkList, []openList{{}}
		it.opens = []listTag{{"ul", ` class="checklist"`, it.attrs}}
	}
	p.open[0].left, p.open[0].real = it.left, true
	// The box and the space after it are written by the writer.
	_, size := utf8.DecodeRuneInString(para.Inlines[0].Text)
	para.Inlines[0].Text = para.Inlines[0].Text[size:]
	for i := range para.Inlines {
		if t := &para.Inlines[i]; t.Kind == model.Text {
			if t.Text = strings.TrimLeft(t.Text, " \u00A0\t"); t.Text != "" {
				break
			}
		}
	}
	para.Inlines = slices.DeleteFunc(para.Inlines, func(in model.Inline) bool {
		return in.Kind == model.Text && in.Text == "" && len(in.Marks) == 0
	})
	return it
}

// checkList stands for the lists with boxes to tick.
var checkList = &listDef{}

// number makes an item of a numbered paragraph or one with a bullet.
func (p *planner) number(para *model.Paragraph, n *model.Number) *item {
	d := p.defs[n.Levels]
	if d.level[n.Level].kind == "" {
		p.asText(para, n.Label)
		return nil
	}
	depth := n.Level - d.base
	shown := d.shows(n)
	if d.class == "" && !d.plain {
		p.nameClass(d)
	}

	// The lists that stay open, if the numbers come out right in them.
	it := &item{}
	if p.def == d || p.def != nil && p.def != checkList && p.def.list == d.list && p.def.class == d.class && p.def.plain == d.plain {
		p.close(depth + 1)
		it.keep = len(p.open)
		for k := range it.keep {
			if shown && !p.right(d, k, n) {
				it.keep = 0
			}
		}
	}
	if it.keep == 0 {
		p.end()
	}
	p.def = d

	li := ""
	if !shown {
		li = " data-no-number"
		p.asText(para, n.Label)
	}
	if it.keep > 0 && it.keep == depth+1 {
		it.attrs = li + p.place(d, depth, para)
	} else {
		for k := it.keep; k <= depth; k++ {
			tag := listTag{tag: d.tag(d.base + k), attrs: p.begin(d, k, n, k == depth && shown), item: " data-no-number"}
			if k == depth {
				tag.item = li + p.place(d, k, para)
			}
			it.opens = append(it.opens, tag)
		}
	}
	p.open[depth].real = true
	if shown {
		p.count(d, n)
	}
	it.left, it.text = p.open[depth].left, d.level[n.Level].text
	return it
}

// right reports whether an item in the open list at depth k gets its number.
// A list above the item has to be at the number that Word has there.
func (p *planner) right(d *listDef, k int, n *model.Number) bool {
	level := d.base + k
	if d.tag(level) == "ul" || !d.countsAt(n, level) {
		return true
	}
	have := p.open[k].count
	if !d.plain {
		have = p.counts[d.class][level]
	}
	if level == n.Level {
		return have+1 == n.Counts[level]
	}
	return d.plain || have == n.Counts[level]
}

// begin opens a list at depth k for an item, and returns its attributes. own
// says that the item is one of this list, and not of one inside it.
func (p *planner) begin(d *listDef, k int, n *model.Number, own bool) string {
	level := d.base + k
	o := openList{want: p.leftOf(d, k)}
	o.left = o.want
	defer func() { p.open = append(p.open, o) }()

	attrs := ""
	if k == 0 && !d.plain {
		attrs = attribute("class", d.class)
	}
	if d.plain {
		ordered := 0
		for i := d.base; i < level; i++ {
			if d.tag(i) == "ol" {
				ordered++
			}
		}
		if _, typ, _ := d.plainKind(level, ordered); typ != "" && typ != "1" && d.used[level] {
			attrs += attribute("type", typ)
		}
	}
	need := n.Counts[level] - 1 // the count before the next item
	if !own && level < n.Level {
		need++
	}
	if d.plain {
		last := &p.plain[k]
		switch {
		case d.tag(level) == "ul" || level == n.Level && !own || !d.countsAt(n, level):
		case need == 0:
		case last.list == d.list && last.count == need:
			attrs, o.count = attrs+" data-continue", need
		default:
			attrs, o.count = attrs+attribute("start", strconv.Itoa(need+1)), need
		}
		return attrs
	}

	c := p.counts[d.class]
	if k == 0 {
		// The list goes on where the one before it stopped, if that gives
		// this item its numbers, and else starts anew.
		goesOn := c != nil && p.lastOf[d.class] == d.list && d.tag(d.base) == "ol"
		for i := d.base; goesOn && i <= n.Level; i++ {
			goesOn = d.tag(i) == "ul" || !d.countsAt(n, i) || i < n.Level && c[i] == n.Counts[i] || i == n.Level && c[i]+1 == n.Counts[i]
		}
		goesOn = goesOn && c[d.base] != d.resetTo(d.base)
		if goesOn {
			return attrs + " data-continue"
		}
		c = new([wml.Levels]int)
		for i := range c {
			c[i] = d.resetTo(i)
		}
		p.counts[d.class], p.lastOf[d.class] = c, d.list
	}
	if d.tag(level) == "ol" && d.countsAt(n, level) && c[level] != need && (own || level < n.Level) {
		c[level] = need
		attrs += attribute("start", strconv.Itoa(need+1))
		p.starts[start{d.class, level, need + 1}] = true
	}
	return attrs
}

// start is a list that begins at a number of its own, for which browsers need
// a rule.
type start struct {
	class     string
	level, at int
}

// count moves the counters on as a browser does for an item.
func (p *planner) count(d *listDef, n *model.Number) {
	if d.plain {
		p.open[n.Level-d.base].count++
		return
	}
	c := p.counts[d.class]
	c[n.Level]++
	for m := n.Level + 1; m < wml.Levels; m++ {
		if d.levels[m].RestartsAfter(m, n.Level) {
			c[m] = d.resetTo(m)
		}
	}
}

// leftOf returns where the text of a list at depth k stands inside the open
// lists: the indent of the items it is in and its own.
func (p *planner) leftOf(d *listDef, k int) int {
	if k == 0 {
		return d.width(p.writer, 0)
	}
	return p.open[k-1].left + d.width(p.writer, k)
}

// width is the indent that a list at depth k adds.
func (d *listDef) width(w *writer, k int) int {
	if d.plain {
		return w.step
	}
	left := d.level[d.base+k].left
	if k > 0 {
		left -= d.level[d.base+k-1].left
	}
	return max(0, left)
}

// place moves an item that has another indent than its list.
func (p *planner) place(d *listDef, k int, para *model.Paragraph) string {
	o := &p.open[k]
	o.left = para.Props.IndStart.V
	if o.left == o.want {
		return ""
	}
	return attribute("style", "margin-inline-start: "+points(o.left-o.want, 20))
}

// asText writes the number of a paragraph in front of its text.
func (w *writer) asText(para *model.Paragraph, label string) {
	w.texts++
	direct := para.Props.Mark
	in := model.Inline{Kind: model.Text, Text: label + "\t", Direct: &direct, Format: para.Mark}
	if len(para.Inlines) > 0 {
		in.Marks, para.Inlines[0].Marks = para.Inlines[0].Marks, nil
	}
	para.Inlines = append([]model.Inline{in}, para.Inlines...)
}

// nameClass gives a list its class: that of the same levels, if there is one.
func (p *planner) nameClass(d *listDef) {
	key := p.schemeRules(d, "")
	if d.class = p.byRules[key]; d.class != "" {
		return
	}
	for _, name := range []string{"clauses", "outline"} {
		if d.isKnown(name) && !slices.ContainsFunc(p.schemes, func(o *listDef) bool { return o.class == name }) {
			d.class = name
		}
	}
	if d.class == "" {
		p.class++
		d.class = "list-" + strconv.Itoa(p.class)
	}
	p.schemes = append(p.schemes, d)
	p.byRules[key] = d.class
}

// namedLists is the lists that have names.
var namedLists = map[string][]struct{ kind, text string }{
	"clauses": {{"decimal", "%1."}, {"decimal", "%1.%2"}, {"lower-alpha", "(%3)"}},
	"outline": {{"decimal", "%1"}, {"decimal", "%1.%2"}, {"decimal", "%1.%2.%3"}},
}

// isKnown reports whether the levels of a list are those of a name.
func (d *listDef) isKnown(name string) bool {
	levels := namedLists[name]
	if d.last >= len(levels) || name == "clauses" && d.last == 0 && !d.levels[1].Defined {
		return false // a list of 1., 2. and 3. is nothing special
	}
	for k, l := range levels {
		lv := &d.levels[k]
		if (lv.Defined || d.used[k]) && (cssKinds[lv.Format] != l.kind || strings.TrimSpace(lv.Text) != l.text) {
			return false
		}
		if d.used[k] && lv.Legal && k > 0 {
			return false
		}
	}
	return true
}
