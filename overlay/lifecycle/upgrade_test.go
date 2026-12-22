package lifecycle

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
)

func TestUpgradeAppliesTheReviewedPlan(t *testing.T) {
	for _, plural := range []bool{false, true} {
		b, d, _ := reviewBook(t, true, plural)
		before := b.Trust.Trusted(b.Root)
		p, err := Upgrade(b, d.dist(), "", true, "")
		if err != nil || !p.CanApply || !reflect.DeepEqual(p.After, []string{"review@2"}) || !reflect.DeepEqual(p.Copies, []string{"review@2"}) {
			t.Fatalf("preview: %+v %v", p, err)
		}
		if len(p.GoldenTests) != 1 || p.GoldenTests[0].Passed != 1 {
			t.Fatal("the new version's fixtures didn't run", p.GoldenTests)
		}
		applied, err := Upgrade(b, d.dist(), "", false, p.Revision)
		if err != nil || !applied.Applied || applied.Revision != p.Revision {
			t.Fatal(applied, err)
		}
		if cfg := readConfig(t, b); !reflect.DeepEqual(cfg.SelectedPins(), []string{"review@2"}) {
			t.Fatal("book.yaml not upgraded", cfg.SelectedPins())
		}
		if pins, err := overlay.ExtendsPins([]byte(sources(t, b.Root)[manifest])); err != nil || !reflect.DeepEqual(pins, []string{"review@2"}) {
			t.Fatal("the layer's record not upgraded", pins, err)
		}
		if trusted := b.Trust.Trusted(b.Root); len(trusted) != len(before)+1 {
			t.Fatal("the reviewed layer on review@2 not trusted", trusted)
		}
		res, err := running(t, b).RunRecipe("review.sum", reviewParams, overlay.RunContext{Book: readConfig(t, b)})
		if err != nil || res.Figures["confirmed"] != int64(22) {
			t.Fatal(res, err)
		}
	}
}

func TestUpgradeCommitFailureRollsBackOnlyProposalBytes(t *testing.T) {
	b, d, _ := reviewBook(t, true, false)
	plan, err := PrepareUpgrade(b, d.dist(), "review@2")
	if err != nil {
		t.Fatal(err)
	}
	trust := b.Trust.Trusted(b.Root)
	ownerConfig := append(append([]byte{}, plan.before.raw...), []byte("\n# Intervening owner config.\n")...)
	mustWrite(t, filepath.Join(b.Root, book.FileBook), string(ownerConfig))
	if err := commit(b, plan); err == nil {
		t.Fatal("late config collision was ignored")
	}
	if got, _ := os.ReadFile(filepath.Join(b.Root, manifest)); !bytes.Equal(got, plan.before.tree[manifest].Data) {
		t.Fatal("local parents not restored")
	}
	if got := b.Trust.Trusted(b.Root); !slices.Equal(got, trust) {
		t.Fatal("partial trust not restored", got, trust)
	}
	if got, _ := os.ReadFile(filepath.Join(b.Root, book.FileBook)); !bytes.Equal(got, ownerConfig) {
		t.Fatal("rollback overwrote owner config")
	}
	ownerManifest := append(append([]byte{}, plan.after.tree[manifest].Data...), []byte("# Owner manifest change.\n")...)
	mustWrite(t, filepath.Join(b.Root, manifest), string(ownerManifest))
	if err := ReplaceFile(b.Root, manifest, plan.after.tree[manifest].Data, plan.before.tree[manifest].Data); err == nil {
		t.Fatal("rollback compare-and-replace overwrote intervening manifest")
	}
	if got, _ := os.ReadFile(filepath.Join(b.Root, manifest)); !bytes.Equal(got, ownerManifest) {
		t.Fatal("intervening manifest lost")
	}
}

func TestUpgradePreflightsWholeBookCaptureBudget(t *testing.T) {
	b, d, _ := reviewBook(t, false, false)
	for _, kind := range []string{"bytes", "files"} {
		t.Run(kind, func(t *testing.T) {
			s, err := capture(b)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "bytes" {
				s.totalBytes = maxInputBytes - 1
			} else {
				for i := len(s.files); i < maxInputFiles-1; i++ {
					s.files[fmt.Sprintf("journals/frozen-%d.md", i)] = "sha256:frozen"
				}
			}
			if _, err := build(s, d.dist(), []string{"review@2"}, []overlay.Snapshot{d.snapshots["review@2"]}, false); err == nil || !strings.Contains(err.Error(), "Book input budget") {
				t.Fatal("future unreadable Book was not preflighted", kind, err)
			}
		})
	}
}

