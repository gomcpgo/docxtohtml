package wml

import (
	"encoding/xml"
	"strconv"
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/xmlstream"
)

// Width is the width that a table asks for (w:tblW).
type Width struct {
	V    int    // in twips, or in fiftieths of a percent when Type is "pct"
	Type string // "dxa", "pct", or "" when the content decides
}

// readWidth reads w:w and w:type. A percentage may also be written as such,
// "50%" (ECMA-376 Part 1, 17.18.90).
func readWidth(el xml.StartElement) Width {
	v := strings.TrimSpace(Attr(el, "w"))
	switch typ := Attr(el, "type"); {
	case strings.HasSuffix(v, "%"):
		f, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64)
		if err != nil || f <= 0 {
			return Width{}
		}
		return Width{int(min(f, 100)*50 + 0.5), "pct"}
	case typ == "pct":
		if n := measure(v, 1); n.V > 0 {
			return Width{min(n.V, 5000), "pct"}
		}
	case typ == "dxa" || typ == "" && v != "":
		if n := measure(v, 20); n.V > 0 {
			return Width{n.V, "dxa"}
		}
	}
	return Width{}
}

// Lines is the borders around a table, a part of one or a cell, and between
// its rows and its columns.
type Lines struct {
	Borders          [4]Border
	InsideH, InsideV Border
}

// readLines reads a w:tblBorders or w:tcBorders element whose start tag has
// just been read.
func readLines(x *xmlstream.Reader, l *Lines) error {
	return Children(x, func(b xml.StartElement) error {
		switch b.Name.Local {
		case "insideH":
			l.InsideH = readBorder(b)
		case "insideV":
			l.InsideV = readBorder(b)
		default:
			if side, ok := side(b); ok {
				l.Borders[side] = readBorder(b)
			}
		}
		return x.Skip()
	})
}

func (l *Lines) inherit(base *Lines) {
	for i := range l.Borders {
		inheritBorder(&l.Borders[i], base.Borders[i])
	}
	inheritBorder(&l.InsideH, base.InsideH)
	inheritBorder(&l.InsideV, base.InsideV)
}

// TableProps is what a w:tblPr element states, or w:tblPrEx for one row.
type TableProps struct {
	Style  string // w:tblStyle
	Width  Width
	Align  string // w:jc
	Indent Opt    // w:tblInd, in twips
	Lines
	Margins [4]Opt // of the cells, in twips
	// Look is which parts of its style the table shows (w:tblLook), as the
	// bits of its w:val.
	Look Opt
	// RowBand and ColBand are how many rows and columns a band of a style
	// has, or 0 when not said.
	RowBand, ColBand int
	// Bidi says that the table runs from right to left (w:bidiVisual).
	Bidi bool
	// Float is the attributes of w:tblpPr, as name=value, of a table that
	// floats, or "".
	Float string
}

// The bits of w:tblLook.
const (
	LookFirstRow = 0x20
	LookLastRow  = 0x40
	LookFirstCol = 0x80
	LookLastCol  = 0x100
	LookNoHBand  = 0x200
	LookNoVBand  = 0x400
)

// readLook reads a w:tblLook, which has its bits in w:val, or in attributes
// of their own, or both.
func readLook(el xml.StartElement) Opt {
	n, err := strconv.ParseUint(Val(el), 16, 16)
	look := Opt{V: int(n), Set: true}
	if err != nil {
		look.V = 0
	}
	for name, bit := range map[string]int{"firstRow": LookFirstRow, "lastRow": LookLastRow, "firstColumn": LookFirstCol, "lastColumn": LookLastCol, "noHBand": LookNoHBand, "noVBand": LookNoVBand} {
		switch onOff(el, name, Unset) {
		case On:
			look.V |= bit
		case Off:
			look.V &^= bit
		}
	}
	return look
}

// ReadTableProps reads a w:tblPr or w:tblPrEx element whose start tag has
// just been read.
func ReadTableProps(x *xmlstream.Reader) (TableProps, error) {
	var p TableProps
	err := Children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "tblStyle":
			p.Style = Val(el)
		case "tblW":
			p.Width = readWidth(el)
		case "jc":
			p.Align = Val(el)
		case "tblInd":
			p.Indent = twips(el, "w")
		case "tblBorders":
			return readLines(x, &p.Lines)
		case "tblCellMar":
			return readMargins(x, &p.Margins)
		case "tblLook":
			p.Look = readLook(el)
		case "tblStyleRowBandSize":
			p.RowBand = columns(el)
		case "tblStyleColBandSize":
			p.ColBand = columns(el)
		case "bidiVisual":
			p.Bidi = Bool(el) == On
		case "tblpPr":
			var attrs []string
			for _, a := range el.Attr {
				attrs = append(attrs, a.Name.Local+"="+clip(a.Value))
			}
			p.Float = strings.Join(attrs, " ")
		}
		return x.Skip()
	})
	return p, err
}

