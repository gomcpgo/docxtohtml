package html

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/model"
	"github.com/gomcpgo/docxtohtml/internal/wml"
)

// blocks writes blocks of the body or of a cell. In a cell that holds only
// paragraphs they stand on the line of the cell. pad is put in front of every
// line, and the lines of blocks in a cell are further in.
func (w *writer) blocks(ctx context.Context, blocks []model.Block, inline bool) error {
	for i, b := range blocks {
		if err := ctx.Err(); err != nil {
			return err
		}
		if i > 0 && w.captioned != nil && w.captioned == blocks[i-1].Para {
			continue // the caption of the figure before
		}
		switch {
		case b.Table != nil:
			w.closeLists(0)
			if err := w.table(ctx, b.Table); err != nil {
				return err
			}
			continue
		case b.Para == nil:
			w.closeLists(0)
			if w.pad == w.top { // Word does not break the page in a table
				w.breaks = true
				w.body.WriteString(w.pad + "<div class=\"page-break\"></div>\n")
			}
			continue
		}
		it := w.items[b.Para]
		if pic := w.figure(b.Para); pic != nil && it == nil && w.figures {
			w.closeLists(0)
			w.body.WriteString(w.pad + "<figure>" + image(pic))
			if i+1 < len(blocks) && caption(blocks[i+1]) && w.items[blocks[i+1].Para] == nil {
				w.paragraph(blocks[i+1].Para, w.around(blocks, i+1), nil, "figcaption")
				w.captioned = b.Para
			}
			w.body.WriteString("</figure>\n")
			continue
		}
		if it == nil {
			w.closeLists(0)
			if !inline {
				w.body.WriteString(w.pad)
			}
		} else {
			w.enter(it)
		}
		if w.isRule(b.Para) {
			w.body.WriteString("<hr>")
		} else {
			w.paragraph(b.Para, w.around(blocks, i), it, "")
		}
		if it == nil && !inline {
			w.body.WriteByte('\n')
		}
		if int64(w.body.Len()) > w.MaxBytes {
			return w.tooLarge()
		}
	}
	w.closeLists(0)
	return nil
}

// eachPara calls f for each paragraph in blocks, those in tables too, with the
// blocks it stands among and its place in them.
func eachPara(blocks []model.Block, f func(blocks []model.Block, i int)) {
	for i, b := range blocks {
		switch {
		case b.Para != nil:
			f(blocks, i)
		case b.Table != nil:
			for _, row := range b.Table.Rows {
				for _, c := range row.Cells {
					eachPara(c.Blocks, f)
				}
			}
		}
	}
}

// table writes a table. Its rows stand on lines of their own, and so do its
// cells when one of them holds more than paragraphs.
func (w *writer) table(ctx context.Context, t *model.Table) error {
	pad := w.pad
	defer func() { w.pad = pad }()
	w.tables = true
	tl := w.tableLooks[t]
	class := ""
	switch {
	case tl.class != nil:
		class = tl.class.name
	case !tl.lines:
		class, w.borderless = "borderless", true
	}
	// A table runs from right to left only when it says so, whatever the
	// direction of the text around it.
	dir, around := "ltr", w.dir
	if tl.props.Bidi {
		dir = "rtl"
	}
	attrs := attribute("class", class)
	if dir != around {
		attrs += attribute("dir", dir)
	}
	// A floating table stands where it is anchored, and keeps where it was.
	attrs += attribute("data-word-float", tl.props.Float)
	w.body.WriteString(pad + "<table" + attrs + styleAttributes(w.tableLook(&tl.props, dir != around)) + ">\n")
	w.dir = dir
	defer func() { w.dir = around }()
	if cols := columns(t); cols != "" {
		w.body.WriteString(pad + "  <colgroup>" + cols + "</colgroup>\n")
	}
	// below[c] is the row up to which column c is taken by a cell from a row
	// above, which HTML leaves out of the row.
	below := make([]int, len(t.Columns))
	part := func(tag string, from, to int) error {
		if from == to {
			return nil
		}
		w.body.WriteString(pad + "  <" + tag + ">\n")
		for i := from; i < to; i++ {
			if err := w.row(ctx, t, i, tl, below); err != nil {
				return err
			}
		}
		w.body.WriteString(pad + "  </" + tag + ">\n")
		return nil
	}
	if err := part("thead", 0, tl.head); err != nil {
		return err
	}
	if err := part("tbody", tl.head, len(t.Rows)); err != nil {
		return err
	}
	w.body.WriteString(pad + "</table>\n")
	return nil
}

