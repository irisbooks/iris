package analytics

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"strconv"
	"strings"

	"github.com/irisbooks/iris/internal/bykey"
	"github.com/irisbooks/iris/jsonx"
)

// Retain JSON lexemes before DuckDB's JSON extraction normalises numbers
// (notably underflowing exponents). Keys are RFC 6901 pointers; values are
// strings containing original JSON data, never executable expressions.
// Containers remain one value at their original record grain.
func fieldValueText(raw jsontext.Value) (jsontext.Value, error) {
	values := map[string]string{}
	nodes, size := 0, 0
	var visit func(jsontext.Value, string, int) error
	visit = func(raw jsontext.Value, pointer string, depth int) error {
		nodes++
		if nodes > 4096 || depth > 16 {
			return fmt.Errorf("field text exceeds 4096 values/16 levels")
		}
		if pointer != "" {
			size += len(pointer) + len(raw)
			if size > 4<<20 {
				return fmt.Errorf("field text exceeds 4 MiB before escaping")
			}
			values[pointer] = string(raw)
		}
		if len(raw) == 0 {
			return fmt.Errorf("empty field JSON")
		}
		switch raw[0] {
		case '{':
			var object map[string]jsontext.Value
			if err := jsonv2.Unmarshal(raw, &object); err != nil {
				return err
			}
			for key, value := range bykey.All(object) {
				key = strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
				if err := visit(value, pointer+"/"+key, depth+1); err != nil {
					return err
				}
			}
		case '[':
			var array []jsontext.Value
			if err := jsonv2.Unmarshal(raw, &array); err != nil {
				return err
			}
			for index, value := range array {
				if err := visit(value, pointer+"/"+strconv.Itoa(index), depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := visit(raw, "", 0); err != nil {
		return nil, err
	}
	return jsonx.Marshal(values)
}
