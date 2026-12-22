package analytics

import (
	"regexp"
	"strings"
)

// TableColumns is one table of the DuckDB file with its columns as
// schema.sql declares them ("book_id VARCHAR").
type TableColumns struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
}

var (
	createTable = regexp.MustCompile(`(?s)CREATE TABLE (\w+) \((.*?)\);`)
	// column is what stands between commas, not counting those of a type,
	// DECIMAL(38, 18).
	column     = regexp.MustCompile(`(?:[^,(]|\([^)]*\))+`)
	primaryKey = regexp.MustCompile(`(?s),?\s*PRIMARY KEY \([^)]*\)`)
)

// SchemaTables lists the file's tables, read from schema.sql itself so the
// list can't drift from the file. It is for a reader that can't open the
// file, such as an assistant writing SQL for the person who will.
func SchemaTables() []TableColumns {
	var out []TableColumns
	for _, m := range createTable.FindAllStringSubmatch(SchemaSQL, -1) {
		table := TableColumns{Name: m[1]}
		for _, text := range column.FindAllString(primaryKey.ReplaceAllString(m[2], ""), -1) {
			if text = strings.Join(strings.Fields(text), " "); text != "" {
				table.Columns = append(table.Columns, text)
			}
		}
		out = append(out, table)
	}
	return out
}
