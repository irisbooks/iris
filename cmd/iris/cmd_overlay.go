package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booksync"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/lifecycle"
)

// cmdOverlay dispatches explicit Book-contained package selections. Omitted
// and empty selections enable no optional behavior, regardless of region.
func cmdOverlay(e *env, args []string) int {
	return dispatch(e, "iris overlay", overlaySubcommands, args, printOverlayUsage)
}

var overlaySubcommands = []cmd{
	{name: "install", run: cmdOverlayInstall},
	{name: "select", run: cmdOverlaySelect},
	{name: "guide", run: cmdOverlayGuide},
	{name: "example", run: cmdOverlayExample},
	{name: "recipe", run: cmdOverlayRecipe},
	{name: "test", run: cmdOverlayTest},
	{name: "fetch", run: cmdOverlayFetch},
	{name: "upgrade", run: cmdOverlayUpgrade},
	{name: "trust", run: cmdOverlayTrust},
}

func printOverlayUsage(w io.Writer) {
	fmt.Fprintln(w, "iris overlay — manage this book's packages")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Usage: iris overlay <subcommand> [flags] [book-path]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Subcommands:")
	fmt.Fprintln(w, "  install   Copy exact package snapshots into this book without enabling them; may download")
	fmt.Fprintln(w, "  select    Select the complete enabled set, or --off; --dry-run --json previews impact")
	fmt.Fprintln(w, "  guide     Read a pinned overlay guide: iris overlay guide <id> [book-path]")
	fmt.Fprintln(w, "  example   Read a checked task example: iris overlay example <task> <example> [book-path]")
	fmt.Fprintln(w, "  recipe    Run a recipe: iris overlay recipe <id> --set k=v ... [--out <record> --apply]")
	fmt.Fprintln(w, "  test      Run the packages' golden tests (selected packages + this book's config/overlays/,")
	fmt.Fprintln(w, "            or --dir <package-dir> for one package outside a book)")
	fmt.Fprintln(w, "  fetch     Download + verify a package version the book pins, when this iris lacks it (network)")
	fmt.Fprintln(w, "  upgrade   Check and update published pins (--to <id>@<version>, --dry-run) (network)")
	fmt.Fprintln(w, "  trust     Record this book's config/overlays/ as trusted on this machine")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Run 'iris overlay <subcommand> -h' for flags. `iris status --packages` shows the")
	fmt.Fprintln(w, "selected packages in full: fields, parameters, rules, recipes and guides.")
}

// openBookOverlay resolves the book at arg, parses its config and loads
// the overlay in effect. Warnings (a pin this iris cannot honour, an
// untrusted book layer) are printed to stderr so a script sees them.
func openBookOverlay(e *env, cmd, arg string, ask *env) (string, book.Config, *overlay.Overlay, int) {
	bookPath, code := resolveBookPath(cmd, arg, e.Err)
	if code != 0 {
		return "", book.Config{}, nil, code
	}
	if !book.IsBook(bookPath) {
		fmt.Fprintf(e.Err, "%s: %v\n", cmd, &book.NotBookError{Path: bookPath})
		return "", book.Config{}, nil, 1
	}
	cfg, err := book.ParseConfigFile(filepath.Join(bookPath, book.FileBook))
	if err != nil {
		fmt.Fprintf(e.Err, "%s: %v\n", cmd, err)
		return "", book.Config{}, nil, 1
	}
	ov, warnings := resolveBookOverlay(bookPath, cfg, ask)
	for _, w := range warnings {
		fmt.Fprintf(e.Err, "%s: %s: %s\n", w.Severity, w.FilePath, w.Localize(cfg.Language))
		if w.Severity == "error" {
			return "", book.Config{}, nil, 1
		}
	}
	return bookPath, cfg, ov, 0
}

