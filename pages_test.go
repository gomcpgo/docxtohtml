package docxtohtml_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gomcpgo/docxtohtml"
	"github.com/gomcpgo/docxtohtml/internal/docxtest"
)

// sectPr returns the properties of a section, with a page of the given size
// in twips and inner after it.
func sectPr(width, height int, inner string) string {
	orient := ""
	if width > height {
		orient = ` w:orient="landscape"`
	}
	return `<w:sectPr><w:pgSz w:w="` + strconv.Itoa(width) + `" w:h="` + strconv.Itoa(height) + `"` + orient + `/>` + inner + `</w:sectPr>`
}

// ends returns a paragraph that ends a section.
func ends(sect, text string) string { return PPr(sect, R(text)) }

const (
	a4         = `<w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="708" w:footer="708" w:gutter="0"/>`
	continuous = `<w:type w:val="continuous"/>`
)

// pageRules returns the rules of the pages in a file.
func pageRules(html string) string {
	_, s, _ := strings.Cut(html, "<style data-part=\"page\">\n")
	s, _, _ = strings.Cut(s, "</style>")
	return s
}

// TestPages has one rule of page setup in each case, with the rules of the
// pages and the body it gives.
func TestPages(t *testing.T) {
	portrait, wide := sectPr(11906, 16838, a4), sectPr(16838, 11906, a4)
	for _, tt := range []struct {
		name, in, last, rules, body string
	}{
		{"the first section is the plain page", P("a"), sectPr(12240, 15840, `<w:pgMar w:top="1440" w:right="1800" w:bottom="1440" w:left="1800" w:header="720" w:footer="720"/>`),
			"@page { size: letter; margin: 72pt 90pt; --header-distance: 36pt; --footer-distance: 36pt }\n", "<p>a</p>\n"},
		{"a size without a name", P("a"), sectPr(10000, 14000, `<w:pgMar w:top="1000" w:right="1100" w:bottom="1200" w:left="1300"/>`),
			"@page { size: 500pt 700pt; margin: 50pt 55pt 60pt 65pt }\n", "<p>a</p>\n"},
		{"what is not said is not written", P("a"), `<w:sectPr><w:pgMar w:top="1440"/></w:sectPr>`, "@page { margin-top: 72pt }\n", "<p>a</p>\n"},
		{"a section with another setup", ends(portrait, "a") + ends(wide, "b") + P("c"), portrait,
			"@page { size: A4; margin: 72pt }\n@page landscape { size: A4 landscape; margin: 72pt }\nsection.landscape { page: landscape }\n",
			"<p>a</p>\n<section class=\"landscape\">\n  <p>b</p>\n</section>\n<p>c</p>\n"},
		{"sections with the same setup share a name", ends(wide, "a") + ends(portrait, "b") + P("c"), wide,
			"@page { size: A4 landscape; margin: 72pt }\n@page portrait { size: A4; margin: 72pt }\nsection.portrait { page: portrait }\n",
			"<p>a</p>\n<section class=\"portrait\">\n  <p>b</p>\n</section>\n<p>c</p>\n"},
		{"a new page between sections with the same setup", ends(portrait, "a") + P("b"), portrait,
			"@page { size: A4; margin: 72pt }\n.page-break { break-after: page }\n", "<p>a</p>\n<div class=\"page-break\"></div>\n<p>b</p>\n"},
		{"a continuous section goes on", ends(portrait, "a") + P("b"), sectPr(11906, 16838, a4+continuous),
			"@page { size: A4; margin: 72pt }\n", "<p>a</p>\n<p>b</p>\n"},
		{"sections with a setup are joined", ends(portrait, "a") + ends(wide, "b") + ends(wide, "c") + P("d"), sectPr(11906, 16838, a4+continuous),
			"@page { size: A4; margin: 72pt }\n@page landscape { size: A4 landscape; margin: 72pt }\nsection.landscape { page: landscape }\n.page-break { break-after: page }\n",
			"<p>a</p>\n<section class=\"landscape\">\n  <p>b</p>\n  <div class=\"page-break\"></div>\n  <p>c</p>\n</section>\n<p>d</p>\n"},
		{"a section that says nothing of its page has the first one's", ends(portrait, "a") + P("b"), `<w:sectPr><w:type w:val="continuous"/></w:sectPr>`,
			"@page { size: A4; margin: 72pt }\n", "<p>a</p>\n<p>b</p>\n"},
		{"another margin", ends(portrait, "a") + P("b"), sectPr(11906, 16838, `<w:pgMar w:top="720" w:right="720" w:bottom="720" w:left="720"/>`),
			"@page { size: A4; margin: 72pt }\n@page page-setup { size: A4; margin: 36pt }\nsection.page-setup { page: page-setup }\n",
			"<p>a</p>\n<section class=\"page-setup\">\n  <p>b</p>\n</section>\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			html := convert(t, docxtest.New().SectPr(tt.last).Body(tt.in).Bytes()).HTML
			if got := pageRules(html); got != tt.rules {
				t.Errorf("rules\ngot  %q\nwant %q", got, tt.rules)
			}
			if got := body(html); got != tt.body {
				t.Errorf("body\ngot  %q\nwant %q", got, tt.body)
			}
		})
	}
}

