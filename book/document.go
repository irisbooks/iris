package book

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

// Document retains the unresolved YAML and shared Markdown. Effective records
// are read projections; edits always address this source document explicitly.
type Document struct {
	Path     string
	root     *yaml.Node
	body     []byte
	markdown bool
	book     bool
	hash     string
}

type viewEntry struct {
	name         string
	defaultValue *bool
	payload      *yaml.Node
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
	if strings.HasPrefix(filepath.ToSlash(path), DirJournals+"/") {
		limit = MaxJournalBytes
	}
	if len(content) > limit {
		return nil, fmt.Errorf("%s: document exceeds %d bytes", path, limit)
	}
	d := &Document{Path: path, markdown: strings.HasSuffix(path, ".md"), book: filepath.ToSlash(path) == FileBook}
	canonical := Canonicalize(content)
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
	if _, err := d.entries(); err != nil {
		return nil, err
	}
	return d, nil
}

func checkDocumentNode(n *yaml.Node, depth int, work *int) error {
	(*work)++
	if depth > 64 || *work > 100000 {
		return fmt.Errorf("YAML structure exceeds document limits")
	}
	if n.Kind == yaml.AliasNode {
		return fmt.Errorf("line %d: YAML aliases are unsupported", n.Line)
	}
	if n.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if key.Tag != "!!str" || key.Value == "<<" {
				return fmt.Errorf("line %d: mapping keys must be strings; merge keys are unsupported", key.Line)
			}
			if seen[key.Value] {
				return fmt.Errorf("line %d: duplicate key %q", key.Line, key.Value)
			}
			seen[key.Value] = true
		}
	}
	for _, c := range n.Content {
		if err := checkDocumentNode(c, depth+1, work); err != nil {
			return err
		}
	}
	return nil
}

// rejectYAMLReferences refuses aliases and merge keys in a parsed source
// before any struct decode. Each yaml.v3 Node.Decode starts with fresh alias
// counters, so an anchored megabyte scalar referenced thousands of times
// would otherwise be re-scanned on every reference.
func rejectYAMLReferences(source *yaml.Node) error {
	root := unwrapDoc(source)
	if root == nil {
		return nil
	}
	work := 0
	return checkDocumentNode(root, 0, &work)
}

// rejectYAMLAliases refuses aliases and merge keys anywhere in a journal's
// frontmatter. Each yaml.v3 Node.Decode starts with fresh alias counters and
// the extension-number pass follows every reference, so one anchored
// megabyte scalar referenced thousands of times would be re-scanned on each
// use. Journals are written by people and LLMs; repeating a value is cheap.
func rejectYAMLAliases(n *yaml.Node) error {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.AliasNode {
		return fmt.Errorf("line %d: YAML aliases (*name) are not supported; write the value out in full", n.Line)
	}
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if key := n.Content[i]; key.Kind == yaml.ScalarNode && key.Tag == "!!merge" {
				return fmt.Errorf("line %d: YAML merge keys (<<) are not supported; write the keys out in full", key.Line)
			}
		}
	}
	for _, c := range n.Content {
		if err := rejectYAMLAliases(c); err != nil {
			return err
		}
	}
	return nil
}

func mappingValue(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func cloneNode(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	out := *n
	out.Content = make([]*yaml.Node, len(n.Content))
	for i, c := range n.Content {
		out.Content[i] = cloneNode(c)
	}
	return &out
}

func withoutKeys(n *yaml.Node, keys ...string) *yaml.Node {
	copy := *n
	out := &copy
	out.Content = nil
	for i := 0; i < len(n.Content); i += 2 {
		skip := false
		for _, key := range keys {
			if n.Content[i].Value == key {
				skip = true
			}
		}
		if !skip {
			out.Content = append(out.Content, cloneNode(n.Content[i]), cloneNode(n.Content[i+1]))
		}
	}
	return out
}

func mergeNodes(base, patch *yaml.Node) *yaml.Node {
	if base == nil || base.Kind != yaml.MappingNode || patch.Kind != yaml.MappingNode {
		return cloneNode(patch)
	}
	out := cloneNode(base)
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
			out.Content = append(out.Content, cloneNode(key), cloneNode(value))
		}
	}
	return out
}

func (d *Document) entries() ([]viewEntry, error) {
	n := mappingValue(d.root, "views")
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
	var out []viewEntry
	for _, n := range nodes {
		if n.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("%s: line %d: view entry must be a mapping", d.Path, n.Line)
		}
		selector := mappingValue(n, "view")
		if selector == nil || selector.Tag != "!!str" || !viewName.MatchString(selector.Value) {
			return nil, fmt.Errorf("%s: view selector must match %s", d.Path, viewName)
		}
		if seen[selector.Value] {
			return nil, fmt.Errorf("%s: duplicate view %q", d.Path, selector.Value)
		}
		seen[selector.Value] = true
		if mappingValue(n, "views") != nil {
			return nil, fmt.Errorf("%s: view %s: recursive views are unsupported", d.Path, selector.Value)
		}
		e := viewEntry{name: selector.Value, payload: withoutKeys(n, "view", "default")}
		if def := mappingValue(n, "default"); def != nil {
			if !d.book || def.Tag != "!!bool" {
				return nil, fmt.Errorf("%s: view %s: default is boolean book declaration metadata", d.Path, e.name)
			}
			var value bool
			if err := def.Decode(&value); err != nil {
				return nil, err
			}
			e.defaultValue = &value
		}
		out = append(out, e)
	}
	return out, nil
}

