package main

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// helpJSON runs `iris [command …] --help [--full] --json` and decodes it.
func helpJSON(t *testing.T, full bool, command ...string) helpCatalog {
	t.Helper()
	args := append(slices.Clone(command), "--help", "--json")
	if full {
		args = append(args, "--full")
	}
	out, stderr, code := captureCLI(t, args)
	if code != 0 || stderr != "" {
		t.Fatalf("%v: exit=%d stderr=%q", args, code, stderr)
	}
	var catalog helpCatalog
	if err := jsonv2.Unmarshal([]byte(out), &catalog); err != nil {
		t.Fatal(err, out)
	}
	return catalog
}

// A command's subcommands table is what it dispatches and what `--help
// --full` walks. Each help page must name exactly its table's subcommands:
// none undocumented, and none documented that the table would not run. The
// root page is printed from the commands table itself.
func TestHelpPagesNameTheirSubcommands(t *testing.T) {
	isolateCredentials(t)
	t.Chdir(t.TempDir())
	for _, page := range helpJSON(t, true).Pages[1:] {
		var want []string
		for _, child := range page.Subcommands {
			want = append(want, strings.TrimPrefix(child, page.Command+" "))
		}
		got := subcommandsNamedIn(page.Command, page.Text)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("iris %s help names subcommands %v; its table has %v", page.Command, got, want)
		}
	}
}

// subcommandsNamedIn reads the subcommand names a help page states: entries
// of a "…subcommands:" block, `iris <command> <a|b>` anywhere, and the word
// after `iris <command>` on a usage line.
func subcommandsNamedIn(command, text string) []string {
	alternatives := regexp.MustCompile(`^[\[<]([a-z][a-z-]*(?:\|[a-z][a-z-]*)+)[\]>]$`)
	word := regexp.MustCompile(`^[a-z][a-z-]*$`)
	blockEntry := regexp.MustCompile(`^  ([a-z][a-z-]*)(?:\s|$)`)
	named := map[string]bool{}
	inBlock := false
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\n")
		trimmed := strings.TrimSpace(line)
		// "Subcommands:", "Account subcommands (no book id required):"
		if strings.HasSuffix(trimmed, ":") && strings.Contains(strings.ToLower(trimmed), "subcommands") {
			inBlock = true
			continue
		}
		if inBlock {
			if trimmed == "" {
				inBlock = false
			} else if m := blockEntry.FindStringSubmatch(line); m != nil {
				named[m[1]] = true
			}
			continue
		}
		// A bare word counts only on a usage line: prose quotes topics and IDs.
		usageLine := strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(trimmed, "Usage:")), "iris ")
		for _, rest := range strings.Split(line, "iris "+command+" ")[1:] {
			next, _, _ := strings.Cut(rest, " ")
			next = strings.TrimRight(next, "'`.,")
			if m := alternatives.FindStringSubmatch(next); m != nil {
				for _, name := range strings.Split(m[1], "|") {
					named[name] = true
				}
			} else if usageLine && word.MatchString(next) {
				named[next] = true
			}
		}
	}
	names := slices.Collect(maps.Keys(named))
	slices.Sort(names)
	return names
}

