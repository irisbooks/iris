package overlay

import (
	"fmt"
	"io/fs"
	"path"
	"slices"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
	"gopkg.in/yaml.v3"
)

// A book layer's parents are the packages book.yaml selects. Its `extends`
// only records them: a layer runs on the book's packages whatever extends
// says, so an upgrade that stops between writing book.yaml and the layer's
// overlay.yaml leaves a book that still works.
//
// The record still matters, because a layer's identity (book:<sha>, which
// trust and provenance name) must fix the packages it ran on. The identity
// of a layer is the hash of its files as they read with extends naming the
// book's packages (onParents): a layer whose extends already names them
// hashes as it is, so identities recorded before this rule keep their
// meaning, and one whose extends names others hashes as the upgrade to the
// book's packages would write it. Changing the packages under a layer is
// therefore a new identity, trusted only once reviewed, and a retained copy
// (RetainBookLayer) keeps the extends it ran on.

// onParents is the book layer under dir as it runs on pins: a copy of its
// files, read once, whose overlay.yaml's extends names pins
// (RebaseLayerManifest) when it names others. Nil pins read the layer as it
// is, for a retained copy whose extends is the record.
func onParents(fsys fs.FS, dir string, pins []string) (fs.FS, error) {
	if pins == nil {
		return fsys, nil
	}
	_, files, err := layerSHA(fsys, dir)
	if err != nil {
		return nil, err
	}
	copied := fstest.MapFS{}
	for _, file := range files {
		data, err := readBounded(fsys, file, maxBookLayerFileBytes)
		if err != nil {
			return nil, fmt.Errorf("book layer: %w", err)
		}
		copied[file] = &fstest.MapFile{Data: data}
	}
	manifest := path.Join(dir, "overlay.yaml")
	if copied[manifest] == nil {
		return copied, nil // LoadBookLayer reports the missing manifest
	}
	if recorded, err := ExtendsPins(copied[manifest].Data); err == nil && slices.Equal(recorded, sortedPins(pins)) {
		return copied, nil
	}
	rebased, err := RebaseLayerManifest(copied[manifest].Data, pins)
	if err != nil {
		return nil, fmt.Errorf("book layer: overlay.yaml: %w", err)
	}
	copied[manifest] = &fstest.MapFile{Data: rebased}
	return copied, nil
}

// ExtendsPins are the pins a layer manifest (overlay.yaml) records in its
// extends, sorted; nil when it records none.
func ExtendsPins(manifest []byte) ([]string, error) {
	var m layerManifest
	if err := yaml.Unmarshal(manifest, &m); err != nil {
		return nil, err
	}
	return extendsOf(m.Extends)
}

// extendsOf reads an extends node, the one place that does: a single pin
// (`extends: id@1`, as an upgrade of a one-package book writes it) or a
// list of pins. The pins come back sorted and are not checked here.
func extendsOf(node yaml.Node) ([]string, error) {
	var pins []string
	if node.Kind == yaml.ScalarNode {
		pins = []string{node.Value}
	} else if err := node.Decode(&pins); err != nil {
		return nil, fmt.Errorf("extends must be a pin or list of pins: %w", err)
	}
	if pins == nil {
		return nil, nil
	}
	return sortedPins(pins), nil
}

// LayerParents are the packages the book's own layer runs on under cfg: the
// book's selection (RetainBookLayer), or nil, the layer as its extends
// records it, when the book selects none.
func LayerParents(cfg book.Config) []string {
	if pins := cfg.SelectedPins(); len(pins) > 0 {
		return pins
	}
	return nil
}

func sortedPins(pins []string) []string {
	return slices.Sorted(slices.Values(pins))
}

// RebaseLayerManifest is a book layer's overlay.yaml with extends naming
// pins and nothing else changed: a scalar stays a scalar for one pin, a list
// is sorted.
func RebaseLayerManifest(raw []byte, pins []string) ([]byte, error) {
	if len(pins) == 0 {
		return nil, fmt.Errorf("a book layer needs at least one package")
	}
	doc, err := booktext.ParseDocument("overlay.yaml", raw)
	if err != nil {
		return nil, err
	}
	next, err := doc.Rewrite(func(r *booktext.Revision) error {
		value := booktext.StringListNode(sortedPins(pins))
		if old := booktext.MappingValue(r.Root, "extends"); old != nil && old.Kind == yaml.ScalarNode && len(pins) == 1 {
			value = booktext.StringNode(pins[0])
		}
		r.Set("extends", value)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return next.Bytes(), nil
}
