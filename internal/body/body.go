// Package body reads the main part of a Word document into the model.
//
// The document is read as Word shows it with tracked changes accepted. What
// is not converted yet is read for its text, so that no text is lost, and
// counted in a warning.
package body

import (
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gomcpgo/docxtohtml/internal/diag"
	"github.com/gomcpgo/docxtohtml/internal/model"
	"github.com/gomcpgo/docxtohtml/internal/symbols"
	"github.com/gomcpgo/docxtohtml/internal/wml"
	"github.com/gomcpgo/docxtohtml/internal/xmlstream"
)

const (
	nsMath    = "http://schemas.openxmlformats.org/officeDocument/2006/math"
	nsDrawing = "http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"
	nsA       = "http://schemas.openxmlformats.org/drawingml/2006/main"
	nsPicture = "http://schemas.openxmlformats.org/drawingml/2006/picture"
	nsVML     = "urn:schemas-microsoft-com:vml"
	nsOffice  = "urn:schemas-microsoft-com:office:office"

	maxFields = 64   // nested fields
	maxInstr  = 4096 // bytes of one field instruction kept
	maxMark   = 256  // bytes of the name of a bookmark
)

// Kinds of warnings.
const (
	WarnDamaged      = "damaged"
	WarnNotConverted = "not-converted"
	WarnHidden       = "hidden-text"
	WarnChanges      = "tracked-changes"
	WarnLink         = "link"
	WarnSymbol       = "symbol"
	WarnTab          = "tab"
	WarnDropCap      = "drop-cap"
	WarnAltChunk     = "embedded-content"
	WarnColumnBreak  = "column-break"
	WarnFloating     = "floating-picture"
	WarnPicture      = "picture"
)

// Understood reports whether the reader handles the elements of a namespace
// that an mc:Choice requires: text boxes in drawing shapes, groups and
// canvases, and the Word extensions that only add attributes and markers. For
// anything else, such as newer chart and ink formats, the fallback is the
// better branch, since it holds a picture or plain markup.
func Understood(ns string) bool {
	switch ns {
	case "http://schemas.microsoft.com/office/word/2010/wordprocessingShape",
		"http://schemas.microsoft.com/office/word/2010/wordprocessingGroup",
		"http://schemas.microsoft.com/office/word/2010/wordprocessingCanvas",
		"http://schemas.microsoft.com/office/word/2010/wordprocessingDrawing":
		return true
	}
	return strings.HasPrefix(ns, "http://schemas.microsoft.com/office/word/20") && strings.Contains(ns, "/wordml")
}

// Config is what the reader needs besides the part itself.
type Config struct {
	Styles    *wml.Styles
	Numbering *wml.Numbering
	// Links maps the relationship ID of an external hyperlink to its
	// address.
	Links map[string]string
	// Images maps the relationship ID of a picture to where it is.
	Images map[string]model.Image
	Log    *diag.Log
}

// field is a field that has begun and not ended. Between its begin and its
// separator comes the instruction, which is not text of the document; then
// the result that the last program to save the file left in it.
type field struct {
	instr    strings.Builder
	inResult bool
	gone     bool // its start is deleted text, and its result goes with it
	link     model.Link
	kind     string // "page" or "pages" for a page number or count
}

type reader struct {
	x   *xmlstream.Reader
	cfg Config
	doc *model.Document
	// out takes the blocks read: those of the document, or of a text box.
	out *[]model.Block

	fields   []*field
	overflow int // fields begun beyond maxFields

	// carry is the content of a paragraph that runs on into the next: one
	// whose mark is deleted or hidden, or a drop cap. held is the properties
	// of the paragraph with a hidden mark that it began with, which the
	// whole then has, or nil.
	carry []piece
	held  *heldPara
	marks []string // bookmarks begun and not yet attached to anything

	tables  []*tableRead // the tables that are open, the innermost last
	lists   *lists
	formats map[formatKey]*wml.RunProps
	direct  map[wml.RunProps]*wml.RunProps
	// own is the properties that the paragraphs in the open tables state,
	// which are worked out again with those of their cells when the table
	// ends.
	own    map[*model.Paragraph]wml.ParaProps
	counts counts
	last   wml.Section // of the last section, which the body ends with
}

