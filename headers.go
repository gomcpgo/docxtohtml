package docxtohtml

import (
	"context"
	"reflect"
	"slices"

	"github.com/gomcpgo/docxtohtml/internal/body"
	"github.com/gomcpgo/docxtohtml/internal/model"
	"github.com/gomcpgo/docxtohtml/internal/wml"
)

// headers reads the headers and footers that the sections show, each part
// once. Parts with the same content, as some programs write for each kind of
// page, are one. A section that does not name one for a kind of page shows
// that of the section before it. With its first page or even pages set
// apart, one that no section names is none, which is set only where most
// pages have one. parts maps the relationship IDs of the main part to the
// parts.
func (s *source) headers(ctx context.Context, doc *model.Document, parts map[string]string, evenOdd bool, cfg body.Config) error {
	read := map[string]*model.Header{} // by the part
	var distinct []*model.Header
	none := &model.Header{}
	header := func(id string) (*model.Header, error) {
		part := parts[id]
		if part == "" {
			return nil, nil
		}
		if h := read[part]; h != nil {
			return h, nil
		}
		h := &model.Header{}
		err := s.readHeader(ctx, part, h, cfg)
		if err != nil && !stop(err) {
			s.log.Add(warnPart, "the part %s could not be read in full: %v", part, err)
			err = nil
		}
		if i := slices.IndexFunc(distinct, func(o *model.Header) bool { return reflect.DeepEqual(o.Blocks, h.Blocks) }); i >= 0 {
			h = distinct[i]
		} else {
			distinct = append(distinct, h)
		}
		read[part] = h
		return h, err
	}
	var last [2]model.Headers
	for i := range doc.Sections {
		sec := &doc.Sections[i]
		for k, refs := range [2][3]string{sec.Headers, sec.Footers} {
			for kind, id := range refs {
				if id == "" {
					continue
				}
				h, err := header(id)
				if err != nil {
					return err
				}
				last[k][kind] = h
			}
			shown := last[k]
			for kind, apart := range [3]bool{true, sec.TitlePage, evenOdd} {
				switch {
				case !apart:
					shown[kind] = nil
				case shown[kind] == nil || len(shown[kind].Blocks) == 0:
					shown[kind] = none
				}
			}
			if shown[0] == none {
				shown[0] = nil
			}
			for kind := 1; kind < 3; kind++ {
				if shown[kind] == shown[0] || shown[kind] == none && shown[0] == nil {
					shown[kind] = nil
				}
			}
			if k == 0 {
				sec.Header = shown
			} else {
				sec.Footer = shown
			}
		}
	}
	return nil
}

// readHeader reads a header or footer part, with the links of its own
// relationships.
func (s *source) readHeader(ctx context.Context, part string, h *model.Header, cfg body.Config) error {
	rels, err := s.pkg.Relationships(ctx, part)
	if err != nil {
		return err
	}
	cfg.Links, cfg.Images = s.targets(rels)
	x, c, err := s.pkg.XML(ctx, part, body.Understood)
	if err != nil {
		return err
	}
	defer c.Close()
	d, err := body.Read(x, cfg)
	// Word wants a paragraph in every header, so one that has nothing but
	// empty paragraphs is none.
	if d != nil && slices.ContainsFunc(d.Blocks, func(b model.Block) bool { return b.Para == nil || !blank(b.Para) }) {
		h.Blocks = d.Blocks
	}
	return err
}

// blank reports whether a paragraph shows nothing.
func blank(p *model.Paragraph) bool {
	if len(p.Inlines) > 0 || p.Props.Shading != (wml.Shading{}) {
		return false
	}
	for _, side := range p.Props.Borders {
		if side.Shown() {
			return false
		}
	}
	return true
}
