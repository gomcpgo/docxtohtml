# Design notes

This file records how docxtohtml is built and why. It is also the record that the work is independent: every decision was made from the public specifications and from watching how Word and browsers show documents, not from another converter's source code.

## Clean-room rules

1. **Sources are the specifications:** ECMA-376 (Office Open XML), Microsoft's published notes on how Word implements it ([MS-OI29500], [MS-DOCX]), and the HTML and CSS standards.
2. **Other converters are black boxes.** They may be run to compare output. Their source is never read, above all that of anything under a copyleft licence.
3. **Nothing other tools write is committed.** No document saved by Word or another program, and no excerpt of one, is in this repository.
4. **Test documents are our own.** `internal/docxtest` builds them in memory from markup written by hand from the standard.
5. **No dependencies.** The standard library only.

## Layers

```
bytes (io.ReaderAt)
  |  internal/sniff: what kind of file is this?
  v
internal/opc: the zip archive as a package: parts, content types, relationships
  |  internal/xmlstream: tokens from a part, with limits, one namespace
  |                      dialect, and mc:AlternateContent resolved
  v
internal/wml: properties, styles, theme and font table, and what formatting
              comes out of them
internal/body: the main part, read into the model
  v
internal/model: the document as paragraphs and pieces of text
  v
internal/html: the model as an HTML file
  v
docxtohtml: Convert
```

`opc`, `xmlstream`, `sniff`, `numfmt`, `symbols` and `docxtest` were copied from undocx, whose `docs/design.md` has the reasons behind them. The two packages have different aims, text against look, and each is free to change its copy.

The whole document is held in memory. The rules in the head depend on which styles and scripts the text uses, and the result is one string anyway.

## One idea: looks

The formatting that a piece of text ends up with is worked out in full (document defaults, style and all it is based on, character style, direct formatting), and turned into a **look**: an array with one CSS value for each property. A rule in the head is a look as well. What is written on an element is the difference between the look it should have and the one it has already from the rules.

So there is no separate logic for what direct formatting does to a style, for toggle properties, or for formatting that repeats what the style says. Formatting that makes no difference is never written. And a rule and the elements under it cannot disagree.

## Styles

- **Normal is the rule of `p` and of every heading.** Every other rule says what differs from it, since a browser applies it to them all. Margins are always in it, because browsers have margins of their own.
- **Headings 1 to 6 are the rules of `h1` to `h6`,** found by the built-in name of the style, which is the same in every language. A browser makes headings bold, so a heading style that is not bold says so.
- **The element is the outline level of the paragraph,** not its style. A paragraph of level 2 in a style of its own is `<h2 class="...">`, and the rule of the class then also undoes what `h2` says.
- **A rule covers every element it is used on.** It states a property when that is needed on any of them.
- **The rules of classes have no order that matters,** since an element has one class at most.
- **A rule is for one script.** A style has one font for Latin text and one for complex scripts, and the rule can hold one. It is the one that most of the style's text uses.
- **An underline or strike in the style of a paragraph** is in the rule only when all text in that style has it. A browser draws it through the whole paragraph, and nothing inside can take it away.
- **Word's Hyperlink style is the rule for `a`.** Text in a link that does not have that style says `text-decoration: none` on the link. In a document that does not use the style, links look like the text around them, as they do in Word.

## Fonts and line height

- **A font is followed by others:** the one that the document's font table names to use instead, an open font with the same widths where there is one (Carlito for Calibri), the East Asian font if the document has such text, and the general kind. Word uses the font table in the same way: a document in a font that is not installed is shown in the font it names.
- **Line spacing is converted.** Word's "1.15 lines" counts from the height of a line of the font, and the `line-height: 1.15` of CSS from the size of the font. `fonts.go` has the line height of the common fonts. It was measured from the fonts themselves: the ascent, descent and line gap that they state. Other fonts are taken to have 1.2.
- **"At least" is written as the multiple that comes to it at the size of the paragraph,** with the original kept in `data-word-line-height`.
- **When all the text of a paragraph is smaller than its style, the size is on the paragraph.** It is that of the largest text. A browser makes every line at least as high as the size of the paragraph wants, and Word only as high as the text on it. Larger text needs nothing, since it makes its line higher in both.
- **An empty paragraph has the size of its paragraph mark.** After text, the mark makes no difference to the height of the line in Word.