type heldPara struct {
	props  wml.ParaProps
	number *model.Number
}

type formatKey struct {
	style *wml.Style
	run   *wml.RunProps
	table *wml.TablePart
}

// piece is a part of a paragraph while it is read.
type piece struct {
	model.Inline
	brk     breakKind
	dropCap bool // set in the formatting of the paragraph it runs into
}

type breakKind int

const (
	noBreak breakKind = iota
	pageBreak
	columnBreak
)

type counts struct {
	notes, comments, boxes, equations, objects, forms int

	hidden, changes, tabs, dropCaps, columns, merged, floats, floatingPictures, lostPictures int
	links, symbols                                                                           map[string]int
}

// Read reads the main part from x, which must be at its start. Damage part of
// the way through ends the reading with a warning, and what was read before it
// is returned. Damage before any text is an error, as is a limit.
func Read(x *xmlstream.Reader, cfg Config) (*model.Document, error) {
	doc := &model.Document{}
	r := &reader{x: x, cfg: cfg, doc: doc, out: &doc.Blocks, lists: newLists(cfg.Numbering, cfg.Styles),
		formats: map[formatKey]*wml.RunProps{}, direct: map[wml.RunProps]*wml.RunProps{}, own: map[*model.Paragraph]wml.ParaProps{},
		counts: counts{links: map[string]int{}, symbols: map[string]int{}}}
	err := r.blocks(0)
	r.closeTables(0) // those that damage cut off
	r.flush()
	doc.Sections = append(doc.Sections, model.Section{Section: r.last, End: len(doc.Blocks)})
	if err != nil {
		if !errors.Is(err, diag.ErrDamaged) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, err
		}
		if len(doc.Blocks) == 0 {
			return nil, diag.Damaged("%v", err)
		}
		cfg.Log.Add(WarnDamaged, "the document is damaged, and was read up to the damage: %v", err)
	}
	r.report()
	return doc, nil
}

