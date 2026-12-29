// Copied from github.com/gomcpgo/undocx at commit 5d50a87 and adapted. A fix
// made here is likely needed there too.

package wml

import (
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/xmlstream"
)

// Levels is the number of levels a list has: w:ilvl runs from 0 to 8.
const Levels = 9

// maxLvlText bounds the pattern of a label that is kept. Word allows 31
// characters after the numbers are filled in.
const maxLvlText = 256

// Level is one level of a list definition (w:lvl).
type Level struct {
	Defined bool
	// Start is the number the level counts from. The standard makes it 0
	// when the definition leaves it out.
	Start int
	// Format is the w:numFmt value, with a recognised custom counter
	// resolved to its name. Custom holds other w:format values, such as
	// "001, 002, 003, ...".
	Format, Custom string
	// Text is the pattern of the label: %1 to %9 stand for the numbers of
	// the levels. NoText reports that w:lvlText was missing.
	Text   string
	NoText bool
	// Restart is the w:lvlRestart value plus one, or 0 when it is unset:
	// 1 means the level never restarts, 2 that it restarts after level 1
	// is used (w:ilvl 0), and so on.
	Restart int
	// Legal reports w:isLgl: every number in the label is written in
	// decimal.
	Legal bool
	// Style is the ID of the paragraph style tied to this level.
	Style string
	// Suffix is what comes between the label and the text: "" for a tab,
	// "space" or "nothing".
	Suffix string
	// Para is the indents and tab stops of the paragraphs at this level, and
	// Run the formatting of the label.
	Para ParaProps
	Run  RunProps
	// Picture reports a picture bullet.
	Picture bool
}

// RestartsAfter reports whether a level, the one at m, starts again when the
// level at k is used. By default a level restarts when any level above it is
// used. With w:lvlRestart it restarts when the level it names or any above
// that is used, and with the value 0 never ([MS-OI29500] 17.9.10).
func (l *Level) RestartsAfter(m, k int) bool {
	switch v := l.Restart - 1; {
	case l.Restart == 0 || v > m:
		return k < m
	case v == 0:
		return false
	default:
		return k < v
	}
}

// AbstractNum is a list definition (w:abstractNum).
type AbstractNum struct {
	ID     int
	Levels [Levels]Level
	// StyleLink names a numbering style whose definition this one stands
	// for (w:numStyleLink).
	StyleLink string
	// RestartAfterBreak reports that the list starts again in each section
	// (w15:restartNumberingAfterBreak).
	RestartAfterBreak bool
	// Single is a definition of one level (w:multiLevelType "singleLevel").
	// Word counts and shows every paragraph of it on the first level,
	// whatever level the paragraph names.
	Single bool
}

// Override changes one level of a list for one numbering instance.
type Override struct {
	// Start, when HasStart, restarts the level at this number the first
	// time the instance is used (w:startOverride).
	Start    int
	HasStart bool
	// Level, when Defined, replaces the level's definition.
	Level Level
}

// Num is a numbering instance (w:num), which paragraphs refer to by its ID.
type Num struct {
	ID        int
	Abstract  int
	Overrides [Levels]Override
}

// Numbering is the numbering part of a document.
type Numbering struct {
	abstracts map[int]*AbstractNum
	nums      map[int]*Num
	levels    map[*Num]*[Levels]Level
}

// NoNumbering is the numbering of a document that has none.
func NoNumbering() *Numbering {
	return &Numbering{abstracts: map[int]*AbstractNum{}, nums: map[int]*Num{}, levels: map[*Num]*[Levels]Level{}}
}

// Num returns the numbering instance with the given ID, or nil.
func (n *Numbering) Num(id int) *Num {
	return n.nums[id]
}

// Abstract returns the list definition with the given ID, or nil.
func (n *Numbering) Abstract(id int) *AbstractNum {
	return n.abstracts[id]
}

