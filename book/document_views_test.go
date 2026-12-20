package book

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func composedMap(t *testing.T, d *Document, set ViewSet, names []string, policy ViewConflictPolicy) map[string]any {
	t.Helper()
	data, err := d.ResolveViews(set, names, policy)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := yaml.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestComposeExplicitViewOverrides(t *testing.T) {
	d := testDocument(t, FileBook, `shared: root
settings: {root: true, count: 99}
views:
  - view: first
    default: true
    settings: {count: 0}
  - view: second
    settings: {enabled: false}
  - view: third
    shared: third
`)
	set, err := d.BookViews()
	if err != nil {
		t.Fatal(err)
	}
	before, _ := d.Serialize()
	for _, names := range [][]string{{"first", "second"}, {"second", "first"}} {
		root := composedMap(t, d, set, names, "")
		if !reflect.DeepEqual(root["settings"], map[string]any{"root": true, "count": 0, "enabled": false}) || root["shared"] != "root" {
			t.Fatal(root)
		}
	}
	// An explicitly selected view inherits the root, not the default's patch.
	root := composedMap(t, d, set, []string{"second"}, "")
	if root["settings"].(map[string]any)["count"] != 99 {
		t.Fatal("default payload leaked into explicit selection", root)
	}
	if composedMap(t, d, set, nil, "")["settings"].(map[string]any)["count"] != 0 {
		t.Fatal("omitted selection did not use default")
	}
	after, _ := d.Serialize()
	if string(before) != string(after) {
		t.Fatal("composition mutated source")
	}
}

func TestViewConflictValuesAndPriority(t *testing.T) {
	for _, tc := range []struct {
		name, first, second, path string
	}{
		{"scalar", "method: fifo", "method: moving-average", "method"},
		{"nested", "settings: {method: fifo}", "settings: {method: specific}", "settings.method"},
		{"null", "schedule: null", "schedule: []", "schedule"},
		{"shape", "settings: {method: fifo}", "settings: null", "settings"},
		{"array", "lines: [{account: A, debit: 1}]", "lines: [{account: B, debit: 1}]", "lines"},
		{"exact large numbers", "amount: 9007199254740992", "amount: 9007199254740993", "amount"},
		{"exact decimals", "amount: 9007199254740992.01", "amount: 9007199254740992.02", "amount"},
		{"same decimals", "amount: 12.30", "amount: 12.3", ""},
		{"same integer", "amount: 0x10", "amount: 16", ""},
		{"same boolean", "enabled: FALSE", "enabled: false", ""},
		{"same null", "schedule: null", "schedule: ~", ""},
		{"same array with map order", "lines: [{account: A, debit: 1}]", "lines: [{debit: 1, account: A}]", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := testDocument(t, FileBook, fmt.Sprintf("views:\n  - view: first\n    default: true\n    %s\n  - view: second\n    %s\n", tc.first, tc.second))
			set, err := d.BookViews()
			if err != nil {
				t.Fatal(err)
			}
			_, err = d.ResolveViews(set, []string{"first", "second"}, "")
			if tc.path == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), `conflicting views "first" and "second" at `+tc.path) || !strings.Contains(err.Error(), FileBook) {
				t.Fatalf("expected conflict at %s, got %v", tc.path, err)
			}
			for _, names := range [][]string{{"first", "second"}, {"second", "first"}} {
				got := composedMap(t, d, set, names, ViewConflictsFirstWins)
				want := composedMap(t, d, set, names[:1], ViewConflictsError)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("%v: got %v, want %v", names, got, want)
				}
			}
		})
	}
}

func TestFirstWinsRetainsNonconflictingLaterFields(t *testing.T) {
	d := testDocument(t, FileBook, `settings: {root: 1}
views:
  - view: first
    default: true
    settings: {method: fifo}
  - view: second
    settings: null
  - view: third
    settings: {method: specific, extra: 2}
`)
	set, err := d.BookViews()
	if err != nil {
		t.Fatal(err)
	}
	root := composedMap(t, d, set, []string{"first", "second", "third"}, ViewConflictsFirstWins)
	if !reflect.DeepEqual(root["settings"], map[string]any{"root": 1, "method": "fifo", "extra": 2}) {
		t.Fatal(root)
	}
	root = composedMap(t, d, set, []string{"second", "first", "third"}, ViewConflictsFirstWins)
	if root["settings"] != nil {
		t.Fatal("earlier null was not preserved", root)
	}
}

func TestRejectInvalidViewCompositionSelection(t *testing.T) {
	d := testDocument(t, FileBook, "views: [{view: first, default: true}, {view: second}]\n")
	set, err := d.BookViews()
	if err != nil {
		t.Fatal(err)
	}
	for _, names := range [][]string{{"first", "missing"}, {"first", "first"}, {""}} {
		if _, err := d.ResolveViews(set, names, ""); err == nil {
			t.Fatal("invalid selection accepted", names)
		}
	}
	if _, err := d.ResolveViews(set, []string{"first"}, "last-wins"); err == nil {
		t.Fatal("unknown conflict policy accepted")
	}
}
