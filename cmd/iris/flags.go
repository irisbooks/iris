package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// bookSelectorHelp is the one place help explains how a local book is chosen.
const bookSelectorHelp = "Book: --book-path PATH or the positional book folder; otherwise the nearest book at or above the current directory."

// helpFlagRecorder, when set, receives each flag set parseFlagsHelp prints
// help for. `--help --json` uses it to read flags from their source.
var helpFlagRecorder func(*flag.FlagSet)

// parseFlags gives every command the same argument ordering and help contract.
// Flag values still follow Go's flag rules; -- ends option parsing. Help goes
// to e.Out; a usage error, and what the command later writes to fs.Output(),
// to e.Err.
func parseFlags(e *env, fs *flag.FlagSet, args []string) error {
	fs.SetOutput(e.Err)
	return parseFlagsTo(fs, args, e.Out)
}

func parseFlagsTo(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	return parseFlagsHelp(fs, args, stdout, "")
}

// parseFlagsHelp parses like parseFlagsTo. On --help it also guarantees that
// the page lists every flag (a command's own Usage need not call
// PrintDefaults) and ends with footer when one is given.
func parseFlagsHelp(fs *flag.FlagSet, args []string, stdout io.Writer, footer string) error {
	valueFlags := make(map[string]bool)
	fs.VisitAll(func(f *flag.Flag) { valueFlags[f.Name] = flagTakesValue(f) })
	// Help and usage list flags as --name, the form the docs use; Go's flag
	// package prints -name. Both parse alike.
	output := fs.Output()
	if _, wrapped := output.(longFlagWriter); !wrapped {
		output = longFlagWriter{output}
	}
	if msg := separateSwitchValue(fs.Name(), args, valueFlags); msg != "" {
		fmt.Fprintln(output, msg)
		fs.SetOutput(output)
		return errSeparateSwitchValue
	}
	var diagnostics bytes.Buffer
	fs.SetOutput(&diagnostics)
	err := fs.Parse(hoistFlags(args, valueFlags))
	if err == flag.ErrHelp {
		if helpFlagRecorder != nil {
			helpFlagRecorder(fs)
		}
		var defaults bytes.Buffer
		fs.SetOutput(&defaults)
		fs.PrintDefaults()
		if defaults.Len() > 0 {
			if page, ok := withFlagsHeader(diagnostics.Bytes(), defaults.Bytes()); ok {
				diagnostics.Reset()
				diagnostics.Write(page)
			} else {
				diagnostics.WriteString("\nFlags:\n")
				diagnostics.Write(defaults.Bytes())
			}
		}
		if footer != "" {
			diagnostics.WriteString("\n" + footer + "\n")
		}
	}
	if hint := flagHint(fs, err); hint != "" {
		// One line naming the flag it most likely meant, instead of the page.
		diagnostics.Reset()
		diagnostics.WriteString(hint)
	}
	fs.SetOutput(output)
	if err == flag.ErrHelp {
		_, _ = io.Copy(longFlagWriter{stdout}, &diagnostics)
	} else {
		_, _ = io.Copy(output, &diagnostics)
	}
	return err
}

// flagsHeader is a heading line over a flag list: "Flags:" or a qualified
// one such as "Flags (default form):".
var flagsHeader = regexp.MustCompile(`(?m)^Flags[^\n]*:\n(\n)?$`)

// withFlagsHeader returns page with a "Flags:" heading over the flag list
// a command's own Usage printed, so every page heads its flags alike. ok is
// false when page does not contain the list.
func withFlagsHeader(page, defaults []byte) ([]byte, bool) {
	at := bytes.Index(page, defaults)
	if at < 0 {
		return nil, false
	}
	before := page[:at]
	if loc := flagsHeader.FindIndex(before); loc != nil && loc[1] == len(before) {
		return page, true
	}
	header := "\nFlags:\n"
	switch {
	case len(before) == 0:
		header = "Flags:\n"
	case bytes.HasSuffix(before, []byte("\n\n")):
		header = "Flags:\n"
	case !bytes.HasSuffix(before, []byte("\n")):
		header = "\n\nFlags:\n"
	}
	out := append(append(append([]byte{}, before...), header...), page[at:]...)
	return out, true
}

// addJSONFlag adds --json: print the result as JSON instead of text. Text
// is rendered from the same JSON, so both hold the same facts.
func addJSONFlag(fs *flag.FlagSet) *bool {
	return fs.Bool("json", false, "Print the result as JSON instead of text")
}

func flagExitCode(err error) int {
	if err == flag.ErrHelp {
		return 0
	}
	return 2
}

// parseBookFlags preserves the positional book path while offering an explicit,
// unambiguous selector. resourceArgs is the number of positional record selectors.
func parseBookFlags(e *env, fs *flag.FlagSet, args []string, resourceArgs int) error {
	bookPath := fs.String("book-path", "", "Local book folder; alternative to the positional book path")
	fs.SetOutput(e.Err)
	if err := parseFlagsHelp(fs, args, e.Out, bookSelectorHelp); err != nil {
		return err
	}
	if fs.NArg() > resourceArgs+1 || (*bookPath != "" && fs.NArg() > resourceArgs) {
		err := fmt.Errorf("choose --book-path or one positional book path")
		fmt.Fprintf(fs.Output(), "%s: %v\n", fs.Name(), err)
		return err
	}
	if *bookPath != "" {
		return fs.Parse(append(append([]string{"--"}, fs.Args()...), *bookPath))
	}
	return nil
}

