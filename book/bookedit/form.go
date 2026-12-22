package bookedit

import (
	"fmt"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/internal/bykey"
)

// JournalFormLine is one line of an entry edited in a form. Source is its index
// in the document, so what the form doesn't show survives: quantities, lots,
// concern fields and comments. A new line has Source -1. Amount 0 leaves the
// amount blank, the shape journal completion fills in.
type JournalFormLine struct {
	Source  int
	Account string
	Side    book.Side
	Amount  int64
	Memo    string
	// Fields sets declared concern fields by dotted path; a nil value removes one.
	Fields map[string]any
}

// JournalForm is the part of an entry a form can show.
type JournalForm struct {
	Date  string // YYYY-MM-DD
	Payee string
	Tags  []string
	Lines []JournalFormLine
	Body  string
}

// ApplyJournalForm edits a draft or a posted entry in place, keeping source
// comments, opaque fields and everything the form doesn't name. It never changes
// the status. A form can't carry accounting views, so those are edited as source.
func ApplyJournalForm(d *booktext.Document, form JournalForm, scale int) (*booktext.Document, error) {
	if d.HasViews() {
		return nil, fmt.Errorf("%s: a form can't carry accounting views; edit the source", d.Path)
	}
	root := d.Root()
	status := booktext.MappingValue(root, "status")
	if status == nil || status.Tag != "!!str" {
		return nil, fmt.Errorf("%s: a form edits only a draft or a posted entry", d.Path)
	}
	if s := book.NormalizeStatus(book.JournalStatus(status.Value)); s != book.StatusDraft && s != book.StatusPosted {
		return nil, fmt.Errorf("%s: a form edits only a draft or a posted entry", d.Path)
	}
	if _, err := time.Parse("2006-01-02", form.Date); err != nil {
		return nil, fmt.Errorf("%s: invalid date %q", d.Path, form.Date)
	}
	old := booktext.MappingValue(root, "lines")
	if old != nil && old.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("%s: lines must be a list", d.Path)
	}
	return d.Rewrite(func(r *booktext.Revision) error {
		if body := strings.TrimSpace(form.Body); body != strings.TrimSpace(string(r.Body)) {
			r.Body = nil
			if body != "" {
				r.Body = []byte("\n" + body + "\n")
			}
		}
		if err := applyForm(r.Root, form, scale); err != nil {
			return fmt.Errorf("%s: %w", d.Path, err)
		}
		return nil
	})
}

// applyForm sets what the form shows in an entry's frontmatter.
func applyForm(root *yaml.Node, form JournalForm, scale int) error {
	old := booktext.CloneNode(booktext.MappingValue(root, "lines"))
	setScalar(root, "date", "!!timestamp", form.Date)
	if payee := strings.TrimSpace(form.Payee); payee != "" {
		setScalarBefore(root, "payee", payee, "lines")
	} else {
		dropKey(root, "payee")
	}
	if err := applyFormTags(root, form.Tags); err != nil {
		return err
	}
	lines := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for i, edit := range form.Lines {
		line := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		if edit.Source >= 0 {
			if old == nil || edit.Source >= len(old.Content) {
				return fmt.Errorf("line %d has no source", i+1)
			}
			line = booktext.CloneNode(old.Content[edit.Source])
		}
		if err := applyFormLine(line, edit, scale); err != nil {
			return fmt.Errorf("line %d: %w", i+1, err)
		}
		lines.Content = append(lines.Content, line)
	}
	if existing := booktext.MappingValue(root, "lines"); existing != nil {
		lines.HeadComment, lines.LineComment, lines.FootComment = existing.HeadComment, existing.LineComment, existing.FootComment
		*existing = *lines
	} else {
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "lines"}, lines)
	}
	return nil
}

// WithoutBlankLines drops the journal lines that hold nothing: every value empty
// and no comment. A form's spare row is one, and journal completion would count
// it as a second missing amount. A line holding anything else, such as a
// quantity the form doesn't show, stays. Content comes back as it is when no
// line is blank, and when the entry has accounting views, which address lines
// by position. Dropped holds the positions of the lines it removed.
func WithoutBlankLines(path string, content []byte) (out []byte, dropped []int, err error) {
	d, err := booktext.ParseDocument(path, content)
	if err != nil {
		return nil, nil, err
	}
	if d.HasViews() {
		return content, nil, nil
	}
	lines := booktext.MappingValue(d.Root(), "lines")
	if lines == nil || lines.Kind != yaml.SequenceNode {
		return content, nil, nil
	}
	kept := make([]*yaml.Node, 0, len(lines.Content))
	for i, line := range lines.Content {
		if blankLine(line) {
			dropped = append(dropped, i)
		} else {
			kept = append(kept, line)
		}
	}
	if len(dropped) == 0 {
		return content, nil, nil
	}
	next, err := d.Rewrite(func(r *booktext.Revision) error {
		booktext.MappingValue(r.Root, "lines").Content = kept
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return next.Bytes(), dropped, nil
}

func blankLine(line *yaml.Node) bool {
	commented := func(n *yaml.Node) bool { return n.HeadComment != "" || n.LineComment != "" || n.FootComment != "" }
	if line.Kind != yaml.MappingNode || commented(line) {
		return false
	}
	for i := 1; i < len(line.Content); i += 2 {
		key, value := line.Content[i-1], line.Content[i]
		if commented(key) || commented(value) || value.Kind != yaml.ScalarNode {
			return false
		}
		if tag := value.ShortTag(); tag != "!!null" && (tag != "!!str" || value.Value != "") {
			return false
		}
	}
	return true
}

// CorrectionDraft starts a correcting entry from a posted journal: the same
// lines with their sides swapped, as a new draft. It drops what belongs to the
// original alone, such as a recorded calculation's provenance.
func CorrectionDraft(d *booktext.Document, note string) (*booktext.Document, error) {
	if d.HasViews() {
		return nil, fmt.Errorf("%s: a correction can't be derived from accounting views", d.Path)
	}
	source := d.Root()
	if lines := booktext.MappingValue(source, "lines"); lines == nil || lines.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("%s: a correction needs recorded lines", d.Path)
	}
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, key := range []string{"schema_version", "date", "status", "payee", "tags", "attachments", "lines"} {
		if value := booktext.MappingValue(source, key); value != nil {
			root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
		}
	}
	setScalar(root, "status", "!!str", string(book.StatusDraft))
	for _, line := range booktext.MappingValue(root, "lines").Content {
		if line.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("%s: a correction needs plain lines", d.Path)
		}
		for i := 0; i < len(line.Content); i += 2 {
			switch key := line.Content[i]; key.Value {
			case "debit":
				key.Value = "credit"
			case "credit":
				key.Value = "debit"
			}
		}
	}
	return d.Rewrite(func(r *booktext.Revision) error {
		r.Root, r.Body = root, []byte("\n"+note+"\n")
		return nil
	})
}

