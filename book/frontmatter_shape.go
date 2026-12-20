package book

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// localText pairs an EN and a JA rendering of a short noun phrase used
// inside a FrontmatterShapeIssue. Kept private to the book package
// because it's only useful for shape-issue descriptors — the wider
// MsgCode system handles structured messages elsewhere.
type localText struct {
	en string
	ja string
}

// For returns the language-appropriate rendering, falling back to EN
// when the JA variant is empty (so a half-translated descriptor still
// reads). Lang strings outside {"en","ja"} fall back to EN.
func (l localText) For(lang string) string {
	if lang == "ja" && l.ja != "" {
		return l.ja
	}
	return l.en
}

// Catalog of short descriptors the shape walker reuses. Defined once
// here so EN/JA stay in sync without scattering string literals across
// the file. Add entries as new shape rules need them.
var (
	descMapping      = localText{en: "a mapping (key: value pairs)", ja: "オブジェクト(キー: 値 のペア)"}
	descInteger      = localText{en: "an integer", ja: "整数"}
	descDateString   = localText{en: "a date string (YYYY-MM-DD)", ja: "日付文字列 (YYYY-MM-DD)"}
	descStatusString = localText{en: "a string: draft | posted", ja: "文字列: draft | posted"}
	descString       = localText{en: "a string", ja: "文字列"}
	descNumber       = localText{en: "a number", ja: "数値"}
	descTagsList     = localText{en: "a list of strings", ja: "文字列のリスト"}
	descAttachList   = localText{en: "a list of attachment objects", ja: "添付オブジェクトのリスト"}
	descAttachObject = localText{en: "an object with `path` (and optional `type`, `locator`)", ja: "`path` (必須) と `type`, `locator` (任意) を持つオブジェクト"}
	descAttachPath   = localText{en: "a string (relative path under raw/)", ja: "文字列 (raw/ 以下の相対パス)"}
	descLinesList    = localText{en: "a non-empty list of journal lines", ja: "1つ以上の仕訳行のリスト"}
	descLineObject   = localText{en: "an object with `account` and one of `debit` / `credit`", ja: "`account` と `debit` または `credit` を持つオブジェクト"}
)

// Kind-name descriptors keyed by yaml.Kind/Tag combinations.
var (
	gotMapping  = localText{en: "an object", ja: "オブジェクト"}
	gotList     = localText{en: "a list", ja: "リスト"}
	gotString   = localText{en: "a string", ja: "文字列"}
	gotInteger  = localText{en: "an integer", ja: "整数"}
	gotFloat    = localText{en: "a number", ja: "数値"}
	gotBool     = localText{en: "a boolean", ja: "真偽値"}
	gotNull     = localText{en: "null", ja: "null"}
	gotScalar   = localText{en: "a scalar", ja: "スカラー値"}
	gotAlias    = localText{en: "an alias", ja: "エイリアス"}
	gotDocument = localText{en: "a document", ja: "ドキュメント"}
	gotMissing  = localText{en: "missing", ja: "未指定"}
	gotUnknown  = localText{en: "unknown", ja: "不明"}
)

// FrontmatterShapeIssue is one specific mismatch between what the YAML
// frontmatter contains and what the schema expects — at the field
// level, with line/column from the source so the user can jump to it.
//
// The "expected shape" surface is a deliberate UX choice: the yaml
// library says "cannot unmarshal !!str into book.Attachment" which is
// meaningless to anyone who doesn't already know Go's internals. By
// owning the shape check ourselves we can say "attachments must be a
// list of objects" and show a paste-ready example.
type FrontmatterShapeIssue struct {
	// Field is the dotted/bracketed YAML key path: "lines[2].debit",
	// "attachments[0]", "schema_version".
	Field string

	// Line, Column are the source position the yaml lib parsed. 1-based
	// (Line 0 means "unknown" — the walker fell back to the doc start).
	Line   int
	Column int

	// Expected and Got are short shape descriptors. Both are bilingual
	// (localText) so Localize can render the issue in either language.
	Expected localText
	Got      localText

	// GotSample is a short " (\"value\")" snippet appended to Got when
	// the offending node was a scalar — gives the reader the actual
	// content inline. Same string for every language. Empty otherwise.
	GotSample string

	// Example is a multi-line YAML snippet showing the correct form,
	// indented two spaces and ready to drop under the relevant key.
	// Same in every language (YAML keys are not translated). Empty
	// when no actionable example exists for the issue.
	Example string
}

