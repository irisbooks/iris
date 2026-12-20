// Package iriscli installs the bundled `iris` CLI binary into a
// user-scope location and registers it on PATH so terminals and
// LLM-driven tools (Claude Code) can resolve it by name.
//
// The desktop app embeds the iris binary for its own host platform via
// a //go:embed directive in cmd/desktop, then hands the bytes to this
// package's Install. We keep extraction + PATH editing out of cmd/desktop
// so the logic is independently testable and so the Windows registry
// path doesn't pollute the macOS / Linux build.
//
// See features/CLI Distribution.md (Wave 10 Slice 1) for the user
// story this serves.
package iriscli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Status describes the current installed state of the bundled CLI.
// Empty BinaryPath means nothing is installed; OnPath=false means the
// binary is on disk but PATH doesn't include its directory yet.
type Status struct {
	// BinaryPath is the absolute filesystem location the binary lives
	// (or would live) at on this host. Always populated — the field
	// is "where would Install put it" even when Installed=false.
	BinaryPath string `json:"binaryPath"`
	// Installed is true iff a file exists at BinaryPath.
	Installed bool `json:"installed"`
	// VersionMatch is true iff the installed file's hash matches the
	// embedded binary's hash. False when the GUI shipped a newer
	// iris than what's on disk and Install hasn't run since. Always
	// false when Installed is false.
	VersionMatch bool `json:"versionMatch"`
	// OnPath is true iff the user-scope PATH already contains the
	// directory holding BinaryPath. PATH-edit success doesn't always
	// propagate to the running shell — this reflects on-disk PATH
	// state (Windows registry / rc files), not the parent process's
	// $PATH env var.
	OnPath bool `json:"onPath"`
}

// Bundle is what the desktop app hands to this package: the embedded
// iris binary's bytes plus a label identifying the version baked into
// the desktop build. The label feeds disclosure messages — "We installed
// iris vX.Y.Z to ~/..." — and isn't used for compatibility checks.
type Bundle struct {
	// Bytes is the raw binary content (Mach-O / PE / ELF, depending on
	// host). Empty Bytes means the desktop binary was built without a
	// real iris embedded — Install returns an error rather than writing
	// a placeholder file.
	Bytes []byte
	// Label is a free-form version tag (e.g. "0.1.0+desktop-build-123").
	// Surfaced in user-facing disclosures and logs.
	Label string
}

// targetDirEnv lets tests override the install root without faking out
// the per-OS UserConfigDir / LOCALAPPDATA logic. Empty (the production
// case) → use the platform default.
var targetDirEnv = "IRISBOOKS_CLI_INSTALL_DIR"

// binaryName is the on-disk filename. Per spec the user-visible command
// is `iris`, so even on Windows the dropped binary is iris.exe (which
// shells resolve as `iris`) — see binaryFilename.
const binaryName = "iris"

// installSubdir is the subfolder beneath the per-OS app data root.
// Matches the spec: %LOCALAPPDATA%\IrisBooks\bin on Windows;
// ~/Library/Application Support/IrisBooks/bin on macOS;
// ~/.local/share/IrisBooks/bin on Linux.
const installSubdir = "bin"

// appDir is the per-OS application root used by Install. The
// implementation lives in install_{unix,windows}.go; callers go through
// this top-level helper so the surface is uniform across platforms.
//
// Returns ("", err) when the host has no resolvable user config dir
// (extremely rare — typically only inside locked-down container
// environments). Install treats that as a hard failure.
//
// Tests can override the result by setting the IRISBOOKS_CLI_INSTALL_DIR
// env var to an absolute path; the per-OS implementation honours it.
func appDir() (string, error) {
	if override := os.Getenv(targetDirEnv); override != "" {
		return override, nil
	}
	return platformAppDir()
}

// CurrentStatus reports what's on disk for this host. Cheap — does not
// touch the embedded bundle at all, so the desktop can poll this from
// any UI without paying for repeated hashing of the bundled bytes.
//
// embedded.Bytes is consulted only when computing VersionMatch (so the
// caller can hand in an empty Bundle if it just wants installed/path
// state).
func CurrentStatus(embedded Bundle) (Status, error) {
	dir, err := appDir()
	if err != nil {
		return Status{}, fmt.Errorf("resolve app dir: %w", err)
	}
	binDir := filepath.Join(dir, installSubdir)
	binPath := filepath.Join(binDir, binaryFilename())

	st := Status{BinaryPath: binPath}

	info, err := os.Stat(binPath)
	switch {
	case err == nil && !info.IsDir():
		st.Installed = true
	case os.IsNotExist(err):
		// not installed; leave Installed=false
	case err != nil:
		return st, fmt.Errorf("stat installed binary: %w", err)
	}

	if st.Installed && len(embedded.Bytes) > 0 {
		match, err := sameContents(binPath, embedded.Bytes)
		if err != nil {
			return st, fmt.Errorf("compare installed vs embedded: %w", err)
		}
		st.VersionMatch = match
	}

	onPath, err := pathContainsDir(binDir)
	if err != nil {
		// PATH inspection failure is non-fatal — Install can still run
		// and append; surface the disk state and let the caller decide.
		return st, fmt.Errorf("inspect path state: %w", err)
	}
	st.OnPath = onPath
	return st, nil
}