// printPackageListing is `iris status --packages`: the selected packages in
// full — pins, fields, parameter schemas, rules, recipes, derivations,
// completions and guides — in the book's language.
func printPackageListing(e *env, cfg book.Config, ov *overlay.Overlay) {
	if ov == nil {
		fmt.Fprintf(e.Out, "No optional packages enabled for %s. Core checks remain active.\n", cfg.Region)
		printCompletions(e, ov)
		return
	}
	fmt.Fprintf(e.Out, "Package: %s (pinned: %s)\n", ov.Pin(), cfgPinOrNone(cfg))
	if ov.BookSHA != "" {
		fmt.Fprintf(e.Out, "Book layer: config/overlays/ (book:%s)\n", ov.BookSHA)
	}
	fmt.Fprintf(e.Out, "Rules: %d   Recipes: %d   Derivations: %d\n", len(ov.Rules), len(ov.Recipes), len(ov.Derivations))
	for _, r := range ov.Rules {
		fmt.Fprintf(e.Out, "  rule %s (%s%s)\n", r.ID, r.Target, ruleTags(r))
	}
	for _, r := range ov.Recipes {
		fmt.Fprintf(e.Out, "  recipe %s (%s) — %s\n", r.ID, r.Output, firstLine(inLanguage(r.Description, cfg.Language)))
		for _, p := range r.Params {
			req := "required"
			if !p.Required {
				req = fmt.Sprintf("default %v", p.Default)
			}
			fmt.Fprintf(e.Out, "    --set %s=<%s>  %s (%s)\n", p.Name, p.Type, p.Doc, req)
		}
	}
	for _, f := range ov.Fields {
		fmt.Fprintf(e.Out, "  field %s (%s) — %s\n", f.Path, f.Type, inLanguage(f.Description, cfg.Language))
		for _, choice := range f.Enum {
			fmt.Fprintf(e.Out, "    %v — %s\n", choice.Value, inLanguage(choice.Label, cfg.Language))
		}
	}
	for _, g := range ov.Guides {
		fmt.Fprintf(e.Out, "  guide %s (iris overlay guide %s)\n", g.ID, g.ID)
	}
	for _, d := range ov.Derivations {
		fmt.Fprintf(e.Out, "  derivation %s → %s.%s\n", d.ID, d.Target, d.Field)
	}
	printCompletions(e, ov)
}

func printCompletions(e *env, ov *overlay.Overlay) {
	for _, c := range ov.CompletionMetadata() {
		fmt.Fprintf(e.Out, "  completion %s → %s (%s)\n", c["id"], c["call"], c["overlay"])
	}
}

// ruleTags annotates a listed rule with what differs from the default:
// a warning severity, and the book layer as its source.
func ruleTags(r *overlay.Rule) string {
	var tags string
	if r.Severity == "warning" {
		tags += ", warning"
	}
	if r.Layer == "book" {
		tags += ", book layer"
	}
	return tags
}

// inLanguage picks the text for lang from an overlay's per-language
// map, falling back to English.
func inLanguage(texts map[string]string, lang string) string {
	if t := texts[lang]; t != "" {
		return t
	}
	return texts["en"]
}

