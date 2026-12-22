package ledger

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
)

func fixture(t *testing.T) Inputs {
	t.Helper()
	in := Inputs{}
	err := fs.WalkDir(os.DirFS("testdata/shared"), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if path != book.FileBook && !strings.HasPrefix(path, "journals/") && !strings.HasPrefix(path, "assets/") {
			return nil
		}
		data, err := os.ReadFile(filepath.Join("testdata/shared", path))
		if err != nil {
			return err
		}
		doc, err := booktext.ParseDocument(path, data)
		if err != nil {
			return err
		}
		switch {
		case path == book.FileBook:
			in.Config = doc
		case strings.HasPrefix(path, "journals/"):
			in.Journals = append(in.Journals, doc)
		case strings.HasPrefix(path, "assets/"):
			in.Assets = append(in.Assets, doc)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func TestSharedInvestmentAndDepreciationLedger(t *testing.T) {
	in := fixture(t)
	hashes := []string{in.Config.Hash()}
	for _, d := range append(append([]*booktext.Document{}, in.Journals...), in.Assets...) {
		hashes = append(hashes, d.Hash())
	}
	end := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		view                      string
		cost, dep, profit, equity int64
	}{{"management", 50000, 360000, -290000, 1710000}, {"tax", 75000, 216000, -171000, 1829000}} {
		r, err := Build(in, Selection{Views: []string{tc.view}, Mode: accounting.Comparison})
		if err != nil {
			t.Fatal(err)
		}
		pl := accounting.ProfitAndLoss(r.Journals, nil, time.Time{}, end, r.Mode)
		bs := accounting.BalanceSheet(r.Journals, nil, end, r.Mode)
		tb := accounting.TrialBalanceReport(r.Journals, nil, end, r.Mode)
		bank := accounting.AccountLedger(r.Journals, "Assets:Bank", time.Time{}, end, r.Mode)
		if pl.Net != tc.profit || bs.TotalAssets != tc.equity || !bs.Balanced || !tb.Balanced || bank.ClosingBalance != 740000 {
			t.Fatalf("%s: pl=%+v bs=%+v tb=%+v bank=%+v", tc.view, pl, bs, tb, bank)
		}
		if r.Inventory["Assets:Investments"]["FUND-A"].Disposals[0].Cost != tc.cost || r.Depreciation["assets/2026/laptop.md"] != tc.dep {
			t.Fatal(r)
		}
		if accounting.ProfitAndLoss(r.Journals, nil, time.Time{}, end).Net != 0 {
			t.Fatal("virtual drafts entered approved arithmetic")
		}
		var q int64
		for _, j := range r.Journals {
			for _, l := range j.Lines {
				if l.Unit == "FUND-A" {
					if l.Side == book.SideDebit {
						q += l.Quantity
					} else {
						q -= l.Quantity
					}
				}
			}
		}
		if q != 15 {
			t.Fatal(q)
		}
		for _, j := range r.Journals {
			if strings.Contains(j.FilePath, "#depreciation") && j.Status != book.StatusDraft {
				t.Fatal("virtual depreciation was posted")
			}
		}
	}
	after := []string{in.Config.Hash()}
	for _, d := range append(append([]*booktext.Document{}, in.Journals...), in.Assets...) {
		after = append(after, d.Hash())
	}
	if !reflect.DeepEqual(hashes, after) {
		t.Fatal("source modified")
	}
	if _, err := Build(in, Selection{Views: []string{"tax"}, Mode: accounting.Approved}); err == nil {
		t.Fatal("unretained results were approved")
	}
}

func TestViewOrderAndDisplayHorizon(t *testing.T) {
	in := fixture(t)
	original, err := Build(in, Selection{Mode: accounting.Comparison})
	if err != nil {
		t.Fatal(err)
	}
	source := in.Config.Bytes()
	text := strings.Replace(string(source), "  - view: management\n    default: true\n  - view: tax\n    inventory:\n      params: {method: moving-average}", "  - view: tax\n    inventory:\n      params: {method: moving-average}\n  - view: management\n    default: true", 1)
	if text == string(source) { // Encoder may expand inline mappings; reorder via YAML source fixture instead.
		source, _ = os.ReadFile("testdata/shared/config/book.yaml")
		text = strings.Replace(string(source), "  - view: management\n    default: true\n  - view: tax\n    inventory:\n      params: {method: moving-average}", "  - view: tax\n    inventory:\n      params: {method: moving-average}\n  - view: management\n    default: true", 1)
	}
	if text == string(source) {
		t.Fatal("fixture reorder did not apply")
	}
	in.Config, err = booktext.ParseDocument(book.FileBook, []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	for i, j := 0, len(in.Journals)-1; i < j; i, j = i+1, j-1 {
		in.Journals[i], in.Journals[j] = in.Journals[j], in.Journals[i]
	}
	r, err := Build(in, Selection{Mode: accounting.Comparison})
	if err != nil {
		t.Fatal(err)
	}
	end := original.Horizon
	if !reflect.DeepEqual(accounting.BalanceSheet(original.Journals, nil, end, original.Mode), accounting.BalanceSheet(r.Journals, nil, end, r.Mode)) {
		t.Fatal("declaration/file order changed result")
	}
	// A display window does not truncate the prior inventory pool.
	pl := accounting.ProfitAndLoss(r.Journals, nil, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), end, r.Mode)
	if pl.Net != 40000 {
		t.Fatal(pl)
	} // sale gain 70,000 minus December depreciation 30,000
}

func TestInvalidNonselectedViewAndDuplicateRecognition(t *testing.T) {
	in := fixture(t)
	doc := in.Assets[0]
	invalid, err := doc.Edit("tax", []byte("useful_life_months: null"), doc.Hash())
	if err != nil {
		t.Fatal(err)
	}
	in.Assets[0] = invalid
	if _, err := Build(in, Selection{Views: []string{"management"}, Mode: accounting.Comparison}); err == nil {
		t.Fatal("invalid nonselected view hidden")
	}
	in = fixture(t)
	dep, err := booktext.ParseDocument("journals/2026-12/existing-dep.md", []byte("---\nschema_version: 1\ndate: 2026-12-31\nstatus: posted\nlines: [{account: Expenses:Depreciation, debit: 360000}, {account: Assets:AccumulatedDepreciation, credit: 360000}]\n---\n"))
	if err != nil {
		t.Fatal(err)
	}
	in.Journals = append(in.Journals, dep)
	if _, err := Build(in, Selection{Mode: accounting.Comparison}); err == nil {
		t.Fatal("double depreciation accepted")
	}
}

func TestExpenseAtAcquisitionHasExplicitZeroDepreciation(t *testing.T) {
	in := fixture(t)
	for i, d := range in.Journals {
		if !strings.HasSuffix(d.Path, "laptop-purchase.md") {
			continue
		}
		data := d.Bytes()
		data = []byte(strings.Replace(string(data), "Assets:Equipment", "Expenses:Equipment", 1))
		var err error
		in.Journals[i], err = booktext.ParseDocument(d.Path, data)
		if err != nil {
			t.Fatal(err)
		}
	}
	r, err := Build(in, Selection{Mode: accounting.Comparison})
	if err != nil {
		t.Fatal(err)
	}
	amount, present := r.Depreciation["assets/2026/laptop.md"]
	if !present || amount != 0 {
		t.Fatal("zero and missing depreciation collapsed")
	}
	if accounting.ProfitAndLoss(r.Journals, nil, time.Time{}, r.Horizon, r.Mode).Net != -1010000 {
		t.Fatal("purchase expense counted twice")
	}
}

func TestChangedVariantCannotInheritPostedStatus(t *testing.T) {
	in := fixture(t)
	for i, d := range in.Journals {
		if strings.HasSuffix(d.Path, "laptop-purchase.md") {
			var err error
			in.Journals[i], err = d.Edit("tax", []byte("lines: [{account: Expenses:Equipment, debit: 1080000}, {account: Assets:Bank, credit: 1080000}]"), d.Hash())
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	r, err := Build(in, Selection{Views: []string{"tax"}, Mode: accounting.Comparison})
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range r.Journals {
		if strings.HasSuffix(j.FilePath, "laptop-purchase.md") && j.Status != book.StatusDraft {
			t.Fatal("changed financial content inherited approval")
		}
	}
	if accounting.ProfitAndLoss(r.Journals, nil, time.Time{}, r.Horizon).Net != 0 {
		t.Fatal("unapproved variation entered approved arithmetic")
	}
	if r.Depreciation["assets/2026/laptop.md"] != 0 {
		t.Fatal("expensed acquisition depreciated again")
	}
}

func TestInheritedRecordedScheduleMustBeCleared(t *testing.T) {
	in := fixture(t)
	d := in.Assets[0]
	withSchedule, err := d.Edit("", []byte("schedule: [{period: 2026-12, amount: 1080000}]"), d.Hash())
	if err != nil {
		t.Fatal(err)
	}
	in.Assets[0] = withSchedule
	if _, err := Build(in, Selection{Views: []string{"management"}, Mode: accounting.Comparison}); err == nil {
		t.Fatal("stale nonselected schedule accepted")
	}
	cleared := withSchedule
	for _, view := range []string{"tax", "assets-tax"} {
		cleared, err = cleared.Edit(view, []byte("schedule: null\nschedule_source: null"), cleared.Hash())
		if err != nil {
			t.Fatal(err)
		}
	}
	in.Assets[0] = cleared
	r, err := Build(in, Selection{Views: []string{"tax"}, Mode: accounting.Comparison})
	if err != nil {
		t.Fatal(err)
	}
	if r.Depreciation[d.Path] != 216000 {
		t.Fatal(r.Depreciation)
	}
}

func TestDuplicateAcquisitionFails(t *testing.T) {
	in := fixture(t)
	data := in.Assets[0].Bytes()
	duplicate, err := booktext.ParseDocument("assets/2026/duplicate.md", data)
	if err != nil {
		t.Fatal(err)
	}
	in.Assets = append(in.Assets, duplicate)
	if _, err := Build(in, Selection{Mode: accounting.Comparison}); err == nil {
		t.Fatal("two assets consumed the same full acquisition")
	}
}

func TestAcquisitionViewCannotInventAnotherPayment(t *testing.T) {
	in := fixture(t)
	for i, d := range in.Journals {
		if strings.HasSuffix(d.Path, "laptop-purchase.md") {
			var err error
			in.Journals[i], err = d.Edit("tax", []byte("lines: [{account: Assets:Equipment, debit: 1080000}, {account: Expenses:Other, debit: 1000000}, {account: Assets:Bank, credit: 2080000}]"), d.Hash())
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := Build(in, Selection{Views: []string{"management"}, Mode: accounting.Comparison}); err == nil {
		t.Fatal("a nonselected variant invented a payment")
	}
}

func TestRoundedZeroChargeIsStillACompletedCalculation(t *testing.T) {
	in := fixture(t)
	asset := in.Assets[0]
	var err error
	in.Assets[0], err = asset.Edit("", []byte("acquisition_cost: 1"), asset.Hash())
	if err != nil {
		t.Fatal(err)
	}
	for i, d := range in.Journals {
		if strings.HasSuffix(d.Path, "laptop-purchase.md") {
			in.Journals[i], err = d.Edit("", []byte("lines: [{account: Assets:Equipment, debit: 1}, {account: Assets:Bank, credit: 1}]"), d.Hash())
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	r, err := Build(in, Selection{Mode: accounting.Comparison})
	if err != nil {
		t.Fatal(err)
	}
	amount, complete := r.Depreciation[asset.Path]
	if !complete || amount != 0 {
		t.Fatal("successful zero charge reported as missing")
	}
}

func TestUnacceptedSourceTemplateRequiresExplicitInclusion(t *testing.T) {
	in := fixture(t)
	set, err := in.Config.BookViews()
	if err != nil {
		t.Fatal(err)
	}
	for i, d := range in.Journals {
		if strings.HasSuffix(d.Path, "sale.md") {
			var err error
			d, err = d.Edit("", []byte("status: null"), d.Hash())
			if err != nil {
				t.Fatal(err)
			}
			for _, view := range set.Names {
				d, err = d.Edit(view, []byte("status: draft"), d.Hash())
				if err != nil {
					t.Fatal(err)
				}
			}
			in.Journals[i] = d
		}
	}
	without, err := Build(in, Selection{Mode: accounting.Comparison})
	if err != nil {
		t.Fatal(err)
	}
	if len(without.Inventory["Assets:Investments"]["FUND-A"].Disposals) != 0 {
		t.Fatal("missing source acceptance was treated as posted")
	}
	with, err := Build(in, Selection{Mode: accounting.Comparison, IncludeDrafts: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(with.Inventory["Assets:Investments"]["FUND-A"].Disposals) != 1 || accounting.ProfitAndLoss(with.Journals, nil, time.Time{}, with.Horizon, with.Mode).Net != -290000 {
		t.Fatal("explicit source draft was not calculated coherently")
	}
}