// localTextWithSuffix is a bilingual descriptor plus a non-localized
// trailing sample (the offending scalar's value). It satisfies the
// For(lang) interface FormatMessage late-binds, so the descriptor
// localizes while the user's own value stays verbatim in either language.
type localTextWithSuffix struct {
	text   localText
	suffix string
}

func (l localTextWithSuffix) For(lang string) string { return l.text.For(lang) + l.suffix }

// args returns the MsgFrontmatterFieldShape substitution map. The
// expected/got descriptors are the bilingual localText values themselves,
// not pre-resolved strings, so whoever renders picks the language — an
// Issue built from this and later Localize'd to JA gets JA descriptors
// rather than EN frozen in at construction time.
func (i FrontmatterShapeIssue) args() map[string]any {
	return map[string]any{
		"field":    i.Field,
		"line":     i.Line,
		"expected": i.Expected,
		"got":      localTextWithSuffix{i.Got, i.GotSample},
		"example":  i.Example,
	}
}

// Localize renders the issue in the given language. Combines the field
// name, line number, the expected/got descriptors, and the example
// snippet via MsgFrontmatterFieldShape.
func (i FrontmatterShapeIssue) Localize(lang string) string {
	return FormatMessage(MsgFrontmatterFieldShape, i.args(), lang)
}

// ToIssue promotes the shape issue into a report Issue carrying the
// MsgFrontmatterFieldShape code and bilingual descriptor args, so JA
// surfaces render fully-Japanese rather than a JA template with EN
// "expected/got" fragments.
func (i FrontmatterShapeIssue) ToIssue(filePath string) Issue {
	args := i.args()
	return Issue{
		Severity: "error",
		FilePath: filePath,
		Code:     MsgFrontmatterFieldShape,
		Args:     args,
		Message:  FormatMessage(MsgFrontmatterFieldShape, args, "en"),
	}
}

// FrontmatterError is the error type returned by ParseJournal* when the
// frontmatter doesn't match the schema in a way the shape walker can
// describe. Callers can errors.As it to surface per-field issues
// directly instead of dumping the yaml lib's raw message.
type FrontmatterError struct {
	Path   string
	Issues []FrontmatterShapeIssue
}

func (e *FrontmatterError) Error() string {
	if len(e.Issues) == 0 {
		return fmt.Sprintf("%s: frontmatter validation failed", e.Path)
	}
	first := e.Issues[0]
	return fmt.Sprintf("%s: line %d: %s (%d issue(s))",
		e.Path, first.Line, first.Field, len(e.Issues))
}

// validateJournalFrontmatterShape walks the parsed yaml.Node of a
// journal's frontmatter and returns one issue per shape mismatch. Runs
// before the typed-struct Unmarshal so user-facing errors carry the
// "expected" shape instead of yaml-lib internals.
//
// Coverage is intentionally finite — every issue this function emits is
// a known common mistake (attachments as a string list, lines missing,
// tags as a string, etc.). Anything not covered falls through to the
// typed Unmarshal which still surfaces, just with a less friendly
// message. Add to this walker as users hit new shape mistakes.
//
// node is expected to be the document root from yaml.Unmarshal of just
// the frontmatter slice (no doc-level wrapping). When the caller passes
// a yaml.DocumentNode wrapper we unwrap to its first Content entry.
func validateJournalFrontmatterShape(node *yaml.Node) []FrontmatterShapeIssue {
	root := unwrapDoc(node)
	if root == nil {
		return nil
	}
	if root.Kind != yaml.MappingNode {
		return []FrontmatterShapeIssue{{
			Field:    "frontmatter",
			Line:     root.Line,
			Column:   root.Column,
			Expected: descMapping,
			Got:      yamlKindLocal(root),
			Example:  frontmatterTopLevelExample(),
		}}
	}

	var issues []FrontmatterShapeIssue
	addBasicTypeCheck := func(name string, v *yaml.Node, expected localText, example string, accept func(*yaml.Node) bool) {
		if accept(v) {
			return
		}
		issues = append(issues, FrontmatterShapeIssue{
			Field:     name,
			Line:      v.Line,
			Column:    v.Column,
			Expected:  expected,
			Got:       yamlKindLocal(v),
			GotSample: describeScalarSample(v),
			Example:   example,
		})
	}

	// Walk top-level keys. yaml.MappingNode.Content alternates [key, value, key, value, ...].
	seenLines := false
	for i := 0; i+1 < len(root.Content); i += 2 {
		k := root.Content[i]
		v := root.Content[i+1]
		switch k.Value {
		case "schema_version":
			addBasicTypeCheck("schema_version", v, descInteger,
				"schema_version: 1",
				func(n *yaml.Node) bool { return isScalarOfTags(n, "!!int", "!!str") })
		case "date":
			addBasicTypeCheck("date", v, descDateString,
				"date: 2026-05-04",
				func(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.Tag != "!!null" })
		case "status":
			addBasicTypeCheck("status", v, descStatusString,
				"status: draft",
				func(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.Tag != "!!null" })
		case "payee":
			addBasicTypeCheck("payee", v, descString,
				`payee: "Acme Co."`,
				func(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode })
		case "tags":
			issues = append(issues, walkTags(v)...)
		case "attachments":
			issues = append(issues, walkAttachments(v)...)
		case "lines":
			seenLines = true
			issues = append(issues, walkLines(v)...)
		}
	}
	if !seenLines {
		// `lines` is required; the typed unmarshal would silently
		// produce an empty slice and accounting.ValidateJournal would
		// catch it later. Surface it here so the user sees one tidy
		// error instead of two layers of cascading failures.
		issues = append(issues, FrontmatterShapeIssue{
			Field:    "lines",
			Line:     root.Line,
			Column:   root.Column,
			Expected: descLinesList,
			Got:      gotMissing,
			Example:  linesExample(),
		})
	}
	return issues
}