// Inherit fills in what p does not state from base.
func (p *TableProps) Inherit(base *TableProps) {
	if p.Width.Type == "" {
		p.Width = base.Width
	}
	if p.Align == "" {
		p.Align = base.Align
	}
	pick(&p.Indent, base.Indent)
	p.Lines.inherit(&base.Lines)
	for i := range p.Margins {
		pick(&p.Margins[i], base.Margins[i])
	}
	pick(&p.Look, base.Look)
	pick(&p.RowBand, base.RowBand)
	pick(&p.ColBand, base.ColBand)
	pick(&p.Bidi, base.Bidi)
}

func inheritBorder(b *Border, base Border) {
	if b.Style == "" {
		*b = base
	}
}

// side returns the side of a border or margin element.
func side(el xml.StartElement) (int, bool) {
	s, ok := map[string]int{"top": Top, "left": Start, "start": Start, "bottom": Bottom, "right": End, "end": End}[el.Name.Local]
	return s, ok
}

// readMargins reads the cell margins of a w:tblCellMar or w:tcMar element
// whose start tag has just been read. A margin of the type "nil" is none.
func readMargins(x *xmlstream.Reader, m *[4]Opt) error {
	return Children(x, func(el xml.StartElement) error {
		if s, ok := side(el); ok {
			switch Attr(el, "type") {
			case "nil":
				m[s] = Opt{Set: true}
			case "", "dxa":
				if n := twips(el, "w"); n.Set {
					m[s] = Opt{V: max(n.V, 0), Set: true}
				}
			}
		}
		return x.Skip()
	})
}

// ReadGrid reads the widths of the columns of a w:tblGrid element whose start
// tag has just been read, in twips: 0 where a width is not stated.
func ReadGrid(x *xmlstream.Reader) ([]int, error) {
	var widths []int
	err := Children(x, func(el xml.StartElement) error {
		if el.Name.Local == "gridCol" && len(widths) < MaxColumns {
			widths = append(widths, max(twips(el, "w").V, 0))
		}
		return x.Skip()
	})
	return widths, err
}

// MaxColumns is the most columns Word allows in a table.
const MaxColumns = 63

// RowProps is what a w:trPr element states.
type RowProps struct {
	// Before is the columns of the grid that the row leaves empty at its
	// start.
	Before  int
	Height  Opt  // in twips, the least height of the row
	Exact   bool // Height is the height of the row
	Header  bool // repeated at the top of each page
	Deleted bool // a tracked change
	Changed bool // inserted, or its properties changed
	// Except is what the table's properties are in this row (w:tblPrEx).
	Except TableProps
}

// ReadRowProps reads a w:trPr element whose start tag has just been read.
func ReadRowProps(x *xmlstream.Reader) (RowProps, error) {
	var p RowProps
	err := Children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "gridBefore":
			p.Before = columns(el)
		case "trHeight":
			switch Attr(el, "hRule") {
			case "auto":
			case "exact":
				p.Height, p.Exact = twips(el, "val"), true
			default:
				p.Height = twips(el, "val")
			}
		case "tblHeader":
			p.Header = Bool(el) == On
		case "del":
			p.Deleted, p.Changed = true, true
		case "ins", "trPrChange":
			p.Changed = true
		}
		return x.Skip()
	})
	return p, err
}

// columns reads a number of grid columns.
func columns(el xml.StartElement) int {
	return min(max(measure(Val(el), 1).V, 0), MaxColumns)
}

// Merge is the part a cell plays in a merge.
type Merge int8

const (
	MergeNone     Merge = iota
	MergeRestart        // it begins a merged group
	MergeContinue       // it belongs to the group begun before it
)

func readMerge(el xml.StartElement) Merge {
	if Val(el) == "restart" {
		return MergeRestart
	}
	return MergeContinue
}

// CellProps is what a w:tcPr element states. The lines between rows and
// columns are those of a part of a table, in a table style.
type CellProps struct {
	Span           int   // the columns of the grid it covers, from 1
	VMerge, HMerge Merge // its part in a merge down rows and across columns
	Lines
	Shading Shading
	Margins [4]Opt // in twips
	VAlign  string // w:vAlign
	Deleted bool   // a tracked change
	Changed bool   // inserted, merged, or its properties changed
}

