package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/pricestore"
	"github.com/irisbooks/iris/internal/userconfig"
)

// Settings exist at two levels with the same shape: the user's, beside the CLI's
// other files, and a parent folder's, in <folder>/.irisbooks/. The nearer one
// wins field by field, so a folder of client books can carry its own reporting
// currency and color wherever it's opened, and anything it doesn't set falls
// through to the person's own default.
const folderSettingsFile = "settings.yaml"

type folderSettings struct {
	Color             string `yaml:"color,omitempty"`
	ReportingCurrency string `yaml:"reporting_currency,omitempty"`
}

func userSettingsPath() (string, error) {
	dir, err := userconfig.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, folderSettingsFile), nil
}

func folderSettingsPath(parent string) string {
	return filepath.Join(parent, pricestore.FolderDir, folderSettingsFile)
}

func readSettings(path string) (folderSettings, error) {
	var settings folderSettings
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		return settings, err
	}
	if err := yaml.Unmarshal(raw, &settings); err != nil {
		return folderSettings{}, fmt.Errorf("%s: %w", path, err)
	}
	settings.ReportingCurrency = strings.ToUpper(strings.TrimSpace(settings.ReportingCurrency))
	if currency := settings.ReportingCurrency; currency != "" {
		if _, ok := book.DefaultScale(currency); !ok {
			return folderSettings{}, fmt.Errorf("%s: unknown reporting currency %s", path, currency)
		}
	}
	return settings, nil
}

// effectiveSettings layers a parent folder over the user. An empty parent is the
// user's settings alone, as for books named one by one.
func effectiveSettings(parent string) (folderSettings, error) {
	path, err := userSettingsPath()
	if err != nil {
		return folderSettings{}, err
	}
	settings, err := readSettings(path)
	if err != nil || parent == "" {
		return settings, err
	}
	folder, err := readSettings(folderSettingsPath(parent))
	if err != nil {
		return settings, err
	}
	if folder.Color != "" {
		settings.Color = folder.Color
	}
	if folder.ReportingCurrency != "" {
		settings.ReportingCurrency = folder.ReportingCurrency
	}
	return settings, nil
}

// setFolderSetting edits one key, keeping the file's other keys and comments.
func setFolderSetting(parent, key, value string) error {
	path := folderSettingsPath(parent)
	var doc yaml.Node
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(raw) > 0 {
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return fmt.Errorf("%s: settings must be a mapping", path)
	}
	found := false
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			root.Content[i+1].Value, root.Content[i+1].Tag, found = value, "!!str", true
		}
	}
	if !found {
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
	}
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return book.WriteFileAtomic(path, out)
}

// priceScope is who a price command answers for: a parent folder, or the user.
func priceScope(parent string) (*pricestore.Store, error) {
	if parent == "" {
		return pricestore.Open()
	}
	root, err := resolveBooksDir(parent)
	if err != nil {
		return nil, err
	}
	return pricestore.OpenFolder(root), nil
}

// reportPricesFor is the price history a set of books is valued with. A parent
// folder's own prices win over the user's; see pricestore.Layer. Conflicts are
// the user's alone, because only that log syncs.
func reportPricesFor(parent string) ([]pricestore.Observation, []pricestore.Conflict, error) {
	store, err := pricestore.Open()
	if err != nil {
		return nil, nil, err
	}
	user, conflicts, err := store.ReportPrices()
	if err != nil || parent == "" {
		return user, conflicts, err
	}
	folder := pricestore.OpenFolder(parent)
	if !folder.Exists() {
		return user, conflicts, nil
	}
	own, _, err := folder.ReportPrices()
	if err != nil {
		return nil, nil, err
	}
	return pricestore.Layer(own, user), conflicts, nil
}