// tableLook is what a table looks like, which is worked out before anything
// is written.
type tableLook struct {
	props wml.TableProps // with those of its style
	class *tableClass    // of its style, or nil
	head  int            // the header rows
	rows  []rowLook
	lines bool // some cell has a line
	// between has the thickness of the line above each row, in twips, and
	// last that below the last row: the thickest that a cell has there.
	between []int
}

// measure works out what a table looks like.
func (w *writer) measure(t *model.Table) *tableLook {
	style := w.Styles.Table(t.Props.Style)
	tl := &tableLook{props: t.Props, rows: make([]rowLook, len(t.Rows)), between: make([]int, len(t.Rows)+1)}
	tl.props.Inherit(&style.Table)
	parts := map[uint16]*wml.TablePart{} // what the style says of cells in the same parts
	starts, ends := edges(t)
	for i := range t.Rows {
		row, r := &t.Rows[i], &tl.rows[i]
		r.props = row.Props.Except
		r.props.Inherit(&tl.props)
		// The margins of cells are on the left and the right as they say,
		// also in a table from right to left, which has its lines at the
		// start and the end.
		if tl.props.Bidi {
			swap(&r.props.Margins)
		}
		own := make([]wml.CellProps, len(row.Cells))
		for k := range row.Cells {
			c := &row.Cells[k]
			part := parts[c.Parts]
			if part == nil {
				part = ptr(style.Part(c.Parts))
				parts[c.Parts] = part
			}
			own[k] = c.Props
			own[k].Inherit(&part.Cell)
			if tl.props.Bidi {
				swap(&own[k].Margins)
			}
			// Word gives all the cells of a row the largest top and bottom
			// margins that any of them has.
			r.top = max(r.top, margin(&own[k], &r.props, wml.Top))
			r.bottom = max(r.bottom, margin(&own[k], &r.props, wml.Bottom))
		}
		r.cells = make([]look, len(row.Cells))
		for k := range row.Cells {
			c := &row.Cells[k]
			edge := [4]bool{wml.Top: i == 0, wml.Bottom: i+c.RowSpan >= len(t.Rows), wml.Start: c.Col == starts[i], wml.End: c.Col+c.ColSpan == ends[i]}
			l, lines := w.cellLook(style, &r.props, c, &own[k], edge)
			end := min(i+c.RowSpan, len(t.Rows))
			tl.between[i] = max(tl.between[i], thickness(lines[wml.Top]))
			tl.between[end] = max(tl.between[end], thickness(lines[wml.Bottom]))
			l[paddingTop], l[paddingBottom] = length(wml.Opt{V: r.top}), length(wml.Opt{V: r.bottom})
			tl.lines = tl.lines || l[borderTop] != "" || l[borderBottom] != "" || l[borderStart] != "" || l[borderEnd] != ""
			r.cells[k] = l
		}
	}
	if tl.props.Bidi {
		swap(&tl.props.Margins)
	}
	// The header rows, but for those with a cell merged with a row below
	// them: HTML cannot merge cells of the head and the body.
	for tl.head < len(t.Rows) && t.Rows[tl.head].Header {
		tl.head++
	}
	for i := 0; i < tl.head; i++ {
		for _, c := range t.Rows[i].Cells {
			if i+c.RowSpan > tl.head {
				tl.head = i
			}
		}
	}
	if !style.Default {
		tl.class = w.tableClasses[style.ID]
		if tl.class == nil {
			tl.class = &tableClass{name: w.names.class(style.Name), word: style.Name}
			w.tableClasses[style.ID] = tl.class
			w.classOrder = append(w.classOrder, tl.class)
		}
	}
	return tl
}

