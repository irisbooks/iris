package main

import (
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

// dayOrderNumber is the number a journal's name gives after its date, which
// puts it in its place among the day's journals: every calculation takes a
// day's movements in file-name order, so 2026-12-18-01-sbi.md comes before
// 2026-12-18-02-sbi.md, and both before 2026-12-18-sbi-01.md, which only its
// payee places. A payee spelled with a leading number (7-eleven) reads as one
// too.
var dayOrderNumber = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}-([0-9]+)-`)

// sameDayOrderIssues warns where file names the writer didn't number decide
// a day's order of a unit: one journal adds the unit and another takes it
// away, and one of them gives no number after its date or the same number
// as another. Which comes first then changes a moving-average or FIFO cost,
// or stops the calculation when a sale comes before the purchase it needs.
// Openings are carried in before the day's other movements whatever their
// names, so they take no part; drafts do, since they move the unit once
// posted. The warning looks across journals, so it never fails validation:
// a journal is valid or not on its own.
func sameDayOrderIssues(root string, loadJournals func() ([]book.Journal, error)) []book.Issue {
	loaded, err := loadJournals()
	if err != nil {
		// A journal that can't be read is reported on its own file.
		return nil
	}
	journals := append([]book.Journal(nil), loaded...)
	relativizeJournalPaths(journals, root)
	type day struct{ date, unit string }
	type moves struct{ adds, removes bool }
	days := map[day]map[string]*moves{}
	for _, j := range journals {
		if j.HasTag(book.TagOpeningBalance) {
			continue
		}
		for _, l := range j.Lines {
			if l.Unit == "" {
				continue
			}
			k := day{j.Date.Format("2006-01-02"), l.Unit}
			if days[k] == nil {
				days[k] = map[string]*moves{}
			}
			m := days[k][j.FilePath]
			if m == nil {
				m = &moves{}
				days[k][j.FilePath] = m
			}
			if l.Side == book.SideDebit {
				m.adds = true
			} else {
				m.removes = true
			}
		}
	}
	keys := make([]day, 0, len(days))
	for k := range days {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].date != keys[j].date {
			return keys[i].date < keys[j].date
		}
		return keys[i].unit < keys[j].unit
	})
	var issues []book.Issue
	for _, k := range keys {
		files := days[k]
		if len(files) < 2 {
			continue
		}
		adds, removes := false, false
		paths := make([]string, 0, len(files))
		for p, m := range files {
			adds = adds || m.adds
			removes = removes || m.removes
			paths = append(paths, p)
		}
		if !adds || !removes {
			continue
		}
		sort.Strings(paths)
		// The first journal that its number doesn't place: it has none, or
		// file-name order takes it after a number as large (2 after 10,
		// since names compare character by character).
		unplaced, previous := "", ""
		for i, p := range paths {
			n := dayOrderNumber.FindStringSubmatch(path.Base(p))
			if n == nil {
				unplaced = p
				break
			}
			number := strings.TrimLeft(n[1], "0")
			if i > 0 && !smallerNumber(previous, number) {
				unplaced = p
				break
			}
			previous = number
		}
		if unplaced == "" {
			continue
		}
		names := make([]string, len(paths))
		for i, p := range paths {
			names[i] = path.Base(p)
		}
		issues = append(issues, book.NewIssue("warning", unplaced, bookmsg.MsgInventorySameDayByName, map[string]any{"date": k.date, "unit": k.unit, "files": strings.Join(names, ", ")}))
	}
	return issues
}

// smallerNumber reports whether a is less than b, both runs of digits
// without leading zeros (so zero is "").
func smallerNumber(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}
