package book

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"

	"github.com/irisbooks/iris/internal/bykey"
	"github.com/irisbooks/iris/jsonx"
)

// Extra JSON is passive record data. These bounds apply equally to local
// analytics and server projections; package declarations cannot expand them.
const MaxExtraJSONBytes = 256 << 10

// DecodeExtraJSON preserves integer lexemes (including values beyond int64)
// instead of first rounding them through float64.
func DecodeExtraJSON(raw []byte) (map[string]any, error) {
	if len(raw) > MaxExtraJSONBytes {
		return nil, fmt.Errorf("extension data exceeds %d bytes", MaxExtraJSONBytes)
	}
	var value map[string]any
	if err := jsonv2.Unmarshal(raw, &value, jsonx.ExactNumbers); err != nil {
		return nil, err
	}
	if value == nil {
		return nil, fmt.Errorf("extension data must be an object")
	}
	nodes := 0
	var walk func(any, int) error
	walk = func(v any, depth int) error {
		nodes++
		if depth > 16 || nodes > 4096 {
			return fmt.Errorf("extension data exceeds depth (16) or value count (4096) limit")
		}
		switch item := v.(type) {
		case map[string]any:
			for key, child := range bykey.All(item) {
				if len(key) > 256 {
					return fmt.Errorf("extension key exceeds 256 bytes")
				}
				if err := walk(child, depth+1); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range item {
				if err := walk(child, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return value, walk(value, 0)
}

func EncodeExtraJSON(extra map[string]any) (jsontext.Value, error) {
	if extra == nil {
		return jsontext.Value("{}"), nil
	}
	raw, err := jsonx.Marshal(extra)
	if err != nil {
		return nil, err
	}
	if _, err = DecodeExtraJSON(raw); err != nil {
		return nil, err
	}
	return raw, nil
}
