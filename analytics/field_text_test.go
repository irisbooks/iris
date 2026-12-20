package analytics

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
)

func TestFieldTextRetainsNumericLexemesPointersAndCompoundGrain(t *testing.T) {
	raw, err := book.EncodeExtraJSON(map[string]any{
		"a/b":   map[string]any{"~quoted\"\\": jsonx.Number("1e-400")},
		"array": []any{jsonx.Number("123456789012345678901234567890"), jsonx.Number("0e-400")},
	})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := fieldValueText(raw)
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]string
	if err := jsonv2.Unmarshal(encoded, &values); err != nil {
		t.Fatal(err)
	}
	for pointer, want := range map[string]string{
		`/a~1b/~0quoted"\`: "1e-400",
		"/array/0":         "123456789012345678901234567890",
		"/array/1":         "0e-400",
		"/array":           "[123456789012345678901234567890,0e-400]",
	} {
		if values[pointer] != want {
			t.Fatal("lost exact field data", pointer, values[pointer], want)
		}
	}
	if len(values) != 5 {
		t.Fatal("unexpected source field count", values)
	}
}

func TestFieldTextRejectsExcessiveExpansion(t *testing.T) {
	value := `"` + strings.Repeat("x", 256<<10) + `"`
	for index := 0; index < 17; index++ {
		value = `{"nested":` + value + `}`
	}
	if _, err := fieldValueText(jsontext.Value(value)); err == nil {
		t.Fatal("field text expansion was unbounded")
	}
}
