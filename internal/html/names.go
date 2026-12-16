package html

import (
	"strconv"
	"strings"
	"unicode"
)

// reserved is the classes that mean something of their own in the HTML this
// package writes, or will once lists, tables and notes are converted. A style
// of the document with such a name gets another class.
var reserved = map[string]bool{
	"page-break": true, "tip": true, "warning": true, "checklist": true, "clauses": true, "outline": true,
	"banded": true, "lines": true, "borderless": true, "footnotes": true, "endnotes": true,
}

// namer gives out names that are each used once.
type namer map[string]bool

// unique returns name, or name with a number after it when it is taken.
func (n namer) unique(name string) string {
	out := name
	for i := 2; n[out]; i++ {
		out = name + "-" + strconv.Itoa(i)
	}
	n[out] = true
	return out
}

const maxClass = 60

// class returns the class for a style: "Body Text" is "body-text".
func (n namer) class(style string) string {
	var sb strings.Builder
	dash := false
	for _, c := range strings.ToLower(style) {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' && sb.Len() > 0 {
			if dash {
				sb.WriteByte('-')
				dash = false
			}
			sb.WriteRune(c)
		} else {
			dash = sb.Len() > 0
		}
		if sb.Len() >= maxClass {
			break
		}
	}
	class := sb.String()
	if class == "" {
		i := 1
		for n["style-"+strconv.Itoa(i)] {
			i++
		}
		class = "style-" + strconv.Itoa(i)
	}
	if reserved[class] || strings.HasPrefix(class, "list-") && strings.Trim(class[5:], "0123456789") == "" {
		class += "-style"
	}
	return n.unique(class)
}

// wordName returns the name that a class stands for where nothing else is
// said: "fine-print" is "Fine print".
func wordName(class string) string {
	s := strings.ReplaceAll(class, "-", " ")
	return strings.ToUpper(s[:1]) + s[1:]
}

// id returns the id for a bookmark.
func (n namer) id(bookmark string) string {
	return n.unique(strings.Map(func(c rune) rune {
		if unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' || c == '-' || c == '.' {
			return c
		}
		return '-'
	}, bookmark))
}

// plainLang reports whether a language tag is one that HTML can have. Word
// also writes "x-none" and the like.
func plainLang(s string) bool {
	base, rest, _ := strings.Cut(s, "-")
	if len(base) < 2 || len(base) > 3 || len(s) > 35 || strings.HasSuffix(s, "-") {
		return false
	}
	for _, c := range base + strings.ReplaceAll(rest, "-", "") {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// sameLang reports whether two languages are the same but for the region.
// English of two countries is one language here, since Word marks stretches
// of a text with whichever keyboard it was typed on. The two ways to write
// Chinese are not.
func sameLang(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	baseA, _, _ := strings.Cut(a, "-")
	baseB, _, _ := strings.Cut(b, "-")
	return a == b || baseA == baseB && baseA != "zh"
}
