package bookmsg

import (
	"strings"
	"testing"
)

// TestPostHardeningTemplatesRenderJA locks in that every Code added for
// the validation-hardening / conventions-over-validators rollout has a JA
// template (architecture/2026-05-01 + 2026-05-06). Catches the regression
// where a new code lands with an EN template only and JA users silently
// fall back to English. Each entry asserts that the JA rendering differs
// from EN (so an empty JA template would surface) and that representative
// args interpolate into the JA string.
func TestPostHardeningTemplatesRenderJA(t *testing.T) {
	cases := []struct {
		name    string
		code    Code
		args    map[string]any
		mustJA  []string // substrings that must appear in the JA rendering
		mustNot []string // substrings that must NOT appear (typically EN-only words)
	}{
		{
			name:    "immutable.book-id",
			code:    ImmutableBookID,
			args:    map[string]any{"want": `"bk_a"`, "got": `"bk_b"`},
			mustJA:  []string{"book_id", "帳簿", `"bk_a"`, `"bk_b"`},
			mustNot: []string{"must equal"},
		},
		{
			name:    "immutable.fiscal-start-month",
			code:    ImmutableFiscalStartMonth,
			args:    map[string]any{"prior": 4, "got": 1},
			mustJA:  []string{"4", "1", "締め済み", "記帳"},
			mustNot: []string{"cannot change"},
		},
		{
			name:    "immutable.region",
			code:    ImmutableRegion,
			args:    map[string]any{"prior": `"JP"`, "got": `"US"`},
			mustJA:  []string{"リージョン", `"JP"`, `"US"`},
			mustNot: []string{"region drives"},
		},
		{
			name:    "immutable.currency",
			code:    ImmutableCurrency,
			args:    map[string]any{"prior": `"JPY"`, "got": `"USD"`},
			mustJA:  []string{"通貨", `"JPY"`},
			mustNot: []string{"denominated"},
		},
		{
			name:    "immutable.scale",
			code:    ImmutableScale,
			args:    map[string]any{"prior": 0, "got": 2},
			mustJA:  []string{"0", "2", "再解釈"},
			mustNot: []string{"re-interpret"},
		},
		{
			name:    "currency-scale-mismatch",
			code:    CurrencyScaleMismatch,
			args:    map[string]any{"currency": "USD", "got": 0, "want": 2},
			mustJA:  []string{"USD", "0", "2", "慣習値"},
			mustNot: []string{"unusual for"},
		},
		{
			name:    "schema.downgrade",
			code:    SchemaDowngrade,
			args:    map[string]any{"prior": 3, "got": 2},
			mustJA:  []string{"schema_version", "3", "2", "ダウングレード"},
			mustNot: []string{"restore to"},
		},
		{
			name:    "archive.marker-locked",
			code:    ArchiveMarkerLocked,
			args:    nil,
			mustJA:  []string{"アーカイブマーカー"},
			mustNot: []string{"strip or unlock"},
		},
		{
			name:    "missing-ref.forward",
			code:    MissingRefForward,
			args:    map[string]any{"ref": "raw/2026/receipts/coffee.pdf"},
			mustJA:  []string{"raw/2026/receipts/coffee.pdf", "削除", "raw"},
			mustNot: []string{"does not exist"},
		},
		{
			name: "missing-ref.reverse",
			code: MissingRefReverse,
			args: map[string]any{
				"path":   "raw/r.pdf",
				"count":  3,
				"citers": "j1.md, j2.md, j3.md",
			},
			mustJA:  []string{"raw/r.pdf", "3", "削除", "attachments", "j1.md", "同期"},
			mustNot: []string{"cannot delete", "delete"},
		},
		{
			name: "missing-ref.reverse-move",
			code: MissingRefReverseMove,
			args: map[string]any{
				"path":   "raw/r.pdf",
				"dest":   "raw/bank/r.pdf",
				"count":  2,
				"citers": "j1.md, j2.md",
			},
			mustJA:  []string{"raw/r.pdf", "raw/bank/r.pdf", "2", "移動", "attachments", "j1.md", "同期"},
			mustNot: []string{"cannot move", "move"},
		},
		{
			name:    "move.source-kept",
			code:    MoveSourceKept,
			args:    map[string]any{"path": "raw/r.pdf", "dest": "raw/bank/r.pdf", "code": "PARSE_ERROR"},
			mustJA:  []string{"raw/r.pdf", "raw/bank/r.pdf", "PARSE_ERROR", "移動先", "同期"},
			mustNot: []string{"kept", "refused"},
		},
		{
			name:    "unknown-account.strict",
			code:    UnknownAccountStrict,
			args:    map[string]any{"account": `"Expenses:Coffe"`},
			mustJA:  []string{`"Expenses:Coffe"`, "勘定科目表", "誤字"},
			mustNot: []string{"is not in the chart"},
		},
		{
			name:    "unknown-account.lenient",
			code:    UnknownAccountLenient,
			args:    map[string]any{"account": `"Expenses:Coffee"`},
			mustJA:  []string{`"Expenses:Coffee"`, "寛容モード"},
			mustNot: []string{"accept the convention"},
		},
		{
			name:    "unknown-account.no-prefix",
			code:    UnknownAccountNoPrefix,
			args:    map[string]any{"account": `"foo"`, "prefixes": "Assets:, 資産:"},
			mustJA:  []string{`"foo"`, "Assets:", "資産:", "プレフィックス"},
			mustNot: []string{"recognized prefix"},
		},
		{
			name:    "chart.code-duplicate",
			code:    ChartCodeDuplicate,
			args:    map[string]any{"code": `"1010"`, "count": 2, "paths": "Assets:Cash, Assets:Bank"},
			mustJA:  []string{`"1010"`, "2", "Assets:Cash, Assets:Bank", "コード"},
			mustNot: []string{"assigned to"},
		},
		{
			name: "path-date-mismatch",
			code: PathDateMismatch,
			args: map[string]any{
				"date":  "2025-12-31",
				"fy":    2026,
				"start": "2026-04-01",
				"end":   "2027-03-31",
			},
			mustJA:  []string{"2025-12-31", "FY2026", "2026-04-01", "2027-03-31", "フォルダ"},
			mustNot: []string{"is outside FY"},
		},
		{
			name:    "date-out-of-range",
			code:    DateOutOfRange,
			args:    map[string]any{"date": "1850-01-01", "min": 1, "max": 2027},
			mustJA:  []string{"1850-01-01", "1", "2027", "範囲"},
			mustNot: []string{"plausible book range"},
		},
		{
			name:    "unbalanced-journal",
			code:    UnbalancedJournal,
			args:    map[string]any{"debits": 1500, "credits": 1000, "net": "+500"},
			mustJA:  []string{"1500", "1000", "+500", "貸借"},
			mustNot: []string{"does not balance"},
		},
		{
			name:    "migration-too-large",
			code:    MigrationTooLarge,
			args:    map[string]any{"total": 4000, "cap": 2500, "detail": "Assets:A → Assets:B (4000 rows)"},
			mustJA:  []string{"4000", "2500", "Assets:A → Assets:B (4000 rows)", "勘定科目表"},
			mustNot: []string{"would rewrite"},
		},
		{
			name:    "journal.extension",
			code:    JournalExtension,
			args:    nil,
			mustJA:  []string{".md", "ファイル名を変更"},
			mustNot: []string{"conventionally end"},
		},
		{
			name:    "empty-raw",
			code:    EmptyRaw,
			args:    nil,
			mustJA:  []string{"raw", "削除するか"},
			mustNot: []string{"half-finished upload"},
		},
		{
			name:    "unknown-config-typo",
			code:    UnknownConfigTypo,
			args:    map[string]any{"canonical": "config/chart-of-accounts.yaml"},
			mustJA:  []string{"config/chart-of-accounts.yaml", "ファイル名を config/chart-of-accounts.yaml に変更"},
			mustNot: []string{"looks like a typo"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			en := Format(tc.code, tc.args, "en")
			ja := Format(tc.code, tc.args, "ja")
			if ja == en {
				t.Fatalf("JA template missing or identical to EN for %s\nEN: %s", tc.code, en)
			}
			if strings.HasPrefix(ja, "[unknown message code") {
				t.Fatalf("JA renders as unknown-code fallback for %s", tc.code)
			}
			for _, want := range tc.mustJA {
				if !strings.Contains(ja, want) {
					t.Errorf("JA rendering missing %q\ngot: %s", want, ja)
				}
			}
			for _, dont := range tc.mustNot {
				if strings.Contains(ja, dont) {
					t.Errorf("JA rendering still contains EN-only fragment %q\ngot: %s", dont, ja)
				}
			}
		})
	}
}

// A value that looks like a placeholder is shown as it is. Expanding it
// would make the text depend on which argument was replaced first.
func TestFormatInsertsValuesAsTheyAre(t *testing.T) {
	args := map[string]any{"id": "{{.account}}", "account": "{{.path}}{{.id}}", "path": "receipt.pdf", "status": "missing"}
	want := "assertion {{.account}}: evidence receipt.pdf is missing; the observation is unverified"
	for range 50 {
		if got := Format(BalanceAssertionEvidence, args, "en"); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}
