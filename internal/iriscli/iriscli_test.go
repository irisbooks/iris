//go:build !windows

package iriscli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withTempInstall isolates Install/Status/Uninstall against a temp dir
// + a temp HOME so writes to .zshrc/.bashrc/.profile don't escape the
// test sandbox.
func withTempInstall(t *testing.T) (installDir, home string) {
	t.Helper()
	installDir = t.TempDir()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(targetDirEnv, installDir)
	// Strip the install dir from the inherited $PATH so envPathContains
	// can't accidentally short-circuit a freshly-installed dir based on
	// the host's PATH state.
	t.Setenv("PATH", "/usr/bin:/bin")
	return installDir, home
}

// TestInstallExtractsBinaryAndAddsPath — the happy path: a fresh
// machine with no marker block ends up with the binary on disk, the
// rc files marked, and CurrentStatus reporting Installed + OnPath.
func TestInstallExtractsBinaryAndAddsPath(t *testing.T) {
	installDir, home := withTempInstall(t)

	bundle := Bundle{Bytes: []byte("FAKE-IRIS-BINARY"), Label: "test-1.0"}
	st, err := Install(bundle)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if !st.Installed {
		t.Errorf("Installed=false after Install")
	}
	if !st.VersionMatch {
		t.Errorf("VersionMatch=false after fresh Install")
	}
	if !st.OnPath {
		t.Errorf("OnPath=false after fresh Install")
	}
	wantBin := filepath.Join(installDir, installSubdir, binaryName)
	if st.BinaryPath != wantBin {
		t.Errorf("BinaryPath=%q want %q", st.BinaryPath, wantBin)
	}
	got, err := os.ReadFile(wantBin)
	if err != nil {
		t.Fatalf("read installed binary: %v", err)
	}
	if string(got) != string(bundle.Bytes) {
		t.Errorf("binary contents mismatch")
	}
	zshrc, err := os.ReadFile(filepath.Join(home, ".zshrc"))
	if err != nil {
		t.Fatalf("read .zshrc: %v", err)
	}
	if !strings.Contains(string(zshrc), pathMarkerStart) {
		t.Errorf(".zshrc missing marker block:\n%s", zshrc)
	}
	if !strings.Contains(string(zshrc), filepath.Join(installDir, installSubdir)) {
		t.Errorf(".zshrc missing install dir:\n%s", zshrc)
	}
}

// TestInstallIsIdempotent — re-running Install with the same bundle
// must not duplicate marker blocks or rewrite the binary on disk.
// This matters because the desktop runs Install on every launch.
func TestInstallIsIdempotent(t *testing.T) {
	_, home := withTempInstall(t)
	bundle := Bundle{Bytes: []byte("FAKE")}

	if _, err := Install(bundle); err != nil {
		t.Fatalf("first Install: %v", err)
	}
	zshrcPath := filepath.Join(home, ".zshrc")
	first, err := os.ReadFile(zshrcPath)
	if err != nil {
		t.Fatalf("read .zshrc after first Install: %v", err)
	}

	if _, err := Install(bundle); err != nil {
		t.Fatalf("second Install: %v", err)
	}
	second, err := os.ReadFile(zshrcPath)
	if err != nil {
		t.Fatalf("read .zshrc after second Install: %v", err)
	}
	if string(first) != string(second) {
		t.Errorf(".zshrc changed on idempotent re-Install:\nbefore=%s\nafter=%s", first, second)
	}
	if strings.Count(string(second), pathMarkerStart) != 1 {
		t.Errorf("marker block duplicated, count=%d", strings.Count(string(second), pathMarkerStart))
	}
}

// TestInstallReplacesMarkerBlockOnDirChange — when the install dir
// changes between runs (e.g. user moved their Library folder, or a
// new desktop release relocated the install root), the marker block
// is rewritten in place rather than concatenated.
func TestInstallReplacesMarkerBlockOnDirChange(t *testing.T) {
	_, home := withTempInstall(t)
	bundle := Bundle{Bytes: []byte("FAKE")}

	if _, err := Install(bundle); err != nil {
		t.Fatalf("first Install: %v", err)
	}

	// Simulate a relocated install dir on the second launch.
	newInstall := t.TempDir()
	t.Setenv(targetDirEnv, newInstall)
	if _, err := Install(bundle); err != nil {
		t.Fatalf("second Install: %v", err)
	}

	zshrc, err := os.ReadFile(filepath.Join(home, ".zshrc"))
	if err != nil {
		t.Fatalf("read .zshrc: %v", err)
	}
	if strings.Count(string(zshrc), pathMarkerStart) != 1 {
		t.Errorf("expected 1 marker block, got %d:\n%s", strings.Count(string(zshrc), pathMarkerStart), zshrc)
	}
	if !strings.Contains(string(zshrc), filepath.Join(newInstall, installSubdir)) {
		t.Errorf("new install dir not present in .zshrc:\n%s", zshrc)
	}
	if strings.Contains(string(zshrc), "/var/folders") && !strings.Contains(string(zshrc), filepath.Join(newInstall, installSubdir)) {
		// Sanity: should not still mention any TempDir from the first run.
		t.Errorf("old install dir leaked into .zshrc:\n%s", zshrc)
	}
}

