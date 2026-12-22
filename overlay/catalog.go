package overlay

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/irisbooks/iris/internal/bykey"
	"github.com/irisbooks/iris/jsonx"
	"github.com/irisbooks/iris/minisign"
	"github.com/irisbooks/iris/overlay/release"
	"github.com/irisbooks/iris/overlays"
)

// The package index: one signed file, `catalog.json` + `catalog.json.minisig`,
// listing every released package version with the sha256 of its bundle. It
// lets iris list what it doesn't carry with one request, and its serial only
// goes up, so a client that has verified serial N refuses anything older.
//
// The signature's trusted comment must carry `overlay-catalog:<serial>`, the
// way a bundle's names its pin: a validly signed index can't be presented
// under another serial. Bundles keep their own signatures, so fetching an
// exact pin works without the index; with it, the bundle must also match.

// CatalogName is the release-asset file name of the package index.
const CatalogName = "catalog.json"

const (
	catalogSchema   = 1
	maxCatalogBytes = 4 << 20
	maxCatalogText  = 1024 // bytes per title or summary
)

// Catalog is a verified package index.
type Catalog struct {
	Schema   int            `json:"schema"`
	Serial   int64          `json:"serial"`
	Issued   string         `json:"issued"`
	Packages []CatalogEntry `json:"packages"`
}

// CatalogEntry describes one released version. Title and Summary are keyed
// by language (en, ja), taken from the package's README head.
//
// Withdrawn marks a version iris no longer offers for new installs. Books
// that keep it are untouched: withdrawing changes no result recorded with
// it. It is in the first schema so that every client honors it.
type CatalogEntry struct {
	Pin              string              `json:"pin"`
	Region           string              `json:"region,omitempty"`
	RequiresBindings int                 `json:"requires_bindings"`
	RequiresOverlays map[string][]string `json:"requires_overlays,omitempty"`
	BundleSHA256     string              `json:"bundle_sha256"`
	BundleBytes      int                 `json:"bundle_bytes"`
	Title            map[string]string   `json:"title,omitempty"`
	Summary          map[string]string   `json:"summary,omitempty"`
	Withdrawn        bool                `json:"withdrawn,omitempty"`
}

var (
	sha256Hex    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	regionCode   = regexp.MustCompile(`^[A-Z]{2}$`)
	catalogLangs = []string{"en", "ja"}
)

// CatalogComment is the trusted comment that signs index serial.
func CatalogComment(serial int64) string {
	return "overlay-catalog:" + strconv.FormatInt(serial, 10)
}

// The index EmbeddedCatalog reads: overlays.Catalog, or what UseIndexForTests set.
var (
	indexMu             sync.Mutex
	indexData, indexSig = overlays.Catalog, overlays.CatalogSig
)

// EmbeddedCatalog is the package index this binary was built with, verified
// against the release key: the floor for listing packages offline.
func EmbeddedCatalog() (*Catalog, error) {
	indexMu.Lock()
	data, sig := indexData, indexSig
	indexMu.Unlock()
	return LoadCatalog(data, sig, ReleasePublicKey)
}

// UseIndexForTests makes data (signed by sig) the package index this binary
// was built with, and returns the call that restores the previous one. For
// tests only, with overlays.TestIndex: the built-in index follows production
// and may list versions the tests have no body for.
func UseIndexForTests(data, sig []byte) (restore func()) {
	indexMu.Lock()
	previousData, previousSig := indexData, indexSig
	indexData, indexSig = data, sig
	indexMu.Unlock()
	return func() {
		indexMu.Lock()
		indexData, indexSig = previousData, previousSig
		indexMu.Unlock()
	}
}

// LoadCatalog verifies sig over data with pubkey (a minisign public key line)
// and parses the index. The trusted comment must name the index's serial.
func LoadCatalog(data, sig []byte, pubkey string) (*Catalog, error) {
	if len(data) > maxCatalogBytes {
		return nil, fmt.Errorf("package index: %d bytes, at most %d", len(data), maxCatalogBytes)
	}
	comment, err := minisign.Verify(data, sig, pubkey)
	if err != nil {
		return nil, fmt.Errorf("package index: %w", err)
	}
	c, err := ParseCatalog(data)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(strings.Split(comment, "\t"), CatalogComment(c.Serial)) {
		return nil, fmt.Errorf("package index serial %d: %w (trusted comment %q)", c.Serial, ErrBadSignature, comment)
	}
	return c, nil
}

