package main

import (
	"encoding/json/jsontext"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// needsNoBook is the exit code, outside a book, of each command that doesn't
// work on one book, with the arguments that keep a run on this computer and
// free of side effects. A command with --book-path that isn't here exits 2
// there; one without it has to be listed before the tests run it. The online
// edition's tests add its own commands.
var needsNoBook = map[string]outsideBook{
	"init":             {code: 2}, // needs a folder
	"hash":             {code: 2}, // needs a file
	"networth":         {code: 2}, // needs books
	"networth history": {code: 2},
	"networth movers":  {code: 2},
	"analytics export": {code: 2},
	"price add":        {code: 2}, // needs a unit and a price
	"price list":       {code: 0},
	"docs":             {code: 0},
	"update":           {args: []string{"--check"}, code: 1}, // the release server is out of reach
	"uninstall":        {args: []string{"--dry-run"}, code: 0},
	"overlay recipe":   {args: []string{"some.recipe"}, code: 2},
	"overlay guide":    {args: []string{"some-guide"}, code: 2},
	"overlay example":  {args: []string{"some-task", "some-example"}, code: 2},
	"overlay select":   {args: []string{"--off"}, code: 2},
	"journal complete": {args: []string{"journals/2026-04/some.md"}, code: 2},
	"report ledger":    {args: []string{"--account", "Assets:Bank"}, code: 2},
	"report sum":       {args: []string{"--by", "account"}, code: 2},
}

type outsideBook struct {
	args []string
	code int
	// skip leaves the command out: it would open a browser or a server.
	skip bool
}

// offline keeps a test's commands off the network and out of this user's
// own files.
func offline(t *testing.T) {
	t.Helper()
	isolateCredentials(t)
	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "LOCALAPPDATA", "APPDATA"} {
		t.Setenv(name, home)
	}
	previous := http.DefaultTransport
	http.DefaultTransport = &privacyOfflineTransport{}
	t.Cleanup(func() { http.DefaultTransport = previous })
}

// checkStdout checks that a command's stdout is empty or, when it was asked
// for JSON, exactly one JSON document.
func checkStdout(t *testing.T, out string) {
	t.Helper()
	if out == "" {
		return
	}
	dec := jsontext.NewDecoder(strings.NewReader(out))
	if _, err := dec.ReadValue(); err != nil {
		t.Errorf("stdout is not JSON: %v\n%s", err, out)
		return
	}
	if _, err := dec.ReadToken(); err != io.EOF {
		t.Errorf("stdout holds more than one JSON document:\n%s", out)
	}
}

// runnablePages are the help pages of the commands these tests may run: every
// one that does something rather than only route to subcommands, and is known
// to be safe. A command neither listed nor about a book fails the test and is
// not run, because nobody has said what running it does.
func runnablePages(t *testing.T) []helpPage {
	var out []helpPage
	for _, page := range helpJSON(t, true).Pages {
		run, listed := needsNoBook[page.Command]
		switch {
		case page.Command == "" || len(page.Flags) == 0 || run.skip:
		case !listed && !hasFlag(page, "book-path"):
			t.Errorf("iris %s: say in needsNoBook how it exits outside a book", page.Command)
		default:
			out = append(out, page)
		}
	}
	return out
}

func hasFlag(page helpPage, name string) bool {
	return slices.ContainsFunc(page.Flags, func(f helpFlag) bool { return f.Name == name })
}

// Outside a book, every command that needs one exits 2, as the manual's
// "Common exit codes" says, and prints nothing or one JSON document.
func TestExitCodesOutsideABook(t *testing.T) {
	offline(t)
	t.Chdir(t.TempDir())
	for _, page := range runnablePages(t) {
		t.Run(page.Command, func(t *testing.T) {
			run, listed := needsNoBook[page.Command]
			if !listed {
				run.code = 2
			}
			args := append(strings.Fields(page.Command), run.args...)
			if hasFlag(page, "json") {
				args = append(args, "--json")
			}
			out, stderr, code := captureCLI(t, args)
			if code != run.code {
				t.Errorf("%v exits %d; want %d\n%s", args, code, run.code, stderr)
			}
			if hasFlag(page, "json") {
				checkStdout(t, out)
			} else if code != 0 && out != "" {
				t.Errorf("%v failed and wrote to stdout:\n%s", args, out)
			}
			if !listed && !strings.Contains(stderr, "not inside an IrisBooks book") {
				t.Errorf("%v doesn't say it is outside a book:\n%s", args, stderr)
			}
		})
	}
}

// In a book, arguments no command takes and dates that aren't dates exit 2.
func TestExitCodesForBadArguments(t *testing.T) {
	offline(t)
	root := reportTestBook(t)
	t.Chdir(root)
	junk := []string{"no-such-one", "no-such-two", "no-such-three", "no-such-four"}
	for _, page := range runnablePages(t) {
		if _, stderr, code := captureCLI(t, append(strings.Fields(page.Command), junk...)); code != 2 {
			t.Errorf("iris %s with extra arguments exits %d; want 2\n%s", page.Command, code, stderr)
		}
		for _, name := range []string{"as-of", "from", "to", "date", "month", "compare"} {
			if !hasFlag(page, name) {
				continue
			}
			args := append(strings.Fields(page.Command), "--"+name, "31/12/2026")
			switch {
			case strings.HasPrefix(page.Command, "networth"):
				args = append(args, root)
			case page.Command == "price add":
				args = append(args, "--unit", "BTC", "--price", "1")
			default:
				args = append(args, needsNoBook[page.Command].args...)
			}
			out, stderr, code := captureCLI(t, args)
			// (overlay upgrade's --to is a package version, and this is not one.)
			if code != 2 || out != "" {
				t.Errorf("%v exits %d; want 2 and an empty stdout\nstdout: %s\nstderr: %s", args, code, out, stderr)
			}
		}
	}
	if matches, _ := filepath.Glob(filepath.Join(root, "*export*")); len(matches) > 0 {
		t.Errorf("a refused export left %v", matches)
	}
}
