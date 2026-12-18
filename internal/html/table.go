package html

import (
	"context"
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
		switch {
		case b.Table != nil:
			w.closeLists(0)
			if err := w.table(ctx, b.Table); err != nil {
				return err
			}
			continue
		case b.Para == nil:
			w.closeLists(0)
			if w.pad == "" { // Word does not break the page in a table
				w.breaks = true
				w.body.WriteString("<div class=\"page-break\"></div>\n")
			}
			continue
		}
		it := w.items[b.Para]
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
			w.paragraph(b.Para, w.around(blocks, i), it)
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
	props := t.Props
	style := w.Styles.Table(props.Style)
	props.Inherit(&style)
	// The looks of the rows and cells, and whether any cell has a line.
	rows := make([]rowLook, len(t.Rows))
	starts, ends := edges(t)
	lines := false
	for i := range t.Rows {
		row, r := &t.Rows[i], &rows[i]
		r.props = row.Props.Except
		r.props.Inherit(&props)
		// Word gives all the cells of a row the largest top and bottom
		// margins that any of them has.
		for k := range row.Cells {
			r.top = max(r.top, margin(&row.Cells[k], &r.props, wml.Top))
			r.bottom = max(r.bottom, margin(&row.Cells[k], &r.props, wml.Bottom))
		}
		r.cells = make([]look, len(row.Cells))
		for k := range row.Cells {
			c := &row.Cells[k]
			l := w.cellLook(&r.props, c, i == 0, i+c.RowSpan >= len(t.Rows), c.Col == starts[i], c.Col+c.ColSpan == ends[i])
			l[paddingTop], l[paddingBottom] = length(wml.Opt{V: r.top}), length(wml.Opt{V: r.bottom})
			lines = lines || l[borderTop] != "" || l[borderBottom] != "" || l[borderStart] != "" || l[borderEnd] != ""
			r.cells[k] = l
		}
	}
	class := ""
	if !lines {
		class, w.borderless = attribute("class", "borderless"), true
	}
	w.body.WriteString(pad + "<table" + class + styleAttributes(w.tableLook(&props)) + ">\n")
	if cols := columns(t); cols != "" {
		w.body.WriteString(pad + "  <colgroup>" + cols + "</colgroup>\n")
	}
	// The header rows, but for those with a cell merged with a row below
	// them: HTML cannot merge cells of the head and the body.
	head := 0
	for head < len(t.Rows) && t.Rows[head].Header {
		head++
	}
	for i := 0; i < head; i++ {
		for _, c := range t.Rows[i].Cells {
			if i+c.RowSpan > head {
				head = i
			}
		}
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
			if err := w.row(ctx, t, i, &rows[i], i < head, below); err != nil {
				return err
			}
		}
		w.body.WriteString(pad + "  </" + tag + ">\n")
		return nil
	}
	if err := part("thead", 0, head); err != nil {
		return err
	}
	if err := part("tbody", head, len(t.Rows)); err != nil {
		return err
	}
	w.body.WriteString(pad + "</table>\n")
	return nil
}

// rowLook is what a row of a table looks like.
type rowLook struct {
	props       wml.TableProps // the table's properties in the row
	top, bottom int            // the margins of its cells
	cells       []look
}

// row writes row i of a table, which is a header row or not.
func (w *writer) row(ctx context.Context, t *model.Table, i int, look *rowLook, header bool, below []int) error {
	pad, row := w.pad, &t.Rows[i]
	tag := "td"
	if header {
		tag = "th"
	}
	lines := false // the cells stand on lines of their own
	for _, c := range row.Cells {
		lines = lines || !inline(c.Blocks, w.items)
	}
	var decls []decl
	if h := row.Props.Height.V; h > 0 {
		// The height of a row to Word is that of the text in it. The
		// margins of its cells and the lines between the rows come on top,
		// but for the top margin of a row of an exact height. A height in
		// CSS has all of them.
		p := &look.props
		above, under := p.InsideH, p.InsideH
		if i == 0 {
			above = p.Borders[wml.Top]
		}
		if i == len(t.Rows)-1 {
			under = p.Borders[wml.Bottom]
		}
		h += look.bottom
		if !row.Props.Exact {
			h += look.top + (thickness(above)+thickness(under))/2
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
			w.body.WriteString("<" + tag + span("colspan", n) + "><p><br></p></" + tag + ">")
			col += n
		}
	}
	for k, c := range row.Cells {
		fill(c.Col)
		for k := c.Col; k < c.Col+c.ColSpan && k < len(below); k++ {
			below[k] = i + c.RowSpan
		}
		col = c.Col + c.ColSpan
		attrs := span("colspan", c.ColSpan) + span("rowspan", c.RowSpan) + styleAttributes(change(&w.cells, &look.cells[k]))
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

// cellLook returns the look of a cell in a table that has the properties p in
// its row, and which sides of the cell are those of the table. A border or
// margin of the cell's own comes before the table's.
func (w *writer) cellLook(p *wml.TableProps, c *model.Cell, top, bottom, start, end bool) look {
	var l look
	sides := [4]struct {
		outer           bool
		inside          wml.Border
		border, padding prop
	}{
		wml.Top:    {top, p.InsideH, borderTop, paddingTop},
		wml.Start:  {start, p.InsideV, borderStart, paddingStart},
		wml.Bottom: {bottom, p.InsideH, borderBottom, paddingBottom},
		wml.End:    {end, p.InsideV, borderEnd, paddingEnd},
	}
	for s, side := range sides {
		b := c.Props.Borders[s]
		if b.Style == "" {
			if b = side.inside; side.outer {
				b = p.Borders[s]
			}
		}
		if b.Shown() {
			l[side.border] = w.border(b)
		}
		l[side.padding] = length(wml.Opt{V: margin(c, p, s)})
	}
	// Word draws the shading of cells, but not that of a table.
	l[background] = color(w.Theme.Fill(c.Props.Shading))
	l[verticalAlign] = "top"
	switch c.Props.VAlign {
	case "center":
		l[verticalAlign] = "middle"
	case "bottom":
		l[verticalAlign] = "bottom"
	}
	return l
}

// margin returns the margin of a cell on one side, in twips: its own, or else
// that of its table, which has the properties p in its row.
func margin(c *model.Cell, p *wml.TableProps, side int) int {
	if m := c.Props.Margins[side]; m.Set {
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

// tableLook returns what is written on a table with the properties p: its
// width and its place.
func (w *writer) tableLook(p *wml.TableProps) []decl {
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
