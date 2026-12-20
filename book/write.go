package book

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"

	"gopkg.in/yaml.v3"
)

// WriteJournal writes a journal entry to the given path as markdown + YAML
// frontmatter in canonical form. Creates parent directories as needed.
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
func WriteJournal(path string, j Journal, scale int, units Units) error {
	content, err := SerializeJournal(j, scale, units)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, content)
}

// SerializeJournal renders a Journal as canonical markdown + YAML frontmatter
// bytes. The body is appended after the closing frontmatter delimiter.
// scale and units have the same meaning as in WriteJournal.
func SerializeJournal(j Journal, scale int, units Units) ([]byte, error) {
	out := journalForWrite(j, scale, units)
	var buf bytes.Buffer
	buf.WriteString("---\n")
	if err := encodeYAML(&buf, out); err != nil {
		return nil, fmt.Errorf("encode frontmatter: %w", err)
	}
	buf.WriteString("---\n")
	writeBody(&buf, j.Body)
	return Canonicalize(buf.Bytes()), nil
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
	if err := encodeYAML(&buf, v); err != nil {
		return nil, fmt.Errorf("encode yaml: %w", err)
	}
	return Canonicalize(buf.Bytes()), nil
}

// WriteTextFile writes arbitrary text content to path in canonical form.
func WriteTextFile(path string, content []byte) error {
	return writeFileAtomic(path, Canonicalize(content))
}

// writeFileAtomic writes to path via a temp file + rename so a reader
// (iris view, an editor, an AI client) never sees a partial write.
func writeFileAtomic(path string, content []byte) error {
	return WriteFileAtomic(path, content)
}

// WriteFileAtomic replaces a working-tree file via a hidden temp sibling and
// rename, creating parent directories. A rewrite keeps the file's mode, so git
// sees no mode change; a new file gets 0644 less the umask, like os.WriteFile.
func WriteFileAtomic(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var keep os.FileMode
	if info, err := os.Stat(path); err == nil {
		keep = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	tmp, err := createSibling(path)
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	fail := func(err error) error {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if keep != 0 {
		if err := tmp.Chmod(keep); err != nil {
			return fail(err)
		}
	}
	if _, err := tmp.Write(content); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}

// createSibling is os.CreateTemp with 0644 instead of 0600, so the umask
// decides a new file's mode.
func createSibling(path string) (*os.File, error) {
	dir, base := filepath.Split(path)
	for range 10000 {
		name := filepath.Join(dir, "."+base+".tmp."+strconv.FormatUint(rand.Uint64(), 36))
		f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
		if os.IsExist(err) {
			continue
		}
		return f, err
	}
	return nil, &os.PathError{Op: "createtemp", Path: filepath.Join(dir, "."+base+".tmp.*"), Err: os.ErrExist}
}
