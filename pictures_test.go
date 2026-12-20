package docxtohtml_test

import (
	"image/color"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gomcpgo/docxtohtml"
	"github.com/gomcpgo/docxtohtml/internal/docxtest"
)

// drawing returns a run with a picture of the given size in points, in the
// text or floating, with crop as the attributes of a:srcRect.
func drawing(id string, width, height int, alt, crop string, floating bool) string {
	size := `<wp:extent cx="` + strconv.Itoa(width*12700) + `" cy="` + strconv.Itoa(height*12700) + `"/>`
	open, end := `<wp:inline>`+size, `</wp:inline>`
	if floating {
		open = `<wp:anchor behindDoc="0" simplePos="0" relativeHeight="1" locked="0" layoutInCell="1" allowOverlap="1"><wp:simplePos x="0" y="0"/>` +
			`<wp:positionH relativeFrom="column"><wp:posOffset>127000</wp:posOffset></wp:positionH><wp:positionV relativeFrom="paragraph"><wp:align>top</wp:align></wp:positionV>` +
			size + `<wp:wrapSquare wrapText="bothSides"/>`
		end = `</wp:anchor>`
	}
	if crop != "" {
		crop = `<a:srcRect ` + crop + `/>`
	}
	return `<w:r><w:drawing>` + open + `<wp:docPr id="1" name="Picture 1" descr="` + docxtest.Esc(alt) + `"/>` +
		`<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="0" name="p.png"/><pic:cNvPicPr/></pic:nvPicPr>` +
		`<pic:blipFill><a:blip r:embed="` + id + `"/>` + crop + `<a:stretch><a:fillRect/></a:stretch></pic:blipFill>` +
		`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="1" cy="1"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic>` +
		end + `</w:drawing></w:r>`
}

// emf is the start of a picture in EMF, as far as its kind is told by.
var emf = append(append([]byte{1, 0, 0, 0}, make([]byte, 36)...), " EMF"...)

const captionStyle = `<w:style w:type="paragraph" w:styleId="Caption"><w:name w:val="caption"/><w:basedOn w:val="Normal"/><w:rPr><w:i/></w:rPr></w:style>`