// The rules of the cells of a table class: header cells, and the others in
// odd and in even rows of the body.
const (
	headCells = iota
	oddCells
	evenCells
)

// tableClass is the class of the tables of a style, and what its rules give
// their cells and the paragraphs in them. The rules give what most of them
// have, and each says on itself where it differs.
type tableClass struct {
	name, word string // and the name of the style in Word
	cells      [3]look
	counts     [3]int // the cells that a rule is for
	// text is what the rules give paragraphs in td and in th.
	text [2]textRule

	// The first and last rows of a style are not what an added row looks
	// like, so they count only where no other row does.
	cellVotes, edgeVotes [3]votes
	middle               [3]int
	textVotes            [2]votes
}

// textRule is what a rule gives paragraphs in cells: the look in props, which
// is that of most paragraphs in Normal.
type textRule struct {
	look  look
	props []prop
}

// textProps is the properties that a table style gives paragraphs.
var textProps = []prop{fontSize, textAlign, marginTop, marginBottom, lineHeight, wordMarginTop, wordMarginBottom, wordLineHeight}

// votes counts the values of each property among elements.
type votes [nProps]map[string]int

func (v *votes) add(l *look) {
	for p := range nProps {
		if v[p] == nil {
			v[p] = map[string]int{}
		}
		v[p][l[p]]++
	}
}

// winner returns the look with the value of each property that most have.
func (v *votes) winner() look {
	var out look
	for p := range nProps {
		best := -1
		for value, n := range v[p] {
			if n > best || n == best && value < out[p] {
				out[p], best = value, n
			}
		}
	}
	return out
}

// styleTables works out the look of every table, and what the rules of the
// classes of their styles are to give.
func (w *writer) styleTables(blocks []model.Block) {
	for _, b := range blocks {
		t := b.Table
		if t == nil {
			continue
		}
		tl := w.measure(t)
		w.tableLooks[t] = tl
		for i, row := range t.Rows {
			for k, c := range row.Cells {
				w.styleTables(c.Blocks)
				if tl.class == nil {
					continue
				}
				kind, text := headCells, 1
				if i >= tl.head {
					kind, text = oddCells+(i-tl.head)%2, 0
				}
				tl.class.counts[kind]++
				if c.Parts&(1<<wml.FirstRow|1<<wml.LastRow) == 0 {
					tl.class.middle[kind]++
					tl.class.cellVotes[kind].add(&tl.rows[i].cells[k])
				} else {
					tl.class.edgeVotes[kind].add(&tl.rows[i].cells[k])
				}
				// The rules for text are what a paragraph in Normal has, as one
				// that is added would.
				for j, b := range c.Blocks {
					if p := b.Para; p != nil && p.Style == w.Styles.Normal && w.items[p] == nil && level(p) == 0 && !w.isRule(p) {
						_, want := w.paraLooks(p, w.around(c.Blocks, j), nil)
						tl.class.textVotes[text].add(&want)
					}
				}
			}
		}
	}
}

// decideClasses works out the rules of the classes of tables.
func (w *writer) decideClasses() {
	base := &w.styles[w.Styles.Normal].look
	for _, c := range w.classOrder {
		for k := range c.cells {
			switch {
			case c.middle[k] > 0:
				c.cells[k] = c.cellVotes[k].winner()
			case c.counts[k] > 0:
				c.cells[k] = c.edgeVotes[k].winner()
			}
		}
		if c.counts[evenCells] == 0 {
			c.cells[evenCells] = c.cells[oddCells]
		}
		for k := range c.text {
			win := c.textVotes[k].winner()
			for _, p := range textProps {
				if c.textVotes[k][p] != nil && win[p] != base[p] {
					c.text[k].look[p] = win[p]
					c.text[k].props = append(c.text[k].props, p)
				}
			}
		}
		c.cellVotes, c.edgeVotes, c.textVotes = [3]votes{}, [3]votes{}, [2]votes{}
	}
}

