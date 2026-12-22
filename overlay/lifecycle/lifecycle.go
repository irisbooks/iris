// Package lifecycle installs, selects and upgrades the packages a book keeps:
// the copies under config/overlay-packages/ (the package store), the
// selection in config/book.yaml, and the trust this computer gives the
// book's own layer (config/overlays/).
//
// A change is previewed from frozen copies of its inputs, and the preview's
// revision hashes those inputs with the change's whole impact. Applying takes
// the book's sync lock (book.LockSync), previews again, and writes only when
// the revision matches the one reviewed. Copies are immutable: an identity the
// store holds is never replaced, and a write that would cross a store limit
// (book.MaxPackageStoreFiles and the rest) is refused before any file of it
// lands.
//
// The package reads and writes only the book folder and the TrustStore it is
// given. It never reaches the network: a release the book doesn't keep comes
// from the caller's Distribution.
package lifecycle

import (
	"fmt"
	"strings"

	"github.com/irisbooks/iris/overlay"
)

// Book is one book folder and what this computer knows about it.
type Book struct {
	// Root is the book folder.
	Root string
	// PublicKey verifies the release copies the book keeps; empty selects
	// overlay.ReleasePublicKey.
	PublicKey string
	// Trust records the versions of the book's own layer this computer
	// trusts. Nil trusts none and records none.
	Trust TrustStore
	// Sealed reports the book's sealed fiscal years; locked says the caller
	// holds book.LockSync. Nil seals none.
	Sealed func(locked bool) map[int]bool
}

// TrustStore keeps, outside every book, which versions of a book's own layer
// (book:<sha>) this computer trusts. Nothing inside a book counts as consent:
// a shared folder could carry any file its author wants.
type TrustStore interface {
	// Trusted lists the layer hashes trusted for the book at root, in the
	// order they were recorded.
	Trusted(root string) []string
	// Record trusts sha for the book at root.
	Record(root, sha string) error
	// Forget withdraws a record Record added, for rollback.
	Forget(root, sha string) error
}

// Distribution is where releases the book doesn't keep come from. Only
// explicit installation work uses it: a book runs on its own copies alone.
// Its parts are function values, not an interface's methods, so iris's
// network check (internal/netpolicy), which follows function values to the
// function that takes them, charges a download to the command that builds
// the Distribution.
type Distribution struct {
	// Snapshot is pin's release, verified; it may download it.
	Snapshot func(pin string) (overlay.Snapshot, error)
	// Newest is the newest version of package id an upgrade may move to,
	// "" for none.
	Newest func(id string) (string, error)
	// Lookup finds a release the book doesn't keep, for package fixtures
	// that need one. It reads no network. Nil finds none.
	Lookup func(pin string) (*overlay.Overlay, error)
}

// packages is d's Lookup as an overlay.Source, or nil.
func (d Distribution) packages() overlay.Source {
	if d.Lookup == nil {
		return nil
	}
	return lookupFunc(d.Lookup)
}

type lookupFunc func(pin string) (*overlay.Overlay, error)

func (f lookupFunc) Lookup(pin string) (*overlay.Overlay, error) { return f(pin) }

// trusted lists the layer hashes trusted for the book, one per line: the
// form a selection's inputs record (trustRecordKey).
func (b Book) trusted() string {
	if b.Trust == nil {
		return ""
	}
	var out strings.Builder
	for _, sha := range b.Trust.Trusted(b.Root) {
		out.WriteString(sha + "\n")
	}
	return out.String()
}

// IsTrusted says whether this computer trusts version sha of the book's own
// layer.
func (b Book) IsTrusted(sha string) bool {
	if sha == "" || b.Trust == nil {
		return false
	}
	for _, trusted := range b.Trust.Trusted(b.Root) {
		if trusted == sha {
			return true
		}
	}
	return false
}

// RecordTrust trusts version sha of the book's own layer on this computer.
func (b Book) RecordTrust(sha string) error {
	if sha == "" || strings.ContainsAny(sha, " \t\r\n") {
		return fmt.Errorf("invalid layer hash %q", sha)
	}
	if b.Trust == nil {
		return fmt.Errorf("no trust store to record book:%s in", sha)
	}
	if b.IsTrusted(sha) {
		return nil
	}
	return b.Trust.Record(b.Root, sha)
}

func (b Book) sealed(locked bool) map[int]bool {
	if b.Sealed == nil {
		return map[int]bool{}
	}
	return b.Sealed(locked)
}

// sealedFor says whether the fiscal year fy can't be changed: it is sealed,
// or the book names no year and some year is.
func (b Book) sealedFor(fy int, locked bool) bool {
	closed := b.sealed(locked)
	return closed[fy] || fy == 0 && len(closed) != 0
}
