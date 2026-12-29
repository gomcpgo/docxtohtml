package html

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gomcpgo/docxtohtml/internal/model"
	"github.com/gomcpgo/docxtohtml/internal/numfmt"
	"github.com/gomcpgo/docxtohtml/internal/wml"
)

// Word has no lists, only paragraphs that each say which list and level they
// belong to. This file works out the lists of HTML from them before anything
// is written, and the numbers that a browser will show: they come from CSS
// counters, and have to be those that Word shows.

const (
	step    = 720 // the usual indent from one level to the next, in twips
	hanging = 360 // and from the number to the text
)

// listDef is a list definition of the document, as its paragraphs use it.
type listDef struct {
	list   *wml.AbstractNum
	levels *[wml.Levels]wml.Level
	// base is the first level that counts for HTML, where a list never uses
	// the ones above it, and last the deepest one in use.
	base, last int
	used       [wml.Levels]bool
	level      [wml.Levels]levelUse
	// owner is whose levels these are: those of the list itself, or of one
	// that was joined to it.
	owner [wml.Levels]*[wml.Levels]wml.Level
	// from is the counts at the start of the document, for a list whose
	// numbers belong to styles.
	from [wml.Levels]int
	// plain is a list that needs no class. class is that of any other.
	plain bool
	class string
}

// levelUse is what the paragraphs at one level have in common.
type levelUse struct {
	left, first int           // where the text and the number stand, in twips
	text        int           // where the first line of text begins, from left
	label       string        // the longest
	kind        string        // of number in CSS: "decimal", or "bullet", or "" for one that CSS does not have
	format      *wml.RunProps // of the number
	inText      bool          // the number is in the line, and not beside the text
	indents     map[[2]int]int
	looks       map[look]int
}

// item is the place of a paragraph in the lists of HTML.
type item struct {
	// keep is the number of lists that stay open before the paragraph, and
	// opens the ones that begin with it, each inside the item before.
	keep  int
	opens []listTag
	// same says that the paragraph goes on in the item that is open.
	same bool
	// attrs is those of the item, where opens is empty.
	attrs string
	// left is the indent that the text of the item has from its lists, and
	// text that of its first line, which all its paragraphs take on.
	left, text int
	// first and last mark the ends of the outermost list.
	first, last bool
	box         string // the box to tick that it begins with, as HTML
}

// listTag is a list and its first item.
type listTag struct{ tag, attrs, item string }

// cssKinds is the kinds of number that CSS has too.
var cssKinds = map[string]string{
	"decimal": "decimal", "decimalZero": "decimal-leading-zero", "lowerLetter": "lower-alpha", "upperLetter": "upper-alpha",
	"lowerRoman": "lower-roman", "upperRoman": "upper-roman", "lowerGreek": "lower-greek", "none": "none",
}

// cssNumber writes a number as a browser does.
func cssNumber(n int, kind string) string {
	switch kind {
	case "none":
		return ""
	case "lower-alpha", "upper-alpha", "lower-greek":
		if n < 1 {
			break
		}
		// CSS counts alphabetically. After z comes aa and then ab.
		letters := []rune("abcdefghijklmnopqrstuvwxyz")
		if kind == "lower-greek" {
			letters = []rune("αβγδεζηθικλμνξοπρστυφχψω")
		}
		s := ""
		for ; n > 0; n = (n - 1) / len(letters) {
			s = string(letters[(n-1)%len(letters)]) + s
		}
		if kind == "upper-alpha" {
			s = strings.ToUpper(s)
		}
		return s
	case "lower-roman", "upper-roman":
		if n < 1 || n > 3999 {
			break
		}
		for format, k := range cssKinds {
			if k == kind {
				s, _ := numfmt.Format(n, format, "")
				return s
			}
		}
	case "decimal-leading-zero":
		if n < 10 {
			return "0" + strconv.Itoa(n)
		}
	}
	return strconv.Itoa(n)
}

// part is a piece of the pattern of a number: text, or the number of a level.
type part struct {
	text  string
	level int // when text is ""
}

