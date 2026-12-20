package wml

import (
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/gomcpgo/docxtohtml/internal/xmlstream"
)

const nsDrawing = "http://schemas.openxmlformats.org/drawingml/2006/main"

// Theme holds the fonts and the colours that a document names by their role.
type Theme struct {
	fonts  map[string]string // by "major" or "minor" and "latin", "ea", "cs" or a script such as "Jpan"
	colors map[string]string // by the name in the theme, such as "dk1"; six hexadecimal digits
	set    Settings
}

// Settings is what the settings part says that bears on formatting.
type Settings struct {
	// Colors maps the colour roles of the document, such as "bg1", to the
	// colours of the theme (w:clrSchemeMapping).
	Colors map[string]string
	// EastAsia and Complex are the languages whose theme fonts are used
	// (w:themeFontLang).
	EastAsia, Complex string
	// Protected reports that the document is protected against changes.
	Protected bool
	// Mode is the version of Word whose layout the document asks for, 15
	// for Word 2013 and later, or 0 when it does not say.
	Mode int
	// EvenOdd reports that even pages have headers of their own.
	EvenOdd bool
}

// ReadSettings reads the settings part.
func ReadSettings(x *xmlstream.Reader) (Settings, error) {
	s := Settings{Colors: map[string]string{}}
	if err := root(x); err != nil {
		return s, err
	}
	err := Children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "clrSchemeMapping":
			for _, a := range el.Attr {
				s.Colors[a.Name.Local] = a.Value
			}
		case "themeFontLang":
			s.EastAsia, s.Complex = Attr(el, "eastAsia"), Attr(el, "bidi")
		case "evenAndOddHeaders":
			s.EvenOdd = onOff(el, "val", On) == On
		case "documentProtection":
			s.Protected = onOff(el, "enforcement", Off) == On
		case "compat":
			return Children(x, func(el xml.StartElement) error {
				if el.Name.Local == "compatSetting" && Attr(el, "name") == "compatibilityMode" {
					s.Mode = max(measure(Attr(el, "val"), 1).V, 0)
				}
				return x.Skip()
			})
		}
		return x.Skip()
	})
	return s, err
}

// root reads up to the root element.
func root(x *xmlstream.Reader) error {
	for {
		tok, err := x.Token()
		if err != nil {
			if err == io.EOF {
				return io.ErrUnexpectedEOF
			}
			return err
		}
		if _, ok := tok.(xml.StartElement); ok {
			return nil
		}
	}
}

// NewTheme returns an empty theme for a document with the given settings.
func NewTheme(s Settings) *Theme {
	return &Theme{fonts: map[string]string{}, colors: map[string]string{}, set: s}
}

// Read fills in the theme from the theme part.
func (t *Theme) Read(x *xmlstream.Reader) error {
	group, slot := "", ""
	for {
		tok, err := x.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		el, ok := tok.(xml.StartElement)
		if !ok || el.Name.Space != nsDrawing {
			continue
		}
		switch name := el.Name.Local; name {
		case "dk1", "lt1", "dk2", "lt2", "accent1", "accent2", "accent3", "accent4", "accent5", "accent6", "hlink", "folHlink":
			slot = name
		case "srgbClr", "sysClr":
			c := Attr(el, "val")
			if name == "sysClr" {
				c = Attr(el, "lastClr")
			}
			if hex, ok := hexColor(c); ok && slot != "" && t.colors[slot] == "" {
				t.colors[slot] = hex
			}
		case "fontScheme", "fmtScheme":
			slot = "" // the colours after this are not those of the scheme
		case "majorFont", "minorFont":
			group = strings.TrimSuffix(name, "Font")
		case "latin", "ea", "cs", "font":
			key := name
			if name == "font" {
				key = Attr(el, "script")
			}
			if face := clip(strings.TrimSpace(Attr(el, "typeface"))); group != "" && face != "" && len(t.fonts) < 200 {
				pickKey(t.fonts, group+key, face)
			}
		case "extraClrSchemeLst", "objectDefaults":
			return nil
		}
	}
}

