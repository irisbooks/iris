//go:build !windows

package iriscli

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/irisbooks/iris/internal/atomicfile"
)

// binaryFilename — on Unix the dropped file has no extension; it's a
// plain executable Mach-O / ELF. The Windows side uses `iris.exe`.
func binaryFilename() string {
	return binaryName
}

// platformAppDir resolves the platform-canonical per-user IrisBooks
// directory.
//
//   - macOS: ~/Library/Application Support/IrisBooks (via os.UserConfigDir)
//   - Linux: $XDG_DATA_HOME/IrisBooks or ~/.local/share/IrisBooks
//
// On macOS UserConfigDir already returns Application Support, so we
// just append the product folder. On Linux we explicitly pick the data
// dir over the config dir because executables go in data, not config —
// the spec calls out ~/.local/share for that reason.
func platformAppDir() (string, error) {
	if runtime.GOOS == "linux" {
		if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
			return filepath.Join(xdg, "IrisBooks"), nil
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("user home dir: %w", err)
		}
		return filepath.Join(home, ".local", "share", "IrisBooks"), nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("user config dir: %w", err)
	}
	return filepath.Join(base, "IrisBooks"), nil
}

// pathMarkerStart / End delimit the auto-generated PATH-extension block
// we append to the user's shell rc file. We only ever modify content
// between these markers — anything the user added by hand is left
// alone, including commands that happen to mention `iris`.
const (
	pathMarkerStart = "# >>> IrisBooks CLI integration >>>"
	pathMarkerEnd   = "# <<< IrisBooks CLI integration <<<"
)

// pathContainsDir reports whether `dir` is already on the user's
// resolved PATH. Two complementary signals are checked:
//   - the running process's $PATH (so a freshly-launched terminal
//     reports correctly),
//   - the rc-file marker block (so a brand-new shell would also see it).
//
// Either positive answer is sufficient — we want to err on the side of
// "don't append duplicate entries" rather than "always append."
func pathContainsDir(dir string) (bool, error) {
	if envHas, err := envPathContains(dir); err == nil && envHas {
		return true, nil
	}
	files, err := candidateRCFiles()
	if err != nil {
		return false, err
	}
	for _, f := range files {
		ok, err := rcFileContainsMarker(f)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// ensurePathContains writes a marker block to every shell rc file we
// know about (zsh + bash + sh), idempotently. Touching multiple files
// is the right move here — users routinely have both .zshrc and
// .bashrc, and we don't know which one Claude Code will be invoked
// under.
func ensurePathContains(dir string) error {
	files, err := candidateRCFiles()
	if err != nil {
		return err
	}
	if len(files) == 0 {
		// No HOME, no rc files. Nothing to do; CurrentStatus will
		// report OnPath=false. Caller can surface the warning.
		return nil
	}
	for _, f := range files {
		if err := writeMarkerBlock(f, dir); err != nil {
			return fmt.Errorf("update %s: %w", f, err)
		}
	}
	return nil
}

// removePathEntry strips the marker block from every candidate rc file.
// Files we never wrote to keep their content unchanged because the
// stripping logic only acts on the exact marker pair it would have
// emitted.
func removePathEntry(_ string) error {
	files, err := candidateRCFiles()
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := stripMarkerBlock(f); err != nil {
			return fmt.Errorf("clean %s: %w", f, err)
		}
	}
	return nil
}

// candidateRCFiles returns the set of shell rc files we manage. Each
// must already exist OR be a canonical name that we can safely create
// (zsh and bash both source these on login). We don't touch /etc/* —
// system-wide PATH editing requires sudo and is out of scope for the
// user-only Wave 10 Slice 1 install path.
func candidateRCFiles() ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		// On platforms without a HOME (tests with empty env, certain
		// containers), an empty list is the honest answer. The caller
		// surfaces "OnPath=false" so the disclosure dialog can still
		// recommend a manual PATH edit.
		return nil, nil
	}
	out := []string{
		filepath.Join(home, ".zshrc"),
		filepath.Join(home, ".bashrc"),
		filepath.Join(home, ".profile"),
	}
	return out, nil
}

// envPathContains reports whether $PATH (the running process's env)
// already includes dir. Comparison is exact-match on the cleaned path
// — symlink-equivalence checks would be a nice-to-have but Wails
// usually inherits the user's login PATH cleanly.
func envPathContains(dir string) (bool, error) {
	want := filepath.Clean(dir)
	for _, entry := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.Clean(entry) == want {
			return true, nil
		}
	}
	return false, nil
}

// rcFileContainsMarker scans path for the marker pair. Missing file is
// not an error — that's just "no marker yet."
func rcFileContainsMarker(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		if strings.HasPrefix(scanner.Text(), pathMarkerStart) {
			return true, nil
		}
	}
	return false, scanner.Err()
}

