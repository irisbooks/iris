package overlay

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/bundleddocs"
	"github.com/irisbooks/iris/jsonx"
	"gopkg.in/yaml.v3"
)

// StoredReference is declared package data. Reading it never creates a CEL
// environment, resolves providers/dependencies, or evaluates a field guard.
// Identity verification belongs to the adapter (BookSource.Read for copies).
type StoredReference struct {
	Source           string              `json:"source"`
	SHA256           string              `json:"sha256,omitempty"`
	ID               string              `json:"id"`
	Version          string              `json:"version,omitempty"`
	Description      string              `json:"description,omitempty"`
	RequiresBindings int                 `json:"requiresBindings,omitzero"`
	RequiresOverlays map[string][]string `json:"requiresOverlays,omitempty"`
	Extends          []string            `json:"extends,omitempty"`
	Fields           []StoredField       `json:"fields"`
	Tasks            []Task              `json:"tasks"`
	Guides           []StoredGuide       `json:"guides"`
	Diagnostics      []ContextDiagnostic `json:"diagnostics"`
	fsys             fs.FS
	dir              string
}

type StoredField struct {
	Path             string            `json:"path"`
	Type             string            `json:"type"`
	Description      map[string]string `json:"description,omitempty"`
	Choices          []StoredChoice    `json:"choices,omitempty"`
	DeclaredRequired bool              `json:"declaredRequired"`
	When             string            `json:"when,omitempty"`
	Present          *bool             `json:"present,omitempty"`
	ValueJSON        *string           `json:"valueJson,omitempty"`
	ValueOmitted     bool              `json:"valueOmitted,omitzero"`
	Declaration      string            `json:"declaration,omitempty"`
}

type StoredChoice struct {
	ValueJSON string            `json:"valueJson"`
	Label     map[string]string `json:"label,omitempty"`
}

type StoredGuide struct {
	ID    string `json:"id"`
	Bytes int64  `json:"bytes"`
}

type StoredReading struct {
	Source   string `json:"source"`
	Selector string `json:"selector"`
	Content  string `json:"content"`
}

// ReadStoredBookLayer hashes only bounded reference bytes, as the layer runs
// on pins, the book's selection, so its identity is the one iris gives it
// (RetainBookLayer); nil pins read it as its extends records it, as for a
// retained copy. Trust and whether the local layer can compose with
// selected packages remain unevaluated.
func ReadStoredBookLayer(fsys fs.FS, dir string, pins []string) (StoredReference, error) {
	fsys, err := onParents(fsys, dir, pins)
	if err != nil {
		return StoredReference{}, err
	}
	hash, _, err := layerSHA(fsys, dir)
	if err != nil {
		return StoredReference{}, err
	}
	return ReadStoredReference(fsys, dir, "book:"+hash, "")
}

func ValidStoredSource(source string) bool {
	if ValidPin(source) {
		return true
	}
	if !strings.HasPrefix(source, "book:") {
		return false
	}
	hash := strings.TrimPrefix(source, "book:")
	raw, err := hex.DecodeString(hash)
	return err == nil && len(raw) == sha256.Size && hash == strings.ToLower(hash)
}

func ReadStoredRetainedBookLayer(fsys fs.FS, source string) (StoredReference, error) {
	if !strings.HasPrefix(source, "book:") || !ValidStoredSource(source) {
		return StoredReference{}, fmt.Errorf("invalid retained local source")
	}
	root, err := fs.Sub(fsys, path.Join(book.DirOverlayPackages, "local", strings.TrimPrefix(source, "book:")))
	if err != nil {
		return StoredReference{}, err
	}
	reference, err := ReadStoredBookLayer(root, book.DirOverlays, nil)
	if err != nil {
		return reference, err
	}
	if reference.Source != source {
		return reference, fmt.Errorf("retained local source hash changed")
	}
	return reference, nil
}

