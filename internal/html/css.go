package html

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/wml"
)

// prop is a property of the rules and of style attributes, in the order in
// which they are written.
type prop int

const (
	fontFamily prop = iota
	fontSize
	fontWeight
	fontStyle
	fontVariant
	textTransform
	textColor
	letterSpacing
	textDecoration
	textBackground
	textAlign
	marginTop
	marginBottom
	marginStart
	marginEnd
	textIndent
	lineHeight
	background
	borderTop
	borderBottom
	borderStart
	borderEnd
	paddingTop
	paddingBottom
	paddingStart
	paddingEnd
	verticalAlign
	breakBefore
	breakAfter
	breakInside
	wordMarginTop
	wordMarginBottom
	wordContextual
	wordLineHeight
	wordWidow
	wordBetween
	wordTabs
	wordOutline
	wordBasedOn
	styleName
	styleNumber
	nProps
)

// firstPara is the first property of paragraphs. Those before it belong to
// text, and a paragraph's text takes them from the paragraph.
const firstPara = textAlign

// propInfo is the name of each property, and the value that means the same as
// saying nothing. Those that start with --word- are what Word says and HTML
// has no property for. On an element they are data-word- attributes.
var propInfo = [nProps]struct{ name, none string }{
	fontFamily:       {"font-family", "inherit"},
	fontSize:         {"font-size", "inherit"},
	fontWeight:       {"font-weight", "normal"},
	fontStyle:        {"font-style", "normal"},
	fontVariant:      {"font-variant", "normal"},
	textTransform:    {"text-transform", "none"},
	textColor:        {"color", "#000000"},
	letterSpacing:    {"letter-spacing", "0"},
	textDecoration:   {"text-decoration", "none"},
	textBackground:   {"background-color", "transparent"},
	textAlign:        {"text-align", "start"},
	marginTop:        {"margin-top", "0"},
	marginBottom:     {"margin-bottom", "0"},
	marginStart:      {"margin-inline-start", "0"},
	marginEnd:        {"margin-inline-end", "0"},
	textIndent:       {"text-indent", "0"},
	lineHeight:       {"line-height", "normal"},
	background:       {"background-color", "transparent"},
	borderTop:        {"border-top", "none"},
	borderBottom:     {"border-bottom", "none"},
	borderStart:      {"border-inline-start", "none"},
	borderEnd:        {"border-inline-end", "none"},
	paddingTop:       {"padding-top", "0"},
	paddingBottom:    {"padding-bottom", "0"},
	paddingStart:     {"padding-inline-start", "0"},
	paddingEnd:       {"padding-inline-end", "0"},
	verticalAlign:    {"vertical-align", "baseline"},
	breakBefore:      {"break-before", "auto"},
	breakAfter:       {"break-after", "auto"},
	breakInside:      {"break-inside", "auto"},
	wordMarginTop:    {"--word-margin-top", "none"},
	wordMarginBottom: {"--word-margin-bottom", "none"},
	wordContextual:   {"--word-contextual-spacing", "none"},
	wordLineHeight:   {"--word-line-height", "none"},
	wordWidow:        {"--word-widow-control", "none"},
	wordBetween:      {"--word-border-between", "none"},
	wordTabs:         {"--word-tabs", "none"},
	wordOutline:      {"--word-outline-level", "none"},
	wordBasedOn:      {"--word-based-on", "none"},
	styleName:        {"--name", "none"},
	styleNumber:      {"--number", "none"},
}

// look is a set of values by property. "" is the value that means the same as
// saying nothing. In a rule of a character style it means that the rule says
// nothing, so that the text keeps what it has.
type look [nProps]string

// decl is one declaration.
type decl struct{ name, value string }

// change returns the declarations that turn one look into another.
func change(from, to *look) []decl {
	var out []decl
	for p := range nProps {
		if from[p] != to[p] {
			out = append(out, declare(p, to[p]))
		}
	}
	return out
}

