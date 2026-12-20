package main

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Amounts cross every result the way book files write them: decimal
// strings in the book currency ("1234.56"), never the engine's minor
// units. An assistant once summed cents from a result and reported
// $281,488.00 for $2,814.88. This runs the commands that print amounts on
// fixture books and fails on any number under an amount-like name, so a
// new field that forgets its `amount:"…"` tag is caught here.
var (
	moneyKey = regexp.MustCompile(`(?i)(amount|total|debit|credit|net|balance|value|cost|price|proceeds|gross|deduction|inflow|outflow|opening|closing|cash|income|expense|asset|liabilit|equity|earning|prior|delta|effect|basis|carrying|quantity)`)
	countKey = regexp.MustCompile(`(?i)(scale|count|lines|year|version|revision|bytes|month|months|rows|books|positions|sources|entries|issues)$`)
)

func numericMoney(t *testing.T, raw []byte) []string {
	t.Helper()
	var bad []string
	var walk func(jsontext.Value, string)
	walk = func(v jsontext.Value, key string) {
		switch v.Kind() {
		case '{':
			var object map[string]jsontext.Value
			if err := jsonv2.Unmarshal(v, &object); err != nil {
				t.Fatal(err)
			}
			for k, child := range object {
				walk(child, k)
			}
		case '[':
			var items []jsontext.Value
			if err := jsonv2.Unmarshal(v, &items); err != nil {
				t.Fatal(err)
			}
			for _, item := range items {
				walk(item, key)
			}
		case '0':
			if moneyKey.MatchString(key) && !countKey.MatchString(key) {
				bad = append(bad, key+"="+string(v))
			}
		}
	}
	walk(jsontext.Value(raw), "")
	return bad
}

func TestNumericMoneyFindsMinorUnits(t *testing.T) {
	bad := numericMoney(t, []byte(`{"rows":[{"debit":5499,"lines":2}],"currencyScale":2,"total":"54.99","values":[1,2]}`))
	sort.Strings(bad)
	if strings.Join(bad, ",") != "debit=5499,values=1,values=2" {
		t.Fatalf("guard missed minor units: %v", bad)
	}
}
