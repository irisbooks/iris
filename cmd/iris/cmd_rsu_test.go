package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/overlaytest"
	"gopkg.in/yaml.v3"
)

func rsuWorkflowBook(t *testing.T) string {
	t.Helper()
	root, _ := rsuWorkflowBookKey(t)
	return root
}

// signedCopy signs fsys/<id> as <id>@<version> and returns its Book copy files.
func signedCopy(t *testing.T, key *overlaytest.Key, fsys fs.FS, id, pin string) []book.SeedFile {
	t.Helper()
	var buffer bytes.Buffer
	if err := overlay.WriteBundle(&buffer, fsys, id); err != nil {
		t.Fatal(err)
	}
	snapshot, err := overlay.SignedSnapshot(buffer.Bytes(), key.SignBundle(buffer.Bytes(), pin), pin, key.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	files, err := snapshot.Files()
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func rsuWorkflowBookKey(t *testing.T) (string, *overlaytest.Key) {
	t.Helper()
	isolateCredentials(t)
	t.Setenv(overlaysDirEnv, t.TempDir())
	key := overlaytest.NewKey()
	previous := overlayReleaseKey
	overlayReleaseKey = key.PublicKey()
	t.Cleanup(func() { overlayReleaseKey = previous })
	var files []book.SeedFile
	var pins []string
	extra := map[string]any{}
	fixture := filepath.Join("..", "..", "overlay", "testdata", "investments")
	for _, id := range []string{"jp-securities-basis", "jp-rsu", "jp-foreign-currency"} {
		pin := id + "@2026.10.2"
		files = append(files, signedCopy(t, key, os.DirFS(fixture), id, pin)...)
		pins = append(pins, pin)
		matches, _ := filepath.Glob(filepath.Join(fixture, id, "tests", "*.yaml"))
		raw, err := os.ReadFile(matches[0])
		if err != nil {
			t.Fatal(err)
		}
		var suite struct {
			Book book.Config `yaml:"book"`
		}
		if err := yaml.Unmarshal(raw, &suite); err != nil {
			t.Fatal(err)
		}
		for k, v := range suite.Book.Extra {
			extra[k] = v
		}
	}
	root := filepath.Join(t.TempDir(), "rsu-2026")
	if _, err := book.InitBook(book.InitOptions{Path: root, Region: "JP", Language: "en", FiscalYear: 2026, Overlays: pins, SnapshotFiles: files, Units: []book.UnitDef{{Symbol: "AMZN", Scale: 0}}, Extra: extra}); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(root, book.FileChart), `accounts:
- {path: 'Assets:AMZN', type: asset}
- {path: 'Assets:USD', type: asset}
- {path: 'Assets:JPY', type: asset}
- {path: 'Income:RSU', type: income}
- {path: 'Income:Shares', type: income}
- {path: 'Income:FX', type: income}
- {path: 'Expenses:ShareFees', type: expense}
- {path: 'Expenses:FXFees', type: expense}
- {path: 'Equity:Capital', type: equity}
`)
	return root, key
}
