package overlay

import (
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/irisbooks/iris/bundleddocs"
	"github.com/irisbooks/iris/internal/bykey"
	"gopkg.in/yaml.v3"
)

func (o *Overlay) GuideText(selector string) (Guide, error) {
	id, section, _ := strings.Cut(selector, "#")
	if o != nil {
		for _, guide := range o.Guides {
			if guide.ID == id {
				if section != "" {
					var err error
					guide.Content, err = bundleddocs.SectionText(guide.Content, section)
					if err != nil {
						return Guide{}, err
					}
				}
				return guide, nil
			}
		}
	}
	return Guide{}, fmt.Errorf("unknown overlay guide %q", selector)
}

// ReadTaskExample returns the actual executable case, expanding YAML anchors so
// the selected example stands on its own. No expression is executed here.
func (o *Overlay) ReadTaskExample(taskID, example string) ([]byte, error) {
	if o == nil {
		return nil, fmt.Errorf("no enabled task %s", taskID)
	}
	for _, task := range o.Tasks {
		if task.ID != taskID {
			continue
		}
		allowed := false
		for _, ref := range task.Examples {
			if ref == example {
				allowed = true
			}
		}
		if !allowed {
			return nil, fmt.Errorf("example %s is not referenced by task %s", example, taskID)
		}
		for _, part := range o.Members() {
			if part.ID == task.Owner {
				file, name, _ := strings.Cut(example, "#")
				raw, err := fs.ReadFile(part.fsys, path.Join(part.dir, file))
				if err != nil {
					return nil, err
				}
				var doc struct {
					Book  yaml.Node   `yaml:"book"`
					Cases []yaml.Node `yaml:"cases"`
				}
				if err = yaml.Unmarshal(raw, &doc); err != nil {
					return nil, err
				}
				for i := range doc.Cases {
					var label struct {
						Name string `yaml:"name"`
					}
					if err := doc.Cases[i].Decode(&label); err != nil {
						return nil, err
					}
					if label.Name != name {
						continue
					}
					// Decode via a YAML node round-trip to preserve date scalar syntax.
					// Alias expansion removes dependencies on other fixture cases.
					var expanded map[string]yaml.Node
					if err := doc.Cases[i].Decode(&expanded); err != nil {
						return nil, err
					}
					for key, node := range bykey.All(expanded) {

						copy, err := expandExampleNode(&node, 0)
						if err != nil {
							return nil, err
						}
						expanded[key] = *copy
					}
					return yaml.Marshal(struct {
						Book yaml.Node            `yaml:"book"`
						Case map[string]yaml.Node `yaml:"case"`
					}{Book: doc.Book, Case: expanded})
				}
			}
		}
	}
	return nil, fmt.Errorf("unknown task/example %s / %s", taskID, example)
}

func expandExampleNode(node *yaml.Node, depth int) (*yaml.Node, error) {
	if depth > 64 {
		return nil, fmt.Errorf("example alias nesting exceeds limit")
	}
	if node.Kind == yaml.AliasNode {
		return expandExampleNode(node.Alias, depth+1)
	}
	out := *node
	out.Anchor = ""
	out.Content = nil
	// Mapping merge aliases need expansion before emitting a standalone record.
	if node.Kind == yaml.MappingNode {
		var fields map[string]yaml.Node
		if err := node.Decode(&fields); err != nil {
			return nil, err
		}
		keys := make([]string, 0, len(fields))
		for key := range fields {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			value := fields[key]
			copy, err := expandExampleNode(&value, depth+1)
			if err != nil {
				return nil, err
			}
			out.Content = append(out.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, copy)
		}
		return &out, nil
	}
	for _, child := range node.Content {
		copy, err := expandExampleNode(child, depth+1)
		if err != nil {
			return nil, err
		}
		out.Content = append(out.Content, copy)
	}
	return &out, nil
}
