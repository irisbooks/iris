-- File paths are SQL-quoted by the exporter; table names come from a fixed list.
{{range .}}COPY {{.Name}} FROM {{.Path}} (FORMAT JSON, ARRAY true);
{{end}}CHECKPOINT;