// B11: an upgrade stopped after any of its writes leaves a book that runs.
// The layer runs on book.yaml's packages, so once book.yaml names review@2
// it is the upgraded layer the review trusted, before its extends record
// catches up. A record written first, as an earlier iris wrote it, leaves
// the layer on the packages book.yaml still names.
func TestUpgradeStoppedBetweenWritesKeepsTheBookRunning(t *testing.T) {
	check := func(b Book, name string, want int64) {
		t.Helper()
		res, err := running(t, b).RunRecipe("review.sum", reviewParams, overlay.RunContext{Book: readConfig(t, b)})
		if err != nil || !strings.HasPrefix(res.Source.Overlay, "book:") || res.Figures["confirmed"] != want {
			t.Fatalf("%s: %v %v", name, res, err)
		}
	}
	// prepare is ApplyPlan up to its commit: the new package copies and the
	// retained layer are in the book, and the reviewed trust is recorded.
	prepare := func(plural bool) (Book, *Plan) {
		t.Helper()
		b, d, _ := reviewBook(t, true, plural)
		plan, err := PrepareUpgrade(b, d.dist(), "review@2")
		if err != nil {
			t.Fatal(err)
		}
		if err := install(b.Root, plan.snapshots); err != nil {
			t.Fatal(err)
		}
		if err := Retain(b.Root, plan.retained); err != nil {
			t.Fatal(err)
		}
		if _, err := recordTrust(b, plan); err != nil {
			t.Fatal(err)
		}
		return b, plan
	}
	for _, plural := range []bool{false, true} {
		for stop := range 3 {
			b, plan := prepare(plural)
			for _, w := range plan.writes()[:stop] {
				if err := ReplaceFile(b.Root, w.path, w.before, w.after); err != nil {
					t.Fatal(err)
				}
			}
			// review@2's transform adds one to the amount.
			want := map[bool]int64{false: 20, true: 22}[stop > 0]
			check(b, fmt.Sprintf("plural %v, stopped after %d writes", plural, stop), want)
		}
		b, plan := prepare(plural)
		record := plan.writes()[1]
		if record.path != manifest {
			t.Fatal("the layer's record is not the last write", record.path)
		}
		if err := ReplaceFile(b.Root, record.path, record.before, record.after); err != nil {
			t.Fatal(err)
		}
		check(b, fmt.Sprintf("plural %v, record first", plural), 20)
	}
}

// PrepareSelect adds a package the book doesn't keep as one reviewed change:
// its copy and its selection.
func TestPrepareSelectCopiesWhatTheSelectionNeeds(t *testing.T) {
	b, d, _ := reviewBook(t, false, true)
	if _, err := PrepareSelect(b, d.dist(), []string{"review@1", "review@2"}); err == nil {
		t.Fatal("two versions of one package selected")
	}
	plan, err := PrepareSelect(b, d.dist(), []string{"review@2"})
	if err != nil || !plan.Preview.CanApply || !reflect.DeepEqual(plan.Preview.Copies, []string{"review@2"}) {
		t.Fatal(plan, err)
	}
	before := sources(t, b.Root)
	mustWrite(t, filepath.Join(b.Root, "filings", "new.md"), "---\nsource: {overlay: review@1, recipe: review.sum}\n---\n")
	if _, err := ApplyPlan(b, d.dist(), plan); err == nil || !strings.Contains(err.Error(), "preview again") {
		t.Fatal("a plan applied to changed inputs", err)
	}
	if err := os.Remove(filepath.Join(b.Root, "filings", "new.md")); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, sources(t, b.Root)) {
		t.Fatal("a refused plan wrote the book")
	}
	p, err := ApplyPlan(b, d.dist(), plan)
	if err != nil || !p.Applied {
		t.Fatal(p, err)
	}
	if _, err := (overlay.BookSource{FS: os.DirFS(b.Root), PublicKey: b.PublicKey}).Read("review@2"); err != nil {
		t.Fatal("the copy wasn't kept", err)
	}
}
