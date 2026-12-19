package docxtohtml_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gomcpgo/docxtohtml/internal/docxtest"
)

// The tests here check what each cell and paragraph shows, by the rules and
// its own style together, against what Word shows for the same document.

// rulesOf returns the rules of a converted document, with the sides of
// border and padding each on its own.
func rulesOf(t *testing.T, root *node) []cssRule {
	var css strings.Builder
	var find func(*node)
	find = func(n *node) {
		if n.name == "style" {
			css.WriteString(strings.TrimSpace(n.content()) + "\n")
		}
		for _, c := range n.children {
			find(c)
		}
	}
	find(root)
	rules, err := parseRules(css.String())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		expand(r.decls)
	}
	return rules
}

func expand(decls map[string]string) {
	for _, name := range []string{"border", "padding"} {
		if v, ok := decls[name]; ok {
			delete(decls, name)
			for _, side := range []string{"top", "bottom", "inline-start", "inline-end"} {
				decls[name+"-"+side] = v
			}
		}
	}
}

// declared returns the declarations that an element has, by the rules and
// its own style.
func declared(rules []cssRule, n *node) map[string]string {
	out := styleOf(rules, n, false)
	own := map[string]string{}
	for _, d := range strings.Split(n.attrs["style"], "; ") {
		if name, v, ok := strings.Cut(d, ": "); ok {
			own[name] = v
		}
	}
	expand(own)
	for name, v := range own {
		out[name] = v
	}
	return out
}

// cellsShow returns what each cell of the first table has of a property, row
// by row, with names for some values.
func cellsShow(t *testing.T, html, property string, names map[string]string) [][]string {
	root, err := parseHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	rules := rulesOf(t, root)
	var table *node
	var find func(*node)
	find = func(n *node) {
		if n.name == "table" && table == nil {
			table = n
		}
		for _, c := range n.children {
			find(c)
		}
	}
	find(root)
	var out [][]string
	for _, part := range table.children {
		for _, tr := range part.children {
			if tr.name != "tr" {
				continue
			}
			var row []string
			for _, c := range tr.children {
				if c.name == "td" || c.name == "th" {
					v := declared(rules, c)[property]
					if name, ok := names[v]; ok {
						v = name
					}
					row = append(row, v)
				}
			}
			out = append(out, row)
		}
	}
	return out
}

// partsStyle returns a table style whose parts each have a shading of their
// own, with or without corner cells, and bands of the given size.
func partsStyle(corners bool, band int) string {
	kinds := [][2]string{{"wholeTable", "F0F0F0"}, {"band1Vert", "00FFFF"}, {"band2Vert", "C0C0C0"}, {"band1Horz", "FFFF00"}, {"band2Horz", "FFC000"},
		{"firstRow", "FF0000"}, {"lastRow", "00FF00"}, {"firstCol", "0000FF"}, {"lastCol", "FF00FF"}}
	if corners {
		kinds = append(kinds, [][2]string{{"nwCell", "800000"}, {"neCell", "008000"}, {"swCell", "000080"}, {"seCell", "808000"}}...)
	}
	parts := ""
	for _, k := range kinds {
		parts += `<w:tblStylePr w:type="` + k[0] + `"><w:tcPr><w:shd w:val="clear" w:color="auto" w:fill="` + k[1] + `"/></w:tcPr></w:tblStylePr>`
	}
	return `<w:style w:type="table" w:styleId="Parts"><w:name w:val="Parts"/><w:tblPr>` +
		fmt.Sprintf(`<w:tblStyleRowBandSize w:val="%[1]d"/><w:tblStyleColBandSize w:val="%[1]d"/>`, band) + `</w:tblPr>` + parts + `</w:style>`
}

var partNames = map[string]string{"#f0f0f0": "whole", "#00ffff": "band1V", "#c0c0c0": "band2V", "#ffff00": "band1H", "#ffc000": "band2H",
	"#ff0000": "firstRow", "#00ff00": "lastRow", "#0000ff": "firstCol", "#ff00ff": "lastCol",
	"#800000": "nw", "#008000": "ne", "#000080": "sw", "#808000": "se", "": "none", "transparent": "none"}