func (d *Document) BookViews() (ViewSet, error) {
	if !d.book {
		return ViewSet{}, fmt.Errorf("%s: not book configuration", d.Path)
	}
	entries, err := d.entries()
	if err != nil {
		return ViewSet{}, err
	}
	if len(entries) == 0 {
		return ViewSet{Names: []string{""}}, nil
	}
	set := ViewSet{}
	defaults := 0
	for _, e := range entries {
		set.Names = append(set.Names, e.name)
		if e.defaultValue != nil && *e.defaultValue {
			set.Default = e.name
			defaults++
		}
	}
	if len(entries) == 1 {
		set.Default = entries[0].name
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

func (d *Document) HasViews() bool { return mappingValue(d.root, "views") != nil }

// ReferencedViews lists explicit payload selectors, without interpreting the
// shared root as another ledger or reading the Book's default.
func (d *Document) ReferencedViews() ([]string, error) {
	entries, err := d.entries()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.name)
	}
	sort.Strings(names)
	return names, nil
}

// BaseBytes returns the shared template, including its partial/nullable fields.
func (d *Document) BaseBytes() ([]byte, error) { return d.render(withoutKeys(d.root, "views")) }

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
	entries, err := d.entries()
	if err != nil {
		return nil, err
	}
	payloads := map[string]*yaml.Node{}
	for _, e := range entries {
		if _, err := set.Select(e.name); err != nil {
			return nil, fmt.Errorf("%s: %w", d.Path, err)
		}
		payloads[e.name] = e.payload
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
	return d.render(mergeNodes(withoutKeys(d.root, "views"), patch))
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
			if conflictPath, conflict := conflictingViewPath(mappingValue(a, key), b.Content[i+1], next); conflict {
				return conflictPath, true
			}
		}
		return "", false
	}
	return path, !sameViewValue(a, b)
}

// Compare YAML values without comments, formatting or map order. Numeric
// equality stays exact, including amounts beyond float64's integer precision.
func sameViewValue(a, b *yaml.Node) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.Kind == yaml.MappingNode {
		if len(a.Content) != len(b.Content) {
			return false
		}
		for i := 0; i < len(a.Content); i += 2 {
			other := mappingValue(b, a.Content[i].Value)
			if other == nil || !sameViewValue(a.Content[i+1], other) {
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
			if !sameViewValue(a.Content[i], b.Content[i]) {
				return false
			}
		}
		return true
	}
	if (a.Tag == "!!int" || a.Tag == "!!float") && (b.Tag == "!!int" || b.Tag == "!!float") {
		number := func(n *yaml.Node) (*big.Rat, bool) {
			value := strings.ReplaceAll(n.Value, "_", "")
			if n.Tag == "!!int" {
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
	if a.Tag != b.Tag {
		return false
	}
	if a.Tag == "!!null" {
		return true
	}
	if a.Tag == "!!bool" {
		return strings.EqualFold(a.Value, b.Value)
	}
	return a.Value == b.Value
}

func (d *Document) Serialize() ([]byte, error) { return d.render(d.root) }

func (d *Document) render(root *yaml.Node) ([]byte, error) {
	// A block that yaml.v3 wouldn't write back as it was read (leading line
	// breaks, a tab first) is written double-quoted. The copy keeps d's own
	// tree as it was read.
	root = cloneNode(root)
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
		out.Write(d.body)
	}
	return Canonicalize(out.Bytes()), nil
}

// Edit applies a root or named-payload patch against the original source hash.
// It returns a new document, preserving other views, comments and the body.
func (d *Document) Edit(view string, patch []byte, expectedHash string) (*Document, error) {
	if expectedHash != d.hash {
		return nil, fmt.Errorf("%s: source changed", d.Path)
	}
	var node yaml.Node
	if err := yaml.Unmarshal(patch, &node); err != nil {
		return nil, err
	}
	if len(node.Content) != 1 || node.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("patch must be a mapping")
	}
	work := 0
	if err := checkDocumentNode(node.Content[0], 0, &work); err != nil {
		return nil, err
	}
	for _, key := range []string{"views", "view", "default"} {
		if mappingValue(node.Content[0], key) != nil {
			return nil, fmt.Errorf("patch cannot change %s metadata", key)
		}
	}
	root := cloneNode(d.root)
	if view == "" {
		root = mergeNodes(root, node.Content[0])
	} else {
		found := false
		container := mappingValue(root, "views")
		if container != nil {
			nodes := []*yaml.Node{container}
			if container.Kind == yaml.SequenceNode {
				nodes = container.Content
			}
			for _, n := range nodes {
				if mappingValue(n, "view").Value == view {
					merged := mergeNodes(n, node.Content[0])
					*n = *merged
					found = true
				}
			}
		}
		if !found {
			if !viewName.MatchString(view) {
				return nil, fmt.Errorf("invalid view selector %q", view)
			}
			entry := cloneNode(node.Content[0])
			entry.Content = append([]*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: "view"}, {Kind: yaml.ScalarNode, Tag: "!!str", Value: view}}, entry.Content...)
			if container == nil {
				root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "views"}, entry)
			} else if container.Kind == yaml.SequenceNode {
				container.Content = append(container.Content, entry)
			} else {
				previous := cloneNode(container)
				*container = yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{previous, entry}}
			}
		}
	}
	content, err := d.render(root)
	if err != nil {
		return nil, err
	}
	return ParseDocument(d.Path, content)
}