func decodeReferenceYAML(raw []byte, destination any) error {
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var root yaml.Node
	if err := decoder.Decode(&root); err != nil {
		return err
	}
	if err := decoder.Decode(new(yaml.Node)); err != io.EOF {
		return fmt.Errorf("reference metadata must be one YAML document")
	}
	nodes := 0
	var check func(*yaml.Node, int) error
	check = func(node *yaml.Node, depth int) error {
		nodes++
		if nodes > 16384 || depth > 16 {
			return fmt.Errorf("reference metadata exceeds 16384 nodes/16 levels")
		}
		if node.Kind == yaml.AliasNode {
			return check(node.Alias, depth+1)
		}
		for _, child := range node.Content {
			if err := check(child, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := check(&root, 0); err != nil {
		return err
	}
	return root.Decode(destination)
}

// ReadStoredReference parses only the manifest, field/task metadata and guide
// index. Executable files are deliberately not read, even for syntax checking.
func ReadStoredReference(fsys fs.FS, dir, source, hash string) (StoredReference, error) {
	out := StoredReference{Source: source, SHA256: hash, Fields: []StoredField{}, Tasks: []Task{}, Guides: []StoredGuide{}, Diagnostics: []ContextDiagnostic{}, fsys: fsys, dir: dir}
	raw, err := readBounded(fsys, path.Join(dir, "overlay.yaml"), maxBookLayerFileBytes)
	if err != nil {
		return out, err
	}
	var manifest struct {
		ID               string              `yaml:"id"`
		Version          string              `yaml:"version"`
		Description      string              `yaml:"description"`
		RequiresBindings int                 `yaml:"requires_bindings"`
		RequiresOverlays map[string][]string `yaml:"requires_overlays"`
		Extends          yaml.Node           `yaml:"extends"`
	}
	if err := decodeReferenceYAML(raw, &manifest); err != nil {
		return out, err
	}
	extends, err := extendsOf(manifest.Extends)
	if err != nil {
		return out, err
	}
	if manifest.ID == "" || len(manifest.ID) > 120 || len(manifest.Version) > 120 || len(manifest.Description) > 2048 {
		return out, fmt.Errorf("stored manifest identity/description exceeds reference limits")
	}
	if !strings.HasPrefix(source, "book:") && source != manifest.ID+"@"+manifest.Version {
		return out, fmt.Errorf("stored manifest does not name %s", source)
	}
	out.ID, out.Version, out.Description = manifest.ID, manifest.Version, manifest.Description
	out.RequiresBindings, out.RequiresOverlays = manifest.RequiresBindings, manifest.RequiresOverlays
	out.Extends = extends
	diagnostic := func(code string, err error) {
		out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: "warning", Code: code, Message: err.Error()})
	}
	if raw, err := readBounded(fsys, path.Join(dir, "fields.yaml"), maxBookLayerFileBytes); err == nil {
		var doc struct {
			Fields map[string]struct {
				Type        string            `yaml:"type"`
				Description map[string]string `yaml:"description"`
				Required    bool              `yaml:"required"`
				When        string            `yaml:"when"`
				Enum        []struct {
					Value yaml.Node         `yaml:"value"`
					Label map[string]string `yaml:"label"`
				} `yaml:"enum"`
			} `yaml:"fields"`
		}
		if err := decodeReferenceYAML(raw, &doc); err != nil {
			diagnostic("reference.fields-unavailable", err)
		} else if len(doc.Fields) > 128 {
			diagnostic("reference.fields-unavailable", fmt.Errorf("more than 128 declared fields"))
		} else {
			keys := make([]string, 0, len(doc.Fields))
			for key := range doc.Fields {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				field := doc.Fields[key]
				if len(key) > 256 || len(field.When) > 2000 || len(field.Enum) > 32 {
					diagnostic("reference.field-omitted", fmt.Errorf("declared field exceeds reference limits"))
					continue
				}
				if _, err := book.EncodeExtraJSON(map[string]any{"description": field.Description}); err != nil {
					diagnostic("reference.field-omitted", fmt.Errorf("field %s has unsupported reference data", key))
					continue
				}
				choices := []StoredChoice{}
				valid := true
				for _, choice := range field.Enum {
					value, err := referenceChoiceJSON(choice.Value)
					if err != nil {
						valid = false
						break
					}
					choices = append(choices, StoredChoice{ValueJSON: value, Label: choice.Label})
				}
				if !valid {
					diagnostic("reference.field-omitted", fmt.Errorf("field %s has an unsupported choice value", key))
					continue
				}
				out.Fields = append(out.Fields, StoredField{Path: key, Type: field.Type, Description: field.Description, Choices: choices, DeclaredRequired: field.Required, When: field.When})
			}
		}
	} else if !isNotExist(err) {
		diagnostic("reference.fields-unavailable", err)
	}
	if raw, err := readBounded(fsys, path.Join(dir, "tasks.yaml"), maxBookLayerFileBytes); err == nil {
		var doc struct {
			Tasks []Task `yaml:"tasks"`
		}
		if err := decodeReferenceYAML(raw, &doc); err != nil {
			diagnostic("reference.tasks-unavailable", err)
		} else if len(doc.Tasks) > 32 {
			diagnostic("reference.tasks-unavailable", fmt.Errorf("more than 32 declared tasks"))
		} else {
			for _, task := range doc.Tasks {
				if len(task.ID) > 256 || len(task.Title) > 120 || len(task.Summary) > 320 || len(task.Fields) > 24 || len(task.Rules) > 32 || len(task.Operations) > 8 || len(task.Examples) > 8 {
					diagnostic("reference.task-omitted", fmt.Errorf("declared task exceeds reference limits"))
					continue
				}
				task.Owner = out.ID
				out.Tasks = append(out.Tasks, task)
			}
			sort.Slice(out.Tasks, func(i, j int) bool { return out.Tasks[i].ID < out.Tasks[j].ID })
		}
	} else if !isNotExist(err) {
		diagnostic("reference.tasks-unavailable", err)
	}
	files, err := fs.Glob(fsys, path.Join(dir, "guides/*.md"))
	if err != nil {
		return out, err
	}
	if len(files) > 64 {
		return out, fmt.Errorf("more than 64 stored guides")
	}
	for _, file := range files {
		id := out.ID + "." + strings.TrimSuffix(path.Base(file), ".md")
		if len(id) > 256 {
			diagnostic("reference.guide-omitted", fmt.Errorf("stored guide ID exceeds reference limits"))
			continue
		}
		info, err := fs.Stat(fsys, file)
		if err != nil {
			return out, err
		}
		out.Guides = append(out.Guides, StoredGuide{id, info.Size()})
	}
	return out, nil
}

func referenceChoiceJSON(node yaml.Node) (string, error) {
	if node.Kind == yaml.AliasNode {
		return referenceChoiceJSON(*node.Alias)
	}
	if node.Kind != yaml.ScalarNode {
		return "", fmt.Errorf("choice must be a scalar")
	}
	// Keep plain JSON numbers verbatim, including values YAML would round or
	// treat as strings because they exceed its decoder's numeric range.
	if node.Style == 0 && (node.Tag == "!!int" || node.Tag == "!!float" || node.Tag == "!!str") {
		var value any
		if jsonv2.Unmarshal([]byte(node.Value), &value, jsonx.ExactNumbers) == nil {
			if _, ok := value.(jsonx.Number); ok {
				return node.Value, nil
			}
		}
	}
	var value any
	if err := node.Decode(&value); err != nil {
		return "", err
	}
	raw, err := jsonx.Marshal(value)
	return string(raw), err
}

// Example reads the exact case referenced by a declared task. It never runs the
// fixture or interprets its expected result as evidence of current correctness.
func (r StoredReference) Example(taskID, selector string) (StoredReading, error) {
	out := StoredReading{Source: r.Source, Selector: selector}
	for _, task := range r.Tasks {
		if task.ID != taskID {
			continue
		}
		for _, example := range task.Examples {
			if example != selector {
				continue
			}
			file, name, ok := strings.Cut(selector, "#")
			if !ok || name == "" || !strings.HasPrefix(file, "tests/") || !fs.ValidPath(file) || !strings.HasSuffix(file, ".yaml") {
				return out, fmt.Errorf("invalid declared example selector")
			}
			raw, err := readBounded(r.fsys, path.Join(r.dir, file), maxBundleFileSize)
			if err != nil {
				return out, err
			}
			var doc struct {
				Book  yaml.Node   `yaml:"book"`
				Cases []yaml.Node `yaml:"cases"`
			}
			if err := decodeReferenceYAML(raw, &doc); err != nil {
				return out, err
			}
			for i := range doc.Cases {
				var label struct {
					Name string `yaml:"name"`
				}
				if err := doc.Cases[i].Decode(&label); err != nil {
					return out, err
				}
				if label.Name != name {
					continue
				}
				bookNode, err := expandExampleNode(&doc.Book, 0)
				if err != nil {
					return out, err
				}
				caseNode, err := expandExampleNode(&doc.Cases[i], 0)
				if err != nil {
					return out, err
				}
				text, err := yaml.Marshal(struct {
					Book *yaml.Node `yaml:"book"`
					Case *yaml.Node `yaml:"case"`
				}{bookNode, caseNode})
				if err != nil {
					return out, err
				}
				if len(text) > 16<<10 {
					return out, fmt.Errorf("selected example exceeds 16 KiB")
				}
				out.Content = string(text)
				return out, nil
			}
		}
	}
	return out, fmt.Errorf("requested task/example is unavailable in this source")
}

// Guide returns explicitly selected reference text. A large guide can still
// expose a small selected section; whole responses are capped at 16 KiB.
func (r StoredReference) Guide(selector string) (StoredReading, error) {
	out := StoredReading{Source: r.Source, Selector: selector}
	id, section, _ := strings.Cut(selector, "#")
	for _, guide := range r.Guides {
		if guide.ID != id {
			continue
		}
		name := strings.TrimPrefix(id, r.ID+".")
		raw, err := readBounded(r.fsys, path.Join(r.dir, "guides", name+".md"), maxBundleFileSize)
		if err != nil {
			return out, err
		}
		text := string(raw)
		if section != "" {
			text, err = bundleddocs.SectionText(text, section)
			if err != nil {
				return out, err
			}
		}
		if len(text) > 16<<10 {
			return out, fmt.Errorf("guide response exceeds 16 KiB; select a section")
		}
		out.Content = text
		return out, nil
	}
	return out, fmt.Errorf("unknown stored guide %q", selector)
}
