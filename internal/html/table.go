package html

import (
	"context"
	"strconv"
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/model"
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
	w.body.WriteString(pad + "<table" + styleAttributes(tableLook(t)) + ">\n")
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
			if err := w.row(ctx, t, i, i < head, below); err != nil {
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

// row writes row i of a table, which is a header row or not.
func (w *writer) row(ctx context.Context, t *model.Table, i int, header bool, below []int) error {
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
	if h := row.Props.Height; h.V > 0 {
		decls = append(decls, decl{"height", points(h.V, 20)})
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
	for _, c := range row.Cells {
		fill(c.Col)
		for k := c.Col; k < c.Col+c.ColSpan && k < len(below); k++ {
			below[k] = i + c.RowSpan
		}
		col = c.Col + c.ColSpan
		attrs := span("colspan", c.ColSpan) + span("rowspan", c.RowSpan)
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

// tableLook returns what is written on a table: its width and its place.
func tableLook(t *model.Table) []decl {
	var out []decl
	switch w := t.Props.Width; w.Type {
	case "pct":
		out = append(out, decl{"width", number(float64(w.V)/50, 2) + "%"})
	case "dxa":
		out = append(out, decl{"width", points(w.V, 20)})
	}
	switch t.Props.Align {
	case "center":
		out = append(out, decl{"margin-inline", "auto"})
	case "right", "end":
		out = append(out, decl{"margin-inline-start", "auto"})
	default:
		if n := t.Props.Indent.V; n != 0 {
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

// tableRules writes the rules that every table needs: Word puts the text at
// the top of a cell, and a header cell has the look of the text in it.
func tableRules(rule func(string, []decl)) {
	rule("table", []decl{{"border-collapse", "collapse"}})
	rule("td, th", []decl{{"padding", "0 5.4pt"}, {"vertical-align", "top"}})
	rule("th", []decl{{"font-weight", "normal"}, {"text-align", "start"}})
}