// writeMarkerBlock appends or updates the marker block in path so the
// PATH-prepending export points at dir. Atomic via temp+rename. If the
// file doesn't exist we create it — both .zshrc and .bashrc will be
// sourced by their respective shells on next login regardless of who
// created them.
func writeMarkerBlock(path, dir string) error {
	want := buildMarkerBlock(dir)

	existing, err := readFileOrEmpty(path)
	if err != nil {
		return err
	}

	updated, changed := replaceOrAppendMarker(existing, want)
	if !changed {
		return nil
	}
	return atomicfile.WriteMode(path, updated, rcFileMode(path))
}

// rcFileMode keeps an existing rc file's permissions across the atomic
// rewrite: a ~/.zshrc kept 0600 because it holds API keys must not come
// back world-readable. New files get the usual 0644.
func rcFileMode(path string) os.FileMode {
	if fi, err := os.Stat(path); err == nil {
		return fi.Mode().Perm()
	}
	return 0o644
}

// stripMarkerBlock removes our marker block from path, leaving any
// other content untouched. Missing file is a no-op.
func stripMarkerBlock(path string) error {
	existing, err := readFileOrEmpty(path)
	if err != nil {
		return err
	}
	if len(existing) == 0 {
		return nil
	}
	updated, changed := stripMarker(existing)
	if !changed {
		return nil
	}
	if len(bytes.TrimSpace(updated)) == 0 {
		// We're the only reason the file exists — remove it rather
		// than leaving a stranded zero-byte rc file.
		return os.Remove(path)
	}
	return atomicfile.WriteMode(path, updated, rcFileMode(path))
}

// readFileOrEmpty returns the file contents, or an empty slice when
// the file is missing. Other I/O errors propagate.
func readFileOrEmpty(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return b, nil
}

// buildMarkerBlock formats the marker pair + the export line. Trailing
// newline keeps the block separated from whatever the user appends
// later.
func buildMarkerBlock(dir string) []byte {
	var buf bytes.Buffer
	buf.WriteString(pathMarkerStart)
	buf.WriteString("\n")
	buf.WriteString("# Added by IrisBooks Desktop so the bundled `iris` CLI is on PATH.\n")
	buf.WriteString("# Remove this block (or run \"Uninstall CLI integration\" in Settings) to revert.\n")
	fmt.Fprintf(&buf, "export PATH=%q:$PATH\n", dir)
	buf.WriteString(pathMarkerEnd)
	buf.WriteString("\n")
	return buf.Bytes()
}

// replaceOrAppendMarker swaps the existing marker block (if any) for
// want, or appends want when no block exists yet. Returns the new
// contents and whether anything changed.
func replaceOrAppendMarker(existing, want []byte) ([]byte, bool) {
	startIdx, endIdx, ok := findMarkerSpan(existing)
	if !ok {
		// No marker yet — append.
		var buf bytes.Buffer
		buf.Write(existing)
		// Ensure exactly one separating newline before our block.
		if len(existing) > 0 && !bytes.HasSuffix(existing, []byte("\n")) {
			buf.WriteByte('\n')
		}
		if len(existing) > 0 {
			buf.WriteByte('\n')
		}
		buf.Write(want)
		return buf.Bytes(), true
	}
	// Marker exists — verify content matches before claiming a write
	// is needed. Same dir + same template = no-op.
	if bytes.Equal(existing[startIdx:endIdx], want) {
		return existing, false
	}
	var buf bytes.Buffer
	buf.Write(existing[:startIdx])
	buf.Write(want)
	buf.Write(existing[endIdx:])
	return buf.Bytes(), true
}

// stripMarker removes the marker span (inclusive of both delimiter
// lines and a single trailing newline if present) from data. Returns
// the new contents and whether anything changed.
func stripMarker(data []byte) ([]byte, bool) {
	startIdx, endIdx, ok := findMarkerSpan(data)
	if !ok {
		return data, false
	}
	var buf bytes.Buffer
	buf.Write(data[:startIdx])
	buf.Write(data[endIdx:])
	return buf.Bytes(), true
}

// findMarkerSpan locates the byte range covering the marker block,
// inclusive of both delimiter lines + the newline after end. Returns
// (-1,-1,false) when no complete pair exists. A start without a
// matching end is treated as "no block" to avoid stripping arbitrary
// content past a malformed marker.
func findMarkerSpan(data []byte) (int, int, bool) {
	startBytes := []byte(pathMarkerStart)
	endBytes := []byte(pathMarkerEnd)
	startIdx := bytes.Index(data, startBytes)
	if startIdx < 0 {
		return 0, 0, false
	}
	// Find end after start.
	rel := bytes.Index(data[startIdx:], endBytes)
	if rel < 0 {
		return 0, 0, false
	}
	endIdx := startIdx + rel + len(endBytes)
	// Consume the trailing newline so we don't leave a stranded blank line.
	if endIdx < len(data) && data[endIdx] == '\n' {
		endIdx++
	}
	return startIdx, endIdx, true
}
