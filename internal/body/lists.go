// Copied from github.com/gomcpgo/undocx at commit 5d50a87 and adapted. A fix
// made here is likely needed there too.

package body

import (
	"strings"
	"unicode/utf8"

	"github.com/gomcpgo/docxtohtml/internal/diag"
	"github.com/gomcpgo/docxtohtml/internal/model"
	"github.com/gomcpgo/docxtohtml/internal/numfmt"
	"github.com/gomcpgo/docxtohtml/internal/symbols"
	"github.com/gomcpgo/docxtohtml/internal/wml"
)

// Warning codes for numbering.
const (
	WarnNumbering    = "numbering"
	WarnNumberFormat = "number-format"
)

// lists keeps the counters of the document's lists as the paragraphs go by.
//
// The counters belong to a list definition (w:abstractNum), not to a
// numbering instance (w:num): two instances of one definition count on from
// each other, as Word and LibreOffice both number them. An instance with a
// w:startOverride restarts the levels it names the first time a paragraph
// uses it, and only then.
type lists struct {
	numbering *wml.Numbering
	styles    *wml.Styles
	counters  map[*wml.AbstractNum]*counters
	seen      map[int]bool // numbering instances already used

	missing int            // paragraphs whose numbering is not defined
	formats map[string]int // labels in a number format not supported
}

type counters struct {
	def     *wml.AbstractNum
	count   [wml.Levels]int
	used    [wml.Levels]bool // the level has a number since it last restarted
	pending [wml.Levels]int  // a start override waiting for the level's next use, plus one
	// last is the level the previous paragraph of the list counted at,
	// plus one, or 0 before the first.
	last int
}

func newLists(n *wml.Numbering, s *wml.Styles) *lists {
	return &lists{numbering: n, styles: s, counters: map[*wml.AbstractNum]*counters{}, seen: map[int]bool{}, formats: map[string]int{}}
}

// number works out the label of a paragraph and moves the counters on. It
// is called once for every paragraph of the document in order, including
// empty ones: Word gives an empty numbered paragraph its number.
func (l *lists) number(props *wml.ParaProps) *model.Number {
	pr, fromStyle := l.styles.Numbering(props)
	if !pr.HasID || pr.ID == 0 {
		// numId 0 switches off numbering that a style would give.
		return nil
	}
	num, level := pr.ID, min(pr.Level, wml.Levels-1)
	inst := l.numbering.Num(num)
	var def *wml.AbstractNum
	if inst != nil {
		def = l.numbering.Definition(inst, l.styles)
	}
	if def == nil {
		l.missing++
		return nil
	}
	if def.Single {
		level = 0
	}
	levels := l.numbering.Levels(inst, def)
	c := l.counters[def]
	if c == nil {
		c = &counters{def: def}
		l.counters[def] = c
	}
	// A level past the last one the list defines counts as the level after
	// the one the previous paragraph of the list counted at, or as the first
	// level when it comes first, and counts nothing when that level is past
	// the end too. A level inside the list that the list leaves out counts
	// as itself. Either way the paragraph shows no label. This is what Word
	// does with documents built for the purpose; the standard does not say.
	defined := levels[level].Defined
	if n := definedLevels(levels); level >= n {
		level = c.last
		if level >= n {
			c.last = level + 1
			return nil
		}
	}
	c.last = level + 1
	if !l.seen[num] {
		l.seen[num] = true
		for i, o := range inst.Overrides {
			if o.HasStart {
				c.used[i], c.pending[i] = false, o.Start+1
			}
		}
	}
	// A level above this one that has no number yet takes its start value,
	// so that an item at level 2 straight after the start of a list reads
	// 1.1, and counts as used: the next item at level 1 is 2.
	for k := range level {
		if !c.used[k] {
			c.use(k, levels)
		}
	}
	c.use(level, levels)
	it := &model.Number{List: def, Levels: levels, Level: level, Counts: c.count, Label: l.label(c, levels, level), FromStyle: fromStyle}
	if props.Section != nil && def.RestartAfterBreak {
		*c = counters{def: def}
	}
	if !defined {
		return nil
	}
	return it
}

// definedLevels returns the number of levels of a list up to the last one
// it defines.
func definedLevels(levels *[wml.Levels]wml.Level) int {
	for i := wml.Levels; i > 0; i-- {
		if levels[i-1].Defined {
			return i
		}
	}
	return 0
}

// use gives level k its next number, and restarts the levels below it that
// restart when k is used.
func (c *counters) use(k int, levels *[wml.Levels]wml.Level) {
	switch {
	case c.used[k]:
		c.count[k]++
	case c.pending[k] > 0:
		c.count[k], c.pending[k] = c.pending[k]-1, 0
	default:
		c.count[k] = levels[k].Start
	}
	c.used[k] = true
	for m := k + 1; m < wml.Levels; m++ {
		if c.def.Levels[m].RestartsAfter(m, k) {
			c.used[m] = false
		}
	}
}

// label fills in the pattern of a level.
func (l *lists) label(c *counters, levels *[wml.Levels]wml.Level, level int) string {
	lv := &levels[level]
	if lv.NoText || lv.Text == "" {
		return ""
	}
	if lv.Format == "bullet" || lv.Picture {
		return bullet(lv)
	}
	var sb strings.Builder
	text := lv.Text
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if ch != '%' || i+1 == len(text) || text[i+1] < '1' || text[i+1] > '9' {
			sb.WriteByte(ch)
			continue
		}
		k := int(text[i+1] - '1')
		i++
		if k > level {
			// Word ignores a pattern that refers to a level below its own
			// ([MS-OI29500] 17.9.11).
			return ""
		}
		format, custom := levels[k].Format, levels[k].Custom
		if format == "bullet" {
			// A bullet level has no number: "%1.%2.%3" over a bullet
			// at the second level reads "1..1".
			continue
		}
		if lv.Legal && format != "none" {
			format, custom = "decimal", ""
		}
		s, ok := numfmt.Format(c.count[k], format, custom)
		if !ok {
			l.formats[format]++
		}
		sb.WriteString(s)
	}
	return cleanLabel(sb.String())
}

// bullet returns the glyph of a bullet as a character. A bullet in a symbol
// font is a position in that font; one that has no Unicode equivalent, and a
// picture bullet, become "•".
func bullet(lv *wml.Level) string {
	if lv.Picture {
		return "•"
	}
	var sb strings.Builder
	for _, r := range lv.Text {
		pos, inFont := symbols.Position(r)
		switch {
		case inFont && symbols.Font(lv.Run.Ascii.Name):
			if m, ok := symbols.Map(lv.Run.Ascii.Name, pos); ok {
				r = m
			} else {
				r = '•'
			}
		case r >= 0xE000 && r <= 0xF8FF:
			r = '•' // a private-use character of a font we cannot name
		}
		sb.WriteRune(r)
	}
	return cleanLabel(sb.String())
}

// cleanLabel makes a label one line of ordinary characters.
func cleanLabel(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r' || r == 0xA0:
			return ' '
		case r < 0x20 || r == utf8.RuneError || r == 0xAD:
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

func (l *lists) report(log *diag.Log) {
	if l.missing > 0 {
		log.Add(WarnNumbering, "%d paragraphs refer to numbering that the document does not define, and are written without their numbers", l.missing)
	}
	for _, f := range sortedKeys(l.formats) {
		log.Add(WarnNumberFormat, "%d list labels use the number format %q, which is not supported, and were written in decimal", l.formats[f], f)
	}
}