Measured against Word's PDF in Chrome, with Calibri, Cambria, Times New Roman, Arial, Georgia and Verdana: lines are as far apart as in Word, to the pixel that Chrome rounds to. Word puts the extra space of a wide line spacing below the line (above it for an exact or "at least" height), and a browser puts half on each side, so the lines of one paragraph stand up to 6 points from where Word has them when the spacing changes. The next paragraph with the same spacing is in place again.

## Paragraph spacing and boxes

Measured in Word, in documents of compatibility modes 11, 12, 14 and 15 alike:

- **The space between two paragraphs is the larger of the space after the first and the space before the second.** It is not the sum. Margins in CSS do the same, so they are written as they are.
- **Contextual spacing takes away a paragraph's own space,** towards a neighbour in the same style.
- **Automatic spacing is 14 points,** and none at the start of the document.
- **A border is drawn outside the indent,** and the text stays where it is without one. So the padding and the border are taken off the margin.
- **Neighbours with the same borders, shading and indents are one box.** The space between them is inside it, and shaded, so it becomes padding. The larger-of-the-two rule holds there too, so the second paragraph has only what the first lacks.

## Text

- **Spaces that a browser would not show are `&nbsp;`:** all but the last of several, and one at the start of a line.
- **An empty paragraph has a `<br>`,** and a line break at the end of a paragraph is written twice. Without it a browser gives the line no height.
- **A tab is a wide space, `&emsp;`,** and the tab stops are kept as data.
- **Direction is written on a piece of text when it differs from that of its paragraph,** so that punctuation and numbers at its edges stay on their side. White space takes the direction of its neighbours when both have the same.
- **`lang` is written when the language differs from that of what is around it.** The region does not count: Word marks text with the keyboard it was typed on, and a British document is full of en-US. Chinese is the exception, where the region says which script it is.
- **Symbol fonts** are translated to the Unicode characters that look the same. A glyph that has none stays at its place in the private use area, in its font, with a warning.
- **Page breaks end a paragraph.** What comes after one in the same paragraph goes on as a paragraph with no space or first-line indent before it.

## Names

- **A class is the style's name in lower case,** with dashes for anything but ASCII letters and digits. A name without any is `style-1`. Names that mean something of their own in this HTML, such as `page-break`, get `-style` at the end. No two styles share a class.
- **Ids are the names of the bookmarks.** Bookmarks at the same place share one id. Word's own bookmarks, whose names start with an underscore, are kept only where a link leads to them.

## Safety of the output

- **Values are built, not copied.** Sizes and colours are numbers that were parsed. Fonts and style names are CSS strings in which everything but letters, digits and a few harmless characters is an escape, so `</style>`, quotes, `url(` and the like cannot appear. The same string is safe in a rule and in an attribute.
- **Characters that HTML does not allow,** such as control characters, are dropped.
- The tests read the output of every document again, and fail on any element, attribute, property or form of value that is not on a list, on elements that are not nested properly, on an id used twice, on links that lead nowhere and on classes without a rule. The fuzz tests check the same.

## Testing

```
go test ./...
go test -run TestGolden -update .           # rewrite testdata after an intended change, then read the difference
go test -fuzz FuzzParts -fuzztime 4m -fuzzminimizetime 1s .     # the XML of the body and the styles
go test -fuzz FuzzConvert -fuzztime 2m -fuzzminimizetime 1s .   # the file as a whole
```

Golden files show that output changed, not that it is right. A rule of its own belongs in `TestBody`, where the expected output is written by hand. `TestLinear` has documents that would take minutes if the time grew with the square of the size: add one with every new loop over content.
