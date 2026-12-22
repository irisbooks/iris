package main

import (
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/irisbooks/iris/book"
)

// The sync engine keeps the files the server refused, with its reasons, in
// <bookRoot>/.iris/sync/attention.json. Every `iris sync` sends them again
// and prints the current reasons; `iris validate` names them from this file
// without contacting the server.

// attentionRecord is the on-disk shape, the same as the online
// edition's sync client writes. A copy here lets this edition read the file
// without the sync client.
type attentionRecord struct {
	Path       string           `json:"path"`
	LocalFS    string           `json:"local_fs,omitempty"`
	LocalSha   string           `json:"local_sha,omitempty"`
	Code       string           `json:"code,omitempty"`
	Issues     []attentionIssue `json:"issues"`
	DetectedAt time.Time        `json:"detected_at"`
	Reason     string           `json:"reason,omitempty"`
}

type attentionIssue struct {
	Field   string `json:"field"`
	Message string `json:"message"`
	Rule    string `json:"rule,omitempty"`
}

type attentionFile struct {
	Records []attentionRecord `json:"records"`
}

// maxAttentionBytes is far more than a sync records. The file is in the book
// folder, so it may have come with the book rather than from a sync.
const maxAttentionBytes = 4 << 20

// attentionPath returns <bookRoot>/.iris/sync/attention.json.
func attentionPath(bookRoot string) string {
	return filepath.Join(bookRoot, ".iris", "sync", "attention.json")
}

// readAttentionFile parses the on-disk attention.json. Returns
// (nil, nil) when the file does not exist — sync may not be configured
// or the engine has never run for this book. Empty file → empty slice.
func readAttentionFile(bookRoot string) ([]attentionRecord, error) {
	b, err := book.ReadFileUpTo(attentionPath(bookRoot), maxAttentionBytes)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return nil, nil
	}
	var f attentionFile
	if err := jsonv2.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("parse attention.json: %w", err)
	}
	return f.Records, nil
}

// ruleSuffix names the overlay rule behind an issue, when there is one.
func ruleSuffix(rule string) string {
	if rule == "" {
		return ""
	}
	return " (rule " + rule + ")"
}
