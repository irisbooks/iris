package main

import (
	"flag"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
)

// openBookConfig resolves the book at arg and parses its config — what
// fetch and upgrade need, without resolving (or trust-prompting) an overlay.
func openBookConfig(e *env, cmd, arg string) (string, book.Config, int) {
	bookPath, code := resolveBookPath(cmd, arg, e.Err)
	if code != 0 {
		return "", book.Config{}, code
	}
	if !book.IsBook(bookPath) {
		fmt.Fprintf(e.Err, "%s: %v\n", cmd, &book.NotBookError{Path: bookPath})
		return "", book.Config{}, 1
	}
	cfg, err := book.ParseConfigFile(filepath.Join(bookPath, book.FileBook))
	if err != nil {
		fmt.Fprintf(e.Err, "%s: %v\n", cmd, err)
		return "", book.Config{}, 1
	}
	return bookPath, cfg, 0
}

// cmdOverlayFetch fetches the published version the book pins when this
// iris does not embed it — typically a book cloned from someone on a
// newer version. It never changes the book.
func cmdOverlayFetch(e *env, args []string) int {
	const cmd = "iris overlay fetch"
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s [book-path]\n", cmd)
		fmt.Fprintln(fs.Output(), "Download and verify the package versions config/book.yaml pins, when this iris does not have them (network).")
	}
	if err := parseBookFlags(e, fs, args, 0); err != nil {
		return flagExitCode(err)
	}
	_, cfg, code := openBookConfig(e, cmd, firstArg(fs))
	if code != 0 {
		return code
	}
	if cfg.Overlays != nil {
		if cfg.Overlay != "" {
			fmt.Fprintln(e.Err, "use overlays or overlay, not both")
			return 1
		}
		if len(cfg.Overlays) == 0 {
			fmt.Fprintln(e.Out, "No optional packages selected. Nothing to fetch.")
			return 0
		}
		for _, pin := range cfg.Overlays {
			if code := fetchPin(e, cmd, pin); code != 0 {
				return code
			}
		}
		// The set must hold together from what this iris now has, built in
		// or fetched. The download folder alone lacks the built-in versions.
		if _, _, err := overlay.ResolveChecked(cfg, distributionSource{}); err != nil {
			fmt.Fprintln(e.Err, err)
			return 1
		}
		return 0
	}
	pin := cfg.Overlay
	if pin == "" {
		fmt.Fprintln(e.Out, "No optional packages selected. Nothing to fetch.")
		return 0
	}
	if !overlay.ValidPin(pin) {
		fmt.Fprintln(e.Err, "overlay requires an exact package pin")
		return 1
	}
	return fetchPin(e, cmd, pin)
}

// fetchPin makes one pinned version available and says how: it downloads
// only a version this iris neither has built in nor has fetched before.
func fetchPin(e *env, cmd, pin string) int {
	if o, _ := overlay.EmbeddedVersion(pin); o != nil {
		fmt.Fprintf(e.Out, "%s is built into this iris. Nothing to fetch.\n", pin)
		return 0
	}
	if _, err := distributionOverlay(pin); err == nil {
		fmt.Fprintf(e.Out, "%s is already fetched and verified.\n", pin)
		return 0
	}
	o, err := fetchOverlay(pin)
	if err != nil {
		fmt.Fprintf(e.Err, "%s: %v\n", cmd, err)
		return 1
	}
	fmt.Fprintf(e.Out, "Fetched and verified %s.\n", o.Pin())
	return 0
}

// cmdOverlayUpgrade reviews and applies a complete candidate through the same
// frozen dependency/definition/provenance preview as explicit selection.
func cmdOverlayUpgrade(e *env, args []string) int {
	const cmd = "iris overlay upgrade"
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	to := flags.String("to", "", "Replace an already selected package with this exact version; omitted checks latest releases")
	dry := flags.Bool("dry-run", false, "Preview impact and package fixture tests without writing book files (distribution cache may be filled)")
	asJSON := flags.Bool("json", false, "Print the result as JSON instead of text, with the upgrade's impact")
	revision := flags.String("revision", "", "Apply only this reviewed upgrade revision")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: iris overlay upgrade [--to id@version] [--dry-run] [--json] [--revision HASH] [book-path]")
		fmt.Fprintln(flags.Output(), "")
		fmt.Fprintln(flags.Output(), "Checks the published releases of the book's selected packages and moves its")
		fmt.Fprintln(flags.Output(), "pins to newer versions (network). --dry-run previews the impact and runs the")
		fmt.Fprintln(flags.Output(), "packages' tests; --revision applies only that reviewed upgrade.")
	}
	if err := parseBookFlags(e, flags, args, 0); err != nil {
		return flagExitCode(err)
	}
	if flags.NArg() > 1 {
		flags.Usage()
		return 2
	}
	root, _, code := openBookConfig(e, cmd, firstArg(flags))
	if code != 0 {
		return code
	}
	preview, err := runOverlayUpgrade(root, *to, *dry, *revision)
	if preview.Revision != "" {
		if *asJSON {
			if code := emitJSON(e, preview); code != 0 {
				return code
			}
		} else {
			printOverlaySelection(e, preview)
		}
	}
	if err != nil {
		fmt.Fprintln(e.Err, err)
		return 1
	}
	if !preview.CanApply {
		return 1
	}
	if !*asJSON && preview.Applied {
		fmt.Fprintf(e.Out, "Pinned %s. Historical sources are retained. Run iris validate, then sync explicitly.\n", strings.Join(preview.After, ", "))
	}
	return 0
}
