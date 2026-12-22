package main

import (
	"fmt"
	"time"

	"github.com/irisbooks/iris/book"
)

// edition names this build of iris. "oss" is the open-source edition: the
// engine and every command that needs no IrisBooks account. "online" adds
// sign-in, sync, the cloud API and iris view. Online-only files carry
// `//go:build !oss`, so `go build -tags oss` builds the oss edition, and so
// does the published source, which leaves those files out. The online files
// set this, the online commands' implementations and the hooks below in
// init (edition_online.go).
var edition = "oss"

// The hooks where shared commands meet the online edition. Their defaults
// are the oss edition's answers: a folder is plain files there. The facts
// the online edition keeps from the cloud in .iris/sync/ (closed years, the
// post approval setting, the seal state, a deleted cloud copy) come from the
// server and only the online edition refreshes them, so the oss edition
// doesn't read them; the server still refuses a write into a sealed year when
// the online edition syncs.
var (
	// closedFYsForBook, closedFYsForLockedBook and readOnlyClosedFYsForBook
	// are the fiscal years the cloud has sealed, as the last sync recorded
	// them, read without, under and alongside the sync lock.
	closedFYsForBook         = func(root string) map[int]bool { return map[int]bool{} }
	closedFYsForLockedBook   = func(root string) map[int]bool { return map[int]bool{} }
	readOnlyClosedFYsForBook = func(root string) map[int]bool { return map[int]bool{} }
	// postApprovalForLockedBook says the cloud book requires approval to
	// post, so a local edit may not set status: posted.
	postApprovalForLockedBook = func(root string) bool { return false }
	// remoteDeletedForBook says the last sync found the cloud copy deleted.
	remoteDeletedForBook = func(root, bookID string) bool { return false }
	// cloudSealStatus is a linked book's seal state as the last sync left it.
	cloudSealStatus = func(root string, fy int) yearSealStatus {
		return yearSealStatus{FiscalYear: fy, State: "unknown", Source: "local",
			Reason: "the cloud's seal state is read by the online edition of iris"}
	}
	// yearendVerifyCloud and yearendCloudCopy give a linked book's next year its
	// cloud copy. Without them `iris yearend` works as it does with --local.
	yearendVerifyCloud func(bookID string, cfg book.Config) error
	yearendCloudCopy   func(e *env, bookAbs, target string, cfg book.Config, fy int, create bool) int
	// editionNotices are the licence texts of what the online edition adds
	// to the oss edition's: its own modules and the iris view page.
	editionNotices func() string
)

// yearSealStatus is explicitly last-known data. It is not a live close
// verdict or proof that local unsynced files equal the sealed source snapshot.
// It has the fields of syncclient.YearlySealStatus, which converts to it.
type yearSealStatus struct {
	FiscalYear       int        `json:"fiscalYear"`
	State            string     `json:"state"`
	Source           string     `json:"source"`
	CheckedAt        *time.Time `json:"checkedAt,omitempty"`
	SealID           string     `json:"sealId,omitempty"`
	SealedAt         *time.Time `json:"sealedAt,omitempty"`
	SupersedesSealID string     `json:"supersedesSealId,omitempty"`
	// Reason says why State is "unknown" and what refreshes it.
	Reason string `json:"reason,omitempty"`
}

// onlineOnly answers a command this edition doesn't have: one line naming
// the edition that does, exit 2.
func onlineOnly(e *env, path string) int {
	fmt.Fprintf(e.Err, "iris: `iris %s` is in the online edition of iris; this is the %s edition.\n", path, edition)
	return 2
}
