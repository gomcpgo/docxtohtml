package docxtohtml_test

import (
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gomcpgo/docxtohtml/internal/docxtest"
)

// A small browser for the rules that count: it reads the rules and the
// elements of a file, and works out the number of every list item, heading
// and paragraph as CSS says.

type node struct {
	name     string
	attrs    map[string]string
	parent   *node
	children []*node
	text     string // of a text node
}

type cssRule struct {
	parts  []string // compound selectors, with ">" before one that is a child
	before bool
	weight int
	decls  map[string]string
}

var compound = regexp.MustCompile(`^([a-z][a-z0-9]*|\*)?((?:\.[a-z0-9-]+)*)((?:\[[^\]]+\]|:not\(\[[^\]]+\]\)|:where\(:not\(\[[^\]]+\]\)\)|:nth-child\((?:odd|even)\))*)$`)

func parseRules(css string) ([]cssRule, error) {
	var out []cssRule
	for _, line := range strings.Split(strings.TrimSpace(css), "\n") {
		if line == "" || strings.HasPrefix(line, "@page") {
			continue
		}
		selectors, rest, ok := strings.Cut(line, " { ")
		if !ok {
			return nil, fmt.Errorf("rule %s", line)
		}
		decls := map[string]string{}
		// A semicolon in a string is an escape, so this is safe.
		for _, d := range strings.Split(strings.TrimSuffix(rest, " }"), "; ") {
			name, value, _ := strings.Cut(d, ": ")
			decls[name] = value
		}
		for _, sel := range strings.Split(selectors, ", ") {
			r := cssRule{decls: decls}
			sel, r.before = strings.CutSuffix(sel, "::before")
			for _, p := range strings.Fields(sel) {
				if p == ">" {
					r.parts = append(r.parts, p)
					continue
				}
				m := compound.FindStringSubmatch(p)
				if m == nil {
					return nil, fmt.Errorf("selector %s", sel)
				}
				if m[1] != "" && m[1] != "*" {
					r.weight++
				}
				r.weight += 100 * (strings.Count(m[2], ".") + strings.Count(strings.ReplaceAll(m[3], ":where(:not([type]))", ""), "[") + strings.Count(m[3], ":nth-child"))
				r.parts = append(r.parts, p)
			}
			out = append(out, r)
		}
	}
	return out, nil
}

func (n *node) is(part string) bool {
	m := compound.FindStringSubmatch(part)
	if m[1] != "" && m[1] != "*" && m[1] != n.name {
		return false
	}
	if odd := strings.Contains(m[3], ":nth-child(odd)"); odd || strings.Contains(m[3], ":nth-child(even)") {
		at := 0
		for _, c := range n.parent.children {
			if c.name != "" {
				at++
			}
			if c == n {
				break
			}
		}
		if at%2 == 1 != odd {
			return false
		}
	}
	for _, c := range strings.Split(m[2], ".")[1:] {
		if n.attrs["class"] != c {
			return false
		}
	}
	for _, a := range regexp.MustCompile(`(:not\()?\[([a-z-]+)(?:="([^"]*)")?\]`).FindAllStringSubmatch(m[3], -1) {
		v, has := n.attrs[a[2]]
		if a[3] != "" {
			has = has && v == a[3]
		}
		if has == (a[1] != "") {
			return false
		}
	}
	return true
}

func (r *cssRule) matches(n *node, i int) bool {
	if !n.is(r.parts[i]) {
		return false
	}
	if i == 0 {
		return true
	}
	if r.parts[i-1] == ">" {
		return n.parent != nil && r.matches(n.parent, i-2)
	}
	for p := n.parent; p != nil; p = p.parent {
		if r.matches(p, i-1) {
			return true
		}
	}
	return false
}

func styleOf(rules []cssRule, n *node, before bool) map[string]string {
	out, weight := map[string]string{}, map[string]int{}
	for i := range rules {
		r := &rules[i]
		if r.before != before || !r.matches(n, len(r.parts)-1) {
			continue
		}
		for name, v := range r.decls {
			if r.weight >= weight[name] {
				out[name], weight[name] = v, r.weight
			}
		}
	}
	return out
}

type cssCounter struct {
	scope *node
	value int
}

func formatNumber(n int, kind string) string {
	switch kind {
	case "", "decimal":
		return strconv.Itoa(n)
	case "decimal-leading-zero":
		return fmt.Sprintf("%02d", n)
	case "lower-greek":
		if n < 1 {
			return strconv.Itoa(n)
		}
		letters := []rune("αβγδεζηθικλμνξοπρστυφχψω")
		s := ""
		for ; n > 0; n = (n - 1) / len(letters) {
			s = string(letters[(n-1)%len(letters)]) + s
		}
		return s
	case "lower-alpha", "upper-alpha":
		s := ""
		for ; n > 0; n = (n - 1) / 26 {
			s = string(rune('a'+(n-1)%26)) + s
		}
		if kind == "upper-alpha" {
			s = strings.ToUpper(s)
		}
		return s
	case "lower-roman", "upper-roman":
		s := ""
		for _, r := range []struct {
			n int
			s string
		}{{1000, "m"}, {900, "cm"}, {500, "d"}, {400, "cd"}, {100, "c"}, {90, "xc"}, {50, "l"}, {40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}} {
			for ; n >= r.n; n -= r.n {
				s += r.s
			}
		}
		if kind == "upper-roman" {
			s = strings.ToUpper(s)
		}
		return s
	}
	return "?" + kind
}

