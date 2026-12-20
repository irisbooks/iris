// Package claudeskill writes the bundled "iris" Claude Code skill into
// the user's Claude Code skills directory (~/.claude/skills/iris/),
// telling Claude Code when to invoke which iris subcommand.
//
// Pairs with internal/iriscli (which puts the iris binary on PATH):
// the binary is what gets executed, the skill is what tells Claude
// it should be executed in the first place.
//
// See features/CLI Distribution.md (Wave 10 Slice 2) for the user
// story this serves. Detect-Claude-Code-presence semantics live here
// rather than at the call site so the desktop UI stays a thin viewer.
package claudeskill

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// SkillTemplate is the markdown body written to ~/.claude/skills/iris/SKILL.md.
// Edits to skill.md are picked up at next desktop build — the file is
// embedded, not read at runtime, so the user's installed copy stays in
// lockstep with whichever desktop release they're on.
//
//go:embed skill.md
var SkillTemplate []byte

// Status describes the on-disk state of the iris skill file plus
// whether Claude Code itself appears to be present on this host.
type Status struct {
	// SkillPath is the absolute filesystem location the skill lives
	// (or would live) at on this host. Always populated.
	SkillPath string `json:"skillPath"`
	// Installed is true iff a file exists at SkillPath.
	Installed bool `json:"installed"`
	// ContentMatch is true iff the file at SkillPath byte-for-byte
	// matches the embedded template. False when the user has edited
	// the file by hand or when the desktop has been updated since the
	// last Install.
	ContentMatch bool `json:"contentMatch"`
	// ClaudeCodeFound is a best-effort signal that Claude Code is
	// installed on this host. We accept either a `claude` executable
	// on PATH or an existing ~/.claude directory. Either is enough
	// to mean "writing a skill here will be discovered."
	ClaudeCodeFound bool `json:"claudeCodeFound"`
}

// userOverrideEnv lets tests override ~/.claude without faking out
// os.UserHomeDir. Empty (the production case) → use the real home.
const userOverrideEnv = "IRISBOOKS_CLAUDE_HOME"

// skillName is the directory under ~/.claude/skills/ that scopes our
// skill. Matches the value in the SKILL.md frontmatter so Claude Code
// surfaces it under the same identifier.
const skillName = "iris"

// skillFilename is the exact filename Claude Code looks for inside
// each skill directory.
const skillFilename = "SKILL.md"

// claudeHome resolves the directory that holds Claude Code state
// (~/.claude on every supported platform — Claude Code uses the same
// path on macOS, Linux, and Windows).
func claudeHome() (string, error) {
	if override := os.Getenv(userOverrideEnv); override != "" {
		return override, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("user home dir: %w", err)
	}
	return filepath.Join(home, ".claude"), nil
}

// skillPath returns the absolute path to the SKILL.md file.
func skillPath() (string, error) {
	home, err := claudeHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "skills", skillName, skillFilename), nil
}

// CurrentStatus reports what's on disk for this host. Cheap; safe to
// poll from any UI render.
func CurrentStatus() (Status, error) {
	p, err := skillPath()
	if err != nil {
		return Status{}, err
	}
	st := Status{SkillPath: p}

	if data, err := os.ReadFile(p); err == nil {
		st.Installed = true
		st.ContentMatch = bytes.Equal(data, SkillTemplate)
	} else if !errors.Is(err, os.ErrNotExist) {
		return st, fmt.Errorf("read skill: %w", err)
	}

	st.ClaudeCodeFound = detectClaudeCode()
	return st, nil
}

// Install writes the embedded skill template to ~/.claude/skills/iris/SKILL.md,
// creating parent directories as needed. Idempotent: a no-op when the
// on-disk content already matches the embedded bytes. Returns the
// post-install Status so the UI can show the path it just wrote.
//
// Does NOT refuse when ClaudeCodeFound is false — writing the skill
// ahead of installing Claude Code is harmless (the directory is
// authoritative once Claude Code shows up). The UI surfaces a hint
// instead of blocking.
func Install() (Status, error) {
	p, err := skillPath()
	if err != nil {
		return Status{}, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return Status{}, fmt.Errorf("mkdir skill dir: %w", err)
	}

	already, err := sameContents(p, SkillTemplate)
	if err != nil {
		return Status{}, fmt.Errorf("compare existing skill: %w", err)
	}
	if !already {
		if err := writeAtomic(p, SkillTemplate, 0o644); err != nil {
			return Status{}, fmt.Errorf("write skill: %w", err)
		}
	}
	return CurrentStatus()
}

// Uninstall removes the SKILL.md file and the parent skill directory
// (best-effort rmdir). Idempotent: missing file is not an error.
//
// Doesn't touch ~/.claude or sibling skills — only the iris-named
// directory we own.
func Uninstall() error {
	p, err := skillPath()
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove skill: %w", err)
	}
	// rmdir-best-effort: only succeeds when the dir has nothing else
	// in it, which is the desired terminal state.
	_ = os.Remove(filepath.Dir(p))
	return nil
}

// detectClaudeCode reports whether Claude Code looks installed on
// this host. Two complementary signals — either is sufficient:
//
//   - `claude` on PATH (the canonical install path)
//   - ~/.claude exists (the user has run Claude Code at least once)
//
// Both can produce false negatives in unusual setups; this is purely
// advisory for the UI and never gates Install.
func detectClaudeCode() bool {
	if _, err := exec.LookPath("claude"); err == nil {
		return true
	}
	home, err := claudeHome()
	if err != nil {
		return false
	}
	if info, err := os.Stat(home); err == nil && info.IsDir() {
		return true
	}
	return false
}

// sameContents returns true iff the file at path exists and matches
// want byte-for-byte (compared via SHA-256). Missing file → (false, nil).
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
// Crash mid-write leaves the previous SKILL.md intact rather than
// truncating it.
func writeAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".SKILL-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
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
