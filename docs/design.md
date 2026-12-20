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
internal/model: the document as paragraphs, pieces of text and tables
  v
internal/html: the model as an HTML file
  v
docxtohtml: Convert
```

`opc`, `xmlstream`, `sniff`, `numfmt`, `symbols`, `docxtest` and the reading and counting of lists were copied from undocx, whose `docs/design.md` has the reasons behind them. The two packages have different aims, text against look, and each is free to change its copy.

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

## Lists

Word has no lists, only paragraphs that each name a list definition and a level. `internal/body/lists.go` counts as Word does, and gives each paragraph its label and the counts of all levels. Everything else happens before the first paragraph is written, in `plan.go`:

1. **The definitions in use are collected** (`lists.go`), with what their paragraphs have in common at each level: the indents of most of them, the look of the number, the longest label.
2. **Inner lists that are definitions of their own are joined** to the list they stand in, where their levels do not conflict. Some programs write them so.
3. **One definition may belong to styles** (`outline.go`): the one that numbers headings, or whose levels each have a style of their own. See below.
4. **The others become lists.** One that looks as HTML draws lists anyway has no class: bullets, or 1., a., i., with the same indent from each level to the next. That indent is the one that most such lists of the document have. Any other gets a class with rules for its counters, `clauses` and `outline` for the patterns that have these names, and `list-1` and so on. Definitions with the same rules share a class.

**The counters are followed while the lists are laid out,** as a browser would count. Where it would come to another number than Word, the list says so, or a new one begins:

- `data-continue` on a list that goes on from the one before it. A browser needs help with that for lists without a class.
- `start` on a list that begins at another number, at any level. A list with a class has a rule for each, `ol.list-1[start="4"]`.
- `data-no-number` on an item that is only there to hold a deeper level.
- A number that CSS cannot count is text in front of the paragraph, with a warning: kinds of number that CSS does not have (1st, First), letters after z (Word writes bb, CSS ab), and headings that skip a level (1.1.1 with no 1.1 above it).

The rest:

- **The counters of all levels belong to the outermost list,** and an item sets those below it back (`counter-set`). With counters made anew by inner lists, a list could not go on with 1.3 after a paragraph.
- **A paragraph without a number goes into the item before it** when its text stands where that of the item does. Otherwise the list ends, and goes on after it.
- **Where the number stands** comes from the indents. The text after it begins at the indent, or at the next tab stop when the number has no room before it. The width of the number is estimated for that.
- **An item with an indent of its own is moved with its number** by a margin on the item.
- **"List Paragraph" is not written on items.** That an item is one says it already. What most paragraphs of items have in common, such as no space between them, is the rule `li > p:not([class])`, and the space around a list is the margin of the list.
- **A line of "List Paragraph" that begins with a box to tick** is an item of a check list, unless it has several boxes.
- **A bullet is the character** that its symbol font shows. Its size counts only when it differs by more than a quarter.

**Numbers that belong to styles** are in the rule of the style as `--number`, and count in `number-1` to `number-9`, which belong to the body. Each style gets the number that most of its paragraphs have. HTML has no number for a single paragraph, so one with another number or none gets a style of its own, such as `normal-level-2` or `heading-1-without-number`. A number is beside the text when Word puts a tab after it, and in the text when it is followed by a space or the paragraph is centred.

Known gaps: a number that is smaller than its text stands a little higher than in Word. Indents that are negative, to the left of the page, are written as they are.

The numbers of 965 documents were compared with those that undocx works out: 2,964 are the same, 42 are text, and none differ. Chromium prints the same ones.

## Tables

Word places cells on a grid of columns, `tblGrid`, and a cell covers one or more of them (`gridSpan`). A row may begin some columns in (`gridBefore`). A cell merged down is written as a cell that starts the merge and cells under it that go on with it (`vMerge`). HTML has the same idea with `colspan` and `rowspan`, so the conversion is mostly counting. `internal/body/tables.go` reads a table into the model with each cell's column and spans, and `internal/html/table.go` writes it.

- **Columns are the lines where cells start or end,** not the columns of the file. Programs write many columns a few twips wide, where the edges of cells in different rows almost line up. Lines closer than an eighth of an inch are joined, unless a cell lies between them. Columns that every row begins after are left out. There are at most 63.
- **A cell goes on with the one above** only when it covers the same columns. Otherwise it is a cell of its own, as Word shows it. The text of a cell merged away is dropped with a warning: Word keeps it in the file, but does not show it. Cells merged across with `hMerge`, an older form, become one cell with the text of each.
- **A row that begins some columns in** gets an empty cell in front, so the cells after it stand where Word has them. A row that ends early is left short.
- **Header rows** are the rows at the top marked to repeat on each page. They are the `thead`, as far down as no cell merges from them into the body: HTML cannot do that.
- **Widths:** the table's own, in points or percent, and its columns as `<col>`, all from the file. A table without columns of a known width has no `colgroup`.
- **Its place:** centred, at the end, or moved from the start by its indent.
- **Deleted rows and cells** are left out, as tracked changes are accepted.
- **A cell that holds only paragraphs** is written on one line with the others of its row. Lists and tables in a cell put each cell on lines of its own.

**The look of a cell** is worked out in full and written as far as it differs from the rules for cells, as for paragraphs. A line or margin of the cell's own comes first, then those of the parts of the table's style that it is in, then the table's, then that of the table's style and the styles it is based on, and the default table style. A row may have properties of its own (`tblPrEx`). The outer lines of the table are those of its sides, and the lines between cells `insideH` and `insideV`. Where the lines of two cells meet, the browser draws the wider. The rule for cells has the margins of the default table style, and none without one, as in Word.

These were measured in Word 16 against Chrome, where the text of each line now stands within a point:

- **Word draws the shading of cells, but not that of a table** (`tblPr/shd`).
- **The top and bottom margins of a row are the largest of its cells'.** Word puts the text of all its cells at the same height.
- **A row's height is that of the text in it.** The top and bottom margins of the cells come on top, and half the lines above and below it, those of its cells as well as those of the table: the thickest that a cell has there. A row of an exact height has only the bottom margin on top. A height in CSS has all of them.
- **Where a table stands** depends on the layout the document asks for. From Word 2013 (compatibility mode 15) the indent is that of the table's edge. Before, and in a document that does not say, it is that of the text in the first cell, so the table stands further out by the margin of the cell and its line.
- **Automatic spacing** (`beforeAutospacing`) leaves no space before the first paragraph of a cell and after the last. Other spacing does.

Known gaps: Word fits a table whose cells have no width (`tcW`) to their text, where the HTML takes the widths of the grid. That is 29 tables of 1,336. Word joins tables that follow each other with nothing between into one; the HTML keeps them apart.

**Table styles.** A table style says what its tables look like as a whole, and apart for each of its parts (`tblStylePr`): the first and last row, the first and last column, bands of rows and of columns, and the four corner cells. A table says which parts it shows (`tblLook`, as bits of a number, as attributes, or both). The reader works out the parts each cell is in when the table has ended, since the last row and column are not known before. Then it works out the formatting of the paragraphs in each cell again, with what the style says of the cell's parts (`wml.CellParts`, `TableStyle.Part`).

Each table style in use is a class, named like the classes of paragraph styles and different from them. Its rules give what most of its cells have: header cells, and the other cells in odd and in even rows of the body, or in all rows when the two are alike. The first and last rows of a style count only where no other row does, so that a row added later looks like those of the body. The rules for paragraphs give what most paragraphs in Normal in its cells have. Every cell and paragraph then says on itself where it differs, so the class never makes one look wrong. The rules select only children (`table.x > * > tr > td`), so that they do not reach the cells of a table inside a cell. The default table style has no class: its margins are in the rule for all cells.

These were measured in Word 16, in documents written for it:

- **Which part wins** where they meet: a corner cell over its row, a first or last row over a column, a column over a band of columns, and a band of columns over a band of rows.
- **A corner cell shows** only when both of its parts are shown: the top left one needs the first row and the first column.
- **A table without `tblLook`** shows the first row, the first column and bands of rows.
- **Bands count cells, not columns.** A cell that covers two columns is one in the count, and the first cell of a row that starts a column in is its first column. Bands begin after a first row or column that is shown, and have as many rows or columns as the style says.
- **A cell merged down** looks like the first row it is in.
- **The lines of a part** are on its sides and between its cells: a row is a part across, a column a part down.
- **The text formatting of a table style** comes after every paragraph style, Normal too, even where Normal says only what the defaults say. It comes before the document defaults. Its bold, italic and the other toggles cancel out with those of the paragraph and character styles, as two styles do with each other.

Tables in Word's own styles (Grid Table 1 and 4, Light Shading, Medium Shading 2, a style of a document's own) look the same in Chrome as in Word's PDF.

**Tables from right to left** (`bidiVisual`) have `dir="rtl"`, and a table without it has `dir="ltr"` where the text around it runs the other way: Word lays a table out from right to left only when it says so. Measured in Word 16: in such a table the lines `left` and `right` are at its start and end, and so is its alignment, `left` putting it at the start; its indent is from the start. But the margins of its cells stay on the left and the right. A table that runs the other way from the text around it has `margin-inline-end: auto`, which keeps it at its own start.

**A floating table** (`tblpPr`) is written in the text where it is anchored, as one that does not float. Its position is kept in `data-word-float`, as the attributes of `tblpPr`, and a warning counts such tables.

**Lists in cells.** A browser counts the numbers of a list in each cell apart: the counters end at the edge of the cell. Word counts on through the cells, and after the table. So the planner forgets where it is at each edge, and a list that goes on there begins at its number (`start`), as one would after any break of counting.

The cells of 1,134 tables in 965 documents were compared with those of undocx: all 1,114 that were found by their text are the same. The other 20 are tables whose text the two programs read differently, such as symbol fonts and form fields.

## Pages

Each section of Word has a page setup of its own (`sectPr`): the last one stands at the end of the body, and each other one in the paragraph that ends its section. `internal/html/pages.go` writes them.

- **The setup of the first section is the plain `@page` rule.** A paper that CSS has a name for (A3, A4, A5, letter, legal) is written by its name, with `landscape` where it is turned, and any other in points. The margins are those of the paper, not start and end. The distances of headers and footers from the edge are `--header-distance` and `--footer-distance`, left out where they are 1.25cm, which HTML takes without them. What the file does not say is not written.
- **Another setup is a named page,** and the sections that have it stand in a `<section>` of that class. The name is `landscape` or `portrait` where the orientation differs from the first section's, and `page-setup` otherwise. Sections with the same setup share the name.
- **Sections next to each other with the same setup are joined.** One that begins on a new page then begins after a page break, and a continuous one goes on. A section of its own always begins on a new page in HTML, also where Word goes on with another margin on the same page.
- **A browser counts the lists in a section apart,** as in a cell, so the planner forgets where it is at each edge of a `<section>`.
- **Columns** are written as one column, and page numbers that start anew or are not in digits as plain ones. Each has a warning.

## Headers and footers

A section names the parts of its headers and footers for most pages, its first page and even pages (`headerReference`). `headers.go` reads each part once, by the same reader as the body, with the links of its own relationships, and works out what each section shows. `internal/html/pages.go` writes them.

- **What Word shows:** a section that names no part for a kind of page shows that of the section before it. The first page has its own only where the section says so (`titlePg`), and even pages only where the document does (`evenAndOddHeaders`). One that no section names is then none, which matters only where most pages have one. A first or even one that is the same as that of most pages is not written.
- **Parts with the same content are one.** Some programs write a part for each kind of page and each section, with the same content but not always the same bytes, as the ids of their pictures differ. Parts that read the same are one header, so they compare equal.
- **A header of empty paragraphs is none.** Word wants a paragraph in every header, so that is how it stores an empty one.
- **The body has the headers of the first section,** at its start. In HTML a section without headers of its own shows those of the body, but for the first page, which is the body's only. In Word it shows those of the section before it. So a section that shows others than the body would give it has its own, written at the start of its `<section>`, which gets a named page for it even with the setup of the first section. These are all its headers or footers, and one for most pages that is none is written empty.
- **Page numbers and counts** (`PAGE`, `NUMPAGES`) are `<span data-field>` with the number Word last showed, inside the formatting of the text around them.
- **Their content is written as the body's,** so the styles, lists and tables in them are planned with the rest. A browser counts the lists in each apart.

## Pictures

A picture is a `w:drawing` of DrawingML, or a `w:pict` of the older VML, in a run. `internal/body/drawing.go` reads it, `media.go` reads its bytes, and `internal/html/image.go` writes it.

- **A picture is an `img` in the text,** `src="media/imageN.ext"`, with the alt text of the drawing and its size in points. A paragraph that holds nothing but a picture is a `<figure>` in the body and in sections, and the next paragraph, where its style is Caption, is its `<figcaption>`. In a cell or a header it stays a paragraph, as HTML has no figure there, and so does a picture in a link, as a figure has no place for one. A picture is in its own link, not in that of the text before it.
- **The files are returned, not written,** in `Document.Media`, which the command writes to `media/`. Names are made here and never taken from the file. The kind of a file is found from its first bytes, not from its name or content type. Parts with the same bytes are one file, and a part that is not a picture is left out with a warning.
- **EMF and WMF are returned as they are,** with a warning, as no browser shows them. Turning them into another format is not for this package.
- **A picture outside the file is never fetched.** Its address is in a warning, and the picture is left out.
- **A floating picture stands in the text where it is anchored,** with a warning. Where Word places it, and how text goes around it, are kept as `data-word-float`, as name=value: the edge each axis is measured from, the offset in points or the alignment, and the wrap.
- **A crop is not drawn.** The picture is shown whole, and the crop is kept as `data-word-crop`, the share cut off the left, top, right and bottom.
- **Charts and diagrams** are counted as objects, not pictures, and left out with a warning.

## Lines across the page

An empty paragraph with nothing but a border below it is an `<hr>`. They share one rule, so one that looks different from most stays a paragraph.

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

`counters_test.go` has a small browser that applies the rules of a file and counts. It gives the numbers for the documents whose labels in Word are known.

Golden files show that output changed, not that it is right. A rule of its own belongs in `TestBody`, where the expected output is written by hand. `TestLinear` has documents that would take minutes if the time grew with the square of the size: add one with every new loop over content.
