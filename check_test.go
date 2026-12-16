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
	elements   = strings.Fields("html head meta title style body p h1 h2 h3 h4 h5 h6 div span strong em u s mark sup sub a br")
	blocks     = strings.Fields("p h1 h2 h3 h4 h5 h6 div")
	attributes = strings.Fields(`lang dir charset name content id class style href data-part data-word-margin-top
		data-word-margin-bottom data-word-contextual-spacing data-word-line-height data-word-widow-control
		data-word-border-between data-word-tabs data-word-outline-level data-word-position data-word-underline`)
	properties = strings.Fields(`font-family font-size font-weight font-style font-variant text-transform color
		letter-spacing text-decoration background-color text-align margin-top margin-bottom margin-inline-start
		margin-inline-end text-indent line-height border border-top border-bottom border-inline-start
		border-inline-end padding padding-top padding-bottom padding-inline-start padding-inline-end break-before
		break-after break-inside --name --word-based-on --word-margin-top --word-margin-bottom
		--word-contextual-spacing --word-line-height --word-widow-control --word-border-between --word-tabs
		--word-outline-level`)

	ruleLine = regexp.MustCompile(`^((?:[.]?[a-z][a-z0-9-]*)(?:, h[1-6])*) \{ (.+) \}$`)
	// A value has plain words, numbers, colours, and strings in which
	// everything that could end them is an escape.
	cssValue = regexp.MustCompile(`^(?:[a-zA-Z0-9#., +-]|"(?:[^"\\<>;{}]|\\[0-9a-f]+ )*"|'(?:[^'\\<>;{}]|\\[0-9a-f]+ )*')+$`)
)

// verify checks that a file has only what it may have, that its elements are
// nested as HTML wants them, and that its links and classes lead somewhere.
func verify(html string) error {
	const start = "<!DOCTYPE html>\n"
	if !strings.HasPrefix(html, start) {
		return errors.New("no doctype")
	}
	d := xml.NewDecoder(strings.NewReader(html[len(start):]))
	d.Strict, d.AutoClose, d.Entity = false, []string{"meta", "br"}, map[string]string{"nbsp": "\u00A0", "emsp": "\u2003", "shy": "\u00AD"}
	ids, classes, rules := map[string]bool{}, map[string]bool{}, map[string]bool{"page-break": true}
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
			if slices.Contains(blocks, name) && (len(open) == 0 || open[len(open)-1] != "body") {
				return fmt.Errorf("%s inside %v", name, open)
			}
			if name != "span" && slices.Contains(open, name) {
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
				case "style":
					if err := declarations(a.Value); err != nil {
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
					m := ruleLine.FindStringSubmatch(line)
					if m == nil {
						return fmt.Errorf("rule %s", line)
					}
					rules[strings.TrimPrefix(m[1], ".")] = true
					if err := declarations(m[2]); err != nil {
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

func declarations(s string) error {
	seen := map[string]bool{}
	for _, d := range strings.Split(s, "; ") {
		name, value, ok := strings.Cut(d, ": ")
		if !ok || !slices.Contains(properties, name) || seen[name] {
			return fmt.Errorf("declaration %q", d)
		}
		seen[name] = true
		if !cssValue.MatchString(value) {
			return fmt.Errorf("value %q", d)
		}
	}
	return nil
}
