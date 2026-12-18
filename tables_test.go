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
		{"a table", table("", cols[:2], Tr(Tc("a"), Tc("b"))), "<table>\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td><td><p>b</p></td></tr>\n  </tbody>\n</table>\n"},
		{"cells merged across", table("", cols, Tr(TcPr(`<w:gridSpan w:val="2"/>`, P("a")), Tc("b")), Tr(Tc("c"), Tc("d"), Tc("e"))), "<table>\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td colspan=\"2\"><p>a</p></td><td><p>b</p></td></tr>\n    <tr><td><p>c</p></td><td><p>d</p></td><td><p>e</p></td></tr>\n  </tbody>\n</table>\n"},
		{"cells merged down", table("", cols[:2],
			Tr(TcPr(`<w:vMerge w:val="restart"/>`, P("a")), Tc("b")),
			Tr(TcPr(`<w:vMerge/>`, P("")), Tc("c")),
			Tr(Tc("d"), Tc("e"))), "<table>\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td rowspan=\"2\"><p>a</p></td><td><p>b</p></td></tr>\n    <tr><td><p>c</p></td></tr>\n    <tr><td><p>d</p></td><td><p>e</p></td></tr>\n  </tbody>\n</table>\n"},
		{"the older merge across keeps the text of each", table("", cols, Tr(TcPr(`<w:hMerge w:val="restart"/>`, P("a")), TcPr(`<w:hMerge/>`, P("b")), Tc("c"))), "<table>\n  <colgroup><col style=\"width: 200pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p><p>b</p></td><td><p>c</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a row that starts short of the others", table("", cols, Tr(Tc("a"), Tc("b"), Tc("c")), TrPr(`<w:gridBefore w:val="1"/>`, Tc("d"), Tc("e"))), "<table>\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td><td><p>b</p></td><td><p>c</p></td></tr>\n    <tr><td><p><br></p></td><td><p>d</p></td><td><p>e</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a row that ends short", table("", cols, Tr(Tc("a"), Tc("b"), Tc("c")), Tr(Tc("d"))), "<table>\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td><td><p>b</p></td><td><p>c</p></td></tr>\n    <tr><td><p>d</p></td></tr>\n  </tbody>\n</table>\n"},
		{"columns a hair apart are one", table("", []int{2000, 50, 2000},
			Tr(TcPr(`<w:gridSpan w:val="2"/>`, P("a")), Tc("b")),
			Tr(Tc("c"), TcPr(`<w:gridSpan w:val="2"/>`, P("d")))), "<table>\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 102.5pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td><td><p>b</p></td></tr>\n    <tr><td><p>c</p></td><td><p>d</p></td></tr>\n  </tbody>\n</table>\n"},
		{"header rows", table("", cols[:2], TrPr(`<w:tblHeader/>`, Tc("a"), Tc("b")), Tr(Tc("c"), Tc("d"))), "<table>\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <thead>\n    <tr><th><p>a</p></th><th><p>b</p></th></tr>\n  </thead>\n  <tbody>\n    <tr><td><p>c</p></td><td><p>d</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a header cell merged into the body ends the head", table("", cols[:2],
			TrPr(`<w:tblHeader/>`, Tc("a"), Tc("b")),
			TrPr(`<w:tblHeader/>`, TcPr(`<w:vMerge w:val="restart"/>`, P("c")), Tc("d")),
			Tr(TcPr(`<w:vMerge/>`, P("")), Tc("e"))), "<table>\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <thead>\n    <tr><th><p>a</p></th><th><p>b</p></th></tr>\n  </thead>\n  <tbody>\n    <tr><td rowspan=\"2\"><p>c</p></td><td><p>d</p></td></tr>\n    <tr><td><p>e</p></td></tr>\n  </tbody>\n</table>\n"},
		{"width and place", table(`<w:tblW w:w="2500" w:type="pct"/><w:jc w:val="center"/>`, cols[:1], Tr(Tc("a"))) +
			table(`<w:tblW w:w="3000" w:type="dxa"/><w:tblInd w:w="360" w:type="dxa"/>`, cols[:1], Tr(Tc("b"))), "<table style=\"width: 50%; margin-inline: auto\">\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td></tr>\n  </tbody>\n</table>\n<table style=\"width: 150pt; margin-inline-start: 18pt\">\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>b</p></td></tr>\n  </tbody>\n</table>\n"},
		{"row height", table("", cols[:1], TrPr(`<w:trHeight w:val="600"/>`, Tc("a"))), "<table>\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr style=\"height: 30pt\"><td><p>a</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a deleted row is gone", table("", cols[:1], Tr(Tc("a")), TrPr(`<w:del w:id="1" w:author="A"/>`, Tc("b"))), "<table>\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p></td></tr>\n  </tbody>\n</table>\n"},
		{"a table in a cell", table("", cols[:2], Tr(TcPr("", table("", cols[:1], Tr(Tc("a"))), P("")), Tc("b"))), "<table>\n  <colgroup><col style=\"width: 100pt\"><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr>\n      <td>\n        <table>\n          <colgroup><col style=\"width: 100pt\"></colgroup>\n          <tbody>\n            <tr><td><p>a</p></td></tr>\n          </tbody>\n        </table>\n        <p><br></p>\n      </td>\n      <td>\n        <p>b</p>\n      </td>\n    </tr>\n  </tbody>\n</table>\n"},
		{"paragraphs in a cell", table("", cols[:1], Tr(TcPr("", P("a"), P("b")))), "<table>\n  <colgroup><col style=\"width: 100pt\"></colgroup>\n  <tbody>\n    <tr><td><p>a</p><p>b</p></td></tr>\n  </tbody>\n</table>\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := body(convert(t, docxtest.New().Body(tt.in).Bytes()).HTML); got != tt.want {
				t.Errorf("got  %q\nwant %q\n%s", got, tt.want, got)
			}
		})
	}
}

// TestTableWarnings checks that text Word does not show is reported.
func TestTableWarnings(t *testing.T) {
	doc := convert(t, docxtest.New().Body(table("", []int{2000}, Tr(TcPr(`<w:vMerge w:val="restart"/>`, P("a"))), Tr(TcPr(`<w:vMerge/>`, P("hidden"))))).Bytes())
	if strings.Contains(doc.HTML, "hidden") || !slices.ContainsFunc(doc.Warnings, func(w docxtohtml.Warning) bool { return w.Kind == "merged-cell-text" }) {
		t.Errorf("%v\n%s", doc.Warnings, doc.HTML)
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
		} {
			t.Run(tt.name+" that begins "+name, func(t *testing.T) {
				doc := convert(t, docxtest.New().Numbering(tt.numbering).Body(in).Bytes())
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
