package body

import (
	"encoding/xml"

	"github.com/gomcpgo/docxtohtml/internal/model"
	"github.com/gomcpgo/docxtohtml/internal/wml"
)

// WarnMergedCell is the kind of the warning about text in cells that are
// merged into the cell above them.
const WarnMergedCell = "merged-cell-text"

// WarnFloatingTable is the kind of the warning about tables that float.
const WarnFloatingTable = "floating-table"

// sliver is the distance, in twips, under which two column edges are one: an
// eighth of an inch. Word leaves columns a hair wide behind when cells are
// dragged or tables pasted together. Nothing can be read in a column this
// narrow: the space Word keeps free at the sides of a cell is wider.
const sliver = 180

// tableRead is a table being read. Tables in cells are read while the cell
// they stand in is open, so the reader keeps a stack of them.
type tableRead struct {
	depth  int            // of the w:tbl element
	out    *[]model.Block // where the table goes when it ends
	props  wml.TableProps
	widths []int // of the columns of the file's grid
	rows   []rowRead
	row    *rowRead  // the open row
	cell   *cellRead // the open cell
}

type rowRead struct {
	depth int
	props wml.RowProps
	cells []cellRead
}

type cellRead struct {
	depth  int
	props  wml.CellProps
	blocks []model.Block
}

// tablePart handles an element of a table's structure. Rows and cells may
// stand in content controls and other wrappers, so they belong to the
// innermost table that is open.
func (r *reader) tablePart(el xml.StartElement) error {
	n := len(r.tables)
	if n == 0 {
		return nil // not in a table: its content is read as it comes
	}
	t, x := r.tables[n-1], r.x
	var err error
	switch el.Name.Local {
	case "tblPr":
		t.props, err = wml.ReadTableProps(x)
	case "tblGrid":
		t.widths, err = wml.ReadGrid(x)
	case "tr":
		t.row, t.cell = &rowRead{depth: x.Depth()}, nil
	case "trPr":
		if t.row == nil {
			return x.Skip()
		}
		depth, except := x.Depth()-1, t.row.props.Except
		t.row.props, err = wml.ReadRowProps(x)
		t.row.props.Except = except
		if t.row.props.Changed {
			r.counts.changes++
		}
		if err == nil && t.row.props.Deleted {
			// A deleted row is gone, with its text.
			err, t.row = x.SkipTo(depth), nil
		}
	case "tblPrEx":
		if t.row == nil {
			return x.Skip()
		}
		t.row.props.Except, err = wml.ReadTableProps(x)
	case "tc":
		if t.row == nil {
			return nil
		}
		t.cell = &cellRead{depth: x.Depth(), props: wml.CellProps{Span: 1}}
		r.out = &t.cell.blocks
	case "tcPr":
		if t.cell == nil {
			return x.Skip()
		}
		t.cell.props, err = wml.ReadCellProps(x)
		if t.cell.props.Changed {
			r.counts.changes++
		}
	}
	return err
}

// closeTables ends the cells, rows and tables whose elements started deeper
// than depth, the innermost first.
func (r *reader) closeTables(depth int) {
	for n := len(r.tables); n > 0; n = len(r.tables) {
		t := r.tables[n-1]
		if t.cell != nil && t.cell.depth > depth {
			r.flush() // a paragraph cannot run on into another cell
			if !t.cell.props.Deleted {
				t.row.cells = append(t.row.cells, *t.cell)
			}
			t.cell, r.out = nil, t.out
		}
		if t.row != nil && t.row.depth > depth {
			if len(t.row.cells) > 0 {
				t.rows = append(t.rows, *t.row)
			}
			t.row = nil
		}
		if t.depth <= depth {
			return
		}
		r.tables, r.out = r.tables[:n-1], t.out
		if table := r.table(t); table != nil {
			*r.out = append(*r.out, model.Block{Table: table})
		}
	}
}

// gridCell is a cell on the grid of the file.
type gridCell struct {
	col, span int
	merge     wml.Merge // its part in a merge down rows
	read      *cellRead
	// start and end are the grid lines of the file where the cell starts
	// and ends, which stay as read when col and span become the columns a
	// reader sees.
	start, end int
}

// table makes the model of a table that has been read, or nil when it has no
// rows.
//
// A cell starts in the column after the cell before it, or after the columns
// its row leaves empty (w:gridBefore), and covers w:gridSpan columns. A cell
// marked as continuing a merge down rows is part of the cell above it when
// that one starts in the same column, covers as many columns and is merged
// itself, and when the two start or end on the same grid line of the file.
// Otherwise it is a cell of its own, with its text: Word shows such a cell.
func (r *reader) table(t *tableRead) *model.Table {
	if len(t.rows) == 0 {
		return nil
	}
	if t.props.Float != "" {
		r.counts.floats++
	}
	rows := make([][]gridCell, len(t.rows))
	for i := range t.rows {
		rows[i] = gridCells(&t.rows[i])
	}
	cols, widths := columns(rows, t.widths)
	out := &model.Table{Props: t.props, Columns: widths, Rows: make([]model.Row, len(t.rows))}
	style := r.cfg.Styles.Table(t.props.Style)
	props := t.props
	props.Inherit(&style.Table)
	parts := map[uint16]*wml.TablePart{} // what the style says of cells in the same parts
	type merge struct {
		col, span, start, end int
		cell                  *model.Cell
	}
	var above, next []merge // the merged cells of the row before, and of this one
	header := true
	for i, cells := range rows {
		row := &out.Rows[i]
		row.Props = t.rows[i].props
		header = header && row.Props.Header
		row.Header = header
		row.Cells = make([]model.Cell, 0, len(cells))
		next = next[:0]
		k := 0
		for n, c := range cells {
			if c.merge == wml.MergeContinue {
				for k < len(above) && above[k].col < c.col {
					k++
				}
				if m := above[k:]; len(m) > 0 && m[0].col == c.col && m[0].span == c.span && (m[0].start == c.start || m[0].end == c.end) {
					m[0].cell.RowSpan++
					next = append(next, m[0])
					if hasText(c.read.blocks) {
						r.counts.merged++
					}
					continue
				}
			}
			cell := model.Cell{Col: c.col, ColSpan: c.span, RowSpan: 1, Props: c.read.props, Blocks: c.read.blocks}
			cell.Parts = wml.CellParts(&props, i, len(rows), n, len(cells))
			part := parts[cell.Parts]
			if part == nil {
				part = ptr(style.Part(cell.Parts))
				parts[cell.Parts] = part
			}
			r.restyle(cell.Blocks, part)
			row.Cells = append(row.Cells, cell)
			if c.merge != wml.MergeNone {
				// row.Cells has room for every cell of the row, so the
				// pointer stays good.
				next = append(next, merge{c.col, c.span, c.start, c.end, &row.Cells[len(row.Cells)-1]})
			}
		}
		above, next = next, above
	}
	if cols == 0 {
		return nil
	}
	return out
}

