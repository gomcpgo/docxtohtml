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

// TableProps is what a w:tblPr element states.
type TableProps struct {
	Width  Width
	Align  string // w:jc
	Indent Opt    // w:tblInd, in twips
}

// ReadTableProps reads a w:tblPr element whose start tag has just been read.
func ReadTableProps(x *xmlstream.Reader) (TableProps, error) {
	var p TableProps
	err := Children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "tblW":
			p.Width = readWidth(el)
		case "jc":
			p.Align = Val(el)
		case "tblInd":
			p.Indent = twips(el, "w")
		}
		return x.Skip()
	})
	return p, err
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
	Header  bool // repeated at the top of each page
	Deleted bool // a tracked change
	Changed bool // inserted, or its properties changed
}

// ReadRowProps reads a w:trPr element whose start tag has just been read.
func ReadRowProps(x *xmlstream.Reader) (RowProps, error) {
	var p RowProps
	err := Children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "gridBefore":
			p.Before = columns(el)
		case "trHeight":
			p.Height = twips(el, "val")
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

// CellProps is what a w:tcPr element states.
type CellProps struct {
	Span           int   // the columns of the grid it covers, from 1
	VMerge, HMerge Merge // its part in a merge down rows and across columns
	Deleted        bool  // a tracked change
	Changed        bool  // inserted, merged, or its properties changed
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
		case "cellDel":
			p.Deleted, p.Changed = true, true
		case "cellIns", "cellMerge", "tcPrChange":
			p.Changed = true
		}
		return x.Skip()
	})
	return p, err
}
