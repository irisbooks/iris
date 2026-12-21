package validate

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/clock"
)

// Soft-warning thresholds. These are not hard limits — they trigger
// non-blocking warnings on the response so the user can decide whether
// to revisit. Hard limits (e.g. maxJournalLines, DATE_OUT_OF_RANGE)
// remain enforced as errors.
const (
	// pastDateWarnDays warns when a journal's date is more than this many
	// days before "now". 90 days covers normal end-of-fiscal-year backfill
	// while flagging plausibly-typoed years.
	pastDateWarnDays = 90
	// linesWarnThreshold warns when a journal approaches the hard
	// maxJournalLines cap. Real journals (depreciation, payroll) can
	// reach into the hundreds; raising this threshold high enough to
	// avoid normal-payroll noise but low enough to flag runaway
	// generators.
	linesWarnThreshold = 200
)

// nowFn is the instant the past/future-date warnings read the book's
// today from; tests pin it.
var nowFn = clock.Now

// validateJournal parses a journals/**/*.md file and applies structural
// checks: date presence, status enum, line shape (exactly one of
// debit/credit populated, account required, line count bounded).
//
// Semantic rules — balanced debits/credits, known accounts, forward-only
// status transitions — are deliberately NOT enforced here. Those live
// behind POST /journals so drafts (status=draft) can be saved
// unbalanced while the user is still entering an entry.
//
// region is the book's (config/book.yaml#region): the date warnings compare
// the journal's date with today where the book is kept, which in Tokyo
// before 09:00 is already a day ahead of UTC.
func validateJournal(path string, body []byte, scale int, units book.Units, region string) (*ParsedPayload, error) {
	// Journal files must end in .md. The client sync walker
	// (book.IsSyncable) only enumerates journals/**/*.md, so a non-.md
	// journal accepted here would project into DSQL yet stay invisible to
	// every synced working copy — a server-only "ghost" journal. Reject at
	// the write boundary so both definitions of "a journal file" agree.
	if !strings.HasSuffix(path, ".md") {
		return nil, &Error{
			Path:   path,
			Issues: []Issue{MsgError("path", "JOURNAL_EXTENSION", book.MsgJournalExtension, nil)},
		}
	}

	if len(body) == 0 {
		return nil, &Error{
			Path:   path,
			Issues: []Issue{MsgError("body", "", book.MsgBodyEmptyJournal, nil)},
		}
	}

	// units is the book's unit table (config/book.yaml#units), supplied
	// by the server write path from book_config_projection so a
	// commodity-tagged line resolves its quantity at the unit's declared
	// scale. An empty table (file-mode / non-unit callers) is fine —
	// only a line naming a unit absent from the table fails to parse.
	j, perr := book.ParseJournalBytes(path, body, scale, units)
	if perr != nil {
		return nil, &Error{Path: path, Issues: classifyJournalParseError(perr)}
	}

	issues, warnings := structuralJournalIssues(j)
	if !j.Date.IsZero() {
		warnings = append(journalDateWarnings(j.Date.Time, book.TodayAt(nowFn(), region)), warnings...)
	}

	if len(issues) > 0 {
		return nil, &Error{Path: path, Issues: issues}
	}

	return &ParsedPayload{
		Kind:     KindJournal,
		Path:     path,
		Size:     len(body),
		Journal:  &j,
		Scale:    scale,
		Warnings: warnings,
	}, nil
}

// StructuralJournalIssues is the deterministic write-boundary schema check.
// It excludes clock-relative warnings, so pure ledger calculations can reuse
// the ordinary journal rules without sampling the current time.
func StructuralJournalIssues(j book.Journal) []Issue {
	issues, _ := structuralJournalIssues(j)
	return issues
}

