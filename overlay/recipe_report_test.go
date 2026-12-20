package overlay

import (
	"strings"
	"testing"
	"testing/fstest"
)

func loadReportRecipe(t *testing.T, recipe string) (*Overlay, error) {
	t.Helper()
	tree := fstest.MapFS{
		"pkg/overlay.yaml":     {Data: []byte("id: pkg\nversion: 1\n")},
		"pkg/recipes/sum.yaml": {Data: []byte(recipe)},
	}
	return Load(tree, "pkg")
}

const reportParams = `params:
  - {name: scope_confirmed, type: bool, enum: [true]}
  - {name: from, type: string}
  - {name: to, type: string}
  - {name: account, type: string}
`

func TestReportBlockCompiles(t *testing.T) {
	o, err := loadReportRecipe(t, `id: sum
output: figures
description: {en: Sum}
`+reportParams+`result: "{'total': 1, 'spans': [{'from': from, 'amount': 2}], 'extra': 3}"
report:
  title: {en: Totals, ja: 合計}
  sections:
    - title: {en: Main}
      figures:
        - {key: total, label: {en: Total, ja: 合計}, kind: amount}
        - key: spans
          label: {en: By span}
          kind: rows
          columns:
            - {key: from, label: {en: From}, kind: date}
            - {key: amount, label: {en: Amount}, kind: amount}
  inputs:
    account: {setting: book.pkg.account}
`)
	if err != nil {
		t.Fatal(err)
	}
	r := o.Recipe("pkg.sum")
	if !r.IsReport() || r.Report == nil {
		t.Fatalf("IsReport=%v report=%v", r.IsReport(), r.Report)
	}
	if got := r.Report.Sections[0].Figures[1].Columns[0].Kind; got != ReportDate {
		t.Fatalf("column kind = %q", got)
	}
	if got := r.Report.Inputs["account"].Setting; got != "book.pkg.account" {
		t.Fatalf("input setting = %q", got)
	}
	if v, ok := OnlyValue(r.Params[0]); !ok || v != true {
		t.Fatalf("a one-value param isn't filled: %+v", r.Params[0])
	}
	if _, ok := OnlyValue(r.Params[1]); ok {
		t.Fatalf("a free param is filled: %+v", r.Params[1])
	}
}

func TestReportByConventionWithoutBlock(t *testing.T) {
	o, err := loadReportRecipe(t, "id: sum\noutput: figures\ndescription: {en: Sum}\n"+reportParams+"result: \"{'total': 1}\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if r := o.Recipe("pkg.sum"); !r.IsReport() || r.Report != nil {
		t.Fatalf("IsReport=%v report=%v", r.IsReport(), r.Report)
	}
	calc, err := loadReportRecipe(t, "id: sum\noutput: figures\ndescription: {en: Sum}\nparams: [{name: quantity, type: int}]\nresult: \"{'total': quantity}\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if calc.Recipe("pkg.sum").IsReport() {
		t.Fatal("a recipe without a period is not a report")
	}
}