// TestTableStyleParts checks which part of its style each cell shows. The
// cells of each case are as Word shows them.
func TestTableStyleParts(t *testing.T) {
	plain := func() []string {
		var rows []string
		for r := range 5 {
			var cells []string
			for c := range 5 {
				cells = append(cells, Tc(fmt.Sprintf("r%dc%d", r, c)))
			}
			rows = append(rows, Tr(cells...))
		}
		return rows
	}
	// Two columns merged in the second row, two rows in the second column,
	// and a last row that starts a column in.
	merged := []string{
		Tr(Tc("r0c0"), Tc("r0c1"), Tc("r0c2"), Tc("r0c3"), Tc("r0c4")),
		Tr(Tc("r1c0"), TcPr(`<w:gridSpan w:val="2"/>`, P("r1c1")), Tc("r1c3"), Tc("r1c4")),
		Tr(Tc("r2c0"), TcPr(`<w:vMerge w:val="restart"/>`, P("r2c1")), Tc("r2c2"), Tc("r2c3"), Tc("r2c4")),
		Tr(Tc("r3c0"), TcPr(`<w:vMerge/>`, P("")), Tc("r3c2"), Tc("r3c3"), Tc("r3c4")),
		TrPr(`<w:gridBefore w:val="1"/>`, Tc("r4c1"), Tc("r4c2"), Tc("r4c3"), Tc("r4c4")),
	}
	all := `<w:tblLook w:val="01E0" w:firstRow="1" w:lastRow="1" w:firstColumn="1" w:lastColumn="1" w:noHBand="0" w:noVBand="0"/>`
	for _, tt := range []struct {
		name    string
		corners bool
		band    int
		look    string
		rows    []string
		want    string
	}{
		{"corner cells over rows over columns", true, 1, all, plain(), `
			nw firstRow firstRow firstRow ne
			firstCol band1V band2V band1V lastCol
			firstCol band1V band2V band1V lastCol
			firstCol band1V band2V band1V lastCol
			sw lastRow lastRow lastRow se`},
		{"rows over columns", false, 1, all, plain(), `
			firstRow firstRow firstRow firstRow firstRow
			firstCol band1V band2V band1V lastCol
			firstCol band1V band2V band1V lastCol
			firstCol band1V band2V band1V lastCol
			lastRow lastRow lastRow lastRow lastRow`},
		{"bands of two", false, 2, `<w:tblLook w:val="0000" w:firstRow="0" w:lastRow="0" w:firstColumn="0" w:lastColumn="0" w:noHBand="0" w:noVBand="0"/>`, plain(), `
			band1V band1V band2V band2V band1V
			band1V band1V band2V band2V band1V
			band1V band1V band2V band2V band1V
			band1V band1V band2V band2V band1V
			band1V band1V band2V band2V band1V`},
		{"a look in its value only", false, 1, `<w:tblLook w:val="0020"/>`, plain(), `
			firstRow firstRow firstRow firstRow firstRow
			band1V band2V band1V band2V band1V
			band1V band2V band1V band2V band1V
			band1V band2V band1V band2V band1V
			band1V band2V band1V band2V band1V`},
		{"bands of rows after the first", false, 1, `<w:tblLook w:val="0420" w:firstRow="1" w:lastRow="0" w:firstColumn="0" w:lastColumn="0" w:noHBand="0" w:noVBand="1"/>`, plain(), `
			firstRow firstRow firstRow firstRow firstRow
			band1H band1H band1H band1H band1H
			band2H band2H band2H band2H band2H
			band1H band1H band1H band1H band1H
			band2H band2H band2H band2H band2H`},
		{"a corner cell needs both its parts", true, 1, `<w:tblLook w:val="0120" w:firstRow="1" w:lastRow="0" w:firstColumn="0" w:lastColumn="1" w:noHBand="0" w:noVBand="0"/>`, plain(), `
			firstRow firstRow firstRow firstRow ne
			band1V band2V band1V band2V lastCol
			band1V band2V band1V band2V lastCol
			band1V band2V band1V band2V lastCol
			band1V band2V band1V band2V lastCol`},
		{"without a look", true, 1, "", plain(), `
			nw firstRow firstRow firstRow firstRow
			firstCol band1H band1H band1H band1H
			firstCol band2H band2H band2H band2H
			firstCol band1H band1H band1H band1H
			firstCol band2H band2H band2H band2H`},
		// Word counts the cells of a row, those merged into a cell above too.
		{"merged cells in bands of columns", false, 1, `<w:tblLook w:val="02A0" w:firstRow="1" w:lastRow="0" w:firstColumn="1" w:lastColumn="0" w:noHBand="1" w:noVBand="0"/>`, merged, `
			firstRow firstRow firstRow firstRow firstRow
			firstCol band1V band2V band1V
			firstCol band1V band2V band1V band2V
			firstCol band2V band1V band2V
			none firstCol band1V band2V band1V`},
		{"merged cells in bands of rows", false, 1, `<w:tblLook w:val="04A0" w:firstRow="1" w:lastRow="0" w:firstColumn="1" w:lastColumn="0" w:noHBand="0" w:noVBand="1"/>`, merged, `
			firstRow firstRow firstRow firstRow firstRow
			firstCol band1H band1H band1H
			firstCol band2H band2H band2H band2H
			firstCol band1H band1H band1H
			none firstCol band2H band2H band2H`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in := table(`<w:tblStyle w:val="Parts"/>`+tt.look, []int{1800, 1800, 1800, 1800, 1800}, tt.rows...)
			doc := convert(t, docxtest.New().Styles(partsStyle(tt.corners, tt.band)).Body(in).Bytes())
			var want [][]string
			for _, line := range strings.Split(strings.TrimSpace(tt.want), "\n") {
				want = append(want, strings.Fields(line))
			}
			got := cellsShow(t, doc.HTML, "background-color", partNames)
			if !slices.EqualFunc(got, want, slices.Equal) {
				t.Errorf("got  %q\nwant %q\n%s", got, want, doc.HTML)
			}
		})
	}
}