func declare(p prop, value string) decl {
	if value == "" {
		value = propInfo[p].none
	}
	return decl{propInfo[p].name, value}
}

// over returns the look of text that has a look and is given a rule.
func (l *look) over(rule *look) look {
	out := *l
	for p, v := range rule {
		if v != "" {
			out[p] = v
		}
	}
	return out
}

// css writes declarations. Four sides that say the same are written as one.
func css(decls []decl) string {
	var sb strings.Builder
	for _, d := range sides(decls) {
		if sb.Len() > 0 {
			sb.WriteString("; ")
		}
		sb.WriteString(d.name + ": " + d.value)
	}
	return sb.String()
}

func sides(decls []decl) []decl {
	for _, name := range []string{"border", "padding"} {
		var at []int
		for i, d := range decls {
			if strings.HasPrefix(d.name, name+"-") && d.value == decls[first(at, i)].value {
				at = append(at, i)
			}
		}
		if len(at) != 4 {
			continue
		}
		out := append([]decl(nil), decls[:at[0]]...)
		out = append(out, decl{name, decls[at[0]].value})
		for _, d := range decls[at[0]:] {
			if !strings.HasPrefix(d.name, name+"-") {
				out = append(out, d)
			}
		}
		decls = out
	}
	return decls
}

func first(list []int, other int) int {
	if len(list) > 0 {
		return list[0]
	}
	return other
}

// points writes a length that is n parts of perPoint to a point.
func points(n int, perPoint float64) string {
	s := number(float64(n)/perPoint, 2)
	if s == "0" {
		return s
	}
	return s + "pt"
}

