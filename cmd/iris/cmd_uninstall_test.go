package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// isolateUninstallEnv sandboxes every location gatherUninstallPlan probes —
// home-scoped binaries, the user-config dir, the Claude skill + Desktop
// config, Codex, PATH lookup — and stubs the running executable (the real
// one is the `go test` binary, which uninstall would otherwise delete).
func isolateUninstallEnv(t *testing.T) (home, self string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uninstall tests assume unix paths + self-deletion")
	}
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", filepath.Join(home, "empty-path"))
	t.Setenv("IRIS_INSTALL_DIR", "")
	t.Setenv("IRISBOOKS_CLI_INSTALL_DIR", filepath.Join(home, "appdir"))
	t.Setenv("IRISBOOKS_TOKEN_FILE", filepath.Join(home, ".config", "irisbooks", "token.json"))
	t.Setenv("IRISBOOKS_CLAUDE_HOME", filepath.Join(home, ".claude"))
	t.Setenv("IRISBOOKS_CLAUDE_CONFIG", filepath.Join(home, "claude_desktop_config.json"))
	t.Setenv("IRISBOOKS_CODEX_BIN", "")

	self = filepath.Join(home, "download", "iris")
	writeUninstallFile(t, self, "#!/bin/sh\n", 0o755)
	prev := osExecutable
	osExecutable = func() (string, error) { return self, nil }
	t.Cleanup(func() { osExecutable = prev })
	return home, self
}

func writeUninstallFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// uninstallFixture seeds one of everything uninstall covers and returns the
// paths for assertions. The token deliberately has no session credential so
// the run never attempts a server-side revocation (network).
type uninstallFixture struct {
	localBin, appBin, token, config, prices, skill, desktopCfg, zshrc string
}

func seedUninstallFixture(t *testing.T, home string) uninstallFixture {
	t.Helper()
	f := uninstallFixture{
		localBin:   filepath.Join(home, ".local", "bin", "iris"),
		appBin:     filepath.Join(home, "appdir", "bin", "iris"),
		token:      filepath.Join(home, ".config", "irisbooks", "token.json"),
		config:     filepath.Join(home, ".config", "irisbooks", "config.json"),
		prices:     filepath.Join(home, ".config", "irisbooks", "prices.jsonl"),
		skill:      filepath.Join(home, ".claude", "skills", "iris", "SKILL.md"),
		desktopCfg: filepath.Join(home, "claude_desktop_config.json"),
		zshrc:      filepath.Join(home, ".zshrc"),
	}
	writeUninstallFile(t, f.localBin, "#!/bin/sh\n", 0o755)
	writeUninstallFile(t, f.appBin, "#!/bin/sh\n", 0o755)
	writeUninstallFile(t, f.token, `{"issued_at":"2026-01-01T00:00:00Z","expires_at":"2026-01-01T00:00:00Z"}`, 0o600)
	writeUninstallFile(t, f.config, `{"appBase":"https://example.com"}`, 0o600)
	writeUninstallFile(t, f.prices, `{"unit":"BTC","currency":"JPY","date":"2026-01-01","valueMicro":1,"origin":"local","recordedAt":"2026-01-01T00:00:00Z"}`+"\n", 0o600)
	writeUninstallFile(t, f.skill, "# iris skill\n", 0o644)
	// Foreign content alongside the irisbooks entry: uninstall must remove
	// only its own server and keep the rest.
	writeUninstallFile(t, f.desktopCfg,
		`{"theme":"dark","mcpServers":{"irisbooks":{"command":"/x/iris","args":[]},"other":{"command":"x"}}}`, 0o644)
	// The exact marker pair iriscli writes, so OnPath detection + strip see it.
	writeUninstallFile(t, f.zshrc,
		"# >>> IrisBooks CLI integration >>>\nexport PATH=\""+filepath.Dir(f.appBin)+"\":$PATH\n# <<< IrisBooks CLI integration <<<\n", 0o644)
	return f
}

func TestUninstall_AbortsWithoutConfirmation(t *testing.T) {
	home, self := isolateUninstallEnv(t)
	f := seedUninstallFixture(t, home)

	// Stdin at EOF = no answer = abort. (A piped `iris uninstall` without
	// --yes must never proceed.)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	oldStdin := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = oldStdin; r.Close() })

	var code int
	out := captureStdout(t, func() int { code = cmdUninstall(nil); return code })
	if code != 1 {
		t.Fatalf("aborted uninstall exit = %d; want 1", code)
	}
	if !strings.Contains(out, "Aborted — nothing was removed.") {
		t.Errorf("missing abort message; output:\n%s", out)
	}
	for _, p := range []string{f.localBin, f.appBin, self, f.token, f.skill, f.desktopCfg, f.zshrc} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s touched by aborted uninstall: %v", p, err)
		}
	}
}