func addCloudBookFlag(fs *flag.FlagSet) {
	fs.String("book-id", "", "Cloud book ID; alternative to the positional ID or IRIS_BOOK")
}

func cloudBookFlag(fs *flag.FlagSet) string {
	if f := fs.Lookup("book-id"); f != nil {
		return f.Value.String()
	}
	return ""
}

// flagTakesValue reports whether f needs a value (--name VALUE) rather than
// being a boolean switch (--name, or --name=false).
func flagTakesValue(f *flag.Flag) bool {
	boolean, ok := f.Value.(interface{ IsBoolFlag() bool })
	return !ok || !boolean.IsBoolFlag()
}

// flagHint is the diagnostic for an undefined flag with a likely match:
// Go's own message, then the flag it most likely meant.
func flagHint(fs *flag.FlagSet, err error) string {
	if err == nil {
		return ""
	}
	name, ok := strings.CutPrefix(err.Error(), "flag provided but not defined: -")
	if !ok {
		return ""
	}
	// Removed flags that notes written for earlier releases still pass.
	if why, ok := removedFlags[strings.TrimLeft(name, "-")]; ok {
		return fmt.Sprintf("%s: --%s is not needed: %s\n", fs.Name(), strings.TrimLeft(name, "-"), why)
	}
	var names []string
	fs.VisitAll(func(f *flag.Flag) {
		if !isUnlistedFlag(f) {
			names = append(names, f.Name)
		}
	})
	best := nearestName(strings.TrimLeft(name, "-"), names)
	if best == "" {
		return ""
	}
	return fmt.Sprintf("%s: %v. Did you mean `--%s`?\n", fs.Name(), err, best)
}

// unlistedUsage starts the usage text of a flag that parses but is left out
// of help: it belongs to a feature that has not shipped (accounting views).
// Help output drops its block; --help --json and flag hints skip it.
const unlistedUsage = "\x00unlisted\x00 "

// unlistFlags keeps the named flags working but out of help.
func unlistFlags(fs *flag.FlagSet, names ...string) {
	for _, name := range names {
		if f := fs.Lookup(name); f != nil && !isUnlistedFlag(f) {
			f.Usage = unlistedUsage + f.Usage
		}
	}
}

func isUnlistedFlag(f *flag.Flag) bool { return strings.HasPrefix(f.Usage, unlistedUsage) }

// printedFlag is one flag as flag.PrintDefaults writes it: its name line
// and the indented usage lines under it.
var printedFlag = regexp.MustCompile(`(?m)^  -[^\n]*\n(?:    \t[^\n]*\n)*`)

// dropUnlistedFlags removes the printed blocks of unlisted flags.
func dropUnlistedFlags(p []byte) []byte {
	if !bytes.Contains(p, []byte(unlistedUsage)) {
		return p
	}
	return printedFlag.ReplaceAllFunc(p, func(block []byte) []byte {
		if bytes.Contains(block, []byte(unlistedUsage)) {
			return nil
		}
		return block
	})
}

// removedFlags are flags earlier releases took, with why none is needed now.
// Hints only: the flags do not parse.
var removedFlags = map[string]string{
	"year":             "a book covers one fiscal year, and this command covers the book's.",
	"no-user-defaults": "iris init never reads account settings; it works offline.",
}

// errSeparateSwitchValue is a switch flag given its value as the next
// argument; the message says how to write it.
var errSeparateSwitchValue = errors.New("switch flag with a separate value")

// separateSwitchValue explains `--json false`: Go's flag package would turn
// the switch on and read "false" as an argument (a book path, say), so the
// command fails somewhere unrelated. "" when args have no such pair.
func separateSwitchValue(command string, args []string, valueFlags map[string]bool) string {
	for i, arg := range args {
		if arg == "--" {
			return ""
		}
		if len(arg) < 2 || arg[0] != '-' || strings.Contains(arg, "=") || i+1 == len(args) {
			continue
		}
		name := strings.TrimLeft(arg, "-")
		takesValue, known := valueFlags[name]
		if next := args[i+1]; known && !takesValue && (next == "true" || next == "false") {
			return fmt.Sprintf("%s: --%s is a switch and takes no separate value: write --%s, or --%s=false to turn it off", command, name, name, name)
		}
	}
	return ""
}

// goFlagLine is a flag line as Go's flag package prints it: "  -name".
var goFlagLine = regexp.MustCompile(`(?m)^  -([A-Za-z])`)

// longFlagWriter rewrites Go's "  -name" flag lines to "  --name".
type longFlagWriter struct{ w io.Writer }

func (l longFlagWriter) Write(p []byte) (int, error) {
	if _, err := l.w.Write(goFlagLine.ReplaceAll(dropUnlistedFlags(p), []byte("  --$1"))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// hoistFlags reorders args so every "-flag [value]" token precedes the
// positionals — Go's flag package stops parsing at the first non-flag
// argument, which would otherwise reject `resolve <path> --keep cloud`.
// Flags that consume a following value must be listed in valueFlags
// (by bare name, no dashes); "--flag=value" needs no entry.
func hoistFlags(args []string, valueFlags map[string]bool) []string {
	var flags, positionals []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positionals = append(positionals, args[i+1:]...)
			return append(append(flags, "--"), positionals...)
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			positionals = append(positionals, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if !strings.Contains(name, "=") && valueFlags[name] && i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return append(flags, positionals...)
}