func TestReportBlockRefusals(t *testing.T) {
	base := "id: sum\noutput: figures\ndescription: {en: Sum}\n" + reportParams + "result: \"{'total': 1}\"\n"
	for name, tc := range map[string]struct{ recipe, want string }{
		"no period":        {"id: sum\noutput: figures\ndescription: {en: Sum}\nresult: \"{'total': 1}\"\nreport: {sections: []}\n", "params from and to"},
		"bad kind":         {base + "report:\n  sections: [{figures: [{key: total, label: {en: T}, kind: money}]}]\n", "kind must be"},
		"no label":         {base + "report:\n  sections: [{figures: [{key: total, kind: amount}]}]\n", "label.en"},
		"twice":            {base + "report:\n  sections: [{figures: [{key: total, label: {en: T}, kind: amount}, {key: total, label: {en: T}, kind: amount}]}]\n", "shown twice"},
		"rows no cols":     {base + "report:\n  sections: [{figures: [{key: total, label: {en: T}, kind: rows}]}]\n", "rows need columns"},
		"unknown input":    {base + "report:\n  sections: []\n  inputs: {nothing: {setting: book.x}}\n", `no param "nothing"`},
		"period input":     {base + "report:\n  sections: []\n  inputs: {from: {setting: book.x}}\n", "asked for by the page"},
		"bad setting":      {base + "report:\n  sections: []\n  inputs: {account: {setting: x}}\n", "book.… path"},
		"inside":           {base + "report:\n  sections: [{figures: [{key: b, label: {en: B}, kind: text}, {key: b.c, label: {en: C}, kind: text}]}]\n", "shown inside"},
		"empty segment":    {base + "report:\n  sections: [{figures: [{key: b..c, label: {en: C}, kind: text}]}]\n", "dotted path"},
		"values on amount": {base + "report:\n  sections: [{figures: [{key: total, label: {en: T}, kind: amount, values: {'1': {en: One}}}]}]\n", "only text figures"},
		"value without en": {base + "report:\n  sections: [{figures: [{key: total, label: {en: T}, kind: text, values: {'1': {ja: 一}}}]}]\n", "label.en"},
		"dotted column":    {base + "report:\n  sections: [{figures: [{key: b, label: {en: B}, kind: rows, columns: [{key: c.d, label: {en: D}, kind: text}]}]}]\n", "dotted path"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadReportRecipe(t, tc.recipe)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestReportPathsAndJournalLinks(t *testing.T) {
	o, err := loadReportRecipe(t, `id: sum
output: figures
description: {en: Sum}
`+reportParams+`result: "{'basis': {'positions': [{'unit': 'X', 'source': 'journals/2026-01/a.md'}], 'method': 'fifo'}}"
report:
  sections:
    - figures:
        - key: basis.positions
          label: {en: Positions}
          kind: rows
          columns:
            - {key: unit, label: {en: Unit}, kind: text, values: {X: {en: Ex}, 'false': {en: "No"}}}
            - {key: source, label: {en: Entry}, kind: journal}
`)
	if err != nil {
		t.Fatal(err)
	}
	r := o.Recipe("pkg.sum")
	res, err := o.RunRecipe("pkg.sum", map[string]any{"scope_confirmed": true, "from": "2026-01-01", "to": "2026-12-31", "account": "x"}, RunContext{})
	if err != nil {
		t.Fatal(err)
	}
	if problems := r.Report.CheckFigures(res.Figures); len(problems) != 0 {
		t.Fatal(problems)
	}
	if got := r.Report.Sections[0].Figures[0].Columns[0].Values; got["X"]["en"] != "Ex" || got["false"]["en"] != "No" {
		t.Fatalf("values = %v", got)
	}
	if v, ok := FigureAt(res.Figures, "basis.method"); !ok || v != "fifo" {
		t.Fatalf("basis.method = %v %v", v, ok)
	}
	missing := map[string]any{"basis": map[string]any{"positions": []any{map[string]any{"unit": "X"}}}}
	if got := r.Report.CheckFigures(missing); len(got) != 1 || !strings.Contains(got[0], "no column source") {
		t.Fatal(got)
	}
	if got := r.Report.CheckFigures(map[string]any{}); len(got) != 1 || !strings.Contains(got[0], "basis.positions is not in the result") {
		t.Fatal(got)
	}
}

func TestReportGoldensCheckTheLayout(t *testing.T) {
	tree := fstest.MapFS{
		"pkg/overlay.yaml": {Data: []byte("id: pkg\nversion: 1\n")},
		"pkg/recipes/sum.yaml": {Data: []byte("id: sum\noutput: figures\ndescription: {en: Sum}\n" + reportParams +
			"result: \"{'total': 1}\"\nreport:\n  sections: [{figures: [{key: totl, label: {en: Total}, kind: amount}]}]\n")},
		"pkg/tests/sum.yaml": {Data: []byte("cases:\n  - name: sums\n    recipe: {id: pkg.sum, params: {scope_confirmed: true, from: '2026-01-01', to: '2026-12-31', account: x}}\n    figures: {total: 1}\n")},
	}
	o, err := Load(tree, "pkg")
	if err != nil {
		t.Fatal(err)
	}
	results, err := RunSuites(tree, "pkg", o, RunContext{})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Passed() || !strings.Contains(strings.Join(results[0].Failures, "\n"), "totl is not in the result") {
		t.Fatalf("%+v", results)
	}
}
