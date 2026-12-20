package amountjson

import (
	"math/big"
	"strings"
	"testing"
)

func TestFormat(t *testing.T) {
	for _, c := range []struct {
		minor string
		scale int
		want  string
	}{
		{"5499", 2, "54.99"},
		{"1200", 2, "12.00"},
		{"50", 2, "0.50"},
		{"-5", 2, "-0.05"},
		{"0", 2, "0.00"},
		{"-0", 2, "0.00"},
		{"1200", 0, "1200"},
		{"0", 0, "0"},
		{"-1200", 0, "-1200"},
		{"1", 3, "0.001"},
		{"123456789012345678901234567890", 2, "1234567890123456789012345678.90"},
	} {
		got, err := Format(c.minor, c.scale)
		if err != nil || got != c.want {
			t.Errorf("Format(%q, %d) = %q, %v; want %q", c.minor, c.scale, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "-", "1.5", "1e3", "+5", "12a"} {
		if _, err := Format(bad, 2); err == nil {
			t.Errorf("Format(%q) accepted a non-integer", bad)
		}
	}
}

func TestTrimZeros(t *testing.T) {
	for in, want := range map[string]string{"1234.560000": "1234.56", "5.000000": "5", "1200": "1200", "0.000001": "0.000001"} {
		if got := TrimZeros(in); got != want {
			t.Errorf("TrimZeros(%q) = %q, want %q", in, got, want)
		}
	}
}

type row struct {
	Account string  `json:"account"`
	Debit   int64   `json:"debit" amount:"currency"`
	Prior   *int64  `json:"prior,omitempty" amount:"currency"`
	Values  []int64 `json:"values" amount:"currency"`
	Lines   int     `json:"lines"`
}

type report struct {
	Rows  []row    `json:"rows"`
	Shown string   `json:"total_text"`
	Gone  string   `json:"totalMinor" amount:"omit"`
	Total int64    `json:"total" amount:"currency"`
	Delta int64    `json:"deltaMinor" amount:"currency,as=delta"`
	Big   *big.Int `json:"big" amount:"currency"`
}

func TestRewriteCurrency(t *testing.T) {
	prior := int64(-250)
	got, err := Marshal(report{
		Rows:  []row{{Account: "Assets:Bank", Debit: 5499, Prior: &prior, Values: []int64{1, 200}, Lines: 3}, {Account: "Expenses:Food"}},
		Total: 281488,
		Shown: "2814.88",
		Gone:  "281488",
		Delta: -100,
		Big:   big.NewInt(12345),
	}, At(2))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"big":"123.45","delta":"-1.00","rows":[{"account":"Assets:Bank","debit":"54.99","lines":3,"prior":"-2.50","values":["0.01","2.00"]},{"account":"Expenses:Food","debit":"0.00","lines":0,"values":null}],"total":"2814.88","total_text":"2814.88"}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestRewriteScaleZero(t *testing.T) {
	got, err := Marshal(row{Debit: 1200}, At(0))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `"debit":"1200"`) {
		t.Fatalf("got %s", got)
	}
}

func TestRewriteWithoutScaleFails(t *testing.T) {
	if _, err := Marshal(row{Debit: 1}, nil); err == nil || !strings.Contains(err.Error(), "no currency scale") {
		t.Fatalf("a tagged amount without a scale must fail, got %v", err)
	}
}

type position struct {
	Unit      string `json:"unit"`
	UnitScale int    `json:"unitScale" amountscale:"unit"`
	Quantity  int64  `json:"quantity" amount:"unit"`
	Value     int64  `json:"value" amount:"currency"`
	Price     int64  `json:"valueMicro" amount:"micro,as=price"`
}

type holdings struct {
	CurrencyScale int            `json:"currencyScale" amountscale:"currency"`
	Positions     []position     `json:"positions"`
	Counts        map[string]int `json:"counts"`
}

func TestRewriteScalesFromTheResult(t *testing.T) {
	got, err := Marshal(holdings{CurrencyScale: 0, Positions: []position{
		{Unit: "BTC", UnitScale: 8, Quantity: 50000000, Value: 7500000, Price: 15000000000000},
		{Unit: "AAPL", UnitScale: 0, Quantity: 3, Value: 90000, Price: 30000500000},
	}, Counts: map[string]int{"a": 1}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"counts":{"a":1},"currencyScale":0,"positions":[{"price":"15000000","quantity":"0.50000000","unit":"BTC","unitScale":8,"value":"7500000"},{"price":"30000.5","quantity":"3","unit":"AAPL","unitScale":0,"value":"90000"}]}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

type embedded struct {
	Net int64 `json:"net" amount:"currency"`
}

type outer struct {
	embedded
	Name string         `json:"name"`
	Any  any            `json:"any"`
	Map  map[string]row `json:"map"`
}

func TestRewriteEmbeddedInterfaceAndMap(t *testing.T) {
	got, err := Marshal(&outer{embedded: embedded{Net: 7}, Name: "x", Any: row{Debit: 3}, Map: map[string]row{"k": {Debit: 4}}}, At(2))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`"net":"0.07"`, `"any":{"account":"","debit":"0.03"`, `"map":{"k":{"account":"","debit":"0.04"`} {
		if !strings.Contains(string(got), part) {
			t.Fatalf("missing %s in %s", part, got)
		}
	}
}

func TestUnmarshalIsTheInverse(t *testing.T) {
	prior := int64(-250)
	in := report{Rows: []row{{Account: "Assets:Bank", Debit: 5499, Prior: &prior, Values: []int64{1, 200}, Lines: 3}}, Total: 281488, Delta: -100, Big: big.NewInt(12345)}
	raw, err := Marshal(in, At(2))
	if err != nil {
		t.Fatal(err)
	}
	var back report
	if err := Unmarshal(raw, &back, At(2)); err != nil {
		t.Fatal(err)
	}
	if back.Total != 281488 || back.Delta != -100 || back.Rows[0].Debit != 5499 || *back.Rows[0].Prior != -250 || back.Rows[0].Values[1] != 200 || back.Big.Int64() != 12345 {
		t.Fatalf("round trip lost a value: %+v", back)
	}
	h := holdings{Positions: []position{{Unit: "BTC", UnitScale: 8, Quantity: 50000000, Value: 7500000, Price: 15000000000000}}}
	raw, err = Marshal(h, nil)
	if err != nil {
		t.Fatal(err)
	}
	var hb holdings
	if err := Unmarshal(raw, &hb, nil); err != nil || hb.Positions[0].Quantity != 50000000 || hb.Positions[0].Price != 15000000000000 {
		t.Fatalf("holdings round trip: %+v %v", hb, err)
	}
	if err := Unmarshal([]byte(`{"total":"1.234"}`), &report{}, At(2)); err == nil {
		t.Fatal("a decimal beyond the scale must fail")
	}
}
