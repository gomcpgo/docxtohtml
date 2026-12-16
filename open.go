package docxtohtml

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/gomcpgo/docxtohtml/internal/diag"
	"github.com/gomcpgo/docxtohtml/internal/html"
	"github.com/gomcpgo/docxtohtml/internal/opc"
	"github.com/gomcpgo/docxtohtml/internal/sniff"
	"github.com/gomcpgo/docxtohtml/internal/xmlstream"
)

const (
	nsWML = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"

	relOfficeDocument = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument"
	defaultMainPart   = "word/document.xml"

	warnMainPart = "main-part"
	warnMetadata = "metadata"
	warnPart     = "part"
)

// source is an open Word document.
type source struct {
	pkg  *opc.Package
	log  *diag.Log
	main string             // the name of the main document part
	rels []opc.Relationship // the relationships of the package
}

func open(ctx context.Context, r io.ReaderAt, size int64, lim Limits, log *diag.Log) (*source, error) {
	format := sniff.Detect(r, size)
	switch format {
	case sniff.Encrypted:
		return nil, ErrEncrypted
	case sniff.Zip, sniff.Unknown:
		// Unknown may still be a zip archive with other data in front.
	default:
		return nil, &FormatError{Format: format}
	}
	pkg, err := opc.Open(ctx, r, size, opc.Limits{
		MaxParts:      lim.MaxParts,
		MaxPartBytes:  lim.MaxPartBytes,
		MaxTotalBytes: lim.MaxTotalBytes,
		MaxRatio:      lim.MaxCompressionRatio,
		XML:           xmlstream.Options{MaxDepth: lim.MaxDepth, MaxTokenBytes: lim.MaxTokenBytes},
	}, log)
	if err != nil {
		if errors.Is(err, opc.ErrNotZip) {
			if format == sniff.Zip {
				// It starts like a zip archive and has no usable
				// directory: cut short, most likely.
				return nil, diag.Damaged("the zip archive cannot be read: %v", errors.Unwrap(err))
			}
			return nil, &FormatError{}
		}
		return nil, err
	}
	s := &source{pkg: pkg, log: log}
	return s, s.findMain(ctx)
}

// wordTypes is the content types of a main part that make the package a Word
// document: .docx, .docm, .dotx and .dotm.
var wordTypes = map[string]bool{
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml": true,
	"application/vnd.ms-word.document.macroenabled.main+xml":                           true,
	"application/vnd.openxmlformats-officedocument.wordprocessingml.template.main+xml": true,
	"application/vnd.ms-word.template.macroenabledtemplate.main+xml":                   true,
}

// findMain locates the main document part and checks that it is one: its
// content type and its root element both have to say so. A package that is
// some other kind of file gives a *FormatError.
func (s *source) findMain(ctx context.Context) error {
	// The package relationships name the main part (ECMA-376 Part 1,
	// 11.3.10); its name is not fixed.
	var err error
	s.rels, err = s.pkg.Relationships(ctx, "")
	if err != nil {
		if stop(err) {
			return err
		}
		s.log.Add(opc.WarnRelationships, "the package relationships could not be read: %v", err)
	}
	typed := false
	var other string // the content type of a main part that is not a Word document
	for _, r := range s.rels {
		if r.Type != relOfficeDocument || r.External || !s.pkg.Has(r.Part) {
			continue
		}
		ct := strings.ToLower(s.pkg.ContentType(r.Part))
		if wordTypes[ct] {
			s.main, typed = r.Part, true
			break
		}
		if foreign(ct) != "" {
			other = ct
			continue
		}
		// No usable content type. The root element decides below.
		if s.main == "" {
			s.main = r.Part
		}
	}
	if s.main == "" && other == "" {
		// The relationships are missing or do not lead anywhere. Look
		// for a part with the content type of a main part, then for the
		// usual name.
		for _, name := range s.pkg.Names() {
			if wordTypes[strings.ToLower(s.pkg.ContentType(name))] {
				s.main, typed = name, true
				break
			}
		}
		if s.main == "" && s.pkg.Has(defaultMainPart) && foreign(strings.ToLower(s.pkg.ContentType(defaultMainPart))) == "" {
			s.main = defaultMainPart
		}
		if s.main != "" {
			s.log.Add(warnMainPart, "the package does not name its main part; using %s", s.main)
		}
	}
	if s.main == "" {
		return &FormatError{Format: s.packageKind(other)}
	}

	// The root element must be w:document, in either conformance class.
	x, c, err := s.pkg.XML(ctx, s.main, nil)
	if err != nil {
		if errors.Is(err, opc.ErrEncryptedPart) {
			return ErrEncrypted
		}
		return err
	}
	defer c.Close()
	for {
		tok, err := x.Token()
		if err == io.EOF {
			return diag.Damaged("the main part %s is empty", s.main)
		}
		if err != nil {
			return err
		}
		el, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if el.Name.Local != "document" || el.Name.Space != nsWML {
			if !typed {
				return &FormatError{Format: s.packageKind(other)}
			}
			return diag.Damaged("the main part %s is not a Word document: its root element is %s", s.main, el.Name.Local)
		}
		return nil
	}
}