// pattern takes the pattern of a level apart: "(%3)" is "(", the third level
// and ")". Levels that show nothing are left out, as Word does.
func (d *listDef) pattern(k int) []part {
	var out []part
	text := d.levels[k].Text
	add := func(s string) {
		if s == "" {
			return
		}
		if n := len(out); n > 0 && out[n-1].text != "" {
			out[n-1].text += s
		} else {
			out = append(out, part{text: s})
		}
	}
	for {
		i := strings.IndexByte(text, '%')
		if i < 0 || i+1 == len(text) {
			break
		}
		add(text[:i])
		if c := text[i+1]; c >= '1' && c <= '9' {
			if f := d.levels[c-'1'].Format; f != "bullet" && f != "none" {
				out = append(out, part{level: int(c - '1')})
			}
		} else {
			add("%")
			text = text[i+1:]
			continue
		}
		text = text[i+2:]
	}
	add(text)
	if n := len(out); n > 0 {
		if out[0].text != "" {
			out[0].text = strings.TrimLeft(out[0].text, " \t\u00A0")
		}
		if out[n-1].text != "" {
			out[n-1].text = strings.TrimRight(out[n-1].text, " \t\u00A0")
		}
	}
	return out
}

// partKind returns the kind of number that a level has in the pattern of
// level k.
func (d *listDef) partKind(k, level int) string {
	if d.levels[k].Legal {
		return "decimal"
	}
	return cssKinds[d.levels[level].Format]
}

// cssLabel is the number that a browser shows at level k for some counts, or
// false when the pattern has something that CSS does not.
func (d *listDef) cssLabel(k int, counts *[wml.Levels]int) (string, bool) {
	var sb strings.Builder
	for _, p := range d.pattern(k) {
		if p.text != "" {
			sb.WriteString(p.text)
			continue
		}
		kind := d.partKind(k, p.level)
		if kind == "" || p.level > k {
			return "", false
		}
		sb.WriteString(cssNumber(counts[p.level], kind))
	}
	return strings.Join(strings.Fields(sb.String()), " "), true
}

// shows reports whether a browser shows the label of a paragraph, given the
// right counts.
func (d *listDef) shows(n *model.Number) bool {
	if d.level[n.Level].kind == "bullet" {
		return n.Label == d.level[n.Level].label
	}
	label, ok := d.cssLabel(n.Level, &n.Counts)
	return ok && label == strings.Join(strings.Fields(n.Label), " ")
}

// resetTo is the count of a level before its first item.
func (d *listDef) resetTo(k int) int { return d.levels[k].Start - 1 }

// define collects the list definitions of the document and what their
// paragraphs have in common.
func (w *writer) define(doc *model.Document) {
	w.defs = map[*[wml.Levels]wml.Level]*listDef{}
	for p := range model.Paragraphs(doc.Blocks) {
		if p == nil || p.Number == nil {
			continue
		}
		n := p.Number
		if n.Label == "" {
			p.Number = nil // a list that only indents
			continue
		}
		d := w.defs[n.Levels]
		if d == nil {
			d = &listDef{list: n.List, levels: n.Levels, base: wml.Levels}
			w.defs[n.Levels] = d
			w.defOrder = append(w.defOrder, d)
		}
		u := &d.level[n.Level]
		if !d.used[n.Level] {
			d.used[n.Level], d.owner[n.Level] = true, n.Levels
			u.indents, u.looks = map[[2]int]int{}, map[look]int{}
			lv := &n.Levels[n.Level]
			if u.kind = cssKinds[lv.Format]; lv.Format == "bullet" || lv.Picture {
				u.kind = "bullet"
			}
			u.inText = lv.Suffix != "" || p.Props.Align == "center" || p.Props.Align == "right" || p.Props.Align == "end"
		}
		d.base, d.last = min(d.base, n.Level), max(d.last, n.Level)
		if utf8.RuneCountInString(n.Label) > utf8.RuneCountInString(u.label) {
			u.label = n.Label
		}
		u.indents[[2]int{p.Props.IndStart.V, p.Props.FirstLine.V}]++
		// The numbers look like those of most items.
		f := w.labelFormat(p, &n.Levels[n.Level])
		l := w.textLook(f, f.IsComplex())
		if u.looks[l]++; u.format == nil || u.looks[l] > u.looks[w.textLook(u.format, u.format.IsComplex())] {
			u.format = f
		}
	}
	w.joinLists(doc)
	for _, d := range w.defOrder {
		for k := range d.levels {
			u := &d.level[k]
			if !d.used[k] {
				if u.left = d.levels[k].Para.IndStart.V; !d.levels[k].Para.IndStart.Set {
					u.left = step * (k + 1)
				}
				if u.first = d.levels[k].Para.FirstLine.V; !d.levels[k].Para.FirstLine.Set {
					u.first = -hanging
				}
				if u.kind = cssKinds[d.levels[k].Format]; d.levels[k].Format == "bullet" {
					u.kind = "bullet"
				}
				u.format = ptr(w.Styles.ResolveRun(w.Styles.Normal, d.levels[k].Run, nil))
				continue
			}
			most := 0
			for at, n := range u.indents {
				if n > most || n == most && (at[0] < u.left || at[0] == u.left && at[1] < u.first) {
					most, u.left, u.first = n, at[0], at[1]
				}
			}
			for _, part := range d.pattern(k) {
				if part.text == "" && u.kind != "bullet" {
					d.base = min(d.base, part.level)
				}
			}
			u.text = textStart(u.left, u.first, labelWidth(u.label, u.format), d.levels[k].Para.Tabs)
		}
	}
}