func structuralJournalIssues(j book.Journal) ([]Issue, []Issue) {
	var issues, warnings []Issue

	if j.Date.IsZero() {
		issues = append(issues, MsgError("frontmatter.date", "", book.MsgJournalDateRequired, nil))
	}

	if j.Status == "" {
		issues = append(issues, MsgError("frontmatter.status", "", book.MsgFieldRequired, nil))
	} else if !isValidStatus(j.Status) {
		issues = append(issues, MsgError("frontmatter.status", "", book.MsgJournalStatusInvalid, nil))
	}

	// Audit-quality warnings — only fire on posted/closed because drafts
	// are by definition unfinished. The user can save a draft entry
	// without payee/source.ref then fill them in before posting.
	if isFinalStatus(j.Status) {
		warnings = append(warnings, journalAuditWarnings(&j)...)
	}
	// Drafts too: the link is easiest to add before posting.
	warnings = append(warnings, UnlinkedRawWarnings(&j)...)

	if len(j.Lines) == 0 {
		issues = append(issues, MsgError("frontmatter.lines", "", book.MsgJournalLinesRequired, nil))
	} else if len(j.Lines) > maxJournalLines {
		issues = append(issues, MsgError("frontmatter.lines", "", book.MsgJournalLinesTooMany,
			map[string]any{"max": maxJournalLines}))
	} else if len(j.Lines) > linesWarnThreshold {
		warnings = append(warnings, MsgWarning("frontmatter.lines", "", book.MsgJournalLinesWarn,
			map[string]any{"count": len(j.Lines), "warn": linesWarnThreshold, "cap": maxJournalLines}))
	}

	for i, line := range j.Lines {
		fieldPath := fmt.Sprintf("frontmatter.lines[%d]", i)
		if line.Account == "" {
			issues = append(issues, MsgError(fieldPath+".account", "", book.MsgFieldRequired, nil))
		}
		// Negative debit/credit is unusual but not fatal — treat as a
		// warning so the user can save and revisit. A reverse-direction
		// entry (negative amount) usually means the side was flipped;
		// the reviewer can correct it before posting.
		if line.Debit < 0 || line.Credit < 0 {
			warnings = append(warnings, MsgWarning(fieldPath, "", book.MsgJournalLineNegative, nil))
		}
		// A line's side is whichever amount is nonzero, so two nonzero
		// amounts (even with one negative) leave it undefined. Posting
		// (book.PromoteToPosted) refuses the same.
		if line.Debit != 0 && line.Credit != 0 {
			issues = append(issues, MsgError(fieldPath, "", book.MsgJournalLineBothSides, nil))
		}
		if line.Debit == 0 && line.Credit == 0 {
			issues = append(issues, MsgError(fieldPath, "", book.MsgJournalLineNoSide, nil))
		}
	}

	return issues, warnings
}

// classifyJournalParseError maps the parser's error into field-level
// Issues. The parser prefixes errors with the file path and wraps
// book.ErrMissingFrontmatter / ErrUnterminatedFrontmatter sentinels we
// can detect via errors.Is.
func classifyJournalParseError(err error) []Issue {
	switch {
	case errors.Is(err, book.ErrMissingFrontmatter):
		return []Issue{MsgError("frontmatter", "", book.MsgFrontmatterMissing, nil)}
	case errors.Is(err, book.ErrUnterminatedFrontmatter):
		return []Issue{MsgError("frontmatter", "", book.MsgFrontmatterUnterminated, nil)}
	case errors.Is(err, book.ErrEmptyFrontmatter):
		return []Issue{MsgError("frontmatter", "", book.MsgFrontmatterEmpty, nil)}
	case errors.Is(err, book.ErrJournalTooLarge):
		return []Issue{MsgError("body", "", book.MsgJournalTooLargeParse,
			map[string]any{"max": book.MaxJournalBytes})}
	default:
		// yaml.v3 errors look like "yaml: line N: ..."; strip the wrapping
		// path prefix the parser added so the message stays tidy. Left
		// un-coded: the payload is external library text, nothing to localize.
		msg := err.Error()
		if i := strings.Index(msg, ": "); i > 0 && strings.HasSuffix(msg[:i], ".md") {
			msg = strings.TrimSpace(msg[i+1:])
		}
		return []Issue{{Field: "frontmatter", Message: msg}}
	}
}

func isValidStatus(s book.JournalStatus) bool {
	for _, v := range book.ValidStatuses() {
		if s == v {
			return true
		}
	}
	return false
}

