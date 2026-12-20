package main

import (
	"bytes"
	"encoding/json/jsontext"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
)

func captureCLI(t *testing.T, args []string) (string, string, int) {
	t.Helper()
	root := t.TempDir()
	out, err := os.Create(filepath.Join(root, "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	stderr, err := os.Create(filepath.Join(root, "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, stderr
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	code := realMain(args, out, stderr)
	output, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	diagnostics, err := os.ReadFile(stderr.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(output), string(diagnostics), code
}

func TestCommandHelpIsOfflineAndSuccessful(t *testing.T) {
	isolateCredentials(t)
	t.Chdir(t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Error(w, "help must not connect", http.StatusInternalServerError)
	}))
	defer server.Close()
	t.Setenv("IRIS_API_ENDPOINT", server.URL)
	t.Setenv("IRIS_API_TOKEN", "help-test-token")
	for _, path := range helpPaths() {
		t.Run(path, func(t *testing.T) {
			for _, help := range []string{"-h", "--help"} {
				out, stderr, code := captureCLI(t, append(strings.Fields(path), help))
				if code != 0 || out == "" || stderr != "" {
					t.Fatalf("%s %s: exit=%d stdout=%q stderr=%q", path, help, code, out, stderr)
				}
			}
		})
	}
	for _, args := range [][]string{{"--help", "--full"}, {"--help", "--full", "--json"}} {
		if out, stderr, code := captureCLI(t, args); code != 0 || out == "" || stderr != "" {
			t.Fatalf("%v: exit=%d stderr=%q", args, code, stderr)
		}
	}
	if requests.Load() != 0 {
		t.Fatalf("help made %d server requests", requests.Load())
	}
}

// TestHelpFormatting guards the shape of every help page: flag names the
// Usage line promises are described, Go's flag package has not turned
// backquoted usage text into an argument name, no sentinel default or bare
// "Usage of" page leaks, and the default book is explained once.
func TestHelpFormatting(t *testing.T) {
	isolateCredentials(t)
	t.Chdir(t.TempDir())
	flagLine := regexp.MustCompile(`(?m)^  --([a-z][a-z0-9-]*)(.*)$`)
	usageFlag := regexp.MustCompile(`--([a-z][a-z0-9-]*)`)
	bookDefault := regexp.MustCompile(`(?i)\bwalk(s|ing)? up\b|nearest book|defaults to the current book`)
	for _, path := range helpPaths() {
		t.Run(path, func(t *testing.T) {
			out, _, code := captureCLI(t, append(strings.Fields(path), "--help"))
			if code != 0 {
				t.Fatalf("exit=%d", code)
			}
			for _, bad := range []string{"Usage of ", "(default -1)", "(default true)"} {
				if strings.Contains(out, bad) {
					t.Errorf("help contains %q:\n%s", bad, out)
				}
			}
			for _, m := range flagLine.FindAllStringSubmatch(out, -1) {
				if rest := m[2]; rest != "" && !strings.HasPrefix(rest, "\t") && strings.Contains(strings.TrimSpace(rest), " ") {
					t.Errorf("flag -%s has a mangled argument name %q (backquotes in its usage?)", m[1], strings.TrimSpace(rest))
				}
			}
			if n := len(bookDefault.FindAllString(out, -1)); n > 1 {
				t.Errorf("help explains the default book %d times:\n%s", n, out)
			}
			start := strings.Index(out, "Usage:")
			if start < 0 {
				return
			}
			first, _, _ := strings.Cut(out[start:], "\n")
			for _, m := range usageFlag.FindAllStringSubmatch(first, -1) {
				if !regexp.MustCompile(`(?m)^  --` + regexp.QuoteMeta(m[1]) + `(?:[\s]|$)`).MatchString(out) {
					t.Errorf("usage names --%s but help does not describe it:\n%s", m[1], out)
				}
			}
		})
	}
}

func TestFocusedHelpListsSupportedFlags(t *testing.T) {
	isolateCredentials(t)
	t.Chdir(t.TempDir())
	cases := []struct {
		command string
		flags   []string
	}{
		{"init", []string{"name", "region", "language", "chart", "preset", "sample", "currency", "fiscal-start-month", "fiscal-year"}},
		{"status", []string{"task", "record", "packages", "json", "book-path"}},
		{"report tb", []string{"as-of"}},
		{"report bs", []string{"as-of"}},
		{"report pl", []string{"from", "to"}},
		{"report ledger", []string{"account", "as-of"}},
		{"report sum", []string{"by", "from", "to"}},
	}
	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			out, stderr, code := captureCLI(t, append(strings.Fields(tc.command), "--help"))
			if code != 0 || stderr != "" {
				t.Fatalf("help exit=%d stderr=%q", code, stderr)
			}
			flags := tc.flags
			if strings.HasPrefix(tc.command, "report ") {
				flags = append(flags, "mode", "include-drafts", "json", "book-path")
			}
			for _, name := range flags {
				if !regexp.MustCompile(`(?m)^  --` + regexp.QuoteMeta(name) + `(?:\s|$)`).MatchString(out) {
					t.Errorf("help omits flag description for --%s:\n%s", name, out)
				}
			}
			if strings.Contains(out, "Run 'iris init --help'") {
				t.Error("help refers to itself instead of listing advanced flags")
			}
		})
	}
}

