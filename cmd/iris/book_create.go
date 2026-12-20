package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/creation"
)

// initLocalBook is the one way iris makes a local book: `iris init`, its wizard,
// MCP's create_book and the iris view page all end here, so a book comes out the
// same whichever way it was made. Callers check their own inputs first and word
// the refusals for the person in front of them.
func initLocalBook(opts book.InitOptions, sample bool) (book.Config, error) {
	if err := book.EnsureWritable(opts.Path); err != nil {
		return book.Config{}, err
	}
	cfg, err := creation.InitBook(opts)
	if err != nil {
		return book.Config{}, err
	}
	// Demo journals go in last, so the book is whole even if they fail.
	if sample {
		if err := book.InstallSample(opts.Path, cfg); err != nil {
			return cfg, fmt.Errorf("seed sample journals: %w", err)
		}
	}
	return cfg, nil
}

// regionPackages are the packages suggested for a new business Book of cfg's
// region (creation.RegionPins) and the two commands that add them: install
// downloads and verifies the copies, select turns on the complete set. iris
// doesn't carry them, so the Book starts without them and stays offline until
// the person runs these.
func regionPackages(path string, cfg book.Config) (pins, commands []string) {
	origin, _ := cfg.Extra["creation"].(map[string]any)
	if origin["preset"] != "business" {
		return nil, nil
	}
	if pins = creation.RegionPins(cfg.Region); len(pins) == 0 {
		return nil, nil
	}
	arg := shellArg(path)
	install := []string{"iris overlay install"}
	for _, pin := range pins {
		install = append(install, "--pin "+pin)
	}
	enable := []string{"iris overlay select"}
	for _, pin := range append(slices.Clone(cfg.Overlays), pins...) {
		enable = append(enable, "--pin "+pin)
	}
	return pins, []string{strings.Join(append(install, arg), " "), strings.Join(append(enable, arg), " ")}
}

var plainShellArg = regexp.MustCompile(`^[A-Za-z0-9_./~@%+=:,-]+$`)

// shellArg is value as one shell word, quoted only when it needs to be.
func shellArg(value string) string {
	if plainShellArg.MatchString(value) {
		return value
	}
	return shellQuote(value)
}

// defaultBooksParent is where a new book goes unless the person says otherwise.
// Keeping every book in one folder means the page can open them all together,
// and next year's book lands beside this one.
func defaultBooksParent() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Documents", "IrisBooks"), nil
}

// suggestBookFolder proposes parent/<slug>, walking <slug>-2, <slug>-3, … past
// any existing folder.
func suggestBookFolder(parent, name string) string {
	base := filepath.Join(parent, slugForBookName(name))
	if _, err := os.Stat(base); os.IsNotExist(err) {
		return base
	}
	for i := 2; i < 1000; i++ {
		cand := fmt.Sprintf("%s-%d", base, i)
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return base
}
