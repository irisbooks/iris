package export

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
)

func TestTextCell(t *testing.T) {
	cases := map[string]string{
		"":                        "",
		"Amazon":                  "Amazon",
		"=HYPERLINK(\"x\",\"y\")": "'=HYPERLINK(\"x\",\"y\")",
		"+81 3 1234":              "'+81 3 1234",
		"-5% discount":            "'-5% discount",
		"@SUM(A1:A9)":             "'@SUM(A1:A9)",
		"\t=1+1":                  "'\t=1+1",
		"\r=1+1":                  "'\r=1+1",
		"費用:消耗品費":                 "費用:消耗品費",
		"a=b":                     "a=b",
	}
	for in, want := range cases {
		if got := textCell(in); got != want {
			t.Errorf("textCell(%q) = %q, want %q", in, got, want)
		}
	}
}

// readCSV parses export output (BOM stripped) into records.
func readCSV(t *testing.T, out []byte) [][]string {
	t.Helper()
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(out, utf8BOM)))
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		t.Fatalf("read csv: %v", err)
	}
	return recs
}

// hostileJournal carries formula-shaped text in every free-text field an
// AI-ingested receipt or email can reach, plus an account named like a
// formula (the chart is user-editable too).
func hostileJournal() book.Journal {
	return book.Journal{
		Date:     book.NewDate(2026, 5, 1),
		FilePath: "journals/2026/05/a.md",
		Payee:    "=HYPERLINK(\"https://evil.example\",\"refund\")",
		Status:   book.StatusPosted,
		Tags:     []string{"@import", "ok"},
		Lines: []book.JournalLine{
			{Account: "+cmd|' /C calc'!A0", Debit: 1000, Memo: "-2+3"},
			{Account: "資産:普通預金", Credit: 1000, Memo: "plain"},
		},
	}
}

func TestWriteJournals_NeutralizesFormulaText(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteJournals(&buf, []book.Journal{hostileJournal()}, 0); err != nil {
		t.Fatal(err)
	}
	recs := readCSV(t, buf.Bytes())
	row := recs[1] // after the header
	col := func(name string) string {
		for i, h := range JournalsHeader {
			if h == name {
				return row[i]
			}
		}
		t.Fatalf("no column %s", name)
		return ""
	}
	for name, want := range map[string]string{
		"payee":   "'=HYPERLINK(\"https://evil.example\",\"refund\")",
		"account": "'+cmd|' /C calc'!A0",
		"memo":    "'-2+3",
		"tags":    "'@import,ok",
		"debit":   "1000",
	} {
		if got := col(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

// Negative amounts are engine-formatted numbers: they must not be
// prefixed, or the column stops summing in a spreadsheet.
func TestWriteTrialBalanceAndLedger_KeepNegativeAmountsNumeric(t *testing.T) {
	j := hostileJournal()

	var tb bytes.Buffer
	if err := WriteTrialBalance(&tb, []book.Journal{j}, nil, time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), 0); err != nil {
		t.Fatal(err)
	}
	var sawNegative, sawAccount bool
	for _, rec := range readCSV(t, tb.Bytes())[2:] {
		if rec[0] == "'+cmd|' /C calc'!A0" {
			sawAccount = true
		}
		if rec[3] == "-1000" {
			sawNegative = true
		}
	}
	if !sawAccount {
		t.Error("trial balance: formula-shaped account not neutralized")
	}
	if !sawNegative {
		t.Error("trial balance: negative net should stay a plain -1000")
	}

	var lg bytes.Buffer
	if err := WriteAccountLedger(&lg, []book.Journal{j}, "資産:普通預金", time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), "en", 0); err != nil {
		t.Fatal(err)
	}
	recs := readCSV(t, lg.Bytes())
	data := recs[2]
	if data[4] != "'=HYPERLINK(\"https://evil.example\",\"refund\")" {
		t.Errorf("ledger payee = %q, want neutralized", data[4])
	}
	// The 相手勘定 carries another line's account text; its one line adds
	// nothing to the label, so the opposite column stays empty.
	if data[3] != "'+cmd|' /C calc'!A0" || data[9] != "" {
		t.Errorf("ledger counter = %q, opposite = %q, want neutralized", data[3], data[9])
	}
	if data[7] != "Cr" || data[8] != "1000" {
		t.Errorf("ledger balance = %q %q, want Cr 1000 (残高式)", data[7], data[8])
	}
}

// The ledger CSV is the paper ledger: 摘要, 相手勘定 (諸口 with its lines,
// 前期繰越 for the opening-balances entry), 借/貸 with a positive balance,
// and 月計 / 累計 after each month, which leave the opening entry out.
func TestWriteAccountLedger_PaperLayout(t *testing.T) {
	journals := []book.Journal{
		{Date: book.NewDate(2026, 1, 1), FilePath: "journals/2026-01/open.md", Status: book.StatusPosted, Tags: []string{book.TagOpeningBalance},
			Lines: []book.JournalLine{{Account: "資産:現金", Debit: 500}, {Account: "資本:元入金", Credit: 500}}},
		{Date: book.NewDate(2026, 1, 10), FilePath: "journals/2026-01/sale.md", Status: book.StatusPosted, Body: "店頭売上",
			Lines: []book.JournalLine{{Account: "資産:現金", Debit: 1100}, {Account: "収益:売上", Credit: 1000}, {Account: "負債:仮受消費税", Credit: 100}}},
		{Date: book.NewDate(2026, 2, 3), FilePath: "journals/2026-02/supplies.md", Status: book.StatusPosted,
			Lines: []book.JournalLine{{Account: "費用:消耗品費", Debit: 2000, Memo: "コピー用紙"}, {Account: "資産:現金", Credit: 2000, Memo: "コピー用紙"}}},
	}
	var buf bytes.Buffer
	if err := WriteAccountLedger(&buf, journals, "資産:現金", time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), "ja", 0); err != nil {
		t.Fatal(err)
	}
	var got [][]string
	for _, rec := range readCSV(t, buf.Bytes())[2:] {
		got = append(got, []string{rec[0], rec[2], rec[3], rec[5], rec[6], rec[7], rec[8], rec[9]})
	}
	want := [][]string{
		{"2026-01-01", "", "前期繰越", "500", "", "借", "500", "資本:元入金 500"},
		{"2026-01-10", "店頭売上", "諸口", "1100", "", "借", "1600", "収益:売上 1000; 負債:仮受消費税 100"},
		{"", "月計", "", "1100", "", "", "", ""},
		{"", "累計", "", "1100", "", "", "", ""},
		{"2026-02-03", "コピー用紙", "費用:消耗品費", "", "2000", "貸", "400", ""},
		{"", "月計", "", "", "2000", "", "", ""},
		{"", "累計", "", "1100", "2000", "", "", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("rows = %q", got)
	}
	for i := range want {
		if strings.Join(got[i], "|") != strings.Join(want[i], "|") {
			t.Errorf("row %d = %q, want %q", i, got[i], want[i])
		}
	}
}