func (r *reader) report() {
	c, log := &r.counts, r.cfg.Log
	for _, n := range []struct {
		what string
		n    int
	}{
		{"footnotes and endnotes", c.notes},
		{"comments", c.comments},
		{"text boxes, whose text is written after the paragraph they belong to", c.boxes},
		{"equations, which are written as text", c.equations},
		{"embedded objects and charts", c.objects},
		{"form fields", c.forms},
	} {
		log.Count(WarnNotConverted, "not converted yet: "+n.what, n.n)
	}
	r.lists.report(log)
	log.Count(WarnHidden, "pieces of hidden text were left out", c.hidden)
	log.Count(WarnChanges, "tracked changes were written as accepted", c.changes)
	log.Count(WarnTab, "tabs were written as a wide space", c.tabs)
	log.Count(WarnDropCap, "drop caps were written as ordinary letters", c.dropCaps)
	log.Count(WarnColumnBreak, "column breaks were dropped", c.columns)
	log.Count(WarnMergedCell, "cells merged into the cell above them had text, which was left out as Word does not show it", c.merged)
	log.Count(WarnFloatingTable, "floating tables were written in the text where they are anchored", c.floats)
	log.Count(WarnFloating, "floating pictures were written in the text where they are anchored", c.floatingPictures)
	log.Count(WarnPicture, "pictures that the document does not hold were left out", c.lostPictures)
	for _, scheme := range sortedKeys(c.links) {
		log.Count(WarnLink, "links of the kind "+strconv.Quote(scheme)+" were written as plain text", c.links[scheme])
	}
	for _, font := range sortedKeys(c.symbols) {
		log.Count(WarnSymbol, "characters of the symbol font "+strconv.Quote(font)+" have no equivalent and show only where the font is installed", c.symbols[font])
	}
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// blocks reads block-level content until the element at depth until has
// ended, or to the end of the part when until is 0. Content controls and other
// containers are passed through.
func (r *reader) blocks(until int) error {
	for {
		tok, err := r.x.Token()
		if err == io.EOF {
			if until == 0 {
				return nil
			}
			return io.ErrUnexpectedEOF
		}
		if err != nil {
			return err
		}
		switch el := tok.(type) {
		case xml.EndElement:
			r.closeTables(r.x.Depth())
			if r.x.Depth() < until {
				return nil
			}
		case xml.StartElement:
			if el.Name.Space != wml.NS {
				continue
			}
			switch el.Name.Local {
			case "p":
				err = r.paragraph()
			case "tbl":
				r.flush()
				r.tables = append(r.tables, &tableRead{depth: r.x.Depth(), out: r.out})
			case "tblPr", "tblGrid", "tr", "tblPrEx", "trPr", "tc", "tcPr":
				err = r.tablePart(el)
			case "bookmarkStart":
				r.bookmark(el)
			case "altChunk":
				r.cfg.Log.Add(WarnAltChunk, "content in another format, stored in the document, was left out")
				err = r.x.Skip()
			case "sectPr":
				if r.out == &r.doc.Blocks {
					r.last, err = wml.ReadSection(r.x)
				} else {
					err = r.x.Skip()
				}
			case "sdtPr", "sdtEndPr":
				err = r.x.Skip()
			}
			if err != nil {
				return err
			}
		}
	}
}

func (r *reader) bookmark(el xml.StartElement) {
	if name := wml.Attr(el, "name"); name != "" && len(name) <= maxMark {
		r.marks = append(r.marks, name)
	}
}

// para is the paragraph being read.
type para struct {
	depth  int
	props  wml.ParaProps
	style  *wml.Style
	pieces []piece
	boxes  []model.Block // text boxes anchored in the paragraph

	links  []linkFrame // the open w:hyperlink elements
	simple []int       // depths of the open w:fldSimple elements
	gone   []int       // depths of the open w:del and w:moveFrom elements

	run    int // depth of the run being read, or 0
	direct *wml.RunProps

	draw   *drawing // the drawing being read, or nil
	object int      // depth of the open w:object, or 0
}

type linkFrame struct {
	depth int
	link  model.Link
}

func (r *reader) paragraph() error {
	p := &para{depth: r.x.Depth(), style: r.cfg.Styles.Paragraph("")}
	for {
		tok, err := r.x.Token()
		if err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			r.finish(p) // keep what was read of it
			return err
		}
		switch el := tok.(type) {
		case xml.EndElement:
			d := r.x.Depth()
			if d < p.depth {
				r.finish(p)
				return nil
			}
			if p.run > d {
				p.run = 0
			}
			for n := len(p.links); n > 0 && p.links[n-1].depth > d; n = len(p.links) {
				p.links = p.links[:n-1]
			}
			for n := len(p.simple); n > 0 && p.simple[n-1] > d; n = len(p.simple) {
				p.simple = p.simple[:n-1]
				r.endField()
			}
			for n := len(p.gone); n > 0 && p.gone[n-1] > d; n = len(p.gone) {
				p.gone = p.gone[:n-1]
			}
			if p.draw != nil && p.draw.depth > d {
				r.endDrawing(p)
			}
			if p.object > d {
				p.object = 0
			}
		case xml.StartElement:
			if err := r.inline(p, el); err != nil {
				if err == io.EOF {
					err = io.ErrUnexpectedEOF
				}
				r.finish(p)
				return err
			}
		}
	}
}

