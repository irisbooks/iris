package main

import (
	"errors"
	"os/exec"
	"strconv"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"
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
		Cmds:          map[string]func(*testscript.TestScript, bool, []string){"exits": cmdExits},
	})
}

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