// Accounting views have not shipped: their flags still work, but no help
// page, --help --json or command list shows them.
func TestUnlistedViewSurfaceParsesButStaysOutOfHelp(t *testing.T) {
	isolateCredentials(t)
	t.Chdir(t.TempDir())
	full, _, code := captureCLI(t, []string{"--help", "--full"})
	if code != 0 {
		t.Fatalf("exit=%d", code)
	}
	for _, hidden := range []string{"--view", "--view-conflicts"} {
		if strings.Contains(full, hidden) {
			t.Errorf("help shows %q", hidden)
		}
	}
	for _, page := range helpJSON(t, true).Pages {
		for _, f := range page.Flags {
			if f.Name == "view" || f.Name == "view-conflicts" {
				t.Errorf("--help --json lists --%s on %q", f.Name, page.Command)
			}
		}
	}
	root := reportTestBook(t)
	if _, stderr, code := captureCLI(t, []string{"report", "tb", "--view", "missing", "--json", root}); code == 0 || strings.Contains(stderr, "flag provided but not defined") {
		t.Errorf("--view stopped parsing: exit=%d stderr=%s", code, stderr)
	}
}

func TestInterspersedFlagsRespectValuesAndEndOfOptions(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	amount := fs.Int("amount", 0, "amount")
	var views multiFlag
	fs.Var(&views, "view", "view")
	enabled := fs.Bool("enabled", false, "enabled")
	if err := parseFlags(fs, []string{"record.md", "--amount", "-3", "--view", "tax", "--enabled", "--view=management", "--", "--literal.md"}); err != nil {
		t.Fatal(err)
	}
	if *amount != -3 || !*enabled || !reflect.DeepEqual([]string(views), []string{"tax", "management"}) || !reflect.DeepEqual(fs.Args(), []string{"record.md", "--literal.md"}) {
		t.Fatal(*amount, *enabled, views, fs.Args())
	}
}

func TestReportFlagsCanFollowBookPath(t *testing.T) {
	root := reportTestBook(t)
	before, stderr, code := captureCLI(t, []string{"report", "tb", "--as-of", "2026-04-30", root})
	if code != 0 {
		t.Fatal(stderr)
	}
	after, stderr, code := captureCLI(t, []string{"report", "tb", root, "--as-of", "2026-04-30"})
	if code != 0 || before != after {
		t.Fatal(code, stderr, before, after)
	}
}

func TestCommandErrorsStayOnStderr(t *testing.T) {
	for _, args := range [][]string{{"status", "--unknown"}, {"journal", "unknown"}, {"overlay", "unknown"}} {
		out, stderr, code := captureCLI(t, args)
		if code != 2 || out != "" || stderr == "" {
			t.Fatal(args, code, out, stderr)
		}
	}
	var out, stderr bytes.Buffer
	if code := runDocs([]string{"--help"}, &out, &stderr); code != 0 || out.Len() == 0 || stderr.Len() != 0 {
		t.Fatal(code, out.String(), stderr.String())
	}
}

// Unknown names get one line when a likely match exists (an `iris api`
// subcommand at the top level, a version flag, a near typo); a name with no
// likely match gets the usage.
func TestUnknownCommandHints(t *testing.T) {
	hints := map[string]string{
		"login":    "Use `iris api login`.",
		"whoami":   "Use `iris api whoami`.",
		"stauts":   "Did you mean `iris status`?",
		"validtae": "Did you mean `iris validate`?",
		"val":      "Did you mean `iris validate`?",
		"-v":       "Did you mean `iris --version`?",
		"-V":       "Did you mean `iris --version`?",
	}
	if !editionHas("api") {
		delete(hints, "login")
		delete(hints, "whoami")
	}
	for name, want := range hints {
		_, stderr, code := captureCLI(t, []string{name})
		if code != 2 || !strings.Contains(stderr, want) || strings.Contains(stderr, "Usage:") {
			t.Errorf("%s: exit=%d stderr=%s", name, code, stderr)
		}
	}
	_, stderr, code := captureCLI(t, []string{"frobnicate"})
	if code != 2 || !strings.Contains(stderr, "Usage:") {
		t.Errorf("frobnicate: exit=%d stderr=%s", code, stderr)
	}
}

