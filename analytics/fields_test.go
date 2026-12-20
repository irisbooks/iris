package analytics

import (
	"context"
	jsonv2 "encoding/json/v2"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
)

func TestPassiveFieldsRetainOriginalGrainAndPrecision(t *testing.T) {
	in := goldenInput()
	b := &in.Books[1]
	b.Assets = []book.Asset{{FilePath: "assets/2025/equipment.md", Extra: map[string]any{"amount": int64(9007199254740993), "nothing": nil, "items": []any{1, 2}}}}
	b.Config.Extra["evidence"] = map[string]any{"amount": jsonx.Number("9007199254740993"), "nothing": nil}
	// Put a cash line before a commodity line: inventory processing reorders
	// them, while passive source identity must retain indices 0 and 1.
	b.Journals[1].Lines[0], b.Journals[1].Lines[1] = b.Journals[1].Lines[1], b.Journals[1].Lines[0]
	b.Journals[1].Lines[0].Extra = map[string]any{"amount": jsonx.Number("9007199254740993"), "nothing": nil, "items": []any{1, 2}, "x'); DROP TABLE journal_lines; --": "literal", "line\nkey": jsonx.Number("1e-400")}
	b.Journals[1].Lines[1].Extra = map[string]any{"amount": "9007199254740993"}
	data, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("duckdb"); err != nil {
		t.Skip("native DuckDB required for export/query parity")
	}
	file := filepath.Join(t.TempDir(), "fields.duckdb")
	if err := Export(context.Background(), "", file, data); err != nil {
		t.Fatal(err)
	}
	query := func(sql string) string {
		t.Helper()
		raw, err := exec.Command("duckdb", "-readonly", "-json", file, "-c", sql).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, raw)
		}
		return string(raw)
	}
	values := query("PREPARE fields AS " + FieldValuesSQL + " EXECUTE fields('[\"b25\"]','journal_line','/amount',NULL,100,0);")
	if !strings.Contains(values, `"integer_value":"9007199254740993"`) || !strings.Contains(values, `"value_type":"varchar"`) {
		t.Fatalf("lost numeric type or precision: %s", values)
	}
	assetValues := query("PREPARE fields AS " + FieldValuesSQL + " EXECUTE fields('[\"b25\"]','asset','/amount',NULL,100,0);")
	if !strings.Contains(assetValues, `"integer_value":"9007199254740993"`) || !strings.Contains(assetValues, `"line_index":-1`) {
		t.Fatal("asset source grain or precision lost", assetValues)
	}
	joined := query(`SELECT l.account, l.line_index, f.extra->>'/amount' AS amount FROM journal_lines l JOIN record_fields f ON f.book_id=l.book_id AND f.path=l.source AND f.line_index=l.line_index AND f.kind='journal_line' WHERE l.book_id='b25' AND l.source='journals/buy.md' ORDER BY l.line_index`)
	var rows []struct {
		Account   string `json:"account"`
		LineIndex int    `json:"line_index"`
		Amount    string `json:"amount"`
	}
	if err := jsonv2.Unmarshal([]byte(joined), &rows); err != nil || len(rows) != 2 || rows[0].Account != "Assets:Cash" || rows[0].LineIndex != 0 || rows[1].Account != "Assets:Fund" || rows[1].LineIndex != 1 {
		t.Fatalf("source identity changed during unit-first processing: %s %v", joined, err)
	}
	groups := query("PREPARE groups AS " + FieldGroupsSQL + " EXECUTE groups('[\"b25\"]','journal_line','/amount',100);")
	if !strings.Contains(groups, `"integer_sum":"9007199254740993"`) || !strings.Contains(groups, `"value_type":"missing"`) {
		t.Fatalf("typed aggregation: %s", groups)
	}
	arrays := query("PREPARE groups AS " + FieldGroupsSQL + " EXECUTE groups('[\"b25\"]','journal_line','/items',100);")
	if !strings.Contains(arrays, `"value_type":"compound"`) || !strings.Contains(arrays, `"record_count":"1"`) {
		t.Fatalf("array expanded accounting grain: %s", arrays)
	}
	control := query("PREPARE fields AS " + FieldValuesSQL + " EXECUTE fields('[\"b25\"]','journal_line','/line\nkey',NULL,100,0);")
	if !strings.Contains(control, `"value_json":"1e-400"`) {
		t.Fatal("field pointer control character lost source text", control)
	}
}

func TestPassiveFieldBudgetFailsExplicitly(t *testing.T) {
	in := goldenInput()
	in.Books[0].Journals[0].Lines[0].Extra = map[string]any{"too_large": strings.Repeat("x", book.MaxExtraJSONBytes)}
	if _, err := Compile(in); err == nil || !strings.Contains(err.Error(), "extension data exceeds") {
		t.Fatal("oversized extension accepted", err)
	}
}

