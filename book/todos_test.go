package book

import (
	"strings"
	"testing"
)

func TestOpenTodos(t *testing.T) {
	body := strings.Join([]string{
		"Lunch with a client.",
		"",
		"- [ ] Receipt still to come",
		"* []  Confirm the account",
		"  1. [ ] nested and numbered",
		"- [x] Asked the client",
		"- [X] done too",
		"- [ ]",
		"- [link](raw/a.pdf)",
		"- [ ]not a task",
		"```",
		"- [ ] inside a fence",
		"```",
		"~~~md",
		"- [ ] inside a tilde fence",
		"~~~",
		"- [ ] after the fences",
	}, "\n")
	got := OpenTodos(body)
	want := []string{"Receipt still to come", "Confirm the account", "nested and numbered", "", "after the fences"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q, want %q", got, want)
	}
}