// A removed command is unknown, as if it had never existed: no line names
// where its work went. Only the generic near-typo guess may still fire.
func TestRemovedCommandsGiveNoMovedToHint(t *testing.T) {
	for _, args := range [][]string{
		{"autocomplete"}, {"help"}, {"balance"}, {"organize"}, {"references"}, {"show"},
		{"attention"}, {"conflicts"}, {"allocation"}, {"financial"}, {"context"}, {"search"},
		{"overlay", "list"}, {"api", "books", "link"},
		{"api", "seal"}, {"api", "balance"}, {"api", "holdings"}, {"api", "networth"}, {"api", "export"},
		{"api", "price"}, {"api", "grants"}, {"api", "inbox"}, {"api", "config"}, {"api", "token"},
	} {
		if !editionHas(args...) {
			continue
		}
		out, stderr, code := captureCLI(t, args)
		if code != 2 || out != "" || !strings.Contains(stderr, "unknown") {
			t.Errorf("%v: exit=%d out=%s stderr=%s", args, code, out, stderr)
		}
		if !strings.Contains(stderr, "Usage:") && !strings.Contains(stderr, "Did you mean") {
			t.Errorf("%v: neither the usage nor a near-typo guess: %s", args, stderr)
		}
		first, _, _ := strings.Cut(stderr, "\n")
		for _, moved := range []string{"Use `", "Run `", "web app", "Sync or clone", "comparison figures"} {
			if strings.Contains(first, moved) {
				t.Errorf("%v: names where the work went (%q): %s", args, moved, stderr)
			}
		}
	}
}

func TestRenamedCommandsHaveNoCompatibilityAliases(t *testing.T) {
	for _, name := range []string{"autocomplete", "show", "attention", "references", "balance", "organize", "conflicts"} {
		out, stderr, code := captureCLI(t, []string{name, "--help"})
		if code != 2 || out != "" || !strings.Contains(stderr, "unknown command") {
			t.Fatal(name, code, out, stderr)
		}
	}
	for _, path := range []string{"journal complete"} {
		out, stderr, code := captureCLI(t, append(strings.Fields(path), "--help"))
		if code != 0 || !strings.Contains(out, "Usage:") || stderr != "" {
			t.Fatal(path, code, out, stderr)
		}
	}
}

func TestLocalBookSelectorsAndRecoveryJSON(t *testing.T) {
	root := reportTestBook(t)
	t.Chdir(t.TempDir())
	before, stderr, code := captureCLI(t, []string{"status", root, "--json"})
	if code != 0 {
		t.Fatal(stderr)
	}
	after, stderr, code := captureCLI(t, []string{"status", "--book-path", root, "--json"})
	if code != 0 || before != after {
		t.Fatal(code, stderr, before, after)
	}
	for _, args := range [][]string{
		{"status", root, "--book-path", root},
		{"status", root, "unexpected"},
	} {
		out, stderr, code := captureCLI(t, args)
		if code != 2 || out != "" || stderr == "" {
			t.Fatal(args, code, out, stderr)
		}
	}
	if editionHas("diff") {
		_, stderr, code = captureCLI(t, []string{"diff", "--book-path", root})
		if code != 0 || stderr != "" {
			t.Fatal(code, stderr)
		}
	}
}

func TestRecipeCLIRequiresApplyToWrite(t *testing.T) {
	root := filepath.Join(t.TempDir(), "book")
	if _, err := initWithRegionPackages(book.InitOptions{Path: root, Region: "JP", Language: "en", FiscalYear: 2026}); err != nil {
		t.Fatal(err)
	}
	target := "filings/2026/calculation.md"
	args := []string{"overlay", "recipe", "jp-tax-filing.shouhizei-general", "--set", "from=2026-01-01", "--set", "to=2026-12-31", "--out", target, "--json", "--book-path", root}
	out, stderr, code := captureCLI(t, args)
	if code != 0 || stderr != "" || !jsontext.Value([]byte(out)).IsValid() {
		t.Fatal(code, out, stderr)
	}
	if _, err := os.Stat(filepath.Join(root, target)); !os.IsNotExist(err) {
		t.Fatal("recipe preview wrote a filing", err)
	}
	out, stderr, code = captureCLI(t, append(args, "--apply"))
	if code != 0 || stderr != "" {
		t.Fatal(code, out, stderr)
	}
	if _, err := os.Stat(filepath.Join(root, target)); err != nil {
		t.Fatal(err)
	}
}