// TestTableStyleLines checks the lines of the parts of a style: those on the
// sides of a part, and those between its cells.
func TestTableStyleLines(t *testing.T) {
	style := `<w:style w:type="table" w:styleId="Lines"><w:name w:val="Lines"/><w:tblPr><w:tblBorders>` + lines("top", "left", "bottom", "right", "insideH", "insideV") + `</w:tblBorders></w:tblPr>` +
		`<w:tblStylePr w:type="firstRow"><w:tcPr><w:tcBorders><w:bottom w:val="single" w:sz="24" w:space="0" w:color="FF0000"/><w:insideV w:val="nil"/></w:tcBorders></w:tcPr></w:tblStylePr>` +
		`<w:tblStylePr w:type="firstCol"><w:tcPr><w:tcBorders><w:right w:val="single" w:sz="24" w:space="0" w:color="00A000"/><w:insideH w:val="single" w:sz="24" w:space="0" w:color="0000FF"/></w:tcBorders></w:tcPr></w:tblStylePr></w:style>`
	var rows []string
	for r := range 4 {
		rows = append(rows, Tr(Tc(fmt.Sprint(r)), Tc("b"), Tc("c"), Tc("d")))
	}
	in := table(`<w:tblStyle w:val="Lines"/><w:tblLook w:val="06A0" w:firstRow="1" w:lastRow="0" w:firstColumn="1" w:lastColumn="0" w:noHBand="1" w:noVBand="1"/>`, []int{1800, 1800, 1800, 1800}, rows...)
	doc := convert(t, docxtest.New().Styles(style).Body(in).Bytes())
	names := map[string]string{"3pt solid #ff0000": "red", "3pt solid #00a000": "green", "3pt solid #0000ff": "blue", "0.5pt solid #000000": "black"}
	for property, want := range map[string][][]string{
		"border-bottom": {
			{"red", "red", "red", "red"},
			{"blue", "black", "black", "black"},
			{"blue", "black", "black", "black"},
			{"black", "black", "black", "black"}},
		"border-inline-end": {
			{"none", "none", "none", "black"},
			{"green", "black", "black", "black"},
			{"green", "black", "black", "black"},
			{"green", "black", "black", "black"}},
	} {
		if got := cellsShow(t, doc.HTML, property, names); !slices.EqualFunc(got, want, slices.Equal) {
			t.Errorf("%s: got  %q\nwant %q\n%s", property, got, want, doc.HTML)
		}
	}
}

