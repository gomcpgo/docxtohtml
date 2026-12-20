package docxtohtml_test

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
)

// The elements, attributes and properties that the HTML may have. A name that
// is not here has to be added on purpose.
var (
	elements = strings.Fields(`html head meta title style body section header footer p h1 h2 h3 h4 h5 h6 div span strong em u s mark sup sub a br ul ol
		li input hr table colgroup col thead tbody tr td th img figure figcaption`)
	blocks = strings.Fields("p h1 h2 h3 h4 h5 h6 div ul ol hr table figure")
	// The elements of a table, with the one each stands in.
	tableParts = map[string]string{"colgroup": "table", "thead": "table", "tbody": "table", "col": "colgroup", "tr": "thead tbody", "td": "tr", "th": "tr"}
	attributes = strings.Fields(`lang dir charset name content id class style href data-part data-word-margin-top
		data-word-margin-bottom data-word-contextual-spacing data-word-line-height data-word-widow-control
		data-word-border-between data-word-tabs data-word-outline-level data-word-position data-word-underline data-word-float
		start type data-continue data-no-number checked colspan rowspan hidden data-page data-field src alt data-word-crop`)
	properties = strings.Fields(`font-family font-size font-weight font-style font-variant text-transform color
		letter-spacing text-decoration background-color text-align margin-top margin-bottom margin-inline-start
		margin-inline-end text-indent line-height border border-top border-bottom border-inline-start
		border-inline-end padding padding-top padding-bottom padding-inline-start padding-inline-end break-before
		break-after break-inside --name --word-based-on --word-margin-top --word-margin-bottom
		--word-contextual-spacing --word-line-height --word-widow-control --word-border-between --word-tabs
		--word-outline-level --number width height margin-inline vertical-align`)
	// Those of the rules of pages.
	pageProperties = strings.Fields(`size margin margin-top margin-right margin-bottom margin-left --header-distance --footer-distance`)
	pageLine       = regexp.MustCompile(`^@page(?: ([a-z][a-z0-9-]*))? \{ (?:(.+) )?\}$`)
	mediaName      = regexp.MustCompile(`^media/image[0-9]+[.][a-z]+$`)
	sectionLine    = regexp.MustCompile(`^section[.]([a-z][a-z0-9-]*) \{ page: ([a-z][a-z0-9-]*) \}$`)
	// Those of the rules for lists and numbers.
	listProperties = append(strings.Fields(`--levels list-style list-style-type margin counter-reset counter-increment counter-set
		content position inset-inline-start`), properties...)

	// A selector is an element, a class or both, and maybe an element in it;
	// or the cells of the rows of a class of tables, or paragraphs in them.
	selector = `(?:table[.][a-z][a-z0-9-]* > (?:[*]|tbody) > tr(?::nth-child\((?:odd|even)\))? > t[dh](?: > p)?|[a-z0-9]*(?:[.][a-z][a-z0-9-]*)?(?: [a-z][a-z0-9]*)?)`
	ruleLine = regexp.MustCompile(`^(` + selector + `(?:, ` + selector + `)*) \{ (.+) \}$`)
	listLine = regexp.MustCompile(`^([a-z][a-z0-9.:()="\[\], >-]*|\.[a-z0-9-]+(?:::before)?) \{ (.+) \}$`)
	// A value has plain words, numbers, colours, and strings in which
	// everything that could end them is an escape.
	cssValue = regexp.MustCompile(`^(?:[a-zA-Z0-9#.,% +-]|counter\([a-z0-9-]+(?:, [a-z-]+)?\)|"(?:[^"\\<>;{}]|\\[0-9a-f]+ )*"|'(?:[^'\\<>;{}]|\\[0-9a-f]+ )*')+$`)
)

