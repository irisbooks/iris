//go:build windows

package iriscli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// binaryFilename — Windows shells need the .exe suffix for PATH
// resolution to work; the user types `iris` and Windows resolves it
// via PATHEXT.
func binaryFilename() string {
	return binaryName + ".exe"
}

// platformAppDir resolves %LOCALAPPDATA%\IrisBooks. We use UserCacheDir
// rather than UserConfigDir on Windows because LOCALAPPDATA is the
// Microsoft-blessed location for per-user app data that doesn't roam,
// which is what we want for executables (roaming a binary across
// machines via the AD profile is a bug, not a feature).
func platformAppDir() (string, error) {
	if base, err := os.UserCacheDir(); err == nil {
		return filepath.Join(base, "IrisBooks"), nil
	}
	// Fallback path — should be unreachable on a correctly-configured
	// Windows host but keeps the package buildable on minimal CI.
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "AppData", "Local", "IrisBooks"), nil
	}
	return "", fmt.Errorf("resolve LOCALAPPDATA")
}

// pathContainsDir checks whether the user-scope PATH (registry
// HKCU\Environment\Path) contains dir. We deliberately do NOT check
// the current process's $PATH — Windows doesn't merge user env into
// running processes the way Unix shells do, so the registry is the
// authoritative state for "will future shells see this entry."
func pathContainsDir(dir string) (bool, error) {
	current, err := readUserPath()
	if err != nil {
		return false, err
	}
	return pathStringContains(current, dir), nil
}

// ensurePathContains prepends dir to the user-scope PATH registry
// value if it isn't already present. Idempotent; the modification is
// visible to processes launched after this call (existing shells must
// be restarted, which we surface to the user via the disclosure
// dialog).
func ensurePathContains(dir string) error {
	current, err := readUserPath()
	if err != nil {
		return err
	}
	if pathStringContains(current, dir) {
		return nil
	}
	updated := dir
	if current != "" {
		updated = dir + ";" + current
	}
	return writeUserPath(updated)
}

// removePathEntry strips any occurrence of dir from the user-scope
// PATH. Comparison is case-insensitive (Windows file-system idiom)
// and trims a trailing semicolon to avoid leaving empty PATH
// segments.
func removePathEntry(dir string) error {
	current, err := readUserPath()
	if err != nil {
		return err
	}
	updated := pathStringRemove(current, dir)
	if updated == current {
		return nil
	}
	return writeUserPath(updated)
}

// readUserPath returns HKCU\Environment\Path. A missing value is
// returned as "" (not an error) — that's the legitimate state on a
// fresh user profile that has never had any per-user PATH entries.
func readUserPath() (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE)
	if err != nil {
		return "", fmt.Errorf("open HKCU\\Environment: %w", err)
	}
	defer k.Close()
	value, _, err := k.GetStringValue("Path")
	if err != nil {
		if err == registry.ErrNotExist {
			return "", nil
		}
		return "", fmt.Errorf("read Path value: %w", err)
	}
	return value, nil
}

// writeUserPath sets HKCU\Environment\Path. Uses ExpandString so
// embedded %FOO% references continue to work — many users have
// existing PATH entries like %JAVA_HOME%\bin that the registry
// expects to expand on read.
func writeUserPath(value string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open HKCU\\Environment for write: %w", err)
	}
	defer k.Close()
	if err := k.SetExpandStringValue("Path", value); err != nil {
		return fmt.Errorf("set Path value: %w", err)
	}
	return nil
}

// pathStringContains reports whether the semicolon-delimited PATH
// string includes dir. Comparison is case-insensitive.
func pathStringContains(pathValue, dir string) bool {
	want := strings.ToLower(filepath.Clean(dir))
	for _, entry := range strings.Split(pathValue, ";") {
		if entry == "" {
			continue
		}
		if strings.ToLower(filepath.Clean(entry)) == want {
			return true
		}
	}
	return false
}

// pathStringRemove returns pathValue with all occurrences of dir
// removed (case-insensitive). Trims the result to avoid leading /
// trailing semicolons or doubled separators.
func pathStringRemove(pathValue, dir string) string {
	target := strings.ToLower(filepath.Clean(dir))
	parts := strings.Split(pathValue, ";")
	out := make([]string, 0, len(parts))
	for _, entry := range parts {
		if entry == "" {
			continue
		}
		if strings.ToLower(filepath.Clean(entry)) == target {
			continue
		}
		out = append(out, entry)
	}
	return strings.Join(out, ";")
}