// inline handles a start tag inside a paragraph. What it does not know is
// passed through: text is only ever taken from w:t in a run, so the content
// of a wrapper cannot add anything that is not text.
func (r *reader) inline(p *para, el xml.StartElement) error {
	x := r.x
	switch el.Name.Space {
	case wml.NS:
	case nsMath:
		if el.Name.Local != "oMath" && el.Name.Local != "oMathPara" {
			return nil
		}
		text, err := r.math()
		if r.present(p) {
			r.counts.equations++
			r.add(p, piece{Inline: model.Inline{Text: text}})
		}
		return err
	case nsDrawing, nsA, nsPicture, nsVML:
		return r.drawingPart(p, el)
	case nsOffice:
		if el.Name.Local == "OLEObject" && r.present(p) {
			r.counts.objects++
		}
		return nil
	default:
		return nil
	}

	switch el.Name.Local {
	case "pPr":
		props, err := wml.ReadParaProps(x)
		p.props, p.style = props, r.cfg.Styles.Paragraph(props.Style)
		if props.Changed {
			r.counts.changes++
		}
		return err
	case "r":
		p.run, p.direct = x.Depth(), r.share(wml.RunProps{})
	case "rPr":
		if p.run == 0 || x.Depth() != p.run+1 {
			return x.Skip()
		}
		props, err := wml.ReadRunProps(x)
		p.direct = r.share(props)
		return err
	case "t":
		s, err := r.chars()
		r.text(p, s)
		return err
	case "delText":
		return x.Skip()
	case "tab", "ptab":
		if r.shown(p) {
			r.counts.tabs++
			r.add(p, piece{Inline: model.Inline{Text: "\t"}})
		}
		return x.Skip()
	case "br", "cr":
		if r.shown(p) {
			b := piece{Inline: model.Inline{Kind: model.LineBreak}}
			switch typ := wml.Attr(el, "type"); {
			case el.Name.Local == "br" && typ == "page":
				b.brk = pageBreak
			case el.Name.Local == "br" && typ == "column":
				b.brk = columnBreak
			}
			r.add(p, b)
		}
		return x.Skip()
	case "noBreakHyphen":
		r.literal(p, "\u2011")
		return x.Skip()
	case "softHyphen":
		r.literal(p, "\u00AD")
		return x.Skip()
	case "sym":
		r.symbol(p, wml.Attr(el, "font"), wml.Attr(el, "char"))
		return x.Skip()
	case "instrText":
		s, err := r.chars()
		if n := len(r.fields); n > 0 && r.overflow == 0 && !r.fields[n-1].inResult && len(p.gone) == 0 {
			if f := r.fields[n-1]; f.instr.Len() < maxInstr {
				f.instr.WriteString(s)
			}
		}
		return err
	case "fldChar":
		switch wml.Attr(el, "fldCharType") {
		case "begin":
			present := r.present(p)
			r.beginField("", len(p.gone) > 0)
			return wml.Children(x, func(c xml.StartElement) error {
				if c.Name.Local == "ffData" && present {
					r.counts.forms++
				}
				return x.Skip()
			})
		case "separate":
			r.separate()
		case "end":
			r.endField()
		}
		return x.Skip()
	case "fldSimple":
		r.beginField(wml.Attr(el, "instr"), len(p.gone) > 0)
		r.separate()
		p.simple = append(p.simple, x.Depth())
	case "hyperlink":
		var link model.Link
		for _, a := range el.Attr {
			if a.Name.Local == "id" && a.Name.Space != wml.NS {
				link.URL = r.cfg.Links[a.Value]
			}
		}
		p.links = append(p.links, linkFrame{x.Depth(), r.safeLink(link.URL, wml.Attr(el, "anchor"))})
	case "del", "moveFrom":
		// Deleted text is read past, not skipped: a field may begin or end
		// inside it, and the count of open fields has to stay right.
		r.counts.changes++
		p.gone = append(p.gone, x.Depth())
	case "ins", "moveTo":
		r.counts.changes++
	case "bookmarkStart":
		r.bookmark(el)
	case "drawing", "pict":
		if p.draw == nil && p.object == 0 {
			p.draw = &drawing{depth: x.Depth(), vml: el.Name.Local == "pict"}
		}
	case "object":
		p.object = x.Depth()
	case "txbxContent":
		if !r.present(p) {
			return x.Skip()
		}
		return r.textBox(p)
	case "footnoteReference", "endnoteReference":
		if r.present(p) {
			r.counts.notes++
		}
		return x.Skip()
	case "commentReference":
		if r.present(p) {
			r.counts.comments++
		}
		return x.Skip()
	case "sdtPr", "sdtEndPr", "rt", "annotationRef", "footnoteRef", "endnoteRef", "separator", "continuationSeparator":
		return x.Skip()
	}
	return nil
}

// share returns the one copy kept of some direct formatting, so that runs
// formatted alike can be told by their pointer.
func (r *reader) share(props wml.RunProps) *wml.RunProps {
	if p := r.direct[props]; p != nil {
		return p
	}
	r.direct[props] = &props
	return &props
}

// format returns the formatting of text with the given direct formatting in
// a paragraph of a style, in a cell whose table's style gives it table, or
// nil.
func (r *reader) format(style *wml.Style, direct *wml.RunProps, table *wml.TablePart) *wml.RunProps {
	key := formatKey{style, direct, table}
	f := r.formats[key]
	if f == nil {
		resolved := r.cfg.Styles.ResolveRun(style, *direct, table)
		f = &resolved
		r.formats[key] = f
	}
	return f
}

