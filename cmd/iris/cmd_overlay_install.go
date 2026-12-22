package main

import (
	"flag"
	"fmt"
	"strings"

	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/lifecycle"
)

type multiFlag []string

func (f *multiFlag) String() string         { return strings.Join(*f, ",") }
func (f *multiFlag) Set(value string) error { *f = append(*f, value); return nil }

func cmdOverlayInstall(e *env, args []string) int {
	const cmd = "iris overlay install"
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	var pins multiFlag
	flags.Var(&pins, "pin", "Exact package to copy; repeat for dependencies (default: the book's selected pins)")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: iris overlay install [--pin id@version ...] [book-path]")
		fmt.Fprintln(flags.Output(), "")
		fmt.Fprintln(flags.Output(), "Copies exact package versions into this book without enabling them;")
		fmt.Fprintln(flags.Output(), "`iris overlay select` enables them. A version this iris does not include is")
		fmt.Fprintln(flags.Output(), "downloaded and verified first (network).")
	}
	if err := parseBookFlags(e, flags, args, 0); err != nil {
		return flagExitCode(err)
	}
	if err := checkPins(pins...); err != nil {
		return failed(e, cmd, err)
	}
	root, cfg, code := openBookConfig(e, cmd, firstArg(flags))
	if code != 0 {
		return code
	}
	if len(pins) == 0 {
		pins = cfg.SelectedPins()
	}
	snaps := []overlay.Snapshot{}
	for _, pin := range pins {
		snap, err := distributionSnapshot(pin)
		if err != nil {
			return failed(e, cmd, err)
		}
		snaps = append(snaps, snap)
	}
	if err := installOverlaySnapshots(root, snaps); err != nil {
		return failed(e, cmd, err)
	}
	for _, snap := range snaps {
		fmt.Fprintf(e.Out, "Copied %s to Book (%s). Selection unchanged.\n", snap.Pin, snap.SHA256)
	}
	return 0
}

// checkPins refuses a package version that isn't written id@version.
func checkPins(pins ...string) error {
	for _, pin := range pins {
		if !overlay.ValidPin(pin) {
			return usagef("%q is not a package version (want id@version)", pin)
		}
	}
	return nil
}

func cmdOverlaySelect(e *env, args []string) int {
	const cmd = "iris overlay select"
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	var pins multiFlag
	flags.Var(&pins, "pin", "Exact enabled package; repeat to select the complete set")
	off := flags.Bool("off", false, "Disable all optional packages; retain snapshots and source records")
	dry := flags.Bool("dry-run", false, "Preview dependencies, definitions and recorded provenance without writing")
	asJSON := flags.Bool("json", false, "Print the result as JSON instead of text, with before/after and impact")
	revision := flags.String("revision", "", "Apply only if inputs and impact match this preview revision")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: iris overlay select (--pin id@version ... | --off) [--dry-run] [--json] [--revision HASH] [book-path]")
		fmt.Fprintln(flags.Output(), "")
		fmt.Fprintln(flags.Output(), "Sets the complete set of packages this book enables, from versions already")
		fmt.Fprintln(flags.Output(), "installed in it; --off enables none. --dry-run previews what changes and")
		fmt.Fprintln(flags.Output(), "returns a revision; --revision applies only that reviewed selection. Offline.")
	}
	if err := parseBookFlags(e, flags, args, 0); err != nil {
		return flagExitCode(err)
	}
	if (*off && len(pins) != 0) || (!*off && len(pins) == 0) || flags.NArg() > 1 {
		return failed(e, cmd, usagef("select requires --pin entries or --off and at most one book path"))
	}
	if err := checkPins(pins...); err != nil {
		return failed(e, cmd, err)
	}
	root, _, code := openBookConfig(e, cmd, firstArg(flags))
	if code != 0 {
		return code
	}
	var preview lifecycle.Preview
	var err error
	if *dry {
		preview, err = previewOverlaySelection(root, pins)
	} else {
		preview, err = applyOverlaySelection(root, pins, *revision)
	}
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
		return failed(e, cmd, err)
	}
	if !preview.CanApply {
		return 1
	}
	return 0
}

func printOverlaySelection(e *env, p lifecycle.Preview) {
	fmt.Fprintf(e.Out, "Enabled packages: %v -> %v.\n", p.Before, p.After)
	if p.LocalSource != "" || p.LocalSourceAfter != "" {
		fmt.Fprintf(e.Out, "Local definition: %s (trusted: %t) -> %s (trusted: %t).\n", p.LocalSource, p.LocalTrusted, p.LocalSourceAfter, p.LocalTrustedAfter)
	}
	if len(p.Copies) != 0 {
		fmt.Fprintf(e.Out, "Copies to retain in Book: %v.\n", p.Copies)
	}
	for _, tests := range p.GoldenTests {
		fmt.Fprintf(e.Out, "  %s package fixture tests: %d/%d passed.\n", tests.Pin, tests.Passed, tests.Cases)
	}
	for _, dependency := range p.Dependencies {
		least := ""
		if len(dependency.Versions) != 0 {
			least = dependency.Versions[0]
		}
		fmt.Fprintf(e.Out, "  %s requires %s %s or later; selected %q (satisfied: %t).\n", dependency.Package, dependency.Requires, least, dependency.Selected, dependency.Satisfied)
	}
	for _, change := range p.Changes {
		before, after := "absent", "absent"
		if change.Before != nil {
			before = change.Before.Source
		}
		if change.After != nil {
			after = change.After.Source
		}
		fmt.Fprintf(e.Out, "  %s %s: %s -> %s\n", change.Kind, change.ID, before, after)
	}
	fmt.Fprintf(e.Out, "Recorded provenance: %d results, %d affected by deactivation.\n", p.RetainedResults, len(p.AffectedResults))
	for _, result := range p.AffectedResults {
		fmt.Fprintf(e.Out, "  %s view=%q line=%d field=%s\n", result.Path, result.View, result.Line, result.Field)
		for _, source := range result.Sources {
			fmt.Fprintf(e.Out, "    %s: %s", source.Identity, source.State)
			if source.Trusted != nil {
				fmt.Fprintf(e.Out, " (trusted: %t)", *source.Trusted)
			}
			fmt.Fprintln(e.Out)
			for _, parent := range source.Parents {
				fmt.Fprintf(e.Out, "      original parent %s: %s\n", parent.Identity, parent.State)
			}
		}
	}
	for _, diagnostic := range p.Diagnostics {
		fmt.Fprintf(e.Out, "%s: %s: %s\n", diagnostic.Severity, diagnostic.Code, diagnostic.Message)
	}
	fmt.Fprintf(e.Out, "Core checks remain active. Ledger and historical replay were not evaluated. Revision: %s\n", p.Revision)
	if p.Applied {
		fmt.Fprintln(e.Out, "Selection applied. Retained definitions and recorded results are preserved.")
	}
}