// stop reports whether an error met while reading an optional part must end
// the work: a limit, or the caller giving up. Anything else becomes a
// warning.
func stop(err error) bool {
	var lim *LimitError
	return errors.As(err, &lim) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// foreign names the kind of file a main part's content type belongs to, when
// it is not a Word document. ct must be in lower case.
func foreign(ct string) string {
	switch {
	case strings.Contains(ct, "spreadsheetml"), strings.Contains(ct, "ms-excel"):
		return FormatXLSX
	case strings.Contains(ct, "presentationml"), strings.Contains(ct, "ms-powerpoint"):
		return FormatPPTX
	}
	return ""
}

// packageKind works out what a zip archive is, once it is clear that it is
// not a Word document. mainType is the content type of its main part, if it
// has one.
func (s *source) packageKind(mainType string) string {
	if kind := foreign(mainType); kind != "" {
		return kind
	}
	for _, kind := range []string{FormatXLSX, FormatPPTX} {
		if s.pkg.DeclaresType(func(ct string) bool { return foreign(strings.ToLower(ct)) == kind }) {
			return kind
		}
	}
	// OpenDocument and EPUB files start with an entry that names their type.
	if s.pkg.Has("mimetype") {
		if data, err := s.pkg.ReadAll("mimetype", 256); err == nil {
			switch mt := strings.TrimSpace(string(data)); {
			case strings.HasPrefix(mt, "application/vnd.oasis.opendocument"):
				return FormatOpenDoc
			case mt == "application/epub+zip":
				return FormatEPUB
			}
		}
	}
	return FormatZip
}

// maxPropertyBytes caps the length of one property value kept.
const maxPropertyBytes = 64 << 10

// properties reads the document properties from the core properties part.
// The part is not required, and a problem with it is a warning.
func (s *source) properties(ctx context.Context) (html.Meta, error) {
	var m html.Meta
	part := ""
	for _, r := range s.rels {
		if !r.External && strings.HasSuffix(r.Type, "/metadata/core-properties") && s.pkg.Has(r.Part) {
			part = r.Part
			break
		}
	}
	if part == "" {
		if part = "docprops/core.xml"; !s.pkg.Has(part) {
			return m, nil
		}
	}
	err := s.read(ctx, part, func(x *xmlstream.Reader) error {
		name := ""
		var value strings.Builder
		for {
			tok, err := x.Token()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			switch t := tok.(type) {
			case xml.StartElement:
				if x.Depth() == 2 {
					name = t.Name.Local
					value.Reset()
				}
			case xml.CharData:
				if name != "" && value.Len() < maxPropertyBytes {
					value.Write(t[:min(len(t), maxPropertyBytes-value.Len())])
				}
			case xml.EndElement:
				if x.Depth() != 1 {
					continue
				}
				v := strings.TrimSpace(strings.ToValidUTF8(value.String(), "\uFFFD"))
				switch name {
				case "title":
					m.Title = v
				case "creator":
					m.Author = v
				case "subject":
					m.Subject = v
				case "keywords":
					m.Keywords = v
				case "description":
					m.Description = v
				case "lastModifiedBy":
					m.ModifiedBy = v
				case "created":
					m.Created = parseTime(v)
				case "modified":
					m.Modified = parseTime(v)
				}
				name = ""
			}
		}
	})
	if err != nil {
		if stop(err) {
			return m, err
		}
		s.log.Add(warnMetadata, "the document properties could not be read in full: %v", err)
	}
	return m, nil
}

// read opens a part and hands its XML to f.
func (s *source) read(ctx context.Context, part string, f func(*xmlstream.Reader) error) error {
	x, c, err := s.pkg.XML(ctx, part, nil)
	if err != nil {
		return err
	}
	defer c.Close()
	return f(x)
}

// parseTime parses a property date, giving the zero time for anything it
// does not recognise. A time without a zone is taken as UTC.
func parseTime(s string) time.Time {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04Z07:00", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