func number(f float64, digits int) string {
	scale := math.Pow(10, float64(digits))
	f = math.Round(f*scale) / scale
	if f == 0 {
		return "0" // and not -0
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// length returns a length in twips, with "" for none.
func length(n wml.Opt) string {
	if n.V == 0 {
		return ""
	}
	return points(n.V, 20)
}

// cssString writes a string of the document as a CSS string. Everything but
// letters, digits and a few harmless characters is written as an escape, so
// that nothing in it can end the string, the rule or the style element.
func cssString(s string) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, c := range s {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.ContainsRune(" -_.,+", c),
			c > 0xA0 && strconv.IsPrint(c):
			sb.WriteRune(c)
		default:
			fmt.Fprintf(&sb, `\%x `, c)
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

// labelString writes the text of a number as a CSS string, in which signs that
// are common there stay readable. A "(" after a letter could begin something
// that is not a string to a careless reader, and stays an escape.
func labelString(s string) string {
	s = strings.NewReplacer(`\25 `, "%", `\29 `, ")", `\5b `, "[", `\5d `, "]", `\3a `, ":").Replace(cssString(s))
	var sb strings.Builder
	for {
		i := strings.Index(s, `\28 `)
		if i < 0 {
			return sb.String() + s
		}
		sb.WriteString(s[:i])
		// What stands before it may be a "(" written already.
		if c := sb.String()[sb.Len()-1]; c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c > 0x7F {
			sb.WriteString(`\28 `)
		} else {
			sb.WriteByte('(')
		}
		s = s[i+4:]
	}
}

func color(hex string) string {
	if hex == "" {
		return ""
	}
	return "#" + hex
}

// highlights is the colours of w:highlight (ECMA-376 Part 1, 17.18.40).
var highlights = map[string]string{
	"yellow": "#ffff00", "green": "#00ff00", "cyan": "#00ffff", "magenta": "#ff00ff", "blue": "#0000ff", "red": "#ff0000",
	"darkBlue": "#000080", "darkCyan": "#008080", "darkGreen": "#008000", "darkMagenta": "#800080", "darkRed": "#800000",
	"darkYellow": "#808000", "darkGray": "#808080", "lightGray": "#c0c0c0", "black": "#000000", "white": "#ffffff",
}

const markColor = "#ffff00" // of <mark> without a colour of its own

// textLook returns the look of text with the given formatting. complex says
// whether it is written with the properties for complex scripts.
func (w *writer) textLook(f *wml.RunProps, complex bool) look {
	var l look
	eastAsia := ""
	if w.eastAsian {
		eastAsia = w.Theme.Font(f.EastAsia)
	}
	l[fontFamily] = w.fontFamily(w.fontName(f, complex), eastAsia)
	bold, italic := f.Bold, f.Italic
	if complex {
		bold, italic = f.BoldCS, f.ItalicCS
	}
	l[fontSize] = points(fontHeight(f, complex), 2)
	w.sharedLook(&l, f, bold, italic)
	l[textDecoration] = decoration(w.underline(f), strike(f))
	return l
}

// fontHeight returns the size of text in half-points.
func fontHeight(f *wml.RunProps, complex bool) int {
	size := f.Size
	if complex {
		size = f.SizeCS
	}
	if !size.Set {
		return 20 // ECMA-376 Part 1, 17.3.2.38
	}
	return size.V
}

// sharedLook sets what is worked out alike for text and for the rule of a
// character style.
func (w *writer) sharedLook(l *look, f *wml.RunProps, bold, italic wml.Tri) {
	if bold == wml.On {
		l[fontWeight] = "bold"
	}
	if italic == wml.On {
		l[fontStyle] = "italic"
	}
	if f.SmallCaps == wml.On {
		l[fontVariant] = "small-caps"
	}
	if f.Caps == wml.On {
		l[textTransform] = "uppercase"
	}
	l[textColor] = color(w.Theme.Hex(f.Color))
	l[letterSpacing] = length(f.Spacing)
	l[textBackground] = w.textBackground(f)
}

// textBackground returns the colour behind text: its highlight, or else its
// shading.
func (w *writer) textBackground(f *wml.RunProps) string {
	if c := highlights[f.Highlight]; c != "" {
		return c
	}
	return color(w.Theme.Fill(f.Shading))
}

// characterLook returns the rule of a character style: what the style says,
// and "" for what it leaves to the paragraph.
func (w *writer) characterLook(f *wml.RunProps, complex bool) look {
	var l look
	size, bold, italic := f.Size, f.Bold, f.Italic
	font := f.Ascii
	if complex {
		size, bold, italic, font = f.SizeCS, f.BoldCS, f.ItalicCS, f.Complex
	}
	if name := w.Theme.Font(font); name != "" {
		eastAsia := f.EastAsia
		if eastAsia == (wml.Font{}) {
			eastAsia = w.normal.EastAsia
		}
		if !w.eastAsian {
			eastAsia = wml.Font{}
		}
		l[fontFamily] = w.fontFamily(name, w.Theme.Font(eastAsia))
	}
	if size.Set {
		l[fontSize] = points(size.V, 2)
	}
	w.sharedLook(&l, f, bold, italic)
	if l[textColor] == "" && f.Color.Val == "auto" {
		l[textColor] = propInfo[textColor].none
	}
	l[textDecoration] = decoration(w.underline(f), strike(f))
	return l
}

// underlines is how CSS draws the kinds of underline that Word has. Those
// that it can only come near to are marked.
var underlines = map[string]struct {
	style string
	near  bool
}{
	"single": {"", false}, "words": {"", true}, "double": {"double", false}, "thick": {"", true},
	"dotted": {"dotted", false}, "dottedHeavy": {"dotted", true},
	"dash": {"dashed", false}, "dashedHeavy": {"dashed", true}, "dashLong": {"dashed", true}, "dashLongHeavy": {"dashed", true},
	"dotDash": {"dashed", true}, "dashDotHeavy": {"dashed", true}, "dotDotDash": {"dashed", true}, "dashDotDotHeavy": {"dashed", true},
	"wave": {"wavy", false}, "wavyHeavy": {"wavy", true}, "wavyDouble": {"wavy", true},
}

// underline returns the value of text-decoration for an underline, or "".
func (w *writer) underline(f *wml.RunProps) string {
	u, ok := underlines[f.Underline]
	if !ok {
		return ""
	}
	out := "underline"
	if u.style != "" {
		out += " " + u.style
	}
	if c := w.Theme.Hex(f.UnderlineColor); c != "" && c != w.Theme.Hex(f.Color) {
		out += " #" + c
	}
	return out
}

func strike(f *wml.RunProps) string {
	switch {
	case f.DStrike == wml.On:
		return "line-through double"
	case f.Strike == wml.On:
		return "line-through"
	}
	return ""
}

// decoration joins an underline and a strike, of which CSS draws both in the
// style of the underline.
func decoration(underline, strike string) string {
	if underline != "" && strike != "" {
		return "line-through " + underline
	}
	return underline + strike
}

// place says what is around a paragraph that bears on its look.
type place struct {
	first, last bool // nothing comes before it, or after it
	// prev and next have the same style.
	stylePrev, styleNext bool
	// prev and next are in the same box: Word draws one around paragraphs
	// with the same borders and shading.
	boxPrev, boxNext bool
	above            int // the space after prev, in twips
}

// spacing returns the space before and after a paragraph.
func spacing(p *wml.ParaProps, at place) (before, after wml.Opt) {
	before, after = p.Before, p.After
	// Automatic spacing is that of a web page, which Word takes to be 14
	// points, and none at the start and the end of the text or a cell.
	if p.BeforeAuto == wml.On {
		before = wml.Opt{V: 280, Set: true}
		if at.first {
			before = wml.Opt{}
		}
	}
	if p.AfterAuto == wml.On {
		after = wml.Opt{V: 280, Set: true}
		if at.last {
			after = wml.Opt{}
		}
	}
	// With contextual spacing, a paragraph leaves out its own space towards
	// one of the same style.
	if p.Contextual == wml.On {
		if at.stylePrev {
			before = wml.Opt{}
		}
		if at.styleNext {
			after = wml.Opt{}
		}
	}
	return before, after
}

// paraLook adds the look of a paragraph in a style to l. size is that of the
// paragraph, in half-points.
func (w *writer) paraLook(l *look, p *wml.ParaProps, s *style, size int, at place) {
	line := w.lineOf(w.fontName(s.run, s.complex))
	switch p.Align {
	case "center":
		l[textAlign] = "center"
	case "right", "end":
		l[textAlign] = "end"
	case "both", "distribute", "thaiDistribute", "lowKashida", "mediumKashida", "highKashida":
		l[textAlign] = "justify"
	}

	before, after := spacing(p, at)
	if p.BeforeAuto == wml.On {
		l[wordMarginTop] = "auto"
	}
	if p.AfterAuto == wml.On {
		l[wordMarginBottom] = "auto"
	}

	// edge draws one side of the border and returns the space inside it.
	edge := func(side prop, b wml.Border) int {
		if !b.Shown() {
			return 0
		}
		l[side] = w.border(b)
		return b.Space * 20
	}
	// Word keeps the text at its indent and draws the border outside of it.
	start, end := p.Borders[wml.Start], p.Borders[wml.End]
	padStart, padEnd := edge(borderStart, start), edge(borderEnd, end)
	l[paddingStart], l[paddingEnd] = length(wml.Opt{V: padStart}), length(wml.Opt{V: padEnd})
	l[marginStart] = length(wml.Opt{V: p.IndStart.V - padStart - thickness(start)})
	l[marginEnd] = length(wml.Opt{V: p.IndEnd.V - padEnd - thickness(end)})
	l[textIndent] = length(p.FirstLine)

	between := p.Borders[wml.Between]
	// The space between two paragraphs is the larger of what the two ask for,
	// in Word as in CSS. Inside a box it is part of the box, as padding, of
	// which the second paragraph has only what the first lacks. The line
	// between them, if any, is drawn above the second.
	var padTop, padBottom int
	if at.boxPrev {
		padTop, before = max(before.V-at.above, 0)+edge(borderTop, between), wml.Opt{}
	} else {
		padTop = edge(borderTop, p.Borders[wml.Top])
	}
	if at.boxNext {
		if padBottom, after = after.V, (wml.Opt{}); between.Shown() {
			padBottom += between.Space * 20
		}
	} else {
		padBottom = edge(borderBottom, p.Borders[wml.Bottom])
	}
	l[paddingTop], l[paddingBottom] = length(wml.Opt{V: padTop}), length(wml.Opt{V: padBottom})
	l[marginTop], l[marginBottom] = length(before), length(after)
	l[background] = color(w.Theme.Fill(p.Shading))

	switch {
	case !p.Line.Set || p.Line.V <= 0:
		l[lineHeight] = number(line, 3)
	case p.LineRule == "exact":
		l[lineHeight] = points(p.Line.V, 20)
	case p.LineRule == "atLeast":
		l[wordLineHeight] = "at-least " + points(p.Line.V, 20)
		l[lineHeight] = number(max(line, float64(p.Line.V)/20/(float64(size)/2)), 3)
	default:
		// A multiple of the font's own line height to Word, and of its size
		// to CSS.
		l[lineHeight] = number(line*float64(p.Line.V)/240, 3)
	}

	if p.PageBreakBefore == wml.On {
		l[breakBefore] = "page"
	}
	if p.KeepNext == wml.On {
		l[breakAfter] = "avoid"
	}
	if p.KeepLines == wml.On {
		l[breakInside] = "avoid"
	}
	if p.Contextual == wml.On {
		l[wordContextual] = "on"
	}
	if p.Widow == wml.Off {
		l[wordWidow] = "off"
	}
	if between.Shown() {
		l[wordBetween] = w.border(between)
	}
	l[wordTabs] = tabs(p.Tabs)
	if p.Outline >= 7 && p.Outline <= 9 {
		l[wordOutline] = strconv.Itoa(p.Outline) // HTML has six levels
	}
}

// tabs writes tab stops as "36pt left, 72pt right dot".
func tabs(list []wml.Tab) string {
	var out []string
	for _, t := range list {
		align := map[string]string{"left": "left", "start": "left", "num": "left", "center": "center", "right": "right", "end": "right", "decimal": "decimal", "bar": "bar"}[t.Align]
		if align == "" {
			continue // "clear", which leaves nothing
		}
		s := points(t.Pos, 20) + " " + align
		switch t.Leader {
		case "dot", "hyphen", "underscore", "heavy", "middleDot":
			s += " " + t.Leader
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

// thickness returns how thick a border is, in twips.
func thickness(b wml.Border) int {
	if !b.Shown() {
		return 0
	}
	_, width := borderStyle(b)
	return int(math.Round(width * 20))
}

// border writes a border.
func (w *writer) border(b wml.Border) string {
	style, width := borderStyle(b)
	c := color(w.Theme.Hex(b.Color))
	if c == "" {
		c = propInfo[textColor].none
	}
	return number(width, 2) + "pt " + style + " " + c
}

// borderStyle returns the style of a border and its width in points. Word has
// many more kinds than CSS, and each gets the one that is nearest.
func borderStyle(b wml.Border) (style string, width float64) {
	style, width = "solid", float64(b.Size)/8
	switch b.Style {
	case "double", "triple", "doubleWave", "thinThickSmallGap", "thickThinSmallGap", "thinThickThinSmallGap",
		"thinThickMediumGap", "thickThinMediumGap", "thinThickThinMediumGap", "thinThickLargeGap", "thickThinLargeGap", "thinThickThinLargeGap":
		// The width is that of one line to Word, and of all of it to CSS.
		style, width = "double", width*3
	case "dotted":
		style = "dotted"
	case "dashed", "dashSmallGap", "dotDash", "dotDotDash", "dashDotStroked":
		style = "dashed"
	case "threeDEmboss":
		style = "ridge"
	case "threeDEngrave":
		style = "groove"
	case "inset", "outset":
		style = b.Style
	}
	if width == 0 {
		width = 0.25 // the thinnest Word draws
	}
	return style, width
}
