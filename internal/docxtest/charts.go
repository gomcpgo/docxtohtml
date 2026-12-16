package docxtest

import "fmt"

const (
	nsC       = "http://schemas.openxmlformats.org/drawingml/2006/chart"
	strictC   = "http://purl.oclc.org/ooxml/drawingml/chart"
	nsDgm     = "http://schemas.openxmlformats.org/drawingml/2006/diagram"
	strictDgm = "http://purl.oclc.org/ooxml/drawingml/diagram"
	ctChart   = "application/vnd.openxmlformats-officedocument.drawingml.chart+xml"
)

// ChartTitle returns a c:title holding text, for a chart or an axis.
func ChartTitle(text string) string {
	return `<c:title><c:tx><c:rich><a:bodyPr/><a:p><a:r><a:t>` + Esc(text) + `</a:t></a:r></a:p></c:rich></c:tx><c:overlay val="0"/></c:title>`
}

// BarChart returns the content of a c:chartSpace: a column chart of one
// series, Sales, with two points, North 10 and South 20, whose value axis is
// titled Units. title is the chart's own c:title, or "" for none.
func BarChart(title string) string {
	return `<c:chart>` + title + `<c:autoTitleDeleted val="` + map[bool]string{true: "0", false: "1"}[title != ""] + `"/><c:plotArea><c:layout/>` +
		`<c:barChart><c:barDir val="col"/><c:grouping val="clustered"/><c:varyColors val="0"/>` +
		`<c:ser><c:idx val="0"/><c:order val="0"/><c:tx><c:v>Sales</c:v></c:tx>` +
		`<c:cat><c:strLit><c:ptCount val="2"/><c:pt idx="0"><c:v>North</c:v></c:pt><c:pt idx="1"><c:v>South</c:v></c:pt></c:strLit></c:cat>` +
		`<c:val><c:numLit><c:ptCount val="2"/><c:pt idx="0"><c:v>10</c:v></c:pt><c:pt idx="1"><c:v>20</c:v></c:pt></c:numLit></c:val></c:ser>` +
		`<c:axId val="1"/><c:axId val="2"/></c:barChart>` +
		`<c:catAx><c:axId val="1"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="0"/><c:axPos val="b"/><c:crossAx val="2"/></c:catAx>` +
		`<c:valAx><c:axId val="2"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="0"/><c:axPos val="l"/>` + ChartTitle("Units") + `<c:crossAx val="1"/></c:valAx>` +
		`</c:plotArea><c:plotVisOnly val="1"/></c:chart>`
}

// Chart adds a chart part whose c:chartSpace holds inner, such as BarChart
// returns, and returns its relationship ID, for ChartRun.
func (d *Doc) Chart(inner string) string {
	c, a, r := nsC, nsA, nsR
	if d.strict {
		c, a, r = strictC, strictA, strictR
	}
	name := fmt.Sprintf("charts/chart%d.xml", d.count("word/charts/chart")+1)
	data := xmlDecl + `<c:chartSpace xmlns:c="` + c + `" xmlns:a="` + a + `" xmlns:r="` + r + `">` + inner + `</c:chartSpace>`
	d.parts = append(d.parts, part{"word/" + name, ctChart, []byte(data)})
	return d.addRel(d.relType("chart"), name, false)
}

// drawing returns a run holding an inline drawing: a graphicData of the
// given kind with content in it. title is the drawing's own title
// (wp:docPr), or "".
func (d *Doc) drawing(id int, title, uri, content string) string {
	attr := ""
	if title != "" {
		attr = ` title="` + Esc(title) + `"`
	}
	return `<w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="4572000" cy="2743200"/>` +
		fmt.Sprintf(`<wp:docPr id="%d" name="Drawing %d"%s/>`, id, id, attr) +
		`<a:graphic><a:graphicData uri="` + uri + `">` + content + `</a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`
}

// ChartRun returns a run that shows the chart with the given relationship
// ID, from Chart. id numbers the drawing, which must be unique in the
// document, and title is the drawing's own title, or "".
func (d *Doc) ChartRun(id int, rel, title string) string {
	c := nsC
	if d.strict {
		c = strictC
	}
	return d.drawing(id, title, c, `<c:chart xmlns:c="`+c+`" r:id="`+rel+`"/>`)
}

// SmartArt returns a run that shows a SmartArt diagram. Its parts are not
// written: the relationships it names lead nowhere, so Word shows nothing in
// its place. id and title are as for ChartRun.
func (d *Doc) SmartArt(id int, title string) string {
	dgm := nsDgm
	if d.strict {
		dgm = strictDgm
	}
	return d.drawing(id, title, dgm, `<dgm:relIds xmlns:dgm="`+dgm+`" r:dm="rIdNone1" r:lo="rIdNone2" r:qs="rIdNone3" r:cs="rIdNone4"/>`)
}
