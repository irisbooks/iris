package book

import (
	"fmt"
	"strings"
)

// MsgCode identifies a localized validation or structural message.
//
// Codes are short kebab-case strings. Adding one is additive: register an
// entry in msgTemplates with an EN template (always required) and a JA
// template (optional; falls back to EN).
type MsgCode string

// Book-level codes (structural, emitted by ValidateBook).
const (
	MsgBookMissing              MsgCode = "book.missing"
	MsgBookParseError           MsgCode = "book.parse-error"
	MsgChartMissing             MsgCode = "chart.missing"
	MsgChartParseError          MsgCode = "chart.parse-error"
	MsgRulesParseError          MsgCode = "rules.parse-error"
	MsgBalanceAssertionInvalid  MsgCode = "balance-assertion.invalid"
	MsgBalanceAssertionMismatch MsgCode = "balance-assertion.mismatch"
	MsgBalanceAssertionEvidence MsgCode = "balance-assertion.evidence"
	MsgPriorYearInvalid         MsgCode = "prior-year.invalid"
	MsgPriorYearOpening         MsgCode = "prior-year.opening-mismatch"
	MsgPriorYearOpeningEquity   MsgCode = "prior-year.opening-equity-mismatch"
	MsgJournalParseError        MsgCode = "journal.parse-error"
	MsgJournalLayoutMixed       MsgCode = "journal.layout-mixed"
	MsgAssetParseError          MsgCode = "asset.parse-error"

	// MsgFrontmatterFieldShape is the user-facing message for one
	// frontmatter shape mismatch — surfaces "expected X, got Y" plus
	// an example. Replaces the cryptic yaml-library "cannot unmarshal
	// !!str into book.Attachment" for the cases the shape walker
	// covers. See internal/book/frontmatter_shape.go.
	MsgFrontmatterFieldShape MsgCode = "frontmatter.field-shape"
)

// MsgInventorySameDayByName warns that file names decide the order of a
// day's movements of a unit (cmd/iris validate): one journal adds it and
// another takes it away, and not every one of them numbers its place after
// its date.
const MsgInventorySameDayByName MsgCode = "inventory.same-day-by-name"

// Journal-level codes (emitted by accounting.ValidateJournal; defined here
// so locale tables live in one place even though the accounting package
// owns the validator).
const (
	MsgSchemaVersionMissing     MsgCode = "schema.missing"
	MsgSchemaVersionFuture      MsgCode = "schema.future"
	MsgDateMissing              MsgCode = "date.missing"
	MsgStatusInvalid            MsgCode = "status.invalid"
	MsgLinesTooFew              MsgCode = "lines.too-few"
	MsgLineBothSides            MsgCode = "line.both-sides"
	MsgLineNoSide               MsgCode = "line.no-side"
	MsgLineNegative             MsgCode = "line.negative"
	MsgLineImbalance            MsgCode = "line.imbalance"
	MsgAccountMissing           MsgCode = "account.missing"
	MsgAccountBadPath           MsgCode = "account.bad-path"
	MsgAccountClosed            MsgCode = "account.closed"
	MsgAccountNoSection         MsgCode = "account.no-section"
	MsgAccountNoSectionUnlisted MsgCode = "account.no-section-unlisted"
	MsgAccountUnlisted          MsgCode = "account.unlisted"
	MsgAccountNotInChart        MsgCode = "account.not-in-chart"
	MsgChartDuplicatePath       MsgCode = "chart.duplicate-path"
	MsgChartDuplicateCode       MsgCode = "chart.duplicate-code"
	MsgChartInvalidType         MsgCode = "chart.invalid-type"
	MsgPathEmpty                MsgCode = "path.empty"
	MsgPathEmptySegment         MsgCode = "path.empty-segment"
	MsgPathTooShort             MsgCode = "path.too-short"
)

