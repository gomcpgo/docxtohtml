package docxtohtml_test

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomcpgo/docxtohtml/internal/docxtest"
)

var update = flag.Bool("update", false, "rewrite the files in testdata")

var (
	R     = docxtest.R
	RPr   = docxtest.RPr
	P     = docxtest.P
	PPr   = docxtest.PPr
	Para  = docxtest.Para
	Style = docxtest.Style
)

func pStyle(id string, content ...string) string {
	return PPr(`<w:pStyle w:val="`+id+`"/>`, content...)
}

func link(id string, content ...string) string {
	return `<w:hyperlink r:id="` + id + `">` + strings.Join(content, "") + `</w:hyperlink>`
}

func anchor(name string, content ...string) string {
	return `<w:hyperlink w:anchor="` + name + `">` + strings.Join(content, "") + `</w:hyperlink>`
}

func mark(name string) string {
	return `<w:bookmarkStart w:id="1" w:name="` + name + `"/><w:bookmarkEnd w:id="1"/>`
}

const (
	defaults  = `<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:eastAsia="SimSun" w:cs="Arial"/><w:sz w:val="22"/><w:szCs w:val="24"/><w:lang w:val="en-US" w:eastAsia="zh-CN" w:bidi="ar-SA"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="160" w:line="259" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>` + docxtest.NormalStyle
	hyperlink = `<w:rStyle w:val="Hyperlink"/>`
	page      = `<w:r><w:br w:type="page"/></w:r>`
)

func boxOf(space string) string {
	s := ""
	for _, side := range []string{"top", "left", "bottom", "right"} {
		s += `<w:` + side + ` w:val="single" w:sz="8" w:space="` + space + `" w:color="FF0000"/>`
	}
	return `<w:pBdr>` + s + `</w:pBdr>`
}

// item is a paragraph of a list that has a style.
func item(style string, num, level int, text string) string {
	return PPr(fmt.Sprintf(`<w:pStyle w:val="%s"/><w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%d"/></w:numPr>`, style, level, num), R(text))
}

