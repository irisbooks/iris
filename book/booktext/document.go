// Package booktext reads and writes a book file as text: its canonical form,
// its frontmatter, its YAML tree and accounting views, and edits that keep
// what they don't change. It knows no record types; package book reads those
// from it, and package bookedit writes them into it.
package booktext

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"math/big"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// The two places in a book that change how a document reads: ConfigFile
// declares the book's views, and files under JournalsDir may be larger.
const (
	ConfigFile  = "config/book.yaml"
	JournalsDir = "journals"
)

// Document retains the unresolved YAML and shared Markdown. Effective records
// are read projections; edits always address this source document explicitly.
type Document struct {
	Path     string
	text     []byte // canonical
	root     *yaml.Node
	body     []byte
	markdown bool
	book     bool
	hash     string
}

// View is one named payload of a document. Default is set only where the
// document says it, in book.yaml's declarations.
type View struct {
	Name    string
	Default *bool
	Payload *yaml.Node
}

// ViewSet is the book's declaration set. Empty names represent the implicit
// single view; the shared root is not an extra view in a named book.
type ViewSet struct {
	Names   []string
	Default string
}

type ViewConflictPolicy string

const (
	ViewConflictsError     ViewConflictPolicy = "error"
	ViewConflictsFirstWins ViewConflictPolicy = "first-wins"
)

var viewName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// ParseDocument accepts a book-relative path and preserves unresolved source data.
func ParseDocument(path string, content []byte) (*Document, error) {
	limit := MaxConfigBytes
	if strings.HasPrefix(filepath.ToSlash(path), JournalsDir+"/") {
		limit = MaxJournalBytes
	}
	if len(content) > limit {
		return nil, fmt.Errorf("%s: document exceeds %d bytes", path, limit)
	}
	d := &Document{Path: path, markdown: strings.HasSuffix(path, ".md"), book: filepath.ToSlash(path) == ConfigFile}
	canonical := Canonicalize(content)
	d.text = canonical
	d.hash = fmt.Sprintf("%x", sha256.Sum256(canonical))
	fm := canonical
	var err error
	if d.markdown {
		fm, d.body, err = SplitFrontmatter(canonical)
		if err != nil {
			return nil, &ParseError{Path: path, Err: err}
		}
	}
	var node yaml.Node
	if err := yaml.Unmarshal(fm, &node); err != nil {
		return nil, &ParseError{Path: path, Err: err}
	}
	if len(node.Content) != 1 || node.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: root must be a mapping", path)
	}
	d.root = node.Content[0]
	work := 0
	if err := checkDocumentNode(d.root, 0, &work); err != nil {
		return nil, &ParseError{Path: path, Err: err}
	}
	if _, err := d.Views(); err != nil {
		return nil, err
	}
	return d, nil
}

func mergeNodes(base, patch *yaml.Node) *yaml.Node {
	if base == nil || base.Kind != yaml.MappingNode || patch.Kind != yaml.MappingNode {
		return CloneNode(patch)
	}
	out := CloneNode(base)
	positions := map[string]int{}
	for i := 0; i < len(out.Content); i += 2 {
		positions[out.Content[i].Value] = i
	}
	for i := 0; i < len(patch.Content); i += 2 {
		key, value := patch.Content[i], patch.Content[i+1]
		if j, ok := positions[key.Value]; ok {
			out.Content[j+1] = mergeNodes(out.Content[j+1], value)
		} else {
			positions[key.Value] = len(out.Content)
			out.Content = append(out.Content, CloneNode(key), CloneNode(value))
		}
	}
	return out
}

