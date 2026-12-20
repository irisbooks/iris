package claudeskill

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// withTempHome points the package at a freshly-isolated ~/.claude.
// Returns the override dir; t.Setenv unsets the env at cleanup so
// other tests see a clean slate.
func withTempHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(userOverrideEnv, dir)
	return dir
}

func TestInstall_WritesSkillFile(t *testing.T) {
	home := withTempHome(t)

	st, err := Install()
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	want := filepath.Join(home, "skills", "iris", "SKILL.md")
	if st.SkillPath != want {
		t.Errorf("SkillPath = %q, want %q", st.SkillPath, want)
	}
	if !st.Installed {
		t.Error("Installed = false, want true")
	}
	if !st.ContentMatch {
		t.Error("ContentMatch = false right after Install")
	}

	got, err := os.ReadFile(want)
	if err != nil {
		t.Fatalf("read written file: %v", err)
	}
	if string(got) != string(SkillTemplate) {
		t.Error("written file does not byte-equal embedded template")
	}
}

func TestInstall_Idempotent(t *testing.T) {
	withTempHome(t)

	if _, err := Install(); err != nil {
		t.Fatalf("first Install: %v", err)
	}
	st, err := Install()
	if err != nil {
		t.Fatalf("second Install: %v", err)
	}
	if !st.ContentMatch {
		t.Error("ContentMatch flipped to false on no-op re-install")
	}
}

func TestInstall_OverwritesUserEdits(t *testing.T) {
	withTempHome(t)

	if _, err := Install(); err != nil {
		t.Fatalf("Install: %v", err)
	}
	st, err := CurrentStatus()
	if err != nil {
		t.Fatalf("CurrentStatus: %v", err)
	}
	if err := os.WriteFile(st.SkillPath, []byte("# user edited\n"), 0o644); err != nil {
		t.Fatalf("simulate user edit: %v", err)
	}
	st2, err := CurrentStatus()
	if err != nil {
		t.Fatalf("CurrentStatus after edit: %v", err)
	}
	if st2.ContentMatch {
		t.Error("ContentMatch = true after user edit; expected false")
	}

	st3, err := Install()
	if err != nil {
		t.Fatalf("re-Install: %v", err)
	}
	if !st3.ContentMatch {
		t.Error("ContentMatch = false after re-install; expected true")
	}
}

func TestUninstall_RemovesSkillAndDir(t *testing.T) {
	home := withTempHome(t)

	if _, err := Install(); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := Uninstall(); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	st, err := CurrentStatus()
	if err != nil {
		t.Fatalf("CurrentStatus: %v", err)
	}
	if st.Installed {
		t.Error("Installed = true after Uninstall")
	}
	skillDir := filepath.Join(home, "skills", "iris")
	if _, err := os.Stat(skillDir); !os.IsNotExist(err) {
		t.Errorf("skill dir still present: stat err = %v", err)
	}
}

func TestUninstall_Idempotent(t *testing.T) {
	withTempHome(t)
	if err := Uninstall(); err != nil {
		t.Errorf("Uninstall on missing file: %v", err)
	}
	if err := Uninstall(); err != nil {
		t.Errorf("Uninstall again: %v", err)
	}
}

func TestUninstall_PreservesSiblingSkill(t *testing.T) {
	home := withTempHome(t)
	if _, err := Install(); err != nil {
		t.Fatalf("Install: %v", err)
	}
	// Drop a hand-rolled sibling skill to make sure Uninstall doesn't
	// nuke ~/.claude/skills entirely.
	sibling := filepath.Join(home, "skills", "other", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(sibling), 0o755); err != nil {
		t.Fatalf("mkdir sibling: %v", err)
	}
	if err := os.WriteFile(sibling, []byte("# other\n"), 0o644); err != nil {
		t.Fatalf("write sibling: %v", err)
	}
	if err := Uninstall(); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if _, err := os.Stat(sibling); err != nil {
		t.Errorf("sibling skill removed by Uninstall: %v", err)
	}
}

func TestCurrentStatus_DetectsClaudeCodeViaHome(t *testing.T) {
	home := withTempHome(t)
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	st, err := CurrentStatus()
	if err != nil {
		t.Fatalf("CurrentStatus: %v", err)
	}
	if !st.ClaudeCodeFound {
		t.Error("ClaudeCodeFound = false even though ~/.claude exists")
	}
}

func TestCurrentStatus_NoClaudeCodeWhenAbsent(t *testing.T) {
	// `claude` may be on the runner's PATH; if so, that's a legitimate
	// "found" signal and the negative assertion can't be made — skip.
	if _, err := exec.LookPath("claude"); err == nil {
		t.Skip("`claude` is on PATH; can't assert absent")
	}
	t.Setenv(userOverrideEnv, filepath.Join(t.TempDir(), "no-such-dir"))
	st, err := CurrentStatus()
	if err != nil {
		t.Fatalf("CurrentStatus: %v", err)
	}
	if st.ClaudeCodeFound {
		t.Error("ClaudeCodeFound = true with no signals")
	}
}