// golden is documents with their HTML, in testdata. The files show that the
// output changed, not that it is right: read the difference after -update.
var golden = []struct {
	name string
	doc  func() *docxtest.Doc
}{
	{"styles", func() *docxtest.Doc {
		return docxtest.New().Styles(defaults+
			Style("H1", "heading 1", "Normal", `<w:keepNext/><w:spacing w:before="240" w:after="0"/><w:outlineLvl w:val="0"/>`, `<w:color w:val="2F5496"/><w:sz w:val="32"/>`)+
			Style("H2", "heading 2", "H1", `<w:spacing w:before="40"/><w:outlineLvl w:val="1"/>`, `<w:b/><w:sz w:val="26"/>`)+
			Style("Sub", "Section Head", "Normal", `<w:outlineLvl w:val="1"/>`, ``)+
			Style("BT", "Body Text", "Normal", `<w:jc w:val="both"/>`, `<w:b/>`)+
			Style("Tip", "Tip", "BT", ``, `<w:i/>`)+
			Style("Same", "Same As Normal", "Normal", ``, ``)+
			Style("Unused", "Unused", "Normal", ``, `<w:i/>`)+
			docxtest.CharStyle("Strong", "Strong", "", `<w:b/>`)).Body(
			pStyle("H1", R("First")), pStyle("H2", R("Second")), pStyle("Sub", R("A heading in a style of its own")),
			P("Plain."), pStyle("BT", R("Bold by its style, "), RPr(`<w:rStyle w:val="Strong"/>`, "and bold twice is not bold"), RPr(`<w:b w:val="0"/>`, ", nor is this.")),
			pStyle("Tip", R("A style whose name is taken.")), pStyle("Same", R("Looks like Normal.")),
			Para(R("Text with a "), RPr(`<w:rStyle w:val="Strong"/>`, "character style"), R(".")),
			PPr(`<w:outlineLvl w:val="2"/>`, R("A heading by its outline level")), PPr(`<w:outlineLvl w:val="7"/>`, R("Level eight")))
	}},
	{"characters", func() *docxtest.Doc {
		run := func(rPr, text string) string { return RPr(rPr, text) + R(" ") }
		return docxtest.New().Styles(defaults).Body(
			Para(run(`<w:b/>`, "bold"), run(`<w:i/>`, "italic"), run(`<w:b/><w:i/>`, "both"), run(`<w:strike/>`, "strike"), run(`<w:dstrike/>`, "double strike"),
				run(`<w:vertAlign w:val="superscript"/>`, "super"), run(`<w:vertAlign w:val="subscript"/>`, "sub"), run(`<w:position w:val="6"/>`, "raised")),
			Para(run(`<w:u w:val="single"/>`, "single"), run(`<w:u w:val="double"/>`, "double"), run(`<w:u w:val="wave" w:color="FF0000"/>`, "red wave"),
				run(`<w:u w:val="dashLongHeavy"/>`, "near enough"), run(`<w:u w:val="single"/><w:strike/>`, "both lines")),
			Para(run(`<w:smallCaps/>`, "small caps"), run(`<w:caps/>`, "caps"), run(`<w:spacing w:val="20"/>`, "spaced"), run(`<w:color w:val="00B050"/>`, "green"),
				run(`<w:sz w:val="31"/>`, "large"), run(`<w:rFonts w:ascii="Courier New" w:hAnsi="Courier New"/>`, "typed")),
			Para(run(`<w:highlight w:val="yellow"/>`, "marked"), run(`<w:highlight w:val="cyan"/>`, "in cyan"), run(`<w:shd w:val="clear" w:color="auto" w:fill="DDDDDD"/>`, "shaded")),
			Para(R("one "), RPr(`<w:b/>`, "two "), RPr(`<w:b/><w:i/>`, "three"), RPr(`<w:b/>`, " four"), R(" five")))
	}},
	{"paragraphs", func() *docxtest.Doc {
		const same = `<w:contextualSpacing/><w:spacing w:before="200" w:after="200"/>`
		return docxtest.New().Styles(defaults).Body(
			PPr(`<w:spacing w:before="100" w:beforeAutospacing="1" w:after="100" w:afterAutospacing="1"/>`, R("Automatic spacing at the start")),
			PPr(`<w:spacing w:before="100" w:beforeAutospacing="1"/>`, R("and further on")),
			PPr(`<w:jc w:val="center"/>`, R("Centred")), PPr(`<w:jc w:val="right"/>`, R("Right")), PPr(`<w:jc w:val="both"/>`, R("Justified")),
			PPr(`<w:ind w:left="720" w:right="360" w:firstLine="360"/>`, R("Indented")), PPr(`<w:ind w:left="720" w:hanging="360"/>`, R("Hanging")),
			PPr(`<w:spacing w:line="480" w:lineRule="auto"/>`, R("Double")), PPr(`<w:spacing w:line="300" w:lineRule="exact"/>`, R("Exactly 15")), PPr(`<w:spacing w:line="400" w:lineRule="atLeast"/>`, R("At least 20")),
			PPr(same, R("Contextual one")), PPr(same, R("Contextual two")),
			PPr(`<w:keepNext/><w:keepLines/><w:pageBreakBefore/><w:widowControl w:val="0"/>`, R("On a new page")),
			PPr(`<w:tabs><w:tab w:val="center" w:pos="4513"/><w:tab w:val="right" w:leader="dot" w:pos="9026"/></w:tabs>`, R("Tab"), `<w:r><w:tab/></w:r>`, R("stops")),
			P(""))
	}},
	{"boxes", func() *docxtest.Doc {
		const shade = `<w:shd w:val="clear" w:color="auto" w:fill="DDEEFF"/>`
		return docxtest.New().Styles(defaults).Body(
			PPr(boxOf("4"), R("One")), PPr(boxOf("4")+`<w:spacing w:before="400"/>`, R("Two")), PPr(boxOf("4"), R("Three")),
			P("Between."), PPr(shade, R("Shade one")), PPr(shade, R("Shade two")),
			PPr(shade+`<w:ind w:left="720"/>`, R("Another indent is another box")),
			PPr(`<w:pBdr><w:bottom w:val="double" w:sz="4" w:space="1" w:color="auto"/><w:between w:val="single" w:sz="4" w:space="2" w:color="auto"/></w:pBdr>`, R("Line below")))
	}},
	{"links", func() *docxtest.Doc {
		d := docxtest.New().Styles(defaults + docxtest.CharStyle("Hyperlink", "Hyperlink", "", `<w:color w:val="0563C1"/><w:u w:val="single"/>`))
		web, script := d.Link("https://example.com/?a=1&b=2"), d.Link("javascript:alert(1)")
		return d.Body(
			Para(mark("_Toc1"), mark("Start here"), R("Two bookmarks, and a "), link(web, RPr(hyperlink, "site")), R(", "), link(web, R("a plain link")), R(", "), link(script, RPr(hyperlink, "a script")), R(".")),
			Para(anchor("_Toc1", RPr(hyperlink, "up")), R(", "), anchor("later", RPr(hyperlink, "down")), R(", "), anchor("nowhere", RPr(hyperlink, "nowhere"))),
			Para(docxtest.Field(`HYPERLINK "mailto:a@example.com"`, RPr(hyperlink, "by field"))),
			Para(R("Text "), mark("later"), R("with a bookmark "), mark("_Hidden"), R("in it")))
	}},
	{"white-space", func() *docxtest.Doc {
		const br = `<w:r><w:br/></w:r>`
		return docxtest.New().Styles(defaults).Body(
			P("  two before, two  between, two after  "), Para(R("a "), R(" b")), Para(R("line "), br, R(" line")), Para(R("ends in a break"), br),
			P("no\u00A0break so\u00ADft <&>\""), P(""), Para(R("before"), page, R("after")), Para(page),
			Para(RPr(`<w:u w:val="single"/>`, "underlined to the end ")))
	}},
	{"right-to-left", func() *docxtest.Doc {
		const bidi = `<w:bidi/>`
		rtl := func(text string) string { return RPr(`<w:rtl/>`, text) }
		return docxtest.New().Styles(defaults).Body(
			PPr(bidi+`<w:jc w:val="left"/><w:ind w:left="720"/>`, rtl("\u0645\u0631\u062D\u0628\u0627 "), R("Word"), rtl(" \u0639\u0627\u0644\u0645")),
			PPr(bidi+`<w:jc w:val="right"/>`, rtl("\u0627\u0644\u0633\u0644\u0627\u0645"), rtl(" 123!")),
			PPr(bidi, RPr(`<w:rtl/><w:b/><w:bCs/><w:sz w:val="40"/>`, "\u0628\u0633\u0645")),
			Para(R("Left to right with "), rtl("\u0634\u0643\u0631\u0627!"), R(" inside")))
	}},
	{"languages", func() *docxtest.Doc {
		lang := func(l, text string) string { return RPr(`<w:lang w:val="`+l+`"/>`, text) }
		return docxtest.New().Styles(defaults).Core(`<dc:title>Tom &amp; "Jerry" &lt;1&gt;</dc:title><dc:creator>A. Writer</dc:creator><dcterms:created xsi:type="dcterms:W3CDTF">2026-01-05T10:00:00Z</dcterms:created>`).Body(
			P("The main language of the document is English."), Para(lang("en-GB", "Another country's English")),
			Para(lang("fr-FR", "Tout en "), lang("fr-CA", "fran\u00E7ais")), Para(R("A word of "), lang("de-DE", "Deutsch"), R(" in it")),
			P("\u6DF7\u5408 text"), Para(lang("x-none", "No language")))
	}},
	{"lists", func() *docxtest.Doc {
		ind := func(left, hanging int) string {
			return fmt.Sprintf(`<w:ind w:left="%d" w:hanging="%d"/>`, left, hanging)
		}
		lvl := func(level int, format, text, ind string, more ...string) string {
			return strings.Replace(docxtest.Lvl(level, 1, format, text, strings.Join(more, "")), `<w:lvlJc w:val="left"/>`, `<w:lvlJc w:val="left"/><w:pPr>`+ind+`</w:pPr>`, 1)
		}
		symbol := `<w:rPr><w:rFonts w:ascii="Symbol" w:hAnsi="Symbol"/></w:rPr></w:lvl>`
		bullets := strings.Replace(lvl(0, "bullet", "\uF0B7", ind(720, 360)), `</w:lvl>`, symbol, 1) + lvl(1, "bullet", "o", ind(1440, 360))
		tight := `<w:ind w:left="720"/><w:contextualSpacing/>`
		box := func(c string) string { return RPr(`<w:rFonts w:ascii="MS Gothic" w:hAnsi="MS Gothic"/>`, c) }
		return docxtest.New().Styles(defaults+Style("LP", "List Paragraph", "Normal", tight, ``)+
			Style("LB", "List Bullet", "Normal", `<w:numPr><w:numId w:val="1"/></w:numPr>`, ``)).
			Numbering(docxtest.AbstractNum(0, bullets)+
				docxtest.AbstractNum(1, lvl(0, "decimal", "%1.", ind(720, 360)), lvl(1, "lowerLetter", "%2.", ind(1440, 360)), lvl(2, "lowerRoman", "%3.", ind(2160, 360)))+
				docxtest.AbstractNum(2, lvl(0, "decimal", "%1.", ind(567, 567)), lvl(1, "decimal", "%1.%2", ind(1134, 567)), lvl(2, "lowerLetter", "(%3)", ind(1701, 567)))+
				docxtest.AbstractNum(3, lvl(0, "upperRoman", "Article %1.", `<w:ind w:left="0" w:firstLine="720"/>`))+
				docxtest.Num(1, 0, "")+docxtest.Num(2, 1, "")+docxtest.Num(3, 1, docxtest.StartOverride(0, 4))+docxtest.Num(4, 2, "")+docxtest.Num(5, 3, "")).Body(
			item("LP", 1, 0, "A bullet"), item("LP", 1, 1, "and one below"), item("LP", 1, 0, "The last"),
			P("Between."),
			item("LP", 2, 0, "One"), item("LP", 2, 1, "a"), pStyle("LP", R("More of one, and the list goes on")), item("LP", 2, 0, "Two"), item("LP", 3, 0, "Four"),
			item("LP", 4, 0, "Clause 1"), item("LP", 4, 1, "Clause 1.1"), P("A paragraph that is not in the list."), item("LP", 4, 1, "Clause 1.2"), item("LP", 4, 2, "Clause (a)"),
			PPr(`<w:numPr><w:ilvl w:val="0"/><w:numId w:val="4"/></w:numPr><w:ind w:left="1000" w:hanging="567"/>`, R("Clause 2, with an indent of its own")),
			docxtest.PNum(5, 0, "A number in the first line"), pStyle("LB", R("A bullet by its style")),
			pStyle("LP", box("\u2612"), R(" Done")), pStyle("LP", box("\u2610"), R(" To do")), pStyle("LP", R("\u2610 Yes \u2610 No")),
			PPr(`<w:pBdr><w:bottom w:val="single" w:sz="6" w:space="1" w:color="A6A6A6"/></w:pBdr>`))
	}},
	{"tables", func() *docxtest.Doc {
		cols := []int{3000, 3000, 3000}
		shade := `<w:shd w:val="clear" w:color="auto" w:fill="D9E2F3"/>`
		return docxtest.New().Styles(defaults+
			`<w:style w:type="table" w:default="1" w:styleId="TableNormal"><w:name w:val="Normal Table"/><w:tblPr><w:tblCellMar><w:top w:w="0" w:type="dxa"/><w:left w:w="108" w:type="dxa"/><w:bottom w:w="0" w:type="dxa"/><w:right w:w="108" w:type="dxa"/></w:tblCellMar></w:tblPr></w:style>`+
			`<w:style w:type="table" w:styleId="Grid"><w:name w:val="Table Grid"/><w:basedOn w:val="TableNormal"/><w:tblPr>`+grid+`</w:tblPr></w:style>`).
			Numbering(docxtest.AbstractNum(0, docxtest.Lvl(0, 1, "decimal", "%1.", ""))+docxtest.Num(1, 0, "")).Body(
			P("Before."),
			table(`<w:tblStyle w:val="Grid"/><w:tblW w:w="5000" w:type="pct"/>`, cols,
				TrPr(`<w:tblHeader/>`, TcPr(shade, P("Name")), TcPr(shade, P("Kind")), TcPr(shade, P("Notes"))),
				Tr(TcPr(`<w:vMerge w:val="restart"/><w:vAlign w:val="center"/>`, P("Merged down")), Tc("Plain"), TcPr("", docxtest.PNum(1, 0, "One"), docxtest.PNum(1, 0, "Two"))),
				Tr(TcPr(`<w:vMerge/>`, P("")), TcPr(`<w:gridSpan w:val="2"/>`, P("Merged across"))),
				TrPr(`<w:gridBefore w:val="1"/><w:trHeight w:val="600"/>`, TcPr("", table("", []int{1400, 1400}, Tr(Tc("In"), Tc("side"))), P("")), Tc("Tall"))),
			docxtest.PNum(1, 0, "Three, after the table"),
			table(`<w:tblW w:w="4000" w:type="dxa"/><w:jc w:val="center"/>`, cols[:1], Tr(Tc("Centred"))))
	}},
	{"numbered-styles", func() *docxtest.Doc {
		return docxtest.New().Styles(defaults+
			Style("H1", "heading 1", "Normal", `<w:keepNext/><w:numPr><w:numId w:val="1"/></w:numPr><w:outlineLvl w:val="0"/>`, `<w:b/><w:sz w:val="32"/>`)+
			Style("H2", "heading 2", "H1", `<w:numPr><w:ilvl w:val="1"/><w:numId w:val="1"/></w:numPr><w:outlineLvl w:val="1"/>`, `<w:sz w:val="26"/>`)).
			Numbering(docxtest.AbstractNum(0,
				`<w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:pStyle w:val="H1"/><w:lvlText w:val="%1."/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="567" w:hanging="567"/></w:pPr></w:lvl>`,
				`<w:lvl w:ilvl="1"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:pStyle w:val="H2"/><w:suff w:val="space"/><w:lvlText w:val="%1.%2"/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="0" w:firstLine="0"/></w:pPr></w:lvl>`,
				`<w:lvl w:ilvl="2"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:lvlText w:val="%1.%2.%3"/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="1134" w:hanging="850"/></w:pPr></w:lvl>`)+docxtest.Num(1, 0, "")).Body(
			pStyle("H1", R("Scope")), pStyle("H2", R("Who")), docxtest.PNum(1, 2, "A paragraph numbered by hand"), docxtest.PNum(1, 2, "And another"), P("Not numbered."),
			PPr(`<w:pStyle w:val="H1"/><w:numPr><w:numId w:val="0"/></w:numPr>`, R("A heading without a number")),
			pStyle("H1", R("Terms")), docxtest.PNum(1, 2, "No heading of level two above"))
	}},
	{"hostile", func() *docxtest.Doc {
		return docxtest.New().Styles(defaults+
			Style("E1", `</style><script>alert(1)</script>`, "Normal", ``, `<w:rFonts w:ascii="x&quot;;}&lt;/style&gt; url(a) expression(b)"/>`)+
			Style("E2", `*/ } body { display: none }`, "E1", ``, `<w:b/>`)+
			Style("E3", "\u4E2D\u6587", "Normal", ``, `<w:b/>`)+Style("E4", "list-3", "Normal", ``, `<w:i/>`)).
			Core(`<dc:title>&lt;/title&gt;&lt;script&gt;</dc:title><dc:creator>"&gt;&lt;img src=x onerror=alert(1)&gt;</dc:creator>`).Body(
			pStyle("E1", R("<script>alert(1)</script>")), pStyle("E2", R("&lt;")), pStyle("E3", R("No Latin letter")), pStyle("E4", R("Reserved")),
			Para(mark(`&quot;&gt;&lt;b`), R("Bookmark"), anchor(`&quot;&gt;&lt;b`, R("to it"))),
			Para(RPr(`<w:rFonts w:ascii="a'b\c" w:hAnsi="a'b\c"/><w:color w:val="red;x"/><w:u w:val="&quot;x"/>`, "Formatting")),
			Para(RPr(`<w:lang w:val="&quot;&gt;"/>`, "Language")))
	}},
}

func TestGolden(t *testing.T) {
	for _, tt := range golden {
		t.Run(tt.name, func(t *testing.T) {
			doc := convert(t, tt.doc().Bytes())
			got := doc.HTML
			for _, w := range doc.Warnings {
				got += "# " + w.Kind + ": " + w.Message + "\n"
			}
			file := filepath.Join("testdata", tt.name+".html")
			if *update {
				if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if want := strings.ReplaceAll(string(want), "\r\n", "\n"); got != want {
				t.Errorf("not the file in testdata; run with -update and read the difference\n%s", got)
			}
		})
	}
}
