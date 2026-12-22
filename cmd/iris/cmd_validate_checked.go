package main

import (
	"slices"
	"strings"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/validate/verdict"
)

// A clean `iris validate` says what it did, not only that it found nothing:
// what the pass read, each of iris's own guarantees with how many records it
// covered, which package checks ran, and which recorded results it worked out
// again and matched. A person on the Checks page and their AI read the same.

type validateChecked struct {
	Lines int `json:"lines"`
	// Citations counts the raw/ documents entries cite, each time one is cited.
	Citations      int               `json:"citations"`
	Accounts       int               `json:"accounts"`
	ClosedAccounts int               `json:"closedAccounts"`
	Filings        int               `json:"filings"`
	Holds          []validateHold    `json:"holds"`
	Packages       []validatePackage `json:"packages"`
	Reproduced     []validateReplay  `json:"reproduced"`
}

// validateHold is one of iris's own guarantees: Of records were checked, and
// Failing of them have a finding that breaks it.
type validateHold struct {
	ID      string `json:"id"`
	Of      int    `json:"of"`
	Unit    string `json:"unit"`
	Failing int    `json:"failing"`
}

// validatePackage is what one package checked: its rules and suggestions, the
// records they run on, and how many findings it raised.
type validatePackage struct {
	Source      string   `json:"source"`
	Pin         string   `json:"pin,omitempty"`
	Rules       int      `json:"rules"`
	Suggestions int      `json:"suggestions"`
	Targets     []string `json:"targets"`
	Found       int      `json:"found"`
}

// validateReplay is one recorded result the pass worked out again: a balance
// check against its document, a filing's figures or an asset's schedule.
type validateReplay struct {
	Kind string `json:"kind"`
	File string `json:"file"`
	OK   bool   `json:"ok"`
	// The package and version it was recorded under (filings, schedules).
	Source string `json:"source,omitempty"`
	// Balance checks.
	ID       string `json:"id,omitempty"`
	Account  string `json:"account,omitempty"`
	Date     string `json:"date,omitempty"`
	Expected string `json:"expected,omitempty"`
	Unit     string `json:"unit,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	// Filings.
	Recipe string `json:"recipe,omitempty"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	// Schedules.
	Asset string `json:"asset,omitempty"`
}

type validateStats struct {
	lines, citations         int
	accounts, closedAccounts int
	filings                  []validateReplay
	schedules                []validateReplay
	assertions               []validateReplay
	// The book has strict_accounts: false, so a line may name an account
	// the chart doesn't list if it starts with a recognized prefix.
	lenientAccounts bool
	// The accounts the parsed journals and assets use, each once, in the
	// order met.
	used     []string
	usedSeen map[string]bool
	// totals adds up the journals met; tooLarge says it already failed.
	totals   accounting.Totals
	tooLarge bool
}

func (s *validateStats) countChart(accounts []book.Account) {
	s.accounts = len(accounts)
	for _, a := range accounts {
		if !a.Closed.IsZero() {
			s.closedAccounts++
		}
	}
}

// use records an account the book uses, once.
func (s *validateStats) use(account string) {
	if account == "" || s.usedSeen[account] {
		return
	}
	if s.usedSeen == nil {
		s.usedSeen = map[string]bool{}
	}
	s.usedSeen[account] = true
	s.used = append(s.used, account)
}

func (s *validateStats) countJournal(j book.Journal) {
	s.lines += len(j.Lines)
	for _, l := range j.Lines {
		s.use(l.Account)
	}
	for _, a := range j.Attachments {
		// The documents the missing-reference check covers.
		if strings.HasPrefix(a.Path, book.DirRaw+"/") {
			s.citations++
		}
	}
}

// countAsset takes the asset's path in the book: checked matches a schedule to
// the findings about it by that path.
func (s *validateStats) countAsset(a book.Asset, rel string) {
	// The ledger turns these into depreciation lines.
	for _, r := range verdict.AssetAccountRefs(&a) {
		s.use(r.Path)
	}
	if a.ScheduleSource == nil || len(a.Schedule) == 0 {
		return
	}
	s.schedules = append(s.schedules, validateReplay{Kind: "schedule", File: rel, Asset: a.Name, Source: a.ScheduleSource.Overlay})
}

func (s *validateStats) countFiling(f book.Filing, rel string, issues []book.Issue) {
	s.filings = append(s.filings, validateReplay{
		Kind: "filing", File: rel, OK: len(issues) == 0, Source: f.Source.Overlay, Recipe: f.Source.Recipe,
		From: f.Period.From.Format("2006-01-02"), To: f.Period.To.Format("2006-01-02"),
	})
}