func cfgPinOrNone(cfg book.Config) string {
	if cfg.Overlays != nil {
		if len(cfg.Overlays) == 0 {
			return "none"
		}
		return strings.Join(cfg.Overlays, ", ")
	}
	if cfg.Overlay == "" {
		return "none"
	}
	return cfg.Overlay
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

func overlayListing(ov *overlay.Overlay) map[string]any {
	if ov == nil {
		return map[string]any{"overlay": nil, "completions": ov.CompletionMetadata()}
	}
	rules := make([]map[string]any, 0, len(ov.Rules))
	for _, r := range ov.Rules {
		rules = append(rules, map[string]any{"id": r.ID, "target": r.Target, "severity": r.Severity, "layer": r.Layer, "owner": r.Owner, "when": r.When, "assert": r.Assertion, "params": paramsListing(r.Params)})
	}
	recipes := make([]map[string]any, 0, len(ov.Recipes))
	for _, r := range ov.Recipes {
		params := make([]map[string]any, 0, len(r.Params))
		for _, p := range r.Params {
			params = append(params, map[string]any{"name": p.Name, "type": p.Type, "doc": p.Doc, "required": p.Required, "default": p.Default, "enum": p.Enum, "schema": overlay.ParamSchema(p)})
		}
		recipes = append(recipes, map[string]any{"id": r.ID, "output": r.Output, "layer": r.Layer, "description": r.Description["en"], "params": params, "owner": r.Owner})
	}
	derivs := make([]map[string]any, 0, len(ov.Derivations))
	for _, d := range ov.Derivations {
		derivs = append(derivs, map[string]any{"id": d.ID, "target": d.Target, "field": d.Field, "layer": d.Layer, "owner": d.Owner, "params": paramsListing(d.Params)})
	}
	out := map[string]any{"overlay": ov.Pin(), "rules": rules, "recipes": recipes, "derivations": derivs, "completions": ov.CompletionMetadata(), "pins": ov.Pins(), "fields": ov.Fields, "guides": guideListing(ov), "tasks": ov.Tasks}
	plan, err := ov.PreparationPlan()
	out["preparationPlan"] = plan
	if err != nil {
		out["preparationError"] = err.Error()
	}
	if ov.BookSHA != "" {
		out["bookLayer"] = "book:" + ov.BookSHA
	}
	return out
}

// setFlags collects repeated --set k=v pairs. A value that looks like
// JSON/YAML structure ({…} or […]) is decoded so map/list params can be
// passed from the shell.
type setFlags map[string]any

func (s setFlags) String() string { return fmt.Sprint(map[string]any(s)) }
func (s setFlags) Set(v string) error {
	k, val, ok := strings.Cut(v, "=")
	if !ok || strings.TrimSpace(k) == "" {
		return fmt.Errorf("--set expects name=value, got %q", v)
	}
	val = strings.TrimSpace(val)
	if strings.HasPrefix(val, "{") || strings.HasPrefix(val, "[") {
		var decoded any
		if err := yaml.Unmarshal([]byte(val), &decoded); err != nil {
			return fmt.Errorf("--set %s: %w", k, err)
		}
		s[strings.TrimSpace(k)] = decoded
		return nil
	}
	s[strings.TrimSpace(k)] = val
	return nil
}

// cmdOverlayRecipe runs a recipe and prints its proposal; --apply records
// it (rows + provenance under schedule: / schedule_source: of an asset
// file, or a filing under filings/) for the person to review.
func cmdOverlayRecipe(e *env, args []string) int {
	const cmd = "iris overlay recipe"
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	sets := setFlags{}
	fs.Var(sets, "set", "Recipe param, name=value (repeatable; maps/lists as {…}/[…])")
	write := fs.String("out", "", "Book-relative asset or filing path for the result; written only with --apply")
	apply := fs.Bool("apply", false, "Write the calculated result at --out with its provenance")
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s <recipe-id> --set name=value ... [--out <path> --apply] [--json] [book-path]\n", cmd)
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "`iris status --packages` shows the recipes and their params. The result is a proposal:")
		fmt.Fprintln(fs.Output(), "--apply --out PATH records it with provenance (package@version, recipe, params),")
		fmt.Fprintln(fs.Output(), "which `iris validate` replays; without --apply it is only printed.")
		fmt.Fprintln(fs.Output(), "A param that accepts only one value may be left out; it is filled with that value.")
	}
	if err := parseBookFlags(e, fs, args, 1); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() < 1 {
		fs.Usage()
		return 2
	}
	if *apply && *write == "" {
		fmt.Fprintln(e.Err, cmd+": --apply requires --out PATH")
		return 2
	}
	id := fs.Arg(0)
	bookArg := ""
	if fs.NArg() == 2 {
		bookArg = fs.Arg(1)
	}
	bookPath, cfg, ov, code := openBookOverlay(e, cmd, bookArg, e.asking(!*asJSON))
	if code != 0 {
		return code
	}
	if ov == nil || ov.Recipe(id) == nil {
		fmt.Fprintf(e.Err, "%s: no recipe %q for this book (see `iris status --packages`)\n", cmd, id)
		return 1
	}
	res, err := runBookRecipe(bookPath, cfg, ov, id, sets)
	if err != nil {
		fmt.Fprintf(e.Err, "%s: %v\n", cmd, err)
		return 1
	}
	written := ""
	if *apply {
		target, err := recordRecipeResult(bookPath, cfg, *write, res)
		if err != nil {
			fmt.Fprintf(e.Err, "%s: %v\n", cmd, err)
			return 1
		}
		written = target
	}
	if *asJSON {
		return emitJSON(e, recipeResultJSON(res, written, cfg.Scale))
	}
	printRecipeResult(e.Out, res, cfg.Scale)
	if written != "" {
		fmt.Fprintf(e.Out, "\nRecorded in %s with provenance %s / %s. Review it, then `iris validate`.\n", written, res.Source.Overlay, res.Source.Recipe)
	}
	return 0
}

