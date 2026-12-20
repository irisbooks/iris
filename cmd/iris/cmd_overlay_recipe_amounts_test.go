package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
)

// A schedule's amounts leave the engine as decimal strings at the book
// currency's scale, as the asset file records them, in JSON and in text.
func TestRecipeScheduleAmountsAreDecimals(t *testing.T) {
	res := &overlay.RecipeResult{
		Recipe: &overlay.Recipe{ID: "x.schedule", Output: overlay.OutputSchedule},
		Rows: []book.ScheduleRow{
			{Period: book.Month{Time: time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)}, Amount: 5499},
			{Period: book.Month{Time: time.Date(2028, 3, 1, 0, 0, 0, 0, time.UTC)}, Amount: 5},
		},
	}
	out := recipeResultJSON(res, "", 2)
	rows := out["rows"].([]map[string]any)
	if rows[0]["amount"] != "54.99" || rows[1]["amount"] != "0.05" || out["total"] != "55.04" {
		t.Fatalf("rows = %v, total = %v", rows, out["total"])
	}
	var text bytes.Buffer
	printRecipeResult(&text, res, 2)
	if !strings.Contains(text.String(), "54.99") || !strings.Contains(text.String(), "total     55.04") {
		t.Fatalf("text:\n%s", text.String())
	}
}
