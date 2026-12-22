package validate

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestValidateNote_Plain(t *testing.T) {
	pp, err := ValidatePath("notes/todos.md", []byte("- [ ] thing\n"), "", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pp.Kind != KindNote {
		t.Fatalf("kind = %q, want note", pp.Kind)
	}
}

func TestValidateNote_WrongExtension(t *testing.T) {
	// Non-.md under notes/ is rejected at the write boundary: notes/ is
	// .md-only per IsSyncable, so accepting it would be a server-only ghost.
	_, err := ValidatePath("notes/todos.txt", []byte("- [ ] thing\n"), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	found := false
	for _, iss := range ve.Issues {
		if iss.Class == "NOTE_EXTENSION" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected NOTE_EXTENSION error, got %+v", ve.Issues)
	}
}

func TestValidateNote_Empty(t *testing.T) {
	// Empty notes are fine — the UI sometimes creates placeholder files.
	pp, err := ValidatePath("notes/empty.md", nil, "", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pp.Kind != KindNote || pp.Size != 0 {
		t.Fatalf("unexpected payload: %+v", pp)
	}
}

func TestValidateNote_UnterminatedFrontmatter(t *testing.T) {
	// If the note opens frontmatter, it must close it.
	body := "---\ntitle: broken\n(missing terminator)\n"
	_, err := ValidatePath("notes/bad.md", []byte(body), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	if !strings.Contains(ve.Issues[0].Message, "unterminated") {
		t.Fatalf("unexpected message: %s", ve.Issues[0].Message)
	}
}

func TestValidateNote_BinaryRejected(t *testing.T) {
	// Notes must be UTF-8.
	body := []byte{0xff, 0xfe, 0xfd}
	_, err := ValidatePath("notes/binary.md", body, "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	if !strings.Contains(ve.Issues[0].Message, "UTF-8") {
		t.Fatalf("unexpected message: %s", ve.Issues[0].Message)
	}
}

func TestValidateRaw_Valid(t *testing.T) {
	pp, err := ValidatePath("raw/april/receipt.pdf", []byte("%PDF-1.4 fake"), "application/pdf", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pp.Kind != KindRaw || pp.ContentType != "application/pdf" {
		t.Fatalf("unexpected payload: %+v", pp)
	}
}

func TestValidateRaw_Empty(t *testing.T) {
	// Empty raw files now succeed with an EMPTY_RAW warning rather than a
	// hard reject — the file syncs and the user can delete it later. See architecture/2026-05-06-conventions-over-validators.md.
	pp, err := ValidatePath("raw/empty.pdf", nil, "application/pdf", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pp.Kind != KindRaw || pp.Size != 0 {
		t.Fatalf("unexpected payload: %+v", pp)
	}
	if len(pp.Warnings) != 1 {
		t.Fatalf("expected 1 warning, got %+v", pp.Warnings)
	}
	if pp.Warnings[0].Class != "EMPTY_RAW" {
		t.Fatalf("expected EMPTY_RAW code, got %q", pp.Warnings[0].Class)
	}
	if pp.Warnings[0].Severity != SeverityWarning {
		t.Fatalf("expected warning severity, got %q", pp.Warnings[0].Severity)
	}
	// End-to-end check: an emitted warning carries MsgCode/Args so
	// Localize("ja") renders Japanese, not the pre-rendered EN fallback.
	ja := pp.Warnings[0].Localize("ja")
	en := pp.Warnings[0].Localize("en")
	if ja == en || !strings.Contains(ja, "raw") {
		t.Fatalf("EMPTY_RAW warning should localize to JA via MsgCode; got\nEN: %s\nJA: %s", en, ja)
	}
}

func TestValidateRaw_TooLarge(t *testing.T) {
	big := bytes.Repeat([]byte{'A'}, maxRawFileSize+1)
	_, err := ValidatePath("raw/big.bin", big, "application/octet-stream", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	if !strings.Contains(ve.Issues[0].Message, "10 MB") {
		t.Fatalf("unexpected message: %s", ve.Issues[0].Message)
	}
}

func TestAgentGuideIsValidatedAsTextWithoutNoteProjection(t *testing.T) {
	payload, err := ValidatePath("AGENTS.md", []byte("# Book policy\n"), "text/markdown", 0)
	if err != nil || payload.Kind != KindOpaque {
		t.Fatalf("agent contract: %+v %v", payload, err)
	}
	if _, err := ValidatePath("AGENTS.md", []byte{0xff, 0xfe}, "", 0); err == nil {
		t.Fatal("binary agent contract accepted")
	}
}