// rowLook is what a row of a table looks like.
type rowLook struct {
	props       wml.TableProps // the table's properties in the row
	top, bottom int            // the margins of its cells
	cells       []look
}

// row writes row i of a table.
func (w *writer) row(ctx context.Context, t *model.Table, i int, tl *tableLook, below []int) error {
	pad, row, look := w.pad, &t.Rows[i], &tl.rows[i]
	tag, kind, text := "td", oddCells+(i-tl.head)%2, 0
	if i < tl.head {
		tag, kind, text = "th", headCells, 1
	}
	// The rules of a class are for its own cells, and not for those of a
	// table in them.
	rule := &w.cells
	defer func(t *textRule) { w.inCell = t }(w.inCell)
	w.inCell = nil
	if c := tl.class; c != nil {
		rule, w.inCell = &c.cells[kind], &c.text[text]
	}
	lines := false // the cells stand on lines of their own
	for _, c := range row.Cells {
		lines = lines || !inline(c.Blocks, w.items)
	}
	var decls []decl
	if h := row.Props.Height.V; h > 0 {
		// The height of a row to Word is that of the text in it. The
		// margins of its cells and half the lines above and below it come
		// on top, lines of the cells as well as of the table, but for the
		// top margin and the lines of a row of an exact height. A height in
		// CSS has all of them.
		h += look.bottom
		if !row.Props.Exact {
			h += look.top + (tl.between[i]+tl.between[i+1])/2
		}
		decls = append(decls, decl{"height", points(h, 20)})
	}
	w.body.WriteString(pad + "    <tr" + styleAttributes(decls) + ">")
	// fill writes a cell for the columns up to col that no cell covers, which
	// a row that starts short of the others leaves empty.
	col := 0
	fill := func(to int) {
		for col < to {
			if below[col] > i {
				col++
				continue
			}
			n := 0
			for col+n < to && below[col+n] <= i {
				n++
			}
			if lines {
				w.body.WriteString("\n" + pad + "      ")
			}
			// Word draws nothing there.
			w.body.WriteString("<" + tag + span("colspan", n) + styleAttributes(change(rule, &w.cells)) + "><p><br></p></" + tag + ">")
			col += n
		}
	}
	for k, c := range row.Cells {
		fill(c.Col)
		for k := c.Col; k < c.Col+c.ColSpan && k < len(below); k++ {
			below[k] = i + c.RowSpan
		}
		col = c.Col + c.ColSpan
		attrs := span("colspan", c.ColSpan) + span("rowspan", c.RowSpan) + styleAttributes(change(rule, &look.cells[k]))
		if !lines {
			w.body.WriteString("<" + tag + attrs + ">")
			if err := w.cell(ctx, c.Blocks, true); err != nil {
				return err
			}
			w.body.WriteString("</" + tag + ">")
			continue
		}
		w.body.WriteString("\n" + pad + "      <" + tag + attrs + ">\n")
		w.pad = pad + "        "
		err := w.cell(ctx, c.Blocks, false)
		w.pad = pad
		if err != nil {
			return err
		}
		w.body.WriteString(pad + "      </" + tag + ">")
	}
	if lines {
		w.body.WriteString("\n" + pad + "    ")
	}
	w.body.WriteString("</tr>\n")
	return nil
}

// cell writes the blocks of a cell. A cell has at least one paragraph.
func (w *writer) cell(ctx context.Context, blocks []model.Block, inline bool) error {
	defer func(f bool) { w.figures = f }(w.figures)
	w.figures = false
	if len(blocks) == 0 {
		if !inline {
			w.body.WriteString(w.pad)
		}
		w.body.WriteString("<p><br></p>")
		if !inline {
			w.body.WriteByte('\n')
		}
		return nil
	}
	return w.blocks(ctx, blocks, inline)
}

