package mcp

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
)

// clientJSON decodes client messages with exact member names. Repeated names
// are left to rejectDuplicateJSONKeys, which refuses them with the request's
// id; the decoder's own refusal would be a parse error the client can't match.
var clientJSON = jsontext.AllowDuplicateNames(true)

// Check before decoding tool arguments into maps: last-wins decoding would
// silently discard a conflicting amount, basis or other recorded input.
func rejectDuplicateJSONKeys(raw []byte) error {
	decoder := jsontext.NewDecoder(bytes.NewReader(raw), clientJSON)
	var read func(int) error
	read = func(depth int) error {
		if depth > 64 {
			return fmt.Errorf("tool arguments exceed JSON depth 64")
		}
		token, err := decoder.ReadToken()
		if err != nil {
			return err
		}
		switch token.Kind() {
		case '{':
			seen := map[string]bool{}
			for decoder.PeekKind() != '}' {
				key, err := decoder.ReadToken()
				if err != nil {
					return err
				}
				name := key.String()
				if seen[name] {
					return fmt.Errorf("duplicate JSON object key in tool arguments")
				}
				seen[name] = true
				if err := read(depth + 1); err != nil {
					return err
				}
			}
			_, err = decoder.ReadToken()
		case '[':
			for decoder.PeekKind() != ']' {
				if err := read(depth + 1); err != nil {
					return err
				}
			}
			_, err = decoder.ReadToken()
		}
		return err
	}
	return read(0)
}
