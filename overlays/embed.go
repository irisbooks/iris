// Package overlays holds the starter packages this binary carries for offline
// installation (FS, catalog_embed.go: the newest version of each package
// starter.txt names), and the vendored versions beside them, which tests read
// (Vendored). Only starter packages are vendored now; the other versions here
// predate that and stay as fixtures. Other packages are released from their
// upstream tags and never vendored. Runtime evaluation and historical replay
// read the Book's own retained copies.
//
// Do not edit overlay directories here. Their source of truth is the public
// github.com/irisbooks/overlays repo (Apache-2.0, LICENSE beside this file).
// A new starter version is tagged there, then vendored with make overlays.sync
// (the overlays-vendor workflow proposes it). --src supports local candidates;
// make overlays.check deliberately refuses them until publication and re-vendoring.
// Released bytes never change. overlays.lock keeps trusted fingerprints
// independently of the bodies: binaries before v0.3.57 embedded every vendored
// version, so Books hold embedded-origin copies that need their lines forever.
// --check --remote verifies the tags of the bodies selected for this binary.
package overlays

import _ "embed"

// Lock catalogs trusted function-release fingerprints. It remains
// available independently of the package bodies in a particular distribution.
// Runtime verification reads this metadata, never a binary's definition tree.
//
//go:embed overlays.lock
var Lock string

// Catalog is the published package index as of this build (catalog.json, its
// signature in CatalogSig): every released package version, including the ones
// this binary doesn't carry and the ones not vendored here. overlay.EmbeddedCatalog
// verifies it. Vendored by scripts/overlays-sync.sh from the newest
// irisbooks/overlays release, and pushed to main after each publication; tests
// read testdata/catalog.json instead (TestIndex).
//
//go:embed catalog.json
var Catalog []byte

//go:embed catalog.json.minisig
var CatalogSig []byte

// Starter names the packages a new Book starts with, by region (starter.txt;
// overlay.StarterIDs reads it).
//
//go:embed starter.txt
var Starter string
