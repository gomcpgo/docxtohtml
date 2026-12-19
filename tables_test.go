package docxtohtml_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gomcpgo/docxtohtml"
	"github.com/gomcpgo/docxtohtml/internal/docxtest"
)

// table returns a table with columns of the given widths in twips, and rows.
func table(tblPr string, widths []int, rows ...string) string {
	var grid strings.Builder
	for _, w := range widths {
		grid.WriteString(`<w:gridCol w:w="` + strconv.Itoa(w) + `"/>`)
	}
	return `<w:tbl><w:tblPr>` + tblPr + `</w:tblPr><w:tblGrid>` + grid.String() + `</w:tblGrid>` + strings.Join(rows, "") + `</w:tbl>`
}

var (
	Tr   = docxtest.Tr
	TrPr = docxtest.TrPr
	Tc   = docxtest.Tc
	TcPr = docxtest.TcPr
)

// TestTables has one rule of tables in each case, with the body it gives.
func TestTables(t *testing.T) {
	cols := []int{2000, 2000, 2000}
	for _, tt := range []struct {
		name, in, want string
	}{
		{"a table", table("", cols[:2], Tr(Tc("a"), Tc("b"))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td><td><p>b</p></td></tr>\n  </tbody>\n</table>\n"},
		{"cells merged across", table("", cols, Tr(TcPr(`<w:gridSpan w:val="2"/>`, P("a")), Tc("b")), Tr(Tc("c"), Tc("d"), Tc("e"))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td colspan=\"2\"><p>a</p></td><td><p>b</p></td></tr>\n    <tr><td><p>c</p></td><td><p>d</p></td><td><p>e</p></td></tr>\n  </tbody>\n</table>\n"},
		{"cells merged down", table("", cols[:2],
			Tr(TcPr(`<w:vMerge w:val="restart"/>`, P("a")), Tc("b")),
			Tr(TcPr(`<w:vMerge/>`, P("")), Tc("c")),
			Tr(Tc("d"), Tc("e"))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td rowspan=\"2\"><p>a</p></td><td><p>b</p></td></tr>\n    <tr><td><p>c</p></td></tr>\n    <tr><td><p>d</p></td><td><p>e</p></td></tr>\n  </tbody>\n</table>\n"},
		{"the older merge across keeps the text of each", table("", cols, Tr(TcPr(`<w:hMerge w:val="restart"/>`, P("a")), TcPr(`<w:hMerge/>`, P("b")), Tc("c"))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 200pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p><p>b</p></td><td><p>c</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a row that starts short of the others", table("", cols, Tr(Tc("a"), Tc("b"), Tc("c")), TrPr(`<w:gridBefore w:val="1"/>`, Tc("d"), Tc("e"))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td><td><p>b</p></td><td><p>c</p></td></tr>\n    <tr><td><p><br></p></td><td><p>d</p></td><td><p>e</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a row that ends short", table("", cols, Tr(Tc("a"), Tc("b"), Tc("c")), Tr(Tc("d"))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td><td><p>b</p></td><td><p>c</p></td></tr>\n    <tr><td><p>d</p></td></tr>\n  </tbody>\n</table>\n"},
		{"columns a hair apart are one", table("", []int{2000, 50, 2000},
			Tr(TcPr(`<w:gridSpan w:val="2"/>`, P("a")), Tc("b")),
			Tr(Tc("c"), TcPr(`<w:gridSpan w:val="2"/>`, P("d")))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 102.5pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td><td><p>b</p></td></tr>\n    <tr><td><p>c</p></td><td><p>d</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a table from right to left", table(`<w:bidiVisual/><w:tblCellMar><w:left w:w="0" w:type="dxa"/><w:right w:w="360" w:type="dxa"/></w:tblCellMar>`, cols[:2], Tr(Tc("a"), Tc("b"))), "<table class=\"borderless\" dir=\"rtl\" style=\"margin-inline-start: -18pt; margin-inline-end: auto\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td style=\"padding-inline-start: 18pt\"><p dir=\"ltr\">a</p></td><td style=\"padding-inline-start: 18pt\"><p dir=\"ltr\">b</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a table from left to right in text from right to left", rtlPara("x") + rtlPara("y") + table("", cols[:1], Tr(Tc("a"))), "<p>x</p>\n<p>y</p>\n<table class=\"borderless\" dir=\"ltr\" style=\"margin-inline-end: auto\">\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a floating table", table(`<w:tblpPr w:leftFromText="180" w:rightFromText="180" w:vertAnchor="text" w:tblpY="1"/>`, cols[:1], Tr(Tc("a"))), "<table class=\"borderless\" data-word-float=\"leftFromText=180 rightFromText=180 vertAnchor=text tblpY=1\">\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td></tr>\n  </tbody>\n</table>\n"},
		{"header rows", table("", cols[:2], TrPr(`<w:tblHeader/>`, Tc("a"), Tc("b")), Tr(Tc("c"), Tc("d"))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <thead>\n    <tr><th><p>a</p></th><th><p>b</p></th></tr>\n  </thead>\n  <tbody>\n    <tr><td><p>c</p></td><td><p>d</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a header cell merged into the body ends the head", table("", cols[:2],
			TrPr(`<w:tblHeader/>`, Tc("a"), Tc("b")),
			TrPr(`<w:tblHeader/>`, TcPr(`<w:vMerge w:val="restart"/>`, P("c")), Tc("d")),
			Tr(TcPr(`<w:vMerge/>`, P("")), Tc("e"))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <thead>\n    <tr><th><p>a</p></th><th><p>b</p></th></tr>\n  </thead>\n  <tbody>\n    <tr><td rowspan=\"2\"><p>c</p></td><td><p>d</p></td></tr>\n    <tr><td><p>e</p></td></tr>\n  </tbody>\n</table>\n"},
		{"width and place", table(`<w:tblW w:w="2500" w:type="pct"/><w:jc w:val="center"/>`, cols[:1], Tr(Tc("a"))) +
			table(`<w:tblW w:w="3000" w:type="dxa"/><w:tblInd w:w="360" w:type="dxa"/>`, cols[:1], Tr(Tc("b"))), "<table class=\"borderless\" style=\"width: 50%; margin-inline: auto\">\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td></tr>\n  </tbody>\n</table>\n<table class=\"borderless\" style=\"width: 150pt; margin-inline-start: 18pt\">\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>b</p></td></tr>\n  </tbody>\n</table>\n"},
		{"row height", table("", cols[:1], TrPr(`<w:trHeight w:val="600"/>`, Tc("a"))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr style=\"height: 30pt\"><td><p>a</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a deleted row is gone", table("", cols[:1], Tr(Tc("a")), TrPr(`<w:del w:id="1" w:author="A"/>`, Tc("b"))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a table in a cell", table("", cols[:2], Tr(TcPr("", table("", cols[:1], Tr(Tc("a"))), P("")), Tc("b"))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr>\n      <td>\n        <table class=\"borderless\">\n          <colgroup><col style=\"width: 100pt\"></colgroup>\n          <tbody>\n            <tr><td><p>a</p></td></tr>\n          </tbody>\n        </table>\n        <p><br></p>\n      </td>\n      <td>\n        <p>b</p>\n      </td>\n    </tr>\n  </tbody>\n</table>\n"},
		{"paragraphs in a cell", table("", cols[:1], Tr(TcPr("", P("a"), P("b")))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p><p>b</p></td></tr>\n  </tbody>\n</table>\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := body(convert(t, docxtest.New().Body(tt.in).Bytes()).HTML); got != tt.want {
				t.Errorf("got  %q\nwant %q\n%s", got, tt.want, got)
			}
		})
	}
}

func rtlPara(text string) string {
	return docxtest.PPr(`<w:bidi/>`, docxtest.RPr(`<w:rtl/>`, text))
}

// TestTableWarnings checks that text Word does not show is reported, and
// tables that float.
func TestTableWarnings(t *testing.T) {
	doc := convert(t, docxtest.New().Body(table("", []int{2000}, Tr(TcPr(`<w:vMerge w:val="restart"/>`, P("a"))), Tr(TcPr(`<w:vMerge/>`, P("hidden"))))).Bytes())
	if strings.Contains(doc.HTML, "hidden") || !slices.ContainsFunc(doc.Warnings, func(w docxtohtml.Warning) bool { return w.Kind == "merged-cell-text" }) {
		t.Errorf("%v\n%s", doc.Warnings, doc.HTML)
	}
	doc = convert(t, docxtest.New().Body(table(`<w:tblpPr w:tblpY="1"/>`, []int{2000}, Tr(Tc("a")))).Bytes())
	if !slices.ContainsFunc(doc.Warnings, func(w docxtohtml.Warning) bool { return w.Kind == "floating-table" && w.Count == 1 }) {
		t.Errorf("%v", doc.Warnings)
	}
}

// TestTableNumbers checks that the numbers of lists in cells, and of lists
// that go on after a table, are those Word shows. Word counts on through the
// cells, and a browser counts in each cell apart.
func TestTableNumbers(t *testing.T) {
	plain := docxtest.AbstractNum(0, docxtest.Lvl(0, 1, "decimal", "%1.", "")) + docxtest.Num(1, 0, "")
	for _, tt := range []struct {
		name, numbering string
		levels          [6]int
		want            []string
	}{
		{"a list without a class", plain, [6]int{}, []string{"1. a", "2. b", "3. c", "4. d", "5. e", "6. f"}},
		{"a list with a class", legal, [6]int{0, 1, 0, 1, 1, 0}, []string{"1. a", "1.1 b", "2. c", "2.1 d", "2.2 e", "3. f"}},
	} {
		item := func(i int, text string) string { return docxtest.PNum(1, tt.levels[i], text) }
		for name, in := range map[string]string{
			"before the table": item(0, "a") + item(1, "b") +
				table("", []int{2000, 2000}, Tr(TcPr("", item(2, "c"), item(3, "d")), TcPr("", item(4, "e")))) + item(5, "f"),
			// Its counter is the cell's, in a browser.
			"in a cell": table("", []int{2000, 2000}, Tr(TcPr("", item(0, "a"), item(1, "b")), TcPr("", item(2, "c"), item(3, "d"))),
				Tr(Tc(""), TcPr("", item(4, "e")))) + item(5, "f"),
			// Whose class has rules for odd and even rows.
			"in a cell of a banded table": table(`<w:tblStyle w:val="Bands"/>`, []int{2000, 2000}, Tr(TcPr("", item(0, "a"), item(1, "b")), TcPr("", item(2, "c"), item(3, "d"))),
				Tr(Tc(""), TcPr("", item(4, "e")))) + item(5, "f"),
		} {
			t.Run(tt.name+" that begins "+name, func(t *testing.T) {
				bands := `<w:style w:type="table" w:styleId="Bands"><w:name w:val="Bands"/><w:tblStylePr w:type="band1Horz"><w:tcPr><w:shd w:val="clear" w:color="auto" w:fill="EEEEEE"/></w:tcPr></w:tblStylePr></w:style>`
				doc := convert(t, docxtest.New().Styles(bands).Numbering(tt.numbering).Body(in).Bytes())
				got, err := shown(doc.HTML)
				if err != nil {
					t.Fatal(err)
				}
				got = slices.DeleteFunc(got, func(s string) bool { return s == "" })
				if !slices.Equal(got, tt.want) {
					t.Errorf("got  %q\nwant %q\n%s", got, tt.want, body(doc.HTML))
				}
			})
		}
	}
}

// lines returns lines of a half point on the given sides of a table or cell.
func lines(sides ...string) string {
	s := ""
	for _, side := range sides {
		s += `<w:` + side + ` w:val="single" w:sz="4" w:space="0" w:color="000000"/>`
	}
	return s
}

// grid is the lines of a table that has them all.
var grid = `<w:tblBorders>` + lines("top", "left", "bottom", "right", "insideH", "insideV") + `</w:tblBorders>`

// TestTableLooks has one rule of the look of tables in each case: lines,
// shading, margins, heights and places.
func TestTableLooks(t *testing.T) {
	cols := []int{2000, 2000}
	square := func(tblPr string, cells ...string) string {
		return table(tblPr, cols, Tr(cells[0], cells[1]), Tr(cells[2], cells[3]))
	}
	abcd := []string{Tc("a"), Tc("b"), Tc("c"), Tc("d")}
	normal := `<w:style w:type="table" w:default="1" w:styleId="TableNormal"><w:name w:val="Normal Table"/><w:tblPr><w:tblCellMar><w:top w:w="0" w:type="dxa"/><w:left w:w="108" w:type="dxa"/><w:bottom w:w="0" w:type="dxa"/><w:right w:w="108" w:type="dxa"/></w:tblCellMar></w:tblPr></w:style>`
	thick := `<w:top w:val="single" w:sz="48" w:space="0" w:color="000000"/><w:bottom w:val="single" w:sz="48" w:space="0" w:color="000000"/>`
	mode15 := `<w:compat><w:compatSetting w:name="compatibilityMode" w:uri="http://schemas.microsoft.com/office/word" w:val="15"/></w:compat>`
	for _, tt := range []struct {
		name, styles, settings, in, want string
	}{
		{"the lines of a table", "", "", square(grid, abcd...), "<table style=\"margin-inline-start: -0.5pt\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td style=\"border: 0.5pt solid #000000\"><p>a</p></td><td style=\"border: 0.5pt solid #000000\"><p>b</p></td></tr>\n    <tr><td style=\"border: 0.5pt solid #000000\"><p>c</p></td><td style=\"border: 0.5pt solid #000000\"><p>d</p></td></tr>\n  </tbody>\n</table>\n"},
		{"lines around a table", "", "", square(`<w:tblBorders>`+lines("top", "left", "bottom", "right")+`</w:tblBorders>`, abcd...), "<table style=\"margin-inline-start: -0.5pt\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td style=\"border-top: 0.5pt solid #000000; border-inline-start: 0.5pt solid #000000\"><p>a</p></td><td style=\"border-top: 0.5pt solid #000000; border-inline-end: 0.5pt solid #000000\"><p>b</p></td></tr>\n    <tr><td style=\"border-bottom: 0.5pt solid #000000; border-inline-start: 0.5pt solid #000000\"><p>c</p></td><td style=\"border-bottom: 0.5pt solid #000000; border-inline-end: 0.5pt solid #000000\"><p>d</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a line of a cell comes before that of the table", "", "", table(grid, cols, Tr(TcPr(`<w:tcBorders><w:bottom w:val="double" w:sz="4" w:space="0" w:color="FF0000"/><w:right w:val="nil"/></w:tcBorders>`, P("a")), Tc("b"))), "<table style=\"margin-inline-start: -0.5pt\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td style=\"border-top: 0.5pt solid #000000; border-bottom: 1.5pt double #ff0000; border-inline-start: 0.5pt solid #000000\"><p>a</p></td><td style=\"border: 0.5pt solid #000000\"><p>b</p></td></tr>\n  </tbody>\n</table>\n"},
		{"the shading of cells, but not of a table", "", "", table(`<w:shd w:val="clear" w:color="auto" w:fill="DDEEFF"/>`, cols, Tr(Tc("a"), TcPr(`<w:shd w:val="clear" w:color="auto" w:fill="FFEEDD"/>`, P("b")))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td><td style=\"background-color: #ffeedd\"><p>b</p></td></tr>\n  </tbody>\n</table>\n"},
		{"margins", "", "", table(`<w:tblCellMar><w:top w:w="40" w:type="dxa"/><w:left w:w="0" w:type="dxa"/><w:bottom w:w="40" w:type="dxa"/><w:right w:w="0" w:type="dxa"/></w:tblCellMar>`, cols, Tr(Tc("a"), TcPr(`<w:tcMar><w:left w:w="200" w:type="dxa"/></w:tcMar>`, P("b")))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td style=\"padding-top: 2pt; padding-bottom: 2pt\"><p>a</p></td><td style=\"padding-top: 2pt; padding-bottom: 2pt; padding-inline-start: 10pt\"><p>b</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a row has the largest top and bottom margins of its cells", "", "", table("", cols, Tr(Tc("a"), TcPr(`<w:tcMar><w:top w:w="200" w:type="dxa"/></w:tcMar>`, P("b"))), Tr(Tc("c"), Tc("d"))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td style=\"padding-top: 10pt\"><p>a</p></td><td style=\"padding-top: 10pt\"><p>b</p></td></tr>\n    <tr><td><p>c</p></td><td><p>d</p></td></tr>\n  </tbody>\n</table>\n"},
		{"the place of the text in a cell", "", "", table("", cols, Tr(TcPr(`<w:vAlign w:val="center"/>`, P("a")), TcPr(`<w:vAlign w:val="bottom"/>`, P("b")))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td style=\"vertical-align: middle\"><p>a</p></td><td style=\"vertical-align: bottom\"><p>b</p></td></tr>\n  </tbody>\n</table>\n"},
		{"row heights have the lines of cells", "", "", table("", cols[:1],
			TrPr(`<w:trHeight w:val="1440"/>`, TcPr(`<w:tcBorders>`+thick+`</w:tcBorders>`, P("at least 72"))),
			TrPr(`<w:trHeight w:val="1440" w:hRule="exact"/>`, TcPr(`<w:tcBorders>`+thick+`</w:tcBorders>`, P("exactly 72")))), "<table>\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr style=\"height: 78pt\"><td style=\"border-top: 6pt solid #000000; border-bottom: 6pt solid #000000\"><p>at least 72</p></td></tr>\n    <tr style=\"height: 72pt\"><td style=\"border-top: 6pt solid #000000; border-bottom: 6pt solid #000000\"><p>exactly 72</p></td></tr>\n  </tbody>\n</table>\n"},
		{"row heights have the margins and lines", "", "", table(grid+`<w:tblCellMar><w:top w:w="100" w:type="dxa"/><w:bottom w:w="200" w:type="dxa"/></w:tblCellMar>`, cols[:1],
			TrPr(`<w:trHeight w:val="600"/>`, Tc("at least 30")), TrPr(`<w:trHeight w:val="600" w:hRule="exact"/>`, Tc("exactly 30")), TrPr(`<w:trHeight w:val="600" w:hRule="auto"/>`, Tc("auto"))), "<table style=\"margin-inline-start: -0.5pt\">\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr style=\"height: 45.5pt\"><td style=\"border: 0.5pt solid #000000; padding-top: 5pt; padding-bottom: 10pt\"><p>at least 30</p></td></tr>\n    <tr style=\"height: 40pt\"><td style=\"border: 0.5pt solid #000000; padding-top: 5pt; padding-bottom: 10pt\"><p>exactly 30</p></td></tr>\n    <tr><td style=\"border: 0.5pt solid #000000; padding-top: 5pt; padding-bottom: 10pt\"><p>auto</p></td></tr>\n  </tbody>\n</table>\n"},
		{"the indent of older documents is that of the text", "", "", table(`<w:tblInd w:w="720" w:type="dxa"/>`+grid+`<w:tblCellMar><w:left w:w="108" w:type="dxa"/></w:tblCellMar>`, cols[:1], Tr(Tc("a"))), "<table style=\"margin-inline-start: 30.1pt\">\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td style=\"border: 0.5pt solid #000000; padding-inline-start: 5.4pt\"><p>a</p></td></tr>\n  </tbody>\n</table>\n"},
		{"the indent of newer documents is that of the table", "", mode15, table(`<w:tblInd w:w="720" w:type="dxa"/>`+grid+`<w:tblCellMar><w:left w:w="108" w:type="dxa"/></w:tblCellMar>`, cols[:1], Tr(Tc("a"))), "<table style=\"margin-inline-start: 36pt\">\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td style=\"border: 0.5pt solid #000000; padding-inline-start: 5.4pt\"><p>a</p></td></tr>\n  </tbody>\n</table>\n"},
		{"the style of a table", normal + `<w:style w:type="table" w:styleId="Grid"><w:name w:val="Table Grid"/><w:basedOn w:val="TableNormal"/><w:tblPr>` + grid + `</w:tblPr></w:style>`, mode15,
			table(`<w:tblStyle w:val="Grid"/>`, cols, Tr(Tc("a"), Tc("b"))), "<table class=\"table-grid\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td><td><p>b</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a row has properties of its own", "", "", table(grid, cols, Tr(Tc("a"), Tc("b")),
			`<w:tr><w:tblPrEx><w:tblBorders><w:insideV w:val="nil"/></w:tblBorders></w:tblPrEx>`+Tc("c")+Tc("d")+`</w:tr>`), "<table style=\"margin-inline-start: -0.5pt\">\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td style=\"border: 0.5pt solid #000000\"><p>a</p></td><td style=\"border: 0.5pt solid #000000\"><p>b</p></td></tr>\n    <tr><td style=\"border-top: 0.5pt solid #000000; border-bottom: 0.5pt solid #000000; border-inline-start: 0.5pt solid #000000\"><p>c</p></td><td style=\"border-top: 0.5pt solid #000000; border-bottom: 0.5pt solid #000000; border-inline-end: 0.5pt solid #000000\"><p>d</p></td></tr>\n  </tbody>\n</table>\n"},
		{"automatic spacing ends at the edges of a cell", "", "", table("", cols[:1], Tr(TcPr("",
			PPr(`<w:spacing w:before="100" w:beforeAutospacing="1" w:after="100" w:afterAutospacing="1"/>`, R("a")),
			PPr(`<w:spacing w:before="100" w:beforeAutospacing="1" w:after="100" w:afterAutospacing="1"/>`, R("b"))))), "<table class=\"borderless\">\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p style=\"margin-bottom: 14pt\" data-word-margin-top=\"auto\" data-word-margin-bottom=\"auto\">a</p><p style=\"margin-top: 14pt\" data-word-margin-top=\"auto\" data-word-margin-bottom=\"auto\">b</p></td></tr>\n  </tbody>\n</table>\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := docxtest.New()
			if tt.styles != "" {
				d.Styles(tt.styles)
			}
			if tt.settings != "" {
				d.Settings(tt.settings)
			}
			if got := body(convert(t, d.Body(tt.in).Bytes()).HTML); got != tt.want {
				t.Errorf("got  %q\nwant %q\n%s", got, tt.want, got)
			}
		})
	}
}

// TestCellRule checks that the rule for cells has the margins of the default
// table style, and none without one, as in Word.
func TestCellRule(t *testing.T) {
	normal := `<w:style w:type="table" w:default="1" w:styleId="TableNormal"><w:name w:val="Normal Table"/><w:tblPr><w:tblCellMar><w:top w:w="0" w:type="dxa"/><w:left w:w="108" w:type="dxa"/><w:bottom w:w="0" w:type="dxa"/><w:right w:w="108" w:type="dxa"/></w:tblCellMar></w:tblPr></w:style>`
	in := table("", []int{2000}, Tr(Tc("a")))
	for styles, want := range map[string]string{
		normal: "td, th { padding: 0; padding-inline-start: 5.4pt; padding-inline-end: 5.4pt; vertical-align: top }",
		"":     "td, th { padding: 0; vertical-align: top }",
	} {
		d := docxtest.New()
		if styles != "" {
			d.Styles(styles)
		}
		if got := convert(t, d.Body(in).Bytes()).HTML; !strings.Contains(got, "\n"+want+"\n") {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
}