// validateGuarantees are iris's own checks, each with the codes that break it.
// A statement is only shown when the checks behind it ran on every record it
// names, so each lists exactly the codes those checks emit.
var validateGuarantees = []struct {
	id, unit string
	codes    []bookmsg.Code
	// byFile counts failing records by file (one entry), not by finding (one line).
	byFile bool
}{
	{"balanced", "entries", []bookmsg.Code{bookmsg.LineImbalance, bookmsg.UnbalancedJournal, bookmsg.AmountsTooLarge, bookmsg.BookAmountsTooLarge}, true},
	{"accounts", "lines", []bookmsg.Code{bookmsg.AccountNotInChart, bookmsg.UnknownAccountStrict, bookmsg.UnknownAccountLenient, bookmsg.UnknownAccountNoPrefix}, false},
	{"documents", "citations", []bookmsg.Code{bookmsg.MissingRefForward}, false},
	{"months", "entries", []bookmsg.Code{bookmsg.PathMonthMismatch, bookmsg.PathDateMismatch, bookmsg.DateOutOfRange}, true},
	{"closed", "lines", []bookmsg.Code{bookmsg.AccountClosed}, false},
}

// replayCodes are the findings that say a recorded schedule didn't come out
// the same, or couldn't be worked out again.
var replayCodes = []bookmsg.Code{bookmsg.OverlayReplayMismatch, bookmsg.OverlayRecipeError, bookmsg.OverlayReplayUnavailable, bookmsg.OverlayResultCorrected}

func (run *bookValidation) checked(issues []book.Issue) validateChecked {
	s, rep := run.stats, run.report
	out := validateChecked{
		Lines: s.lines, Citations: s.citations, Accounts: s.accounts, ClosedAccounts: s.closedAccounts, Filings: rep.FilingCount,
		Holds: []validateHold{}, Packages: packageChecks(run.overlay, issues), Reproduced: []validateReplay{},
	}
	denominators := map[string]int{"entries": rep.JournalCount, "lines": s.lines, "citations": s.citations}
	for _, g := range validateGuarantees {
		if g.id == "closed" && s.closedAccounts == 0 {
			continue
		}
		hold := validateHold{ID: g.id, Of: denominators[g.unit], Unit: g.unit}
		if g.id == "accounts" && s.lenientAccounts {
			// What holds is weaker there: listed, or named by the convention.
			hold.ID = "accountsPrefixed"
		}
		files := map[string]bool{}
		for _, issue := range issues {
			if !slices.Contains(g.codes, issue.MsgCode) {
				continue
			}
			if g.byFile {
				files[issue.FilePath] = true
			} else {
				hold.Failing++
			}
		}
		if g.byFile {
			hold.Failing = len(files)
		}
		out.Holds = append(out.Holds, hold)
	}
	if rep.ChartOK && s.accounts > 0 {
		chart := validateHold{ID: "chart", Of: s.accounts, Unit: "accounts"}
		for _, issue := range issues {
			if issue.FilePath == book.FileChart && issue.Severity == "error" {
				chart.Failing++
			}
		}
		out.Holds = append(out.Holds, chart)
	}

	out.Reproduced = append(out.Reproduced, s.assertions...)
	out.Reproduced = append(out.Reproduced, s.filings...)
	for _, schedule := range s.schedules {
		schedule.OK = !slices.ContainsFunc(issues, func(issue book.Issue) bool {
			return issue.FilePath == schedule.File && slices.Contains(replayCodes, issue.MsgCode)
		})
		out.Reproduced = append(out.Reproduced, schedule)
	}
	return out
}

// packageChecks lists each package that brought rules or suggestions to the
// pass, with what it found. A package that only calculates appears under
// reproduced, where its recorded results were worked out again.
func packageChecks(ov *overlay.Overlay, issues []book.Issue) []validatePackage {
	out := []validatePackage{}
	if ov == nil {
		return out
	}
	pins := map[string]string{"book": "book"}
	for _, member := range ov.Members() {
		pins[member.ID] = member.ID + "@" + member.Version
	}
	bySource := map[string]*validatePackage{}
	entry := func(source string) *validatePackage {
		if bySource[source] == nil {
			bySource[source] = &validatePackage{Source: source, Pin: pins[source], Targets: []string{}}
		}
		return bySource[source]
	}
	target := func(p *validatePackage, t overlay.Target) {
		if !slices.Contains(p.Targets, string(t)) {
			p.Targets = append(p.Targets, string(t))
		}
	}
	for _, r := range ov.Rules {
		p := entry(r.Owner)
		p.Rules++
		target(p, r.Target)
	}
	for _, d := range ov.Derivations {
		p := entry(d.Owner)
		p.Suggestions++
		target(p, d.Target)
	}
	for _, issue := range issues {
		if p := bySource[issue.Source]; p != nil && issue.Source != "" {
			p.Found++
		}
	}
	for _, p := range bySource {
		slices.Sort(p.Targets)
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b validatePackage) int { return strings.Compare(a.Source, b.Source) })
	return out
}
