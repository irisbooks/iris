// Package jsonx is how IrisBooks writes JSON on encoding/json/v2, plus an
// exact number type for values decoded into any.
//
// Encoded bytes are part of recorded contracts: ledger_snapshot_v1 and
// holdings hash them, and saved overlay results
// replay against those hashes. Marshal and Write therefore keep the bytes
// encoding/json v1 produced (sorted map keys, HTML- and JS-escaped strings,
// null for nil slices and maps), and they encode what v1 encoded without
// error; jsonx_test.go pins both. Decode with encoding/json/v2 directly.
package jsonx

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"time"
)

// Encoding is the output policy. Options passed after it override it.
//
// The last three keep v1's leniency where v2 would refuse to encode: an empty
// raw value is null, so omitempty drops it as v1 did (an empty
// jsontext.Value is not JSON, and a nil one in a response made every
// POST /seals answer 500); invalid UTF-8 becomes U+FFFD; a time.Duration is
// its nanoseconds.
var Encoding = jsonv2.JoinOptions(
	jsonv2.Deterministic(true),
	jsontext.EscapeForHTML(true),
	jsontext.EscapeForJS(true),
	jsonv2.FormatNilSliceAsNull(true),
	jsonv2.FormatNilMapAsNull(true),
	jsontext.AllowInvalidUTF8(true),
	jsonv2.WithMarshalers(jsonv2.JoinMarshalers(
		jsonv2.MarshalFunc(func(v jsontext.Value) ([]byte, error) {
			if len(v) == 0 {
				return []byte("null"), nil
			}
			return v, nil
		}),
		jsonv2.MarshalFunc(func(d time.Duration) ([]byte, error) {
			return strconv.AppendInt(nil, int64(d), 10), nil
		}),
	)),
)

// Marshal encodes v with Encoding, then opts (for example
// jsontext.WithIndent).
func Marshal(v any, opts ...jsonv2.Options) ([]byte, error) {
	return jsonv2.Marshal(v, append([]jsonv2.Options{Encoding}, opts...)...)
}

// Write encodes v followed by a newline in a single write, so
// newline-delimited streams never carry a partial message.
func Write(w io.Writer, v any, opts ...jsonv2.Options) error {
	b, err := Marshal(v, opts...)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// Number is a JSON number kept as its literal, so amounts beyond float64's
// precision survive a decode into any (see ExactNumbers).
type Number string

var numberLiteral = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

func (n Number) String() string            { return string(n) }
func (n Number) Int64() (int64, error)     { return strconv.ParseInt(string(n), 10, 64) }
func (n Number) Float64() (float64, error) { return strconv.ParseFloat(string(n), 64) }

// MarshalJSON writes the literal unchanged; an empty Number is 0.
func (n Number) MarshalJSON() ([]byte, error) {
	if n == "" {
		return []byte("0"), nil
	}
	if !numberLiteral.MatchString(string(n)) {
		return nil, fmt.Errorf("jsonx: invalid number literal %q", string(n))
	}
	return []byte(n), nil
}

// ExactNumbers decodes a JSON number held by any as Number instead of
// float64. Objects and arrays still decode as map[string]any and []any.
var ExactNumbers = jsonv2.WithUnmarshalers(jsonv2.UnmarshalFromFunc(func(dec *jsontext.Decoder, v *any) error {
	if dec.PeekKind() != '0' {
		return errors.ErrUnsupported
	}
	tok, err := dec.ReadToken()
	if err != nil {
		return err
	}
	*v = Number(tok.String())
	return nil
}))
