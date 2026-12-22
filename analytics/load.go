package analytics

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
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
func ReadBook(root string) (Book, error) {
	snapshot, err := book.ReadSnapshot(root, book.DirJournals, book.DirAssets)
	if err != nil {
		return Book{}, err
	}
	raw, err := snapshot.Read(book.FileBook)
	if err != nil {
		return Book{}, err
	}
	doc, err := booktext.ParseDocument(book.FileBook, raw)
	if err != nil {
		return Book{}, err
	}
	if doc.HasViews() {
		return Book{}, fmt.Errorf("the book declares accounting views, which have comparison figures only (iris report --mode comparison)")
	}
	if _, err := snapshot.Read(book.FileChart); err != nil {
		return Book{}, err
	}
	if err := snapshot.Err(); err != nil {
		return Book{}, err
	}
	if err := snapshot.Verify(); err != nil {
		return Book{}, err
	}
	files := snapshot.Files()
	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	digest := sha256.New()
	for _, path := range paths {
		fmt.Fprintf(digest, "%s\x00%x\n", path, sha256.Sum256(files[path]))
	}
	return ParseFiles(files, fmt.Sprintf("%x", digest.Sum(nil)))
}