// Local facts use portable Book-relative paths. Record that host convention so
// existing filings made with absolute paths still replay without being rewritten.
func runBookRecipe(root string, cfg book.Config, ov *overlay.Overlay, id string, params map[string]any) (*overlay.RecipeResult, error) {
	rc := overlay.RunContext{Book: cfg}
	if r := ov.Recipe(id); r != nil {
		params = r.FillOnlyValues(params)
	}
	figures := ov.Recipe(id).Output == overlay.OutputFigures
	if figures {
		journals, err := loadAllJournals(root)
		if err != nil {
			return nil, err
		}
		relativizeJournalPaths(journals, root)
		rc.Journals = journals
	}
	res, err := ov.RunRecipe(id, params, rc)
	if err == nil && figures {
		res.Source.JournalPaths = book.JournalPathsBookRelativeV1
	}
	return res, err
}

func printRecipeResult(w io.Writer, res *overlay.RecipeResult, scale int) {
	fmt.Fprintf(w, "%s (%s)\n", res.Recipe.ID, res.Source.Overlay)
	if res.Recipe.Output == overlay.OutputSchedule {
		var total int64
		for _, r := range res.Rows {
			fmt.Fprintf(w, "  %s  %s\n", r.Period.Format("2006-01"), book.FormatDecimalAmount(r.Amount, scale))
			total += r.Amount
		}
		fmt.Fprintf(w, "  total     %s  (%d rows)\n", book.FormatDecimalAmount(total, scale), len(res.Rows))
		return
	}
	keys := make([]string, 0, len(res.Figures))
	for k := range res.Figures {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(w, "  %-32s %v\n", k, res.Figures[k])
	}
}

// recipeResultJSON writes schedule amounts as decimal strings at the book
// currency's scale, as the asset file records them; figures are the
// recipe's own values and pass through as the filing records them.
func recipeResultJSON(res *overlay.RecipeResult, written string, scale int) map[string]any {
	out := map[string]any{"recipe": res.Recipe.ID, "output": res.Recipe.Output, "source": res.Source}
	if res.Recipe.Output == overlay.OutputSchedule {
		rows := make([]map[string]any, 0, len(res.Rows))
		var total int64
		for _, r := range res.Rows {
			rows = append(rows, map[string]any{"period": r.Period.Format("2006-01"), "amount": book.FormatDecimalAmount(r.Amount, scale)})
			total += r.Amount
		}
		out["rows"], out["total"] = rows, book.FormatDecimalAmount(total, scale)
	} else {
		out["figures"] = res.Figures
	}
	if written != "" {
		out["written"] = written
	}
	return out
}

// recordRecipeResult writes a recipe's proposal onto the record at rel
// (book-relative). Schedule recipes need an asset file, which is
// rewritten with the rows under schedule: and the provenance under
// schedule_source:; figures recipes write a filing under filings/.
// Returns the book-relative path written. It holds the book's sync lock,
// as installing and selecting packages do, so the copy of the book's own
// layer it keeps and the record that names it land together.
func recordRecipeResult(bookPath string, cfg book.Config, rel string, res *overlay.RecipeResult) (string, error) {
	if err := book.EnsureWritable(bookPath); err != nil {
		return "", err
	}
	unlock, err := booksync.Lock(bookPath)
	if err != nil {
		return "", err
	}
	defer unlock()
	if strings.HasPrefix(res.Source.Overlay, "book:") {
		if err := lifecycle.RetainLocal(lifecycleBook(bookPath), res.Source.Overlay); err != nil {
			return "", err
		}
	}
	rel = filepath.ToSlash(filepath.Clean(rel))
	if filepath.IsAbs(rel) {
		if r, err := filepath.Rel(bookPath, rel); err == nil {
			rel = filepath.ToSlash(r)
		}
	}
	abs := filepath.Join(bookPath, filepath.FromSlash(rel))
	switch res.Recipe.Output {
	case overlay.OutputSchedule:
		if !strings.HasPrefix(rel, book.DirAssets+"/") {
			return "", fmt.Errorf("a schedule recipe is recorded on an asset file under %s/, not %s", book.DirAssets, rel)
		}
		a, err := book.ParseAssetFile(abs, cfg.Scale)
		if err != nil {
			return "", err
		}
		a.Schedule = res.Rows
		src := res.Source
		a.ScheduleSource = &src
		if err := book.WriteAsset(abs, a, cfg.Scale); err != nil {
			return "", err
		}
		return rel, nil
	case overlay.OutputFigures:
		return writeFilingResult(bookPath, cfg, rel, res)
	}
	return "", fmt.Errorf("unknown recipe output %q", res.Recipe.Output)
}