// inline reports whether the blocks of a cell can stand on its line: they are
// paragraphs, none in a list.
func inline(blocks []model.Block, items map[*model.Paragraph]*item) bool {
	for _, b := range blocks {
		if b.Table != nil || b.Para != nil && items[b.Para] != nil {
			return false
		}
	}
	return true
}

func span(name string, n int) string {
	if n <= 1 {
		return ""
	}
	return attribute(name, strconv.Itoa(n))
}

// edges returns, for each row of a table, the columns where its first cell
// starts and its last cell ends, those of rows above that reach down into it
// too. The sides of a row are those of the table.
func edges(t *model.Table) (starts, ends []int) {
	starts, ends = make([]int, len(t.Rows)), make([]int, len(t.Rows))
	for i := range starts {
		starts[i] = len(t.Columns)
	}
	for i, row := range t.Rows {
		for _, c := range row.Cells {
			for j := i; j < min(i+c.RowSpan, len(t.Rows)); j++ {
				starts[j], ends[j] = min(starts[j], c.Col), max(ends[j], c.Col+c.ColSpan)
			}
		}
	}
	return starts, ends
}

// cellLook returns the look of a cell in a table of a style, which has the
// properties p in its row. own is the cell's properties with those that the
// style gives it, and edge says which sides of the cell are those of the
// table. A line of the cell's own comes first, then those of the parts of
// the style it is in, then those of the table. It returns the lines too.
func (w *writer) cellLook(style *wml.TableStyle, p *wml.TableProps, c *model.Cell, own *wml.CellProps, edge [4]bool) (look, [4]wml.Border) {
	var l look
	var lines [4]wml.Border
	sides := [4]struct {
		inside          wml.Border
		border, padding prop
	}{
		wml.Top:    {p.InsideH, borderTop, paddingTop},
		wml.Start:  {p.InsideV, borderStart, paddingStart},
		wml.Bottom: {p.InsideH, borderBottom, paddingBottom},
		wml.End:    {p.InsideV, borderEnd, paddingEnd},
	}
	for s, side := range sides {
		b := c.Props.Borders[s]
		for k := wml.TableParts - 1; k >= 0 && b.Style == ""; k-- {
			if c.Parts&(1<<k) != 0 {
				b = partLine(&style.Parts[k].Cell.Lines, k, s, edge)
			}
		}
		if b.Style == "" {
			if b = side.inside; edge[s] {
				b = p.Borders[s]
			}
		}
		if b.Shown() {
			l[side.border] = w.border(b)
		}
		lines[s] = b
		l[side.padding] = length(wml.Opt{V: margin(own, p, s)})
	}
	// Word draws the shading of cells, but not that of a table.
	l[background] = color(w.Theme.Fill(own.Shading))
	l[verticalAlign] = "top"
	switch own.VAlign {
	case "center":
		l[verticalAlign] = "middle"
	case "bottom":
		l[verticalAlign] = "bottom"
	}
	return l, lines
}

// partLine returns the line on side s of a cell that part k of a table style
// gives it: that on the side of the part, or that between its cells. A row
// is a part across, a column a part down, a corner cell a part of itself.
func partLine(l *wml.Lines, k, s int, edge [4]bool) wml.Border {
	across := s == wml.Top || s == wml.Bottom
	switch {
	case k >= wml.NWCell,
		across && (k == wml.FirstRow || k == wml.LastRow || k == wml.Band1Horz || k == wml.Band2Horz),
		!across && (k == wml.FirstCol || k == wml.LastCol || k == wml.Band1Vert || k == wml.Band2Vert),
		edge[s]:
		return l.Borders[s]
	case across:
		return l.InsideH
	}
	return l.InsideV
}