func parseHTML(html string) (*node, error) {
	d := xml.NewDecoder(strings.NewReader(html[strings.Index(html, "<html"):]))
	d.Strict, d.AutoClose, d.Entity = false, []string{"meta", "br", "input", "hr"}, map[string]string{"nbsp": "\u00A0", "emsp": "\u2003", "shy": "\u00AD"}
	root := &node{}
	at := root
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return root, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &node{name: t.Name.Local, parent: at, attrs: map[string]string{}}
			for _, a := range t.Attr {
				n.attrs[a.Name.Local] = a.Value
				// An attribute without a value has its name for one here.
				if a.Value == a.Name.Local {
					n.attrs[a.Name.Local] = ""
				}
			}
			at.children = append(at.children, n)
			at = n
		case xml.EndElement:
			at = at.parent
		case xml.CharData:
			at.children = append(at.children, &node{text: string(t), parent: at})
		}
	}
}

func (n *node) content() string {
	s := n.text
	if n.name == "input" {
		s = "\u2610"
		if _, ok := n.attrs["checked"]; ok {
			s = "\u2612"
		}
	}
	for _, c := range n.children {
		s += c.content()
	}
	return s
}

var contentPart = regexp.MustCompile(`"((?:[^"\\]|\\[0-9a-f]+ )*)"|counter\(([a-z0-9-]+)(?:, ([a-z-]+))?\)`)

// shown returns the text of every paragraph with the number that a browser
// shows in front of it.
func shown(html string) ([]string, error) {
	root, err := parseHTML(html)
	if err != nil {
		return nil, err
	}
	var css strings.Builder
	var body *node
	var find func(*node)
	find = func(n *node) {
		if n.name == "style" {
			css.WriteString(strings.TrimSpace(n.content()) + "\n")
		}
		if n.name == "body" {
			body = n
		}
		for _, c := range n.children {
			find(c)
		}
	}
	find(root)
	rules, err := parseRules(css.String())
	if err != nil {
		return nil, err
	}

	counters := map[string][]cssCounter{}
	live := func(name string, n *node) []cssCounter {
		s := counters[name]
		for len(s) > 0 {
			in := false
			for p := n; p != nil; p = p.parent {
				in = in || p == s[len(s)-1].scope
			}
			if in {
				break
			}
			s = s[:len(s)-1]
		}
		counters[name] = s
		return s
	}
	innermost := func(name string, n *node) *cssCounter {
		s := live(name, n)
		if len(s) == 0 {
			s = append(s, cssCounter{scope: n.parent})
			counters[name] = s
		}
		return &s[len(s)-1]
	}
	ops := func(value string, def int, f func(string, int)) {
		words := strings.Fields(value)
		for i := 0; i < len(words) && words[0] != "none"; i++ {
			v := def
			if i+1 < len(words) {
				if n, err := strconv.Atoi(words[i+1]); err == nil {
					v = n
					f(words[i], v)
					i++
					continue
				}
			}
			f(words[i], v)
		}
	}

	var out []string
	label := "" // of an item, for its first paragraph
	var walk func(n *node)
	walk = func(n *node) {
		st := styleOf(rules, n, false)
		ops(st["counter-reset"], 0, func(name string, v int) {
			s := live(name, n)
			if len(s) > 0 && s[len(s)-1].scope == n.parent {
				s = s[:len(s)-1]
			}
			counters[name] = append(s, cssCounter{n.parent, v})
		})
		if n.name == "ol" || n.name == "ul" {
			start := 1
			if s, err := strconv.Atoi(n.attrs["start"]); err == nil {
				start = s
			}
			counters["list-item"] = append(live("list-item", n), cssCounter{n, start - 1})
		}
		step := st["counter-increment"]
		if n.name == "li" && !strings.Contains(step, "list-item") {
			step += " list-item 1"
			step = strings.TrimPrefix(step, "none")
		}
		ops(step, 1, func(name string, v int) { innermost(name, n).value += v })
		ops(st["counter-set"], 0, func(name string, v int) { innermost(name, n).value = v })

		shows := ""
		for _, m := range contentPart.FindAllStringSubmatch(styleOf(rules, n, true)["content"], -1) {
			if m[2] != "" {
				shows += formatNumber(innermost(m[2], n).value, m[3])
				continue
			}
			shows += regexp.MustCompile(`\\[0-9a-f]+ `).ReplaceAllStringFunc(m[1], func(s string) string {
				c, _ := strconv.ParseUint(strings.TrimSpace(s[1:]), 16, 32)
				return string(rune(c))
			})
		}
		if n.name == "li" && st["list-style"] != "none" && styleOf(rules, n.parent, false)["list-style"] != "none" {
			if n.parent.name == "ul" {
				shows = "\u2022"
			} else {
				kind := map[string]string{"a": "lower-alpha", "A": "upper-alpha", "i": "lower-roman", "I": "upper-roman"}[n.parent.attrs["type"]]
				if kind == "" {
					kind = styleOf(rules, n.parent, false)["list-style-type"]
				}
				shows = formatNumber(innermost("list-item", n).value, kind) + "."
			}
		}
		if n.name == "li" {
			label = shows
		}
		if n.name == "p" || len(n.name) == 2 && n.name[0] == 'h' && n.name != "hr" {
			if label != "" {
				shows, label = label, ""
			}
			text := strings.Join(strings.Fields(strings.NewReplacer("\u2003", " ", "\u00A0", " ").Replace(shows+" "+n.content())), " ")
			out = append(out, text)
			return
		}
		for _, c := range n.children {
			if c.name != "" {
				walk(c)
			}
		}
	}
	// Carrying on without a class needs help, as in an editor.
	continueLists(body)
	walk(body)
	return out, nil
}

