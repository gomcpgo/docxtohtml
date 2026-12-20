package docxtohtml_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/color"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gomcpgo/docxtohtml"
	"github.com/gomcpgo/docxtohtml/internal/docxtest"
)

// convert converts a document and checks that the result is in order.
func convert(t *testing.T, data []byte) *docxtohtml.Document {
	t.Helper()
	doc, err := docxtohtml.Convert(context.Background(), bytes.NewReader(data), int64(len(data)), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := verify(doc.HTML); err != nil {
		t.Fatalf("%v\n%s", err, doc.HTML)
	}
	return doc
}

func body(html string) string {
	_, s, _ := strings.Cut(html, "<body>\n")
	return strings.TrimSuffix(s, "</body>\n</html>\n")
}

func TestFixtures(t *testing.T) {
	for _, f := range docxtest.Fixtures() {
		t.Run(f.Name, func(t *testing.T) {
			data := f.Doc().Bytes()
			if a, b := convert(t, data), convert(t, data); !reflect.DeepEqual(a, b) {
				t.Error("two conversions differ")
			}
		})
	}
}

// TestBody has one rule in each case, with the body it gives.
func TestBody(t *testing.T) {
	ins := func(s string) string { return `<w:ins w:id="1" w:author="A">` + s + `</w:ins>` }
	del := func(s string) string {
		return `<w:del w:id="1" w:author="A"><w:r><w:delText>` + s + `</w:delText></w:r></w:del>`
	}
	for _, tt := range []struct {
		name, in, want string
	}{
		{"runs alike are joined", Para(RPr(`<w:b/>`, "wo"), RPr(`<w:b/>`, "rd")), "<p><strong>word</strong></p>\n"},
		{"changes are accepted", Para(R("a"), del("b"), ins(R("c"))), "<p>ac</p>\n"},
		{"a deleted mark joins paragraphs", PPr(`<w:rPr><w:del w:id="1" w:author="A"/></w:rPr>`, R("a")) + P("b"), "<p>ab</p>\n"},
		{"hidden text is left out", Para(R("a"), RPr(`<w:vanish/>`, "b"), R("c")), "<p>ac</p>\n"},
		{"a field shows its result", Para(docxtest.Field("DATE", R("7 May"))), "<p>7 May</p>\n"},
		{"a page number", Para(R("Page "), docxtest.Field("PAGE", R("7")), R(" of "), `<w:fldSimple w:instr=" NUMPAGES ">`+R("9")+`</w:fldSimple>`),
			"<p>Page <span data-field=\"page\">7</span> of <span data-field=\"pages\">9</span></p>\n"},
		{"a page break ends a paragraph", Para(R("a"), page, R("b")), "<p>a</p>\n<div class=\"page-break\"></div>\n<p>b</p>\n"},

		{"a symbol is its character", Para(`<w:r><w:sym w:font="Wingdings" w:char="F0FC"/></w:r>`), "<p>\u2713</p>\n"},
		{"a name is used once", Para(mark("a b"), R("x")) + Para(mark("a-b"), R("y")), "<p id=\"a-b\">x</p>\n<p id=\"a-b-2\">y</p>\n"},
		{"a bookmark of Word is dropped", Para(mark("_GoBack"), R("x")), "<p>x</p>\n"},
		// Without styles, text has 10 points.
		{"smaller text is a smaller paragraph", Para(RPr(`<w:sz w:val="16"/>`, "a")), "<p style=\"font-size: 8pt\">a</p>\n"},
		{"the largest text counts", Para(RPr(`<w:sz w:val="16"/>`, "a"), RPr(`<w:sz w:val="12"/>`, "b")), "<p style=\"font-size: 8pt\">a<span style=\"font-size: 6pt\">b</span></p>\n"},
		{"larger text is in the paragraph", Para(RPr(`<w:sz w:val="28"/>`, "a")), "<p><span style=\"font-size: 14pt\">a</span></p>\n"},
		{"an empty paragraph has the size of its mark", PPr(`<w:rPr><w:sz w:val="48"/></w:rPr>`), "<p style=\"font-size: 24pt\"><br></p>\n"},
		{"the mark after text does not count", PPr(`<w:rPr><w:sz w:val="8"/></w:rPr>`, R("a")), "<p>a</p>\n"},
		{"at least counts from the size of the paragraph", PPr(`<w:spacing w:line="400" w:lineRule="atLeast"/>`, RPr(`<w:sz w:val="16"/>`, "a")), "<p style=\"font-size: 8pt; line-height: 2.5\" data-word-line-height=\"at-least 20pt\">a</p>\n"},
		{"a break after a link is not in it", Para(anchor("x", R("a"), `<w:r><w:br/></w:r>`), R("b")) + Para(mark("x"), R("c")), "<p><a href=\"#x\">a</a><br>b</p>\n<p id=\"x\">c</p>\n"},
		{"a line across the page", P("a") + PPr(`<w:pBdr><w:bottom w:val="single" w:sz="6" w:space="1" w:color="A6A6A6"/></w:pBdr>`) + P("b"), "<p>a</p>\n<hr>\n<p>b</p>\n"},
		{"characters HTML may not have", P("a\u0085b"), "<p>ab</p>\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := body(convert(t, docxtest.New().Body(tt.in).Bytes()).HTML); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

// TestFontSubstitute has a font whose stand-in the document names.
func TestFontSubstitute(t *testing.T) {
	d := docxtest.New().Body(Para(RPr(`<w:rFonts w:ascii="Acme Sans" w:hAnsi="Acme Sans"/>`, "x")))
	d.Part("word/fontTable.xml", "application/vnd.openxmlformats-officedocument.wordprocessingml.fontTable+xml",
		[]byte(`<w:fonts xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:font w:name="Acme Sans"><w:altName w:val="Georgia"/><w:family w:val="swiss"/></w:font></w:fonts>`))
	d.Rel("fontTable", "fontTable.xml", false)
	if got := body(convert(t, d.Bytes()).HTML); !strings.Contains(got, `font-family: 'Acme Sans', Georgia, Gelasio, serif`) {
		t.Error(got)
	}
}

func TestErrors(t *testing.T) {
	damaged := docxtest.New().Body(P("x")).Bytes()
	damaged = damaged[:len(damaged)/2]
	for _, tt := range []struct {
		name string
		data []byte
		want error
	}{
		{"empty", nil, docxtohtml.ErrNotDOCX},
		{"text", []byte("Hello"), docxtohtml.ErrNotDOCX},
		{"rtf", []byte(`{\rtf1}`), docxtohtml.ErrLegacyFormat},
		{"doc", docxtest.CompoundFile("WordDocument"), docxtohtml.ErrLegacyFormat},
		{"encrypted", docxtest.CompoundFile("EncryptedPackage"), docxtohtml.ErrEncrypted},
		{"cut short", damaged, docxtohtml.ErrDamaged},
	} {
		doc, err := docxtohtml.Convert(context.Background(), bytes.NewReader(tt.data), int64(len(tt.data)), nil)
		if doc != nil || !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, err, tt.want)
		}
	}
}

func TestLimits(t *testing.T) {
	data := docxtest.New().Body(strings.Repeat(P("Some text"), 1000)).Bytes()
	for name, lim := range map[string]docxtohtml.Limits{
		"html":  {MaxHTMLBytes: 1000},
		"part":  {MaxPartBytes: 1000},
		"depth": {MaxDepth: 2},
	} {
		_, err := docxtohtml.Convert(context.Background(), bytes.NewReader(data), int64(len(data)), &docxtohtml.Options{Limits: lim})
		var want *docxtohtml.LimitError
		if !errors.As(err, &want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := docxtohtml.Convert(ctx, bytes.NewReader(data), int64(len(data)), nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

var legal = docxtest.AbstractNum(0, docxtest.Lvl(0, 1, "decimal", "%1.", ""), docxtest.Lvl(1, 1, "decimal", "%1.%2", ""), docxtest.Lvl(2, 1, "lowerLetter", "(%3)", "")) +
	docxtest.AbstractNum(1, docxtest.Lvl(0, 1, "decimal", "%1.", ""), docxtest.Lvl(1, 1, "bullet", "-", "")) + docxtest.Num(1, 0, "") + docxtest.Num(2, 1, "")

// TestLinear converts documents that would take minutes if the time grew with
// the square of their size.
func TestLinear(t *testing.T) {
	if testing.Short() {
		t.Skip("measures time")
	}
	const n = 50000
	for name, in := range map[string]string{
		"runs":            Para(strings.Repeat(R("a")+RPr(`<w:b/>`, "b"), n)),
		"spaces":          P(strings.Repeat(" ", 10*n)),
		"runs of spaces":  PPr(`<w:bidi/>`, strings.Repeat(R(" "), n)),
		"breaks":          Para(RPr(`<w:b/>`, "x"), strings.Repeat(`<w:r><w:br/></w:r>`, n)),
		"page breaks":     Para(strings.Repeat(page, n)),
		"deleted marks":   strings.Repeat(PPr(`<w:rPr><w:del w:id="1" w:author="A"/></w:rPr>`, R("a")), n),
		"boxes":           strings.Repeat(PPr(boxOf("1"), R("a")), n/5),
		"same bookmark":   strings.Repeat(Para(mark("a"), R("x")), n),
		"alike bookmarks": strings.Repeat(Para(mark("a b"), mark("a-b"), mark("a+b"), R("x")), n/5),
		"items":           strings.Repeat(docxtest.PNum(1, 0, "a")+docxtest.PNum(1, 2, "b"), n/5),
		"lists":           strings.Repeat(docxtest.PNum(1, 0, "a")+docxtest.PNum(2, 1, "b")+P("c"), n/5),
		"open fields":     Para(strings.Repeat(`<w:r><w:fldChar w:fldCharType="begin"/></w:r>`, n), R("x")),
		"rows":            table("", []int{2000, 2000}, strings.Repeat(Tr(Tc("a"), Tc("b")), n/5)),
		"merged down":     table("", []int{2000, 2000}, Tr(TcPr(`<w:vMerge w:val="restart"/>`, P("a")), Tc("b"))+strings.Repeat(Tr(TcPr(`<w:vMerge/>`, P("")), Tc("b")), n/5)),
		"tables":          strings.Repeat(table("", []int{2000}, Tr(TcPr("", docxtest.PNum(1, 0, "a"))))+docxtest.PNum(1, 0, "b"), n/5),
	} {
		t.Run(name, func(t *testing.T) {
			data := docxtest.New().Styles(defaults).Numbering(legal).Body(in).Bytes()
			start := time.Now()
			convert(t, data)
			if d := time.Since(start); d > 20*time.Second {
				t.Errorf("took %v", d)
			}
		})
	}
	// Many lists that each look different.
	var numbering, items strings.Builder
	for i := range 2000 {
		numbering.WriteString(docxtest.AbstractNum(i, docxtest.Lvl(0, 1, "decimal", fmt.Sprintf("%%1 of %d", i), "")))
		items.WriteString(docxtest.PNum(i+1, 0, "x"))
	}
	for i := range 2000 {
		numbering.WriteString(docxtest.Num(i+1, i, ""))
	}
	begin := time.Now()
	convert(t, docxtest.New().Numbering(numbering.String()).Body(items.String()).Bytes())
	if d := time.Since(begin); d > 20*time.Second {
		t.Errorf("lists that look different took %v", d)
	}
	// Bookmarks with different names that all give the same id.
	var sb strings.Builder
	for i := range n {
		sb.WriteString(Para(mark(strings.Repeat("+", 1+i%200)+strings.Repeat("*", i/200)), R("x")))
	}
	start := time.Now()
	convert(t, docxtest.New().Body(sb.String()).Bytes())
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("alike ids took %v", d)
	}
}

var tight = docxtohtml.Options{Limits: docxtohtml.Limits{MaxParts: 64, MaxPartBytes: 1 << 20, MaxTotalBytes: 4 << 20, MaxDepth: 64, MaxTokenBytes: 1 << 16, MaxWarnings: 16, MaxHTMLBytes: 4 << 20}}

func try(t *testing.T, data []byte) {
	doc, err := docxtohtml.Convert(context.Background(), bytes.NewReader(data), int64(len(data)), &tight)
	if err != nil {
		var lim *docxtohtml.LimitError
		if doc != nil || !errors.Is(err, docxtohtml.ErrNotDOCX) && !errors.Is(err, docxtohtml.ErrEncrypted) && !errors.Is(err, docxtohtml.ErrDamaged) && !errors.As(err, &lim) {
			t.Fatalf("%v, %v", doc, err)
		}
		return
	}
	if err := verify(doc.HTML); err != nil {
		t.Fatalf("%v\n%s", err, doc.HTML)
	}
}

func FuzzConvert(f *testing.F) {
	for _, fx := range docxtest.Fixtures()[:4] {
		f.Add(fx.Doc().Bytes())
	}
	f.Add(pagesDoc().Bytes())
	f.Fuzz(try)
}

// FuzzParts changes the XML of the main part, the styles and the lists, which a
// change to the zip file would seldom reach.
func FuzzParts(f *testing.F) {
	f.Add(P("x"), defaults, legal)
	f.Add(ends(sectPr(16838, 11906, a4+`<w:titlePg/><w:cols w:num="2"/>`), "a")+ends(sectPr(11906, 16838, continuous), "b")+P("c"), defaults, legal)
	// The documents have one picture.
	picture := docxtest.PNG(color.RGBA{200, 0, 0, 255})
	id := fuzzDoc(defaults, legal, picture)
	f.Add(Para(drawing(id, 75, 50, "a", `l="10000"`, false), drawing(id, 7, 5, "", "", true))+pStyle("Caption", R("b")), defaults, legal)
	f.Add(Para(R("a"), `<w:r><w:pict><v:shape style="position:absolute;margin-left:3pt;width:75pt;height:50px"><v:imagedata r:id="`+id+`"/></v:shape></w:pict></w:r>`), defaults, legal)
	for _, tt := range golden {
		d := tt.doc()
		main, styles, numbering := "", "", ""
		for _, e := range d.Entries() {
			switch e.Name {
			case "word/document.xml":
				_, main, _ = strings.Cut(string(e.Data), "<w:body>")
				main, _, _ = strings.Cut(main, "</w:body>")
			case "word/styles.xml":
				_, styles, _ = strings.Cut(string(e.Data), "<w:docDefaults>")
				styles, _, _ = strings.Cut("<w:docDefaults>"+styles, "</w:styles>")
			case "word/numbering.xml":
				numbering = string(e.Data[bytes.Index(e.Data, []byte("<w:abstractNum")):bytes.Index(e.Data, []byte("</w:numbering>"))])
			}
		}
		f.Add(main, styles, numbering)
	}
	f.Fuzz(func(t *testing.T, main, styles, numbering string) {
		d := docxtest.New().Styles(styles).Numbering(numbering)
		d.Image("a.png", picture)
		try(t, d.Body(main).Bytes())
	})
}

// fuzzDoc returns the relationship ID of the picture in the documents of
// FuzzParts.
func fuzzDoc(styles, numbering string, picture []byte) string {
	return docxtest.New().Styles(styles).Numbering(numbering).Image("a.png", picture)
}
