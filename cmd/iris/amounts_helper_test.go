package main

import (
	jsonv2 "encoding/json/v2"

	"github.com/irisbooks/iris/amountjson"
)

// unmarshalReport decodes a result into engine types, reading its decimal
// amounts back into minor units at the currencyScale the result states.
func unmarshalReport(out string, v any) error {
	var head struct {
		CurrencyScale int `json:"currencyScale"`
	}
	if err := jsonv2.Unmarshal([]byte(out), &head); err != nil {
		return err
	}
	return amountjson.Unmarshal([]byte(out), v, amountjson.At(head.CurrencyScale))
}

// withJSON asks a command for its --json result: these tests read the
// JSON, not the text default.
func withJSON(args []string) []string {
	return append(append([]string{}, args...), "--json")
}
