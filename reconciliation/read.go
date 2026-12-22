// Package reconciliation captures local assertion inputs. The accounting
// check itself is pure and shared with other hosts through accounting.
package reconciliation

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"sort"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
)

type Report struct {
	BookID     string                              `json:"bookId"`
	FiscalYear int                                 `json:"fiscalYear"`
	Revision   string                              `json:"revision"`
	Source     string                              `json:"source"`
	OK         bool                                `json:"ok"`
	Results    []accounting.BalanceAssertionResult `json:"results"`
}

// ReadBook checks the captured files again before returning. It neither
// installs/loads policy definitions nor writes a reconciliation journal.
func ReadBook(root string) (Report, error) {
	snapshot, err := book.ReadSnapshot(root, book.DirJournals)
	if err != nil {
		return Report{}, err
	}
	config, err := snapshot.Read(book.FileBook)
	if err != nil {
		return Report{}, err
	}
	cfg, err := book.ParseConfigBytes(config)
	if err != nil {
		return Report{}, err
	}
	raw, err := snapshot.Read(book.FileChart)
	if err != nil {
		return Report{}, err
	}
	chartSource, err := book.ParseChartBytes(raw)
	if err != nil {
		return Report{}, err
	}
	if chartSource.SchemaVersion != book.SchemaVersion {
		return Report{}, fmt.Errorf("balance assertions require a supported chart schema")
	}
	if problems := accounting.ValidateChart(chartSource); len(problems) > 0 {
		return Report{}, problems[0]
	}
	chart, err := accounting.NewChart(chartSource)
	if err != nil {
		return Report{}, err
	}
	// A book without the file has recorded no observations: nothing to
	// check, like an empty list. Its absence still enters the revision.
	assertions := book.BalanceAssertions{SchemaVersion: 1}
	raw, err = snapshot.Read(book.FileBalanceAssertions)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return Report{}, err
	default:
		if assertions, err = book.ParseBalanceAssertionsBytes(raw); err != nil {
			return Report{}, err
		}
	}
	journals := []book.Journal{}
	for _, record := range snapshot.Records(book.DirJournals) {
		if record.Err != nil {
			return Report{}, record.Err
		}
		journal, err := book.ParseJournalBytes(record.Path, record.Raw, cfg.Scale, cfg.UnitTable())
		if err != nil {
			return Report{}, err
		}
		journals = append(journals, journal)
	}
	evidence := map[string]string{}
	for _, assertion := range assertions.Assertions {
		path := assertion.Evidence.Path
		switch raw, err := snapshot.Read(path); {
		case errors.Is(err, fs.ErrNotExist):
			evidence[path] = ""
		case err != nil:
			return Report{}, err
		default:
			evidence[path] = book.ContentSha(path, raw)
		}
	}
	results, err := accounting.CheckBalanceAssertions(cfg, chart, journals, assertions, evidence)
	if err != nil {
		return Report{}, err
	}
	if err := snapshot.Verify(); err != nil {
		return Report{}, err
	}
	files := snapshot.Files()
	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	digest := sha256.New()
	for _, path := range paths {
		if files[path] == nil {
			fmt.Fprintf(digest, "%s\x00missing\n", path)
			continue
		}
		fmt.Fprintf(digest, "%s\x00%s\n", path, book.ContentSha(path, files[path]))
	}
	out := Report{BookID: cfg.BookID, FiscalYear: cfg.FiscalYear, Revision: fmt.Sprintf("%x", digest.Sum(nil)), Source: "local-files", OK: true, Results: results}
	for _, result := range results {
		out.OK = out.OK && result.OK
	}
	return out, nil
}
