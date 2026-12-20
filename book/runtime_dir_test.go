package book

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func readRuntimeIgnore(t *testing.T, root string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, DirIris, ".gitignore"))
	if err != nil {
		t.Fatalf("read .iris/.gitignore: %v", err)
	}
	return string(b)
}

func TestEnsureRuntimeDirIgnoresItself(t *testing.T) {
	root := t.TempDir()
	for range 2 { // the second call must be a no-op
		if err := EnsureRuntimeDir(root); err != nil {
			t.Fatalf("EnsureRuntimeDir: %v", err)
		}
	}
	if got := readRuntimeIgnore(t, root); got != runtimeGitignore {
		t.Errorf(".iris/.gitignore = %q, want %q", got, runtimeGitignore)
	}
	info, err := os.Stat(filepath.Join(root, DirIris))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Errorf(".iris mode = %v, want 0700", info.Mode().Perm())
	}
}

// A .iris/ written before it carried an ignore file gains one; one that
// already has an ignore file keeps it as it is.
func TestEnsureRuntimeDirHealsAndKeepsIgnore(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, DirIris), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := EnsureRuntimeDir(root); err != nil {
		t.Fatalf("EnsureRuntimeDir: %v", err)
	}
	if got := readRuntimeIgnore(t, root); got != runtimeGitignore {
		t.Errorf("healed .iris/.gitignore = %q", got)
	}

	custom := "*\n!notes.txt\n"
	if err := os.WriteFile(filepath.Join(root, DirIris, ".gitignore"), []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnsureRuntimeDir(root); err != nil {
		t.Fatalf("EnsureRuntimeDir: %v", err)
	}
	if got := readRuntimeIgnore(t, root); got != custom {
		t.Errorf("existing .iris/.gitignore rewritten to %q", got)
	}
}

func TestEnsureRuntimeDirRefusesSymlink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, DirIris)); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if err := EnsureRuntimeDir(root); err == nil {
		t.Fatal("EnsureRuntimeDir followed a symlinked .iris")
	}
	if _, err := os.Stat(filepath.Join(outside, ".gitignore")); !os.IsNotExist(err) {
		t.Errorf("wrote through the symlink: %v", err)
	}
}

// Reading an existing id is where most commands first touch .iris/, so
// books whose .iris/ predates the ignore file pick it up there.
func TestEnsureLocalIDAddsRuntimeIgnore(t *testing.T) {
	root := t.TempDir()
	id, err := EnsureLocalID(root)
	if err != nil {
		t.Fatalf("EnsureLocalID: %v", err)
	}
	ignore := filepath.Join(root, DirIris, ".gitignore")
	if err := os.Remove(ignore); err != nil {
		t.Fatalf("remove: %v", err)
	}
	again, err := EnsureLocalID(root)
	if err != nil || again != id {
		t.Fatalf("EnsureLocalID = %q, %v; want %q", again, err, id)
	}
	if got := readRuntimeIgnore(t, root); got != runtimeGitignore {
		t.Errorf(".iris/.gitignore = %q", got)
	}
}

// The root template is embedded at build time, so this fails in any build
// made from a checkout that lacks it.
func TestInitKeepsMachineFilesOutOfGit(t *testing.T) {
	root := filepath.Join(t.TempDir(), "book")
	if _, err := InitBook(InitOptions{Path: root, Name: "git", Region: "JP"}); err != nil {
		t.Fatalf("InitBook: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(root, ".gitignore"))
	if err != nil {
		t.Fatalf("root .gitignore: %v", err)
	}
	if !strings.Contains(string(b), "\n.mcp.json\n") {
		t.Errorf("root .gitignore does not ignore .mcp.json:\n%s", b)
	}
	if got := readRuntimeIgnore(t, root); got != runtimeGitignore {
		t.Errorf(".iris/.gitignore = %q", got)
	}

	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	if err := os.WriteFile(filepath.Join(root, ".mcp.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		cmd := exec.Command(gitBin, args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("init", "-q")
	status := git("status", "--porcelain", "--untracked-files=all")
	for _, line := range strings.Split(status, "\n") {
		if strings.Contains(line, DirIris+"/") || strings.Contains(line, ".mcp.json") {
			t.Errorf("git would commit %q", strings.TrimSpace(line))
		}
	}
	if !strings.Contains(status, "config/book.yaml") {
		t.Errorf("git status lost the book itself:\n%s", status)
	}
}
