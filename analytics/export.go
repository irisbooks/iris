package analytics

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/irisbooks/iris/jsonx"
)

//go:embed schema.sql
var SchemaSQL string

//go:embed history.sql
var HistorySQL string

//go:embed pivot.sql
var PivotSQL string

//go:embed field_values.sql
var FieldValuesSQL string

//go:embed field_groups.sql
var FieldGroupsSQL string

//go:embed field_paths.sql
var FieldPathsSQL string

//go:embed export.sql
var exportSQL string
var exportTemplate = template.Must(template.New("export").Parse(exportSQL))

func sqlLiteral(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// Table is one non-empty table of a Dataset, named as in schema.sql.
type Table struct {
	Name string
	Rows any
}

// Tables lists the Dataset's non-empty tables.
func (d Dataset) Tables() []Table {
	all := []struct {
		name  string
		rows  any
		count int
	}{
		{"generation", d.Generation, len(d.Generation)}, {"sources", d.Sources, len(d.Sources)},
		{"journal_lines", d.Lines, len(d.Lines)}, {"position_states", d.States, len(d.States)},
		{"prices", d.Prices, len(d.Prices)}, {"coverage", d.Coverage, len(d.Coverage)},
		{"record_fields", d.RecordFields, len(d.RecordFields)},
	}
	tables := make([]Table, 0, len(all))
	for _, table := range all {
		if table.count > 0 {
			tables = append(tables, Table{table.name, table.rows})
		}
	}
	return tables
}

// Export invokes an optional native executable without a shell. A closed,
// checkpointed file is published with no WAL sidecar and no partial replacement.
func Export(ctx context.Context, executable, path string, data Dataset) error {
	if executable == "" {
		executable = "duckdb"
	}
	if _, err := exec.LookPath(executable); err != nil {
		return fmt.Errorf("analytics export requires native DuckDB on PATH (or --duckdb): %w", err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(abs); !os.IsNotExist(err) {
		return fmt.Errorf("analytics output already exists or is inaccessible: %s", abs)
	}
	dir, err := os.MkdirTemp(filepath.Dir(abs), ".iris-analytics-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "portfolio.duckdb")
	var script strings.Builder
	script.WriteString(SchemaSQL)
	var imports []struct{ Name, Path string }
	for _, table := range data.Tables() {
		raw, err := jsonx.Marshal(table.Rows)
		if err != nil {
			return err
		}
		name := filepath.Join(dir, table.Name+".json")
		if err = os.WriteFile(name, raw, 0600); err != nil {
			return err
		}
		// Table names are fixed above; only file paths are quoted as literals.
		imports = append(imports, struct{ Name, Path string }{table.Name, sqlLiteral(name)})
	}
	if err = exportTemplate.Execute(&script, imports); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, executable, "-batch", "-bail", file)
	cmd.Stdin = strings.NewReader(script.String())
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	if err = cmd.Run(); err != nil {
		return fmt.Errorf("DuckDB export: %w: %s", err, diagnostics.String())
	}
	if err = os.Chmod(file, 0600); err != nil {
		return err
	}
	// Link is atomic and refuses an output created by another writer since the
	// preflight check. Both names are on the same filesystem.
	if err = os.Link(file, abs); err != nil {
		return fmt.Errorf("publish analytics file: %w", err)
	}
	return nil
}