// Install drops the bundled binary into the per-OS app dir and adds
// that dir to user-scope PATH. Idempotent: re-running with the same
// bundle is a no-op (same hash → no file write; PATH already containing
// the dir → no env edit). Returns the post-install Status so callers
// can echo the disclosure dialog ("Installed iris to <path>; added
// <dir> to your PATH").
//
// The PATH edit is user-scope only — no UAC / sudo on Windows; rc-file
// append on macOS / Linux. Existing shells need to be re-launched for
// the change to take effect (we surface this in the disclosure copy).
func Install(b Bundle) (Status, error) {
	if len(b.Bytes) == 0 {
		return Status{}, fmt.Errorf("iriscli: empty bundle (desktop build is missing the embedded binary)")
	}
	dir, err := appDir()
	if err != nil {
		return Status{}, fmt.Errorf("resolve app dir: %w", err)
	}
	binDir := filepath.Join(dir, installSubdir)
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return Status{}, fmt.Errorf("mkdir bin dir: %w", err)
	}
	binPath := filepath.Join(binDir, binaryFilename())

	// Skip the write when the on-disk file already matches the bundle
	// — saves a few MB of churn each desktop launch.
	already, err := sameContents(binPath, b.Bytes)
	if err != nil {
		return Status{}, fmt.Errorf("compare existing binary: %w", err)
	}
	if !already {
		if err := writeAtomic(binPath, b.Bytes, 0o755); err != nil {
			return Status{}, fmt.Errorf("write binary: %w", err)
		}
	}

	if err := ensurePathContains(binDir); err != nil {
		return Status{}, fmt.Errorf("update PATH: %w", err)
	}

	return CurrentStatus(b)
}

// Uninstall removes the dropped binary and the user-scope PATH entry
// pointing at its directory. Idempotent: missing files / missing PATH
// entries are not errors — they map to the desired terminal state.
// Both steps always run: a locked binary (Windows deleting the copy it
// is running from) must not leave the PATH entry behind too.
//
// Does NOT touch any other IrisBooks data (settings, indexes, books)
// — this is purely the inverse of Install.
func Uninstall() error {
	dir, err := appDir()
	if err != nil {
		return fmt.Errorf("resolve app dir: %w", err)
	}
	binDir := filepath.Join(dir, installSubdir)
	binPath := filepath.Join(binDir, binaryFilename())

	var errs []error
	if err := os.Remove(binPath); err != nil && !os.IsNotExist(err) {
		errs = append(errs, fmt.Errorf("remove binary: %w", err))
	}
	// rmdir-best-effort: only succeeds if empty; that's exactly the
	// outcome we want (don't blow away a user's other artifacts in
	// IrisBooks/bin if for some reason they ended up there). Same for
	// the now-possibly-empty IrisBooks dir above it.
	_ = os.Remove(binDir)
	_ = os.Remove(dir)

	if err := removePathEntry(binDir); err != nil {
		errs = append(errs, fmt.Errorf("revert PATH: %w", err))
	}
	return errors.Join(errs...)
}

// sameContents returns true iff the file at path exists and its
// contents hash to the same SHA-256 as want. Returns (false, nil) when
// the file is missing — that's the "not yet installed" case, not an
// error.
func sameContents(path string, want []byte) (bool, error) {
	cur, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	wantSum := sha256.Sum256(want)
	curSum := sha256.Sum256(cur)
	return hex.EncodeToString(curSum[:]) == hex.EncodeToString(wantSum[:]), nil
}

// writeAtomic writes data to path via a same-directory temp + rename.
// On the rare crash mid-write, the install dir keeps the previous
// binary intact rather than ending up with a half-written executable
// that the OS happily tries to load and explodes on.
func writeAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".iris-bin-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		// best-effort; if the rename succeeds the temp file is gone.
		_ = os.Remove(tmpName)
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
