package main

import (
	"strings"
	"testing"
)

func TestNearestName(t *testing.T) {
	flags := []string{"all", "book-path", "dry-run", "local"}
	for name, want := range map[string]string{
		"dryrun": "dry-run",   // one edit
		"book":   "book-path", // the only flag it begins
		"lo":     "local",
		"json":   "", // nothing close
		"a":      "", // too short to begin anything usefully
		"al":     "all",
	} {
		if got := nearestName(name, flags); got != want {
			t.Errorf("nearestName(%q) = %q, want %q", name, got, want)
		}
	}
	// Two candidates begin the name: the closer spelling decides.
	if got := nearestName("sea", []string{"seal", "search"}); got != "seal" {
		t.Errorf("sea → %q", got)
	}
}

// A mistyped subcommand or flag gets one line naming what it most likely
// meant, so an agent recovers in one step; an unrecognisable one still gets
// the page. Both exit 2 with nothing on stdout.
func TestSubcommandAndFlagHints(t *testing.T) {
	isolateCredentials(t)
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"report", "tbb"}, "iris report: unknown subcommand \"tbb\". Did you mean `iris report tb`?\n"},
		{[]string{"api", "books", "lst"}, "Did you mean `iris api books list`?"},
		{[]string{"overlay", "upgarde"}, "Did you mean `iris overlay upgrade`?"},
		{[]string{"yearend", "--dryrun"}, "iris yearend: flag provided but not defined: -dryrun. Did you mean `--dry-run`?\n"},
		{[]string{"report", "tb", "--as_of", "2026-01-01"}, "Did you mean `--as-of`?"},
		{[]string{"status", "--book", "."}, "Did you mean `--book-path`?"},
	} {
		if !editionHas(tc.args...) {
			continue
		}
		out, stderr, code := captureCLI(t, tc.args)
		if code != 2 || out != "" || !strings.Contains(stderr, tc.want) || strings.Contains(stderr, "Usage") {
			t.Errorf("%v: exit=%d stdout=%q stderr=%q", tc.args, code, out, stderr)
		}
	}
	for _, args := range [][]string{{"report", "zzz"}, {"yearend", "--zzz"}} {
		out, stderr, code := captureCLI(t, args)
		if code != 2 || out != "" || strings.Contains(stderr, "Did you mean") || !strings.Contains(stderr, "Usage") {
			t.Errorf("%v: exit=%d stdout=%q stderr=%q", args, code, out, stderr)
		}
	}
}
