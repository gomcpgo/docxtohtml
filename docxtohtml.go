// Package docxtohtml converts Word documents (.docx) to HTML that keeps their
// look and their structure, so that a document can go on being edited.
//
// The result is one complete HTML file. The named styles of the document are
// rules in its head, and an element has only the formatting that was set on it
// by itself.
//
//	out, err := docxtohtml.Convert(ctx, file, size, nil)
//
// It uses the standard library only, runs no other program, and never opens
// anything outside the file.
package docxtohtml

import (
	"context"
	"io"
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/body"
	"github.com/gomcpgo/docxtohtml/internal/diag"
	"github.com/gomcpgo/docxtohtml/internal/html"
	"github.com/gomcpgo/docxtohtml/internal/model"
	"github.com/gomcpgo/docxtohtml/internal/opc"
	"github.com/gomcpgo/docxtohtml/internal/wml"
	"github.com/gomcpgo/docxtohtml/internal/xmlstream"
)

// Limits caps the resources a document may consume. Word files are untrusted
// input, and a small file can ask for a great deal of work: a zip archive
// can expand a thousandfold, and XML can nest without end. A zero field
// selects its default, which no ordinary document comes near.
type Limits struct {
	// MaxParts caps the number of entries in the zip archive. The default
	// is 16,384.
	MaxParts int
	// MaxPartBytes caps the uncompressed size of one part. The default is
	// 256 MiB.
	MaxPartBytes int64
	// MaxTotalBytes caps the uncompressed size of all the parts that are
	// read, taken together. The default is 1 GiB.
	MaxTotalBytes int64
	// MaxCompressionRatio caps how many times larger than its stored form
	// a part may be. It is checked for parts above 8 MiB only, because
	// small parts of repetitive XML compress very well and cost little.
	// The default is 250.
	MaxCompressionRatio int
	// MaxDepth caps how deeply XML elements may nest. The default is 256.
	MaxDepth int
	// MaxTokenBytes caps the size of one piece of XML: a run of text, or a
	// tag with its attributes. The default is 32 MiB.
	MaxTokenBytes int
	// MaxWarnings caps how many warnings are returned. The default is 200.
	MaxWarnings int
	// MaxHTMLBytes caps the size of the HTML. The default is 256 MiB.
	MaxHTMLBytes int64
}

func (l Limits) withDefaults() Limits {
	def := func(v *int, d int) {
		if *v <= 0 {
			*v = d
		}
	}
	def64 := func(v *int64, d int64) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&l.MaxParts, 16384)
	def64(&l.MaxPartBytes, 256<<20)
	def64(&l.MaxTotalBytes, 1<<30)
	def(&l.MaxCompressionRatio, 250)
	def(&l.MaxDepth, 256)
	def(&l.MaxTokenBytes, 32<<20)
	def(&l.MaxWarnings, 200)
	def64(&l.MaxHTMLBytes, 256<<20)
	return l
}

// Options configures Convert. A nil *Options selects the defaults.
type Options struct {
	Limits Limits
}

// Document is a converted document.
type Document struct {
	// HTML is a complete file.
	HTML string
	// Media is the pictures that the HTML shows from media/.
	Media []Media
	// Warnings says what was dropped or approximated.
	Warnings []Warning
}

// Convert reads a Word document of size bytes from r and returns it as HTML.
// The same file always gives the same result.
//
// A file that is not a .docx gives a *FormatError, a password-protected one
// ErrEncrypted, one that cannot be read ErrDamaged, and one that asks for too
// much a *LimitError. Of a document that is damaged part of the way through,
// what comes before the damage is returned, with a warning.
func Convert(ctx context.Context, r io.ReaderAt, size int64, opts *Options) (*Document, error) {
	if opts == nil {
		opts = &Options{}
	}
	lim := opts.Limits.withDefaults()
	log := diag.NewLog(lim.MaxWarnings)
	s, err := open(ctx, r, size, lim, log)
	if err != nil {
		return nil, err
	}
	out, media, err := s.convert(ctx, lim)
	if err != nil {
		return nil, err
	}
	return &Document{HTML: out, Media: media, Warnings: log.List()}, nil
}