func walkTags(v *yaml.Node) []FrontmatterShapeIssue {
	if v.Kind == yaml.ScalarNode && v.Tag == "!!null" {
		return nil
	}
	if v.Kind != yaml.SequenceNode {
		return []FrontmatterShapeIssue{{
			Field:     "tags",
			Line:      v.Line,
			Column:    v.Column,
			Expected:  descTagsList,
			Got:       yamlKindLocal(v),
			GotSample: describeScalarSample(v),
			Example:   "tags: [invoice, q1]",
		}}
	}
	var out []FrontmatterShapeIssue
	for i, item := range v.Content {
		if item.Kind != yaml.ScalarNode {
			out = append(out, FrontmatterShapeIssue{
				Field:    fmt.Sprintf("tags[%d]", i),
				Line:     item.Line,
				Column:   item.Column,
				Expected: descString,
				Got:      yamlKindLocal(item),
				Example:  "tags: [invoice, q1]",
			})
		}
	}
	return out
}

func walkAttachments(v *yaml.Node) []FrontmatterShapeIssue {
	if v.Kind == yaml.ScalarNode && v.Tag == "!!null" {
		return nil
	}
	if v.Kind != yaml.SequenceNode {
		return []FrontmatterShapeIssue{{
			Field:     "attachments",
			Line:      v.Line,
			Column:    v.Column,
			Expected:  descAttachList,
			Got:       yamlKindLocal(v),
			GotSample: describeScalarSample(v),
			Example:   attachmentsExample(),
		}}
	}
	var out []FrontmatterShapeIssue
	for i, item := range v.Content {
		field := fmt.Sprintf("attachments[%d]", i)
		if item.Kind != yaml.MappingNode {
			out = append(out, FrontmatterShapeIssue{
				Field:     field,
				Line:      item.Line,
				Column:    item.Column,
				Expected:  descAttachObject,
				Got:       yamlKindLocal(item),
				GotSample: describeScalarSample(item),
				Example:   attachmentsExample(),
			})
			continue
		}
		// Mapping — make sure `path` is present and a string.
		hasPath := false
		for j := 0; j+1 < len(item.Content); j += 2 {
			k := item.Content[j]
			vv := item.Content[j+1]
			switch k.Value {
			case "path":
				hasPath = true
				if vv.Kind != yaml.ScalarNode {
					out = append(out, FrontmatterShapeIssue{
						Field:    field + ".path",
						Line:     vv.Line,
						Column:   vv.Column,
						Expected: descAttachPath,
						Got:      yamlKindLocal(vv),
						Example:  attachmentsExample(),
					})
				}
			case "type", "locator":
				if vv.Kind != yaml.ScalarNode {
					out = append(out, FrontmatterShapeIssue{
						Field:    field + "." + k.Value,
						Line:     vv.Line,
						Column:   vv.Column,
						Expected: descString,
						Got:      yamlKindLocal(vv),
						Example:  attachmentsExample(),
					})
				}
			}
		}
		if !hasPath {
			out = append(out, FrontmatterShapeIssue{
				Field:    field + ".path",
				Line:     item.Line,
				Column:   item.Column,
				Expected: descAttachPath,
				Got:      gotMissing,
				Example:  attachmentsExample(),
			})
		}
	}
	return out
}

