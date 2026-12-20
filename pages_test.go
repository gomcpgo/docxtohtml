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
