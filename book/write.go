package book

import (
	"bytes"
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/internal/atomicfile"
)

// WriteJournal writes a journal entry to rel in the book at root (WriteRecord)
// as markdown + YAML frontmatter in canonical form.
//
// scale is the book's minor-unit exponent — emitted amounts use exactly
// `scale` fractional digits (so JPY/scale=0 emits `1234`, USD/scale=2
// emits `12.34` / `12.00`).
//
// units is the book's unit table; lines carrying a non-empty Unit emit
// `quantity` at the resolved precision: explicit unit overrides first,
// then built-in currency precision.
//
// A line whose Side is set but whose Debit/Credit value is 0 emits the
// corresponding key with a null scalar (`debit:` or `credit:`) — the
// reducing-posting-awaiting-fill shape. Every non-zero amount is written,
// including one on the other side, so a line validate refuses for naming
// both keeps both and is still refused after a rewrite.
//
// The written content is guaranteed to be canonical (Canonicalize(content)
// == content), so subsequent reads hash to the same value.
func WriteJournal(root, rel string, j Journal, scale int, units Units) error {
	content, err := SerializeJournal(j, scale, units)
	if err != nil {
		return err
	}
	return WriteRecord(root, rel, content)
}

// SerializeJournal renders a Journal as canonical markdown + YAML frontmatter
// bytes. The body is appended after the closing frontmatter delimiter.
// scale and units have the same meaning as in WriteJournal.
func SerializeJournal(j Journal, scale int, units Units) ([]byte, error) {
	out := journalForWrite(j, scale, units)
	var buf bytes.Buffer
	buf.WriteString("---\n")
	if err := booktext.EncodeYAML(&buf, out); err != nil {
		return nil, fmt.Errorf("encode frontmatter: %w", err)
	}
	buf.WriteString("---\n")
	booktext.WriteBody(&buf, j.Body)
	return booktext.Canonicalize(buf.Bytes()), nil
}

// JournalLinesNode writes journal lines as a journal file lists them.
func JournalLinesNode(lines []JournalLine, scale int, units Units) (*yaml.Node, error) {
	var node yaml.Node
	if err := node.Encode(journalForWrite(Journal{Lines: lines}, scale, units).Lines); err != nil {
		return nil, err
	}
	return &node, nil
}

// journalForWrite builds a yaml-friendly shadow of Journal with amounts
// pre-rendered as scale-precision decimal scalars. yaml.v3 emits the
// scalar nodes plain (unquoted), matching `12.34` / `1234`.
func journalForWrite(j Journal, scale int, units Units) outJournal {
	out := outJournal{
		SchemaVersion: j.SchemaVersion,
		Date:          j.Date,
		Payee:         j.Payee,
		Status:        j.Status,
		Extra:         j.Extra,
		Lines:         make([]outJournalLine, len(j.Lines)),
	}
	for _, tag := range j.Tags {
		out.Tags = append(out.Tags, tag)
	}
	for _, a := range j.Attachments {
		out.Attachments = append(out.Attachments, outAttachment{Path: a.Path, Type: a.Type, Locator: a.Locator})
	}
	for i, l := range j.Lines {
		ol := outJournalLine{Account: l.Account, Memo: l.Memo, Unit: l.Unit, Lot: l.Lot}

		// Direction emission. Every non-zero amount is written; Side
		// decides which key is written empty when its amount is zero (a
		// reducing posting awaiting its fill). A line built without Side
		// (sample books, older fixtures) takes it from its non-zero amount.
		side := l.Side
		if side == "" {
			switch {
			case l.Debit != 0:
				side = SideDebit
			case l.Credit != 0:
				side = SideCredit
			}
		}
		if l.Debit != 0 {
			ol.Debit = amountScalar(l.Debit, scale)
		} else if side == SideDebit {
			ol.Debit = nullScalar()
		}
		if l.Credit != 0 {
			ol.Credit = amountScalar(l.Credit, scale)
		} else if side == SideCredit {
			ol.Credit = nullScalar()
		}

		if l.Unit != "" {
			// Unit scale comes from the unit table; fall through to
			// scale=0 if the symbol isn't registered, which mirrors what
			// the parser would already have refused. Writer never gates —
			// callers are responsible for handing in the same table the
			// parser used.
			uscale := 0
			if u, ok := units.Lookup(l.Unit); ok {
				uscale = u.Scale
			}
			ol.Quantity = amountScalar(l.Quantity, uscale)
		}
		// Jurisdiction-specific line fields (e.g. the JP `tax:` block)
		// flow back out through the inline Extra map as top-level keys.
		ol.Extra = l.Extra
		out.Lines[i] = ol
	}
	return out
}

