// Package model is the document between the reader and the writer: the text
// in order, with the formatting that each piece ends up with. It knows
// nothing of XML or HTML.
package model

import "github.com/gomcpgo/docxtohtml/internal/wml"

// Document is the content of a document.
type Document struct {
	Blocks []Block
}

// Block is a paragraph, or a page break between two.
type Block struct {
	Para *Paragraph // nil for a page break
}

// Paragraph is one paragraph.
type Paragraph struct {
	Style *wml.Style
	// Props is the properties the paragraph ends up with.
	Props wml.ParaProps
	// Mark is the formatting that the paragraph mark ends up with.
	Mark    *wml.RunProps
	Inlines []Inline
	// Marks is the bookmarks at the end of the paragraph, after all text.
	Marks []string
}

// InlineKind says what an Inline is.
type InlineKind int

const (
	Text InlineKind = iota
	LineBreak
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
}

// Link is where text links to: an address, or else a bookmark of the
// document, or nowhere.
type Link struct {
	URL, Bookmark string
}