// Stateful-invariant codes (emitted by internal/validate/invariants and the
// write-boundary validators in internal/validate). Each one corresponds to a
// distinct rejection / warning surface from
// architecture/2026-05-01-server-validation-hardening.md and the conventions-
// over-validators sweep. The HTTP `code` field on the rejection response is
// the SCREAMING_SNAKE family (IMMUTABLE, MISSING_REF, ...); MsgCode is finer-
// grained because one HTTP code can have several distinct messages (IMMUTABLE
// has one per frozen field, UNKNOWN_ACCOUNT has strict / lenient / no-prefix
// variants, etc.).
const (
	// IMMUTABLE family — book.yaml field changes refused after the
	// immutability gate fires (any seal or any posted/closed journal).
	MsgImmutableBookID           MsgCode = "immutable.book-id"
	MsgImmutableFiscalStartMonth MsgCode = "immutable.fiscal-start-month"
	MsgImmutableRegion           MsgCode = "immutable.region"
	MsgImmutableCurrency         MsgCode = "immutable.currency"
	MsgImmutableScale            MsgCode = "immutable.scale"

	// SCHEMA_DOWNGRADE — refused on either book.yaml or chart-of-accounts.
	// Same template ("from N to M") works for both surfaces.
	MsgSchemaDowngrade MsgCode = "schema.downgrade"

	// ARCHIVE_MARKER_LOCKED — strip / unlock of an injected archive marker.
	MsgArchiveMarkerLocked MsgCode = "archive.marker-locked"

	// MISSING_REF family — broken journal↔raw relationship, observed from
	// either side.
	MsgMissingRefForward     MsgCode = "missing-ref.forward"
	MsgMissingRefReverse     MsgCode = "missing-ref.reverse"
	MsgMissingRefReverseMove MsgCode = "missing-ref.reverse-move"
	// A raw/ move the batch runs as add + delete whose add was refused:
	// the delete is skipped so the bytes never leave both paths.
	MsgMoveSourceKept MsgCode = "move.source-kept"

	// UNKNOWN_ACCOUNT family — orphan journal_lines.account references.
	MsgUnknownAccountStrict   MsgCode = "unknown-account.strict"
	MsgUnknownAccountLenient  MsgCode = "unknown-account.lenient"
	MsgUnknownAccountNoPrefix MsgCode = "unknown-account.no-prefix"

	// DUPLICATE_CODE — non-empty chart account code reused.
	MsgChartCodeDuplicate MsgCode = "chart.code-duplicate"

	// PATH_DATE_MISMATCH (warning) — journal date outside its FY folder.
	MsgPathDateMismatch      MsgCode = "path-date-mismatch"
	MsgPathMonthMismatch     MsgCode = "path-month-mismatch"
	MsgFiscalYearMissing     MsgCode = "book.fiscal-year-missing"
	MsgFiscalYearMismatch    MsgCode = "book.fiscal-year-mismatch"
	MsgJournalBeforeBookYear MsgCode = "journal.before-book-year"
	MsgJournalAfterBookYear  MsgCode = "journal.after-book-year"

	// DATE_OUT_OF_RANGE — journal date outside the plausible book range.
	MsgDateOutOfRange MsgCode = "date-out-of-range"

	// UNBALANCED_JOURNAL — sum(debit) != sum(credit).
	MsgUnbalancedJournal MsgCode = "unbalanced-journal"

	// MIGRATION_TOO_LARGE — chart migrations would rewrite more
	// journal_lines rows than fit in one DSQL tx.
	MsgMigrationTooLarge MsgCode = "migration-too-large"

	// STRICT_INCOMPATIBLE — lenient→strict flip refused because existing
	// journal_lines reference accounts not in the chart.
	MsgStrictIncompatible MsgCode = "strict-incompatible"

	// JOURNAL_EXTENSION / ASSET_EXTENSION / NOTE_EXTENSION (error) — a
	// non-.md file under journals/, assets/, or notes/. Rejected at the
	// write boundary so it can't become a server-only ghost the sync
	// walker (IsSyncable, .md-only for these subtrees) never enumerates.
	MsgJournalExtension MsgCode = "journal.extension"
	MsgAssetExtension   MsgCode = "asset.extension"
	MsgNoteExtension    MsgCode = "note.extension"
	MsgFilingExtension  MsgCode = "filing.extension"
	MsgOverlayExtension MsgCode = "overlay.extension"

	// Filing shape (validateFiling) and the book-layer overlay file cap.
	MsgFilingSourceIncomplete MsgCode = "filing.source-incomplete"
	MsgFilingFiguresEmpty     MsgCode = "filing.figures-empty"
	MsgFilingParseError       MsgCode = "filing.parse-error"
	MsgOverlayFileTooLarge    MsgCode = "overlay.file-too-large"
	// Book layer (config/overlays/) resolution — CLI side.
	MsgOverlayBookLayerError     MsgCode = "overlay.book-layer-error"
	MsgOverlayBookLayerStopped   MsgCode = "overlay.book-layer-stopped"
	MsgOverlayBookLayerUntrusted MsgCode = "overlay.book-layer-untrusted"

	// EMPTY_RAW (warning) — zero-byte raw/* upload.
	MsgEmptyRaw MsgCode = "empty-raw"

	// UNKNOWN_CONFIG_TYPO (warning) — config/* path matches a known typo
	// of one of the canonical names.
	MsgUnknownConfigTypo MsgCode = "unknown-config-typo"

	// CURRENCY_SCALE_MISMATCH (warning) — book.yaml.scale doesn't match
	// the conventional minor-unit exponent for the declared currency.
	// Warning rather than error so exotic currencies and intentional
	// overrides aren't refused; the user sees the discrepancy and
	// confirms once.
	MsgCurrencyScaleMismatch MsgCode = "currency-scale-mismatch"

	// Asset family — emitted by validate.validateAsset (structural,
	// write-boundary) and validate/invariants.AssetReferentialIntegrity
	// (stateful, post-write chart membership).
	MsgAssetNameMissing                   MsgCode = "asset.name-missing"
	MsgAssetAcquisitionDateMissing        MsgCode = "asset.acquisition-date-missing"
	MsgAssetAcquisitionCostNonPositive    MsgCode = "asset.acquisition-cost-non-positive"
	MsgAssetSalvageNegative               MsgCode = "asset.salvage-negative"
	MsgAssetSalvageExceedsCost            MsgCode = "asset.salvage-exceeds-cost"
	MsgAssetUsefulLifeRequired            MsgCode = "asset.useful-life-required"
	MsgAssetUsefulLifeForExpensed         MsgCode = "asset.useful-life-for-expensed"
	MsgAssetMethodMissing                 MsgCode = "asset.method-missing"
	MsgAssetMethodInvalid                 MsgCode = "asset.method-invalid"
	MsgAssetAccountMissing                MsgCode = "asset.account-missing"
	MsgAssetUnknownAccount                MsgCode = "asset.unknown-account"
	MsgAssetDisposalDateMissing           MsgCode = "asset.disposal-date-missing"
	MsgAssetDisposalProceedsNegative      MsgCode = "asset.disposal-proceeds-negative"
	MsgAssetDisposalBeforeAcquisition     MsgCode = "asset.disposal-before-acquisition"
	MsgAssetScheduleRequired              MsgCode = "asset.schedule-required"
	MsgAssetScheduleSourceWithoutSchedule MsgCode = "asset.schedule-source-without-schedule"
	MsgAssetScheduleSourceIncomplete      MsgCode = "asset.schedule-source-incomplete"
	MsgAssetScheduleNotAscending          MsgCode = "asset.schedule-not-ascending"
	MsgAssetScheduleAmountNegative        MsgCode = "asset.schedule-amount-negative"
	MsgAssetScheduleBeforeAcquisition     MsgCode = "asset.schedule-before-acquisition"
	MsgAssetScheduleBeyondLife            MsgCode = "asset.schedule-beyond-life"
	MsgAssetScheduleAfterDisposal         MsgCode = "asset.schedule-after-disposal"
	MsgAssetScheduleTotalMismatch         MsgCode = "asset.schedule-total-mismatch"
	MsgAssetScheduleExceedsTotal          MsgCode = "asset.schedule-exceeds-total"
	MsgAssetScheduleForExpensed           MsgCode = "asset.schedule-for-expensed"
	MsgAssetScheduleLimit                 MsgCode = "asset.schedule-limit"
)

