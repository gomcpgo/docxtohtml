# docxtohtml

A pure-Go package that converts Word documents (`.docx`) to HTML that keeps their look and their structure, so that a document can go on being edited. It is the reverse of [htmltodocx](https://github.com/gomcpgo/htmltodocx). To get the text of a document as Markdown, for a language model or a search index, use [undocx](https://github.com/gomcpgo/undocx) instead.

**Status: early. Text, styles, formatting, lists, tables, pages and pictures are converted. Some parts of Word are not yet: see "Not yet" below.**

```go
doc, err := docxtohtml.Convert(ctx, file, size, nil)
switch {
case errors.Is(err, docxtohtml.ErrLegacyFormat):
	// a .doc or .rtf: ask for it to be saved as .docx
case errors.Is(err, docxtohtml.ErrEncrypted):
	// needs its password removed
case errors.Is(err, docxtohtml.ErrNotDOCX):
	// some other kind of file; a *FormatError says which
case err != nil:
	return err
}
fmt.Println(doc.HTML)     // a complete file
fmt.Println(doc.Media)    // the pictures it shows from media/
fmt.Println(doc.Warnings) // what was dropped or approximated
```

```
$ go run ./cmd/docxtohtml contract.docx -o contract
tab: tabs were written as a wide space (6)
$ open contract/index.html
```

## What is converted

- **Paragraphs and headings,** by outline level, so documents in any language and with renamed styles work.
- **Styles as styles.** Each style in use is one rule in the head, and its paragraphs name it by their class. Only formatting set on a paragraph or a piece of text by itself is written on the element. Change the rule for `h1` and every heading changes, as in Word.
- **Character formatting:** font, size, colour, bold, italic, underline of every kind, strike, superscript and subscript, highlight, shading, small and all capitals, letter spacing, language. Theme fonts and colours are worked out.
- **Paragraph formatting:** alignment, indents, spacing, line spacing, borders, shading, page breaks, and what is kept together.
- **Lists and their numbers:** bullets, numbers, letters and Roman numerals, lists in lists, and schemes such as 1., 1.1, (a). The numbers are counted by the browser, with rules in the head, and are those that Word shows. Lists go on after other text, and begin at any number. Numbers that belong to styles, such as those of headings, stay with the styles.
- **Tables:** their cells as Word places them, with cells merged across and down, the widths of the table and its columns, its place on the page, header rows that repeat, row heights, and tables in tables. Columns of the file narrower than an eighth of an inch are joined into the next where no cell needs them. The lines of the table and its cells, the shading, margins and alignment of cells. Table styles, with the parts they format apart: the first and last row and column, bands of rows and columns, and corner cells, and the formatting of the text in them. Tables from right to left. A floating table stands in the text where it is anchored, with a warning.
- **Pictures,** in the text and floating, with their size and alt text, and a picture with its caption as a figure. PNG, JPEG, GIF, WebP, BMP, TIFF and SVG, with EMF and WMF returned as they are.
- **Check lists,** and lines across the page.
- **Links and bookmarks,** line breaks and page breaks, document properties.
- **Page setup:** the size, orientation and margins of the paper, and sections with a setup of their own.
- **Headers and footers,** with a first page and even pages of their own, and page numbers and counts.
- **Right-to-left text,** with alignment and indents by start and end.
- **Tracked changes** as accepted. Hidden text is left out.

Line heights and spacing are worked out so that a page printed by a browser comes close to Word's own, for the fonts whose measures are known. Those are in `internal/html/fonts.go`, and `docs/design.md` says how close.

## Not yet

Columns, footnotes, comments, tracked changes as marks, equations, text boxes, form fields. Their text is kept as paragraphs where they have any, and a warning says how many there were.

## The HTML

```html
<!DOCTYPE html>
<html lang="en-US">
<head>
<meta charset="utf-8">
<meta name="generator" content="docxtohtml">
<meta name="dialect" content="1">
<title>Supply Agreement</title>
<style data-part="styles">
p, h1, h2, h3, h4, h5, h6 { font-family: Calibri, Carlito, sans-serif; font-size: 11pt; margin-top: 0; margin-bottom: 8pt; line-height: 1.317 }
h1 { font-size: 16pt; font-weight: normal; color: #2f5496; margin-top: 12pt; margin-bottom: 0; break-after: avoid }
.fine-print { font-size: 8pt }
</style>
</head>
<body>
<h1>Terms</h1>
<p>Invoices are due in <strong>30 days</strong>.</p>
<p class="fine-print" style="text-align: center">Prices without tax.</p>
</body>
</html>
```

- The first rule is the style Normal, which every other starts from. Headings 1 to 6 are the rules of their elements, and any other style is a class.
- Where the class does not give back the style's name, the rule keeps it: `--name: "Body Text"`. The style that it was based on is `--word-based-on`.
- A table style is a class on its tables. Its rules are for the cells of its own rows, such as `table.grid-table-4 > * > tr > td`, with one for odd and one for even rows where the style bands them, and for the paragraphs in its cells. A cell says on itself where it differs, as a first row or column does. A table without a style and without lines has the class `borderless`.
- Lists are `ul` and `ol` with paragraphs in their items. One with numbers or bullets of its own has a class with its rules, which start from a line such as `--levels: "%1." decimal, "%1.%2" decimal`. `data-continue` says that a list goes on from the one before it, and `data-no-number` that an item only holds a deeper level. A style with a number has `--number: "%1." decimal`.
- What Word says and HTML has no property for, such as tab stops, is kept as `--word-...` in a rule and `data-word-...` on an element.
- `<meta name="dialect">` is the version of these conventions. It changes when a program that reads the HTML would have to.

## Safety

Word files come from strangers, and the result is shown in a browser.

- All text is escaped, and names of fonts, styles and bookmarks cannot end the string, the rule or the attribute they are in.
- Links are to the web, to mail, to telephone numbers and to places in the document. Any other, such as `javascript:`, loses the link and keeps its text.
- HTML that is stored in a document is not inserted.
- The size of the file, its parts, its compression and its depth are limited, and so is the size of the result. See `Limits`.
- Nothing outside the file is ever opened, and a damaged file gives an error or a warning, never a panic.

## Goals

Standard library only, no cgo, and no external programs. `docs/design.md` has the decisions and the reasons for them.

## License

Apache-2.0. See `LICENSE` and `NOTICE`.
