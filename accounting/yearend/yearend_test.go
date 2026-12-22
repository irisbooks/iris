package yearend

import (
	"testing"

	"github.com/irisbooks/iris/book"
)

// sumSides returns the journal's total debits and credits, the invariant
// every generated entry must satisfy (debits == credits).
func sumSides(j book.Journal) (debit, credit int64) {
	for _, l := range j.Lines {
		debit += l.Debit
		credit += l.Credit
	}
	return debit, credit
}

// lineFor returns the single line for account, failing if absent or dup.
func lineFor(t *testing.T, j book.Journal, account string) book.JournalLine {
	t.Helper()
	var found *book.JournalLine
	for i := range j.Lines {
		if j.Lines[i].Account == account {
			if found != nil {
				t.Fatalf("account %q appears on more than one line", account)
			}
			found = &j.Lines[i]
		}
	}
	if found == nil {
		t.Fatalf("no line for account %q in %+v", account, j.Lines)
	}
	return *found
}

func TestBuild_CarriesBalanceSheetAndFoldsProfit(t *testing.T) {
	// Assets 800 = Liabilities 200 + Equity(posted) 500 + RetainedEarnings 100.
	in := Input{
		Balances: []AccountNet{
			{Account: "資産:普通預金", Net: 800}, // asset, debit-natural
			{Account: "負債:未払金", Net: -200}, // liability, credit-natural
			{Account: "資本:元入金", Net: -500}, // equity, credit-natural
		},
		RetainedEarnings: 100,
		RetainedAccount:  "資本:元入金",
		Date:             book.NewDate(2027, 4, 1),
		Payee:            "期首残高",
	}
	j, ok := Build(in)
	if !ok {
		t.Fatal("Build returned ok=false; want a journal")
	}
	if j.Status != book.StatusPosted {
		t.Errorf("status = %q; want posted", j.Status)
	}
	if !j.HasTag(book.TagOpeningBalance) {
		t.Errorf("tags = %v; want %q — cash-flow views exclude the entry by it", j.Tags, book.TagOpeningBalance)
	}
	if got := j.Date.Format("2006-01-02"); got != "2027-04-01" {
		t.Errorf("date = %s; want 2027-04-01", got)
	}
	d, c := sumSides(j)
	if d != c {
		t.Fatalf("unbalanced: debits=%d credits=%d", d, c)
	}
	// Asset carries forward as a debit.
	if l := lineFor(t, j, "資産:普通預金"); l.Side != book.SideDebit || l.Debit != 800 {
		t.Errorf("bank line = %+v; want debit 800", l)
	}
	// Liability carries forward as a credit.
	if l := lineFor(t, j, "負債:未払金"); l.Side != book.SideCredit || l.Credit != 200 {
		t.Errorf("payable line = %+v; want credit 200", l)
	}
	// 元入金 posted 500 + profit 100 folded in = 600 credit, one merged line.
	if l := lineFor(t, j, "資本:元入金"); l.Side != book.SideCredit || l.Credit != 600 {
		t.Errorf("equity line = %+v; want credit 600 (500 posted + 100 retained)", l)
	}
}

func TestBuild_LossDebitsRetainedAccount(t *testing.T) {
	// A loss year: net income negative. Assets 300 = Equity 500 − loss 200.
	in := Input{
		Balances: []AccountNet{
			{Account: "Assets:Bank", Net: 300},
			{Account: "Equity:Owner", Net: -500},
		},
		RetainedEarnings: -200,
		RetainedAccount:  "Equity:Owner",
		Date:             book.NewDate(2027, 1, 1),
	}
	j, ok := Build(in)
	if !ok {
		t.Fatal("ok=false")
	}
	d, c := sumSides(j)
	if d != c {
		t.Fatalf("unbalanced: debits=%d credits=%d", d, c)
	}
	// Owner: 500 credit posted − 200 loss = 300 credit.
	if l := lineFor(t, j, "Equity:Owner"); l.Side != book.SideCredit || l.Credit != 300 {
		t.Errorf("owner line = %+v; want credit 300", l)
	}
}

