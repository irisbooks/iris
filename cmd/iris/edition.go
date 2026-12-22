package main

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/irisbooks/iris/book"
	binaryupdate "github.com/irisbooks/iris/internal/update"
)

// editionHooks is where the commands both editions share meet the edition
// they run in. "oss" is the open-source edition: the engine and every command
// that needs no IrisBooks account. "online" adds sign-in, sync, the cloud API
// and iris view. Online-only files carry `//go:build !oss`, so
// `go build -tags oss` builds the oss edition, and so does the published
// source, which leaves those files out.
//
// Every hook is set in both editions (TestEditionHooksAreSet): a shared
// command calls it without asking whether it is there.
type editionHooks struct {
	name string

	// closedFYs, closedFYsLocked and closedFYsReadOnly are the fiscal years
	// the cloud has sealed, as the last sync recorded them, read without,
	// under and alongside the sync lock.
	closedFYs, closedFYsLocked, closedFYsReadOnly func(root string) map[int]bool
	// postApproval says the cloud book requires approval to post, so a local
	// edit may not set status: posted. The caller holds the sync lock.
	postApproval func(root string) bool
	// remoteDeleted says the last sync found the cloud copy deleted.
	remoteDeleted func(root, bookID string) bool
	// sealStatus is a linked book's seal state as the last sync left it.
	sealStatus func(root string, fy int) yearSealStatus

	// cloud is whether this edition keeps a linked book's cloud copy. Without
	// it `iris yearend` works as it does with --local, and never gets to the
	// two hooks below: verifyNextCloudBook asks whether the next year's cloud
	// book is the one its folder names, and syncNextBook gives the next
	// year's book its cloud copy and syncs both.
	cloud               bool
	verifyNextCloudBook func(bookID string, cfg book.Config) error
	syncNextBook        func(e *env, bookAbs, target string, cfg book.Config, fy int, create bool) int

	// releaseClient is where iris update looks for this edition's binaries.
	releaseClient func() *binaryupdate.Client

	// gatherUninstall adds this edition's own files to the uninstall plan.
	// executeUninstall runs before the files are removed, and reports whether
	// everything it tried went.
	gatherUninstall  func(p *uninstallPlan, addFile func(path string))
	executeUninstall func(p uninstallPlan, out, errOut io.Writer) bool

	// onboardCloudSteps and onboardViewStep print this edition's own next
	// steps after onboarding.
	onboardCloudSteps, onboardViewStep func(out io.Writer)

	// notices are the licence texts of what this edition adds to the oss
	// edition's, or "".
	notices func() string

	// The parts of --help that differ: `iris yearend` above its flags, what
	// `iris uninstall` says it removes, and where what `iris status` shows
	// comes from.
	yearendHelp, uninstallHelp, statusHelp string
}

// edition is the edition this binary is. The online edition replaces it whole
// in init (edition_online.go). Here a folder is plain files: the facts the
// online edition keeps from the cloud in .iris/sync/ (closed years, the post
// approval setting, the seal state, a deleted cloud copy) come from the
// server and only the online edition refreshes them, so the oss edition
// doesn't read them; the server still refuses a write into a sealed year when
// the online edition syncs.
var edition = editionHooks{
	name:              "oss",
	closedFYs:         func(string) map[int]bool { return nil },
	closedFYsLocked:   func(string) map[int]bool { return nil },
	closedFYsReadOnly: func(string) map[int]bool { return nil },
	postApproval:      func(string) bool { return false },
	remoteDeleted:     func(string, string) bool { return false },
	sealStatus: func(_ string, fy int) yearSealStatus {
		return yearSealStatus{FiscalYear: fy, State: "unknown", Source: "local",
			Reason: "the cloud's seal state is read by the online edition of iris"}
	},
	verifyNextCloudBook: func(string, book.Config) error {
		return errors.New("the online edition of iris checks the cloud book")
	},
	syncNextBook: func(e *env, _, _ string, _ book.Config, _ int, _ bool) int {
		fmt.Fprintln(e.Err, "iris yearend: the online edition of iris creates and syncs the cloud book")
		return 2
	},
	releaseClient:     updateClient,
	gatherUninstall:   func(*uninstallPlan, func(string)) {},
	executeUninstall:  func(uninstallPlan, io.Writer, io.Writer) bool { return true },
	onboardCloudSteps: func(io.Writer) {},
	onboardViewStep:   func(io.Writer) {},
	notices:           func() string { return "" },
	yearendHelp: `Usage: iris yearend [--to PATH] [--carry notes,raw] [--dry-run] [--json] [book-path]

Creates next year's book as a standalone copy: config, guides and policy
notes, assets still held, and an opening-balances journal from this year's
closing balances. Entries already dated in the new year move to the new book.

The next book covers the fiscal year after this one. Re-run with the same --to
after correcting this year, and the new book's opening entry is refreshed.`,
	uninstallHelp: "Removes iris from this machine: the iris binaries where iris installs them\n" +
		"and the one you run (another iris on PATH is named, not deleted), the price\n" +
		"log and settings under ~/.config/irisbooks, the Claude Code skill,\n" +
		"machine-level MCP registrations (Claude Desktop, Codex CLI) and the PATH\n" +
		"entry from `iris onboard --install-path`.",
	statusHelp: "Offline: it reads this folder and what this computer already has. The\n" +
		"package index is the one built into iris or last fetched; the command that\n" +
		"refreshes it is marked (network).",
}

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
	fmt.Fprintf(e.Err, "iris: `iris %s` is in the online edition of iris; this is the %s edition.\n", path, edition.name)
	return 2
}
