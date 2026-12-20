package notices

import (
	"os/exec"
	"strings"
	"testing"
)

func TestNoticesAreCurrent(t *testing.T) {
	cmd := exec.Command("go", "run", "generate.go", "-check")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("stale notices: %v\n%s", err, output)
	}
}

func TestNoticesStartWithIrisLicence(t *testing.T) {
	for _, want := range []string{"iris (https://github.com/irisbooks/iris)\n\n", "Apache License", "Go (https://go.dev)", "cel.dev/cel-go"} {
		if !strings.Contains(Text(), want) {
			t.Errorf("notices lack %q", want)
		}
	}
	if !strings.HasPrefix(Text(), "iris (https://github.com/irisbooks/iris)") {
		t.Error("notices must open with iris's own licence")
	}
}
