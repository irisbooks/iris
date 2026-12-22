package main

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"
	"github.com/rogpeppe/go-internal/txtar"

	"github.com/irisbooks/iris/internal/userconfig"
)

// TestGolden runs the golden contract: each testdata/golden/*.txtar holds a
// book, the commands run on it and their exact output (report JSON, CSV
// exports, validate diagnostics, written files, exit codes). A change to that
// output changes what people and their assistants read, so it is reviewed as
// such: regenerate with
//
//	go test ./cmd/iris -run TestGolden -update
//
// and read the diff. TESTING.md at the module root says what belongs here.
func TestGolden(t *testing.T) {
	testscript.Run(t, testscript.Params{
		Dir:           "testdata/golden",
		UpdateScripts: *update,
		Cmds:          map[string]func(*testscript.TestScript, bool, []string){"exits": cmdExits, "maskids": cmdMaskIDs},
		Setup: func(env *testscript.Env) error {
			// The per-user files (settings, the personal price log) live
			// in the script's folder, on every system.
			env.Setenv(userconfig.TokenFileEnv, filepath.Join(env.WorkDir, ".user", "token"))
			// A golden never reaches the internet: what would download a
			// package, the package index or a release asks a closed local
			// port instead, and the golden pins how iris says it can't.
			for _, name := range []string{overlaysURLEnv, overlaysAPIEnv, "IRIS_DL_BASE"} {
				env.Setenv(name, unreachable)
			}
			// Nor the developer's AI clients: set but empty, it turns off
			// iris's use of the Codex CLI.
			env.Setenv("IRISBOOKS_CODEX_BIN", "")
			return nil
		},
	})
}

// unreachable is an address nothing answers on: port 1 of this computer.
const unreachable = "http://127.0.0.1:1"

// cmdExits is `exits CODE PROGRAM [ARGS...]`: exec that also requires the
// exit code, since exec only tells zero from non-zero and iris documents
// 1 (refused or failed) apart from 2 (usage). The output stays for
// `cmp stdout` and `cmp stderr`.
func cmdExits(ts *testscript.TestScript, neg bool, args []string) {
	if neg {
		ts.Fatalf("unsupported: ! exits")
	}
	if len(args) < 2 {
		ts.Fatalf("usage: exits CODE PROGRAM [ARGS...]")
	}
	want, err := strconv.Atoi(args[0])
	if err != nil {
		ts.Fatalf("exits: exit code %q is not a number", args[0])
	}
	got := 0
	if err := ts.Exec(args[1], args[2:]...); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			ts.Fatalf("exits: %v", err)
		}
		got = exit.ExitCode()
	}
	if got != want {
		ts.Fatalf("%s exited %d, want %d", args[1], got, want)
	}
}

// cmdMaskIDs replaces each random edit ID in the last command's output, so
// `cmp stdout` can pin the rest.
func cmdMaskIDs(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) > 0 {
		ts.Fatalf("usage: maskids")
	}
	masked := editID.ReplaceAllString(ts.ReadFile("stdout"), `"editId": "(random)"`)
	fmt.Fprint(ts.Stdout(), masked)
}

var editID = regexp.MustCompile(`"editId": "[0-9a-f]{32}"`)

// TestEveryCommandHasAGolden keeps the golden contract whole: each command
// iris has runs in at least one golden. A parent that only routes to its
// subcommands (no flags of its own) has nothing of its own to pin. The
// online edition adds commands the goldens leave out, so the oss edition
// is the one that checks.
func TestEveryCommandHasAGolden(t *testing.T) {
	if edition.name != "oss" {
		t.Skip("goldens run the commands both editions have; the oss edition checks them")
	}
	run := map[string]bool{}
	files, err := filepath.Glob(filepath.Join("testdata", "golden", "*.txtar"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		archive, err := txtar.ParseFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(archive.Comment), "\n") {
			if path, ok := goldenCommand(line); ok {
				run[path] = true
			}
		}
	}
	for _, path := range helpPaths() {
		if run[path] {
			continue
		}
		page, err := captureHelpPage(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Flags) == 0 && len(helpChildren(path)) > 0 {
			continue
		}
		t.Errorf("no golden runs `iris %s`: add it to a file in testdata/golden (TESTING.md, The golden contract)", path)
	}
}

// goldenCommand is the command path a golden script line runs iris with,
// as `exits N iris …` or `exec iris …`, with any leading `!` or condition.
func goldenCommand(line string) (string, bool) {
	fields := strings.Fields(line)
	for len(fields) > 0 && (fields[0] == "!" || strings.HasPrefix(fields[0], "[")) {
		fields = fields[1:]
	}
	switch {
	case len(fields) > 2 && fields[0] == "exits" && fields[2] == "iris":
		fields = fields[3:]
	case len(fields) > 1 && fields[0] == "exec" && fields[1] == "iris":
		fields = fields[2:]
	default:
		return "", false
	}
	path := ""
	for _, word := range fields {
		next := joinCommand(path, word)
		if !slices.Contains(helpChildren(path), next) {
			break
		}
		path = next
	}
	return path, path != ""
}