func pickKey(m map[string]string, key, value string) {
	if _, ok := m[key]; !ok {
		m[key] = value
	}
}

// Font returns the name of a font, or "" when neither the theme nor the
// document has one.
func (t *Theme) Font(f Font) string {
	if f.Theme != "" {
		group := f.Theme[:min(5, len(f.Theme))] // "major" or "minor"
		switch f.Theme[len(group):] {
		case "Ascii", "HAnsi":
			if n := t.fonts[group+"latin"]; n != "" {
				return n
			}
		case "EastAsia":
			if n := t.scriptFont(group, "ea", t.set.EastAsia); n != "" {
				return n
			}
		case "Bidi":
			if n := t.scriptFont(group, "cs", t.set.Complex); n != "" {
				return n
			}
		}
	}
	return f.Name
}

// scripts is the script that a theme lists a font under, for the languages
// that need one other than the theme's general font.
var scripts = map[string]string{
	"ja": "Jpan", "ko": "Hang", "zh": "Hans", "zh-tw": "Hant", "zh-hk": "Hant", "zh-mo": "Hant",
	"ar": "Arab", "he": "Hebr", "th": "Thai", "hi": "Deva", "bn": "Beng", "ta": "Taml", "te": "Telu",
	"fa": "Arab", "ur": "Arab", "vi": "Viet", "km": "Khmr", "lo": "Laoo", "ka": "Geor", "my": "Mymr",
}

func (t *Theme) scriptFont(group, general, lang string) string {
	if n := t.fonts[group+general]; n != "" {
		return n
	}
	lang = strings.ToLower(lang)
	script, ok := scripts[lang]
	if !ok {
		base, _, _ := strings.Cut(lang, "-")
		script = scripts[base]
	}
	return t.fonts[group+script]
}

// themeColors is the theme colour that each w:themeColor value stands for,
// where the settings do not map it elsewhere, and the name the settings use.
var themeColors = map[string][2]string{
	"dark1": {"dk1"}, "light1": {"lt1"}, "dark2": {"dk2"}, "light2": {"lt2"},
	"text1": {"dk1", "t1"}, "background1": {"lt1", "bg1"}, "text2": {"dk2", "t2"}, "background2": {"lt2", "bg2"},
	"accent1": {"accent1", "accent1"}, "accent2": {"accent2", "accent2"}, "accent3": {"accent3", "accent3"},
	"accent4": {"accent4", "accent4"}, "accent5": {"accent5", "accent5"}, "accent6": {"accent6", "accent6"},
	"hyperlink": {"hlink", "hyperlink"}, "followedHyperlink": {"folHlink", "followedHyperlink"},
}

// settingColors is the theme colour for the names that the settings give.
var settingColors = map[string]string{
	"dark1": "dk1", "light1": "lt1", "dark2": "dk2", "light2": "lt2", "hyperlink": "hlink", "followedHyperlink": "folHlink",
	"accent1": "accent1", "accent2": "accent2", "accent3": "accent3", "accent4": "accent4", "accent5": "accent5", "accent6": "accent6",
}

// Hex returns a colour as six hexadecimal digits in lower case, or "" for the
// automatic colour and for one that is not stated.
func (t *Theme) Hex(c Color) string {
	if names, ok := themeColors[c.Theme]; ok {
		slot := names[0]
		if s := settingColors[t.set.Colors[names[1]]]; s != "" {
			slot = s
		}
		if hex := t.colors[slot]; hex != "" {
			return tint(hex, c.Tint, c.Shade)
		}
	}
	hex, _ := hexColor(c.Val)
	return hex
}

func hexColor(s string) (string, bool) {
	if len(s) != 6 {
		return "", false
	}
	if _, err := strconv.ParseUint(s, 16, 32); err != nil {
		return "", false
	}
	return strings.ToLower(s), true
}

func rgb(hex string) (c [3]float64) {
	n, _ := strconv.ParseUint(hex, 16, 32)
	return [3]float64{float64(n >> 16), float64(n >> 8 & 255), float64(n & 255)}
}