func TestHelpFullPrintsEveryPage(t *testing.T) {
	isolateCredentials(t)
	t.Chdir(t.TempDir())
	out, stderr, code := captureCLI(t, []string{"--help", "--full"})
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	header := regexp.MustCompile(`(?m)^## iris(?: (.+))?$`)
	var headed []string
	for _, m := range header.FindAllStringSubmatch(out, -1) {
		headed = append(headed, m[1])
	}
	if want := append([]string{""}, helpPaths()...); !slices.Equal(headed, want) {
		t.Fatalf("pages = %v\nwant %v", headed, want)
	}
	if !strings.HasPrefix(out, "IrisBooks command help · iris "+version+" · ") {
		t.Fatalf("header: %.120s", out)
	}
	// Each page appears exactly as `iris <command> --help` prints it.
	for _, path := range []string{"", "yearend", "report tb", "api books new"} {
		if !editionHas(strings.Fields(path)...) {
			continue
		}
		page, _, _ := captureCLI(t, append(strings.Fields(path), "--help"))
		if !strings.Contains(out, strings.TrimSpace("## iris "+path)+"\n"+page) {
			t.Errorf("%q page differs from its --help", path)
		}
	}

	sub, _, code := captureCLI(t, []string{"report", "--full", "--help"})
	if code != 0 || len(header.FindAllString(sub, -1)) != 1+len(helpChildren("report")) || !strings.Contains(sub, "## iris report cf\n") || strings.Contains(sub, "## iris yearend\n") {
		t.Fatalf("report subtree: exit=%d\n%s", code, sub)
	}
	// An unknown command is still reported as one, help flags or not.
	if out, stderr, code := captureCLI(t, []string{"frobnicate", "--help", "--full"}); code != 2 || out != "" || !strings.Contains(stderr, `unknown command "frobnicate"`) {
		t.Errorf("unknown command: exit=%d stdout=%q stderr=%q", code, out, stderr)
	}
	// --full and --json mean nothing without --help: the command reads them.
	if out, stderr, code := captureCLI(t, []string{"journal", "complete", "--json"}); code != 2 || out != "" || !strings.Contains(stderr, "-json") {
		t.Errorf("journal complete --json: exit=%d stdout=%q stderr=%q", code, out, stderr)
	}
}

// Every way an agent asks for one page as data gets the same answer: --json
// before or after --help or -h, with or without arguments.
func TestHelpJSONInEveryForm(t *testing.T) {
	isolateCredentials(t)
	t.Chdir(t.TempDir())
	for want, forms := range map[string][][]string{
		"yearend": {{"yearend", "--help", "--json"}, {"yearend", "--json", "--help"}, {"yearend", "-h", "-json"}, {"yearend", "book", "--help", "--json=true"}},
		"report":  {{"report", "--help", "--json"}, {"report", "--json", "-h"}},
		"":        {{"--help", "--json"}, {"-h", "--json"}},
	} {
		var first string
		for _, args := range forms {
			out, stderr, code := captureCLI(t, args)
			if code != 0 || stderr != "" {
				t.Fatalf("%v: exit=%d stderr=%q", args, code, stderr)
			}
			var catalog helpCatalog
			if err := jsonv2.Unmarshal([]byte(out), &catalog); err != nil || len(catalog.Pages) != 1 || catalog.Pages[0].Command != want {
				t.Fatalf("%v: %v %s", args, err, out)
			}
			if first == "" {
				first = out
			} else if out != first {
				t.Errorf("%v differs from %v", args, forms[0])
			}
		}
	}
	root := helpJSON(t, false).Pages[0]
	var names []string
	for _, c := range commands {
		if c.group != groupUnlisted && c.run != nil {
			names = append(names, c.name)
		}
	}
	if !slices.Equal(root.Subcommands, names) || len(root.Flags) != 1 || root.Flags[0] != (helpFlag{Name: "version"}) {
		t.Errorf("root page: subcommands %v flags %v", root.Subcommands, root.Flags)
	}
	// --json=false is text, as for any boolean flag.
	if out, _, code := captureCLI(t, []string{"yearend", "--help", "--json=false"}); code != 0 || !strings.HasPrefix(out, "Usage: iris yearend") {
		t.Errorf("--json=false: exit=%d\n%s", code, out)
	}
}

