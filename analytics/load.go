package analytics

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/irisbooks/iris/book"
)

// ParseFiles interprets captured local files. Cloud inputs are reconstructed
// from typed DSQL projections and use the same compiler.
func ParseFiles(files map[string][]byte, revision string) (Book, error) {
	cfg, err := book.ParseConfigBytes(files[book.FileBook])
	if err != nil {
		return Book{}, err
	}
	chart, err := book.ParseChartBytes(files[book.FileChart])
	if err != nil {
		return Book{}, err
	}
	out := Book{Config: cfg, Chart: chart, Revision: revision}
	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		if strings.HasPrefix(path, book.DirAssets+"/") && strings.HasSuffix(path, ".md") {
			a, err := book.ParseAssetBytes(path, files[path], cfg.Scale)
			if err != nil {
				return Book{}, err
			}
			out.Assets = append(out.Assets, book.Asset{FilePath: path, Extra: a.Extra})
		}
		if strings.HasPrefix(path, book.DirJournals+"/") && strings.HasSuffix(path, ".md") {
			j, err := book.ParseJournalBytes(path, files[path], cfg.Scale, cfg.UnitTable())
			if err != nil {
				return Book{}, fmt.Errorf("%s: %w", path, err)
			}
			out.Journals = append(out.Journals, j)
		}
	}
	return out, nil
}

// ReadBook captures every current source record, not just the latest balance.
// Re-read the captured paths before returning so concurrent edits fail closed.
func ReadBook(root string) (Book, error) {
	raw, err := readAnalyticsFile(root, book.FileBook)
	if err != nil {
		return Book{}, err
	}
	doc, err := book.ParseDocument(book.FileBook, raw)
	if err != nil {
		return Book{}, err
	}
	if doc.HasViews() {
		return Book{}, fmt.Errorf("the book declares accounting views, which have comparison figures only (iris report --mode comparison)")
	}

	files := map[string][]byte{}
	total := int64(0)
	read := func(path string) error {
		raw, err := readAnalyticsFile(root, path)
		if err != nil {
			return err
		}
		total += int64(len(raw))
		if total > 512<<20 {
			return fmt.Errorf("analytics captured inputs exceed 512 MiB budget")
		}
		files[path] = raw
		return nil
	}
	for _, path := range []string{book.FileBook, book.FileChart} {
		if err := read(path); err != nil {
			return Book{}, err
		}
	}
	walkRecords := func(visit func(string) error) error {
		for _, dir := range []string{book.DirJournals, book.DirAssets} {
			base := filepath.Join(root, dir)
			err := filepath.WalkDir(base, func(path string, entry os.DirEntry, err error) error {
				// A book with no entries yet, such as a fresh clone, has
				// neither folder: empty directories don't sync.
				if os.IsNotExist(err) && path == base {
					return nil
				}
				if err != nil {
					return err
				}
				if entry.IsDir() || !strings.HasSuffix(path, ".md") {
					return nil
				}
				rel, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				return visit(filepath.ToSlash(rel))
			})
			if err != nil {
				return err
			}
		}
		return nil
	}
	if err := walkRecords(read); err != nil {
		return Book{}, err
	}
	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	digest := sha256.New()
	for _, path := range paths {
		again, err := readAnalyticsFile(root, path)
		if err != nil {
			return Book{}, err
		}
		if sha256.Sum256(again) != sha256.Sum256(files[path]) {
			return Book{}, fmt.Errorf("source changed during analytics capture: %s", path)
		}
		fmt.Fprintf(digest, "%s\x00%x\n", path, sha256.Sum256(again))
	}
	// Detect additions as well as edits/deletions during the capture.
	current := map[string]bool{}
	err = walkRecords(func(rel string) error {
		if _, ok := files[rel]; !ok {
			return fmt.Errorf("source added during analytics capture: %s", rel)
		}
		current[rel] = true
		return nil
	})
	if err != nil {
		return Book{}, err
	}
	if len(current)+2 != len(files) {
		return Book{}, fmt.Errorf("source removed during analytics capture")
	}
	return ParseFiles(files, fmt.Sprintf("%x", digest.Sum(nil)))
}

func readAnalyticsFile(root, path string) ([]byte, error) {
	limit := int64(book.MaxConfigBytes)
	if strings.HasPrefix(path, book.DirJournals+"/") {
		limit = int64(book.MaxJournalBytes)
	}
	f, err := os.Open(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("%s: analytics source exceeds regular-file/size bounds", path)
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("%s: analytics source exceeds size bounds", path)
	}
	return raw, nil
}
