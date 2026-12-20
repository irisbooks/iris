package overlay

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// TestGolden runs the tests/*.yaml of every embedded version — the
// enforcement for the published layer (see tests.go). Old versions keep
// passing on the current engine because bindings and primitives never
// change output for an existing input (overlay.go, BindingsVersion).
func TestGolden(t *testing.T) {
	pins := EmbeddedPins()
	if len(pins) == 0 {
		t.Fatal("no embedded overlays")
	}
	for _, pin := range pins {
		ov, err := EmbeddedVersion(pin)
		if err != nil || ov == nil {
			t.Fatalf("load %s: %v", pin, err)
		}
		results, err := ov.Tests(RunContext{})
		if err != nil {
			t.Fatal(err)
		}
		if len(results) == 0 {
			t.Errorf("overlay %s ships no golden cases", pin)
		}
		for _, r := range results {
			t.Run(pin+"/"+r.Suite+"/"+r.Name, func(t *testing.T) {
				if !r.Passed() {
					t.Error(strings.Join(r.Failures, "\n"))
				}
			})
		}
	}
}

// A suite may run alongside exact embedded pins: here a package with no
// calculations of its own checks a vest-then-partial-sale chain against the
// released securities basis recipe.
func TestSuitePackagesRunAlongsideEmbeddedReleases(t *testing.T) {
	// The suites below were written for this release and pass its inputs exactly.
	basis := "jp-securities-basis@2026.11.4"
	suiteFor := func(packages string) fstest.MapFS {
		return fstest.MapFS{
			"flow/overlay.yaml": {Data: []byte("id: flow\nversion: 1\nregion: JP\n")},
			"flow/tests/chain.yaml": {Data: []byte(`packages: ` + packages + `
book:
  schema_version: 1
  region: JP
  currency: JPY
  scale: 0
  fiscal_year: 2026
  fiscal_start_month: 1
  units: [{symbol: EXMP, scale: 0}]
  jp_securities_basis: {scope_confirmed: true, account_regime: ordinary-listed-shares, acquisition_fees_capitalized: true, accounts: ['Assets:EXMP'], commodities: [EXMP], settlement_accounts: ['Assets:USD'], fee_accounts: ['Expenses:ShareFees'], gain_account: 'Income:Shares'}
cases:
  - name: two vests then a partial sale use the averaged, rounded-up unit cost
    recipe: {id: jp-securities-basis.basis, params: {scope_confirmed: true, from: '2026-01-01', to: '2026-12-31'}}
    figures: {taxable_gain: 19404, acquisition_cost: 310596, remaining_allocation_cost: 129415}
    journals: &year
      - &vest {schema_version: 1, date: 2026-05-15, status: posted, lines: [{account: 'Assets:EXMP', debit: 250005, quantity: 10, unit: EXMP}, {account: 'Income:RSU', credit: 250005}]}
      - {schema_version: 1, date: 2026-08-15, status: posted, lines: [{account: 'Assets:EXMP', debit: 190003, quantity: 7, unit: EXMP}, {account: 'Income:RSU', credit: 190003}]}
      - {schema_version: 1, date: 2026-08-16, status: posted, lines: [{account: 'Assets:EXMP', credit: 310594, quantity: 12, unit: EXMP}, {account: 'Assets:USD', debit: 330000, quantity: 2200, unit: USD}, {account: 'Income:Shares', credit: 19406}]}
  - name: an aliased journal list is the same ledger
    recipe: {id: jp-securities-basis.basis, params: {scope_confirmed: true, from: '2026-01-01', to: '2026-12-31'}}
    figures: {taxable_gain: 19404, acquisition_cost: 310596, remaining_allocation_cost: 129415}
    journals: *year
  - name: an aliased journal is the same journal
    recipe: {id: jp-securities-basis.basis, params: {scope_confirmed: true, from: '2026-01-01', to: '2026-12-31'}}
    figures: {taxable_gain: 0, acquisition_cost: 0, remaining_allocation_cost: 250005}
    journals: [*vest]
`)},
		}
	}
	run := func(packages string, from ...Source) []CaseResult {
		t.Helper()
		fsys := suiteFor(packages)
		ov, err := Load(fsys, "flow")
		if err != nil {
			t.Fatal(err)
		}
		rc := RunContext{}
		if len(from) > 0 {
			rc.Packages = from[0]
		}
		results, err := RunSuites(fsys, "flow", ov, rc)
		if err != nil || len(results) != 3 {
			t.Fatalf("results %+v, %v", results, err)
		}
		return results
	}
	for _, r := range run("[" + basis + "]") {
		if !r.Passed() {
			t.Fatalf("%s: %v", r.Name, r.Failures)
		}
	}
	if r := run("[]"); r[0].Passed() {
		t.Fatal("chain case passed without the package whose recipe it calls")
	}
	for packages, want := range map[string]string{
		"[jp-securities-basis@1999.1.1]": "built into this iris",
		"[" + basis + ", " + basis + "]": "listed with",
	} {
		if r := run(packages); r[0].Passed() || !strings.Contains(strings.Join(r[0].Failures, " "), want) {
			t.Errorf("packages %s: %v", packages, r[0].Failures)
		}
	}
	// A version this iris doesn't carry comes from the source the caller gives
	// (a Book's copies, the download cache); another version never substitutes.
	elsewhere := pinSource{"jp-securities-basis@2099.01.1": versionedCopy(t, basis, "2099.01.1")}
	for _, r := range run("[jp-securities-basis@2099.01.1]", elsewhere) {
		if !r.Passed() {
			t.Fatalf("%s: %v", r.Name, r.Failures)
		}
	}
	wrong := pinSource{"jp-securities-basis@2099.01.1": versionedCopy(t, basis, "2099.02.1")}
	if r := run("[jp-securities-basis@2099.01.1]", wrong); r[0].Passed() || !strings.Contains(strings.Join(r[0].Failures, " "), "answered") {
		t.Fatal("another version substituted", r[0].Failures)
	}
}

type pinSource map[string]*Overlay

func (s pinSource) Lookup(pin string) (*Overlay, error) {
	if o, ok := s[pin]; ok {
		return o, nil
	}
	return nil, ErrPinUnavailable
}

// versionedCopy is the embedded pin's package with its version set to version:
// a stand-in for a release this iris doesn't carry.
func versionedCopy(t *testing.T, pin, version string) *Overlay {
	t.Helper()
	id, _ := ParsePin(pin)
	tree := fstest.MapFS{}
	catalog := CatalogFS()
	err := fs.WalkDir(catalog, pin, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(catalog, p)
		if err != nil {
			return err
		}
		name := id + strings.TrimPrefix(p, pin)
		if name == id+"/overlay.yaml" {
			data = regexp.MustCompile(`(?m)^version: .*$`).ReplaceAll(data, []byte("version: "+version))
		}
		tree[name] = &fstest.MapFile{Data: data}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	o, err := Load(tree, id)
	if err != nil {
		t.Fatal(err)
	}
	return o
}
