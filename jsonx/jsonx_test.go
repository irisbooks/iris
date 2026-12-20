package jsonx

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"math"
	"testing"
	"time"
)

type goldenLine struct {
	Account string         `json:"account"`
	Amount  int64          `json:"amount"`
	Side    string         `json:"side,omitempty"`
	Posted  bool           `json:"posted,omitzero"`
	Scale   uint           `json:"scale,omitzero"`
	Tags    []string       `json:"tags"`
	Extra   map[string]any `json:"extra"`
	Raw     jsontext.Value `json:"raw,omitempty"`
}

type goldenFixture struct {
	Path     string         `json:"path"`
	Date     time.Time      `json:"date"`
	Lines    []goldenLine   `json:"lines"`
	Floats   []float64      `json:"floats"`
	Big      uint64         `json:"big"`
	Min      int64          `json:"min"`
	Bytes    []byte         `json:"bytes"`
	NilBytes []byte         `json:"nil_bytes"`
	Text     string         `json:"text"`
	Keys     map[string]int `json:"keys"`
	Empty    []int          `json:"empty"`
	Numbers  []Number       `json:"numbers"`
}

// The expected bytes were produced by encoding/json v1 from the same value.
// Hashes recorded in books depend on them; a Go release that changes any of
// them must fail here, not in a replayed result.
const (
	goldenCompact  = "{\"path\":\"journals/2026-11/2026-11-08-仕訳.md\",\"date\":\"2026-11-08T09:30:00.123456789+09:00\",\"lines\":[{\"account\":\"ASSET#CURRENT#DEPOSIT#SBI\",\"amount\":10000,\"side\":\"D\",\"tags\":null,\"extra\":{\"a\":[\"x\",null,true],\"m\":{\"b\":\"\\u003c\\u0026\\u003e\",\"仕\":1},\"z\":1.5},\"raw\":{\"k\":[1,2],\"h\":\"\\u003cb\\u003e\"}},{\"account\":\"INCOME#SALES\",\"amount\":-10000,\"posted\":true,\"scale\":2,\"tags\":[],\"extra\":null}],\"floats\":[0,0.1,-2.5,100000000000000000000,1e+21,0.000001,1e-7,123456789.125,1.7976931348623157e+308,5e-324],\"big\":18446744073709551615,\"min\":-9223372036854775808,\"bytes\":\"cmVjZWlwdAD/\",\"nil_bytes\":null,\"text\":\"a\\u003cb\\u003e\\u0026c \\u2028\\u2029 \\\"q\\\" \\\\ \\t\\n é 𠀀 ！\",\"keys\":{\"B\":6,\"a\":3,\"仕訳\":4,\"\ue000\":5,\"！\":1,\"𠀀\":2},\"empty\":[],\"numbers\":[1.50,9007199254740993,1e-400,-0]}"
	goldenIndented = "{\n  \"account\": \"INCOME#SALES\",\n  \"amount\": -10000,\n  \"posted\": true,\n  \"scale\": 2,\n  \"tags\": [],\n  \"extra\": null\n}"
)

func goldenValue() goldenFixture {
	return goldenFixture{
		Path: "journals/2026-11/2026-11-08-仕訳.md",
		Date: time.Date(2026, 11, 8, 9, 30, 0, 123456789, time.FixedZone("JST", 9*3600)),
		Lines: []goldenLine{
			{Account: "ASSET#CURRENT#DEPOSIT#SBI", Amount: 10000, Side: "D", Tags: nil, Extra: map[string]any{"z": 1.5, "a": []any{"x", nil, true}, "m": map[string]any{"仕": 1, "b": "<&>"}}, Raw: jsontext.Value(`{ "k" : [1, 2] , "h":"<b>" }`)},
			{Account: "INCOME#SALES", Amount: -10000, Posted: true, Scale: 2, Tags: []string{}, Extra: nil},
		},
		Floats:  []float64{0, 0.1, -2.5, 1e20, 1e21, 1e-6, 1e-7, 123456789.125, math.MaxFloat64, math.SmallestNonzeroFloat64},
		Big:     math.MaxUint64,
		Min:     math.MinInt64,
		Bytes:   []byte("receipt\x00\xff"),
		Text:    "a<b>&c    \"q\" \\ \t\n é 𠀀 ！",
		Keys:    map[string]int{"！": 1, "\U00020000": 2, "a": 3, "仕訳": 4, "": 5, "B": 6},
		Empty:   []int{},
		Numbers: []Number{"1.50", "9007199254740993", "1e-400", "-0"},
	}
}

func TestMarshalKeepsV1Bytes(t *testing.T) {
	v := goldenValue()
	for range 20 { // map order must not depend on the run
		got, err := Marshal(v)
		if err != nil || string(got) != goldenCompact {
			t.Fatalf("compact bytes changed (%v):\n got %s\nwant %s", err, got, goldenCompact)
		}
	}
	got, err := Marshal(v.Lines[1], jsontext.WithIndent("  "))
	if err != nil || string(got) != goldenIndented {
		t.Fatalf("indented bytes changed (%v):\n got %s\nwant %s", err, got, goldenIndented)
	}
}

type lenientValue struct {
	Views   jsontext.Value `json:"views,omitempty"`
	Kept    jsontext.Value `json:"kept,omitempty"`
	Name    string         `json:"name"`
	Elapsed time.Duration  `json:"elapsed"`
	Extra   map[string]any `json:"extra"`
}

// v2 refuses these by default; v1 encoded them, and these bytes are v1's.
const goldenLenient = "{\"kept\":{\"a\":\"\\u003cb\\u003e\"},\"name\":\"receipt �.pdf\",\"elapsed\":1500000000,\"extra\":{\"note\":\"x�\",\"wait\":2000000000}}"

func TestMarshalEncodesWhatV1Encoded(t *testing.T) {
	v := lenientValue{Views: jsontext.Value(""), Kept: jsontext.Value(`{ "a" : "<b>" }`), Name: "receipt \xff.pdf",
		Elapsed: 1500 * time.Millisecond, Extra: map[string]any{"wait": 2 * time.Second, "note": "x\xfe"}}
	got, err := Marshal(v)
	if err != nil || string(got) != goldenLenient {
		t.Fatalf("lenient bytes changed (%v):\n got %s\nwant %s", err, got, goldenLenient)
	}
}

func TestExactNumbers(t *testing.T) {
	var got map[string]any
	if err := jsonv2.Unmarshal([]byte(`{"big":9007199254740993,"list":[1.50,"x",{"n":-0}],"s":"7"}`), &got, ExactNumbers); err != nil {
		t.Fatal(err)
	}
	if got["big"] != Number("9007199254740993") || got["s"] != "7" {
		t.Fatalf("top-level values: %#v", got)
	}
	list := got["list"].([]any)
	if list[0] != Number("1.50") || list[1] != "x" || list[2].(map[string]any)["n"] != Number("-0") {
		t.Fatalf("nested values: %#v", list)
	}
	if out, err := Marshal(got); err != nil || string(out) != `{"big":9007199254740993,"list":[1.50,"x",{"n":-0}],"s":"7"}` {
		t.Fatalf("round trip: %s %v", out, err)
	}
	if _, err := Marshal(Number("1.")); err == nil {
		t.Fatal("invalid literal encoded")
	}
}
