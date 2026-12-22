package validate

import (
	"errors"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book/bookmsg"
)

func TestValidateBookConfig_Valid(t *testing.T) {
	body := `schema_version: 1
book_id: 018f-xxx
name: Acme KK
region: JP
language: ja
fiscal_start_month: 4
currency: JPY
created_at: 2026-04-19T00:00:00Z
`
	pp, err := ValidatePath("config/book.yaml", []byte(body), "", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pp.Kind != KindBookConfig || pp.Book == nil {
		t.Fatalf("unexpected payload: %+v", pp)
	}
}

func TestValidateBookConfig_MissingFields(t *testing.T) {
	// Bare-minimum YAML with holes the plan says matter.
	body := `schema_version: 0
name: ""
region: ""
currency: ""
fiscal_start_month: 13
`
	_, err := ValidatePath("config/book.yaml", []byte(body), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	// Expect complaints about schema_version, name, region, currency, fiscal_start_month.
	wantFields := []string{"schema_version", "name", "region", "currency", "fiscal_start_month"}
	for _, f := range wantFields {
		found := false
		for _, iss := range ve.Issues {
			if iss.Field == f {
				found = true
			}
		}
		if !found {
			t.Errorf("expected issue for field %q; got %+v", f, ve.Issues)
		}
	}
}

func TestValidateChart_Valid(t *testing.T) {
	body := `schema_version: 1
accounts:
  - path: 資産:銀行
    type: asset
  - path: 費用:会議費
    type: expense
`
	pp, err := ValidatePath("config/chart-of-accounts.yaml", []byte(body), "", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pp.Kind != KindChart || pp.Chart == nil {
		t.Fatalf("unexpected payload: %+v", pp)
	}
}

func TestValidateChart_Duplicates(t *testing.T) {
	body := `schema_version: 1
accounts:
  - path: 資産:銀行
    type: asset
  - path: 資産:銀行
    type: asset
`
	_, err := ValidatePath("config/chart-of-accounts.yaml", []byte(body), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	found := false
	for _, iss := range ve.Issues {
		if strings.Contains(iss.Message, "duplicate") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected duplicate issue, got %+v", ve.Issues)
	}
}

func TestValidateChart_RetainedEarnings(t *testing.T) {
	cases := []struct {
		name      string
		accounts  string
		wantField string // "" = valid
	}{
		{"one equity flagged", `
  - path: 純資産:資本金
    type: equity
  - path: 純資産:繰越利益剰余金
    type: equity
    retained_earnings: true
`, ""},
		{"flag on a non-equity account", `
  - path: 資産:銀行
    type: asset
    retained_earnings: true
`, "accounts[0].retained_earnings"},
		{"two accounts flagged", `
  - path: 純資産:資本金
    type: equity
    retained_earnings: true
  - path: 純資産:繰越利益剰余金
    type: equity
    retained_earnings: true
`, "accounts[1].retained_earnings"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidatePath("config/chart-of-accounts.yaml", []byte("schema_version: 1\naccounts:"+tc.accounts), "", 0)
			if tc.wantField == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			var ve *Error
			if !errors.As(err, &ve) || len(ve.Issues) != 1 || ve.Issues[0].Field != tc.wantField {
				t.Fatalf("want one issue on %s, got %v", tc.wantField, err)
			}
		})
	}
}

// A chart written when accounts could carry aliases still passes the write
// boundary: the key is ignored, even where two accounts repeat a name.
func TestValidateChart_LeftoverAliasesIgnored(t *testing.T) {
	body := `schema_version: 1
accounts:
  - path: 資産:銀行:第一
    type: asset
    aliases: [SBI]
  - path: 資産:銀行:第二
    type: asset
    aliases: [sbi, "資産:銀行:第一"]
`
	if _, err := ValidatePath("config/chart-of-accounts.yaml", []byte(body), "", 0); err != nil {
		t.Fatal(err)
	}
}

func TestValidateChart_BadType(t *testing.T) {
	body := `schema_version: 1
accounts:
  - path: foo
    type: whatever
`
	_, err := ValidatePath("config/chart-of-accounts.yaml", []byte(body), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	found := false
	for _, iss := range ve.Issues {
		if strings.Contains(iss.Message, "asset, liability") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected account-type issue, got %+v", ve.Issues)
	}
}

// Unknown config/* files now pass through as opaque bytes — the user
// may be using config/ for their own automation. Only near-typos of the
// canonical names (book.yaml, chart-of-accounts.yaml, rules.yaml) emit a
// UNKNOWN_CONFIG_TYPO warning. See
// architecture/2026-05-06-conventions-over-validators.md.
func TestValidateConfig_UnknownFile_AcceptsAsOpaque(t *testing.T) {
	pp, err := ValidatePath("config/randomthing.yaml", []byte("x: 1"), "", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pp.Kind != KindOpaque {
		t.Fatalf("kind = %q, want opaque", pp.Kind)
	}
	if len(pp.Warnings) != 0 {
		t.Fatalf("expected no warnings on a non-typo path, got %+v", pp.Warnings)
	}
}

func TestValidateConfig_NearTypo_EmitsWarning(t *testing.T) {
	pp, err := ValidatePath("config/chart_of_accounts.yaml", []byte("x: 1"), "", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pp.Kind != KindOpaque {
		t.Fatalf("kind = %q, want opaque", pp.Kind)
	}
	if len(pp.Warnings) != 1 || pp.Warnings[0].Class != "UNKNOWN_CONFIG_TYPO" {
		t.Fatalf("expected one UNKNOWN_CONFIG_TYPO warning, got %+v", pp.Warnings)
	}
	if !strings.Contains(pp.Warnings[0].Message, "config/chart-of-accounts.yaml") {
		t.Fatalf("expected message to point at canonical name, got %q", pp.Warnings[0].Message)
	}
}

func TestValidateBookConfig_DefaultCurrencyScale(t *testing.T) {
	body := []byte("schema_version: 1\nname: USD book\nregion: US\ncurrency: USD\nfiscal_start_month: 1\n")
	pp, err := ValidatePath("config/book.yaml", body, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if pp.Book.Scale != 2 || len(pp.Warnings) != 0 {
		t.Fatalf("expected default USD scale 2 without warnings: %+v", pp)
	}
	pp, err = ValidatePath("config/book.yaml", append(body, []byte("scale: 0\n")...), "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if pp.Book.Scale != 0 || len(pp.Warnings) == 0 {
		t.Fatalf("expected explicit scale 0 preserved with mismatch warning: %+v", pp)
	}
}

func TestValidateBookConfig_UnitScaleRequired(t *testing.T) {
	base := "schema_version: 1\nname: Units\nregion: JP\ncurrency: JPY\nfiscal_start_month: 1\nunits:\n"
	for _, tc := range []struct {
		name, unit string
		wantErr    bool
		wantScale  int
	}{
		{"unknown omitted", "  - symbol: CUSTOM\n", true, 0},
		{"unknown null", "  - symbol: CUSTOM\n    scale: null\n", true, 0},
		{"unknown explicit zero", "  - symbol: CUSTOM\n    scale: 0\n", false, 0},
		{"unknown explicit precision", "  - symbol: CUSTOM\n    scale: 8\n", false, 8},
		{"known omitted", "  - symbol: USD\n", false, 2},
		{"known override zero", "  - symbol: USD\n    scale: 0\n", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pp, err := ValidatePath("config/book.yaml", []byte(base+tc.unit), "", 0)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "scale is required") {
					t.Fatalf("want missing scale rejection, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := pp.Book.Units[0].Scale; got != tc.wantScale {
				t.Fatalf("scale = %d, want %d", got, tc.wantScale)
			}
		})
	}
}

// Statement sections (D4): the chart may place accounts with a known
// section of their type, mark asset accounts as cash and override the
// cash flow category; anything else is refused at the boundary.
func TestValidateChart_StatementSections(t *testing.T) {
	ok := `schema_version: 1
accounts:
  - {path: 資産:現金, type: asset, section: current, cash: true}
  - {path: 負債:短期借入金, type: liability, section: current, cash_flow: financing}
  - {path: 収益:売上, type: income, section: sales}
  - {path: 費用:利子割引料, type: expense, section: non_operating}
`
	if _, err := validateChart("config/chart-of-accounts.yaml", []byte(ok)); err != nil {
		t.Fatalf("a valid sectioned chart was refused: %v", err)
	}
	for name, body := range map[string]string{
		"unknown section":       "  - {path: 収益:売上, type: income, section: revenue}\n",
		"section of other type": "  - {path: 収益:売上, type: income, section: current}\n",
		"cash on a liability":   "  - {path: 負債:未払金, type: liability, cash: true}\n",
		"unknown cash flow":     "  - {path: 負債:借入金, type: liability, cash_flow: lending}\n",
	} {
		if _, err := validateChart("config/chart-of-accounts.yaml", []byte("schema_version: 1\naccounts:\n"+body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// B12: the write boundary refuses a currency scale out of range on the
// field, in the reader's language, as reading the book does.
func TestValidateBookConfig_ScaleRange(t *testing.T) {
	body := []byte("schema_version: 1\nname: BTC book\nregion: US\ncurrency: USD\nfiscal_start_month: 1\n")
	if _, err := ValidatePath("config/book.yaml", append(body, []byte("scale: 8\n")...), "", 0); err != nil {
		t.Fatalf("scale 8 refused: %v", err)
	}
	_, err := ValidatePath("config/book.yaml", append(body, []byte("scale: 9\n")...), "", 0)
	var failure *Error
	if !errors.As(err, &failure) || len(failure.Issues) != 1 {
		t.Fatalf("scale 9: %v", err)
	}
	issue := failure.Issues[0]
	if issue.Field != "scale" || issue.MsgCode != bookmsg.ConfigScaleRange || issue.Localize("ja") != "0〜8 で指定してください" {
		t.Fatalf("scale 9: %+v (%q)", issue, issue.Localize("ja"))
	}
}
