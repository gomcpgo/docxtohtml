package html

import (
	"slices"
	"strconv"
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/model"
	"github.com/gomcpgo/docxtohtml/internal/wml"
)

// numberStyles finds the list whose numbers belong to styles, such as that of
// numbered headings, and gives each style in it the number that most of its
// paragraphs have. A paragraph with another number, or with none, gets a
// style of its own, since HTML has no number for a single paragraph.
func (w *writer) numberStyles(doc *model.Document) {
	w.numbers = map[*wml.Style]int{}
	if w.outline = w.findOutline(doc); w.outline == nil {
		return
	}
	d := w.outline
	d.base = 0

	// The numbers that a browser would show, and those that are text.
	numbers := map[*model.Paragraph]int{}
	var counts [wml.Levels]int
	for k := range counts {
		counts[k] = d.resetTo(k)
	}
	// A level above the first number of the document has no number itself, and
	// Word counts it as if it had.
	for _, b := range doc.Blocks {
		if b.Para != nil && b.Para.Number != nil && w.defs[b.Para.Number.Levels] == d {
			copy(counts[:b.Para.Number.Level], b.Para.Number.Counts[:])
			break
		}
	}
	d.from = counts
	uses := map[*wml.Style]map[int]int{}
	for _, b := range doc.Blocks {
		if b.Para == nil {
			continue
		}
		p, n := b.Para, b.Para.Number
		if n != nil && w.defs[n.Levels] == d {
			k := n.Level
			ok := d.shows(n)
			for _, part := range d.pattern(k) {
				if part.text == "" && part.level != k {
					ok = ok && counts[part.level] == n.Counts[part.level]
				}
			}
			if ok = ok && counts[k]+1 == n.Counts[k]; ok {
				numbers[p] = k + 1
				counts[k]++
				for m := k + 1; m < wml.Levels; m++ {
					if d.levels[m].RestartsAfter(m, k) {
						counts[m] = d.resetTo(m)
					}
				}
				if u := &d.level[k]; !u.inText {
					p.Props.FirstLine = wml.Opt{V: u.text, Set: true}
				}
			} else {
				w.asText(p, n.Label)
			}
		}
		if uses[p.Style] == nil {
			uses[p.Style] = map[int]int{}
		}
		uses[p.Style][numbers[p]]++
	}

	type variant struct {
		style  *wml.Style
		number int
	}
	variants := map[variant]*wml.Style{}
	own := map[*wml.Style]bool{}
	for _, b := range doc.Blocks {
		p := b.Para
		if p == nil || len(uses[p.Style]) == 1 && uses[p.Style][0] > 0 {
			continue // a style without numbers
		}
		v := variant{p.Style, numbers[p]}
		if variants[v] == nil {
			most := 0
			for n, count := range uses[p.Style] {
				if best := uses[p.Style][most]; count > best || count == best && n > most {
					most = n
				}
			}
			if p.Style == w.Styles.Normal {
				most = 0 // its rule is that of every paragraph
			}
			// The rule of Normal, or of a style of which most have no number,
			// stays as it is.
			variants[variant{p.Style, most}] = p.Style
			if variants[v] == nil {
				name := p.Style.Name
				if p.Style.Heading() > 0 {
					name = "H" + name[1:] // Word shows "heading 1" so
				}
				if v.number > 0 {
					name += " level " + strconv.Itoa(v.number)
				} else {
					name += " without number"
				}
				variants[v] = w.Styles.Derive(p.Style, name)
			}
		}
		st := variants[v]
		if (v.number > 0 || st != p.Style) && !own[st] {
			own[st] = true
			if st != p.Style {
				st.SetIndent(p.Props.IndStart.V, p.Props.FirstLine.V)
			} else {
				defer st.SetIndent(p.Props.IndStart.V, p.Props.FirstLine.V)
			}
			w.numbers[st] = v.number
		}
		if st != p.Style {
			w.wordStyles[p], p.Style = p.Style, st
		}
	}
}

// findOutline returns the list that has the numbers of styles, or nil. It is
// the one that numbers the most headings on its first level, and else the one
// whose levels each have a style.
func (w *writer) findOutline(doc *model.Document) *listDef {
	type count struct {
		first, headings int // paragraphs at the first level, and headings of those
		all             int
		direct          int // numbers that do not come from a style
		styles          [wml.Levels][]*wml.Style
	}
	counts := map[*listDef]*count{}
	for _, b := range doc.Blocks {
		if b.Para == nil || b.Para.Number == nil {
			continue
		}
		p, n := b.Para, b.Para.Number
		d := w.defs[n.Levels]
		c := counts[d]
		if c == nil {
			c = &count{}
			counts[d] = c
		}
		c.all++
		if !n.FromStyle {
			c.direct++
		}
		if !slices.Contains(c.styles[n.Level], p.Style) {
			c.styles[n.Level] = append(c.styles[n.Level], p.Style)
		}
		if n.Level == d.minLevel() {
			c.first++
			if level(p) > 0 {
				c.headings++
			}
		}
	}
	var best *listDef
	score := 0
	for _, d := range w.defOrder {
		c := counts[d]
		if slices.ContainsFunc(d.level[:], func(u levelUse) bool { return u.kind == "bullet" && u.indents != nil }) {
			continue
		}
		s := 0
		if c.headings*2 > c.first {
			s = 1000000 + c.headings
		} else if c.direct == 0 {
			levels, shared := 0, false
			for _, st := range c.styles {
				if len(st) > 0 {
					levels++
				}
				shared = shared || len(st) > 1 || len(st) == 1 && strings.HasPrefix(strings.ToLower(st[0].Name), "list ")
			}
			if levels > 1 && !shared {
				s = c.all
			}
		}
		if s > score {
			best, score = d, s
		}
	}
	return best
}

// minLevel is the first level in use.
func (d *listDef) minLevel() int { return slices.Index(d.used[:], true) }

// numberValue is the number of a level as the styles of the head state it:
// its pattern, and its kind of number.
func (d *listDef) numberValue(k int) string {
	var sb strings.Builder
	for _, p := range d.pattern(k) {
		if p.text != "" {
			sb.WriteString(p.text)
		} else {
			sb.WriteString("%" + strconv.Itoa(p.level-d.base+1))
		}
	}
	kind := d.level[k].kind
	if kind == "bullet" {
		return labelString(d.level[k].label) + " bullet"
	}
	if kind == "" {
		kind = "decimal"
	}
	return labelString(sb.String()) + " " + kind
}
