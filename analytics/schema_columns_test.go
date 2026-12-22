package analytics

import (
	"slices"
	"strings"
	"testing"
)

// Every table the exporter writes is described, each column with a name and
// a type, and none swallowed a constraint or a neighbouring statement.
func TestSchemaTablesDescribesEveryExportedTable(t *testing.T) {
	tables := SchemaTables()
	byName := map[string][]string{}
	for _, table := range tables {
		byName[table.Name] = table.Columns
	}
	all := Dataset{Generation: []Generation{{}}, Sources: []Source{{}}, Lines: []Line{{}}, States: []State{{}}, Prices: []Price{{}}, Coverage: []Coverage{{}}, RecordFields: []RecordFields{{}}}
	for _, exported := range all.Tables() {
		columns := byName[exported.Name]
		if len(columns) == 0 {
			t.Fatalf("%s is exported but not described: %+v", exported.Name, tables)
		}
		for _, column := range columns {
			column = strings.ReplaceAll(column, "DECIMAL(38, 18)", "DECIMAL")
			if len(strings.Fields(column)) != 2 || strings.ContainsAny(column, "();") || strings.Contains(column, "PRIMARY") {
				t.Errorf("%s: malformed column %q", exported.Name, column)
			}
		}
	}
	if len(tables) != len(all.Tables()) {
		t.Fatalf("described %d tables, the file has %d", len(tables), len(all.Tables()))
	}
	if !slices.Contains(byName["position_states"], "acquisition_cost BIGINT") || !slices.Contains(byName["record_fields"], "value_text JSON") || !slices.Contains(byName["prices"], "price DECIMAL(38, 18)") {
		t.Fatalf("columns: %+v", byName)
	}
}
