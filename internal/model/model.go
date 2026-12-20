// Package model is the document between the reader and the writer: the text
// in order, with the formatting that each piece ends up with. It knows
// nothing of XML or HTML.
package model

import (
	"iter"

	"github.com/gomcpgo/docxtohtml/internal/wml"
)

// Document is the content of a document.
type Document struct {
	Blocks []Block
	// Sections is the sections in order, at least one. Each ends before the
	// block at its End, and the last at the end of Blocks.
	Sections []Section
}

// Section is a part of the document with a page setup of its own.
type Section struct {
	wml.Section
	End int
	// Header and Footer are what the section shows at the top and the
	// bottom of its pages.
	Header, Footer Headers
}

// Headers is the headers or footers of the pages of a section: of most
// pages, of its first page and of even pages, in the order of wml.PageKinds.
// A first or even one that is nil is that of most pages, and a nil one of
// most pages is none.
type Headers [3]*Header

// Header is a header or footer.
type Header struct {
	Blocks []Block
}

// Block is a paragraph, a table, or a page break between two.
type Block struct {
	Para  *Paragraph
	Table *Table
}

// Break reports whether the block is a page break.
func (b Block) Break() bool { return b.Para == nil && b.Table == nil }

// Paragraphs returns the paragraphs of blocks in the order of the text, those
// in tables too. A nil stands between paragraphs that do not follow each other:
// at a page break, and at the edges of tables and cells.
func Paragraphs(blocks []Block) iter.Seq[*Paragraph] {
	return func(yield func(*Paragraph) bool) { paragraphs(blocks, yield) }
}

func paragraphs(blocks []Block, yield func(*Paragraph) bool) bool {
	for _, b := range blocks {
		switch {
		case b.Para != nil:
			if !yield(b.Para) {
				return false
			}
		case b.Table != nil:
			if !yield(nil) {
				return false
			}
			for _, row := range b.Table.Rows {
				for _, c := range row.Cells {
					if !paragraphs(c.Blocks, yield) || !yield(nil) {
						return false
					}
				}
			}
		default:
			if !yield(nil) {
				return false
			}
		}
	}
	return true
}

// Table is a table, with its cells on the columns that a reader sees.
type Table struct {
	Props wml.TableProps
	// Columns is the width of each column in twips, 0 where it is not known.
	Columns []int
	Rows    []Row
}

// Row is a row of a table. Header rows are at the top.
type Row struct {
	Props  wml.RowProps
	Header bool
	Cells  []Cell
}

// Cell is a cell of a table. A cell merged with others is in the row where
// the merge begins, and covers the rows below as well.
type Cell struct {
	Col, ColSpan, RowSpan int
	Props                 wml.CellProps
	// Parts is the parts of its table that the cell is in, as far as the
	// table's style goes: a bit for each (wml.CellParts).
	Parts  uint16
	Blocks []Block
}

// Paragraph is one paragraph.
type Paragraph struct {
	Style *wml.Style
	// Props is the properties the paragraph ends up with.
	Props wml.ParaProps
	// Mark is the formatting that the paragraph mark ends up with.
	Mark    *wml.RunProps
	Inlines []Inline
	// Number is the paragraph's place in a list, or nil.
	Number *Number
	// Marks is the bookmarks at the end of the paragraph, after all text.
	Marks []string
}

// Number is the place of a paragraph in a list, and the number that Word
// shows for it.
type Number struct {
	// List is the definition that counts, and Levels what its levels look
	// like here. Paragraphs of the same list share both.
	List   *wml.AbstractNum
	Levels *[wml.Levels]wml.Level
	Level  int
	// Counts holds the numbers of the levels up to this one.
	Counts [wml.Levels]int
	// Label is what Word shows: "4.2", "(b)" or a bullet.
	Label string
	// FromStyle reports that the number belongs to the paragraph's style.
	FromStyle bool
}

// InlineKind says what an Inline is.
type InlineKind int

const (
	Text InlineKind = iota
	LineBreak
	Picture
)

// Inline is a piece of a paragraph.
type Inline struct {
	Kind InlineKind
	Text string
	// Direct is the formatting stated on the run, and Format the one it
	// ends up with. Runs that are formatted alike share them.
	Direct, Format *wml.RunProps
	Link           Link
	// Marks is the bookmarks that start here.
	Marks []string
	// Field is "page" or "pages" in the page number or the page count that
	// Word last showed, or "".
	Field string
	// Picture is the picture of a piece of kind Picture.
	Picture *Image
}

// Image is a picture in the text.
type Image struct {
	// Part is the part of the package that holds it, and Link the address
	// of one outside the package, which is never fetched.
	Part, Link string
	// Width and Height are its size in EMU, 0 where it is not known.
	Width, Height int
	Alt           string
	// Crop is how much is cut off its left, top, right and bottom, in
	// percent, or "".
	Crop string
	// Float is where a floating picture stands, as name=value, or "".
	Float string
	// Src is where the HTML finds it, set once it is read: "media/" and a
	// name. A picture without one is left out.
	Src string
}

// Link is where text links to: an address, or else a bookmark of the
// document, or nowhere.
type Link struct {
	URL, Bookmark string
}
