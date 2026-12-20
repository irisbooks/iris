// Testscript harness for file-mode integration journeys.
//
// Each case under testdata/scripts/*.txtar is a self-contained scenario:
// a sequence of `iris` invocations plus assertions on exit codes, stdout,
// and on-disk side effects, followed by the input files (a book) inline.
// This is the declarative counterpart to the Go-native flows in
// integration_test.go — prefer it for journeys that cross commands.
//
// `iris` runs IN-PROCESS via realMain (RunMain intercepts the exec), so
// these keep coverage and are debuggable like any other test.
//
// Regenerate golden output (files compared with `cmp`) after an
// intentional change:
//
//	go test ./cmd/iris -run TestScripts -update
package main

import (
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlays"
)

var update = flag.Bool("update", false, "update testscript golden files")

// TestMain registers `iris` as a testscript command. When a script runs
// `exec iris …`, testscript re-enters this binary and dispatches here
// instead of shelling out to a built binary.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "iris-trust-")
	if err != nil {
		panic(err)
	}
	trustStoreOverride = filepath.Join(dir, "trusted-overlays")
	// The binary carries only the every-region starter packages; these tests
	// also use region packages and older versions, so they read every
	// vendored version as carried. Scripted iris runs re-enter here first.
	// The built-in package index follows production and may list versions
	// that aren't vendored; these tests read a published one that lists only
	// vendored versions. Located from this file, not the working directory:
	// scripted iris runs re-enter from their own work directory.
	_, here, _, _ := runtime.Caller(0)
	vendored := filepath.Join(filepath.Dir(here), "..", "..", "overlays")
	data, sig, err := overlays.TestIndex(vendored)
	if err != nil {
		panic(err)
	}
	restoreIndex := overlay.UseIndexForTests(data, sig)
	restore := overlay.UseCatalogForTests(overlays.Vendored(vendored))
	// Never the person's package cache (~/.config/irisbooks/overlays): a
	// cached index at least as new as the test index replaces it
	// (knownPackageIndex), and its downloads are offered as releases. Tests
	// that use a cache set their own; an empty one reads as none.
	if os.Getenv(overlaysDirEnv) == "" {
		if err := os.Setenv(overlaysDirEnv, filepath.Join(dir, "overlays")); err != nil {
			panic(err)
		}
	}
	code := testscript.RunMain(m, map[string]func() int{
		"iris": func() int { return realMain(os.Args[1:], os.Stdout, os.Stderr) },
	})
	restore()
	restoreIndex()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestScripts(t *testing.T) {
	testscript.Run(t, testscript.Params{
		Dir:           "testdata/scripts",
		UpdateScripts: *update,
	})
}