// TestPageWarnings has the setups that HTML has no place for.
func TestPageWarnings(t *testing.T) {
	doc := convert(t, docxtest.New().SectPr(sectPr(11906, 16838, `<w:pgNumType w:fmt="lowerRoman"/><w:cols w:num="2" w:space="708"/>`)).Body(P("a")).Bytes())
	for _, kind := range []string{"columns", "page-numbers"} {
		if !slices.ContainsFunc(doc.Warnings, func(w docxtohtml.Warning) bool { return w.Kind == kind && w.Count == 1 }) {
			t.Errorf("no %s in %v", kind, doc.Warnings)
		}
	}
	if slices.ContainsFunc(doc.Warnings, func(w docxtohtml.Warning) bool { return w.Kind == "not-converted" }) {
		t.Errorf("%v", doc.Warnings)
	}
}

// TestSectionNumbers checks that a list goes on over a section with a page of
// its own, whose counters a browser keeps apart.
func TestSectionNumbers(t *testing.T) {
	plain := docxtest.AbstractNum(0, docxtest.Lvl(0, 1, "decimal", "%1.", "")) + docxtest.Num(1, 0, "")
	portrait, num := sectPr(11906, 16838, a4), `<w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr>`
	in := PPr(num+portrait, R("a")) + PPr(num+sectPr(16838, 11906, a4), R("b")) + docxtest.PNum(1, 0, "c")
	doc := convert(t, docxtest.New().SectPr(portrait).Numbering(plain).Body(in).Bytes())
	got, err := shown(doc.HTML)
	if err != nil {
		t.Fatal(err)
	}
	got = slices.DeleteFunc(got, func(s string) bool { return s == "" })
	if want := []string{"1. a", "2. b", "3. c"}; !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q\n%s", got, want, body(doc.HTML))
	}
}