// TestTableStyleText checks the text of a table style. It comes after every
// paragraph style, Normal too, and its bold cancels out with that of a
// paragraph or character style, as Word shows it. The rules for paragraphs in
// its cells are not for those of a table in a cell.
func TestTableStyleText(t *testing.T) {
	small := `<w:style w:type="table" w:styleId="Small"><w:name w:val="Small"/><w:pPr><w:spacing w:after="0"/></w:pPr><w:rPr><w:sz w:val="18"/></w:rPr>` +
		`<w:tblStylePr w:type="firstRow"><w:rPr><w:b/><w:sz w:val="28"/></w:rPr></w:tblStylePr></w:style>` +
		docxtest.Style("BoldPara", "Bold para", "Normal", "", `<w:b/>`) + docxtest.CharStyle("BoldChar", "Bold char", "", `<w:b/>`)
	inner := table("", []int{2000}, Tr(TcPr("", docxtest.PPr("", docxtest.RPr(`<w:sz w:val="18"/>`, "Inner")))))
	in := table(`<w:tblStyle w:val="Small"/><w:tblLook w:val="0620"/>`, []int{3000, 3000, 3000},
		Tr(Tc("Head"), TcPr("", docxtest.PStyle("BoldPara", "Para")), TcPr("", docxtest.PPr("", docxtest.RPr(`<w:rStyle w:val="BoldChar"/>`, "Char")))),
		Tr(TcPr("", P("Body"), P("More"), inner, P("")), TcPr("", docxtest.PStyle("BoldPara", "Para")), TcPr("", docxtest.PPr("", docxtest.RPr(`<w:rStyle w:val="BoldChar"/>`, "Char")))))
	for normal, want := range map[string][]string{
		"":                                  {"Head 14pt bold", "Para 14pt", "Char 14pt", "Body 9pt", "More 9pt", "Inner 9pt", "Para 9pt bold", "Char 9pt bold"},
		`<w:rPr><w:sz w:val="24"/></w:rPr>`: {"Head 12pt bold", "Para 12pt", "Char 12pt", "Body 12pt", "More 12pt", "Inner 9pt", "Para 12pt bold", "Char 12pt bold"},
	} {
		styles := `<w:docDefaults><w:rPrDefault><w:rPr><w:sz w:val="22"/></w:rPr></w:rPrDefault></w:docDefaults>` +
			`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/>` + normal + `</w:style>` + small
		doc := convert(t, docxtest.New().Styles(styles).Body(in).Bytes())
		root, err := parseHTML(doc.HTML)
		if err != nil {
			t.Fatal(err)
		}
		rules := rulesOf(t, root)
		var got []string
		var walk func(n *node, size string, bold bool)
		walk = func(n *node, size string, bold bool) {
			d := declared(rules, n)
			if v := d["font-size"]; v != "" {
				size = v
			}
			switch {
			case n.name == "strong":
				bold = true
			case d["font-weight"] != "":
				bold = d["font-weight"] == "bold"
			}
			if s := strings.TrimSpace(n.text); s != "" {
				if bold {
					s += " " + size + " bold"
				} else {
					s += " " + size
				}
				got = append(got, s)
			}
			for _, c := range n.children {
				walk(c, size, bold)
			}
		}
		for _, n := range root.children[0].children {
			if n.name == "body" {
				walk(n, "", false)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("Normal %q:\ngot  %q\nwant %q\n%s", normal, got, want, doc.HTML)
		}
	}
}
