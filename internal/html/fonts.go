package html

import (
	"slices"
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/wml"
)

// known is what we know of the fonts that documents use most.
type known struct {
	open string // an open font of the same widths, or ""
	kind string // the general kind, as CSS names it
	line float64
}

// fonts gives for each font, by its name in lower case, the height of a line
// that Word sets single-spaced, as a multiple of the font's size. It is the
// ascent, the descent and the gap between lines that the font states in its
// OS/2 and hhea tables, the way Windows adds them up.
var fonts = map[string]known{
	"calibri":             {"Carlito", "sans-serif", 1.2207},
	"calibri light":       {"Carlito", "sans-serif", 1.2207},
	"cambria":             {"Caladea", "serif", 1.1724},
	"arial":               {"Arimo", "sans-serif", 1.1499},
	"times new roman":     {"Tinos", "serif", 1.1499},
	"courier new":         {"Cousine", "monospace", 1.1328},
	"georgia":             {"Gelasio", "serif", 1.1362},
	"arial narrow":        {"", "sans-serif", 1.1475},
	"book antiqua":        {"", "serif", 1.2427},
	"bookman old style":   {"", "serif", 1.1738},
	"candara":             {"", "sans-serif", 1.2207},
	"century":             {"", "serif", 1.2021},
	"century gothic":      {"", "sans-serif", 1.2261},
	"comic sans ms":       {"", "cursive", 1.3936},
	"consolas":            {"", "monospace", 1.1709},
	"constantia":          {"", "serif", 1.2207},
	"corbel":              {"", "sans-serif", 1.2207},
	"garamond":            {"", "serif", 1.125},
	"impact":              {"", "sans-serif", 1.2197},
	"lucida console":      {"", "monospace", 1},
	"lucida sans unicode": {"", "sans-serif", 1.5366},
	"malgun gothic":       {"", "sans-serif", 1.3301},
	"microsoft yahei":     {"", "sans-serif", 1.3198},
	"ms gothic":           {"", "monospace", 1},
	"palatino linotype":   {"", "serif", 1.3491},
	"segoe ui":            {"", "sans-serif", 1.3301},
	"simsun":              {"", "serif", 1.1406},
	"tahoma":              {"", "sans-serif", 1.207},
	"trebuchet ms":        {"", "sans-serif", 1.1611},
	"verdana":             {"", "sans-serif", 1.2153},
}

// averageLine is the line height taken for any other font.
const averageLine = 1.2

// fallbackFont is the font of text that nothing sets a font for.
const fallbackFont = "Times New Roman"

// find returns what is known of a font. For one that is not, that is what is
// known of the font that the document names to use instead, which is alt.
func (w *writer) find(font string) (k known, alt string) {
	k, ok := fonts[strings.ToLower(font)]
	if !ok {
		info := w.Fonts[strings.ToLower(font)]
		if alt = info.Alt; strings.EqualFold(alt, font) {
			alt = ""
		}
		k = fonts[strings.ToLower(alt)]
		if k.kind == "" {
			k.kind = info.Kind
		}
	}
	return k, alt
}

func (w *writer) lineOf(font string) float64 {
	if k, _ := w.find(font); k.line != 0 {
		return k.line
	}
	return averageLine
}

// fontName returns the font of some formatting: the one for complex scripts,
// or the one for Latin text.
func (w *writer) fontName(f *wml.RunProps, complex bool) string {
	order := []wml.Font{f.Ascii, f.HAnsi}
	if complex {
		order = []wml.Font{f.Complex, f.Ascii}
	}
	for _, font := range order {
		if n := w.Theme.Font(font); n != "" {
			return n
		}
	}
	return fallbackFont
}

// fontFamily returns the value of font-family: the font's own name, the one
// to use instead, an open font of the same widths, the font for East Asian
// text when the document has any, and the general kind. A browser takes each character from the first of
// them that has it, as Word does.
func (w *writer) fontFamily(name, eastAsia string) string {
	k, alt := w.find(name)
	names := []string{cssName(name)}
	for _, n := range []string{alt, k.open, eastAsia} {
		if n != "" && !slices.Contains(names, cssName(n)) {
			names = append(names, cssName(n))
		}
	}
	if k.kind == "" {
		k.kind = "sans-serif"
	}
	return strings.Join(append(names, k.kind), ", ")
}

// cssName writes the name of a font, quoted unless it is a plain word that
// means nothing else in CSS.
func cssName(name string) string {
	plain := name != ""
	for _, c := range name {
		plain = plain && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z')
	}
	switch strings.ToLower(name) {
	case "serif", "monospace", "cursive", "fantasy", "math", "emoji", "system", "inherit", "initial", "unset", "revert", "default":
		plain = false
	}
	if plain {
		return name
	}
	return cssString(name)
}
