package main

import (
	"bytes"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/creation"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlays"
)

// initWithRegionPackages creates a Book as iris init does, then adds the
// packages init suggests for a business Book of its region, as the person
// would next (iris overlay install + select). Tests read every vendored
// version as carried (TestMain), so the copies come from there, offline.
func initWithRegionPackages(opts book.InitOptions) (book.Config, error) {
	if opts.Overlay == "" && opts.Overlays == nil {
		opts.Overlays = append(creation.CommonPins(), creation.RegionPins(opts.Region)...)
	}
	return creation.InitBook(opts)
}

// newestVendored is the newest vendored version of id. Package-level test
// values are set before TestMain makes every vendored version carried, so
// they read the vendored tree directly.
func newestVendored(id string) string {
	entries, _ := fs.ReadDir(overlays.Vendored(filepath.Join("..", "..", "overlays")), ".")
	best := ""
	for _, e := range entries {
		pid, version := overlay.ParsePin(e.Name())
		if _, current := overlay.ParsePin(best); pid == id && (best == "" || overlay.CompareVersions(version, current) > 0) {
			best = e.Name()
		}
	}
	return best
}

// addRegionPackages runs the commands iris init printed for the Book at path,
// as the person would after creating it.
func addRegionPackages(t *testing.T, path string) {
	t.Helper()
	cfg := readBookConfig(t, path)
	pins, commands := regionPackages(path, cfg)
	if len(pins) == 0 || len(commands) != 2 {
		t.Fatal("no region packages suggested for", path, cfg.Region)
	}
	for _, command := range commands {
		args := strings.Fields(command)
		if args[0] != "iris" || args[len(args)-1] != shellArg(path) {
			t.Fatal("not an iris command on this Book:", command)
		}
		args = append(args[1:len(args)-1], path)
		var stdout, stderr bytes.Buffer
		if code := realMain(captured(&stdout, &stderr), args); code != 0 {
			t.Fatal(command, code, stderr.String())
		}
	}
	want := append(slices.Clone(cfg.Overlays), pins...)
	slices.Sort(want)
	if got := slices.Sorted(slices.Values(readBookConfig(t, path).Overlays)); !slices.Equal(got, want) {
		t.Fatal("the region packages are not on", got)
	}
}

// A new business Book starts offline with the every-region packages; init
// suggests its region's packages with the commands that download and add them.
func TestInitSuggestsTheRegionsPackagesAndTheyAdd(t *testing.T) {
	isolateCredentials(t)
	t.Setenv(overlaysDirEnv, t.TempDir())
	root := t.TempDir()
	business, personal := filepath.Join(root, "business"), filepath.Join(root, "personal")
	out := captureStdout(t, func(e *env) int {
		return cmdInit(e, []string{"--region", "JP", "--language", "en", "--fiscal-year", "2026", business})
	})
	if got := readBookConfig(t, business).Overlays; !slices.Equal(got, creation.CommonPins()) {
		t.Fatal("a new JP Book starts with", got)
	}
	_, commands := regionPackages(business, readBookConfig(t, business))
	for _, command := range commands {
		if !strings.Contains(out, command) {
			t.Fatalf("init doesn't print %q:\n%s", command, out)
		}
	}
	addRegionPackages(t, business)
	captureStdout(t, func(e *env) int {
		return cmdInit(e, []string{"--region", "JP", "--preset", "personal", "--language", "en", "--fiscal-year", "2026", personal})
	})
	if pins, _ := regionPackages(personal, readBookConfig(t, personal)); pins != nil {
		t.Fatal("a personal Book is suggested business packages", pins)
	}
	if got := shellArg("/books/My Book"); got != "'/books/My Book'" {
		t.Fatal(got)
	}
}
