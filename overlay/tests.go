package overlay

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"reflect"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/accounting/asset"
	"github.com/irisbooks/iris/accounting/autocomplete"
	"github.com/irisbooks/iris/book"
)

// Golden suites (tests/*.yaml) are the enforcement for an overlay: every
// published overlay ships with them and this package's tests run them;
// `iris overlay test` runs them for a book's layers, including a
// book-layer overlay the user's LLM authored. A change to a rule or
// recipe that alters any pinned issue, row or figure fails here.
//
// Suite shape:
//
//	book: {region: JP, fiscal_start_month: 1, …}   # default book (Config, Extra inline)
//	cases:
//	  - name: …
//	    book: {…}            # optional per-case override (replaces the default)
//	    asset: {…}           # exactly one of asset | assets | journal | recipe
//	    expect:              # rule issues in order; en/ja/file/args exact when given
//	      - {rule: asset.regime-method, en: "…", ja: "…", file: assets/x.md, args: {got: "…"}}
//	  - name: …
//	    recipe: {id: jp-declining-balance.teiritsu, params: {…}}
//	    rows: [{period: 2027-03, amount: 250000}, …]   # schedule recipes
//	    figures: {…}                                    # figures recipes
//	    error: "substring"                              # or: the run must fail so

type suite struct {
	// Packages are exact pins of other packages embedded in this iris that
	// every case runs alongside, so one suite can record with one package and
	// calculate with another. They are released packages, never candidates.
	Packages []string  `yaml:"packages"`
	Book     yaml.Node `yaml:"book"`
	Cases    []gcase   `yaml:"cases"`
}

type gcase struct {
	Name         string            `yaml:"name"`
	Book         yaml.Node         `yaml:"book"`
	Asset        yaml.Node         `yaml:"asset"`
	Assets       yaml.Node         `yaml:"assets"`
	Journal      yaml.Node         `yaml:"journal"`
	Expect       []expect          `yaml:"expect"`
	Propose      []expectPropose   `yaml:"propose"`
	Recipe       *recipeCase       `yaml:"recipe"`
	Journals     yaml.Node         `yaml:"journals"` // ledger a figures recipe sums
	Rows         []expectRow       `yaml:"rows"`
	Figures      map[string]any    `yaml:"figures"`
	Error        string            `yaml:"error"`
	Autocomplete *autocompleteCase `yaml:"autocomplete"`
	Lines        yaml.Node         `yaml:"lines"` // complete expected lines in journal syntax
}

type autocompleteCase struct {
	Chart   book.ChartOfAccounts `yaml:"chart"`
	Journal yaml.Node            `yaml:"journal"`
	History []yaml.Node          `yaml:"history"`
}

// expectPropose pins one derivation proposal on a journal case.
type expectPropose struct {
	ID    string `yaml:"id"`
	Line  int    `yaml:"line"`
	Field string `yaml:"field"`
	Value string `yaml:"value"`
}

type recipeCase struct {
	ID     string         `yaml:"id"`
	Params map[string]any `yaml:"params"`
}

type expectRow struct {
	Period string `yaml:"period"`
	Amount int64  `yaml:"amount"`
}

type expect struct {
	Rule string            `yaml:"rule"`
	File string            `yaml:"file"`
	EN   string            `yaml:"en"`
	JA   string            `yaml:"ja"`
	Args map[string]string `yaml:"args"`
}

// CaseResult is one golden case's outcome; Failures is empty on pass.
type CaseResult struct {
	Suite    string
	Name     string
	Failures []string
}

// Passed reports whether the case passed.
func (r CaseResult) Passed() bool { return len(r.Failures) == 0 }