// Write-boundary structural codes — emitted by the iris/validate package's
// per-path validators (validateBookConfig, validateChart, validateJournal,
// validateNote, validateRaw, checkPathShape). These are the lighter pre-parse
// / shape checks, distinct from the semantic accounting.* and invariants.*
// codes above; the messages differ deliberately (e.g. the boundary chart
// checks don't echo the offending value), so they get their own codes rather
// than reusing the semantic ones. Pure-passthrough parser errors (yaml.v3
// text, stripPathPrefix output) stay un-coded — there is nothing to translate.
const (
	// Generic field-level.
	MsgFieldRequired MsgCode = "field.required"

	// Shared frontmatter shape errors (journals, assets, notes).
	MsgFrontmatterMissing      MsgCode = "frontmatter.missing"
	MsgFrontmatterUnterminated MsgCode = "frontmatter.unterminated"
	MsgFrontmatterEmpty        MsgCode = "frontmatter.empty"

	// Empty body, per file kind (messages differ by kind).
	MsgBodyEmptyConfig  MsgCode = "body.empty-config"
	MsgBodyEmptyJournal MsgCode = "body.empty-journal"
	MsgBodyEmptyAsset   MsgCode = "body.empty-asset"
	MsgBodyEmptyFiling  MsgCode = "body.empty-filing"

	// Path shape (checkPathShape + the dispatcher's unknown-prefix default).
	MsgPathNotUTF8       MsgCode = "path.not-utf8"
	MsgPathBackslash     MsgCode = "path.backslash"
	MsgPathAbsolute      MsgCode = "path.absolute"
	MsgPathTraversal     MsgCode = "path.traversal"
	MsgPathNotCanonical  MsgCode = "path.not-canonical"
	MsgPathNotPortable   MsgCode = "path.not-portable"
	MsgPathUnknownPrefix MsgCode = "path.unknown-prefix"

	// book.yaml field checks (validateBookConfig).
	MsgConfigSchemaVersionRequired MsgCode = "config.schema-version-required"
	MsgConfigRegionRequired        MsgCode = "config.region-required"
	MsgConfigCurrencyRequired      MsgCode = "config.currency-required"
	MsgConfigFiscalStartRange      MsgCode = "config.fiscal-start-range"
	MsgConfigScaleRange            MsgCode = "config.scale-range"

	// Region-overlay resolution (iris/overlay). The rules themselves carry
	// their own message.{en,ja} inside the overlay files; these are the
	// engine's messages *about* an overlay — a pin this binary cannot
	// honour, or a rule that failed to evaluate and was skipped.
	MsgOverlayRuleError        MsgCode = "overlay.rule-error"
	MsgOverlayConfigInvalid    MsgCode = "overlay.config-invalid"
	MsgOverlayNeedsNewerIris   MsgCode = "overlay.needs-newer-iris"
	MsgOverlayChecksIncomplete MsgCode = "overlay.checks-incomplete"
	MsgOverlayFieldInvalid     MsgCode = "overlay.field-invalid"
	MsgOverlayParamsInvalid    MsgCode = "overlay.params-invalid"
	// Recipe replay: a recorded artifact names the recipe + versions it
	// came from; the validator re-runs it. Unavailable = cannot judge
	// (warning); mismatch = the record did not come from its declared
	// inputs (error).
	MsgOverlayReplayUnavailable     MsgCode = "overlay.replay-unavailable"
	MsgOverlayReplayMismatch        MsgCode = "overlay.replay-mismatch"
	MsgPreparationReplayInvalid     MsgCode = "overlay.preparation-replay-invalid"
	MsgPreparationReplayUnavailable MsgCode = "overlay.preparation-replay-unavailable"
	MsgOverlayRecipeError           MsgCode = "overlay.recipe-error"
	// Continuity: carried openings follow the package policy, not the exact
	// release; a release that corrects an earlier one asks for a review.
	MsgOverlayOpeningNotContinued MsgCode = "overlay.opening-not-continued"
	MsgOverlayOpeningCorrected    MsgCode = "overlay.opening-corrected"
	MsgOverlayResultCorrected     MsgCode = "overlay.result-corrected"

	// chart-of-accounts.yaml boundary checks (validateChart).
	MsgChartBoundaryDuplicatePath   MsgCode = "chart-boundary.duplicate-path"
	MsgChartBoundaryDuplicateCode   MsgCode = "chart-boundary.duplicate-code"
	MsgChartBoundaryTypeInvalid     MsgCode = "chart-boundary.type-invalid"
	MsgChartBoundaryRetainedType    MsgCode = "chart-boundary.retained-type"
	MsgChartBoundaryRetainedTwice   MsgCode = "chart-boundary.retained-twice"
	MsgChartBoundaryContraUnknown   MsgCode = "chart-boundary.contra-unknown"
	MsgChartBoundaryContraSelf      MsgCode = "chart-boundary.contra-self"
	MsgChartBoundaryContraType      MsgCode = "chart-boundary.contra-type"
	MsgChartBoundaryContraChain     MsgCode = "chart-boundary.contra-chain"
	MsgChartBoundarySectionUnknown  MsgCode = "chart-boundary.section-unknown"
	MsgChartBoundarySectionType     MsgCode = "chart-boundary.section-type"
	MsgChartBoundaryCashType        MsgCode = "chart-boundary.cash-type"
	MsgChartBoundaryCashFlowUnknown MsgCode = "chart-boundary.cash-flow-unknown"

	// journal structural checks (validateJournal).
	MsgJournalDateRequired  MsgCode = "journal.date-required"
	MsgJournalStatusInvalid MsgCode = "journal.status-invalid"
	MsgJournalLinesRequired MsgCode = "journal.lines-required"
	MsgJournalLinesTooMany  MsgCode = "journal.lines-too-many"
	MsgJournalLinesWarn     MsgCode = "journal.lines-warn"
	MsgJournalLineNegative  MsgCode = "journal.line-negative"
	MsgJournalLineBothSides MsgCode = "journal.line-both-sides"
	MsgJournalLineNoSide    MsgCode = "journal.line-no-side"
	MsgJournalTooLargeParse MsgCode = "journal.too-large-parse"
	MsgJournalDateFuture    MsgCode = "journal.date-future"
	MsgJournalDatePast      MsgCode = "journal.date-past"
	MsgJournalNoSource      MsgCode = "journal.no-source"
	MsgJournalNoPayeeOrBody MsgCode = "journal.no-payee-or-body"
	MsgJournalUnlinkedRaw   MsgCode = "journal.unlinked-raw"
	MsgJournalOpenTodo      MsgCode = "journal.open-todo"

	// notes/** and raw/** size + encoding checks.
	MsgNoteTooLarge MsgCode = "note.too-large"
	MsgNoteNotUTF8  MsgCode = "note.not-utf8"
	MsgRawTooLarge  MsgCode = "raw.too-large"
)

// msgTemplate pairs EN and JA message templates for a code.
//
// Templates use named placeholders like {{.want}} — we don't need full
// text/template power, so the substitution is a tiny find/replace loop in
// FormatMessage. Keep templates short: error output is read in scannable
// chunks, not paragraphs.
type msgTemplate struct {
	en string
	ja string
}