// cmdOverlayTest runs the golden suites of every layer in effect, or —
// with --dir — of one published-overlay directory outside any book (the
// public overlays repo's CI runs it on each overlay a PR touches).
func cmdOverlayTest(e *env, args []string) int {
	const cmd = "iris overlay test"
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	asJSON := addJSONFlag(fs)
	dir := fs.String("dir", "", "Test the package in this directory instead of a book's layers")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s [--json] [book-path | --dir <package-dir>]\n\n", cmd)
		fmt.Fprintln(fs.Output(), "Runs the golden tests of the book's selected packages and of its own")
		fmt.Fprintln(fs.Output(), "config/overlays/, or with --dir of one package directory outside a book.")
		fmt.Fprintln(fs.Output(), "Changes nothing. Offline.")
	}
	if err := parseBookFlags(e, fs, args, 0); err != nil {
		return flagExitCode(err)
	}
	var results []layerResult
	var err error
	if *dir != "" {
		if fs.NArg() > 0 {
			fmt.Fprintf(e.Err, "%s: --dir takes no book-path\n", cmd)
			return 2
		}
		results, err = overlayDirTestResults(*dir)
	} else {
		bookPath, cfg, ov, code := openBookOverlay(e, cmd, firstArg(fs), e.asking(!*asJSON))
		if code != 0 {
			return code
		}
		if ov == nil {
			fmt.Fprintf(e.Err, "%s: no package for region %s\n", cmd, cfg.Region)
			return 1
		}
		results, err = overlayTestResults(bookPath, cfg, ov)
	}
	if err != nil {
		fmt.Fprintf(e.Err, "%s: %v\n", cmd, err)
		return 1
	}
	failed := 0
	for _, r := range results {
		if !r.Passed() {
			failed++
		}
	}
	if *asJSON {
		type caseJSON struct {
			Layer    string   `json:"layer"`
			Suite    string   `json:"suite"`
			Name     string   `json:"name"`
			Passed   bool     `json:"passed"`
			Failures []string `json:"failures,omitempty"`
		}
		out := make([]caseJSON, 0, len(results))
		for _, r := range results {
			out = append(out, caseJSON{Layer: r.Layer, Suite: r.Suite, Name: r.Name, Passed: r.Passed(), Failures: r.Failures})
		}
		if code := emitJSON(e, map[string]any{"ok": failed == 0, "cases": len(results), "failed": failed, "results": out}); code != 0 {
			return code
		}
	} else {
		for _, r := range results {
			mark := "ok  "
			if !r.Passed() {
				mark = "FAIL"
			}
			fmt.Fprintf(e.Out, "%s  %s/%s: %s\n", mark, r.Layer, r.Suite, r.Name)
			for _, f := range r.Failures {
				fmt.Fprintf(e.Out, "      %s\n", strings.ReplaceAll(f, "\n", "\n      "))
			}
		}
		fmt.Fprintf(e.Out, "\n%d case(s), %d failed\n", len(results), failed)
	}
	if failed > 0 {
		return 1
	}
	return 0
}

// layerResult tags a golden case result with the layer it came from.
type layerResult struct {
	overlay.CaseResult
	Layer string
}

