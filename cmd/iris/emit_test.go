package main

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"math"
	"strings"
	"testing"
)

func TestOutputJSONRejectsCollidingNames(t *testing.T) {
	value := struct {
		Old int `json:"fiscal_year"`
		New int `json:"fiscalYear"`
	}{Old: 2026, New: 2027}
	if _, err := marshalOutputJSON(value); err == nil || !strings.Contains(err.Error(), "collide") {
		t.Fatal("ambiguous output must fail rather than silently lose a field", err)
	}
}

func TestOutputJSONHonorsEmbeddedJSONNamesAndOmission(t *testing.T) {
	type inner struct {
		ID int64 `json:"server_id"`
	}
	type outer struct {
		*inner
		ID string `json:"id"`
	}
	for _, value := range []outer{{inner: &inner{ID: math.MaxInt64}, ID: "local"}, {ID: "local"}} {
		raw, err := marshalOutputJSON(value)
		if err != nil {
			t.Fatal(err)
		}
		var result map[string]jsontext.Value
		if err := jsonv2.Unmarshal(raw, &result); err != nil || string(result["id"]) != `"local"` {
			t.Fatal(string(raw), err)
		}
		if value.inner != nil && string(result["serverId"]) != "9223372036854775807" || value.inner == nil && len(result) != 1 {
			t.Fatal("Go field shadowing or nil embedding changed JSON fields", string(raw))
		}
	}
}