// ParseCatalog parses and checks an index without its signature: for a copy
// that arrived inside the signed binary, or after LoadCatalog verified it.
func ParseCatalog(data []byte) (*Catalog, error) {
	var c Catalog
	if err := jsonv2.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("package index: %w", err)
	}
	if err := c.check(); err != nil {
		return nil, fmt.Errorf("package index serial %d: %w", c.Serial, err)
	}
	return &c, nil
}

func (c *Catalog) check() error {
	if c.Schema != catalogSchema {
		return fmt.Errorf("schema %d, this iris reads %d", c.Schema, catalogSchema)
	}
	if c.Serial < 1 {
		return fmt.Errorf("serial must be at least 1")
	}
	if _, err := time.Parse(time.RFC3339, c.Issued); err != nil {
		return fmt.Errorf("issued: %w", err)
	}
	seen := map[string]bool{}
	for _, e := range c.Packages {
		if err := e.check(); err != nil {
			return err
		}
		if seen[e.Pin] {
			return fmt.Errorf("%s is listed twice", e.Pin)
		}
		seen[e.Pin] = true
	}
	return nil
}

func (e CatalogEntry) check() error {
	if !ValidPin(e.Pin) {
		return fmt.Errorf("%q is not <id>@<version>", e.Pin)
	}
	if e.Region != "" && !regionCode.MatchString(e.Region) {
		return fmt.Errorf("%s: region %q is not an ISO 3166-1 alpha-2 code", e.Pin, e.Region)
	}
	if e.RequiresBindings < 0 {
		return fmt.Errorf("%s: requires_bindings is negative", e.Pin)
	}
	if !sha256Hex.MatchString(e.BundleSHA256) {
		return fmt.Errorf("%s: bundle_sha256 must be 64 lowercase hex digits", e.Pin)
	}
	if e.BundleBytes < 1 || e.BundleBytes > maxBundleBytes {
		return fmt.Errorf("%s: bundle_bytes %d outside 1..%d", e.Pin, e.BundleBytes, maxBundleBytes)
	}
	for need, versions := range bykey.All(e.RequiresOverlays) {
		if !idRe.MatchString(need) || len(versions) == 0 {
			return fmt.Errorf("%s: requires_overlays %q needs a package ID and versions", e.Pin, need)
		}
	}
	for _, text := range []map[string]string{e.Title, e.Summary} {
		for lang, s := range bykey.All(text) {
			if !slices.Contains(catalogLangs, lang) || len(s) > maxCatalogText {
				return fmt.Errorf("%s: title or summary %q is not a short en or ja text", e.Pin, lang)
			}
		}
	}
	return nil
}

// Entry returns the listed version pin. A nil index lists nothing.
func (c *Catalog) Entry(pin string) (CatalogEntry, bool) {
	if c == nil {
		return CatalogEntry{}, false
	}
	for _, e := range c.Packages {
		if e.Pin == pin {
			return e, true
		}
	}
	return CatalogEntry{}, false
}

// Newest is the newest version of package id that f counts (release.Newest)
// among the versions the index lists and those this iris carries, or "". A
// nil index counts only carried versions.
func (c *Catalog) Newest(id string, f release.Filter) string {
	return release.Newest(id, c.versions(), f)
}