// overlayTestResults runs the published overlay's embedded suites and,
// when the book has a trusted layer, config/overlays/tests/*.yaml
// against the merged overlay (so a book rule can be tested alongside
// the published functions it calls).
func overlayTestResults(bookPath string, cfg book.Config, ov *overlay.Overlay) ([]layerResult, error) {
	var out []layerResult
	published, _ := publishedOverlay(bookPath, cfg)
	if published != nil {
		for _, part := range published.Members() {
			res, err := part.Tests(overlay.RunContext{Book: cfg, Packages: overlay.FirstSource{bookOverlaySource(bookPath), overlaySource()}})
			if err != nil {
				return nil, err
			}
			for _, r := range res {
				out = append(out, layerResult{r, part.Pin()})
			}
		}
	}
	if ov != nil && ov.BookSHA != "" {
		res, err := overlay.RunSuites(os.DirFS(bookPath), book.DirOverlays, ov, overlay.RunContext{Book: cfg})
		if err != nil {
			return nil, err
		}
		for _, r := range res {
			out = append(out, layerResult{r, "book:" + ov.BookSHA})
		}
	}
	return out, nil
}

// overlayDirTestResults loads the published overlay at dir and runs its
// suites the way the embedded ones are gated (TestGolden): no book, and
// an overlay without golden cases is an error, not a pass.
func overlayDirTestResults(dir string) ([]layerResult, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	fsys, name := os.DirFS(filepath.Dir(abs)), filepath.Base(abs)
	ov, err := overlay.Load(fsys, name)
	if err != nil {
		return nil, err
	}
	res, err := overlay.RunSuites(fsys, name, ov, overlay.RunContext{Packages: overlaySource()})
	if err != nil {
		return nil, err
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("package %s has no golden cases under tests/", ov.Pin())
	}
	out := make([]layerResult, 0, len(res))
	for _, r := range res {
		out = append(out, layerResult{r, ov.Pin()})
	}
	return out, nil
}

func paramsListing(params []overlay.RecipeParam) []map[string]any {
	out := make([]map[string]any, 0, len(params))
	for _, p := range params {
		out = append(out, map[string]any{"name": p.Name, "required": p.Required, "schema": overlay.ParamSchema(p)})
	}
	return out
}
func guideListing(ov *overlay.Overlay) []map[string]any {
	out := make([]map[string]any, 0, len(ov.Guides))
	for _, g := range ov.Guides {
		out = append(out, map[string]any{"id": g.ID, "owner": g.Owner})
	}
	return out
}
func cmdOverlayGuide(e *env, args []string) int {
	const cmd = "iris overlay guide"
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: iris overlay guide <id> [book-path]")
		fmt.Fprintln(flags.Output(), "")
		fmt.Fprintln(flags.Output(), "Prints one guide from the package versions this book pins; `iris status`")
		fmt.Fprintln(flags.Output(), "names them. Offline.")
	}
	if err := parseBookFlags(e, flags, args, 1); err != nil {
		return flagExitCode(err)
	}
	if flags.NArg() < 1 || flags.NArg() > 2 {
		flags.Usage()
		return 2
	}
	bookArg := ""
	if flags.NArg() > 1 {
		bookArg = flags.Arg(1)
	}
	_, _, ov, code := openBookOverlay(e, cmd, bookArg, nil)
	if code != 0 {
		return code
	}
	g, err := ov.GuideText(flags.Arg(0))
	if err != nil {
		fmt.Fprintln(e.Err, err)
		return 1
	}
	fmt.Fprint(e.Out, g.Content)
	return 0
}

func cmdOverlayExample(e *env, args []string) int {
	fs := flag.NewFlagSet("iris overlay example", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: iris overlay example <task-id> <example-file#case> [book-path]")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Prints one checked example of a package task; `iris status` lists the tasks")
		fmt.Fprintln(fs.Output(), "and `iris status --task <id>` its examples. Offline.")
	}
	if err := parseBookFlags(e, fs, args, 2); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() < 2 {
		fs.Usage()
		return 2
	}
	root := ""
	if fs.NArg() == 3 {
		root = fs.Arg(2)
	}
	_, _, o, code := openBookOverlay(e, "iris overlay example", root, nil)
	if code != 0 {
		return code
	}
	raw, err := o.ReadTaskExample(fs.Arg(0), fs.Arg(1))
	if err != nil {
		fmt.Fprintln(e.Err, err)
		return 1
	}
	fmt.Fprint(e.Out, string(raw))
	return 0
}