// TestPictures has one rule of pictures in each case, with the body it gives.
func TestPictures(t *testing.T) {
	red := docxtest.PNG(color.RGBA{200, 0, 0, 255})
	img := `<img src="media/image1.png" alt="A red square" style="width: 75pt; height: 50pt">`
	for _, tt := range []struct {
		name string
		in   func(d *docxtest.Doc) string
		want string
	}{
		{"a picture between words", func(d *docxtest.Doc) string {
			return Para(R("Before "), drawing(d.Image("a.png", red), 75, 50, "A red square", "", false), R(" after"))
		}, "<p>Before " + img + " after</p>\n"},
		{"a picture alone is a figure", func(d *docxtest.Doc) string {
			return Para(drawing(d.Image("a.png", red), 75, 50, "A red square", "", false)) + P("b")
		}, "<figure>" + img + "</figure>\n<p>b</p>\n"},
		{"with its caption", func(d *docxtest.Doc) string {
			return Para(drawing(d.Image("a.png", red), 75, 50, "A red square", "", false)) + pStyle("Caption", R("Figure 1")) + P("b")
		}, "<figure>" + img + "<figcaption class=\"caption\">Figure 1</figcaption></figure>\n<p>b</p>\n"},
		{"the same picture once", func(d *docxtest.Doc) string {
			one, two := d.Image("a.png", red), d.Image("b.png", red)
			return Para(drawing(one, 75, 50, "A red square", "", false), drawing(one, 75, 50, "A red square", "", false), drawing(two, 75, 50, "A red square", "", false))
		}, "<p>" + img + img + img + "</p>\n"},
		{"a floating picture stands where it is anchored", func(d *docxtest.Doc) string {
			return Para(R("a"), drawing(d.Image("a.png", red), 75, 50, "A red square", "", true))
		}, "<p>a" + strings.TrimSuffix(img, ">") + " data-word-float=\"anchor=1 h-from=column h=10pt v-from=paragraph v=top wrap=square\"></p>\n"},
		{"cropping is data", func(d *docxtest.Doc) string {
			return Para(R("a"), drawing(d.Image("a.png", red), 75, 50, "A red square", `l="10000" b="25500"`, false))
		}, "<p>a" + strings.TrimSuffix(img, ">") + " data-word-crop=\"10% 0% 0% 25.5%\"></p>\n"},
		{"a picture of VML", func(d *docxtest.Doc) string {
			return Para(R("a"), `<w:r><w:pict><v:shape style="width:75pt;height:50pt" alt="A red square"><v:imagedata r:id="`+d.Image("a.png", red)+`" o:title=""/></v:shape></w:pict></w:r>`)
		}, "<p>a" + img + "</p>\n"},
		{"a picture that a link leads to stays in its paragraph", func(d *docxtest.Doc) string {
			return Para(mark("Plan"), drawing(d.Image("a.png", red), 75, 50, "A red square", "", false)) + Para(anchor("Plan", R("b")))
		}, "<p id=\"Plan\">" + img + "</p>\n<p><a href=\"#Plan\">b</a></p>\n"},
		{"a picture alone in a link stays in its paragraph", func(d *docxtest.Doc) string {
			return Para(link(d.Link("https://example.com/"), drawing(d.Image("a.png", red), 75, 50, "A red square", "", false)))
		}, "<p><a href=\"https://example.com/\">" + img + "</a></p>\n"},
		{"a picture shares a link with its text, and is not in the link before it", func(d *docxtest.Doc) string {
			id, pic := d.Link("https://example.com/"), d.Image("a.png", red)
			return Para(link(id, R("a "), drawing(pic, 75, 50, "A red square", "", false)), R(" b")) +
				Para(link(id, R("a")), drawing(pic, 75, 50, "A red square", "", false), R("b"))
		}, "<p><a href=\"https://example.com/\">a " + img + "</a> b</p>\n<p><a href=\"https://example.com/\">a</a>" + img + "b</p>\n"},
		{"a picture in a cell is not a figure", func(d *docxtest.Doc) string {
			return table("", []int{2000}, Tr(TcPr("", Para(drawing(d.Image("a.png", red), 75, 50, "A red square", "", false)))))
		}, "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>" + img + "</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a picture the document does not hold", func(d *docxtest.Doc) string {
			return Para(R("a"), drawing("rId99", 75, 50, "", "", false))
		}, "<p>a</p>\n"},
		{"a picture outside the document", func(d *docxtest.Doc) string {
			return Para(R("a"), drawing(d.LinkedImage("https://example.com/a.png"), 75, 50, "", "", false))
		}, "<p>a</p>\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := docxtest.New().Styles(docxtest.NormalStyle + captionStyle)
			d.Body(tt.in(d))
			doc := convert(t, d.Bytes())
			if got := body(doc.HTML); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

// TestMedia checks the pictures that are returned, and the warnings.
func TestMedia(t *testing.T) {
	red, blue := docxtest.PNG(color.RGBA{200, 0, 0, 255}), docxtest.PNG(color.RGBA{0, 0, 200, 255})
	d := docxtest.New()
	d.Body(Para(drawing(d.Image("a.png", red), 10, 10, "", "", false), drawing(d.Image("b.jpeg", blue), 10, 10, "", "", true),
		drawing(d.Image("c.png", red), 10, 10, "", "", false), drawing(d.Image("d.emf", emf), 10, 10, "", "", false),
		drawing(d.Image("e.png", []byte("not a picture")), 10, 10, "", "", false), drawing(d.LinkedImage("https://example.com/f.png"), 10, 10, "", "", false)))
	doc := convert(t, d.Bytes())
	var got []string
	for _, m := range doc.Media {
		got = append(got, m.Name+" "+m.Type)
	}
	// The type is that of the bytes, not of the name.
	if want := []string{"image1.png image/png", "image2.png image/png", "image3.emf image/emf"}; !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if !slices.Equal(doc.Media[0].Data, red) {
		t.Error("not the bytes of the picture")
	}
	for _, w := range []docxtohtml.Warning{
		{Kind: "picture-format", Message: "pictures in EMF or WMF are kept as they are, but browsers do not show them", Count: 1},
		{Kind: "picture-format", Message: "pictures that are not in a format of pictures were left out", Count: 1},
		{Kind: "linked-picture", Message: "a picture outside the document was left out: https://example.com/f.png", Count: 1},
		{Kind: "floating-picture", Message: "floating pictures were written in the text where they are anchored", Count: 1},
	} {
		if !slices.Contains(doc.Warnings, w) {
			t.Errorf("no %v in %v", w, doc.Warnings)
		}
	}
	if slices.ContainsFunc(doc.Warnings, func(w docxtohtml.Warning) bool {
		return strings.Contains(w.Message, "pictures") && w.Kind == "not-converted"
	}) {
		t.Errorf("%v", doc.Warnings)
	}
}

// TestHeaderPicture checks that a header finds its pictures through its own
// relationships, and that a picture in the body and the header is one file.
func TestHeaderPicture(t *testing.T) {
	red := docxtest.PNG(color.RGBA{200, 0, 0, 255})
	d := docxtest.New()
	id := d.Image("a.png", red)
	head := d.Header(Para(drawing("rIdH", 20, 10, "Logo", "", false)))
	d.Part("word/_rels/header1.xml.rels", "", []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`+
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+
		`<Relationship Id="rIdH" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/a.png"/></Relationships>`))
	d.Body(Para(R("a"), drawing(id, 20, 10, "Logo", "", false))).SectPr(`<w:sectPr><w:headerReference w:type="default" r:id="` + head + `"/></w:sectPr>`)
	doc := convert(t, d.Bytes())
	img := `<img src="media/image1.png" alt="Logo" style="width: 20pt; height: 10pt">`
	if want := "<header hidden>\n  <p>" + img + "</p>\n</header>\n<p>a" + img + "</p>\n"; body(doc.HTML) != want {
		t.Errorf("got  %q\nwant %q", body(doc.HTML), want)
	}
	if len(doc.Media) != 1 {
		t.Errorf("%d pictures", len(doc.Media))
	}
}