func TestValidationApplyBooleanDoesNotRepeatWrites(t *testing.T) {
	root, rel := preparationBook(t)
	local := filepath.Join(root, book.DirOverlays)
	mustMkdir(t, filepath.Join(local, "derive"))
	mustWrite(t, filepath.Join(local, "overlay.yaml"), "id: validation-apply\nextends: ["+overlay.EmbeddedDefaultPin("journal-balance")+", tax-policy@1-dev, platform-import@1-dev]\n")
	mustWrite(t, filepath.Join(local, "derive/value.yaml"), `derivations:
- id: local.first
  target: line
  when: '!has(line.validation_first)'
  field: validation_first
  expr: '1'
  message: {en: First reviewed proposal}
- id: local.second
  target: line
  when: 'has(line.validation_first) && !has(line.validation_second)'
  field: validation_second
  expr: '2'
  message: {en: New proposal after applying the first}
`)
	cfg := readBookConfig(t, root)
	merged, err := overlay.LoadBookLayer(os.DirFS(root), book.DirOverlays, mustResolvePublished(t, root, cfg))
	if err != nil {
		t.Fatal(err)
	}
	if err := recordTrustedOverlay(root, merged.BookSHA); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := captureCLI(t, []string{"validate", root, "--apply=true", "--json"})
	// Other unfinished fixture fields may still fail validation; new proposals must stay hints.
	if code > 1 || !jsontext.Value([]byte(out)).IsValid() {
		t.Fatal(code, out, stderr)
	}
	raw, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil || !strings.Contains(string(raw), "validation_first:") || strings.Contains(string(raw), "validation_second:") || strings.Count(stderr, "validating again") != 1 {
		t.Fatal("revalidation applied a new, unreviewed proposal", code, stderr, string(raw), err)
	}
}

// Help lists flags as --name, the form the docs use, and never in Go's own
// single-dash form: on help pages and in the usage an argument error prints.
func TestHelpListsFlagsWithTwoDashes(t *testing.T) {
	isolateCredentials(t)
	t.Chdir(t.TempDir())
	goStyle := regexp.MustCompile(`(?m)^  -[A-Za-z]`)
	for _, path := range append([]string{""}, helpPaths()...) {
		out, _, _ := captureCLI(t, append(strings.Fields(path), "--help"))
		if goStyle.MatchString(out) {
			t.Errorf("iris %s --help lists a -name flag:\n%s", path, out)
		}
	}
	_, stderr, code := captureCLI(t, []string{"yearend", "--zzz"})
	if code != 2 || goStyle.MatchString(stderr) || !strings.Contains(stderr, "  --dry-run") {
		t.Errorf("usage after an argument error: exit=%d\n%s", code, stderr)
	}
}

// `--json false` turns the switch on and reads "false" as an argument in
// Go's flag package; say how to write it instead of failing elsewhere.
func TestSwitchFlagWithSeparateValueIsExplained(t *testing.T) {
	isolateCredentials(t)
	root := reportTestBook(t)
	for _, value := range []string{"false", "true"} {
		out, stderr, code := captureCLI(t, []string{"validate", "--json", value, root})
		if code != 2 || out != "" || !strings.Contains(stderr, "--json is a switch and takes no separate value: write --json, or --json=false") {
			t.Errorf("--json %s: exit=%d stdout=%q stderr=%q", value, code, out, stderr)
		}
	}
	if _, stderr, code := captureCLI(t, []string{"validate", "--json=false", root}); code != 0 && code != 1 || strings.Contains(stderr, "switch") {
		t.Errorf("--json=false: exit=%d stderr=%q", code, stderr)
	}
	// A value flag followed by "false" is that flag's value, not this case.
	if _, stderr, _ := captureCLI(t, []string{"report", "tb", "--view", "false", root}); strings.Contains(stderr, "is a switch") {
		t.Errorf("--view false read as a switch: %s", stderr)
	}
}