// RunSuites runs every tests/*.yaml under dir in fsys against ov. rc
// supplies what recipes may read (journals for sums()). The error is
// for a suite that cannot be read or parsed; case failures are results.
func RunSuites(fsys fs.FS, dir string, ov *Overlay, rc RunContext) ([]CaseResult, error) {
	files, err := fs.Glob(fsys, path.Join(dir, "tests", "*.yaml"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []CaseResult
	for _, file := range files {
		raw, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, err
		}
		var s suite
		if err := yaml.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		run, err := withSuitePackages(ov, s.Packages, rc.Packages)
		for _, c := range s.Cases {
			failures := []string{fmt.Sprintf("packages: %v", err)}
			if err == nil {
				failures = runCase(run, s, c, rc)
			}
			out = append(out, CaseResult{Suite: path.Base(file), Name: c.Name, Failures: failures})
		}
	}
	return out, nil
}

// withoutAliases copies n with every alias replaced by its anchored node, so
// any part of it can be marshalled on its own.
func withoutAliases(n *yaml.Node) *yaml.Node {
	for n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	out := *n
	out.Anchor = ""
	out.Content = make([]*yaml.Node, len(n.Content))
	for i, child := range n.Content {
		out.Content[i] = withoutAliases(child)
	}
	return &out
}

// withSuitePackages composes ov with a suite's extra package pins, found in
// from first, then in this iris. A suite that cannot get its packages fails
// its cases instead of aborting the run.
func withSuitePackages(ov *Overlay, pins []string, from Source) (*Overlay, error) {
	if len(pins) == 0 {
		return ov, nil
	}
	if ov.BookSHA != "" {
		return nil, fmt.Errorf("only a published package's suites may add packages")
	}
	parts := append([]*Overlay(nil), ov.Members()...)
	for _, pin := range pins {
		dep, err := suitePackage(pin, from)
		if err != nil {
			return nil, err
		}
		for _, p := range parts {
			if p.ID == dep.ID {
				return nil, fmt.Errorf("%s is listed with %s", pin, p.Pin())
			}
		}
		parts = append(parts, dep)
	}
	return Compose(ov.Region, parts, nil)
}

// suitePackage is pin from from, else from this iris. A source answering with
// another version is an error, never a substitute.
func suitePackage(pin string, from Source) (*Overlay, error) {
	if from != nil {
		dep, err := from.Lookup(pin)
		switch {
		case err == nil && dep != nil && dep.Pin() != pin:
			return nil, fmt.Errorf("a package source answered %s for %s", dep.Pin(), pin)
		case err == nil && dep != nil:
			return dep, nil
		case err != nil && !errors.Is(err, ErrPinUnavailable):
			return nil, err
		}
	}
	dep, err := EmbeddedVersion(pin)
	if err != nil {
		return nil, err
	}
	if dep == nil {
		return nil, fmt.Errorf("%s is not in this Book, built into this iris, or downloaded on this computer", pin)
	}
	return dep, nil
}

func runCase(ov *Overlay, s suite, c gcase, rc RunContext) (failures []string) {
	fail := func(format string, a ...any) { failures = append(failures, fmt.Sprintf(format, a...)) }
	cfg := rc.Book
	bookNode := s.Book
	if c.Book.Kind != 0 {
		bookNode = c.Book
	}
	if bookNode.Kind != 0 {
		if err := bookNode.Decode(&cfg); err != nil {
			return []string{"book: " + err.Error()}
		}
	}
	if c.Autocomplete != nil {
		return runAutocompleteCase(ov, c, cfg)
	}
	if c.Recipe != nil {
		journals := rc.Journals
		if c.Journals.Kind != 0 {
			if ov.RequiresBindings >= 6 {
				journals = nil
				// Each journal is re-read on its own, so aliases are resolved first:
				// an aliased list has no Content, and an anchor elsewhere is unknown.
				for i, node := range withoutAliases(&c.Journals).Content {
					raw, err := yaml.Marshal(node)
					if err != nil {
						return []string{err.Error()}
					}
					j, err := book.ParseJournalTemplateBytes(fmt.Sprintf("journals/source-%04d.md", i), []byte("---\n"+string(raw)+"---\n"), cfg.Scale, cfg.UnitTable())
					if err != nil {
						return []string{"journals: " + err.Error()}
					}
					journals = append(journals, j)
				}
			} else if err := c.Journals.Decode(&journals); err != nil {
				return []string{"journals: " + err.Error()}
			}
		}
		return runRecipeCase(ov, c, RunContext{Book: cfg, Journals: journals})
	}
	var got []book.Issue
	switch {
	case c.Asset.Kind != 0:
		var a book.Asset
		if err := c.Asset.Decode(&a); err != nil {
			return []string{"asset: " + err.Error()}
		}
		a.FilePath = "assets/x.md"
		got = ov.ValidateAsset(cfg, a)
	case c.Assets.Kind != 0:
		var as []book.Asset
		if err := c.Assets.Decode(&as); err != nil {
			return []string{"assets: " + err.Error()}
		}
		for i := range as {
			as[i].FilePath = fmt.Sprintf("assets/%d.md", i)
		}
		got = ov.ValidateAssets(cfg, as)
	case c.Journal.Kind != 0:
		var j book.Journal
		if err := c.Journal.Decode(&j); err != nil {
			return []string{"journal: " + err.Error()}
		}
		got = ov.ValidateJournal(cfg, j, "journals/x.md")
		if c.Propose != nil {
			props, warns := ov.DeriveJournal(cfg, j, "journals/x.md")
			for _, w := range warns {
				fail("derivation warning: %s", w.Message)
			}
			if len(props) != len(c.Propose) {
				fail("got %d proposal(s), want %d: %+v", len(props), len(c.Propose), props)
			} else {
				for i, e := range c.Propose {
					g := props[i]
					if string(g.Issue.MsgCode) != e.ID || g.Line != e.Line || g.Field != e.Field || fmt.Sprint(g.Value) != e.Value {
						fail("proposal %d: got %s line %d %s=%v, want %s line %d %s=%s", i, g.Issue.MsgCode, g.Line, g.Field, g.Value, e.ID, e.Line, e.Field, e.Value)
					}
					if g.Issue.Severity != "hint" || g.Issue.Texts["en"] == "" || g.Issue.Localize("ja") == g.Issue.Localize("en") {
						fail("proposal %d: hint incomplete or not localized: %+v", i, g.Issue)
					}
				}
			}
		}
	default:
		return []string{"case has no asset / assets / journal / recipe"}
	}
	if len(got) != len(c.Expect) {
		return []string{fmt.Sprintf("got %d issue(s), want %d:\n%s", len(got), len(c.Expect), dumpIssues(got))}
	}
	for i, e := range c.Expect {
		g := got[i]
		if string(g.MsgCode) != e.Rule {
			fail("issue %d: rule %s, want %s", i, g.MsgCode, e.Rule)
		}
		if g.Severity == "" || g.Message == "" || g.Texts["en"] == "" {
			fail("issue %d: incomplete: %+v", i, g)
		}
		if e.File != "" && g.FilePath != e.File {
			fail("issue %d: file %s, want %s", i, g.FilePath, e.File)
		}
		if e.EN != "" && g.Localize("en") != e.EN {
			fail("issue %d: en\n got %s\nwant %s", i, g.Localize("en"), e.EN)
		}
		if e.JA != "" && g.Localize("ja") != e.JA {
			fail("issue %d: ja\n got %s\nwant %s", i, g.Localize("ja"), e.JA)
		}
		if g.Localize("ja") == g.Localize("en") {
			fail("issue %d: JA rendering identical to EN (not localized): %s", i, g.Localize("ja"))
		}
		for k, want := range e.Args {
			if v, ok := g.Args[k]; !ok || fmt.Sprint(v) != want {
				fail("issue %d: args[%s] = %v, want %s", i, k, v, want)
			}
		}
	}
	return failures
}

func runAutocompleteCase(ov *Overlay, c gcase, cfg book.Config) []string {
	parse := func(node yaml.Node, path string) (book.Journal, error) {
		raw, err := yaml.Marshal(node)
		if err != nil {
			return book.Journal{}, err
		}
		return book.ParseJournalTemplateBytes(path, []byte("---\n"+string(raw)+"---\n"), cfg.Scale, cfg.UnitTable())
	}
	j, err := parse(c.Autocomplete.Journal, "journals/target.md")
	if err != nil {
		return []string{"journal: " + err.Error()}
	}
	in := autocomplete.Input{Config: cfg, Chart: c.Autocomplete.Chart, Journal: j}
	for i, node := range c.Autocomplete.History {
		j, err := parse(node, fmt.Sprintf("journals/history-%04d.md", i))
		if err != nil {
			return []string{"history: " + err.Error()}
		}
		in.Journals = append(in.Journals, j)
	}
	got, err := ov.AutocompleteJournal(in)
	if c.Error != "" {
		if err == nil {
			return []string{fmt.Sprintf("expected an error containing %q, completion succeeded", c.Error)}
		}
		if !strings.Contains(err.Error(), c.Error) {
			return []string{fmt.Sprintf("error %q does not contain %q", err.Error(), c.Error)}
		}
		return nil
	}
	if err != nil {
		return []string{"autocomplete: " + err.Error()}
	}
	if c.Lines.Kind == 0 {
		return []string{"autocomplete case requires expected lines or error"}
	}
	raw, err := yaml.Marshal(map[string]any{"schema_version": 1, "date": j.Date, "status": string(book.StatusDraft), "lines": &c.Lines})
	if err != nil {
		return []string{err.Error()}
	}
	want, err := book.ParseJournalTemplateBytes("journals/target.md", []byte("---\n"+string(raw)+"---\n"), cfg.Scale, cfg.UnitTable())
	if err != nil {
		return []string{"expected lines: " + err.Error()}
	}
	if !reflect.DeepEqual(got.Result.Journal.Lines, want.Lines) {
		return []string{fmt.Sprintf("completed lines: got %+v, want %+v", got.Result.Journal.Lines, want.Lines)}
	}
	if got.Source == "" || got.ID == "" || got.Result.Journal.Status != book.StatusDraft {
		return []string{"completion provenance or draft status missing"}
	}
	return nil
}

func runRecipeCase(ov *Overlay, c gcase, rc RunContext) (failures []string) {
	fail := func(format string, a ...any) { failures = append(failures, fmt.Sprintf(format, a...)) }
	res, err := ov.RunRecipe(c.Recipe.ID, c.Recipe.Params, rc)
	if c.Error != "" {
		if err == nil {
			fail("expected an error containing %q, recipe ran", c.Error)
		} else if !strings.Contains(err.Error(), c.Error) {
			fail("error %q does not contain %q", err.Error(), c.Error)
		}
		return failures
	}
	if err != nil {
		return []string{"recipe: " + err.Error()}
	}
	if res.Source.Recipe != c.Recipe.ID || res.Source.Overlay == "" || res.Source.Bindings != BindingsVersion {
		fail("provenance incomplete: %+v", res.Source)
	}
	if c.Rows != nil {
		want := make([]book.ScheduleRow, len(c.Rows))
		for i, r := range c.Rows {
			m, err := asset.ArgMonth(r.Period)
			if err != nil {
				return []string{fmt.Sprintf("rows[%d].period: %v", i, err)}
			}
			want[i] = book.ScheduleRow{Period: m, Amount: r.Amount}
		}
		if d := diffRows(want, res.Rows); d != "" {
			fail("rows: %s\n%s", d, dumpRows(res.Rows))
		}
	}
	// A report's layout must name only what the recipe returns.
	failures = append(failures, res.Recipe.Report.CheckFigures(res.Figures)...)
	if c.Figures != nil {
		// A golden pins the figures it names; the recipe may produce more.
		for k, want := range c.Figures {
			got, ok := res.Figures[k]
			if !ok {
				fail("figures: %s: not produced (have %v)", k, figureKeys(res.Figures))
			} else if fmt.Sprint(got) != fmt.Sprint(want) {
				fail("figures: %s: got %v, want %v", k, got, want)
			}
		}
	}
	return failures
}

func dumpIssues(issues []book.Issue) string {
	var b strings.Builder
	for _, i := range issues {
		fmt.Fprintf(&b, "  %s %s %s\n", i.Severity, i.MsgCode, i.Message)
	}
	return b.String()
}

func dumpRows(rows []book.ScheduleRow) string {
	var b strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&b, "  %s %d\n", r.Period.Format("2006-01"), r.Amount)
	}
	return b.String()
}

func figureKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
