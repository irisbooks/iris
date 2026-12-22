package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/lifecycle"
)

// loadTrustedBookLayer merges the book layer onto published when it
// exists, loads, and is trusted (or is trusted now, when ask is given).
// Untrusted layers leave published behavior available with a warning. A trusted
// layer that cannot load stops the book (overlay.book-layer-stopped): running
// without it would silently substitute different behavior. The layer runs on
// the book's packages whatever its extends records, so an interrupted upgrade
// never stops a book this way.
func loadTrustedBookLayer(bookPath string, published *overlay.Overlay, ask *env) (*overlay.Overlay, []book.Issue) {
	if !lifecycle.HasLayer(bookPath) {
		return published, nil
	}
	manifest := book.DirOverlays + "/overlay.yaml"
	merged, err := overlay.LoadBookLayer(os.DirFS(bookPath), book.DirOverlays, published)
	if err != nil {
		if sha, _, hashErr := overlay.RetainBookLayer(os.DirFS(bookPath), overlay.ParentPins(published)); hashErr == nil && isTrustedOverlay(bookPath, sha) {
			return nil, []book.Issue{book.NewIssue("error", manifest, bookmsg.OverlayBookLayerStopped, map[string]any{"err": err.Error()})}
		}
		return published, []book.Issue{book.NewIssue("warning", manifest, bookmsg.OverlayBookLayerError,
			map[string]any{"err": err.Error()})}
	}
	if isTrustedOverlay(bookPath, merged.BookSHA) {
		return merged, nil
	}
	if ask != nil && promptTrustOverlay(ask, bookPath, merged) {
		if err := recordTrustedOverlay(bookPath, merged.BookSHA); err != nil {
			fmt.Fprintf(ask.Err, "iris: could not record trust: %v\n", err)
		}
		return merged, nil
	}
	return published, []book.Issue{book.NewIssue("warning", manifest, bookmsg.OverlayBookLayerUntrusted,
		map[string]any{"sha": merged.BookSHA})}
}

// bookLayerFiles lists the layer's files, book-relative.
func bookLayerFiles(bookPath, dir string) []string {
	var out []string
	root := filepath.Join(bookPath, filepath.FromSlash(dir))
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(bookPath, p)
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	return out
}

func describeBookLayer(w io.Writer, bookPath string, merged *overlay.Overlay, dir string) {
	if dir == book.DirOverlays {
		fmt.Fprintf(w, "This book carries its own overlay layer (book:%s):\n", merged.BookSHA)
	} else {
		fmt.Fprintf(w, "Retained local overlay (book:%s), with original parents %s:\n", merged.BookSHA, merged.Pin())
	}
	for _, f := range bookLayerFiles(bookPath, dir) {
		fmt.Fprintf(w, "  %s\n", f)
	}
	n := 0
	for _, r := range merged.Rules {
		if r.Layer == "book" {
			n++
		}
	}
	nr, nd := 0, 0
	for _, r := range merged.Recipes {
		if r.Layer == "book" {
			nr++
		}
	}
	for _, d := range merged.Derivations {
		if d.Layer == "book" {
			nd++
		}
	}
	fmt.Fprintf(w, "  %d rule(s), %d recipe(s), %d derivation(s) on top of %s.\n", n, nr, nd, merged.Pin())
	fmt.Fprintln(w, "  Its rules can refuse writes and its recipes can propose figures on this machine;")
	fmt.Fprintln(w, "  they cannot read files, reach the network, or change the engine's own checks.")
}

func promptTrustOverlay(e *env, bookPath string, merged *overlay.Overlay) bool {
	describeBookLayer(e.Err, bookPath, merged, book.DirOverlays)
	fmt.Fprint(e.Err, "Trust it on this machine? [y/N] ")
	line, _ := bufio.NewReader(e.In).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	return false
}

// cmdOverlayTrust records the current layer or an exact retained local source
// as trusted, without a prompt. This is the explicit form for scripts and
// MCP-only setups that never see a terminal.
func cmdOverlayTrust(e *env, args []string) int {
	const cmd = "iris overlay trust"
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	source := fs.String("source", "", "Exact retained book:HASH to trust for historical replay; selection unchanged")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s [--source book:HASH] [book-path]\n", cmd)
		fmt.Fprintln(fs.Output(), "Trust the current local layer, or one retained local definition and its original parents, on this machine.")
		fmt.Fprintln(fs.Output(), "Does not activate packages, change book sources, or transfer trust to another machine.")
	}
	if err := parseBookFlags(e, fs, args, 0); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() > 1 || *source != "" && !strings.HasPrefix(*source, "book:") {
		fs.Usage()
		return 2
	}
	bookPath, code := resolveBookPath(cmd, firstArg(fs), e.Err)
	if code != 0 {
		return code
	}
	cfg, err := book.ParseConfigFile(filepath.Join(bookPath, book.FileBook))
	if err != nil {
		fmt.Fprintf(e.Err, "%s: %v\n", cmd, err)
		return 1
	}
	dir := book.DirOverlays
	var merged *overlay.Overlay
	if *source != "" {
		// Explicit trust may inspect only the requested retained identity. Its
		// content hash and exact original parents must verify before recording it.
		retained := bookOverlaySource(bookPath)
		retained.TrustedLocal = func(sha string) bool { return *source == "book:"+sha }
		merged, err = retained.Lookup(*source)
		if err == nil && *source != "book:"+merged.BookSHA {
			err = fmt.Errorf("retained local definition changed while checking; inspect it again")
		}
		if err == nil {
			dir = filepath.ToSlash(filepath.Join(book.DirOverlayPackages, "local", merged.BookSHA, book.DirOverlays))
		}
	} else {
		if !lifecycle.HasLayer(bookPath) {
			fmt.Fprintf(e.Err, "%s: this book has no %s/overlay.yaml\n", cmd, book.DirOverlays)
			return 1
		}
		published, _ := publishedOverlay(bookPath, cfg)
		merged, err = overlay.LoadBookLayer(os.DirFS(bookPath), book.DirOverlays, published)
	}
	if err != nil {
		fmt.Fprintf(e.Err, "%s: %v\n", cmd, err)
		return 1
	}
	describeBookLayer(e.Out, bookPath, merged, dir)
	if isTrustedOverlay(bookPath, merged.BookSHA) {
		fmt.Fprintln(e.Out, "Already trusted on this machine.")
		return 0
	}
	if err := recordTrustedOverlay(bookPath, merged.BookSHA); err != nil {
		fmt.Fprintf(e.Err, "%s: %v\n", cmd, err)
		return 1
	}
	fmt.Fprintf(e.Out, "Trusted: book:%s recorded for this folder on this machine.\n", merged.BookSHA)
	return 0
}