// isFinalStatus reports whether the journal is in a "submitted" state
// where audit-quality warnings should fire. Drafts (draft or unset)
// are still in-flight and noise about missing payee or source is
// unhelpful.
func isFinalStatus(s book.JournalStatus) bool {
	return s == book.StatusPosted
}

// journalDateWarnings flags suspicious dates that pass the structural
// validator but probably want a second look — far past (likely typo) or
// any future date (typically a forward-dated entry needs explicit
// awareness). The hard limits (DATE_OUT_OF_RANGE) are still enforced by
// the invariants layer.
//
// today is the book's date as book.TodayAt gives it: midnight UTC, the
// shape of a parsed journal date, so the two compare as dates. An instant
// in its place would make an entry dated today "future" until the clock
// passed midnight UTC.
func journalDateWarnings(d, today time.Time) []Issue {
	if d.IsZero() {
		return nil
	}
	var out []Issue
	if d.After(today) {
		out = append(out, MsgWarning("frontmatter.date", "", book.MsgJournalDateFuture,
			map[string]any{"date": d.Format("2006-01-02"), "today": today.Format("2006-01-02")}))
	} else if today.Sub(d) > pastDateWarnDays*24*time.Hour {
		out = append(out, MsgWarning("frontmatter.date", "", book.MsgJournalDatePast,
			map[string]any{"date": d.Format("2006-01-02"), "days": pastDateWarnDays, "today": today.Format("2006-01-02")}))
	}
	return out
}

// journalAuditWarnings flags audit-quality gaps on submitted journals:
// no causal source attachment, no payee/description. Each is individually
// OK (a cash sale may have no payee, a tagged note covers description),
// but absence of all narrative context makes the entry hard to review
// later. Caller gates by status.
func journalAuditWarnings(j *book.Journal) []Issue {
	var out []Issue
	if j.PrimarySource() == nil {
		out = append(out, MsgWarning("frontmatter.attachments", "", book.MsgJournalNoSource, nil))
	}
	if strings.TrimSpace(j.Payee) == "" && strings.TrimSpace(j.Body) == "" {
		out = append(out, MsgWarning("frontmatter.payee", "", book.MsgJournalNoPayeeOrBody, nil))
	}
	return out
}

// rawMention finds a raw/ path written in a journal body: bare, in a
// Markdown link or code span, or reached through ../ from the journal's
// folder. The capture stops at whitespace, brackets and quotes.
var rawMention = regexp.MustCompile("(?:^|[\\s(\\[<\"'`/])(raw/[^\\s()\\[\\]<>\"'`]+)")

// UnlinkedRawWarnings flags raw/ paths the body names but attachments
// doesn't list: the entry cites its evidence in prose without linking it,
// so cross-references and the evidence trail miss it. At most five. The
// write boundary runs it on every journal; `iris validate` runs it too.
func UnlinkedRawWarnings(j *book.Journal) []Issue {
	linked := map[string]bool{}
	for _, a := range j.Attachments {
		linked[a.Path] = true
	}
	var out []Issue
	seen := map[string]bool{}
	for _, m := range rawMention.FindAllStringSubmatch(j.Body, -1) {
		path := strings.TrimRight(m[1], ".,;:!?。、）」")
		// Attachments are composed when parsed; the prose may spell the
		// name as a Mac wrote it.
		if linked[book.ComposedPath(path)] || seen[path] || path == "raw/" {
			continue
		}
		seen[path] = true
		out = append(out, MsgWarning("body", "", book.MsgJournalUnlinkedRaw, map[string]any{"path": path}))
		if len(out) == 5 {
			break
		}
	}
	return out
}

// OpenTodoWarnings warns once for each open task item (`- [ ] …`) in the
// body: the entry still has something to do, such as a check the connector
// that wrote it could not run.
func OpenTodoWarnings(j *book.Journal) []Issue {
	var out []Issue
	for _, todo := range book.OpenTodos(j.Body) {
		out = append(out, MsgWarning("body", "", book.MsgJournalOpenTodo, map[string]any{"todo": todo}))
	}
	return out
}