// ReadNumbering reads the numbering part. On an error it returns what was
// read before it, which is still usable. The first definition of an ID
// wins; Word writes each ID once.
func ReadNumbering(x *xmlstream.Reader) (*Numbering, error) {
	n := NoNumbering()
	for {
		tok, err := x.Token()
		if err == io.EOF {
			return n, nil
		}
		if err != nil {
			return n, err
		}
		el, ok := tok.(xml.StartElement)
		if !ok || x.Depth() == 1 {
			continue
		}
		if x.Depth() != 2 || el.Name.Space != NS {
			if err := x.Skip(); err != nil {
				return n, err
			}
			continue
		}
		switch el.Name.Local {
		case "abstractNum":
			id, idOK := number(Attr(el, "abstractNumId"))
			a := &AbstractNum{ID: id}
			for _, at := range el.Attr {
				if at.Name.Local == "restartNumberingAfterBreak" {
					a.RestartAfterBreak = at.Value == "1" || at.Value == "true" || at.Value == "on"
				}
			}
			err := readAbstract(x, a)
			if _, dup := n.abstracts[id]; idOK && !dup {
				n.abstracts[id] = a
			}
			if err != nil {
				return n, err
			}
		case "num":
			id, idOK := number(Attr(el, "numId"))
			num := &Num{ID: id, Abstract: -1}
			err := readNum(x, num)
			if _, dup := n.nums[id]; idOK && !dup && num.Abstract >= 0 {
				n.nums[id] = num
			}
			if err != nil {
				return n, err
			}
		default:
			if err := x.Skip(); err != nil {
				return n, err
			}
		}
	}
}

func readAbstract(x *xmlstream.Reader, a *AbstractNum) error {
	return Children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "lvl":
			ilvl, ok := number(Attr(el, "ilvl"))
			var lvl Level
			err := readLevel(x, &lvl)
			if ok && ilvl < Levels && !a.Levels[ilvl].Defined {
				a.Levels[ilvl] = lvl
			}
			return err
		case "numStyleLink":
			a.StyleLink = Val(el)
		case "multiLevelType":
			a.Single = Val(el) == "singleLevel"
		}
		return x.Skip()
	})
}

func readNum(x *xmlstream.Reader, num *Num) error {
	return Children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "abstractNumId":
			if id, ok := number(Val(el)); ok {
				num.Abstract = id
			}
		case "lvlOverride":
			ilvl, ok := number(Attr(el, "ilvl"))
			var o Override
			err := Children(x, func(c xml.StartElement) error {
				switch c.Name.Local {
				case "startOverride":
					o.Start, o.HasStart = number(Val(c))
				case "lvl":
					return readLevel(x, &o.Level)
				}
				return x.Skip()
			})
			if ok && ilvl < Levels {
				num.Overrides[ilvl] = o
			}
			return err
		}
		return x.Skip()
	})
}

// customCounters maps the custom formats of [MS-DOCX] 2.4 that have CSS
// counters to their Word names. We call the Greek one lowerGreek.
var customCounters = map[string]string{
	"α, β, γ, ...": "lowerGreek", "01, 02, 03, ...": "decimalZero", "1": "decimal",
	"a": "lowerLetter", "A": "upperLetter", "i": "lowerRoman", "I": "upperRoman",
}

