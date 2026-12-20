// Package reconciliation captures local assertion inputs. The accounting
// check itself is pure and shared with other hosts through accounting.
package reconciliation

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"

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
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Report{}, err
	}
	defer dir.Close()
	files := map[string]string{}
	var total int64
	read := func(rel string, limit int64) ([]byte, error) {
		before, err := dir.Stat(rel)
		if err != nil {
			return nil, err
		}
		if !before.Mode().IsRegular() || before.Size() > limit {
			return nil, fmt.Errorf("%s exceeds regular-file/size limits", rel)
		}
		file, err := dir.Open(rel)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > limit {
			return nil, fmt.Errorf("%s exceeds regular-file/size limits", rel)
		}
		raw, err := io.ReadAll(io.LimitReader(file, limit+1))
		if err != nil {
			return nil, err
		}
		if int64(len(raw)) > limit {
			return nil, fmt.Errorf("%s exceeds size limits", rel)
		}
		return raw, nil
	}
	capture := func(rel string, limit int64) ([]byte, error) {
		raw, err := read(rel, limit)
		if err != nil {
			return nil, err
		}
		total += int64(len(raw))
		if total > 128<<20 {
			return nil, fmt.Errorf("assertion inputs exceed 128 MiB")
		}
		files[rel] = book.ContentSha(rel, raw)
		return raw, nil
	}
	config, err := capture(book.FileBook, book.MaxConfigBytes)
	if err != nil {
		return Report{}, err
	}
	cfg, err := book.ParseConfigBytes(config)
	if err != nil {
		return Report{}, err
	}
	raw, err := capture(book.FileChart, book.MaxConfigBytes)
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
	raw, err = capture(book.FileBalanceAssertions, book.MaxConfigBytes)
	switch {
	case os.IsNotExist(err):
		files[book.FileBalanceAssertions] = ""
	case err != nil:
		return Report{}, err
	default:
		if assertions, err = book.ParseBalanceAssertionsBytes(raw); err != nil {
			return Report{}, err
		}
	}
	walk := func(visit func(string) error) error {
		count := 0
		return fs.WalkDir(dir.FS(), book.DirJournals, func(path string, entry fs.DirEntry, err error) error {
			if os.IsNotExist(err) && path == book.DirJournals {
				return nil
			}
			if err != nil {
				return err
			}
			if entry.Type()&os.ModeSymlink != 0 || path == book.DirJournals && !entry.IsDir() {
				return fmt.Errorf("journal input must use real directories and files: %s", path)
			}
			if entry.IsDir() {
				if path != book.DirJournals && book.IsLocalNoise(entry.Name()) {
					return fs.SkipDir
				}
				return nil
			}
			if !book.IsSyncable(path) {
				return nil
			}
			count++
			if count > 10000 {
				return fmt.Errorf("assertion inputs exceed 10000 journals")
			}
			return visit(path)
		})
	}
	journals := []book.Journal{}
	lineCount := 0
	if err := walk(func(path string) error {
		raw, err := capture(path, book.MaxJournalBytes)
		if err != nil {
			return err
		}
		journal, err := book.ParseJournalBytes(path, raw, cfg.Scale, cfg.UnitTable())
		if err != nil {
			return err
		}
		lineCount += len(journal.Lines)
		if lineCount > 1000000 {
			return fmt.Errorf("assertion inputs exceed 1000000 lines")
		}
		journals = append(journals, journal)
		return nil
	}); err != nil {
		return Report{}, err
	}
	evidence := map[string]string{}
	for _, assertion := range assertions.Assertions {
		path := assertion.Evidence.Path
		if _, seen := files[path]; seen {
			continue
		}
		if _, err := capture(path, 16<<20); err != nil {
			if !os.IsNotExist(err) {
				return Report{}, err
			}
			files[path] = ""
		}
		evidence[path] = files[path]
	}
	results, err := accounting.CheckBalanceAssertions(cfg, chart, journals, assertions, evidence)
	if err != nil {
		return Report{}, err
	}
	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	digest := sha256.New()
	for _, path := range paths {
		limit := int64(book.MaxConfigBytes)
		if strings.HasPrefix(path, book.DirRaw+"/") {
			limit = 16 << 20
		} else if strings.HasPrefix(path, book.DirJournals+"/") {
			limit = book.MaxJournalBytes
		}
		again, err := read(path, limit)
		if files[path] == "" && os.IsNotExist(err) {
			fmt.Fprintf(digest, "%s\x00missing\n", path)
			continue
		}
		if err != nil || book.ContentSha(path, again) != files[path] {
			return Report{}, fmt.Errorf("assertion input changed during capture: %s", path)
		}
		fmt.Fprintf(digest, "%s\x00%s\n", path, files[path])
	}
	if err := walk(func(path string) error {
		if _, seen := files[path]; !seen {
			return fmt.Errorf("assertion journal added during capture: %s", path)
		}
		return nil
	}); err != nil {
		return Report{}, err
	}
	out := Report{BookID: cfg.BookID, FiscalYear: cfg.FiscalYear, Revision: fmt.Sprintf("%x", digest.Sum(nil)), Source: "local-files", OK: true, Results: results}
	for _, result := range results {
		out.OK = out.OK && result.OK
	}
	return out, nil
}
