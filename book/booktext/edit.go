package booktext

import (
	"bytes"
	"fmt"

	"gopkg.in/yaml.v3"
)

// Every edit that keeps a file's comments, unknown keys and other content
// goes through revise: the edit says what the file should hold, the file is
// written, and what was written is read back and compared before anyone gets
// it. An edit that wouldn't read back as asked is an error, never a file.

// Revision is what an edited document should hold. Both parts are copies, so
// an edit may change them in place.
type Revision struct {
	Root *yaml.Node
	Body []byte // the Markdown after the frontmatter; unused in a YAML file
}

// Set gives a top-level key a value, in the key's place and with the comments
// its old value had. A key the document lacks goes last.
func (r *Revision) Set(key string, value *yaml.Node) {
	if old := MappingValue(r.Root, key); old != nil {
		value.HeadComment, value.LineComment, value.FootComment = old.HeadComment, old.LineComment, old.FootComment
		*old = *value
		return
	}
	r.Root.Content = append(r.Root.Content, StringNode(key), value)
}

// Remove drops a top-level key, if the document has it.
func (r *Revision) Remove(key string) { r.Root, _ = WithoutKey(r.Root, key) }

// Rewrite returns the document as edit leaves it, keeping the comments and
// key order of what edit doesn't touch. d itself doesn't change.
func (d *Document) Rewrite(edit func(*Revision) error) (*Document, error) {
	want := d.revision()
	if err := edit(want); err != nil {
		return nil, err
	}
	return d.revise(want, d.renderTree)
}

func (d *Document) revision() *Revision {
	return &Revision{Root: CloneNode(d.root), Body: bytes.Clone(d.body)}
}

func (d *Document) renderTree(want *Revision) ([]byte, error) { return d.render(want.Root, want.Body) }

// revise writes want with each rendering in turn and returns the first that
// reads back as want. The error is the last rendering's.
func (d *Document) revise(want *Revision, renderings ...func(*Revision) ([]byte, error)) (*Document, error) {
	var failed error
	for _, render := range renderings {
		next, err := d.written(want, render)
		if err == nil {
			return next, nil
		}
		failed = err
	}
	return nil, failed
}

func (d *Document) written(want *Revision, render func(*Revision) ([]byte, error)) (*Document, error) {
	text, err := render(want)
	if err != nil {
		return nil, err
	}
	next, err := ParseDocument(d.Path, text)
	if err != nil {
		return nil, fmt.Errorf("the edited file doesn't read back: %w", err)
	}
	if path, differs := differingPath(want.Root, next.root, ""); differs {
		return nil, fmt.Errorf("%s: the edited file doesn't read back as edited at %s", d.Path, path)
	}
	if d.markdown && !bytes.Equal(Canonicalize(want.Body), Canonicalize(next.body)) {
		return nil, fmt.Errorf("%s: the edited file's body doesn't read back as edited", d.Path)
	}
	return next, nil
}

// differingPath names the first place two mappings hold different values,
// whichever of them lacks a key.
func differingPath(want, got *yaml.Node, path string) (string, bool) {
	if want.Kind != yaml.MappingNode || got.Kind != yaml.MappingNode {
		return path, !sameValue(want, got)
	}
	under := func(key string) string {
		if path == "" {
			return key
		}
		return path + "." + key
	}
	for i := 0; i < len(want.Content); i += 2 {
		key := want.Content[i].Value
		other := MappingValue(got, key)
		if other == nil {
			return under(key), true
		}
		if at, differs := differingPath(want.Content[i+1], other, under(key)); differs {
			return at, true
		}
	}
	for i := 0; i < len(got.Content); i += 2 {
		if key := got.Content[i].Value; MappingValue(want, key) == nil {
			return under(key), true
		}
	}
	return "", false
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
		if MappingValue(node.Content[0], key) != nil {
			return nil, fmt.Errorf("patch cannot change %s metadata", key)
		}
	}
	return d.Rewrite(func(r *Revision) error {
		if view == "" {
			r.Root = mergeNodes(r.Root, node.Content[0])
			return nil
		}
		return patchView(r.Root, view, node.Content[0])
	})
}

// patchView merges patch into root's payload for view, adding the payload
// when the document has none.
func patchView(root *yaml.Node, view string, patch *yaml.Node) error {
	container := MappingValue(root, "views")
	if container != nil {
		nodes := []*yaml.Node{container}
		if container.Kind == yaml.SequenceNode {
			nodes = container.Content
		}
		for _, n := range nodes {
			if MappingValue(n, "view").Value == view {
				*n = *mergeNodes(n, patch)
				return nil
			}
		}
	}
	if !viewName.MatchString(view) {
		return fmt.Errorf("invalid view selector %q", view)
	}
	entry := CloneNode(patch)
	entry.Content = append([]*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: "view"}, {Kind: yaml.ScalarNode, Tag: "!!str", Value: view}}, entry.Content...)
	switch {
	case container == nil:
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "views"}, entry)
	case container.Kind == yaml.SequenceNode:
		container.Content = append(container.Content, entry)
	default:
		*container = yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{CloneNode(container), entry}}
	}
	return nil
}