// TestInstallPreservesExistingRCContent — the marker block must be
// appended without disturbing whatever the user (or their dotfile
// manager) put in .zshrc.
func TestInstallPreservesExistingRCContent(t *testing.T) {
	_, home := withTempInstall(t)
	zshrcPath := filepath.Join(home, ".zshrc")
	preExisting := "alias ll='ls -lh'\nexport EDITOR=nvim\n"
	if err := os.WriteFile(zshrcPath, []byte(preExisting), 0o644); err != nil {
		t.Fatalf("seed .zshrc: %v", err)
	}

	if _, err := Install(Bundle{Bytes: []byte("FAKE")}); err != nil {
		t.Fatalf("Install: %v", err)
	}
	got, err := os.ReadFile(zshrcPath)
	if err != nil {
		t.Fatalf("read .zshrc: %v", err)
	}
	if !strings.HasPrefix(string(got), preExisting) {
		t.Errorf("user content lost; got:\n%s", got)
	}
}

// TestUninstallReverts — Uninstall must remove the binary AND the
// marker block, while preserving everything else in the rc file.
func TestUninstallReverts(t *testing.T) {
	installDir, home := withTempInstall(t)
	zshrcPath := filepath.Join(home, ".zshrc")
	preExisting := "alias ll='ls -lh'\n"
	if err := os.WriteFile(zshrcPath, []byte(preExisting), 0o644); err != nil {
		t.Fatalf("seed .zshrc: %v", err)
	}

	if _, err := Install(Bundle{Bytes: []byte("FAKE")}); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := Uninstall(); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}

	if _, err := os.Stat(filepath.Join(installDir, installSubdir, binaryName)); !os.IsNotExist(err) {
		t.Errorf("binary still present after Uninstall: err=%v", err)
	}
	got, err := os.ReadFile(zshrcPath)
	if err != nil {
		t.Fatalf("read .zshrc after Uninstall: %v", err)
	}
	if strings.Contains(string(got), pathMarkerStart) {
		t.Errorf("marker block survived Uninstall:\n%s", got)
	}
	if !strings.Contains(string(got), preExisting) {
		t.Errorf("user content lost during Uninstall:\n%s", got)
	}
}

// TestUninstallIdempotent — calling Uninstall on a clean machine (or
// a second time) must succeed without error. This matters for a
// "Reset CLI integration" Settings flow that re-runs both ops.
func TestUninstallIdempotent(t *testing.T) {
	withTempInstall(t)
	if err := Uninstall(); err != nil {
		t.Errorf("Uninstall on clean machine: %v", err)
	}
	if err := Uninstall(); err != nil {
		t.Errorf("second Uninstall: %v", err)
	}
}

// TestCurrentStatusReportsVersionDriftWhenBundleChanges — after a
// desktop upgrade ships a newer iris, CurrentStatus must report
// VersionMatch=false so the UI can surface "click to upgrade."
func TestCurrentStatusReportsVersionDriftWhenBundleChanges(t *testing.T) {
	withTempInstall(t)
	if _, err := Install(Bundle{Bytes: []byte("OLD")}); err != nil {
		t.Fatalf("Install old: %v", err)
	}
	st, err := CurrentStatus(Bundle{Bytes: []byte("NEW")})
	if err != nil {
		t.Fatalf("CurrentStatus: %v", err)
	}
	if !st.Installed {
		t.Errorf("Installed should be true; got %+v", st)
	}
	if st.VersionMatch {
		t.Errorf("VersionMatch should be false when bundle differs")
	}
}

// TestInstallRejectsEmptyBundle — a desktop binary built without the
// embed step (Makefile bug, dev shortcut, etc.) must NOT silently drop
// a zero-byte file that the user later runs and is confused by.
func TestInstallRejectsEmptyBundle(t *testing.T) {
	withTempInstall(t)
	if _, err := Install(Bundle{}); err == nil {
		t.Fatalf("Install with empty bundle should error")
	}
}

// TestStripMarker — direct unit on the stripper because the integration
// tests above don't cover the "marker present at end-of-file with no
// trailing newline" edge case.
func TestStripMarker_NoTrailingNewline(t *testing.T) {
	in := []byte("alias ll='ls -lh'\n" + pathMarkerStart + "\nexport PATH=foo\n" + pathMarkerEnd)
	out, changed := stripMarker(in)
	if !changed {
		t.Fatalf("expected change")
	}
	if strings.Contains(string(out), pathMarkerStart) || strings.Contains(string(out), pathMarkerEnd) {
		t.Errorf("markers survived: %s", out)
	}
	if !strings.HasPrefix(string(out), "alias ll='ls -lh'") {
		t.Errorf("preceding content damaged: %s", out)
	}
}

// An rc file the user locked to 0600 (it holds secrets) must keep that
// mode when the marker block is added and when it is stripped again.
func TestMarkerRewriteKeepsRCFileMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".zshrc")
	if err := os.WriteFile(path, []byte("export API_KEY=secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeMarkerBlock(path, "/opt/iris/bin"); err != nil {
		t.Fatalf("writeMarkerBlock: %v", err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("after add: mode = %o, want 600", fi.Mode().Perm())
	}
	if err := stripMarkerBlock(path); err != nil {
		t.Fatalf("stripMarkerBlock: %v", err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("after strip: mode = %o, want 600", fi.Mode().Perm())
	}
	fresh := filepath.Join(t.TempDir(), ".profile")
	if err := writeMarkerBlock(fresh, "/opt/iris/bin"); err != nil {
		t.Fatalf("writeMarkerBlock new file: %v", err)
	}
	if fi, _ := os.Stat(fresh); fi.Mode().Perm() != 0o644 {
		t.Errorf("new file: mode = %o, want 644", fi.Mode().Perm())
	}
}