func readLevel(x *xmlstream.Reader, l *Level) error {
	l.Defined, l.NoText, l.Format = true, true, "decimal"
	// Only use the Word 2010 branch when we recognise its number format.
	// Other choices, including unknown custom alphabets, keep the fallback.
	const w14 = "http://schemas.microsoft.com/office/word/2010/wordml"
	defer x.TryChoice(w14, func() (bool, error) {
		var format string
		err := Children(x, func(el xml.StartElement) error {
			if el.Name.Local == "numFmt" && Val(el) == "custom" {
				format = customCounters[Attr(el, "format")]
			}
			return x.Skip()
		})
		if err != nil || format == "" {
			return false, err
		}
		l.Format, l.Custom = format, ""
		return true, nil
	})()
	return Children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "start":
			l.Start, _ = number(Val(el))
		case "numFmt":
			l.Format, l.Custom = Val(el), ""
			if l.Format == "custom" {
				l.Custom = Attr(el, "format")
				if f := customCounters[l.Custom]; f != "" {
					l.Format, l.Custom = f, ""
				}
			}
		case "lvlText":
			l.Text, l.NoText = Val(el), false
			if len(l.Text) > maxLvlText {
				l.Text = strings.ToValidUTF8(l.Text[:maxLvlText], "")
			}
		case "lvlRestart":
			if n, ok := number(Val(el)); ok {
				l.Restart = min(n, Levels) + 1
			}
		case "isLgl":
			l.Legal = Bool(el) == On
		case "pStyle":
			l.Style = Val(el)
		case "lvlPicBulletId":
			l.Picture = true
		case "suff":
			if l.Suffix = Val(el); l.Suffix != "space" && l.Suffix != "nothing" {
				l.Suffix = ""
			}
		case "pPr":
			p, err := ReadParaProps(x)
			l.Para = ParaProps{IndStart: p.IndStart, IndEnd: p.IndEnd, FirstLine: p.FirstLine, Tabs: p.Tabs}
			return err
		case "rPr":
			var err error
			l.Run, err = ReadRunProps(x)
			l.Run.Style = ""
			return err
		}
		return x.Skip()
	})
}

// maxLinks bounds how many numbering styles are followed to find the
// definition a list stands for.
const maxLinks = 8

// maxNumber is the largest number Word shows in a list label.
const maxNumber = 2147483647

// number reads a whole number. One that is too large is the largest.
func number(s string) (int, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		if errors.Is(err, strconv.ErrRange) && !strings.HasPrefix(strings.TrimSpace(s), "-") {
			return maxNumber, true
		}
		return 0, false
	}
	return int(min(max(n, 0), maxNumber)), n >= 0
}

// Levels returns the levels that a numbering instance has: those of its
// definition, with the ones that it replaces.
func (n *Numbering) Levels(num *Num, def *AbstractNum) *[Levels]Level {
	if l := n.levels[num]; l != nil {
		return l
	}
	out, changed := def.Levels, false
	for i := range out {
		if o := num.Overrides[i].Level; o.Defined {
			// The override replaces the level, except that Word ignores
			// its w:start and w:lvlRestart ([MS-OI29500] 17.9.10, 17.9.25).
			o.Start, o.Restart = out[i].Start, out[i].Restart
			out[i], changed = o, true
		}
	}
	l := &def.Levels
	if changed {
		l = &out
	}
	n.levels[num] = l
	return l
}

// Level returns the level that some numbering properties name, or nil.
func (n *Numbering) Level(p NumPr, styles *Styles) *Level {
	num := n.nums[p.ID]
	if !p.HasID || num == nil {
		return nil
	}
	def := n.Definition(num, styles)
	if def == nil {
		return nil
	}
	return &n.Levels(num, def)[min(p.Level, Levels-1)]
}

// indent adds the indents of a list level to what is stated. Its tab stops are
// for what comes after the number.
func (p *ParaProps) indent(l *Level) {
	if l == nil {
		return
	}
	pick(&p.IndStart, l.Para.IndStart)
	pick(&p.IndEnd, l.Para.IndEnd)
	pick(&p.FirstLine, l.Para.FirstLine)
}

// Definition returns the list definition a numbering instance uses, after
// following numbering styles (w:numStyleLink), or nil.
func (n *Numbering) Definition(num *Num, styles *Styles) *AbstractNum {
	a := n.abstracts[num.Abstract]
	for i := 0; i < maxLinks && a != nil && a.StyleLink != ""; i++ {
		link := styles.NumPr(a.StyleLink)
		other := n.nums[link.ID]
		if !link.HasID || other == nil {
			break
		}
		next := n.abstracts[other.Abstract]
		if next == nil || next == a {
			break
		}
		a = next
	}
	return a
}