// present reports whether content here is part of the document with its
// changes accepted: not deleted, and not a field instruction.
func (r *reader) present(p *para) bool {
	if len(p.gone) > 0 {
		return false
	}
	for _, f := range r.fields {
		if !f.inResult || f.gone {
			return false
		}
	}
	return true
}

// shown reports whether content of the run being read is part of the
// document and not hidden.
func (r *reader) shown(p *para) bool {
	if p.run == 0 || !r.present(p) {
		return false
	}
	if r.format(p.style, p.direct, nil).Vanish == wml.On {
		r.counts.hidden++
		return false
	}
	return true
}

// text adds the text of a w:t.
func (r *reader) text(p *para, s string) {
	if s == "" || !r.shown(p) {
		return
	}
	f := r.format(p.style, p.direct, nil)
	font := f.Ascii.Name
	if font == "" {
		font = f.HAnsi.Name
	}
	if symbols.Font(font) && f.Ascii.Theme == "" {
		// Each character is a position in the font.
		for _, c := range s {
			pos, ok := symbols.Position(c)
			if !ok {
				r.add(p, piece{Inline: model.Inline{Text: string(c)}})
				continue
			}
			r.glyph(p, font, pos)
		}
		return
	}
	// Line ends and tabs typed into the XML are not those of the document,
	// which have elements of their own.
	r.add(p, piece{Inline: model.Inline{Text: strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(s)}})
}

func (r *reader) literal(p *para, s string) {
	if r.shown(p) {
		r.add(p, piece{Inline: model.Inline{Text: s}})
	}
}

// symbol handles w:sym, a single character of a named font.
func (r *reader) symbol(p *para, font, char string) {
	code, err := strconv.ParseUint(char, 16, 32)
	if err != nil || !r.shown(p) {
		return
	}
	c := rune(code)
	if pos, ok := symbols.Position(c); ok && (symbols.Font(font) || c >= 0xF000) {
		r.glyph(p, font, pos)
		return
	}
	if utf8.ValidRune(c) && c >= 0x20 {
		r.add(p, piece{Inline: model.Inline{Text: string(c), Direct: r.inFont(p.direct, font)}})
	}
}

// glyph adds a character of a symbol font: the Unicode character that looks
// the same, in the font of the text around it, or else the position itself in
// the private use area, which shows where the font is installed.
func (r *reader) glyph(p *para, font string, pos byte) {
	if c, ok := symbols.Map(font, pos); ok {
		r.add(p, piece{Inline: model.Inline{Text: string(c), Direct: r.inFont(p.direct, "")}})
		return
	}
	r.counts.symbols[font]++
	r.add(p, piece{Inline: model.Inline{Text: string(rune(0xF000) + rune(pos)), Direct: r.inFont(p.direct, font)}})
}

// inFont returns direct formatting with another font, or with the font of
// the paragraph when name is empty.
func (r *reader) inFont(direct *wml.RunProps, name string) *wml.RunProps {
	d := *direct
	f := wml.Font{Name: name}
	d.Ascii, d.HAnsi, d.EastAsia, d.Complex = f, f, f, f
	return r.share(d)
}

// add adds a piece to the paragraph, with the link and the formatting in
// force.
func (r *reader) add(p *para, in piece) {
	if in.Direct == nil {
		if in.Direct = p.direct; in.Direct == nil {
			in.Direct = r.share(wml.RunProps{})
		}
	}
	in.Link = r.link(p)
	for _, f := range r.fields {
		if f.kind != "" {
			in.Field = f.kind
		}
	}
	if in.brk == noBreak && len(r.marks) > 0 {
		in.Marks, r.marks = r.marks, nil
	}
	p.pieces = append(p.pieces, in)
}

// textBox reads the paragraphs of a text box, which are written after the
// paragraph it is anchored in.
func (r *reader) textBox(p *para) error {
	r.counts.boxes++
	out, carry, held, marks := r.out, r.carry, r.held, r.marks
	var blocks []model.Block
	r.out, r.carry, r.held, r.marks = &blocks, nil, nil, nil
	err := r.blocks(r.x.Depth())
	r.flush()
	r.out, r.carry, r.held, r.marks = out, carry, held, marks
	p.boxes = append(p.boxes, blocks...)
	return err
}

