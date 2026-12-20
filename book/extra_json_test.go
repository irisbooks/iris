package book

import (
	"strings"
	"testing"

	"github.com/irisbooks/iris/jsonx"
)

func TestExtraJSONPreservesPassiveValuesAndEnforcesBounds(t *testing.T) {
	raw := `{"large":9007199254740993,"huge":18446744073709551615,"nothing":null,"nested":{"list":[1,"2",false,null]},"sql":"DROP TABLE journal_lines"}`
	extra, err := DecodeExtraJSON([]byte(raw))
	if err != nil || extra["large"] != jsonx.Number("9007199254740993") || extra["huge"] != jsonx.Number("18446744073709551615") {
		t.Fatalf("lossy input: %+v %v", extra, err)
	}
	encoded, err := EncodeExtraJSON(extra)
	if err != nil || !strings.Contains(string(encoded), `9007199254740993`) || !strings.Contains(string(encoded), `"nothing":null`) {
		t.Fatalf("lossy output: %s %v", encoded, err)
	}
	for _, bad := range []string{
		`null`, `[]`, `{} {}`, `{"x":"` + strings.Repeat("x", MaxExtraJSONBytes) + `"}`,
		`{"x":` + strings.Repeat("[", 17) + `0` + strings.Repeat("]", 17) + `}`,
		`{"x":[` + strings.Repeat("0,", 4096) + `0]}`,
		`{"` + strings.Repeat("k", 257) + `":0}`,
	} {
		if _, err := DecodeExtraJSON([]byte(bad)); err == nil {
			t.Fatalf("unbounded/invalid input accepted: %.80s", bad)
		}
	}
}
