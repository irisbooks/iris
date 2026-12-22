package validate

import (
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/clock"
)

// Soft-warning thresholds. These are not hard limits — they trigger
// non-blocking warnings on the response so the user can decide whether
// to revisit. Hard limits (e.g. book.MaxJournalLines, DATE_OUT_OF_RANGE)
// remain enforced as errors.
const (
	// pastDateWarnDays warns when a journal's date is more than this many
	// days before "now". 90 days covers normal end-of-fiscal-year backfill
	// while flagging plausibly-typoed years.
	pastDateWarnDays = 90
	// linesWarnThreshold warns when a journal approaches the hard
	// book.MaxJournalLines cap. Real journals (depreciation, payroll) can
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
		return nil, &Error{Path: path, Issues: journalParseIssues(perr)}
	}

	if issues := book.JournalIssues(j); len(issues) > 0 {
		return nil, &Error{Path: path, Issues: inFrontmatter(issues)}
	}

	return &ParsedPayload{
		Kind:     KindJournal,
		Path:     path,
		Size:     len(body),
		Journal:  &j,
		Scale:    scale,
		Warnings: journalWarnings(&j, book.TodayAt(nowFn(), region)),
	}, nil
}

// inFrontmatter names the issues' fields as this boundary's clients see
// them: within the file, whose frontmatter holds the record.
func inFrontmatter(issues []Issue) []Issue {
	for i := range issues {
		issues[i].Field = "frontmatter." + issues[i].Field
	}
	return issues
}

// journalWarnings is what is worth a second look on a journal that passes.
func journalWarnings(j *book.Journal, today time.Time) []Issue {
	warnings := journalDateWarnings(j.Date.Time, today)
	// Audit-quality warnings only on a posted entry: a draft is by
	// definition unfinished. The user can save one without payee or
	// attachments, then fill them in before posting.
	if j.Status == book.StatusPosted {
		warnings = append(warnings, journalAuditWarnings(j)...)
	}
	// Drafts too: the link is easiest to add before posting.
	warnings = append(warnings, UnlinkedRawWarnings(j)...)
	if len(j.Lines) > linesWarnThreshold {
		warnings = append(warnings, MsgWarning("frontmatter.lines", "", book.MsgJournalLinesWarn,
			map[string]any{"count": len(j.Lines), "warn": linesWarnThreshold, "cap": book.MaxJournalLines}))
	}
	return warnings
}

// journalParseIssues maps the parser's error into field-level Issues.
func journalParseIssues(err error) []Issue {
	if errors.Is(err, book.ErrJournalTooLarge) {
		return []Issue{MsgError("body", "", book.MsgJournalTooLargeParse, map[string]any{"max": book.MaxJournalBytes})}
	}
	return recordParseIssues(err)
}

// recordParseIssues maps the error of a file with frontmatter: the shapes the
// splitter refuses, then whatever else the parser says.
func recordParseIssues(err error) []Issue {
	var shape *book.FrontmatterError
	switch {
	case errors.As(err, &shape):
		// One issue per field, as `iris validate` reports them.
		issues := make([]Issue, len(shape.Issues))
		for i, found := range shape.Issues {
			issues[i] = found.ToIssue("")
			issues[i].Severity = ""
			if found.Field != "frontmatter" {
				issues[i].Field = "frontmatter." + found.Field
			}
		}
		return issues
	case errors.Is(err, book.ErrMissingFrontmatter):
		return []Issue{MsgError("frontmatter", "", book.MsgFrontmatterMissing, nil)}
	case errors.Is(err, book.ErrUnterminatedFrontmatter):
		return []Issue{MsgError("frontmatter", "", book.MsgFrontmatterUnterminated, nil)}
	case errors.Is(err, book.ErrEmptyFrontmatter):
		return []Issue{MsgError("frontmatter", "", book.MsgFrontmatterEmpty, nil)}
	default:
		// Left un-coded: the payload is external library text ("yaml: line
		// N: ..."), nothing to localize.
		return []Issue{{Field: "frontmatter", Message: book.PathlessMessage(err)}}
	}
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
