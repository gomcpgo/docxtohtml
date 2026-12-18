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