func applyFormTags(root *yaml.Node, tags []string) error {
	current := []string{}
	if node := booktext.MappingValue(root, "tags"); node != nil {
		if err := node.Decode(&current); err != nil {
			return fmt.Errorf("tags: %w", err)
		}
	}
	if strings.Join(current, "\x00") == strings.Join(tags, "\x00") {
		return nil
	}
	dropKey(root, "tags")
	if len(tags) == 0 {
		return nil
	}
	var node yaml.Node
	if err := node.Encode(tags); err != nil {
		return err
	}
	node.Style = yaml.FlowStyle
	insertBefore(root, "tags", &node, "lines")
	return nil
}

func applyFormLine(line *yaml.Node, edit JournalFormLine, scale int) error {
	if line.Kind != yaml.MappingNode {
		return fmt.Errorf("a line must be a mapping")
	}
	if edit.Side != book.SideDebit && edit.Side != book.SideCredit {
		return fmt.Errorf("a line must be a debit or a credit")
	}
	setScalar(line, "account", "!!str", edit.Account)
	own, other := string(book.SideDebit), string(book.SideCredit)
	if edit.Side == book.SideCredit {
		own, other = other, own
	}
	tag, value := "!!null", "null"
	if edit.Amount != 0 {
		tag, value = "!!int", book.FormatDecimalAmount(edit.Amount, scale)
		if scale > 0 {
			tag = "!!float"
		}
	}
	if booktext.MappingValue(line, own) == nil && booktext.MappingValue(line, other) != nil {
		for i := 0; i < len(line.Content); i += 2 {
			if line.Content[i].Value == other {
				line.Content[i].Value = own
			}
		}
	}
	dropKey(line, other)
	setScalar(line, own, tag, value)
	if memo := strings.TrimSpace(edit.Memo); memo != "" {
		setScalar(line, "memo", "!!str", memo)
	} else {
		dropKey(line, "memo")
	}
	for path, value := range bykey.All(edit.Fields) {
		if err := setLineField(line, path, value); err != nil {
			return err
		}
	}
	return nil
}

func setLineField(line *yaml.Node, path string, value any) error {
	parts := strings.Split(path, ".")
	parentKey := ""
	for _, key := range parts {
		if key == "" || IsWorkflowField(key, parentKey) {
			return fmt.Errorf("a form can't target field %s", path)
		}
		parentKey = key
	}
	if isCoreLineField(parts[0]) {
		return fmt.Errorf("a form can't target field %s", path)
	}
	parent := line
	for _, key := range parts[:len(parts)-1] {
		next := booktext.MappingValue(parent, key)
		if next == nil {
			if value == nil {
				return nil
			}
			next = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			parent.Content = append(parent.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, next)
		}
		if next.Kind != yaml.MappingNode {
			return fmt.Errorf("field %s has no mapping to go in", path)
		}
		parent = next
	}
	key := parts[len(parts)-1]
	if value == nil {
		dropKey(parent, key)
		return nil
	}
	var node yaml.Node
	if err := node.Encode(value); err != nil {
		return err
	}
	if existing := booktext.MappingValue(parent, key); existing != nil {
		node.HeadComment, node.LineComment, node.FootComment = existing.HeadComment, existing.LineComment, existing.FootComment
		*existing = node
		return nil
	}
	parent.Content = append(parent.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &node)
	return nil
}

// setScalar keeps the key's place and its comments.
func setScalar(mapping *yaml.Node, key, tag, value string) {
	if node := booktext.MappingValue(mapping, key); node != nil {
		node.Kind, node.Tag, node.Value, node.Style, node.Content = yaml.ScalarNode, tag, value, 0, nil
		return
	}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value})
}

func setScalarBefore(mapping *yaml.Node, key, value, before string) {
	if booktext.MappingValue(mapping, key) != nil {
		setScalar(mapping, key, "!!str", value)
		return
	}
	insertBefore(mapping, key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}, before)
}

func insertBefore(mapping *yaml.Node, key string, value *yaml.Node, before string) {
	pair := []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value}
	for i := 0; i < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == before {
			mapping.Content = append(mapping.Content[:i:i], append(pair, mapping.Content[i:]...)...)
			return
		}
	}
	mapping.Content = append(mapping.Content, pair...)
}

func dropKey(mapping *yaml.Node, key string) {
	for i := 0; i < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content = append(mapping.Content[:i], mapping.Content[i+2:]...)
			return
		}
	}
}

func isCoreLineField(key string) bool {
	switch key {
	case "account", "debit", "credit", "quantity", "unit", "lot", "memo", "side", "status", "approval", "closed":
		return true
	}
	return false
}