// nullScalar returns a yaml.Node that renders as an empty value after
// the key — i.e. `debit:` with nothing on the right. The combination of
// Tag="!!null" and Value="" is what yaml.v3 emits without a placeholder
// like `null` or `~` so the on-disk form stays terse.
func nullScalar() *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: ""}
}

func amountScalar(minor int64, scale int) *yaml.Node {
	tag := "!!int"
	if scale > 0 {
		tag = "!!float"
	}
	return &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   tag,
		Value: FormatDecimalAmount(minor, scale),
	}
}

type outJournal struct {
	SchemaVersion int              `yaml:"schema_version"`
	Date          Date             `yaml:"date"`
	Payee         string           `yaml:"payee,omitempty"`
	Status        JournalStatus    `yaml:"status"`
	Tags          []string         `yaml:"tags,omitempty"`
	Attachments   []outAttachment  `yaml:"attachments,omitempty"`
	Lines         []outJournalLine `yaml:"lines"`
	// yaml.v3 writes an inline map after every field: the keys iris doesn't
	// name come after lines, in key order.
	Extra map[string]any `yaml:",inline"`
}

type outAttachment struct {
	Path    string         `yaml:"path"`
	Type    AttachmentType `yaml:"type,omitempty"`
	Locator string         `yaml:"locator,omitempty"`
}

type outJournalLine struct {
	Lot      string         `yaml:"lot,omitempty"`
	Account  string         `yaml:"account"`
	Debit    *yaml.Node     `yaml:"debit,omitempty"`
	Credit   *yaml.Node     `yaml:"credit,omitempty"`
	Quantity *yaml.Node     `yaml:"quantity,omitempty"`
	Unit     string         `yaml:"unit,omitempty"`
	Memo     string         `yaml:"memo,omitempty"`
	Extra    map[string]any `yaml:",inline"`
}

// WriteYAML marshals v as YAML and writes to path in canonical text form.
func WriteYAML(path string, v interface{}) error {
	b, err := marshalYAMLCanonical(v)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, b)
}

// marshalYAMLCanonical renders v as canonical YAML bytes — the exact
// bytes WriteYAML puts on disk (2-space indent, canonical text form).
func marshalYAMLCanonical(v interface{}) ([]byte, error) {
	var buf bytes.Buffer
	if err := booktext.EncodeYAML(&buf, v); err != nil {
		return nil, fmt.Errorf("encode yaml: %w", err)
	}
	return booktext.Canonicalize(buf.Bytes()), nil
}

// WriteTextFile writes text to rel in the book at root (WriteRecord) in
// canonical form.
func WriteTextFile(root, rel string, content []byte) error {
	return WriteRecord(root, rel, booktext.Canonicalize(content))
}

func writeFileAtomic(path string, content []byte) error {
	return WriteFileAtomic(path, content)
}

// WriteFileAtomic replaces a working-tree file so a reader (iris view, an
// editor, an AI client) never sees a partial write, and a power cut leaves the
// old file or the new one. It creates parent directories. A rewrite keeps the
// file's mode, so git sees no mode change; a new file gets 0644 less the umask.
func WriteFileAtomic(path string, content []byte) error {
	return atomicfile.Write(path, content, 0o644)
}

// WriteRecord is WriteFileAtomic for the file at rel, a slash-separated path
// inside the book at root. The book may be someone else's: a folder in it that
// is a link is refused, so nothing is written outside the book.
func WriteRecord(root, rel string, content []byte) error {
	return atomicfile.WriteUnder(root, rel, content, 0o644)
}
