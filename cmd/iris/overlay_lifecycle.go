package main

import (
	"fmt"
	"path/filepath"

	"github.com/irisbooks/iris/internal/userconfig"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/lifecycle"
)

// The CLI's side of the package lifecycle (overlay/lifecycle): this user's
// trust store, the release key, the sealed years the online edition knows,
// and where releases a book doesn't keep come from.

// lifecycleBook is the book at root as this computer knows it.
func lifecycleBook(root string) lifecycle.Book {
	return lifecycle.Book{Root: root, PublicKey: overlayReleaseKey, Trust: cliTrust{},
		Sealed: func(locked bool) map[int]bool {
			if locked {
				return edition.closedFYsLocked(root)
			}
			return edition.closedFYsReadOnly(root)
		}}
}

// cliDistribution gets a release a book doesn't keep: built into iris, or
// from this computer's download cache, or downloaded and verified now
// (network), and answers which versions are newest from the published
// package index. Only commands whose purpose is that installation work
// build one.
func cliDistribution() lifecycle.Distribution {
	releases := &releaseListing{}
	return lifecycle.Distribution{Snapshot: distributionSnapshot, Newest: releases.newest, Lookup: cachedOverlay}
}

// cachedOverlay reads pin from the download cache only.
func cachedOverlay(pin string) (*overlay.Overlay, error) {
	if source := overlaySource(); source != nil {
		return source.Lookup(pin)
	}
	return nil, fmt.Errorf("%w: %s", overlay.ErrPinUnavailable, pin)
}

func previewOverlaySelection(root string, pins []string) (lifecycle.Preview, error) {
	return lifecycle.PreviewSelect(lifecycleBook(root), pins)
}

func applyOverlaySelection(root string, pins []string, revision string) (lifecycle.Preview, error) {
	return lifecycle.ApplySelect(lifecycleBook(root), pins, revision)
}

func runOverlayUpgrade(root, to string, dry bool, revision string) (lifecycle.Preview, error) {
	return lifecycle.Upgrade(lifecycleBook(root), cliDistribution(), to, dry, revision)
}

func installOverlaySnapshots(root string, snapshots []overlay.Snapshot) error {
	return lifecycle.Install(lifecycleBook(root), snapshots)
}

// Trust for the book layer.
//
// A book's config/overlays/ may have been written by anyone with write
// access — the user's LLM, a colleague, whoever shared the clone. Its
// rules and recipes run on this machine, so the first time a CLI meets a
// given version of it, it shows the content hash and the files and asks
// once — the same posture as VS Code workspace trust. The answer is
// recorded for this user, outside every book (lifecycle.TrustFile), keyed
// by the book folder's real absolute path and the layer sha (a changed
// layer is a new sha and asks again; a moved folder asks again).
// Non-interactive callers (the MCP server, --json) never prompt: they use
// the published overlay only and say why, until `iris overlay trust`
// records the layer.

// trustStoreOverride replaces the store's location in tests, which must
// never write the developer's own trust record.
var trustStoreOverride string

// trustStorePath sits next to the CLI's credentials and config.
func trustStorePath() (string, error) {
	if trustStoreOverride != "" {
		return trustStoreOverride, nil
	}
	dir, err := userconfig.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "trusted-overlays"), nil
}

// cliTrust is this user's trust store. Without a config directory it trusts
// nothing and records nothing.
type cliTrust struct{}

func (cliTrust) file() (lifecycle.TrustFile, error) {
	path, err := trustStorePath()
	return lifecycle.TrustFile{Path: path}, err
}

func (t cliTrust) Trusted(root string) []string {
	f, err := t.file()
	if err != nil {
		return nil
	}
	return f.Trusted(root)
}

func (t cliTrust) Record(root, sha string) error {
	f, err := t.file()
	if err != nil {
		return err
	}
	return f.Record(root, sha)
}

func (t cliTrust) Forget(root, sha string) error {
	f, err := t.file()
	if err != nil {
		return err
	}
	return f.Forget(root, sha)
}

func isTrustedOverlay(root, sha string) bool {
	return lifecycleBook(root).IsTrusted(sha)
}

func recordTrustedOverlay(root, sha string) error {
	return lifecycleBook(root).RecordTrust(sha)
}