func walkLines(v *yaml.Node) []FrontmatterShapeIssue {
	if v.Kind != yaml.SequenceNode {
		return []FrontmatterShapeIssue{{
			Field:     "lines",
			Line:      v.Line,
			Column:    v.Column,
			Expected:  descLinesList,
			Got:       yamlKindLocal(v),
			GotSample: describeScalarSample(v),
			Example:   linesExample(),
		}}
	}
	var out []FrontmatterShapeIssue
	for i, item := range v.Content {
		field := fmt.Sprintf("lines[%d]", i)
		if item.Kind != yaml.MappingNode {
			out = append(out, FrontmatterShapeIssue{
				Field:     field,
				Line:      item.Line,
				Column:    item.Column,
				Expected:  descLineObject,
				Got:       yamlKindLocal(item),
				GotSample: describeScalarSample(item),
				Example:   linesExample(),
			})
			continue
		}
		// Per-key shape (don't enforce semantic balance here — that's
		// accounting.ValidateJournal's job once the parse succeeds).
		for j := 0; j+1 < len(item.Content); j += 2 {
			k := item.Content[j]
			vv := item.Content[j+1]
			switch k.Value {
			case "account", "memo":
				if vv.Kind != yaml.ScalarNode {
					out = append(out, FrontmatterShapeIssue{
						Field:    field + "." + k.Value,
						Line:     vv.Line,
						Column:   vv.Column,
						Expected: descString,
						Got:      yamlKindLocal(vv),
						Example:  linesExample(),
					})
				}
			case "debit", "credit":
				// Null is intentional for reducing postings — see the
				// comment on ParseJournalBytes about "The numeric value
				// MAY be omitted (null scalar) … the booking engine is
				// expected to fill it later."
				if vv.Kind == yaml.ScalarNode && vv.Tag == "!!null" {
					continue
				}
				if !isScalarOfTags(vv, "!!int", "!!float", "!!str") {
					out = append(out, FrontmatterShapeIssue{
						Field:    field + "." + k.Value,
						Line:     vv.Line,
						Column:   vv.Column,
						Expected: descNumber,
						Got:      yamlKindLocal(vv),
						Example:  linesExample(),
					})
				}
			}
		}
	}
	return out
}

// --- helpers ---

func unwrapDoc(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.DocumentNode {
		if len(n.Content) == 0 {
			return nil
		}
		return n.Content[0]
	}
	return n
}

func yamlKindLocal(n *yaml.Node) localText {
	if n == nil {
		return gotMissing
	}
	switch n.Kind {
	case yaml.MappingNode:
		return gotMapping
	case yaml.SequenceNode:
		return gotList
	case yaml.ScalarNode:
		switch n.Tag {
		case "!!str":
			return gotString
		case "!!int":
			return gotInteger
		case "!!float":
			return gotFloat
		case "!!bool":
			return gotBool
		case "!!null":
			return gotNull
		default:
			return gotScalar
		}
	case yaml.AliasNode:
		return gotAlias
	case yaml.DocumentNode:
		return gotDocument
	}
	return gotUnknown
}

// describeScalarSample appends a short " (\"hello\")" snippet when the
// node is a scalar, so the user sees the offending value inline. Long
// values are truncated. Empty for non-scalars.
func describeScalarSample(n *yaml.Node) string {
	if n == nil || n.Kind != yaml.ScalarNode {
		return ""
	}
	v := n.Value
	const max = 32
	if len(v) > max {
		v = v[:max] + "…"
	}
	return fmt.Sprintf(" (%q)", v)
}

func isScalarOfTags(n *yaml.Node, tags ...string) bool {
	if n == nil || n.Kind != yaml.ScalarNode {
		return false
	}
	for _, t := range tags {
		if n.Tag == t || n.Tag == "" {
			return true
		}
	}
	return false
}

// --- example snippets (kept here so they appear next to the validator
// that surfaces them, not in a stringly-typed message catalog) ---

func attachmentsExample() string {
	return strings.TrimRight(""+
		"attachments:\n"+
		"  - path: raw/2026/05/example-com-invoice-01.pdf\n"+
		"    type: invoice", "\n")
}

func linesExample() string {
	return strings.TrimRight(""+
		"lines:\n"+
		"  - account: Expenses:Office\n"+
		"    debit: 1000\n"+
		"  - account: Assets:Cash\n"+
		"    credit: 1000", "\n")
}

func frontmatterTopLevelExample() string {
	return strings.TrimRight(""+
		"schema_version: 1\n"+
		"date: 2026-05-04\n"+
		"status: draft\n"+
		"payee: \"Acme Co.\"\n"+
		"lines:\n"+
		"  - account: Expenses:Office\n"+
		"    debit: 1000\n"+
		"  - account: Assets:Cash\n"+
		"    credit: 1000", "\n")
}