// status, yearend and uninstall do more in the online edition; each edition's
// help describes what that edition does, and the oss one names no cloud, sign-in
// or iris view.
func TestHelpDescribesThisEdition(t *testing.T) {
	isolateCredentials(t)
	for _, command := range []string{"status", "yearend", "uninstall"} {
		out, _, code := captureCLI(t, []string{command, "--help"})
		if code != 0 || !strings.HasPrefix(out, "Usage: iris "+command) {
			t.Fatalf("%s --help: exit=%d\n%s", command, code, out)
		}
		online := strings.Contains(out, "cloud") || strings.Contains(out, "sign-in") || strings.Contains(out, "iris view")
		if online != (edition.name == "online") {
			t.Errorf("the %s edition's %s --help:\n%s", edition.name, command, out)
		}
	}
}

// The JSON flags come from each command's flag set; the text page lists the
// same flag set. Agreement means a JSON lookup never denies a flag the page
// documents, including on a future command that parses flags its own way.
func TestHelpJSONFlagsMatchPages(t *testing.T) {
	isolateCredentials(t)
	t.Chdir(t.TempDir())
	catalog := helpJSON(t, true)
	if catalog.Version != version || len(catalog.Pages) != 1+len(helpPaths()) {
		t.Fatalf("version=%q pages=%d", catalog.Version, len(catalog.Pages))
	}
	flagLine := regexp.MustCompile(`(?m)^  --([a-z][a-z0-9-]*)(?:\s|$)`)
	for _, page := range catalog.Pages {
		var documented, data []string
		for _, m := range flagLine.FindAllStringSubmatch(page.Text, -1) {
			documented = append(documented, m[1])
		}
		for _, f := range page.Flags {
			data = append(data, f.Name)
			if f.TakesValue == (f.ValueName == "") {
				t.Errorf("%s --%s: takesValue=%v valueName=%q", page.Command, f.Name, f.TakesValue, f.ValueName)
			}
		}
		slices.Sort(documented)
		slices.Sort(data)
		if !slices.Equal(slices.Compact(documented), data) {
			t.Errorf("%s: page lists flags %v, JSON has %v", page.Command, documented, data)
		}
		if !slices.Equal(page.Subcommands, helpChildren(page.Command)) {
			t.Errorf("%s: subcommands %v", page.Command, page.Subcommands)
		}
	}

	yearend := helpJSON(t, false, "yearend").Pages
	byName := map[string]helpFlag{}
	for _, f := range yearend[0].Flags {
		byName[f.Name] = f
	}
	if f := byName["book-path"]; !f.TakesValue || f.ValueName != "string" {
		t.Errorf("book-path: %+v", f)
	}
	if f := byName["dry-run"]; f.Name == "" || f.TakesValue {
		t.Errorf("dry-run: %+v", f)
	}
	if f := byName["json"]; f.Name == "" || f.TakesValue {
		t.Errorf("json: %+v", f)
	}
	if _, ok := byName["currency"]; ok {
		t.Error("yearend has no --currency flag")
	}

	// Field names follow the CLI's lowerCamelCase output convention; a
	// routing page still states an empty flag list; what a flag does is in
	// the page text, not repeated per flag.
	out, _, _ := captureCLI(t, []string{"report", "--help", "--full", "--json"})
	var raw struct {
		Pages []map[string]jsontext.Value `json:"pages"`
	}
	if err := jsonv2.Unmarshal([]byte(out), &raw); err != nil {
		t.Fatal(err)
	}
	if string(raw.Pages[0]["flags"]) != "[]" || raw.Pages[0]["subcommands"] == nil {
		t.Errorf("report page: %v", raw.Pages[0])
	}
	if !strings.Contains(out, `"takesValue"`) || !strings.Contains(out, `"valueName"`) || strings.Contains(out, `"usage"`) {
		t.Errorf("flag field names:\n%.400s", out)
	}
}