func TestUninstall_NothingFound(t *testing.T) {
	home, _ := isolateUninstallEnv(t)
	// Even the stubbed self binary is gone: a host with no iris footprint.
	if err := os.Remove(filepath.Join(home, "download", "iris")); err != nil {
		t.Fatal(err)
	}

	var code int
	out := captureStdout(t, func() int { code = cmdUninstall([]string{"--yes"}); return code })
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out, "Nothing to uninstall") {
		t.Errorf("missing empty-plan message; output:\n%s", out)
	}
}

func TestUninstall_YearlyPricesPreserveUnknownNeighbours(t *testing.T) {
	home, _ := isolateUninstallEnv(t)
	seedUninstallFixture(t, home)
	root := filepath.Join(home, ".config", "irisbooks", "prices")
	yearly := filepath.Join(root, "2026.jsonl")
	state := filepath.Join(root, "sync-state.json")
	foreign := filepath.Join(root, "my-notes.txt")
	writeUninstallFile(t, yearly, "{}\n", 0600)
	writeUninstallFile(t, state, "{}", 0600)
	writeUninstallFile(t, foreign, "keep", 0600)
	var code int
	captureStdout(t, func() int { code = cmdUninstall([]string{"--yes"}); return code })
	if code != 0 {
		t.Fatal(code)
	}
	for _, path := range []string{yearly, state} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("owned price file remains", path, err)
		}
	}
	if b, err := os.ReadFile(foreign); err != nil || string(b) != "keep" {
		t.Fatal("deleted unknown neighbour", err)
	}
}

// An iris that a package manager or the user put on PATH is not one iris
// installed: uninstall names it and leaves it. (Probing with only HOME
// isolated once deleted the real install this way.)
func TestUninstall_LeavesAnotherIrisOnPath(t *testing.T) {
	home, self := isolateUninstallEnv(t)
	f := seedUninstallFixture(t, home)
	other := filepath.Join(home, "elsewhere", "bin", "iris")
	writeUninstallFile(t, other, "#!/bin/sh\n", 0o755)
	t.Setenv("PATH", filepath.Dir(other))

	var code int
	out := captureStdout(t, func() int { code = cmdUninstall([]string{"--yes"}); return code })
	if code != 0 {
		t.Fatalf("uninstall exit = %d; output:\n%s", code, out)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("the other iris on PATH was deleted: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Left in place — iris did not install it") || !strings.Contains(out, other) {
		t.Errorf("the other copy is not named:\n%s", out)
	}
	for _, p := range []string{f.localBin, f.appBin, self} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s still present after uninstall (err=%v)", p, err)
		}
	}
}

// A PATH entry that is only a link to the installed copy is that copy:
// removed once, not named as another.
func TestUninstall_PathLinkToInstalledCopyIsRemoved(t *testing.T) {
	home, _ := isolateUninstallEnv(t)
	f := seedUninstallFixture(t, home)
	linkDir := filepath.Join(home, "linkbin")
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(f.localBin, filepath.Join(linkDir, "iris")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", linkDir)
	out := captureStdout(t, func() int { return cmdUninstall([]string{"--dry-run"}) })
	if strings.Contains(out, "Left in place") || strings.Count(out, f.localBin) != 1 {
		t.Errorf("the PATH link was treated as another copy:\n%s", out)
	}
	if nothing := captureStdout(t, func() int { return cmdUninstall([]string{"--yes"}) }); !strings.Contains(nothing, "iris is uninstalled") {
		t.Fatal(nothing)
	}
	if _, err := os.Stat(f.localBin); !os.IsNotExist(err) {
		t.Errorf("installed copy still present (err=%v)", err)
	}
}

// With nothing of iris's own left, another copy on PATH is still named.
func TestUninstall_NothingButAnotherCopy(t *testing.T) {
	home, self := isolateUninstallEnv(t)
	if err := os.Remove(self); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(home, "elsewhere", "iris")
	writeUninstallFile(t, other, "#!/bin/sh\n", 0o755)
	t.Setenv("PATH", filepath.Dir(other))
	out := captureStdout(t, func() int { return cmdUninstall([]string{"--yes"}) })
	if !strings.Contains(out, "Nothing to uninstall") || !strings.Contains(out, other) {
		t.Errorf("%s", out)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal(err)
	}
}