// TestHeaders has one rule of headers and footers in each case, with the body
// it gives.
func TestHeaders(t *testing.T) {
	ref := func(tag, kind, id string) string {
		return `<w:` + tag + `Reference w:type="` + kind + `" r:id="` + id + `"/>`
	}
	for _, tt := range []struct {
		name     string
		evenOdd  bool
		sections func(d *docxtest.Doc) (body, last string)
		want     string
	}{
		{"a header and a footer of the body", false, func(d *docxtest.Doc) (string, string) {
			h, f := d.Header(P("Head")), d.Footer(Para(R("Page "), docxtest.Field("PAGE", R("1"))))
			return P("a"), sectPr(11906, 16838, ref("header", "default", h)+ref("footer", "default", f)+a4)
		}, "<header hidden>\n  <p>Head</p>\n</header>\n<footer hidden>\n  <p>Page <span data-field=\"page\">1</span></p>\n</footer>\n<p>a</p>\n<p>c</p>\n"},
		{"a first page without a header", false, func(d *docxtest.Doc) (string, string) {
			return P("a"), sectPr(11906, 16838, ref("header", "default", d.Header(P("Head")))+a4+`<w:titlePg/>`)
		}, "<header hidden>\n  <p>Head</p>\n</header>\n<header data-page=\"first\" hidden></header>\n<p>a</p>\n<p>c</p>\n"},
		{"even pages", true, func(d *docxtest.Doc) (string, string) {
			return P("a"), sectPr(11906, 16838, ref("header", "default", d.Header(P("Odd")))+ref("header", "even", d.Header(P("Even")))+a4)
		}, "<header hidden>\n  <p>Odd</p>\n</header>\n<header data-page=\"even\" hidden>\n  <p>Even</p>\n</header>\n<p>a</p>\n<p>c</p>\n"},
		{"parts that are the same are one", false, func(d *docxtest.Doc) (string, string) {
			return P("a"), sectPr(11906, 16838, ref("footer", "default", d.Footer(P("Foot")))+ref("footer", "first", d.Footer(P("Foot")))+a4+`<w:titlePg/>`)
		}, "<footer hidden>\n  <p>Foot</p>\n</footer>\n<p>a</p>\n<p>c</p>\n"},
		{"parts with the same content are one", false, func(d *docxtest.Doc) (string, string) {
			// Word marks each paragraph with the session that changed it.
			again := func() string { return d.Footer(`<w:p w:rsidR="00AB12CD">` + R("Foot") + `</w:p>`) }
			first := ref("footer", "default", d.Footer(P("Foot"))) + ref("footer", "first", again()) + a4 + `<w:titlePg/>`
			return ends(sectPr(11906, 16838, first), "a"), sectPr(11906, 16838, ref("footer", "default", again())+a4)
		}, "<footer hidden>\n  <p>Foot</p>\n</footer>\n<p>a</p>\n<div class=\"page-break\"></div>\n<p>c</p>\n"},
		{"a header of empty paragraphs is none", false, func(d *docxtest.Doc) (string, string) {
			return P("a"), sectPr(11906, 16838, ref("header", "default", d.Header(P("Head")))+ref("header", "first", d.Header(`<w:p/>`))+a4+`<w:titlePg/>`)
		}, "<header hidden>\n  <p>Head</p>\n</header>\n<header data-page=\"first\" hidden></header>\n<p>a</p>\n<p>c</p>\n"},
		{"odd is the default", false, func(d *docxtest.Doc) (string, string) {
			return P("a"), sectPr(11906, 16838, ref("header", "odd", d.Header(P("Odd")))+a4)
		}, "<header hidden>\n  <p>Odd</p>\n</header>\n<p>a</p>\n<p>c</p>\n"},
		{"even pages without a header", true, func(d *docxtest.Doc) (string, string) {
			return P("a"), sectPr(11906, 16838, ref("header", "default", d.Header(P("Odd")))+a4)
		}, "<header hidden>\n  <p>Odd</p>\n</header>\n<header data-page=\"even\" hidden></header>\n<p>a</p>\n<p>c</p>\n"},
		{"a section shows the headers of the one before", false, func(d *docxtest.Doc) (string, string) {
			h := ref("header", "default", d.Header(P("Head")))
			return ends(sectPr(11906, 16838, h+a4), "a") + ends(sectPr(16838, 11906, a4), "b"), sectPr(11906, 16838, a4)
		}, "<header hidden>\n  <p>Head</p>\n</header>\n<p>a</p>\n<section class=\"landscape\">\n  <p>b</p>\n</section>\n<p>c</p>\n"},
		{"a section with a header of its own", false, func(d *docxtest.Doc) (string, string) {
			one, two := ref("header", "default", d.Header(P("One"))), ref("header", "default", d.Header(P("Two")))
			// The third section shows the header of the second, as in Word.
			return ends(sectPr(11906, 16838, one+a4), "a") + ends(sectPr(11906, 16838, two+a4), "b"), sectPr(16838, 11906, a4)
		}, "<header hidden>\n  <p>One</p>\n</header>\n<p>a</p>\n<section class=\"page-setup\">\n  <header hidden>\n    <p>Two</p>\n  </header>\n  <p>b</p>\n</section>\n" +
			"<section class=\"landscape\">\n  <header hidden>\n    <p>Two</p>\n  </header>\n  <p>c</p>\n</section>\n"},
		{"a section with a first page of its own", false, func(d *docxtest.Doc) (string, string) {
			h := ref("footer", "default", d.Footer(P("Foot")))
			return ends(sectPr(11906, 16838, h+a4), "a") + ends(sectPr(11906, 16838, a4+`<w:titlePg/>`), "b"), sectPr(11906, 16838, a4)
		}, "<footer hidden>\n  <p>Foot</p>\n</footer>\n<p>a</p>\n<section class=\"page-setup\">\n  <footer hidden>\n    <p>Foot</p>\n  </footer>\n  <footer data-page=\"first\" hidden></footer>\n  <p>b</p>\n</section>\n" +
			"<p>c</p>\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := docxtest.New()
			if tt.evenOdd {
				d.Settings(`<w:evenAndOddHeaders/>`)
			}
			in, last := tt.sections(d)
			html := convert(t, d.SectPr(last).Body(in, P("c")).Bytes()).HTML
			if got := body(html); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

// pagesDoc returns a document with sections, headers and footers.
func pagesDoc() *docxtest.Doc {
	plain := docxtest.AbstractNum(0, docxtest.Lvl(0, 1, "decimal", "%1.", "")) + docxtest.Num(1, 0, "")
	d := docxtest.New().Numbering(plain).Styles(docxtest.NormalStyle + `<w:style w:type="paragraph" w:styleId="Header"><w:name w:val="header"/><w:basedOn w:val="Normal"/><w:rPr><w:sz w:val="16"/></w:rPr></w:style>`)
	h := d.Header(pStyle("Header", R("Head")) + docxtest.PNum(1, 0, "x") + docxtest.PNum(1, 0, "y"))
	f := d.Footer(Para(R("Page "), docxtest.Field("PAGE", R("1")), R(" of "), docxtest.Field("NUMPAGES", R("2"))))
	refs := `<w:headerReference w:type="default" r:id="` + h + `"/><w:footerReference w:type="default" r:id="` + f + `"/>`
	return d.SectPr(sectPr(11906, 16838, a4)).Body(ends(sectPr(11906, 16838, refs+a4+`<w:titlePg/>`), "a"), docxtest.PNum(1, 0, "b"), ends(sectPr(16838, 11906, a4), "c"), P("d"))
}

// TestHeaderContent checks that what headers have is written as in the body:
// a style that only a header uses, and a list.
func TestHeaderContent(t *testing.T) {
	html := convert(t, pagesDoc().Bytes()).HTML
	for _, want := range []string{".header { font-size: 8pt }", "<header hidden>\n  <p class=\"header\">Head</p>\n  <ol class=\"list-1\">\n", "<header data-page=\"first\" hidden></header>"} {
		if !strings.Contains(html, want) {
			t.Errorf("no %q in\n%s", want, html)
		}
	}
	got, err := shown(html)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Head", "1. x", "2. y", "Page 1 of 2", "a", "1. b", "c", "d"}; !slices.Equal(slices.DeleteFunc(got, func(s string) bool { return s == "" }), want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