func TestFractionalGroupsAreApproximateAndRangeFailuresStayVisible(t *testing.T) {
	if _, err := exec.LookPath("duckdb"); err != nil {
		t.Skip("native DuckDB required for fractional query parity")
	}
	in := goldenInput()
	for index, value := range []any{jsonx.Number("0.1"), jsonx.Number("0.1"), jsonx.Number("-1.25"), jsonx.Number("1e-400"), jsonx.Number("1e308"), jsonx.Number("1e308"), jsonx.Number("2e308"), jsonx.Number("0e-400"), "0.1", nil, []any{0.1, 0.2}} {
		in.Books[1].Assets = append(in.Books[1].Assets, book.Asset{FilePath: fmt.Sprintf("assets/%d.md", index), Extra: map[string]any{"fraction": value}})
	}
	in.Books[1].Assets = append(in.Books[1].Assets, book.Asset{FilePath: "assets/missing.md", Extra: map[string]any{}})
	data, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "fractional.duckdb")
	if err := Export(context.Background(), "", file, data); err != nil {
		t.Fatal(err)
	}
	raw, err := exec.Command("duckdb", "-readonly", "-json", file, "-c", "PREPARE groups AS "+FieldGroupsSQL+" EXECUTE groups('[\"b25\"]','asset','/fraction',100);").CombinedOutput()
	if err != nil {
		t.Fatal(err, string(raw))
	}
	var groups []struct {
		Type   string  `json:"value_type"`
		Value  *string `json:"value_json"`
		Count  string  `json:"record_count"`
		Exact  *string `json:"integer_sum"`
		Sum    *string `json:"fractional_sum"`
		Status *string `json:"sum_status"`
	}
	if err := jsonv2.Unmarshal(raw, &groups); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, group := range groups {
		value := "missing"
		if group.Value != nil {
			value = *group.Value
		}
		seen[value] = true
		switch value {
		case "0.1", "-1.25", "0e-400":
			want := map[string]string{"0.1": "0.2", "-1.25": "-1.25", "0e-400": "0.0"}[value]
			if group.Sum == nil || *group.Sum != want || group.Status == nil || *group.Status != "approximate" || group.Exact != nil {
				t.Fatalf("fractional result was coerced/rounded without disclosure: %+v", group)
			}
		case "1e-400", "1e308", "2e308":
			if group.Sum != nil || group.Status == nil || *group.Status != "out_of_range" {
				t.Fatalf("underflow/overflow was silently used: %+v", group)
			}
		default:
			if group.Sum != nil || group.Status != nil || group.Exact != nil || group.Count != "1" {
				t.Fatalf("nonnumeric value %s was coerced or expanded: %s", value, string(raw))
			}
		}
	}
	if len(seen) != 10 || !seen["missing"] || !seen[`"0.1"`] || !seen["[0.1,0.2]"] {
		t.Fatal("lost typed groups/source grain", string(raw))
	}
}

func TestFieldGroupsKeepIntegersBeyondJSONNativeWidthExact(t *testing.T) {
	if _, err := exec.LookPath("duckdb"); err != nil {
		t.Skip("native DuckDB required for exact integer groups")
	}
	in := goldenInput()
	for index, value := range []string{"123456789012345678901234567890", "123456789012345678901234567890", "1234567890123456789012345678901234567890"} {
		in.Books[1].Assets = append(in.Books[1].Assets, book.Asset{FilePath: fmt.Sprintf("assets/%d.md", index), Extra: map[string]any{"amount": jsonx.Number(value)}})
	}
	data, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "integers.duckdb")
	if err := Export(context.Background(), "", file, data); err != nil {
		t.Fatal(err)
	}
	raw, err := exec.Command("duckdb", "-readonly", "-json", file, "-c", "PREPARE groups AS "+FieldGroupsSQL+" EXECUTE groups('[\"b25\"]','asset','/amount',100);").CombinedOutput()
	if err != nil {
		t.Fatal(err, string(raw))
	}
	var groups []struct {
		Type   string  `json:"value_type"`
		Value  string  `json:"value_json"`
		Sum    *string `json:"integer_sum"`
		Status string  `json:"sum_status"`
	}
	if err := jsonv2.Unmarshal(raw, &groups); err != nil || len(groups) != 2 {
		t.Fatal(err, string(raw))
	}
	if groups[0].Type != "ubigint" || groups[0].Value != "123456789012345678901234567890" || groups[0].Sum == nil || *groups[0].Sum != "246913578024691357802469135780" || groups[0].Status != "exact" {
		t.Fatal("large integer became approximate", string(raw))
	}
	if groups[1].Value != "1234567890123456789012345678901234567890" || groups[1].Sum != nil || groups[1].Status != "out_of_range" {
		t.Fatal("unsupported integer width was hidden", string(raw))
	}
}