func hexOf(c [3]float64) string {
	var b [3]int
	for i, v := range c {
		b[i] = int(math.Round(min(max(v, 0), 255)))
	}
	return fmt.Sprintf("%02x%02x%02x", b[0], b[1], b[2])
}

// tint makes a colour lighter by w:themeTint and darker by w:themeShade, each
// a fraction of 255 that scales the luminance of the colour in the HSL model
// (ECMA-376 Part 1, 17.3.2.6).
func tint(hex, tintBy, shadeBy string) string {
	h, s, l := toHSL(rgb(hex))
	if f, ok := fraction(tintBy); ok {
		l = l*f + (1 - f)
	}
	if f, ok := fraction(shadeBy); ok {
		l *= f
	}
	return hexOf(fromHSL(h, s, l))
}

func fraction(s string) (float64, bool) {
	n, err := strconv.ParseUint(s, 16, 8)
	return float64(n) / 255, err == nil
}

func toHSL(c [3]float64) (h, s, l float64) {
	r, g, b := c[0]/255, c[1]/255, c[2]/255
	hi, lo := max(r, g, b), min(r, g, b)
	l = (hi + lo) / 2
	d := hi - lo
	if d == 0 {
		return 0, 0, l
	}
	s = d / (1 - math.Abs(2*l-1))
	switch hi {
	case r:
		h = math.Mod((g-b)/d+6, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h, s, l
}

func fromHSL(h, s, l float64) [3]float64 {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h, 2)-1))
	var r, g, b float64
	switch int(h) {
	case 0:
		r, g = c, x
	case 1:
		r, g = x, c
	case 2:
		g, b = c, x
	case 3:
		g, b = x, c
	case 4:
		r, b = x, c
	default:
		r, b = c, x
	}
	m := l - c/2
	return [3]float64{(r + m) * 255, (g + m) * 255, (b + m) * 255}
}

// Fill returns the colour that a shading shows, as Hex does. A pattern is the
// mix of its two colours.
func (t *Theme) Fill(s Shading) string {
	fill, color := t.Hex(s.Fill), t.Hex(s.Color)
	part := 0.0 // of the pattern's colour
	switch {
	case s.Pattern == "nil":
		return ""
	case s.Pattern == "solid":
		part = 1
	case strings.HasPrefix(s.Pattern, "pct"):
		n, err := strconv.Atoi(s.Pattern[3:])
		if err == nil && n > 0 && n <= 100 {
			part = float64(n) / 100
		}
	}
	if part == 0 {
		return fill
	}
	// Automatic is black for the pattern and white for what is behind it.
	if color == "" {
		color = "000000"
	}
	if fill == "" {
		fill = "ffffff"
	}
	a, b := rgb(color), rgb(fill)
	for i := range a {
		a[i] = a[i]*part + b[i]*(1-part)
	}
	return hexOf(a)
}

// FontInfo is what the font table says of a font: its general kind, as CSS
// names it, and the name of another font to use where it is not installed.
// Either may be empty.
type FontInfo struct{ Kind, Alt string }

// ReadFontTable reads the font table part, and returns what it says of each
// font by the font's name in lower case.
func ReadFontTable(x *xmlstream.Reader) (map[string]FontInfo, error) {
	fonts := map[string]FontInfo{}
	if err := root(x); err != nil {
		return fonts, err
	}
	err := Children(x, func(el xml.StartElement) error {
		var info FontInfo
		family, pitch := "", ""
		err := Children(x, func(p xml.StartElement) error {
			switch p.Name.Local {
			case "altName":
				alt, _, _ := strings.Cut(Val(p), ",") // it may be a list
				info.Alt = strings.TrimSpace(alt)
			case "family":
				family = Val(p)
			case "pitch":
				pitch = Val(p)
			}
			return x.Skip()
		})
		switch {
		case family == "modern" || family != "roman" && pitch == "fixed":
			info.Kind = "monospace"
		case family == "roman":
			info.Kind = "serif"
		case family == "swiss":
			info.Kind = "sans-serif"
		case family == "script":
			info.Kind = "cursive"
		}
		fonts[strings.ToLower(Attr(el, "name"))] = info
		return err
	})
	return fonts, err
}
