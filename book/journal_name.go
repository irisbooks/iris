package book

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// A journal file is named journals/YYYY-MM/YYYY-MM-DD-<slug>-NN.md: the
// entry's date, a slug from its payee in the payee's own script (or one the
// writer chose), and a two-digit number that keeps entries with the same date
// and slug apart. iris view, the cloud connector and the manual use this one
// form, so a book's names don't depend on which of them wrote the entry.
//
// The trailing number tells entries apart; it doesn't order them. A day's
// inventory movements are calculated in file-name order, so where that order
// matters (a sale and a purchase of one unit on one day) the writer puts a
// number after the date: 2026-12-18-01-sbi-01.md, 2026-12-18-02-sbi-02.md.
// iris never adds one; validate warns where names without one decide a day.

// maxJournalSlug keeps names short enough to read in a file list. It counts
// characters, so a slug in a three-byte script stays near 120 bytes, well
// inside a file system's 255-byte name limit.
const maxJournalSlug = 40

// JournalSlug turns text into a journal name's slug: letters, digits and
// combining marks from any script, lowercased, with each run of anything else
// made one hyphen, at most 40 characters. The slug is in composed form (NFC),
// the spelling keyboards type: a payee spelled in decomposed form, as Mac
// apps write names, gives the same slug, so the cloud and Windows never see
// two spellings of one name. Invisible format characters (zero-width spaces,
// direction overrides) are not letters, so they never reach a name. Text
// without a letter or digit gives "entry".
func JournalSlug(text string) string {
	var out []rune
	hyphen := false
	for _, r := range strings.ToLower(norm.NFC.String(text)) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) {
			hyphen = len(out) > 0
			continue
		}
		if hyphen {
			out = append(out, '-')
			hyphen = false
		}
		out = append(out, r)
		if len(out) >= maxJournalSlug {
			break
		}
	}
	slug := norm.NFC.String(strings.TrimRight(string(out), "-"))
	if slug == "" {
		return "entry"
	}
	return slug
}

// JournalFilePath is the path of the nth journal (from 1) dated date with
// slug: two digits up to 99, then as many as it takes.
func JournalFilePath(date time.Time, slug string, n int) string {
	return path.Join(CanonicalJournalDir(date), fmt.Sprintf("%s-%s-%02d.md", date.Format("2006-01-02"), slug, n))
}

// journalNameNumber is a name's trailing number in any form books hold:
// -NN, or -jNNN from earlier cloud writes, or -N from earlier iris view.
var journalNameNumber = regexp.MustCompile(`-j?[0-9]+$`)

// JournalNameSlug recovers the slug from a journal's file name, so an entry
// moved to another month's folder keeps its name: the date prefix and the
// trailing number go, and what remains becomes a slug.
func JournalNameSlug(name string) string {
	stem := strings.TrimSuffix(path.Base(name), ".md")
	if len(stem) > 11 && stem[10] == '-' {
		if _, err := time.Parse("2006-01-02", stem[:10]); err == nil {
			stem = stem[11:]
		}
	}
	return JournalSlug(journalNameNumber.ReplaceAllString(stem, ""))
}