func TestVersionFlag(t *testing.T) {
	for _, args := range [][]string{{"--version", "--json"}, {"--json", "--version"}, {"-version", "--json"}} {
		out, stderr, code := captureCLI(t, args)
		var got struct {
			Version string `json:"version"`
			Edition string `json:"edition"`
		}
		if code != 0 || stderr != "" || jsonv2.Unmarshal([]byte(out), &got) != nil || got.Version != version || got.Edition != edition.name {
			t.Fatalf("%v: exit=%d out=%q stderr=%q", args, code, out, stderr)
		}
	}
	if out, stderr, code := captureCLI(t, []string{"--version"}); code != 0 || stderr != "" || out != "iris "+version+" ("+edition.name+")\n" {
		t.Fatalf("--version: exit=%d out=%q stderr=%q", code, out, stderr)
	}
	for _, args := range [][]string{{"--version", "--zz"}, {"--version", "extra"}} {
		if out, stderr, code := captureCLI(t, args); code != 2 || out != "" || stderr == "" {
			t.Errorf("%v: exit=%d out=%q stderr=%q", args, code, out, stderr)
		}
	}
}

// `iris --version --licenses` prints iris's licence first, then the
// software this edition links; only the online edition adds its own modules
// and the iris view page.
func TestVersionLicences(t *testing.T) {
	out, stderr, code := captureCLI(t, []string{"--version", "--licenses"})
	if code != 0 || stderr != "" {
		t.Fatalf("--licenses: exit=%d stderr=%q", code, stderr)
	}
	header := "iris " + version + " (" + edition.name + ") includes the software below, each under the licence shown.\n"
	for _, want := range []string{"\niris (https://github.com/irisbooks/iris)\n\n", "Apache License", "\nGo (https://go.dev)\n", "\ncel.dev/cel-go\n"} {
		if !strings.HasPrefix(out, header) || !strings.Contains(out, want) {
			t.Errorf("--licenses lacks %q:\n%.300s", want, out)
		}
	}
	for _, online := range []string{"\ngithub.com/sergi/go-diff\n", "\nThe iris view page"} {
		if strings.Contains(out, online) != (edition.name == "online") {
			t.Errorf("%s edition: %q present = %v", edition.name, online, !(edition.name == "online"))
		}
	}
	if out, stderr, code := captureCLI(t, []string{"--version", "--licenses", "--json"}); code != 2 || out != "" || !strings.Contains(stderr, "leave out --json") {
		t.Errorf("--licenses --json: exit=%d out=%q stderr=%q", code, out, stderr)
	}
}

// Every installed `iris update` checks a download by running `<new> version`
// and requiring exit 0 with exactly "iris <version>" on stdout
// (internal/update). `iris --version` is the documented form, so the old one
// only adds a hint on stderr; it must keep answering, or no installed copy
// could update.
func TestVersionWordStillAnswersUpdaters(t *testing.T) {
	out, stderr, code := captureCLI(t, []string{"version"})
	if code != 0 || out != "iris "+version+"\n" || !strings.Contains(stderr, "Did you mean `iris --version`?") {
		t.Fatalf("version: exit=%d out=%q stderr=%q", code, out, stderr)
	}
}

// Help is --help or -h, nothing else. `iris help` and a parent's `help` are
// unknown names; the usage that follows the first says where help is.
func TestHelpIsOnlyAFlag(t *testing.T) {
	isolateCredentials(t)
	t.Chdir(t.TempDir())
	for _, args := range [][]string{{"help"}, {"help", "yearend"}, {"help", "--json", "yearend"}} {
		out, stderr, code := captureCLI(t, args)
		if code != 2 || out != "" || !strings.Contains(stderr, `unknown command "help"`) || !strings.Contains(stderr, "Run 'iris <command> -h'") {
			t.Errorf("%v: exit=%d stdout=%q stderr=%q", args, code, out, stderr)
		}
	}
	for _, args := range [][]string{{"report", "help"}, {"report", "help", "--json"}, {"api", "books", "help"}} {
		if !editionHas(args...) {
			continue
		}
		out, stderr, code := captureCLI(t, args)
		if code != 2 || out != "" || !strings.Contains(stderr, `unknown subcommand "help"`) {
			t.Errorf("%v: exit=%d stdout=%q stderr=%q", args, code, out, stderr)
		}
	}
}
