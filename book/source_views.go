package book

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book/booktext"
)

const MaxSourceViews = 16

// TransportConfig cannot be passed to a normal config serializer. Sync needs
// identity/locale/lock state, not an effective accounting policy to write back.
type TransportConfig struct {
	BookID   string
	Language string
	Archived bool
}

func ReadTransportConfig(root string) (TransportConfig, error) {
	file, err := os.Open(filepath.Join(root, FileBook))
	if err != nil {
		return TransportConfig{}, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, booktext.MaxConfigBytes+1))
	if err != nil {
		return TransportConfig{}, err
	}
	return ParseTransportConfigBytes(raw)
}

func ParseTransportConfigBytes(raw []byte) (TransportConfig, error) {
	named, err := HasAccountingViews(FileBook, raw)
	if err != nil {
		return TransportConfig{}, err
	}
	if !named {
		cfg, err := ParseConfigBytes(raw)
		return TransportConfig{BookID: cfg.BookID, Language: cfg.Language, Archived: cfg.IsArchive()}, err
	}
	doc, err := booktext.ParseDocument(FileBook, raw)
	if err != nil {
		return TransportConfig{}, err
	}
	set, err := doc.BookViews()
	if err != nil {
		return TransportConfig{}, err
	}
	if len(set.Names) > MaxSourceViews {
		return TransportConfig{}, fmt.Errorf("transport supports at most %d declared views", MaxSourceViews)
	}
	base, err := doc.BaseBytes()
	if err != nil {
		return TransportConfig{}, err
	}
	cfg, err := ParseConfigBytes(base)
	if err != nil {
		return TransportConfig{}, err
	}
	info := TransportConfig{BookID: cfg.BookID, Language: cfg.Language, Archived: cfg.IsArchive()}
	for _, name := range set.Names {
		resolved, err := doc.Resolve(set, name)
		if err != nil {
			return info, err
		}
		view, err := ParseConfigBytes(resolved)
		if err != nil {
			return info, err
		}
		if info.BookID == "" {
			info.BookID = view.BookID
		}
		if view.BookID != info.BookID {
			return info, fmt.Errorf("views must share the source Book identity")
		}
		info.Archived = info.Archived || view.IsArchive()
		if info.Language == "" && name == set.Default {
			info.Language = view.Language
		}
	}
	return info, nil
}

// HasAccountingViews inspects source before a reduced typed writer replaces it.
// It recognizes a reserved views key even when supplied through a YAML merge.
// This is a bounded presence check, not resolution or acceptance of a view.
func HasAccountingViews(path string, content []byte) (bool, error) {
	limit := booktext.MaxConfigBytes
	if strings.HasPrefix(path, DirJournals+"/") {
		limit = booktext.MaxJournalBytes
	}
	if len(content) > limit {
		return false, &booktext.ParseError{Path: path, Err: fmt.Errorf("document exceeds %d bytes", limit)}
	}
	if strings.HasSuffix(path, ".md") {
		var err error
		content, _, err = booktext.SplitFrontmatter(booktext.Canonicalize(content))
		if err != nil {
			return false, &booktext.ParseError{Path: path, Err: err}
		}
	}
	var node yaml.Node
	if err := yaml.Unmarshal(content, &node); err != nil {
		return false, &booktext.ParseError{Path: path, Err: err}
	}
	return hasAccountingViewNode(&node)
}

func hasAccountingViewNode(node *yaml.Node) (bool, error) {
	var source struct {
		Views yaml.Node `yaml:"views"`
	}
	if err := node.Decode(&source); err != nil {
		return false, err
	}
	return source.Views.Kind != 0, nil
}

func rejectAccountingViewNode(node *yaml.Node, label string) error {
	views, err := hasAccountingViewNode(node)
	if err != nil {
		return err
	}
	if views {
		return fmt.Errorf("resolve accounting views before decoding %s", label)
	}
	return nil
}