// continueLists gives the lists that go on from the one before them, and
// have no class, the number to start from. The last number is that of the
// list before at the same depth.
func continueLists(body *node) {
	last := map[int]int{}
	var walk func(n *node, depth int, plain bool)
	walk = func(n *node, depth int, plain bool) {
		if n.name == "ol" || n.name == "ul" {
			if depth == 0 {
				plain = n.attrs["class"] == ""
			}
			if n.name == "ol" && plain {
				start := 1
				if s, err := strconv.Atoi(n.attrs["start"]); err == nil {
					start = s
				}
				if _, ok := n.attrs["data-continue"]; ok {
					start = last[depth] + 1
					n.attrs["start"] = strconv.Itoa(start)
				}
				count := 0
				for _, c := range n.children {
					if _, no := c.attrs["data-no-number"]; c.name == "li" && !no {
						count++
					}
				}
				defer func(depth int) { last[depth] = start - 1 + count }(depth)
			}
			depth++
		}
		for _, c := range n.children {
			if c.name != "" {
				walk(c, depth, plain)
			}
		}
	}
	walk(body, 0, false)
}

func TestNumberFormatChoices(t *testing.T) {
	for _, tt := range []struct{ requires, format, want string }{
		{"word", "a", "c."}, {"word", "A", "C."}, {"word", "i", "iii."}, {"word", "I", "III."},
		{"word", "1", "3."}, {"word w15", "a", "03."}, {"unbound", "I", "03."}, {"word", "unknown", "03."},
	} {
		level := `<w:lvl w:ilvl="0"><w:start w:val="3"/><mc:AlternateContent>` +
			`<mc:Choice xmlns:word="http://schemas.microsoft.com/office/word/2010/wordml" Requires="` + tt.requires + `">` +
			`<w:numFmt w:val="custom" w:format="` + tt.format + `"/></mc:Choice>` +
			`<mc:Fallback><w:numFmt w:val="decimalZero"/></mc:Fallback></mc:AlternateContent><w:lvlText w:val="%1."/></w:lvl>`
		doc := docxtest.New().Numbering(docxtest.AbstractNum(0, level) + docxtest.Num(1, 0, "")).
			Body(docxtest.PNum(1, 0, "Item"))
		got, err := shown(convert(t, doc.Bytes()).HTML)
		if err != nil || !slices.Equal(got, []string{tt.want + " Item"}) {
			t.Errorf("Requires=%q, format=%q: got %q, %v; want %q", tt.requires, tt.format, got, err, tt.want+" Item")
		}
	}
}

// TestNumbers compares what a browser shows with what Word does, for the
// documents about numbering. Their text has the numbers of Word.
func TestNumbers(t *testing.T) {
	for _, f := range docxtest.Fixtures() {
		if !strings.HasPrefix(f.Name, "list") && f.Name != "headings-numbered" && f.Name != "hidden-mark" {
			continue
		}
		t.Run(f.Name, func(t *testing.T) {
			doc := convert(t, f.Doc().Bytes())
			if f.Name == "list-custom" && !strings.Contains(doc.HTML, "lower-greek") {
				t.Error("the Greek list has no lower-greek counter")
			}
			got, err := shown(doc.HTML)
			if err != nil {
				t.Fatal(err)
			}
			want := strings.Split(f.Text, "\n")
			if f.Name == "list-bullets" {
				want = []string{"\u2022 Apples", "o Bramley", "\u25AA for cooking", "\u2022 Pears"}
			}
			if !slices.Equal(got, want) {
				t.Errorf("got  %q\nwant %q\n%s", got, want, doc.HTML)
			}
		})
	}
}

// TestBrackets checks a number with brackets one after another.
func TestBrackets(t *testing.T) {
	numbering := docxtest.AbstractNum(0, docxtest.Lvl(0, 1, "decimal", "((%1))", "")) + docxtest.Num(1, 0, "")
	doc := convert(t, docxtest.New().Numbering(numbering).Body(docxtest.PNum(1, 0, "a")).Bytes())
	got, err := shown(doc.HTML)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"((1)) a"}; !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q\n%s", got, want, doc.HTML)
	}
}