// Inherit fills in the look that p does not state from base.
func (p *CellProps) Inherit(base *CellProps) {
	p.Lines.inherit(&base.Lines)
	pick(&p.Shading, base.Shading)
	for i := range p.Margins {
		pick(&p.Margins[i], base.Margins[i])
	}
	pick(&p.VAlign, base.VAlign)
}

// ReadCellProps reads a w:tcPr element whose start tag has just been read.
func ReadCellProps(x *xmlstream.Reader) (CellProps, error) {
	p := CellProps{Span: 1}
	err := Children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "gridSpan":
			p.Span = max(columns(el), 1)
		case "vMerge":
			p.VMerge = readMerge(el)
		case "hMerge":
			p.HMerge = readMerge(el)
		case "tcBorders":
			return readLines(x, &p.Lines)
		case "shd":
			p.Shading = readShading(el)
		case "tcMar":
			return readMargins(x, &p.Margins)
		case "vAlign":
			p.VAlign = Val(el)
		case "cellDel":
			p.Deleted, p.Changed = true, true
		case "cellIns", "cellMerge", "tcPrChange":
			p.Changed = true
		}
		return x.Skip()
	})
	return p, err
}

// The parts of a table that a table style formats apart (w:tblStylePr), and
// the whole of it. Where parts meet, the later one wins in Word: a corner
// cell over its row, a first or last row over a column, and a column, or a
// band of columns, over a band of rows.
const (
	WholeTable = iota
	Band1Horz
	Band2Horz
	Band1Vert
	Band2Vert
	FirstCol
	LastCol
	FirstRow
	LastRow
	NWCell
	NECell
	SWCell
	SECell
	TableParts
)

var partNames = map[string]int{
	"wholeTable": WholeTable, "band1Horz": Band1Horz, "band2Horz": Band2Horz, "band1Vert": Band1Vert, "band2Vert": Band2Vert,
	"firstCol": FirstCol, "lastCol": LastCol, "firstRow": FirstRow, "lastRow": LastRow,
	"nwCell": NWCell, "neCell": NECell, "swCell": SWCell, "seCell": SECell,
}

// TablePart is what a table style says of a part of its tables: of the
// paragraphs and text in its cells, and of the cells. The lines of a part
// are on its sides and between its cells.
type TablePart struct {
	Para ParaProps
	Run  RunProps
	Cell CellProps
}

func (p *TablePart) inherit(base *TablePart) {
	p.Para.inherit(&base.Para)
	p.Run.inherit(&base.Run)
	p.Cell.Inherit(&base.Cell)
}

// readPart reads a w:tblStylePr element whose start tag has just been read.
func readPart(x *xmlstream.Reader, p *TablePart) error {
	return Children(x, func(el xml.StartElement) (err error) {
		switch el.Name.Local {
		case "pPr":
			p.Para, err = ReadParaProps(x)
		case "rPr":
			p.Run, err = ReadRunProps(x)
		case "tcPr":
			p.Cell, err = ReadCellProps(x)
		default:
			err = x.Skip()
		}
		return err
	})
}

// CellParts returns the parts of a table that a cell is in, a bit for each,
// in a table with the properties p. The cell is the cell-th of cells in its
// row, and the row the row-th of rows. Word counts the cells of a row, not
// the columns they stand in, and bands start after a first row or column
// that is shown. A table that does not say which parts it shows shows the
// first row, the first column and bands of rows.
func CellParts(p *TableProps, row, rows, cell, cells int) uint16 {
	look := LookFirstRow | LookFirstCol | LookNoVBand
	if p.Look.Set {
		look = p.Look.V
	}
	first, last := row == 0 && look&LookFirstRow != 0, row == rows-1 && look&LookLastRow != 0
	firstCol, lastCol := cell == 0 && look&LookFirstCol != 0, cell == cells-1 && look&LookLastCol != 0
	parts := uint16(1) << WholeTable
	for part, in := range map[int]bool{FirstRow: first, LastRow: last, FirstCol: firstCol, LastCol: lastCol,
		NWCell: first && firstCol, NECell: first && lastCol, SWCell: last && firstCol, SECell: last && lastCol} {
		if in {
			parts |= 1 << part
		}
	}
	if look&LookNoHBand == 0 && !first && !last {
		if look&LookFirstRow != 0 {
			row--
		}
		parts |= 1 << (Band1Horz + row/max(p.RowBand, 1)%2)
	}
	if look&LookNoVBand == 0 && !firstCol && !lastCol {
		if look&LookFirstCol != 0 {
			cell--
		}
		parts |= 1 << (Band1Vert + cell/max(p.ColBand, 1)%2)
	}
	return parts
}
