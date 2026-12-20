package analytics

import (
	"context"
	jsonv2 "encoding/json/v2"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/irisbooks/iris/book"
)

func TestObservedFieldDiscoveryRetainsScopePointersLiteralSearchAndGrain(t *testing.T) {
	if _, err := exec.LookPath("duckdb"); err != nil {
		t.Skip("native DuckDB required for field discovery")
	}
	in := goldenInput()
	in.Books[0].Assets = []book.Asset{{FilePath: "assets/private.md", Extra: map[string]any{"private": true}}}
	in.Books[1].Assets = []book.Asset{
		{FilePath: "assets/a.md", Extra: map[string]any{"amount": 42, "100%literal": true, "nested": map[string]any{"a/b": nil}, "items": []any{1, 2}, "line\nkey": "value"}},
		{FilePath: "assets/b.md", Extra: map[string]any{"amount": "42"}},
	}
	data, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "paths.duckdb")
	if err := Export(context.Background(), "", file, data); err != nil {
		t.Fatal(err)
	}
	type field struct {
		Pointer string `json:"pointer"`
		Count   string `json:"record_count"`
	}
	query := func(search string, limit, offset string) []field {
		t.Helper()
		raw, err := exec.Command("duckdb", "-readonly", "-json", file, "-c", "PREPARE paths AS "+FieldPathsSQL+" EXECUTE paths('[\"b25\"]','asset',"+sqlLiteral(search)+","+limit+","+offset+");").CombinedOutput()
		if err != nil {
			t.Fatal(err, string(raw))
		}
		var out []field
		if len(raw) != 0 {
			if err := jsonv2.Unmarshal(raw, &out); err != nil {
				t.Fatal(err, string(raw))
			}
		}
		return out
	}
	want := []field{{"/100%literal", "1"}, {"/amount", "2"}, {"/items", "1"}, {"/items/0", "1"}, {"/items/1", "1"}, {"/line\nkey", "1"}, {"/nested", "1"}, {"/nested/a~1b", "1"}}
	if got := query("", "100", "0"); !reflect.DeepEqual(got, want) {
		t.Fatal("scope/record grain/path escaping changed", got)
	}
	if got := query("%", "100", "0"); !reflect.DeepEqual(got, want[:1]) {
		t.Fatal("literal search became a pattern", got)
	}
	if got := query("", "2", "1"); !reflect.DeepEqual(got, want[1:3]) {
		t.Fatal("discovery page is not stable", got)
	}
	if got := query("AMOUNT", "100", "0"); len(got) != 0 {
		t.Fatal("search lost its case-sensitive contract", got)
	}
	if got := query("'); DROP TABLE record_fields; --", "100", "0"); len(got) != 0 {
		t.Fatal("source-looking search affected the query", got)
	}
}
