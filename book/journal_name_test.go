package book

import (
	"testing"
	"time"
)

func TestJournalSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Example shop":         "example-shop",
		"EXAMPLE.COM":          "example-com",
		"  AWS / Amazon Web  ": "aws-amazon-web",
		"":                     "entry",
		"・・・":                  "entry",
		"7-Eleven #123":        "7-eleven-123",
		"a very long payee name that keeps going on": "a-very-long-payee-name-that-keeps-going-o",
		// Any script keeps its letters, counted in characters, not bytes.
		"サンプル商店":     "サンプル商店",
		"MCPテスト":     "mcpテスト",
		"サンプル 商店・本店": "サンプル-商店-本店",
		"ｻﾝﾌﾟﾙ":      "ｻﾝﾌﾟﾙ",
		// Decomposed text (as Mac apps write names) gives the composed slug.
		"\u30cf\u3099ー": "\u30d0ー",
		"ＡＢＣ商店":         "ａｂｃ商店",
		"あいうえおかきくけこさしすせそたちつてとなにぬねのはひふへほまみむめもやゆよらりるれろわをん": "あいうえおかきくけこさしすせそたちつてとなにぬねのはひふへほまみむめもやゆよらり",
		// Invisible format characters never reach a name.
		"cafe\u200bshop": "cafe-shop",
		"ab\u202ecod":    "ab-cod",
	} {
		if got := JournalSlug(in); got != want {
			t.Errorf("JournalSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestJournalFilePath(t *testing.T) {
	date := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	if got := JournalFilePath(date, "smbc-card", 1); got != "journals/2026-11/2026-11-26-smbc-card-01.md" {
		t.Errorf("first: %s", got)
	}
	if got := JournalFilePath(date, "smbc-card", 123); got != "journals/2026-11/2026-11-26-smbc-card-123.md" {
		t.Errorf("past 99: %s", got)
	}
}

// A moved entry keeps its name whichever form wrote it.
func TestJournalNameSlug(t *testing.T) {
	for in, want := range map[string]string{
		"journals/2026-11/2026-11-26-smbc-card-01.md": "smbc-card",
		"journals/2026-12/2026-12-07-mcpテスト-j001.md":  "mcpテスト",
		"journals/2026-04/2026-04-01-サンプル商店-01.md":    "サンプル商店",
		"journals/2026-12/2026-12-07-shop-2.md":       "shop",
		"journals/2026-12/2026-12-07-shop.md":         "shop",
		"journals/notes-on-rent.md":                   "notes-on-rent",
	} {
		if got := JournalNameSlug(in); got != want {
			t.Errorf("JournalNameSlug(%q) = %q, want %q", in, got, want)
		}
	}
}
