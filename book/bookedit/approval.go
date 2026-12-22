package bookedit

import (
	"fmt"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
)

// JournalWorkflowStatus reads the one shared lifecycle state. Accounting view
// payloads cannot override host approval/closure fields.
func JournalWorkflowStatus(d *booktext.Document) (book.JournalStatus, error) {
	status := booktext.MappingValue(d.Root(), "status")
	if status == nil || status.Tag != "!!str" {
		return "", fmt.Errorf("journal requires a shared lifecycle status")
	}
	value := book.NormalizeStatus(book.JournalStatus(status.Value))
	if value != book.StatusDraft && value != book.StatusPosted {
		return "", fmt.Errorf("invalid journal lifecycle status")
	}
	views, err := d.Views()
	if err != nil {
		return "", err
	}
	for _, entry := range views {
		for i := 0; i < len(entry.Payload.Content); i += 2 {
			if IsWorkflowField(entry.Payload.Content[i].Value, "journal") {
				return "", fmt.Errorf("journal lifecycle metadata must be shared, outside accounting views")
			}
		}
	}
	return value, nil
}

// ApproveJournalSource changes only the shared lifecycle field on the reviewed
// source. Host callers still enforce accounting, permission, seal and OCC guards.
func ApproveJournalSource(path string, source []byte, reviewedHash string) ([]byte, error) {
	if !strings.HasPrefix(path, book.DirJournals+"/") || !strings.HasSuffix(path, ".md") {
		return nil, fmt.Errorf("approval requires a journal path")
	}
	if reviewedHash == "" || book.HashBytes(source) != reviewedHash {
		return nil, fmt.Errorf("reviewed source hash does not match; review the current source")
	}
	doc, err := booktext.ParseDocument(path, source)
	if err != nil {
		return nil, err
	}
	status := booktext.MappingValue(doc.Root(), "status")
	if status == nil || status.Tag != "!!str" || book.NormalizeStatus(book.JournalStatus(status.Value)) != book.StatusDraft {
		return nil, fmt.Errorf("approval requires draft status")
	}
	if _, err := JournalWorkflowStatus(doc); err != nil {
		return nil, err
	}
	posted, err := doc.Rewrite(func(r *booktext.Revision) error {
		booktext.MappingValue(r.Root, "status").Value = string(book.StatusPosted)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return posted.Bytes(), nil
}