var msgTemplates = map[MsgCode]msgTemplate{
	MsgBalanceAssertionInvalid:  {en: "balance assertion check unavailable: {{.err}}", ja: "残高照合を実行できません: {{.err}}"},
	MsgBalanceAssertionMismatch: {en: "assertion {{.id}}: {{.account}} at {{.date}} ({{.scope}}, {{.unit}}): actual {{.actual}}, expected {{.expected}}, difference {{.difference}}", ja: "残高照合 {{.id}}: {{.date}} の {{.account}}（{{.scope}}、{{.unit}}）は記録上 {{.actual}}、資料上 {{.expected}}、差額 {{.difference}} です"},
	MsgBalanceAssertionEvidence: {en: "assertion {{.id}}: evidence {{.path}} is {{.status}}; the observation is unverified", ja: "残高照合 {{.id}}: 元資料 {{.path}} が {{.status}} のため、資料との一致を確認できません"},
	MsgPriorYearInvalid:         {en: "cannot check config/prior-year.yaml: {{.err}}", ja: "config/prior-year.yaml を確認できません: {{.err}}"},
	MsgPriorYearOpening: {
		en: "{{.account}}: last year closed at {{.expected}}, but the opening-balances entry carries {{.actual}} (debit positive); re-run `iris yearend` in last year's book so both agree",
		ja: "{{.account}}: 前期末の残高 {{.expected}} と期首残高の仕訳の {{.actual}}（借方をプラス）が一致しません。前期の帳簿で `iris yearend` を実行し直してください",
	},
	MsgPriorYearOpeningEquity: {
		en: "equity: last year closed at {{.expected}} with its profit, but the opening-balances entry carries {{.actual}} (debit positive); re-run `iris yearend` in last year's book so both agree",
		ja: "純資産: 前期の利益を含む前期末の合計 {{.expected}} と期首残高の仕訳の {{.actual}}（借方をプラス）が一致しません。前期の帳簿で `iris yearend` を実行し直してください",
	},
	MsgInventorySameDayByName: {
		en: "{{.date}}: {{.unit}} goes in and out that day ({{.files}}), and the calculations take a day's entries in file-name order. To put them in the order they happened, give each name a number after the date ({{.date}}-01-…, {{.date}}-02-…)",
		ja: "{{.date}}: この日は {{.unit}} が増える仕訳と減る仕訳があり（{{.files}}）、計算はファイル名の順に行います。実際の順にするには、それぞれのファイル名の日付の後に番号を付けてください（{{.date}}-01-…、{{.date}}-02-…）",
	},
	MsgBookMissing:        {en: "config/book.yaml is missing", ja: "config/book.yaml が見つかりません"},
	MsgBookParseError:     {en: "cannot parse config/book.yaml: {{.err}}", ja: "config/book.yaml を解析できません: {{.err}}"},
	MsgChartMissing:       {en: "config/chart-of-accounts.yaml is missing", ja: "config/chart-of-accounts.yaml が見つかりません"},
	MsgChartParseError:    {en: "cannot parse chart-of-accounts: {{.err}}", ja: "勘定科目表を解析できません: {{.err}}"},
	MsgRulesParseError:    {en: "cannot parse rules.yaml: {{.err}}", ja: "rules.yaml を解析できません: {{.err}}"},
	MsgJournalParseError:  {en: "cannot parse journal: {{.err}}", ja: "仕訳を解析できません: {{.err}}"},
	MsgJournalLayoutMixed: {en: "mixed journal layout: {{.flat}} file(s) directly under journals/ and {{.nested}} in subfolders; engine is path-agnostic, but the canonical journals/YYYY-MM/ layout is easier to browse", ja: "仕訳のレイアウトが混在: journals/ 直下に {{.flat}} 件、サブフォルダ内に {{.nested}} 件。エンジンはパス非依存ですが、正規レイアウト journals/YYYY-MM/ の方が見やすくなります"},
	MsgAssetParseError:    {en: "cannot parse asset: {{.err}}", ja: "資産ファイルを解析できません: {{.err}}"},

	MsgFrontmatterFieldShape: {
		en: "`{{.field}}` (line {{.line}}): expected {{.expected}}, got {{.got}}.\nExample:\n{{.example}}",
		ja: "`{{.field}}` (行 {{.line}}): {{.expected}} が必要ですが、{{.got}} がありました。\n正しい例:\n{{.example}}",
	},

	MsgSchemaVersionMissing: {en: "missing or zero", ja: "未指定または 0 です"},
	MsgSchemaVersionFuture:  {en: "written by a newer iris (schema_version {{.got}}; this iris reads up to {{.max}}) — update iris", ja: "新しい iris で書かれています(schema_version {{.got}}。この iris が読めるのは {{.max}} まで)。iris を更新してください"},
	MsgDateMissing:          {en: "missing", ja: "未指定"},
	MsgStatusInvalid:        {en: "invalid status {{.got}} (must be draft or posted)", ja: "不正なステータス {{.got}}(draft または posted)"},
	MsgLinesTooFew:          {en: "must have at least 2 lines, got {{.got}}", ja: "明細は2行以上必要です(現在 {{.got}} 行)"},
	MsgLineBothSides:        {en: "cannot have both debit and credit on one line", ja: "1行に借方と貸方を同時に指定できません"},
	MsgLineNoSide:           {en: "must have either debit or credit", ja: "借方または貸方のいずれかを指定してください"},
	MsgLineNegative:         {en: "must be non-negative (use reversing entries, not negatives)", ja: "マイナス値は使えません(逆仕訳を立ててください)"},
	MsgLineImbalance:        {en: "double-entry imbalance: debits={{.debits}}, credits={{.credits}} (diff={{.diff}})", ja: "貸借が不一致: 借方={{.debits}}、貸方={{.credits}}(差 {{.diff}})"},
	MsgAccountMissing:       {en: "missing", ja: "未指定"},
	MsgAccountBadPath:       {en: "invalid account path: {{.err}}", ja: "不正な勘定科目パス: {{.err}}"},
	MsgAccountNoSection: {
		en: "account {{.account}} has no section, so the statements show it as unclassified, outside the subtotals — set section: in config/chart-of-accounts.yaml",
		ja: "勘定科目 {{.account}} に section がないため、決算書では区分なしとして小計の外に表示されます: config/chart-of-accounts.yaml で section を指定してください",
	},
	MsgAccountNoSectionUnlisted: {
		en: "account {{.account}} is not in the chart and no listed parent has a section, so the statements show it as unclassified, outside the subtotals — add it or a parent account to config/chart-of-accounts.yaml with section:",
		ja: "勘定科目 {{.account}} は勘定科目表になく、表にある親科目にも section がないため、決算書では区分なしとして小計の外に表示されます: この科目か親科目を config/chart-of-accounts.yaml に追加し、section を指定してください",
	},
	MsgAccountUnlisted: {
		en: "account {{.account}} is not in the chart, so the statements take its type and section from its prefix or nearest listed parent — add it to config/chart-of-accounts.yaml to give it its own name, code or section",
		ja: "勘定科目 {{.account}} は勘定科目表にないため、決算書では種類と区分をプレフィックスか表にある一番近い親科目から決めます: 独自の名称・コード・section を付けるなら config/chart-of-accounts.yaml に追加してください",
	},
	MsgAccountClosed: {
		en: "account {{.account}} was closed on {{.closed}}, before this entry's date {{.date}} — use another account, or move its closed date in config/chart-of-accounts.yaml if the account is still in use",
		ja: "勘定科目 {{.account}} は {{.closed}} で使用を終えていますが、この仕訳の日付は {{.date}} です: 別の勘定科目を使うか、まだ使う科目なら config/chart-of-accounts.yaml の closed を変更してください",
	},
	MsgAccountNotInChart:  {en: "account {{.path}} not found in chart", ja: "勘定科目 {{.path}} は勘定科目表にありません"},
	MsgChartDuplicatePath: {en: "duplicate account path {{.path}}", ja: "勘定科目パス {{.path}} が重複しています"},
	MsgChartDuplicateCode: {en: "duplicate account code {{.code}}", ja: "勘定科目コード {{.code}} が重複しています"},
	MsgChartInvalidType:   {en: "invalid type {{.got}}", ja: "不正な種別 {{.got}}"},
	MsgPathEmpty:          {en: "path must not be empty", ja: "パスを空にできません"},
	MsgPathEmptySegment:   {en: "path must not contain empty segment", ja: "パスに空のセグメントを含められません"},
	MsgPathTooShort:       {en: "path must have at least 2 segments separated by ':'", ja: "パスは ':' 区切りで2セグメント以上必要です"},

	// IMMUTABLE family.
	MsgImmutableBookID: {
		en: "book_id must equal {{.want}} (the book this file is stored under); got {{.got}}",
		ja: "book_id は {{.want}} と一致する必要があります(このファイルが保存されている帳簿のID): 現在 {{.got}}",
	},
	MsgImmutableFiscalStartMonth: {
		en: "cannot change from {{.prior}} to {{.got}} — book has prior seals or posted journals; reverting fixes this",
		ja: "{{.prior}} から {{.got}} へ変更できません: 既に締め済み期間または記帳済の仕訳が存在します(元に戻すと解決します)",
	},
	MsgImmutableRegion: {
		en: "cannot change from {{.prior}} to {{.got}} — region drives tax engine and starter chart at init time",
		ja: "{{.prior}} から {{.got}} へ変更できません: リージョンは初期化時に税務エンジンと初期勘定科目表を決定します",
	},
	MsgImmutableCurrency: {
		en: "cannot change from {{.prior}} to {{.got}} — every journal_lines.debit/credit is denominated in this",
		ja: "{{.prior}} から {{.got}} へ変更できません: 全ての仕訳明細の借方・貸方はこの通貨で記録されています",
	},
	MsgImmutableScale: {
		en: "cannot change from {{.prior}} to {{.got}} — every stored amount is an integer in 10^-prior units; flipping the exponent would re-interpret every journal line",
		ja: "{{.prior}} から {{.got}} へ変更できません: 全ての金額は 10^-{{.prior}} 単位の整数として記録されており、変更すると全仕訳の金額が再解釈されます",
	},

	MsgSchemaDowngrade: {
		en: "cannot downgrade schema_version from {{.prior}} to {{.got}} — restore to {{.prior}} or higher",
		ja: "schema_version を {{.prior}} から {{.got}} へダウングレードできません: {{.prior}} 以上に戻してください",
	},

	MsgArchiveMarkerLocked: {
		en: "cannot strip or unlock the archive marker — restore the full archive: block as last seen by the server",
		ja: "アーカイブマーカーを削除または解除できません: サーバーが最後に確認した archive: ブロックの内容を復元してください",
	},

	MsgMissingRefForward: {
		en: "{{.ref}} does not exist or is deleted — upload the raw file first or remove the citation",
		ja: "{{.ref}} は存在しないか削除済みです: 先に raw ファイルをアップロードするか、参照を削除してください",
	},
	MsgMissingRefReverse: {
		en: "cannot delete {{.path}} — cited by {{.count}} journal(s): {{.citers}}. Remove it from each journal's attachments, then sync again.",
		ja: "{{.path}} を削除できません: {{.count}} 件の仕訳から参照されています: {{.citers}}。各仕訳の attachments から外してから、もう一度同期してください。",
	},
	MsgMissingRefReverseMove: {
		en: "cannot move {{.path}} to {{.dest}} — {{.count}} journal(s) still cite the old path: {{.citers}}. Change their attachments to {{.dest}}, then sync again.",
		ja: "{{.path}} を {{.dest}} へ移動できません: {{.count}} 件の仕訳がまだ元のパスを参照しています: {{.citers}}。各仕訳の attachments を {{.dest}} に書き換えてから、もう一度同期してください。",
	},
	MsgMoveSourceKept: {
		en: "kept {{.path}}: its new copy {{.dest}} was refused ({{.code}}). Fix {{.dest}}, then sync again.",
		ja: "{{.path}} は残しています: 移動先の {{.dest}} が受け付けられませんでした（{{.code}}）。{{.dest}} を直してから、もう一度同期してください。",
	},

	MsgUnknownAccountStrict: {
		en: "account {{.account}} is not in the chart — add it to config/chart-of-accounts.yaml first, or fix the typo",
		ja: "勘定科目 {{.account}} は勘定科目表にありません: config/chart-of-accounts.yaml に追加するか、誤字を修正してください",
	},
	MsgUnknownAccountLenient: {
		en: "account {{.account}} is not in the chart — add it to config/chart-of-accounts.yaml or accept the convention (lenient mode)",
		ja: "勘定科目 {{.account}} は勘定科目表にありません: config/chart-of-accounts.yaml に追加するか、命名規約のまま受け入れてください(寛容モード)",
	},
	MsgUnknownAccountNoPrefix: {
		en: "account {{.account}} does not start with a recognized prefix ({{.prefixes}}); add it to config/chart-of-accounts.yaml or rename it",
		ja: "勘定科目 {{.account}} は認識されているプレフィックス({{.prefixes}})で始まっていません: config/chart-of-accounts.yaml に追加するか、名称を変更してください",
	},

	MsgChartCodeDuplicate: {
		en: "code {{.code}} assigned to {{.count}} accounts ({{.paths}}) — change all but one or remove the code (codes are optional, paths are the stable identifier)",
		ja: "コード {{.code}} が {{.count}} 件の勘定科目 ({{.paths}}) に割り当てられています: 1件を残して変更するか、コードを削除してください(コードは任意、パスが安定した識別子です)",
	},

	MsgPathDateMismatch: {
		en: "date {{.date}} is outside FY{{.fy}} ({{.start}}..{{.end}}) indicated by the folder; move the file to the FY folder for its date or change the date",
		ja: "日付 {{.date}} はフォルダが示す FY{{.fy}} ({{.start}}..{{.end}}) の範囲外です: 日付に対応する FY フォルダへ移動するか、日付を変更してください",
	},

	MsgFiscalYearMissing: {
		en: "config/book.yaml has no fiscal_year. A book covers one fiscal year, and books made before that are no longer supported — create a new book with `iris init --fiscal-year YYYY` and move the entries in",
		ja: "config/book.yaml に fiscal_year がありません。帳簿は1会計年度ごとに作るもので、それ以前に作った帳簿は使えなくなりました。`iris init --fiscal-year YYYY` で新しい帳簿を作り、仕訳を移してください",
	},

	MsgFiscalYearMismatch: {
		en: "fiscal_year {{.got}} is not this book's fiscal year {{.want}}. A book covers one fiscal year — start the next year's book with `iris yearend` instead",
		ja: "fiscal_year {{.got}} はこの帳簿の会計年度 {{.want}} と違います。帳簿は1会計年度ごとです。翌年度は `iris yearend` で新しい帳簿として始めてください",
	},

	MsgJournalBeforeBookYear: {
		en: "date {{.date}} is before FY{{.fy}}, the year this book covers; record it in that year's book, or change the date",
		ja: "日付 {{.date}} はこの帳簿の会計年度 FY{{.fy}} より前です。その年度の帳簿に記録するか、日付を変更してください",
	},

	MsgJournalAfterBookYear: {
		en: "date {{.date}} is in FY{{.next}}, after FY{{.fy}} this book covers; `iris yearend` moves it to the FY{{.next}} book",
		ja: "日付 {{.date}} は FY{{.next}} で、この帳簿の FY{{.fy}} より後です。`iris yearend` で FY{{.next}} の帳簿へ移ります",
	},

	MsgPathMonthMismatch: {
		en: "date {{.date}} does not match its folder {{.folder}}/; move the file to {{.want}}/ or change the date",
		ja: "日付 {{.date}} はフォルダ {{.folder}}/ と一致しません: {{.want}}/ へ移動するか、日付を変更してください",
	},

	MsgDateOutOfRange: {
		en: "date {{.date}} falls outside the plausible book range ({{.min}}..{{.max}}); change the date to a year known to this book",
		ja: "日付 {{.date}} は妥当な範囲 ({{.min}}..{{.max}}) を外れています: この帳簿に存在する年度の日付に変更してください",
	},

	MsgUnbalancedJournal: {
		en: "journal does not balance: debits={{.debits}}, credits={{.credits}}, net={{.net}} — every journal must have sum(debit) == sum(credit)",
		ja: "仕訳の貸借が一致していません: 借方={{.debits}}、貸方={{.credits}}、差={{.net}} — 全ての仕訳で借方合計と貸方合計が一致する必要があります",
	},

	MsgMigrationTooLarge: {
		en: "chart migrations would rewrite {{.total}} journal_lines (cap {{.cap}}) — split the rename across multiple chart writes: {{.detail}}",
		ja: "勘定科目表の移行は {{.total}} 件の仕訳明細を書き換えます(上限 {{.cap}}): 複数回の chart 書き込みに分割してください: {{.detail}}",
	},

	MsgStrictIncompatible: {
		en: "cannot flip strict_accounts to true while {{.count}} journal lines use accounts the chart doesn't list (sample: {{.samples}}); add the accounts to config/chart-of-accounts.yaml or fix the lines, then retry",
		ja: "strict_accounts を true に変更できません: {{.count}} 件の仕訳明細が勘定科目表に存在しない勘定を参照しています(例: {{.samples}})。chart-of-accounts.yaml に勘定を追加するか、仕訳側を修正してから再度実行してください",
	},

	MsgJournalExtension: {
		en: "journal files must end in .md; rename this one",
		ja: "仕訳ファイルは .md で終わる必要があります: ファイル名を変更してください",
	},
	MsgAssetExtension: {
		en: "asset files must end in .md; rename this one",
		ja: "資産ファイルは .md で終わる必要があります: ファイル名を変更してください",
	},
	MsgNoteExtension: {
		en: "note files must end in .md; rename this one",
		ja: "ノートファイルは .md で終わる必要があります: ファイル名を変更してください",
	},
	MsgFilingExtension: {
		en: "filings/ holds recorded return artifacts as .md files (frontmatter + body) — other extensions are not accepted here",
		ja: "filings/ には申告記録を .md(フロントマター + 本文)で置きます。他の拡張子は受け付けません",
	},
	MsgOverlayExtension: {
		en: "config/overlays/ accepts .yaml definitions and guides/*.md reference files",
		ja: "config/overlays/ には定義の .yaml と guides/ 内の参照用 .md を保存できます",
	},
	MsgFilingSourceIncomplete: {
		en: "source needs overlay and recipe — a filing is a recipe's recorded output, not a hand-written table",
		ja: "source には overlay と recipe が必要です。申告記録はレシピの出力の記録であり、手書きの表ではありません",
	},
	MsgFilingFiguresEmpty: {en: "figures is empty", ja: "figures が空です"},
	MsgFilingParseError:   {en: "cannot parse filing: {{.err}}", ja: "申告記録を解析できません: {{.err}}"},
	MsgOverlayFileTooLarge: {
		en: "a file in config/overlays/ may be at most {{.max}} bytes",
		ja: "config/overlays/ のファイルは {{.max}} バイトまでです",
	},
	MsgOverlayBookLayerError: {
		en: "config/overlays/ could not be loaded and is ignored: {{.err}}",
		ja: "config/overlays/ を読み込めないため無視します: {{.err}}",
	},
	MsgOverlayBookLayerStopped: {
		en: "config/overlays/ is trusted but could not be loaded, so the book's checks and calculations stop until it loads: {{.err}}",
		ja: "config/overlays/ は信頼済みですが読み込めないため、読み込めるようになるまで帳簿の検証と計算を止めます: {{.err}}",
	},
	MsgOverlayBookLayerUntrusted: {
		en: "this book carries its own packages (config/overlays/, book:{{.sha}}) that this machine has not trusted yet — review them and run `iris overlay trust` to enable them; until then only the published packages apply",
		ja: "この帳簿には独自のパッケージ(config/overlays/、book:{{.sha}})がありますが、このマシンではまだ信頼されていません — 内容を確認して `iris overlay trust` を実行すると有効になります。それまでは公開パッケージのみを適用します",
	},

	MsgEmptyRaw: {
		en: "raw file is empty, likely a half-finished upload; delete it or save the document again",
		ja: "raw ファイルが空です(中途半端なアップロードの可能性): 削除するか、書類を保存し直してください",
	},

	MsgUnknownConfigTypo: {
		en: "looks like a typo of {{.canonical}}; rename the file to it",
		ja: "{{.canonical}} の誤字の可能性があります: ファイル名を {{.canonical}} に変更してください",
	},

	MsgCurrencyScaleMismatch: {
		en: "scale={{.got}} is unusual for {{.currency}} (conventional value: {{.want}}); every amount is interpreted as 10^-{{.got}} {{.currency}} — confirm or change scale",
		ja: "{{.currency}} の scale={{.got}} は一般的ではありません(慣習値: {{.want}})。すべての金額は 10^-{{.got}} {{.currency}} として解釈されます。意図を確認し、必要なら scale を変更してください",
	},

	MsgAssetNameMissing: {
		en: "name is required",
		ja: "name は必須です",
	},
	MsgAssetAcquisitionDateMissing: {
		en: "acquisition_date is required (YYYY-MM-DD)",
		ja: "acquisition_date は必須です(YYYY-MM-DD)",
	},
	MsgAssetAcquisitionCostNonPositive: {
		en: "acquisition_cost must be positive (got {{.got}})",
		ja: "acquisition_cost は正の値が必要です(現在 {{.got}})",
	},
	MsgAssetSalvageNegative: {
		en: "salvage_value must be non-negative (got {{.got}})",
		ja: "salvage_value はマイナス値を使えません(現在 {{.got}})",
	},
	MsgAssetSalvageExceedsCost: {
		en: "salvage_value ({{.salvage}}) cannot exceed acquisition_cost ({{.cost}})",
		ja: "salvage_value ({{.salvage}}) は acquisition_cost ({{.cost}}) を超えられません",
	},
	MsgAssetUsefulLifeRequired: {
		en: "useful_life_months is required and must be positive for method {{.method}}",
		ja: "method {{.method}} では useful_life_months が必須で、正の値が必要です",
	},
	MsgAssetUsefulLifeForExpensed: {
		en: "useful_life_months must be 0 or omitted for method=expensed (got {{.got}})",
		ja: "method=expensed の場合 useful_life_months は 0 または省略してください(現在 {{.got}})",
	},
	MsgAssetMethodMissing: {
		en: "method is required",
		ja: "method は必須です",
	},
	MsgAssetMethodInvalid: {
		en: "invalid method {{.got}} (must be one of: {{.allowed}})",
		ja: "不正な method {{.got}}({{.allowed}} のいずれか)",
	},
	MsgAssetAccountMissing: {
		en: "{{.field}} is required (chart account path)",
		ja: "{{.field}} は必須です(勘定科目表のパス)",
	},
	MsgAssetUnknownAccount: {
		en: "{{.field}}={{.account}} is not in the chart — add it to config/chart-of-accounts.yaml first, or fix the typo",
		ja: "{{.field}}={{.account}} は勘定科目表にありません: config/chart-of-accounts.yaml に追加するか、誤字を修正してください",
	},
	MsgAssetDisposalDateMissing: {
		en: "disposal.date is required when disposal block is present (YYYY-MM-DD)",
		ja: "disposal ブロックがある場合 disposal.date は必須です(YYYY-MM-DD)",
	},
	MsgAssetDisposalProceedsNegative: {
		en: "disposal.proceeds must be non-negative (got {{.got}})",
		ja: "disposal.proceeds はマイナス値を使えません(現在 {{.got}})",
	},
	MsgAssetDisposalBeforeAcquisition: {
		en: "disposal.date {{.disposal}} is before acquisition_date {{.acquired}}",
		ja: "disposal.date {{.disposal}} が acquisition_date {{.acquired}} より前です",
	},
	MsgAssetScheduleRequired: {
		en: "method={{.method}} has no engine math — record the table under schedule: (a package's recipe writes it with provenance; see the manual's depreciation section)",
		ja: "method={{.method}} はエンジンが計算しない方式です。schedule: に償却表を記録してください(パッケージのレシピが根拠付きで書き込みます。マニュアルの減価償却の節を参照)",
	},
	MsgAssetScheduleSourceWithoutSchedule: {
		en: "schedule_source is set but there is no schedule to replay",
		ja: "schedule_source がありますが、再計算して照合する schedule がありません",
	},
	MsgAssetScheduleSourceIncomplete: {
		en: "schedule_source needs overlay and recipe (got overlay {{.overlay}}, recipe {{.recipe}})",
		ja: "schedule_source には overlay と recipe が必要です(現在 overlay {{.overlay}}、recipe {{.recipe}})",
	},
	MsgAssetScheduleNotAscending: {
		en: "schedule rows must be in ascending period order with no duplicates ({{.prev}} then {{.got}})",
		ja: "schedule の行は期間の昇順で、重複なく並べてください({{.prev}} の次が {{.got}})",
	},
	MsgAssetScheduleAmountNegative: {
		en: "schedule row {{.period}} has a negative amount ({{.got}})",
		ja: "schedule の {{.period}} の行がマイナス値です(現在 {{.got}})",
	},
	MsgAssetScheduleBeforeAcquisition: {
		en: "schedule row {{.period}} is before the acquisition month {{.acquired}}",
		ja: "schedule の {{.period}} の行が取得月 {{.acquired}} より前です",
	},
	MsgAssetScheduleBeyondLife: {
		en: "schedule row {{.period}} falls past the end of useful_life_months ({{.last}} is the last month)",
		ja: "schedule の {{.period}} の行が useful_life_months の範囲を超えています(最終月は {{.last}})",
	},
	MsgAssetScheduleAfterDisposal: {
		en: "schedule row {{.period}} is after the disposal month {{.disposed}} — rewrite the table when you dispose of an asset",
		ja: "schedule の {{.period}} の行が除却月 {{.disposed}} より後です: 除却したら表を書き直してください",
	},
	MsgAssetScheduleTotalMismatch: {
		en: "schedule rows total {{.total}} but acquisition_cost − salvage_value is {{.want}} (off by {{.diff}})",
		ja: "schedule の合計は {{.total}} ですが acquisition_cost − salvage_value は {{.want}} です(差額 {{.diff}})",
	},
	MsgAssetScheduleExceedsTotal: {
		en: "schedule rows total {{.total}}, more than acquisition_cost − salvage_value ({{.want}}) by {{.diff}}",
		ja: "schedule の合計 {{.total}} が acquisition_cost − salvage_value ({{.want}}) を {{.diff}} 超えています",
	},
	MsgAssetScheduleForExpensed: {
		en: "schedule should not be set for method=expensed — the whole cost is written off in the acquisition month; remove the schedule and let `iris asset depreciate` book the write-off",
		ja: "method=expensed では schedule を設定できません: 取得月に全額を償却します。schedule を削除し、償却の仕訳は `iris asset depreciate` で起こしてください",
	},
	MsgAssetScheduleLimit: {
		en: "{{.field}} exceeds the implementation limit of {{.limit}} rows/months",
		ja: "{{.field}} が実装上の上限 {{.limit}} 行・か月を超えています",
	},

	// Write-boundary structural codes (iris/validate). EN strings match the
	// pre-localization literals verbatim so the wire contract is unchanged.
	MsgFieldRequired:           {en: "required", ja: "必須です"},
	MsgFrontmatterMissing:      {en: "missing YAML frontmatter (expected leading --- delimiter)", ja: "YAML フロントマターがありません(先頭に --- 区切りが必要です)"},
	MsgFrontmatterUnterminated: {en: "unterminated YAML frontmatter (expected closing ---)", ja: "YAML フロントマターが閉じられていません(終端の --- が必要です)"},
	MsgFrontmatterEmpty:        {en: "empty YAML frontmatter", ja: "YAML フロントマターが空です"},

	MsgBodyEmptyConfig:  {en: "file is empty", ja: "ファイルが空です"},
	MsgBodyEmptyJournal: {en: "journal body is empty", ja: "仕訳の本文が空です"},
	MsgBodyEmptyAsset:   {en: "asset body is empty", ja: "資産ファイルの本文が空です"},
	MsgBodyEmptyFiling:  {en: "filing file is empty", ja: "申告記録ファイルが空です"},

	MsgPathNotUTF8:       {en: "must be valid UTF-8", ja: "有効な UTF-8 である必要があります"},
	MsgPathBackslash:     {en: "must use forward slashes", ja: "スラッシュ(/)で区切る必要があります"},
	MsgPathAbsolute:      {en: "must be book-relative (no leading /)", ja: "帳簿からの相対パスにしてください(先頭の / は不可)"},
	MsgPathTraversal:     {en: "path traversal not allowed", ja: "パスのトラバーサルは許可されていません"},
	MsgPathNotCanonical:  {en: "must not contain empty segments or a trailing slash", ja: "空のセグメントや末尾のスラッシュを含めないでください"},
	MsgPathNotPortable:   {en: "file and folder names must work on every OS: no trailing dot or space, no device name (CON, NUL, COM1 …), no < > : \" | ? * or control characters", ja: "ファイル名とフォルダ名はどの OS でも使える形にしてください(末尾のドットや空白、CON・NUL・COM1 などのデバイス名、< > : \" | ? * や制御文字は使えません)"},
	MsgPathUnknownPrefix: {en: "unknown path prefix; expected journals/, assets/, config/, notes/, raw/, compiled/, or a top-level file", ja: "不明なパスのプレフィックスです。journals/、assets/、config/、notes/、raw/、compiled/ またはトップレベルのファイルが必要です"},

	MsgConfigSchemaVersionRequired: {en: "required (positive integer)", ja: "必須です(正の整数)"},
	MsgConfigRegionRequired:        {en: "required (ISO 3166-1 alpha-2, e.g. JP)", ja: "必須です(ISO 3166-1 alpha-2、例: JP)"},
	MsgConfigCurrencyRequired:      {en: "required (ISO 4217, e.g. JPY)", ja: "必須です(ISO 4217、例: JPY)"},
	MsgConfigFiscalStartRange:      {en: "must be 1-12", ja: "1〜12 で指定してください"},
	MsgConfigScaleRange:            {en: "must be between 0 and {{.max}}", ja: "0〜{{.max}} で指定してください"},

	MsgOverlayRuleError: {
		en: "package rule {{.rule}} could not be evaluated and was skipped: {{.err}}",
		ja: "パッケージのルール {{.rule}} を評価できなかったためスキップしました: {{.err}}",
	},
	MsgOverlayConfigInvalid: {
		en: "{{.err}}",
		ja: "パッケージの設定が無効です: {{.err}}",
	},
	MsgOverlayNeedsNewerIris: {
		en: "this book uses {{.pins}}, newer than this iris can read — update iris (or install the exact copies with `iris overlay install`); until then its packages' checks don't run",
		ja: "この帳簿は {{.pins}} を使っていますが、この iris には新しすぎて読めません。iris を更新してください(または `iris overlay install` で同じ版を入れてください)。それまでパッケージのチェックは実行されません",
	},
	MsgOverlayFieldInvalid: {
		en: "{{.field}}: {{.err}}",
		ja: "{{.field}} の値が無効です: {{.err}}",
	},
	MsgOverlayParamsInvalid: {
		en: "{{.item}}: {{.err}}",
		ja: "{{.item}} のパラメーターが無効です: {{.err}}",
	},
	MsgOverlayReplayUnavailable: {
		en: "cannot replay {{.recipe}} for {{.what}}: {{.reason}} — the recorded figures are checked for shape only",
		ja: "{{.what}} の {{.recipe}} を再計算できません: {{.reason}} — 記録された数値は形式のみ検査します",
	},
	MsgOverlayChecksIncomplete: {
		en: "Package checks did not finish: {{.err}}",
		ja: "パッケージの検査を完了できませんでした: {{.err}}",
	},
	MsgOverlayOpeningNotContinued: {
		en: "opening {{.what}} carries an allocation basis from {{.label}} that this selection cannot continue: {{.reason}}. Select that package, or run iris yearend again from the prior year's Book with the selection this Book should use",
		ja: "期首 {{.what}} の取得費は {{.label}} で計算されていますが、いまの選択では引き継げません: {{.reason}}。そのパッケージを選択するか、この帳簿で使う選択にした前年度の帳簿から iris yearend をやり直してください",
	},
	MsgOverlayOpeningCorrected: {
		en: "opening {{.what}} was calculated by {{.recorded}}, whose results {{.current}} corrects: {{.note}}. Preview iris yearend from the prior year's Book; if the opening changes, refresh it (reopen the prior year first if it is sealed)",
		ja: "期首 {{.what}} は {{.recorded}} で計算されており、{{.current}} はその版の結果を訂正しています: {{.note}}。前年度の帳簿で iris yearend をプレビューし、期首が変わる場合は更新してください（前年度が封印済みなら先に再開してください）",
	},
	MsgOverlayResultCorrected: {
		en: "{{.what}}: recorded under {{.recorded}}, whose results {{.current}} corrects: {{.note}}. Run the calculation again; if the result changes, correct the record (reopen the year first if it is sealed)",
		ja: "{{.what}}: {{.recorded}} で記録されています。{{.current}} はその版の結果を訂正しています: {{.note}}。計算をやり直し、結果が変わる場合は記録を訂正してください（封印済みの年度は先に再開してください）",
	},
	MsgPreparationReplayInvalid: {
		en: "{{.field}}: saved preparation could not be verified: {{.err}}",
		ja: "{{.field}}: 保存された計算結果を検証できません: {{.err}}",
	},
	MsgPreparationReplayUnavailable: {
		en: "{{.field}}: saved preparation source unavailable: {{.err}}; the recorded value has not been replayed",
		ja: "{{.field}}: 保存された計算定義を利用できません: {{.err}}。記録された値の再計算は行っていません",
	},
	MsgOverlayReplayMismatch: {
		en: "replaying {{.recipe}} under {{.overlay}} does not reproduce the recorded {{.what}}: {{.detail}} — re-run the recipe or fix the inputs",
		ja: "{{.overlay}} の {{.recipe}} を再計算した結果が記録された{{.what}}と一致しません: {{.detail}} — レシピを再実行するか入力を修正してください",
	},
	MsgOverlayRecipeError: {
		en: "recipe {{.recipe}} failed: {{.err}}",
		ja: "レシピ {{.recipe}} の実行に失敗しました: {{.err}}",
	},

	MsgChartBoundaryDuplicatePath: {en: "duplicate account path", ja: "勘定科目パスが重複しています"},
	MsgChartBoundaryDuplicateCode: {en: "duplicate account code", ja: "勘定科目コードが重複しています"},
	MsgChartBoundaryTypeInvalid:   {en: "must be one of: asset, liability, equity, income, expense", ja: "asset, liability, equity, income, expense のいずれかを指定してください"},
	MsgChartBoundaryRetainedType:  {en: "only an equity account can set retained_earnings", ja: "retained_earnings は資本(equity)の勘定科目にのみ指定できます"},
	MsgChartBoundaryRetainedTwice: {en: "retained_earnings is already set on {{.first}}; only one account may set it", ja: "retained_earnings は既に {{.first}} に指定されています。指定できるのは1科目だけです"},
	MsgChartBoundaryContraUnknown: {en: "contra names {{.target}}, which is neither an account in this chart nor a parent of one", ja: "contra の {{.target}} は、この勘定科目表の科目でも、その親のパスでもありません"},
	MsgChartBoundaryContraSelf:    {en: "contra must name another account or a parent path, not this account or one beneath it", ja: "contra には、この科目自身やその下の科目ではなく、別の科目か親のパスを指定してください"},
	MsgChartBoundaryContraType:    {en: "contra names {{.target}}, a {{.got}} account; a contra account has the type of what it is deducted from ({{.want}})", ja: "contra の {{.target}} は {{.got}} の科目です。評価勘定の種類は、差し引く相手と同じ（{{.want}}）にしてください"},
	MsgChartBoundaryContraChain:   {en: "contra names {{.target}}, which is itself a contra account", ja: "contra の {{.target}} 自体が評価勘定です"},
	MsgChartBoundarySectionUnknown: {
		en: "unknown section {{.got}} — use sales, cost_of_sales, operating, non_operating, extraordinary or income_tax for income and expenses, current or non_current for assets and liabilities",
		ja: "不明な section {{.got}} です: 収益・費用は sales・cost_of_sales・operating・non_operating・extraordinary・income_tax、資産・負債は current・non_current を指定してください",
	},
	MsgChartBoundarySectionType: {
		en: "section {{.section}} is not used with {{.type}} accounts",
		ja: "section {{.section}} は種類が {{.type}} の科目には使えません",
	},
	MsgChartBoundaryCashType: {
		en: "cash: true marks an asset account as cash; this account is {{.type}}",
		ja: "cash: true は資産の科目を現金として扱う指定です。この科目の種類は {{.type}} です",
	},
	MsgChartBoundaryCashFlowUnknown: {
		en: "unknown cash_flow {{.got}} — use operating, investing or financing",
		ja: "不明な cash_flow {{.got}} です: operating・investing・financing のいずれかを指定してください",
	},

	MsgJournalDateRequired:  {en: "required (YYYY-MM-DD)", ja: "必須です(YYYY-MM-DD)"},
	MsgJournalStatusInvalid: {en: "must be draft or posted", ja: "draft または posted を指定してください"},
	MsgJournalLinesRequired: {en: "required (at least one line)", ja: "必須です(1行以上)"},
	MsgJournalLinesTooMany:  {en: "too many lines (max {{.max}})", ja: "明細行が多すぎます(上限 {{.max}})"},
	MsgJournalLinesWarn:     {en: "journal has {{.count}} lines (warn ≥{{.warn}}, hard cap {{.cap}}) — consider splitting into multiple journals if this isn't payroll/depreciation", ja: "仕訳に {{.count}} 行あります(警告 ≥{{.warn}}、上限 {{.cap}})— 給与や減価償却でなければ複数の仕訳に分割することを検討してください"},
	MsgJournalLineNegative:  {en: "debit/credit is negative — usually the side should be flipped", ja: "借方/貸方がマイナスです — 通常は貸借の側が逆になっています"},
	MsgJournalLineBothSides: {en: "exactly one of debit or credit must be set", ja: "借方と貸方はいずれか一方のみ指定してください"},
	MsgJournalLineNoSide:    {en: "either debit or credit must be set", ja: "借方または貸方のいずれかを指定してください"},
	MsgJournalTooLargeParse: {en: "journal exceeds the {{.max}}-byte parse limit — a file this large under journals/ is usually malformed or binary", ja: "仕訳がパース上限 {{.max}} バイトを超えています — journals/ 配下でこのサイズのファイルは通常、不正な形式かバイナリです"},
	MsgJournalDateFuture:    {en: "date {{.date}} is in the future (today: {{.today}}) — confirm this is a forward-dated entry", ja: "日付 {{.date}} は未来です(本日: {{.today}})— 先日付の仕訳であることをご確認ください"},
	MsgJournalDatePast:      {en: "date {{.date}} is more than {{.days}} days in the past (today: {{.today}}) — confirm the year is correct", ja: "日付 {{.date}} は {{.days}} 日以上前です(本日: {{.today}})— 年が正しいかご確認ください"},
	MsgJournalNoSource:      {en: "no causal source attachment — cite the receipt or statement under raw/ in attachments", ja: "根拠となる証憑が添付されていません — raw/ 配下の領収書や明細を attachments で紐付けてください"},
	MsgJournalNoPayeeOrBody: {en: "journal has neither payee nor description — add payee or a body note so reviewers can recognize this entry", ja: "仕訳に取引先も説明もありません — レビュー時に識別できるよう取引先または本文メモを追加してください"},
	MsgJournalUnlinkedRaw:   {en: "the body mentions {{.path}}, but attachments doesn't list it — add it under attachments so the entry links its evidence", ja: "本文に {{.path}} とありますが、attachments に入っていません — 証憑として紐付くよう attachments に追加してください"},
	MsgJournalOpenTodo:      {en: "open todo: {{.todo}} — check it ([x]) or remove it once done", ja: "未完了の todo: {{.todo}} — 済んだら [x] にするか削除してください"},

	MsgNoteTooLarge: {en: "note exceeds 10 MB", ja: "ノートが 10 MB を超えています"},
	MsgNoteNotUTF8:  {en: "notes must be valid UTF-8", ja: "ノートは有効な UTF-8 である必要があります"},
	MsgRawTooLarge:  {en: "raw file exceeds 10 MB", ja: "raw ファイルが 10 MB を超えています"},
}

// FormatMessage renders the EN or JA template for code, substituting named
// placeholders in args (each occurrence of `{{.key}}` is replaced with the
// stringified value). Unknown codes fall back to a diagnostic message so
// callers can still surface *something*; unknown languages fall back to EN.
func FormatMessage(code MsgCode, args map[string]any, lang string) string {
	tpl, ok := msgTemplates[code]
	if !ok {
		return fmt.Sprintf("[unknown message code: %s]", code)
	}
	s := tpl.en
	if lang == "ja" && tpl.ja != "" {
		s = tpl.ja
	}
	for k, v := range args {
		// An arg that is itself language-aware (a localText descriptor, say)
		// resolves against the render lang here rather than being frozen to
		// one language at construction time — so a JA template doesn't end up
		// with EN "expected/got" descriptors baked into its placeholders.
		rep := ""
		if lz, ok := v.(interface{ For(string) string }); ok {
			rep = lz.For(lang)
		} else {
			rep = fmt.Sprint(v)
		}
		s = strings.ReplaceAll(s, "{{."+k+"}}", rep)
	}
	return s
}