// joinLists makes one list of two where the items of one stand below those of
// the other, at a deeper level. Some programs write each inner list as a list
// of its own.
func (w *writer) joinLists(doc *model.Document) {
	var prev *model.Paragraph
	for p := range model.Paragraphs(doc.Blocks) {
		if p == nil || p.Number == nil {
			prev = nil
			continue
		}
		if prev != nil {
			outer, inner := w.defs[prev.Number.Levels], w.defs[p.Number.Levels]
			if outer != inner && inner.minLevel() > outer.minLevel() && p.Number.Level <= prev.Number.Level+1 && outer.canTake(inner) {
				w.join(outer, inner)
			}
		}
		prev = p
	}
}

// canTake reports whether the levels of two lists can be those of one.
func (d *listDef) canTake(inner *listDef) bool {
	for k := range d.levels {
		if !inner.used[k] {
			continue
		}
		for _, part := range inner.pattern(k) {
			if part.text == "" && part.level != k && inner.level[k].kind != "bullet" {
				return false // its numbers show levels of its own
			}
		}
		if d.used[k] && !sameLevel(&d.levels[k], &inner.levels[k]) {
			return false
		}
	}
	return true
}

func sameLevel(a, b *wml.Level) bool {
	return a.Format == b.Format && a.Text == b.Text && a.Suffix == b.Suffix && a.Legal == b.Legal && a.Run == b.Run &&
		a.Para.IndStart == b.Para.IndStart && a.Para.FirstLine == b.Para.FirstLine
}

func (w *writer) join(d, inner *listDef) {
	levels := *d.levels
	for k := range levels {
		if !inner.used[k] {
			continue
		}
		if d.used[k] {
			for at, n := range inner.level[k].indents {
				d.level[k].indents[at] += n
			}
			continue
		}
		levels[k], d.level[k], d.owner[k], d.used[k] = inner.levels[k], inner.level[k], inner.owner[k], true
		d.last = max(d.last, k)
	}
	d.levels = &levels
	for of, def := range w.defs {
		if def == inner {
			w.defs[of] = d
		}
	}
	w.defOrder = slices.DeleteFunc(w.defOrder, func(o *listDef) bool { return o == inner })
}

// countsAt reports whether the counts of a paragraph are those of level k here:
// in joined lists only those of its own.
func (d *listDef) countsAt(n *model.Number, k int) bool {
	return d.owner[k] == nil || d.owner[k] == d.owner[n.Level]
}

