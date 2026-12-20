package docxtohtml

import (
	"bytes"
	"context"
	"crypto/sha256"
	"strconv"

	"github.com/gomcpgo/docxtohtml/internal/model"
)

// Media is a picture that the HTML shows from media/.
type Media struct {
	// Name is its name in media/, such as "image1.png".
	Name string
	// Type is its MIME type, taken from its bytes.
	Type string
	Data []byte
}

// Kinds of warnings about pictures.
const (
	WarnPictureFormat = "picture-format"
	WarnLinkedPicture = "linked-picture"
)

// media reads the pictures that the document shows and gives each a name. A
// part is read once, and parts with the same bytes are one picture.
func (s *source) media(ctx context.Context, doc *model.Document, lim Limits) ([]Media, error) {
	var out []Media
	srcs := map[string]string{}   // by the part
	byData := map[string]string{} // by the hash of the bytes
	vector, unread := 0, 0
	var err error
	each(doc, func(pic *model.Image) bool {
		if err = ctx.Err(); err != nil {
			return false
		}
		if pic.Link != "" {
			link := pic.Link
			if len(link) > 200 {
				link = link[:200] + "..."
			}
			s.log.Add(WarnLinkedPicture, "a picture outside the document was left out: %s", link)
			return true
		}
		src, ok := srcs[pic.Part]
		if !ok {
			var data []byte
			data, err = s.pkg.ReadAll(pic.Part, lim.MaxPartBytes)
			if err != nil && stop(err) {
				return false
			}
			typ, ext := imageType(data)
			sum := sha256.Sum256(data)
			switch {
			case err != nil || typ == "":
				err = nil
				unread++
			case byData[string(sum[:])] != "":
				src = byData[string(sum[:])]
			default:
				name := "image" + strconv.Itoa(len(out)+1) + "." + ext
				out = append(out, Media{Name: name, Type: typ, Data: data})
				src = "media/" + name
				byData[string(sum[:])] = src
				if ext == "emf" || ext == "wmf" {
					vector++
				}
			}
			srcs[pic.Part] = src
		}
		pic.Src = src
		return true
	})
	s.log.Count(WarnPictureFormat, "pictures in EMF or WMF are kept as they are, but browsers do not show them", vector)
	s.log.Count(WarnPictureFormat, "pictures that are not in a format of pictures were left out", unread)
	return out, err
}

// each calls f for every picture of the document, those of headers and
// footers first, until it returns false.
func each(doc *model.Document, f func(*model.Image) bool) {
	var blocks [][]model.Block
	seen := map[*model.Header]bool{}
	for _, s := range doc.Sections {
		for _, h := range append(s.Header[:], s.Footer[:]...) {
			if h != nil && !seen[h] {
				seen[h] = true
				blocks = append(blocks, h.Blocks)
			}
		}
	}
	for _, b := range append(blocks, doc.Blocks) {
		for p := range model.Paragraphs(b) {
			if p == nil {
				continue
			}
			for _, in := range p.Inlines {
				if in.Picture != nil && !f(in.Picture) {
					return
				}
			}
		}
	}
}

// imageType returns the MIME type of a picture and the extension of its
// file, or "" for what is not a picture.
func imageType(data []byte) (typ, ext string) {
	has := func(at int, sig string) bool {
		return len(data) >= at+len(sig) && string(data[at:at+len(sig)]) == sig
	}
	switch {
	case has(0, "\x89PNG\r\n\x1a\n"):
		return "image/png", "png"
	case has(0, "\xff\xd8\xff"):
		return "image/jpeg", "jpg"
	case has(0, "GIF87a"), has(0, "GIF89a"):
		return "image/gif", "gif"
	case has(0, "RIFF") && has(8, "WEBP"):
		return "image/webp", "webp"
	case has(0, "BM"):
		return "image/bmp", "bmp"
	case has(0, "II*\x00"), has(0, "MM\x00*"):
		return "image/tiff", "tif"
	case has(0, "\x01\x00\x00\x00") && has(40, " EMF"):
		return "image/emf", "emf"
	case has(0, "\xd7\xcd\xc6\x9a"), has(0, "\x01\x00\x09\x00"), has(0, "\x02\x00\x09\x00"):
		return "image/wmf", "wmf"
	case bytes.Contains(data[:min(len(data), 1024)], []byte("<svg")):
		return "image/svg+xml", "svg"
	}
	return "", ""
}