// chars returns the text content of the element whose start tag was read
// last.
func (r *reader) chars() (string, error) {
	depth := r.x.Depth()
	var sb strings.Builder
	for {
		tok, err := r.x.Token()
		if err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return sb.String(), err
		}
		switch t := tok.(type) {
		case xml.CharData:
			sb.Write(t)
		case xml.EndElement:
			if r.x.Depth() < depth {
				return sb.String(), nil
			}
		}
	}
}

// math returns the text of an equation, with a slash between the two halves
// of a fraction.
func (r *reader) math() (string, error) {
	depth := r.x.Depth()
	var sb strings.Builder
	for {
		tok, err := r.x.Token()
		if err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return sb.String(), err
		}
		switch el := tok.(type) {
		case xml.EndElement:
			if r.x.Depth() < depth {
				return sb.String(), nil
			}
		case xml.StartElement:
			if el.Name.Space != nsMath {
				continue
			}
			switch el.Name.Local {
			case "t":
				s, err := r.chars()
				sb.WriteString(s)
				if err != nil {
					return sb.String(), err
				}
			case "den":
				sb.WriteByte('/')
			}
		}
	}
}

// link returns where text at this point links to.
func (r *reader) link(p *para) model.Link {
	for i := len(r.fields) - 1; i >= 0; i-- {
		if l := r.fields[i].link; l != (model.Link{}) {
			return l
		}
	}
	if n := len(p.links); n > 0 {
		return p.links[n-1].link
	}
	return model.Link{}
}

// safeLink returns a link to an address when it is of a kind that is safe in
// a page: the web, mail or a telephone number. Any other, such as a script or
// a file path, is dropped and counted, and its text stays. With no address,
// the link is to a bookmark.
func (r *reader) safeLink(url, bookmark string) model.Link {
	url = strings.TrimSpace(url)
	if url == "" {
		return model.Link{Bookmark: bookmark}
	}
	scheme, _, ok := strings.Cut(url, ":")
	if scheme = strings.ToLower(scheme); ok {
		switch scheme {
		case "http", "https", "mailto", "tel":
			if bookmark != "" && !strings.Contains(url, "#") {
				url += "#" + bookmark
			}
			return model.Link{URL: url}
		}
	}
	if !ok || len(scheme) > 20 || strings.Trim(scheme, "abcdefghijklmnopqrstuvwxyz0123456789+-") != "" {
		scheme = "relative"
	}
	r.counts.links[scheme]++
	return model.Link{}
}

func (r *reader) beginField(instr string, gone bool) {
	if len(r.fields) >= maxFields {
		r.overflow++
		return
	}
	f := &field{gone: gone}
	f.instr.WriteString(instr)
	r.fields = append(r.fields, f)
}

func (r *reader) endField() {
	if r.overflow > 0 {
		r.overflow--
	} else if n := len(r.fields); n > 0 {
		r.fields = r.fields[:n-1]
	}
}