// labelFormat returns the formatting of the number of a paragraph: that of
// its mark, and on top what the level says.
func (w *writer) labelFormat(p *model.Paragraph, lv *wml.Level) *wml.RunProps {
	f := lv.Run.Over(p.Mark)
	if lv.Format == "bullet" {
		// The bullet is an ordinary character now.
		f.Ascii, f.HAnsi, f.EastAsia, f.Complex = w.normal.Ascii, w.normal.HAnsi, w.normal.EastAsia, w.normal.Complex
	}
	return &f
}

// labelWidth estimates the width of a number, in twips.
func labelWidth(label string, f *wml.RunProps) int {
	em := 0.0
	for _, c := range label {
		switch {
		case strings.ContainsRune(".,:;()[]-iIlj| ", c):
			em += 0.3
		case c >= 'A' && c <= 'Z', c >= 0x2E80:
			em += 0.68
		default:
			em += 0.52
		}
	}
	return int(em * float64(fontHeight(f, false)) * 10)
}

// textStart returns where the text after a number begins, from the indent:
// at the indent when there is room for the number before it, and otherwise at
// the next tab stop, as in Word.
func textStart(left, first, width int, tabs []wml.Tab) int {
	end := left + first + width
	if end <= left {
		return 0
	}
	for _, t := range tabs {
		if t.Pos >= end && t.Align != "clear" {
			return t.Pos - left
		}
	}
	return (end/step+1)*step - left
}

// plainKind returns the kind of list that HTML has without a class for level
// k, when the levels above have ordered lists: the tag, the type attribute,
// and whether there is one.
func (d *listDef) plainKind(k, ordered int) (tag, typ string, ok bool) {
	u, lv := &d.level[k], &d.levels[k]
	if u.kind == "bullet" {
		n := map[string]int{"\u2022": 0, "\u25CF": 0, "\u00B7": 0, "o": 1, "\u25E6": 1, "\u25CB": 1, "\u25AA": 2, "\u25A0": 2}
		shape, known := n[u.label]
		return "ul", "", known && (shape == min(k-d.base, 2) || k-d.base > 2)
	}
	if lv.Suffix != "" || lv.Text != "%"+strconv.Itoa(k+1)+"." {
		return "", "", false
	}
	typ = map[string]string{"decimal": "1", "lower-alpha": "a", "upper-alpha": "A", "lower-roman": "i", "upper-roman": "I"}[u.kind]
	if typ == []string{"1", "a", "i"}[min(ordered, 2)] {
		return "ol", "", true
	}
	// The type 1 is not written, since it says nothing on the first level.
	return "ol", typ, typ != "" && typ != "1"
}

// tag is the element of a list at level k.
func (d *listDef) tag(k int) string {
	if d.level[k].kind == "bullet" || !d.used[k] && d.levels[k].Format == "bullet" {
		return "ul"
	}
	return "ol"
}

// canBePlain reports whether a list looks like one that has no class, but for
// the indent of its levels, which is the same from each to the next.
func (w *writer) canBePlain(d *listDef) bool {
	ordered := 0
	normal := w.textLook(w.normal, false)
	if normal[textColor] == propInfo[textColor].none {
		normal[textColor] = ""
	}
	for k := d.base; k <= d.last; k++ {
		if !d.used[k] {
			if d.tag(k) == "ol" {
				ordered++
			}
			continue
		}
		tag, _, ok := d.plainKind(k, ordered)
		u := &d.level[k]
		if !ok || u.text != 0 || u.first > -200 || u.first < -500 || u.left != d.level[d.base].left+(k-d.base)*d.indent() {
			return false
		}
		l := w.textLook(u.format, u.format.IsComplex())
		if l[textColor] == propInfo[textColor].none {
			l[textColor] = ""
		}
		if tag == "ul" {
			l[fontFamily] = normal[fontFamily]
			// Word often gives a bullet a size of its own, which does not show.
			if a, b := fontHeight(u.format, false), fontHeight(w.normal, false); a*4 >= b*3 && a*3 <= b*4 {
				l[fontSize] = normal[fontSize]
			}
		}
		if l != normal {
			return false
		}
		if tag == "ol" {
			ordered++
		}
	}
	return true
}

// indent is the indent of the first level.
func (d *listDef) indent() int { return d.level[d.base].left }
