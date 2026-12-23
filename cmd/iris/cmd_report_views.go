package main

import (
	jsonv2 "encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"sort"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/ledger"
	"github.com/irisbooks/iris/amountjson"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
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
	fs.StringVar(&s.ViewConflicts, "view-conflicts", string(booktext.ViewConflictsError), "error or first-wins (earlier --view overrides later views).")
	fs.StringVar(&s.Mode, "mode", "", "approved or comparison (read-only, unapproved calculations). Defaults to approved, or comparison with --include-drafts.")
	fs.BoolVar(&s.IncludeDrafts, "include-drafts", false, "Include draft source events; selects comparison mode when --mode is omitted.")
	unlistFlags(fs, "view", "view-conflicts")
	return s
}

func loadSelectedReportContext(e *env, cmd, arg string, selection reportSelection) (*reportCtx, int) {
	root, code := resolveBookPath(cmd, arg, e.Err)
	if code != 0 {
		return nil, code
	}
	rc, err := buildReportContext(root, selection, e.Err)
	if err != nil {
		return nil, failed(e, cmd, err)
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
	snapshot, err := book.ReadSnapshot(root, book.DirJournals, book.DirAssets)
	if err != nil {
		return fail(err)
	}
	if err := snapshot.Err(); err != nil {
		return fail(err)
	}
	read := func(path string) (*booktext.Document, error) {
		content, err := snapshot.Read(path)
		if err != nil {
			return nil, err
		}
		return booktext.ParseDocument(path, content)
	}
	config, err := read(book.FileBook)
	if err != nil {
		return fail(err)
	}
	in := ledger.Inputs{Config: config}
	for _, input := range []struct {
		dir  string
		docs *[]*booktext.Document
	}{{book.DirJournals, &in.Journals}, {book.DirAssets, &in.Assets}} {
		for _, record := range snapshot.Records(input.dir) {
			doc, err := booktext.ParseDocument(record.Path, record.Raw)
			if err != nil {
				return fail(err)
			}
			*input.docs = append(*input.docs, doc)
		}
	}
	var accounts []book.Account
	if data, err := snapshot.Read(book.FileChart); err == nil {
		chartDoc, err := booktext.ParseDocument(book.FileChart, data)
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
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fail(err)
	}

	if selection.Mode != string(accounting.Comparison) {
		in.Chart = nil
	}
	result, err := ledger.Build(in, ledger.Selection{Views: selection.Views, ViewConflicts: booktext.ViewConflictPolicy(selection.ViewConflicts), Mode: accounting.ReportMode(selection.Mode), IncludeDrafts: selection.IncludeDrafts})
	if err != nil {
		return fail(err)
	}
	// A comparison never publishes or caches mixed inputs read during an edit.
	if err := snapshot.Verify(); err != nil {
		return fail(err)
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
		mode: result.Mode, views: result.Views, viewConflicts: result.ViewConflicts, horizon: result.Horizon, includeDrafts: selection.IncludeDrafts, inventoryMethods: methods,
		fiscalYear: cfg.FiscalYear, afterYear: result.AfterYear}, nil
}

func (rc *reportCtx) emit(e *env, statement any) int {
	// Amounts are decimal strings in the book currency, as journal files
	// write them ("1234.56"); currencyScale is how many places the book uses.
	data, err := amountjson.Marshal(statement, amountjson.At(rc.scale))
	if err != nil {
		return failed(e, "iris report", err)
	}
	var response map[string]any
	if err := jsonv2.Unmarshal(data, &response, jsonx.ExactNumbers); err != nil {
		return failed(e, "iris report", err)
	}
	if len(rc.afterYear) > 0 {
		// Added here so every statement says it, whatever it diagnoses itself.
		diagnostics, _ := response["diagnostics"].([]any)
		d := accounting.EntriesAfterYear(rc.fiscalYear, rc.afterYear)
		response["diagnostics"] = append(diagnostics, map[string]any{"code": d.Code, "message": d.Message})
	}
	response["currency"] = rc.currency
	response["currencyScale"] = rc.scale
	response["selection"] = map[string]any{"views": rc.views, "viewConflicts": rc.viewConflicts, "mode": rc.mode, "inputHorizon": rc.horizon.Format("2006-01-02"), "draftSourcesIncluded": rc.includeDrafts, "inventoryMethods": rc.inventoryMethods}
	return emitOutput(e, response, nil, rc.json, textOptions{order: statement, columns: reportColumns(statement)})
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
