//go:build !js

package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
)

// helpPaths returns every command's path, walking the command tree:
// top-level commands in `iris --help` order, each followed by its subcommands.
func helpPaths() []string { return helpSubtree("")[1:] }

// helpSubtree returns path and every path under it, in tree order. The root,
// `iris --help` itself, is "".
func helpSubtree(path string) []string {
	paths := []string{path}
	for _, child := range helpChildren(path) {
		paths = append(paths, helpSubtree(child)...)
	}
	return paths
}

// helpChildren returns the paths of the subcommands directly under path.
func helpChildren(path string) []string {
	level := commands
	for _, name := range strings.Fields(path) {
		node := findSubcommand(level, name)
		if node == nil {
			return nil
		}
		level = node.subcommands
	}
	var children []string
	for _, sub := range level {
		if sub.group == groupUnlisted || sub.run == nil {
			continue
		}
		children = append(children, joinCommand(path, sub.name))
	}
	return children
}

func joinCommand(path, name string) string {
	if path == "" {
		return name
	}
	return path + " " + name
}

// helpCatalog is what `--help --json` returns: the pages, with their
// boundaries, flags and subcommands as data. One page, or with --full the
// page and every page under it.
type helpCatalog struct {
	Version string     `json:"version"`
	Pages   []helpPage `json:"pages"`
}

type helpPage struct {
	// Command is the path after `iris`, e.g. "report tb"; "" is `iris --help`.
	Command string `json:"command"`
	// Text is the page exactly as `iris <command> --help` prints it.
	Text string `json:"text"`
	// Flags come from the flag set the command parses, the same source as
	// the page's flag list. A page that only routes to subcommands has none.
	// What each flag does is in Text.
	Flags       []helpFlag `json:"flags"`
	Subcommands []string   `json:"subcommands,omitempty"`
}

type helpFlag struct {
	Name       string `json:"name"`
	TakesValue bool   `json:"takesValue"`
	// ValueName is the placeholder the page prints after the flag
	// ("string", "int", "duration", or a word from the usage text).
	ValueName string `json:"valueName,omitempty"`
}

// helpRequest is `iris [command …] --help` with --full (the page and every
// page under it) or --json (the pages as data). A plain --help is left to
// the command, which prints its own page.
type helpRequest struct {
	path       string
	full, json bool
}

// parseHelpRequest reads a help request from args, flags in any order. The
// command path is the leading words that name subcommands. An unknown
// top-level command is no request, so the caller reports it.
func parseHelpRequest(args []string) (helpRequest, bool) {
	var req helpRequest
	help, walking, level := false, true, commands
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if len(arg) > 1 && strings.HasPrefix(arg, "-") {
			name, value, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
			on := true
			if hasValue {
				on, _ = strconv.ParseBool(value)
			}
			switch name {
			case "h", "help":
				help = on
			case "full":
				req.full = on
			case "json":
				req.json = on
			}
			continue
		}
		if !walking {
			continue
		}
		if sub := findSubcommand(level, arg); sub != nil {
			req.path, level = joinCommand(req.path, arg), sub.subcommands
			continue
		}
		if req.path == "" {
			return req, false
		}
		walking = false
	}
	return req, help && (req.full || req.json)
}

func runHelpRequest(req helpRequest, stdout, stderr io.Writer) int {
	paths := []string{req.path}
	if req.full {
		paths = helpSubtree(req.path)
	}
	catalog := helpCatalog{Version: version}
	for _, path := range paths {
		page, err := captureHelpPage(path)
		if err != nil {
			fmt.Fprintln(stderr, "iris:", err)
			return 1
		}
		catalog.Pages = append(catalog.Pages, page)
	}
	if req.json {
		if err := writeOutputJSON(stdout, catalog); err != nil {
			fmt.Fprintln(stderr, "iris:", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "IrisBooks command help · iris %s · %d pages\n", catalog.Version, len(catalog.Pages))
	fmt.Fprintln(stdout, `Each page starts with a "## iris <command>" line; add --json for the pages with their flags as data.`)
	for _, page := range catalog.Pages {
		fmt.Fprintf(stdout, "\n## %s\n%s", strings.TrimSpace("iris "+page.Command), page.Text)
		if !strings.HasSuffix(page.Text, "\n") {
			fmt.Fprintln(stdout)
		}
	}
	return 0
}

// captureHelpPage runs `iris <path> --help` with stdout and stderr captured,
// recording the flags parseFlagsHelp prints on the way.
func captureHelpPage(path string) (helpPage, error) {
	page := helpPage{Command: path, Flags: []helpFlag{}, Subcommands: helpChildren(path)}
	seen := map[string]bool{}
	helpFlagRecorder = func(fs *flag.FlagSet) {
		fs.VisitAll(func(f *flag.Flag) {
			if seen[f.Name] || isUnlistedFlag(f) {
				return
			}
			seen[f.Name] = true
			valueName, _ := flag.UnquoteUsage(f)
			takesValue := flagTakesValue(f)
			if !takesValue {
				valueName = ""
			}
			page.Flags = append(page.Flags, helpFlag{Name: f.Name, TakesValue: takesValue, ValueName: valueName})
		})
	}
	defer func() { helpFlagRecorder = nil }()
	text, diagnostics, code := captureStdio(func(stdout, stderr io.Writer) int {
		return realMain(append(strings.Fields(path), "--help"), stdout, stderr)
	})
	if code != 0 || diagnostics != "" {
		return page, fmt.Errorf("%s --help exited %d: %s", strings.TrimSpace("iris "+path), code, strings.TrimSpace(diagnostics))
	}
	page.Text = text
	return page, nil
}

// captureStdio runs fn with os.Stdout and os.Stderr redirected, since most
// commands print their help to os.Stdout rather than a writer they are given.
func captureStdio(fn func(stdout, stderr io.Writer) int) (string, string, int) {
	outR, outW, err := os.Pipe()
	if err != nil {
		return "", err.Error(), 1
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		outR.Close()
		outW.Close()
		return "", err.Error(), 1
	}
	var out, diagnostics bytes.Buffer
	var wg sync.WaitGroup
	wg.Go(func() { _, _ = io.Copy(&out, outR) })
	wg.Go(func() { _, _ = io.Copy(&diagnostics, errR) })
	code := func() int {
		oldOut, oldErr := os.Stdout, os.Stderr
		os.Stdout, os.Stderr = outW, errW
		defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
		return fn(outW, errW)
	}()
	outW.Close()
	errW.Close()
	wg.Wait()
	outR.Close()
	errR.Close()
	return out.String(), diagnostics.String(), code
}
