package main

import (
	jsonv2 "encoding/json/v2"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/ledger"
	"github.com/irisbooks/iris/amountjson"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
)

type reportSelection struct {
	Views         []string
	ViewConflicts string
	Mode          string
	IncludeDrafts bool
}

func addReportSelectionFlags(fs *flag.FlagSet) *reportSelection {
	s := &reportSelection{}
	fs.Func("view", "Accounting view; repeat to compose explicit overrides. Omitted selects the book default.", func(value string) error {
		if value == "" {
			return fmt.Errorf("view selector must not be empty")
		}
		s.Views = append(s.Views, value)
		return nil
	})
	fs.StringVar(&s.ViewConflicts, "view-conflicts", string(book.ViewConflictsError), "error or first-wins (earlier --view overrides later views).")
	fs.StringVar(&s.Mode, "mode", "", "approved or comparison (read-only, unapproved calculations). Defaults to approved, or comparison with --include-drafts.")
	fs.BoolVar(&s.IncludeDrafts, "include-drafts", false, "Include draft source events; selects comparison mode when --mode is omitted.")
	unlistFlags(fs, "view", "view-conflicts")
	return s
}

func loadSelectedReportContext(cmd, arg string, selection reportSelection) (*reportCtx, int) {
	root, code := resolveBookPath(cmd, arg, os.Stderr)
	if code != 0 {
		return nil, code
	}
	rc, err := buildReportContext(root, selection, os.Stderr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", cmd, err)
		return nil, 1
	}
	return rc, 0
}

// buildReportContext reads root and resolves selection. The archive banner
// goes to banner; a long-running caller discards it.
func buildReportContext(root string, selection reportSelection, banner io.Writer) (*reportCtx, error) {
	if selection.Mode == "" {
		selection.Mode = string(accounting.Approved)
		if selection.IncludeDrafts {
			selection.Mode = string(accounting.Comparison)
		}
	}
	fail := func(err error) (*reportCtx, error) { return nil, err }
	if !book.IsBook(root) {
		return fail(fmt.Errorf("%s is not an IrisBooks book", root))
	}
	read := func(path string) (*book.Document, error) {
		content, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			return nil, err
		}
		return book.ParseDocument(path, content)
	}
	config, err := read(book.FileBook)
	if err != nil {
		return fail(err)
	}
	in := ledger.Inputs{Config: config}
	for _, dir := range []string{book.DirJournals, book.DirAssets} {
		err := filepathWalkMD(filepath.Join(root, dir), func(path string) error {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			doc, err := read(filepath.ToSlash(rel))
			if err != nil {
				return err
			}
			if dir == book.DirJournals {
				in.Journals = append(in.Journals, doc)
			} else {
				in.Assets = append(in.Assets, doc)
			}
			return nil
		})
		if err != nil {
			return fail(err)
		}
	}
	var chartDoc *book.Document
	var accounts []book.Account
	if data, err := os.ReadFile(filepath.Join(root, book.FileChart)); err == nil {
		chartDoc, err = book.ParseDocument(book.FileChart, data)
		if err != nil {
			return fail(err)
		}
		if chartDoc.HasViews() {
			return fail(fmt.Errorf("chart views are not implemented in this local proof"))
		}
		chart, err := book.ParseChartBytes(data)
		if err != nil {
			return fail(err)
		}
		in.Chart, err = accounting.NewChart(chart)
		if err != nil {
			return fail(err)
		}
		accounts = chart.Accounts
	} else if !os.IsNotExist(err) {
		return fail(err)
	}

	if selection.Mode != string(accounting.Comparison) {
		in.Chart = nil
	}
	result, err := ledger.Build(in, ledger.Selection{Views: selection.Views, ViewConflicts: book.ViewConflictPolicy(selection.ViewConflicts), Mode: accounting.ReportMode(selection.Mode), IncludeDrafts: selection.IncludeDrafts})
	if err != nil {
		return fail(err)
	}
	// A comparison never publishes or caches mixed inputs read during an edit.
	docs := append([]*book.Document{config}, in.Journals...)
	docs = append(docs, in.Assets...)
	if chartDoc != nil {
		docs = append(docs, chartDoc)
	}
	for _, doc := range docs {
		current, err := read(doc.Path)
		if err != nil {
			return fail(err)
		}
		if current.Hash() != doc.Hash() {
			return fail(fmt.Errorf("%s changed during report calculation; retry", doc.Path))
		}
	}
	// Re-enumerate membership as well as content: a newly added journal must
	// not be omitted from a report that claims to have read the whole book.
	expected := map[string]bool{}
	for _, d := range append(append([]*book.Document{}, in.Journals...), in.Assets...) {
		expected[d.Path] = true
	}
	for _, dir := range []string{book.DirJournals, book.DirAssets} {
		if err := filepathWalkMD(filepath.Join(root, dir), func(path string) error {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if !expected[rel] {
				return fmt.Errorf("book membership changed during report calculation; retry")
			}
			delete(expected, rel)
			return nil
		}); err != nil {
			return fail(err)
		}
	}
	if len(expected) != 0 {
		return fail(fmt.Errorf("book membership changed during report calculation; retry"))
	}
	if chartDoc == nil {
		if _, err := os.Stat(filepath.Join(root, book.FileChart)); !os.IsNotExist(err) {
			return fail(fmt.Errorf("chart changed during report calculation; retry"))
		}
	}
	cfg := result.Config
	book.PrintArchiveBanner(banner, cfg)
	methods := []reportInventoryMethod{}
	for account, units := range result.Inventory {
		for unit, calculation := range units {
			methods = append(methods, reportInventoryMethod{Account: account, Unit: unit, Method: string(calculation.Method)})
		}
	}
	sort.Slice(methods, func(i, j int) bool {
		if methods[i].Account != methods[j].Account {
			return methods[i].Account < methods[j].Account
		}
		return methods[i].Unit < methods[j].Unit
	})
	return &reportCtx{bookPath: root, currency: cfg.Currency, scale: cfg.Scale, fiscalStartMonth: cfg.FiscalStartMonth,
		chart: accounts, journals: result.Journals, window: defaultWindow(cfg.FiscalYear, cfg.FiscalStartMonth, book.Today(cfg.Region)),
		mode: result.Mode, views: result.Views, viewConflicts: result.ViewConflicts, horizon: result.Horizon, includeDrafts: selection.IncludeDrafts, inventoryMethods: methods}, nil
}

func (rc *reportCtx) emit(statement any) int {
	// Amounts are decimal strings in the book currency, as journal files
	// write them ("1234.56"); currencyScale is how many places the book uses.
	data, err := amountjson.Marshal(statement, amountjson.At(rc.scale))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	var response map[string]any
	if err := jsonv2.Unmarshal(data, &response, jsonx.ExactNumbers); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	response["currency"] = rc.currency
	response["currencyScale"] = rc.scale
	response["selection"] = map[string]any{"views": rc.views, "viewConflicts": rc.viewConflicts, "mode": rc.mode, "inputHorizon": rc.horizon.Format("2006-01-02"), "draftSourcesIncluded": rc.includeDrafts, "inventoryMethods": rc.inventoryMethods}
	return emitOutput(response, nil, rc.json, textOptions{order: statement, columns: reportColumns(statement)})
}

// reportColumns names the figures a statement spreads across a row: a
// trend's monthly values by month, a sum's keys by their --by names.
func reportColumns(statement any) map[string][]string {
	switch s := statement.(type) {
	case accounting.TrendStatement:
		return map[string][]string{"values": s.Months}
	case accounting.SumStatement:
		return map[string][]string{"keys": s.GroupBy}
	}
	return nil
}
