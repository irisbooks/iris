package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/mcp"
	"github.com/irisbooks/iris/overlay"
)

// writeFilingResult records a figures recipe's result as a filing under
// filings/. The period is taken from the recipe's `from` / `to` params
// when they parse as dates. The body is a human-readable table of the
// same figures, for the reviewer.
func writeFilingResult(bookPath string, cfg book.Config, rel string, res *overlay.RecipeResult) (string, error) {
	f, err := filingRecord(rel, res)
	if err != nil {
		return "", err
	}
	abs := filepath.Join(bookPath, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", err
	}
	if err := book.WriteFiling(abs, f); err != nil {
		return "", err
	}
	return rel, nil
}

// filingRecord is the filing a figures recipe's result is recorded as at rel.
func filingRecord(rel string, res *overlay.RecipeResult) (book.Filing, error) {
	if !strings.HasPrefix(rel, book.DirFilings+"/") || !strings.HasSuffix(rel, ".md") {
		return book.Filing{}, fmt.Errorf("a figures recipe is recorded as %s/<name>.md, not %s", book.DirFilings, rel)
	}
	f := book.Filing{
		SchemaVersion: book.SchemaVersion,
		Filing:        res.Recipe.ID,
		Source:        res.Source,
		Figures:       res.Figures,
	}
	if from, ok := paramDate(res.Source.Params["from"]); ok {
		f.Period.From = from
	}
	if to, ok := paramDate(res.Source.Params["to"]); ok {
		f.Period.To = to
	}
	keys := make([]string, 0, len(res.Figures))
	for k := range res.Figures {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\nRecorded by `iris overlay recipe %s` under %s. Re-run the recipe to refresh; `iris validate` replays it and refuses stale figures.\n\n| figure | value |\n| --- | --- |\n", res.Recipe.ID, res.Recipe.ID, res.Source.Overlay)
	for _, k := range keys {
		fmt.Fprintf(&b, "| %s | %v |\n", k, res.Figures[k])
	}
	f.Body = b.String()
	return f, nil
}

func paramDate(v any) (book.Date, bool) {
	s, ok := v.(string)
	if !ok {
		return book.Date{}, false
	}
	t, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	if err != nil {
		return book.Date{}, false
	}
	return book.Date{Time: t}, true
}

// jsonResult renders a value as an MCP tool result.
func jsonResult(v any) mcp.ToolResult {
	b, err := marshalOutputJSON(v)
	if err != nil {
		return mcp.ToolResult{Text: "iris: internal error encoding result: " + err.Error(), IsError: true}
	}
	return mcp.ToolResult{Text: string(b)}
}
