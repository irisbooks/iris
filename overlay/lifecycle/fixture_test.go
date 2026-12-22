package lifecycle

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/overlaytest"
)

// memTrust is a TrustStore in memory.
type memTrust map[string][]string

func (m memTrust) Trusted(root string) []string { return slices.Clone(m[root]) }

func (m memTrust) Record(root, sha string) error {
	m[root] = append(m[root], sha)
	return nil
}

func (m memTrust) Forget(root, sha string) error {
	m[root] = slices.DeleteFunc(m[root], func(s string) bool { return s == sha })
	return nil
}

// fakeDistribution serves releases from memory, and never the network.
type fakeDistribution struct {
	snapshots map[string]overlay.Snapshot
	newest    map[string]string
}

func (d fakeDistribution) dist() Distribution {
	return Distribution{
		Snapshot: func(pin string) (overlay.Snapshot, error) {
			if s, ok := d.snapshots[pin]; ok {
				return s, nil
			}
			return overlay.Snapshot{}, fmt.Errorf("%w: %s", overlay.ErrPinUnavailable, pin)
		},
		Newest: func(id string) (string, error) { return d.newest[id], nil },
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// reviewSnapshot is version of the package review, signed with key: its
// recipe review.sum returns transform(amount), and its fixture expects
// expected for amount 10.
func reviewSnapshot(t *testing.T, key *overlaytest.Key, version, transform string, expected int, requires string) overlay.Snapshot {
	t.Helper()
	dir := t.TempDir()
	manifest := "id: review\nversion: '" + version + "'\nregion: JP\nrequires_bindings: 5\n"
	if requires != "" {
		manifest += "requires_overlays: " + requires + "\n"
	}
	mustWrite(t, filepath.Join(dir, "review", "overlay.yaml"), manifest)
	mustWrite(t, filepath.Join(dir, "review", "functions.yaml"), "functions:\n- name: transform\n  params: [{name: amount, type: int}]\n  returns: int\n  expr: \""+transform+"\"\n")
	mustWrite(t, filepath.Join(dir, "review", "recipes", "sum.yaml"), "id: sum\noutput: figures\ndescription: {en: Synthetic upgrade fixture.}\nparams:\n- {name: amount, type: int}\n- {name: from, type: string}\n- {name: to, type: string}\nresult: \"{'confirmed': transform(amount)}\"\n")
	mustWrite(t, filepath.Join(dir, "review", "tests", "sum.yaml"), fmt.Sprintf("cases:\n- name: exact-result\n  recipe: {id: review.sum, params: {amount: 10, from: '2026-01-01', to: '2026-12-31'}}\n  figures: {confirmed: %d}\n", expected))
	var bundle bytes.Buffer
	if err := overlay.WriteBundle(&bundle, os.DirFS(dir), "review"); err != nil {
		t.Fatal(err)
	}
	pin := "review@" + version
	snapshot, err := overlay.SignedSnapshot(bundle.Bytes(), key.SignBundle(bundle.Bytes(), pin), pin, key.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

var reviewParams = map[string]any{"amount": int64(10), "from": "2026-01-01", "to": "2026-12-31"}

// reviewBook is a book that keeps and selects review@1, with a filing of its
// recipe's result; with local, also its own layer, trusted, that doubles the
// result, and a filing of that. Its distribution offers review@2, whose
// transform adds one.
func reviewBook(t *testing.T, local, plural bool) (Book, fakeDistribution, *overlaytest.Key) {
	t.Helper()
	key := overlaytest.NewKey()
	first := reviewSnapshot(t, key, "1", "amount", 10, "")
	files, err := first.Files()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "review-book")
	opts := book.InitOptions{Path: root, Region: "JP", Language: "en", FiscalYear: 2026, Overlay: "review@1", SnapshotFiles: files}
	if plural {
		opts.Overlay, opts.Overlays = "", []string{"review@1"}
	}
	if _, err := book.InitBook(opts); err != nil {
		t.Fatal(err)
	}
	b := Book{Root: root, PublicKey: key.PublicKey(), Trust: memTrust{}}
	d := fakeDistribution{snapshots: map[string]overlay.Snapshot{"review@2": reviewSnapshot(t, key, "2", "amount + 1", 11, "")}, newest: map[string]string{"review": "review@2"}}
	parent, err := overlay.BookSource{FS: os.DirFS(root), PublicKey: b.PublicKey}.Lookup("review@1")
	if err != nil {
		t.Fatal(err)
	}
	writeResult(t, b, parent, "filings/published.md")
	if local {
		mustWrite(t, filepath.Join(root, manifest), "id: owner\nextends: review@1 # Original parent\n")
		mustWrite(t, filepath.Join(root, book.DirOverlays, "recipes", "sum.yaml"), "id: review.sum\noutput: figures\ndescription: {en: Synthetic upgrade fixture.}\nparams:\n- {name: amount, type: int}\n- {name: from, type: string}\n- {name: to, type: string}\nresult: \"{'confirmed': review.transform(amount) * 2}\"\n")
		merged, err := overlay.LoadBookLayer(os.DirFS(root), book.DirOverlays, parent)
		if err != nil {
			t.Fatal(err)
		}
		if err := b.RecordTrust(merged.BookSHA); err != nil {
			t.Fatal(err)
		}
		writeResult(t, b, merged, "filings/local.md")
	}
	return b, d, key
}

// writeResult records o's review.sum result as a filing at rel.
func writeResult(t *testing.T, b Book, o *overlay.Overlay, rel string) {
	t.Helper()
	cfg := readConfig(t, b)
	result, err := o.RunRecipe("review.sum", reviewParams, overlay.RunContext{Book: cfg})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(b.Root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f := book.Filing{SchemaVersion: book.SchemaVersion, Filing: result.Recipe.ID, Source: result.Source, Figures: result.Figures, Body: "Recorded.\n"}
	if err := book.WriteFiling(path, f); err != nil {
		t.Fatal(err)
	}
}

func readConfig(t *testing.T, b Book) book.Config {
	t.Helper()
	cfg, err := book.ParseConfigFile(filepath.Join(b.Root, book.FileBook))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// running is the book's packages with its own layer on top, as iris runs
// them: the layer must load and be trusted, or the book stops.
func running(t *testing.T, b Book) *overlay.Overlay {
	t.Helper()
	cfg := readConfig(t, b)
	published, issues := overlay.ResolveFrom(cfg, overlay.BookSource{FS: os.DirFS(b.Root), PublicKey: b.PublicKey, TrustedLocal: b.IsTrusted})
	if published == nil || len(issues) != 0 {
		t.Fatalf("the book's packages don't resolve: %v", issues)
	}
	merged, err := overlay.LoadBookLayer(os.DirFS(b.Root), book.DirOverlays, published)
	if err != nil || !b.IsTrusted(merged.BookSHA) {
		t.Fatalf("the book stopped: its layer doesn't load trusted: %v", err)
	}
	return merged
}

// sources are the book's files, path to content.
func sources(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, book.DirIris+"/") {
			return nil // runtime state, never a source
		}
		raw, err := os.ReadFile(p)
		out[rel] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