// restyle works out again the formatting of the paragraphs of a cell, with
// what the style of its table says of it.
func (r *reader) restyle(blocks []model.Block, table *wml.TablePart) {
	for _, b := range blocks {
		p := b.Para
		own, ok := r.own[p]
		if !ok {
			continue
		}
		delete(r.own, p)
		p.Props = r.cfg.Styles.ResolvePara(own, table)
		p.Mark = r.format(p.Style, r.share(own.Mark), table)
		for i := range p.Inlines {
			in := &p.Inlines[i]
			in.Format = r.format(p.Style, in.Direct, table)
		}
	}
}

func ptr[T any](v T) *T { return &v }

// gridCells places the cells of a row on the grid of the file. The older merge
// across columns (w:hMerge) joins cells and keeps the text of each.
func gridCells(row *rowRead) []gridCell {
	cells := make([]gridCell, 0, len(row.cells))
	col, across := row.props.Before, false
	for i := range row.cells {
		c := &row.cells[i]
		span := c.props.Span
		if n := len(cells); c.props.HMerge == wml.MergeContinue && across && n > 0 {
			cells[n-1].span += span
			cells[n-1].read.blocks = append(cells[n-1].read.blocks, c.blocks...)
		} else {
			across = c.props.HMerge != wml.MergeNone
			cells = append(cells, gridCell{col: col, span: span, merge: c.props.VMerge, read: c})
		}
		col += span
	}
	return cells
}

// hasText reports whether blocks hold any text.
func hasText(blocks []model.Block) bool {
	for p := range model.Paragraphs(blocks) {
		if p != nil && len(p.Inlines) > 0 {
			return true
		}
	}
	return false
}

// columns renumbers the columns of the cells so that they are the columns a
// reader sees, and returns how many there are and their widths in twips, 0
// where a width is not known.
//
// The grid of a file has more lines than the table has columns. Every place
// where a cell ever ended stays a grid line, and Word leaves columns a hair
// wide between cells that look aligned. Read as they stand, such a table is
// all merged cells, and rows that look alike start in different columns. So
// only the grid lines where a cell starts or ends count, and lines closer
// together than a sliver are one line, unless a cell lies between them. An
// indent that every row has is not a column.
func columns(rows [][]gridCell, widths []int) (int, []int) {
	end := 0
	for _, cells := range rows {
		if n := len(cells); n > 0 {
			end = max(end, cells[n-1].col+cells[n-1].span)
		}
	}
	// narrowest[k] is where the narrowest cell that starts at line k ends,
	// or 0 when no cell starts there; used[k] says that a cell starts or ends
	// at line k.
	used, narrowest := make([]bool, end+1), make([]int, end+1)
	for _, cells := range rows {
		for _, c := range cells {
			e := c.col + c.span
			used[c.col], used[e] = true, true
			if narrowest[c.col] == 0 || e < narrowest[c.col] {
				narrowest[c.col] = e
			}
		}
	}
	// index[k] is the column that starts at line k.
	index := make([]int, end+1)
	col, pos := -1, 0 // the column being formed, and where line k lies
	start, limit := 0, 0
	var sizes []int
	for k := 0; k <= end; k++ {
		if used[k] {
			// The line joins the one before it when it is within a sliver of
			// where that column started, and no cell lies between.
			if col < 0 || pos-start >= sliver || (limit != 0 && k >= limit) {
				col++
				start, limit = pos, 0
				sizes = append(sizes, 0)
			}
			if n := narrowest[k]; n != 0 && (limit == 0 || n < limit) {
				limit = n
			}
		}
		index[k] = max(col, 0)
		w := 0
		if k < len(widths) {
			w = widths[k]
		}
		if col >= 0 && k < end && sizes[col] >= 0 {
			if sizes[col] += w; w == 0 {
				sizes[col] = -1
			}
		}
		if w > 0 {
			pos += w
		} else {
			// A width that is not stated, or stated as nothing, is not
			// known, and what is not known is not a sliver.
			pos += sliver
		}
	}
	for _, cells := range rows {
		for i := range cells {
			c := &cells[i]
			c.start, c.end = c.col, c.col+c.span
			c.col, c.span = index[c.col], index[c.col+c.span]-index[c.col]
		}
	}
	// The last line ends the last column and begins none.
	sizes = sizes[:max(col, 0)]
	for i := range sizes {
		sizes[i] = max(sizes[i], 0)
	}
	return max(col, 0), sizes
}
