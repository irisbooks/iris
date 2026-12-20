//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// releaseScript is a release script of the source repository, which a
// standalone iris source release doesn't carry.
func releaseScript(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join("..", "..", "..", "scripts", name)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skip("the release scripts are outside a standalone iris source release")
	}
	return path
}

func TestReleaseVersionGuard(t *testing.T) {
	script := releaseScript(t, "check-release-version.sh")
	for _, version := range []string{"v0.0.0", "v0.2.1", "v12.34.56"} {
		t.Run(version, func(t *testing.T) {
			out, err := exec.Command("bash", script, version).CombinedOutput()
			if err != nil {
				t.Fatalf("stable release refused: %v\n%s", err, out)
			}
		})
	}
}

func TestPublisherRejectsInstallerIncompatibleVersionsBeforeSigning(t *testing.T) {
	script := releaseScript(t, "publish-iris.sh")
	for _, version := range []string{
		"v0.2.1-dev.1", "v0.2.1+build", "v1.2.x", "v1.2.3.4",
		"v01.2.3", "v1.02.3", "v1.2.03", "v1.2.3/path", "v1.2.3\n",
	} {
		t.Run(version, func(t *testing.T) {
			cmd := exec.Command("bash", script, "--env", "dev", version)
			// A rejected version must not even attempt to read the signing key.
			cmd.Env = append(os.Environ(), "MINISIGN_KEY="+filepath.Join(t.TempDir(), "missing.key"))
			out, err := cmd.CombinedOutput()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 2 || !strings.Contains(string(out), "must be a stable vX.Y.Z tag") {
				t.Fatalf("did not refuse incompatible version before preflight: %v\n%s", err, out)
			}
		})
	}
}