// PackageIDs are the packages the index lists or this iris carries, sorted.
func (c *Catalog) PackageIDs() []string {
	var ids []string
	for _, v := range c.versions() {
		if id, _ := ParsePin(v.Pin); !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// versions are the index's entries and this iris's carried versions, one
// per pin: a carried version keeps what the index says about it.
func (c *Catalog) versions() []release.Version {
	var out []release.Version
	at := map[string]int{}
	if c != nil {
		for _, e := range c.Packages {
			at[e.Pin] = len(out)
			out = append(out, release.Version{Pin: e.Pin, RequiresBindings: e.RequiresBindings, Withdrawn: e.Withdrawn})
		}
	}
	for _, pin := range EmbeddedPins() {
		if i, listed := at[pin]; listed {
			out[i].Carried = true
		} else {
			out = append(out, release.Version{Pin: pin, Carried: true})
		}
	}
	return out
}

// Matches checks a fetched bundle against the index: same length, same sha256.
func (e CatalogEntry) Matches(tarGz []byte) error {
	sum := sha256.Sum256(tarGz)
	if len(tarGz) != e.BundleBytes || hex.EncodeToString(sum[:]) != e.BundleSHA256 {
		return fmt.Errorf("%s: the bundle differs from the package index", e.Pin)
	}
	return nil
}

// Next is the index after a release: the next serial, issued at issued,
// listing entries beside the current ones. A version already listed must be
// listed with the same bundle, since a released version never changes.
func (c Catalog) Next(issued time.Time, entries ...CatalogEntry) (Catalog, error) {
	next := Catalog{Schema: catalogSchema, Serial: c.Serial + 1, Issued: issued.UTC().Format(time.RFC3339),
		Packages: slices.Clone(c.Packages)}
	for _, e := range entries {
		if err := e.check(); err != nil {
			return Catalog{}, err
		}
		if old, ok := next.Entry(e.Pin); ok {
			if old.BundleSHA256 != e.BundleSHA256 || old.BundleBytes != e.BundleBytes {
				return Catalog{}, fmt.Errorf("%s is already released with another bundle; a released version never changes", e.Pin)
			}
			continue
		}
		next.Packages = append(next.Packages, e)
	}
	slices.SortFunc(next.Packages, func(a, b CatalogEntry) int { return strings.Compare(a.Pin, b.Pin) })
	return next, nil
}

// Encode renders the index the way it is published and signed: indented,
// packages sorted by pin, one trailing newline.
func (c Catalog) Encode() ([]byte, error) {
	if err := c.check(); err != nil {
		return nil, fmt.Errorf("package index serial %d: %w", c.Serial, err)
	}
	c.Packages = slices.Clone(c.Packages)
	slices.SortFunc(c.Packages, func(a, b CatalogEntry) int { return strings.Compare(a.Pin, b.Pin) })
	data, err := jsonx.Marshal(c, jsontext.WithIndent("  "))
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// CatalogEntryFor describes a released bundle for the index. The bundle is
// read without its signature: the index's own signature covers the entry.
func CatalogEntryFor(tarGz []byte, pin string) (CatalogEntry, error) {
	id, _ := ParsePin(pin)
	if !ValidPin(pin) {
		return CatalogEntry{}, fmt.Errorf("overlay bundle: %q is not <id>@<version>", pin)
	}
	if len(tarGz) > maxBundleBytes {
		return CatalogEntry{}, fmt.Errorf("overlay bundle %s: %d bytes, at most %d", pin, len(tarGz), maxBundleBytes)
	}
	fsys, err := extractBundle(tarGz, id)
	if err != nil {
		return CatalogEntry{}, fmt.Errorf("overlay bundle %s: %w", pin, err)
	}
	o, err := Load(fsys, id)
	if err != nil {
		return CatalogEntry{}, err
	}
	if o.Pin() != pin {
		return CatalogEntry{}, fmt.Errorf("overlay bundle %s: overlay.yaml says %s", pin, o.Pin())
	}
	sum := sha256.Sum256(tarGz)
	e := CatalogEntry{Pin: pin, Region: o.Region, RequiresBindings: o.RequiresBindings,
		BundleSHA256: hex.EncodeToString(sum[:]), BundleBytes: len(tarGz)}
	if len(o.RequiresOverlays) > 0 {
		e.RequiresOverlays = map[string][]string{}
		for need, versions := range o.RequiresOverlays {
			e.RequiresOverlays[need] = slices.Clone(versions)
		}
	}
	for _, lang := range catalogLangs {
		name := id + "/README.md"
		if lang != "en" {
			name = id + "/README." + lang + ".md"
		}
		raw, err := fs.ReadFile(fsys, name)
		if err != nil {
			continue
		}
		title, summary := ReadmeHead(string(raw))
		if lang == "en" && summary == "" {
			summary = o.Description
		}
		e.Title = setText(e.Title, lang, title)
		e.Summary = setText(e.Summary, lang, summary)
	}
	if e.Summary == nil && o.Description != "" {
		e.Summary = setText(nil, "en", o.Description)
	}
	return e, e.check()
}

// setText records a non-empty text, cut to the index's limit on a rune boundary.
func setText(m map[string]string, lang, s string) map[string]string {
	if s == "" {
		return m
	}
	if len(s) > maxCatalogText {
		cut := maxCatalogText
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	if m == nil {
		m = map[string]string{}
	}
	m[lang] = s
	return m
}
