package book

import (
	"fmt"
	"strings"
)

// JournalWorkflowStatus reads the one shared lifecycle state. Accounting view
// payloads cannot override host approval/closure fields.
func (d *Document) JournalWorkflowStatus() (JournalStatus, error) {
	status := mappingValue(d.root, "status")
	if status == nil || status.Tag != "!!str" {
		return "", fmt.Errorf("journal requires a shared lifecycle status")
	}
	value := NormalizeStatus(JournalStatus(status.Value))
	if value != StatusDraft && value != StatusPosted {
		return "", fmt.Errorf("invalid journal lifecycle status")
	}
	entries, err := d.entries()
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		for i := 0; i < len(entry.payload.Content); i += 2 {
			if IsWorkflowField(entry.payload.Content[i].Value, "journal") {
				return "", fmt.Errorf("journal lifecycle metadata must be shared, outside accounting views")
			}
		}
	}
	return value, nil
}

// ApproveJournalSource changes only the shared lifecycle field on the reviewed
// source. Host callers still enforce accounting, permission, seal and OCC guards.
func ApproveJournalSource(path string, source []byte, reviewedHash string) ([]byte, error) {
	if !strings.HasPrefix(path, DirJournals+"/") || !strings.HasSuffix(path, ".md") {
		return nil, fmt.Errorf("approval requires a journal path")
	}
	if reviewedHash == "" || HashBytes(source) != reviewedHash {
		return nil, fmt.Errorf("reviewed source hash does not match; review the current source")
	}
	doc, err := ParseDocument(path, source)
	if err != nil {
		return nil, err
	}
	status := mappingValue(doc.root, "status")
	if status == nil || status.Tag != "!!str" || NormalizeStatus(JournalStatus(status.Value)) != StatusDraft {
		return nil, fmt.Errorf("approval requires draft status")
	}
	if _, err := doc.JournalWorkflowStatus(); err != nil {
		return nil, err
	}
	root := cloneNode(doc.root)
	mappingValue(root, "status").Value = "posted"
	return doc.render(root)
}
