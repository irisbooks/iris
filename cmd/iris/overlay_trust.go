package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/filelock"
	"github.com/irisbooks/iris/internal/userconfig"
	"github.com/irisbooks/iris/overlay"
)

// Trust for the book layer.
//
// A book's config/overlays/ may have been written by anyone with write
// access — the user's LLM, a colleague, whoever shared the clone. Its
// rules and recipes run on this machine, so the first time a CLI meets a
// given version of it, it shows the content hash and the files and asks
// once — the same posture as VS Code workspace trust. The answer is
// recorded for this user, outside every book, keyed by the book folder's
// real absolute path and the layer sha (a changed layer is a new sha and
// asks again; a moved folder asks again). Nothing inside the book folder
// counts as consent: a shared folder could carry any file its author wants.
// Non-interactive callers (the MCP server, --json) never prompt: they use
// the published overlay only and say why, until `iris overlay trust`
// records the layer.
const trustStoreName = "trusted-overlays"

// trustRecordKey stands for this book's trust record in selection snapshots,
// so a trust change between preview and apply changes the revision.
const trustRecordKey = "user-config:" + trustStoreName

// trustStoreOverride replaces the store's location in tests, which must
// never write the developer's own trust record.
var trustStoreOverride string

// trustStorePath sits next to the CLI's credentials and config.
func trustStorePath() (string, error) {
	if trustStoreOverride != "" {
		return trustStoreOverride, nil
	}
	dir, err := userconfig.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, trustStoreName), nil
}

// trustBookKey is the folder's real absolute path: a record never follows a
// copy, clone or symlink to another folder.
func trustBookKey(bookPath string) (string, error) {
	abs, err := filepath.Abs(bookPath)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	if strings.ContainsAny(abs, "\t\r\n") {
		return "", fmt.Errorf("book path %q contains a tab or line break; trust cannot be recorded for it", abs)
	}
	return abs, nil
}

// trustedOverlaySHAs lists the layer shas this user trusted for the book, one
// per line.
func trustedOverlaySHAs(bookPath string) string {
	key, err := trustBookKey(bookPath)
	if err != nil {
		return ""
	}
	path, err := trustStorePath()
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var out strings.Builder
	for _, line := range strings.Split(string(b), "\n") {
		if sha, p, ok := strings.Cut(line, "\t"); ok && sha != "" && p == key {
			out.WriteString(sha + "\n")
		}
	}
	return out.String()
}

func bookLayerPresent(bookPath string) bool {
	_, err := os.Stat(filepath.Join(bookPath, filepath.FromSlash(book.DirOverlays), "overlay.yaml"))
	return err == nil
}

// loadTrustedBookLayer merges the book layer onto published when it
// exists, loads, and is trusted (or is trusted now, when ask is given).
// Untrusted layers leave published behavior available with a warning. A trusted
// layer that cannot load stops the book (overlay.book-layer-stopped): running
// without it would silently substitute different behavior. The layer runs on
// the book's packages whatever its extends records, so an interrupted upgrade
// never stops a book this way.
func loadTrustedBookLayer(bookPath string, published *overlay.Overlay, ask *env) (*overlay.Overlay, []book.Issue) {
	if !bookLayerPresent(bookPath) {
		return published, nil
	}
	manifest := book.DirOverlays + "/overlay.yaml"
	merged, err := overlay.LoadBookLayer(os.DirFS(bookPath), book.DirOverlays, published)
	if err != nil {
		if sha, _, hashErr := overlay.RetainBookLayer(os.DirFS(bookPath), overlay.ParentPins(published)); hashErr == nil && isTrustedOverlay(bookPath, sha) {
			return nil, []book.Issue{book.NewIssue("error", manifest, book.MsgOverlayBookLayerStopped, map[string]any{"err": err.Error()})}
		}
		return published, []book.Issue{book.NewIssue("warning", manifest, book.MsgOverlayBookLayerError,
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
	return published, []book.Issue{book.NewIssue("warning", manifest, book.MsgOverlayBookLayerUntrusted,
		map[string]any{"sha": merged.BookSHA})}
}

func isTrustedOverlay(bookPath, sha string) bool {
	if sha == "" {
		return false
	}
	for _, line := range strings.Split(trustedOverlaySHAs(bookPath), "\n") {
		if line == sha {
			return true
		}
	}
	return false
}

func recordTrustedOverlay(bookPath, sha string) error {
	if sha == "" || strings.ContainsAny(sha, " \t\r\n") {
		return fmt.Errorf("invalid layer hash %q", sha)
	}
	if isTrustedOverlay(bookPath, sha) {
		return nil
	}
	key, err := trustBookKey(bookPath)
	if err != nil {
		return err
	}
	p, unlock, err := lockTrustStore()
	if err != nil {
		return err
	}
	defer unlock()
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "%s\t%s\n", sha, key)
	return err
}

// lockTrustStore holds the trust store against other iris processes, which
// may record trust for other books meanwhile, and returns its path.
func lockTrustStore() (string, func(), error) {
	p, err := trustStorePath()
	if err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", nil, err
	}
	unlock, err := filelock.Lock(context.Background(), p+".lock")
	return p, unlock, err
}

// forgetTrustedOverlay removes one record this process added, for rollback.
// It rewrites the store under its lock, through a temporary file of its own,
// so a record another process adds is never lost.
func forgetTrustedOverlay(bookPath, sha string) error {
	key, err := trustBookKey(bookPath)
	if err != nil {
		return err
	}
	p, unlock, err := lockTrustStore()
	if err != nil {
		return err
	}
	defer unlock()
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	var keep strings.Builder
	for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		if line != "" && line != sha+"\t"+key {
			keep.WriteString(line + "\n")
		}
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".trust-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(keep.String()); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), p)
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
		if !bookLayerPresent(bookPath) {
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
