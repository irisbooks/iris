package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/internal/bykey"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/lifecycle"
)

func loadBookContext(root, task, record string, views []string) (overlay.Context, error) {
	input := overlay.ContextInput{Task: task, Revisions: map[string]string{}}
	read := func(rel string) (*booktext.Document, error) {
		p, err := book.SafeJoin(root, rel)
		if err != nil {
			return nil, err
		}
		raw, err := book.ReadFileUpTo(p, booktext.MaxJournalBytes)
		if err != nil {
			return nil, err
		}
		input.Revisions[rel] = book.HashBytes(raw)
		return booktext.ParseDocument(rel, raw)
	}
	config, err := read(book.FileBook)
	if err != nil {
		return overlay.Context{}, err
	}
	set, err := config.BookViews()
	if err != nil {
		return overlay.Context{}, err
	}
	names, err := set.SelectViews(views)
	if err != nil {
		return overlay.Context{}, err
	}
	input.Views = names
	raw, err := config.ResolveViews(set, names, booktext.ViewConflictsError)
	if err != nil {
		return overlay.Context{}, err
	}
	input.Config, err = book.ParseConfigBytes(raw)
	if err != nil {
		return overlay.Context{}, err
	}
	dependencies, err := lifecycle.StoreHashes(root)
	if err != nil {
		return overlay.Context{}, err
	}
	for path, hash := range dependencies {
		input.Revisions[path] = hash
	}
	input.Overlay, input.Issues = resolveBookOverlay(root, input.Config, nil)
	if task != "" || record != "" {
		chart, err := read(book.FileChart)
		if err != nil {
			return overlay.Context{}, err
		}
		raw, err := chart.ResolveViews(set, names, booktext.ViewConflictsError)
		if err != nil {
			return overlay.Context{}, err
		}
		parsed, err := book.ParseChartBytes(raw)
		if err != nil {
			input.Issues = append(input.Issues, book.Issue{Severity: "error", MsgCode: "chart.invalid", Message: err.Error()})
		} else {
			input.Chart = &parsed
		}
	}
	input.Available, err = bookOverlaySource(root).Available()
	if err != nil {
		input.Issues = append(input.Issues, book.Issue{Severity: "error", MsgCode: "overlay.snapshot-invalid", Message: err.Error()})
	}
	if record != "" {
		record = filepath.ToSlash(record)
		assetRecord := strings.HasPrefix(record, book.DirAssets+"/")
		journalRecord := strings.HasPrefix(record, book.DirJournals+"/")
		if (!assetRecord && !journalRecord) || !strings.HasSuffix(record, ".md") {
			return overlay.Context{}, fmt.Errorf("context supports records under assets/ or journals/")
		}
		doc, err := read(record)
		if err != nil {
			return overlay.Context{}, err
		}
		raw, err := doc.ResolveViews(set, names, booktext.ViewConflictsError)
		if err != nil {
			return overlay.Context{}, err
		}
		if assetRecord {
			asset, err := book.ParseAssetBytes(record, raw, input.Config.Scale)
			if err != nil {
				input.Issues = append(input.Issues, book.Issue{Severity: "error", MsgCode: "record.invalid", Message: err.Error()})
			} else {
				input.Asset = &asset
			}
		} else {
			journal, err := book.ParseJournalBytes(record, raw, input.Config.Scale, input.Config.UnitTable())
			if err != nil {
				input.Issues = append(input.Issues, book.Issue{Severity: "error", MsgCode: "record.invalid", Message: err.Error()})
			} else {
				input.Journal = &journal
			}
		}
	}
	// Recheck the source revisions so a response never combines two file versions.
	for rel, hash := range bykey.All(input.Revisions) {
		raw, err := book.ReadFileUpTo(filepath.Join(root, filepath.FromSlash(rel)), booktext.MaxJournalBytes)
		if err != nil {
			return overlay.Context{}, err
		}
		actual := book.HashBytes(raw)
		if book.IsBinaryPath(rel) {
			actual = book.HashRawBytes(raw)
		}
		if actual != hash {
			return overlay.Context{}, fmt.Errorf("%s changed while reading context; retry", rel)
		}
	}
	return overlay.BuildContext(input), nil
}
