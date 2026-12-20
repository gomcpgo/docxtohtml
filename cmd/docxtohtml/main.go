// Command docxtohtml converts a Word document to HTML.
//
//	docxtohtml in.docx -o folder
//
// It writes folder/index.html, the pictures to folder/media, and what was
// dropped or approximated to the standard error.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/gomcpgo/docxtohtml"
)

func main() {
	out := flag.String("o", "", "folder to write index.html to")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: docxtohtml in.docx -o folder")
	}
	flag.Parse()
	in := flag.Arg(0)
	if flag.NArg() > 1 {
		// The options may come after the name of the file.
		flag.CommandLine.Parse(flag.Args()[1:])
	}
	if in == "" || *out == "" || flag.CommandLine.NArg() > 1 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := run(ctx, in, *out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, in, out string) error {
	f, err := os.Open(in)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	doc, err := docxtohtml.Convert(ctx, f, st.Size(), nil)
	if err != nil {
		return err
	}
	for _, w := range doc.Warnings {
		fmt.Fprintf(os.Stderr, "%s: %s (%d)\n", w.Kind, w.Message, w.Count)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	if len(doc.Media) > 0 {
		if err := os.MkdirAll(filepath.Join(out, "media"), 0o755); err != nil {
			return err
		}
	}
	for _, m := range doc.Media {
		if err := os.WriteFile(filepath.Join(out, "media", m.Name), m.Data, 0o644); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(out, "index.html"), []byte(doc.HTML), 0o644)
}
