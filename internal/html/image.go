package html

import (
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/model"
)

// image returns the markup of a picture: its size, and what Word says of its
// crop and where it floats as data.
func image(pic *model.Image) string {
	var decls []decl
	if pic.Width > 0 && pic.Height > 0 {
		decls = []decl{{"width", points(pic.Width, emuPerPoint)}, {"height", points(pic.Height, emuPerPoint)}}
	}
	return `<img src="` + escape(pic.Src) + `" alt="` + escape(pic.Alt) + `"` + styleAttributes(decls) +
		attribute("data-word-crop", pic.Crop) + attribute("data-word-float", pic.Float) + ">"
}

const emuPerPoint = 12700

// figure returns the picture that is all a paragraph holds, or nil. A
// paragraph with an id stays one, as a link may lead there, and so does a
// picture in a link, as a figure has no place for it.
func (w *writer) figure(p *model.Paragraph) *model.Image {
	if w.paraIDs[p] != "" {
		return nil
	}
	var pic *model.Image
	for i := range p.Inlines {
		in := &p.Inlines[i]
		switch {
		case w.inlineIDs[in] != "":
			return nil
		case in.Kind == model.Picture && pic == nil && in.Picture.Src != "" && in.Link == (model.Link{}):
			pic = in.Picture
		case in.Kind == model.Text && strings.TrimSpace(in.Text) == "":
		default:
			return nil
		}
	}
	return pic
}

// caption reports whether a block is a paragraph in Word's style for
// captions, whose name is the same in every language.
func caption(b model.Block) bool {
	return b.Para != nil && strings.EqualFold(b.Para.Style.Name, "caption")
}
