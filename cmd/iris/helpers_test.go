package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Test helpers both editions use.

// isolateCredentials points the token store at an empty temp file and clears
// the env token so hasCredential() is deterministically false unless the
// test opts in. Returns the token-file path for tests that want to create one.
func isolateCredentials(t *testing.T) string {
	t.Helper()
	tokenFile := filepath.Join(t.TempDir(), "token.json")
	t.Setenv("IRISBOOKS_TOKEN_FILE", tokenFile)
	t.Setenv("IRIS_API_TOKEN", "")
	return tokenFile
}

func readFileText(t *testing.T, root, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// fakeFile is a stubbed manifest entry whose body is served verbatim
// from the in-memory map keyed by path.
type fakeFile struct {
	Path string
	Body []byte
	Op   string // "" (live), "archive" — passes straight through to FileDTO.Op
}

// editionHas reports whether this edition has the command args start with
// ("api books new", "diff"): false only when a word names a command of the
// online edition and this is the oss edition. An unknown name is "had", so a
// test about unknown names still runs.
func editionHas(args ...string) bool {
	level := commands
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			break
		}
		sub := findSubcommand(level, arg)
		if sub == nil {
			return !isOnlineOnly(level, arg)
		}
		level = sub.subcommands
	}
	return true
}