// Views returns the document's named payloads, in the order it lists them.
// Each payload is a copy.
func (d *Document) Views() ([]View, error) {
	n := MappingValue(d.root, "views")
	if n == nil {
		return nil, nil
	}
	nodes := []*yaml.Node{n}
	if n.Kind == yaml.SequenceNode {
		nodes = n.Content
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("%s: views must not be empty", d.Path)
	}
	seen := map[string]bool{}
	var out []View
	for _, n := range nodes {
		if n.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("%s: line %d: view entry must be a mapping", d.Path, n.Line)
		}
		selector := MappingValue(n, "view")
		if selector == nil || selector.Tag != "!!str" || !viewName.MatchString(selector.Value) {
			return nil, fmt.Errorf("%s: view selector must match %s", d.Path, viewName)
		}
		if seen[selector.Value] {
			return nil, fmt.Errorf("%s: duplicate view %q", d.Path, selector.Value)
		}
		seen[selector.Value] = true
		if MappingValue(n, "views") != nil {
			return nil, fmt.Errorf("%s: view %s: recursive views are unsupported", d.Path, selector.Value)
		}
		e := View{Name: selector.Value, Payload: withoutKeys(n, "view", "default")}
		if def := MappingValue(n, "default"); def != nil {
			if !d.book || def.Tag != "!!bool" {
				return nil, fmt.Errorf("%s: view %s: default is boolean book declaration metadata", d.Path, e.Name)
			}
			var value bool
			if err := def.Decode(&value); err != nil {
				return nil, err
			}
			e.Default = &value
		}
		out = append(out, e)
	}
	return out, nil
}

func (d *Document) BookViews() (ViewSet, error) {
	if !d.book {
		return ViewSet{}, fmt.Errorf("%s: not book configuration", d.Path)
	}
	entries, err := d.Views()
	if err != nil {
		return ViewSet{}, err
	}
	if len(entries) == 0 {
		return ViewSet{Names: []string{""}}, nil
	}
	set := ViewSet{}
	defaults := 0
	for _, e := range entries {
		set.Names = append(set.Names, e.Name)
		if e.Default != nil && *e.Default {
			set.Default = e.Name
			defaults++
		}
	}
	if len(entries) == 1 {
		set.Default = entries[0].Name
	} else if defaults != 1 {
		return ViewSet{}, fmt.Errorf("%s: multiple views require exactly one default", d.Path)
	}
	sort.Strings(set.Names)
	return set, nil
}

func (s ViewSet) Select(name string) (string, error) {
	if name == "" {
		name = s.Default
	}
	for _, n := range s.Names {
		if n == name {
			return name, nil
		}
	}
	return "", fmt.Errorf("unknown accounting view %q", name)
}

// SelectViews preserves requested priority order. Only an omitted selection
// uses the book default; explicit selections do not inherit its payload.
func (s ViewSet) SelectViews(names []string) ([]string, error) {
	if len(names) == 0 {
		names = []string{s.Default}
	}
	selected := make([]string, 0, len(names))
	seen := map[string]bool{}
	for _, name := range names {
		if name == "" && s.Default != "" {
			return nil, fmt.Errorf("view selector must not be empty")
		}
		if _, err := s.Select(name); err != nil {
			return nil, err
		}
		if seen[name] {
			return nil, fmt.Errorf("duplicate selected view %q", name)
		}
		seen[name] = true
		selected = append(selected, name)
	}
	return selected, nil
}

func (d *Document) Hash() string { return d.hash }

func (d *Document) HasViews() bool { return MappingValue(d.root, "views") != nil }

// ReferencedViews lists explicit payload selectors, without interpreting the
// shared root as another ledger or reading the Book's default.
func (d *Document) ReferencedViews() ([]string, error) {
	entries, err := d.Views()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	sort.Strings(names)
	return names, nil
}

// BaseBytes returns the shared template, including its partial/nullable fields.
func (d *Document) BaseBytes() ([]byte, error) { return d.render(withoutKeys(d.root, "views"), d.body) }

func (d *Document) Resolve(set ViewSet, name string) ([]byte, error) {
	name, err := set.Select(name)
	if err != nil {
		return nil, err
	}
	return d.ResolveViews(set, []string{name}, ViewConflictsError)
}

