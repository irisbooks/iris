package accounting

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"strconv"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
)

func TestBalanceJSONKeepsClearedZeroAndUnclassifiedSignedNet(t *testing.T) {
	journals := []book.Journal{
		{Status: book.StatusPosted, Date: book.NewDate(2026, 1, 1), Lines: []book.JournalLine{{Account: "Assets:Bank", Debit: 100}, {Account: "Income:Sale", Credit: 100}}},
		{Status: book.StatusPosted, Date: book.NewDate(2026, 1, 2), Lines: []book.JournalLine{{Account: "Assets:Bank", Credit: 100}, {Account: "Income:Sale", Debit: 100}}},
	}
	for _, classified := range []bool{false, true} {
		for _, date := range []book.Date{book.NewDate(2026, 1, 1), book.NewDate(2026, 1, 2)} {
			rows := TrialBalance(journals, date.Time)
			if classified {
				rows = TrialBalanceReport(journals, nil, date.Time).Rows
			}
			raw, err := jsonx.Marshal(rows)
			if err != nil {
				t.Fatal(err)
			}
			var wire []map[string]jsontext.Value
			if err := jsonv2.Unmarshal(raw, &wire); err != nil {
				t.Fatal(err)
			}
			for i, row := range wire {
				expected := int64(0)
				if date.Day() == 1 {
					expected = 100
					if rows[i].Account == "Income:Sale" && !classified {
						expected = -100
					}
				}
				if string(row["net"]) != strconv.FormatInt(expected, 10) {
					t.Fatal("missing/incorrect numeric net", classified, date, string(raw))
				}
			}
		}
	}
	zero := AccountBalance(journals, "Assets:Bank", book.NewDate(2026, 1, 1).Time, book.NewDate(2026, 1, 2).Time)
	if raw, err := jsonx.Marshal(zero); err != nil || !jsontext.Value(raw).IsValid() || zero.Net != 0 {
		t.Fatal("cleared single account failed", zero, err)
	}
	if raw := AccountBalance(journals, "Income:Sale", book.NewDate(2026, 1, 1).Time, book.NewDate(2026, 1, 1).Time); raw.Net != -100 {
		t.Fatal("raw single-account net was reported as zero", raw)
	}
}