// margin returns the margin of a cell on one side, in twips: its own, or else
// that of its table, which has the properties p in its row.
func margin(c *wml.CellProps, p *wml.TableProps, side int) int {
	if m := c.Margins[side]; m.Set {
		return m.V
	}
	return p.Margins[side].V
}

// cellRule returns the look that the rule for cells gives them: the margins of
// the default table style, and the text at the top, where Word puts it.
func cellRule(p wml.TableProps) look {
	var l look
	l[paddingTop], l[paddingStart] = length(p.Margins[wml.Top]), length(p.Margins[wml.Start])
	l[paddingBottom], l[paddingEnd] = length(p.Margins[wml.Bottom]), length(p.Margins[wml.End])
	l[verticalAlign] = "top"
	return l
}

// swap turns the margins on the left and the right of a table from right to
// left into those at its start and end.
func swap(m *[4]wml.Opt) {
	m[wml.Start], m[wml.End] = m[wml.End], m[wml.Start]
}

// tableLook returns what is written on a table with the properties p: its
// width and its place. flipped says that it runs the other way from the text
// around it, which would put it at its end.
func (w *writer) tableLook(p *wml.TableProps, flipped bool) []decl {
	var out []decl
	switch width := p.Width; width.Type {
	case "pct":
		out = append(out, decl{"width", number(float64(width.V)/50, 2) + "%"})
	case "dxa":
		out = append(out, decl{"width", points(width.V, 20)})
	}
	switch p.Align {
	case "center":
		out = append(out, decl{"margin-inline", "auto"})
	case "right", "end":
		out = append(out, decl{"margin-inline-start", "auto"})
	default:
		// Before Word 2013, and in documents that do not say, the indent is
		// that of the text in the first cell, and the table stands further
		// out by the margin of the cell and its line.
		n := p.Indent.V
		if w.Mode < 15 {
			n -= p.Margins[wml.Start].V + thickness(p.Borders[wml.Start])
		}
		if n != 0 {
			out = append(out, decl{"margin-inline-start", points(n, 20)})
		}
		if flipped {
			out = append(out, decl{"margin-inline-end", "auto"})
		}
	}
	return out
}

// columns returns the col elements of a table, or "" when no width is known.
func columns(t *model.Table) string {
	var sb strings.Builder
	known := false
	for _, width := range t.Columns {
		if width == 0 {
			sb.WriteString("<col>")
			continue
		}
		known = true
		sb.WriteString(`<col style="width: ` + points(width, 20) + `">`)
	}
	if !known {
		return ""
	}
	return sb.String()
}

// classRules writes the rules of a class of tables. They are for the cells of
// its own rows only, and not for those of tables inside them.
func (w *writer) classRules(c *tableClass, rule func(string, []decl)) {
	table := "table." + c.name
	if c.word != "" && wordName(c.name) != c.word {
		rule(table, []decl{declare(styleName, cssString(c.word))})
	} else {
		// A class always has a rule.
		rule(table, []decl{declare(styleName, cssString(wordName(c.name)))})
	}
	if c.counts[headCells] > 0 {
		rule(table+" > * > tr > th", change(&w.cells, &c.cells[headCells]))
	}
	if c.cells[oddCells] == c.cells[evenCells] {
		rule(table+" > * > tr > td", change(&w.cells, &c.cells[oddCells]))
	} else {
		rule(table+" > tbody > tr:nth-child(odd) > td", change(&w.cells, &c.cells[oddCells]))
		rule(table+" > tbody > tr:nth-child(even) > td", change(&w.cells, &c.cells[evenCells]))
	}
	td, th := &c.text[0], &c.text[1]
	text := func(r *textRule) []decl {
		var out []decl
		for _, p := range r.props {
			out = append(out, declare(p, r.look[p]))
		}
		return out
	}
	if slices.Equal(text(td), text(th)) {
		rule(table+" > * > tr > td > p, "+table+" > * > tr > th > p", text(td))
	} else {
		rule(table+" > * > tr > td > p", text(td))
		rule(table+" > * > tr > th > p", text(th))
	}
}