func TestBuild_ContraAccountFlipsSide(t *testing.T) {
	// Accumulated depreciation is a contra-asset: credit-natural despite
	// being classified asset. Posted net is negative → emitted as a credit.
	in := Input{
		Balances: []AccountNet{
			{Account: "資産:工具器具備品", Net: 1000},
			{Account: "資産:減価償却累計額", Net: -400}, // contra-asset
			{Account: "資本:元入金", Net: -600},
		},
		RetainedEarnings: 0,
		RetainedAccount:  "資本:元入金",
		Date:             book.NewDate(2027, 4, 1),
	}
	j, ok := Build(in)
	if !ok {
		t.Fatal("ok=false")
	}
	if d, c := sumSides(j); d != c {
		t.Fatalf("unbalanced: debits=%d credits=%d", d, c)
	}
	if l := lineFor(t, j, "資産:減価償却累計額"); l.Side != book.SideCredit || l.Credit != 400 {
		t.Errorf("contra-asset line = %+v; want credit 400", l)
	}
}

func TestBuild_RetainedAccountNotInBalancesGetsItsOwnLine(t *testing.T) {
	// First close where 繰越利益剰余金 has never been posted to: it isn't in
	// Balances, so the fold creates a fresh line for it.
	in := Input{
		Balances: []AccountNet{
			{Account: "Assets:Bank", Net: 700},
			{Account: "Equity:Capital", Net: -500},
		},
		RetainedEarnings: 200,
		RetainedAccount:  "Equity:RetainedEarnings",
		Date:             book.NewDate(2027, 1, 1),
	}
	j, ok := Build(in)
	if !ok {
		t.Fatal("ok=false")
	}
	if d, c := sumSides(j); d != c {
		t.Fatalf("unbalanced: debits=%d credits=%d", d, c)
	}
	if l := lineFor(t, j, "Equity:RetainedEarnings"); l.Side != book.SideCredit || l.Credit != 200 {
		t.Errorf("retained line = %+v; want credit 200", l)
	}
}

func TestBuild_EmptyWhenNothingToCarry(t *testing.T) {
	if _, ok := Build(Input{Date: book.NewDate(2027, 1, 1), RetainedAccount: "Equity:Owner"}); ok {
		t.Error("Build ok=true for an empty position; want false (skip writing)")
	}
	// All nets cancel and no retained earnings → still nothing to carry.
	in := Input{
		Balances:        []AccountNet{{Account: "Equity:Owner", Net: 0}},
		RetainedAccount: "Equity:Owner",
		Date:            book.NewDate(2027, 1, 1),
	}
	if _, ok := Build(in); ok {
		t.Error("Build ok=true for all-zero nets; want false")
	}
}

func TestBuild_FoldCancellingPostedBalanceDropsLine(t *testing.T) {
	// Posted equity exactly offset by a loss leaves no equity line, but the
	// rest of the sheet still produces a (balanced) entry.
	in := Input{
		Balances: []AccountNet{
			{Account: "Assets:Bank", Net: 0},
			{Account: "Equity:Owner", Net: -200},
		},
		RetainedEarnings: -200, // loss debits Owner by 200, cancelling the posted 200 credit
		RetainedAccount:  "Equity:Owner",
		Date:             book.NewDate(2027, 1, 1),
	}
	j, ok := Build(in)
	if ok {
		t.Fatalf("expected ok=false (everything cancels), got journal %+v", j.Lines)
	}
}

func TestResolveRetainedAccount(t *testing.T) {
	tests := []struct {
		name    string
		flagged string
		equity  []string
		want    string
		wantErr bool
	}{
		{name: "flag wins over multiple equity", flagged: "純資産:繰越利益剰余金", equity: []string{"純資産:資本金", "純資産:繰越利益剰余金"}, want: "純資産:繰越利益剰余金"},
		{name: "sole equity account", flagged: "", equity: []string{"資本:元入金"}, want: "資本:元入金"},
		{name: "no equity → error", flagged: "", equity: nil, wantErr: true},
		{name: "multiple equity, no flag → error", flagged: "", equity: []string{"純資産:資本金", "純資産:繰越利益剰余金"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveRetainedAccount(tt.flagged, tt.equity)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("want error, got account %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %q; want %q", got, tt.want)
			}
		})
	}
}

func TestOpeningPayeeFollowsBookLanguage(t *testing.T) {
	for lang, want := range map[string]string{
		"ja": "期首残高（FY2025 から繰越）",
		"en": "Opening balances (carried forward from FY2025)",
		"":   "Opening balances (carried forward from FY2025)",
	} {
		if got := openingPayee(lang, 2025); got != want {
			t.Errorf("openingPayee(%q) = %q; want %q", lang, got, want)
		}
	}
}