// ResolveViews composes explicit payloads before applying the shared root.
// Maps merge recursively; arrays and nulls are atomic overrides. The root
// provides fallback values and never participates in view conflict detection.
func (d *Document) ResolveViews(set ViewSet, names []string, conflicts ViewConflictPolicy) ([]byte, error) {
	names, err := set.SelectViews(names)
	if err != nil {
		return nil, err
	}
	if conflicts == "" {
		conflicts = ViewConflictsError
	}
	if conflicts != ViewConflictsError && conflicts != ViewConflictsFirstWins {
		return nil, fmt.Errorf("unsupported view conflict policy %q; use error or first-wins", conflicts)
	}
	entries, err := d.Views()
	if err != nil {
		return nil, err
	}
	payloads := map[string]*yaml.Node{}
	for _, e := range entries {
		if _, err := set.Select(e.Name); err != nil {
			return nil, fmt.Errorf("%s: %w", d.Path, err)
		}
		payloads[e.Name] = e.Payload
	}
	patch := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i, name := range names {
		payload := payloads[name]
		if payload == nil {
			continue
		}
		if conflicts == ViewConflictsError {
			for _, earlier := range names[:i] {
				if path, conflict := conflictingViewPath(payloads[earlier], payload, ""); conflict {
					return nil, fmt.Errorf("%s: conflicting views %q and %q at %s", d.Path, earlier, name, path)
				}
			}
		}
		// Earlier explicit values take precedence; later views can fill fields
		// they omitted. Merge the root only after composing all payloads.
		patch = mergeNodes(payload, patch)
	}
	return d.render(mergeNodes(withoutKeys(d.root, "views"), patch), d.body)
}

func conflictingViewPath(a, b *yaml.Node, path string) (string, bool) {
	if a == nil || b == nil {
		return "", false
	}
	if a.Kind == yaml.MappingNode && b.Kind == yaml.MappingNode {
		for i := 0; i < len(b.Content); i += 2 {
			key := b.Content[i].Value
			next := key
			if path != "" {
				next = path + "." + key
			}
			if conflictPath, conflict := conflictingViewPath(MappingValue(a, key), b.Content[i+1], next); conflict {
				return conflictPath, true
			}
		}
		return "", false
	}
	return path, !sameValue(a, b)
}

// Compare YAML values without comments, formatting or map order. Numeric
// equality stays exact, including amounts beyond float64's integer precision.
func sameValue(a, b *yaml.Node) bool {
	if a.Kind != b.Kind {
		return false
	}
	aTag, bTag := a.ShortTag(), b.ShortTag()
	if aTag == bTag && a.Value == b.Value && len(a.Content) == 0 && len(b.Content) == 0 {
		return true
	}
	if a.Kind == yaml.MappingNode {
		if len(a.Content) != len(b.Content) {
			return false
		}
		for i := 0; i < len(a.Content); i += 2 {
			other := MappingValue(b, a.Content[i].Value)
			if other == nil || !sameValue(a.Content[i+1], other) {
				return false
			}
		}
		return true
	}
	if a.Kind == yaml.SequenceNode {
		if len(a.Content) != len(b.Content) {
			return false
		}
		for i := range a.Content {
			if !sameValue(a.Content[i], b.Content[i]) {
				return false
			}
		}
		return true
	}
	if (aTag == "!!int" || aTag == "!!float") && (bTag == "!!int" || bTag == "!!float") {
		number := func(n *yaml.Node) (*big.Rat, bool) {
			value := strings.ReplaceAll(n.Value, "_", "")
			if n.ShortTag() == "!!int" {
				integer, ok := new(big.Int).SetString(value, 0)
				if !ok {
					return nil, false
				}
				return new(big.Rat).SetInt(integer), true
			}
			return new(big.Rat).SetString(value)
		}
		left, leftOK := number(a)
		right, rightOK := number(b)
		if leftOK && rightOK {
			return left.Cmp(right) == 0
		}
	}
	if aTag != bTag {
		return false
	}
	if aTag == "!!null" {
		return true
	}
	if aTag == "!!bool" {
		return strings.EqualFold(a.Value, b.Value)
	}
	return a.Value == b.Value
}

// Bytes returns the document's text in its canonical form: as it was read, or
// as an edit wrote it.
func (d *Document) Bytes() []byte { return bytes.Clone(d.text) }

// Root returns a copy of the document's YAML mapping.
func (d *Document) Root() *yaml.Node { return CloneNode(d.root) }

func (d *Document) render(root *yaml.Node, body []byte) ([]byte, error) {
	// A block that yaml.v3 wouldn't write back as it was read (leading line
	// breaks, a tab first) is written double-quoted. The copy keeps d's own
	// tree as it was read.
	root = CloneNode(root)
	quoteUnreadableText(root)
	var out bytes.Buffer
	if d.markdown {
		out.WriteString("---\n")
	}
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	if d.markdown {
		out.WriteString("---\n")
		out.Write(body)
	}
	return Canonicalize(out.Bytes()), nil
}