func (s *source) convert(ctx context.Context, lim Limits) (string, []Media, error) {
	out, media := "", []Media(nil)
	meta, err := s.properties(ctx)
	if err != nil {
		return out, media, err
	}
	rels, err := s.pkg.Relationships(ctx, s.main)
	if err != nil {
		if stop(err) {
			return out, media, err
		}
		s.log.Add(opc.WarnRelationships, "the relationships of the document could not be read in full: %v", err)
	}
	// parts has the first part of each kind, and headers the header and
	// footer parts by their IDs.
	parts, headers := map[string]string{}, map[string]string{}
	links, images := s.targets(rels)
	for _, r := range rels {
		kind := r.Type[strings.LastIndexByte(r.Type, '/')+1:]
		switch {
		case r.External || !s.pkg.Has(r.Part):
		case kind == "header" || kind == "footer":
			headers[r.ID] = r.Part
		case parts[kind] == "":
			parts[kind] = r.Part
		}
	}
	// part reads one of the parts beside the main one. A document can be
	// read without any of them, so a problem is a warning.
	part := func(kind string, f func(*xmlstream.Reader) error) error {
		if parts[kind] == "" {
			return nil
		}
		err := s.read(ctx, parts[kind], f)
		if err != nil && !stop(err) {
			s.log.Add(warnPart, "the part %s could not be read in full: %v", parts[kind], err)
			err = nil
		}
		return err
	}

	var settings wml.Settings
	if err := part("settings", func(x *xmlstream.Reader) (err error) {
		settings, err = wml.ReadSettings(x)
		return err
	}); err != nil {
		return out, media, err
	}
	if settings.Protected {
		s.log.Add("protection", "the document is protected against changes, which the HTML is not")
	}
	theme := wml.NewTheme(settings)
	if err := part("theme", theme.Read); err != nil {
		return out, media, err
	}
	var fonts map[string]wml.FontInfo
	if err := part("fontTable", func(x *xmlstream.Reader) (err error) {
		fonts, err = wml.ReadFontTable(x)
		return err
	}); err != nil {
		return out, media, err
	}
	styles := wml.NewStyles()
	if err := part("styles", func(x *xmlstream.Reader) (err error) {
		styles, err = wml.ReadStyles(x)
		return err
	}); err != nil {
		return out, media, err
	}

	numbering := wml.NoNumbering()
	if err := part("numbering", func(x *xmlstream.Reader) (err error) {
		numbering, err = wml.ReadNumbering(x)
		return err
	}); err != nil {
		return out, media, err
	}
	styles.SetNumbering(numbering)

	x, c, err := s.pkg.XML(ctx, s.main, body.Understood)
	if err != nil {
		return out, media, err
	}
	defer c.Close()
	cfg := body.Config{Styles: styles, Numbering: numbering, Links: links, Images: images, Log: s.log}
	doc, err := body.Read(x, cfg)
	if err != nil {
		return out, media, err
	}
	if err := s.headers(ctx, doc, headers, settings.EvenOdd, cfg); err != nil {
		return out, media, err
	}
	if media, err = s.media(ctx, doc, lim); err != nil {
		return out, media, err
	}
	out, err = html.Write(ctx, doc, html.Config{Meta: meta, Styles: styles, Theme: theme, Fonts: fonts, Mode: settings.Mode, MaxBytes: lim.MaxHTMLBytes, Log: s.log})
	return out, media, err
}

// targets returns where the links and the pictures of a part lead, by the
// IDs of its relationships.
func (s *source) targets(rels []opc.Relationship) (links map[string]string, images map[string]model.Image) {
	links, images = map[string]string{}, map[string]model.Image{}
	for _, r := range rels {
		switch kind := r.Type[strings.LastIndexByte(r.Type, '/')+1:]; {
		case r.External && kind == "hyperlink":
			links[r.ID] = r.Target
		case r.External && kind == "image":
			images[r.ID] = model.Image{Link: r.Target}
		case kind == "image" && s.pkg.Has(r.Part):
			images[r.ID] = model.Image{Part: r.Part}
		}
	}
	return links, images
}