// separate ends the instruction of the innermost field. A HYPERLINK field
// makes its result a link.
func (r *reader) separate() {
	n := len(r.fields)
	if n == 0 || r.overflow > 0 {
		return
	}
	f := r.fields[n-1]
	f.inResult = true
	args := fieldArgs(f.instr.String())
	if len(args) > 0 {
		f.kind = map[string]string{"PAGE": "page", "NUMPAGES": "pages"}[strings.ToUpper(args[0])]
	}
	if len(args) == 0 || !strings.EqualFold(args[0], "HYPERLINK") {
		return
	}
	// HYPERLINK "address" \l "bookmark" \o "tip" \t "frame" \n \m
	url, bookmark := "", ""
	for i := 1; i < len(args); i++ {
		switch a := args[i]; {
		case strings.EqualFold(a, `\l`):
			if i+1 < len(args) {
				bookmark = args[i+1]
				i++
			}
		case strings.EqualFold(a, `\o`), strings.EqualFold(a, `\t`):
			i++
		case strings.HasPrefix(a, `\`):
		case url == "":
			url = a
		}
	}
	f.link = r.safeLink(url, bookmark)
}

// fieldArgs splits a field instruction into its words. A word in double
// quotes may hold spaces, and a backslash inside the quotes makes the next
// character literal.
func fieldArgs(instr string) []string {
	var args []string
	var cur strings.Builder
	quoted, any := false, false
	for i := 0; i < len(instr); i++ {
		c := instr[i]
		switch {
		case quoted && c == '\\' && i+1 < len(instr) && (instr[i+1] == '"' || instr[i+1] == '\\'):
			i++
			cur.WriteByte(instr[i])
		case c == '"':
			quoted = !quoted
			any = true
		case !quoted && (c == ' ' || c == '\t' || c == '\n' || c == '\r'):
			if any {
				args = append(args, cur.String())
				cur.Reset()
				any = false
			}
		default:
			cur.WriteByte(c)
			any = true
		}
	}
	if any {
		args = append(args, cur.String())
	}
	return args
}

// finish ends a paragraph: it becomes blocks, or runs on into the next.
func (r *reader) finish(p *para) {
	for range p.simple {
		r.endField() // cut off by damage
	}
	pieces := append(r.carry, p.pieces...)
	r.carry = nil
	switch {
	case p.props.DropCap:
		r.counts.dropCaps++
		for i := range pieces {
			pieces[i].dropCap = true
		}
		r.carry = pieces
	case p.props.MarkDeleted:
		r.carry = pieces
	case r.format(p.style, r.share(p.props.Mark), nil).Vanish == wml.On:
		// Word runs a paragraph whose mark is hidden into the next one, and
		// still counts both in their lists.
		number := r.lists.number(&p.props)
		if r.held == nil && len(pieces) > 0 {
			r.held = &heldPara{p.props, number}
		}
		r.carry = pieces
	default:
		out := heldPara{p.props, r.lists.number(&p.props)}
		if r.held != nil {
			out, r.held = *r.held, nil
		}
		r.emit(out, pieces)
	}
	*r.out = append(*r.out, p.boxes...)
	if s := p.props.Section; s != nil && r.out == &r.doc.Blocks {
		r.doc.Sections = append(r.doc.Sections, model.Section{Section: *s, End: len(r.doc.Blocks)})
	}
}

// flush writes a paragraph that was to run on into a next one that never
// came.
func (r *reader) flush() {
	if len(r.carry) > 0 {
		var out heldPara
		if r.held != nil {
			out = *r.held
		}
		r.emit(out, r.carry)
	}
	r.carry, r.held = nil, nil
}

// emit turns a paragraph into blocks. A page break in its text ends it: what
// follows goes on as a paragraph of its own after the break.
func (r *reader) emit(p heldPara, pieces []piece) {
	style, number, own := r.cfg.Styles.Paragraph(p.props.Style), p.number, p.props
	first := 0
	for i, in := range pieces {
		if in.brk != pageBreak {
			continue
		}
		if i > first {
			r.block(style, own, number, pieces[first:i])
			number = nil
			// The rest is the same paragraph to Word, so it does not begin
			// like a new one.
			own.Before, own.BeforeAuto, own.FirstLine, own.PageBreakBefore = wml.Opt{Set: true}, wml.Off, wml.Opt{Set: true}, wml.Off
		}
		*r.out = append(*r.out, model.Block{})
		first = i + 1
	}
	if first == 0 || first < len(pieces) {
		r.block(style, own, number, pieces[first:])
	}
}

// block writes a paragraph whose own properties are own.
func (r *reader) block(style *wml.Style, own wml.ParaProps, number *model.Number, pieces []piece) {
	props := r.cfg.Styles.ResolvePara(own, nil)
	para := &model.Paragraph{Style: style, Props: props, Number: number, Mark: r.format(style, r.share(props.Mark), nil)}
	if len(r.tables) > 0 {
		r.own[para] = own
	}
	plain := r.share(wml.RunProps{})
	for i, in := range pieces {
		if in.brk == columnBreak {
			r.counts.columns++
			if i == 0 || i == len(pieces)-1 {
				continue
			}
			// Between words it is a line break, so that they stay apart.
		}
		if in.dropCap {
			in.Direct = plain
		}
		in.Format = r.format(style, in.Direct, nil)
		para.Inlines = append(para.Inlines, in.Inline)
	}
	para.Marks, r.marks = r.marks, nil
	*r.out = append(*r.out, model.Block{Para: para})
}