// verify checks that a file has only what it may have, that its elements are
// nested as HTML wants them, and that its links and classes lead somewhere.
func verify(html string) error {
	const start = "<!DOCTYPE html>\n"
	if !strings.HasPrefix(html, start) {
		return errors.New("no doctype")
	}
	d := xml.NewDecoder(strings.NewReader(html[len(start):]))
	d.Strict, d.AutoClose, d.Entity = false, []string{"meta", "br", "input", "hr", "col", "img"}, map[string]string{"nbsp": "\u00A0", "emsp": "\u2003", "shy": "\u00AD"}
	ids, classes, rules, pages := map[string]bool{}, map[string]bool{}, map[string]bool{"page-break": true}, map[string]bool{}
	part := ""
	var open, targets []string
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			if !slices.Contains(elements, name) {
				return fmt.Errorf("element %s", name)
			}
			parent := ""
			if len(open) > 0 {
				parent = open[len(open)-1]
			}
			inCell := parent == "td" || parent == "th"
			inPage := slices.Contains([]string{"body", "section", "header", "footer"}, parent)
			if name == "section" && parent != "body" || (name == "header" || name == "footer") && parent != "body" && parent != "section" ||
				slices.Contains(blocks, name) && !inPage && !inCell && (parent != "li" || name == "div" || name == "hr") {
				return fmt.Errorf("%s inside %v", name, open)
			}
			if in, ok := tableParts[name]; ok && !slices.Contains(strings.Fields(in), parent) {
				return fmt.Errorf("%s inside %v", name, open)
			}
			if name == "figure" && parent != "body" && parent != "section" || (name == "figcaption") != (parent == "figure" && name != "img") {
				return fmt.Errorf("%s inside %v", name, open)
			}
			if (name == "li") != (parent == "ul" || parent == "ol") {
				return fmt.Errorf("%s inside %v", name, open)
			}
			if !slices.Contains([]string{"span", "ul", "ol", "li", "table", "tbody", "thead", "tr", "td", "th", "colgroup"}, name) && slices.Contains(open, name) {
				return fmt.Errorf("%s inside itself: %v", name, open)
			}
			open = append(open, name)
			for _, a := range t.Attr {
				key := a.Name.Local
				if !slices.Contains(attributes, key) {
					return fmt.Errorf("attribute %s", key)
				}
				switch key {
				case "id":
					if a.Value == "" || ids[a.Value] || strings.ContainsAny(a.Value, " \t\n") {
						return fmt.Errorf("id %q", a.Value)
					}
					ids[a.Value] = true
				case "class":
					classes[a.Value] = true
				case "href":
					targets = append(targets, a.Value)
				case "src":
					if !mediaName.MatchString(a.Value) {
						return fmt.Errorf("src %q", a.Value)
					}
				case "data-part":
					part = a.Value
				case "style":
					if err := declarations(a.Value, properties); err != nil {
						return err
					}
				}
			}
		case xml.EndElement:
			if len(open) == 0 || open[len(open)-1] != t.Name.Local {
				return fmt.Errorf("</%s> ends %v", t.Name.Local, open)
			}
			open = open[:len(open)-1]
		case xml.CharData:
			if n := len(open); n > 0 && open[n-1] == "style" {
				for _, line := range strings.Split(strings.TrimSpace(string(t)), "\n") {
					if part == "page" {
						if m := pageLine.FindStringSubmatch(line); m != nil {
							pages[m[1]] = true
							if m[2] == "" && m[1] == "" {
								return fmt.Errorf("rule %s", line)
							}
							if err := declarations(m[2], pageProperties); m[2] != "" && err != nil {
								return fmt.Errorf("%w in %s", err, line)
							}
							continue
						}
						if m := sectionLine.FindStringSubmatch(line); m != nil {
							if m[1] != m[2] || !pages[m[1]] {
								return fmt.Errorf("rule %s", line)
							}
							rules[m[1]] = true
							continue
						}
					}
					m, allowed := ruleLine.FindStringSubmatch(line), properties
					if part == "lists" {
						m, allowed = listLine.FindStringSubmatch(line), listProperties
					} else if strings.HasPrefix(line, "hr {") {
						allowed = append(allowed, "margin")
					} else if strings.HasPrefix(line, "table {") {
						allowed = append(allowed, "border-collapse")
					}
					if m == nil {
						return fmt.Errorf("rule %s", line)
					}
					for _, c := range regexp.MustCompile(`\.([a-z0-9-]+)`).FindAllStringSubmatch(m[1], -1) {
						rules[c[1]] = true
					}
					if err := declarations(m[2], allowed); err != nil {
						return fmt.Errorf("%w in %s", err, line)
					}
				}
			}
		case xml.Comment, xml.ProcInst, xml.Directive:
			return fmt.Errorf("markup %v", t)
		}
	}
	if len(open) > 0 {
		return fmt.Errorf("not closed: %v", open)
	}
	for c := range classes {
		if !rules[c] {
			return fmt.Errorf("no rule for the class %s", c)
		}
	}
	for _, href := range targets {
		if id, ok := strings.CutPrefix(href, "#"); ok {
			if !ids[id] {
				return fmt.Errorf("link to %s, which is not there", href)
			}
			continue
		}
		scheme, _, _ := strings.Cut(strings.ToLower(href), ":")
		if !slices.Contains([]string{"http", "https", "mailto", "tel"}, scheme) {
			return fmt.Errorf("link to %s", href)
		}
	}
	return nil
}

func declarations(s string, allowed []string) error {
	seen := map[string]bool{}
	for _, d := range strings.Split(s, "; ") {
		name, value, ok := strings.Cut(d, ": ")
		if !ok || !slices.Contains(allowed, name) || seen[name] {
			return fmt.Errorf("declaration %q", d)
		}
		seen[name] = true
		if !cssValue.MatchString(value) {
			return fmt.Errorf("value %q", d)
		}
	}
	return nil
}
