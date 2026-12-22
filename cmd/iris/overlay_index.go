package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/irisbooks/iris/internal/atomicfile"
	"github.com/irisbooks/iris/internal/neterr"
	"github.com/irisbooks/iris/overlay"
)

// The package index (overlay.Catalog): every released package version in one
// signed file, served as an asset of the newest release, so one request
// replaces paging through the releases API. Like a bundle it is fetched only
// by an explicit command and cached beside the bundles. The binary also
// carries the index it was built with (overlay.EmbeddedCatalog); whichever of
// the two has the higher serial is what this machine knows, and a download
// older than that is refused.
//
// Until package releases carry an index, the download answers 404 and
// discovery falls back to the releases listing.
const (
	overlaysCatalogEnv     = "IRISBOOKS_OVERLAYS_CATALOG" // index URL override
	defaultOverlaysCatalog = "https://github.com/irisbooks/overlays/releases/latest/download/" + overlay.CatalogName
)

var errNoPackageIndex = errors.New("no package index published")

// packageIndexURL is where the index lives. A run that points the releases
// elsewhere (a mirror, a test server) without naming its index reads none.
func packageIndexURL() string {
	if u := os.Getenv(overlaysCatalogEnv); u != "" {
		return u
	}
	if os.Getenv(overlaysURLEnv) != "" || os.Getenv(overlaysAPIEnv) != "" {
		return ""
	}
	return defaultOverlaysCatalog
}

// cachedPackageIndex is the verified index this machine last fetched, or nil.
func cachedPackageIndex() (*overlay.Catalog, error) {
	dir, err := overlayCacheDir()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, overlay.CatalogName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	sig, err := os.ReadFile(filepath.Join(dir, overlay.CatalogName+".minisig"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	c, err := overlay.LoadCatalog(data, sig, overlayReleaseKey)
	if err != nil {
		return nil, fmt.Errorf("cached package index %s: %w", dir, err)
	}
	return c, nil
}

// knownPackageIndex is the newest verified index on this machine without the
// network: the cached download or the binary's own, whichever has the higher
// serial (the cache on a tie, since it is what this machine fetched).
func knownPackageIndex() (*overlay.Catalog, error) {
	index, _, err := knownPackageIndexOrigin()
	return index, err
}

// packageIndexOrigin says where the known index came from: built into this
// iris, or fetched (FetchedAt is when its cached copy was written).
type packageIndexOrigin struct {
	Fetched   bool
	FetchedAt time.Time
}

// knownPackageIndexOrigin is knownPackageIndex with where the index came from,
// so `iris status` can say how old what it lists may be. No network.
func knownPackageIndexOrigin() (*overlay.Catalog, packageIndexOrigin, error) {
	cached, err := cachedPackageIndex()
	if err != nil {
		return nil, packageIndexOrigin{}, err
	}
	embedded, err := overlay.EmbeddedCatalog()
	if err != nil {
		return nil, packageIndexOrigin{}, fmt.Errorf("the package index built into iris: %w", err)
	}
	if cached != nil && cached.Serial >= embedded.Serial {
		origin := packageIndexOrigin{Fetched: true}
		if dir, err := overlayCacheDir(); err == nil {
			if info, err := os.Stat(filepath.Join(dir, overlay.CatalogName)); err == nil {
				origin.FetchedAt = info.ModTime()
			}
		}
		return cached, origin, nil
	}
	return embedded, packageIndexOrigin{}, nil
}

// fetchPackageIndex downloads, verifies and caches the newest index. It
// returns errNoPackageIndex when none is published or none is configured;
// a signature that doesn't verify, or a serial older than the cached one, is
// an error, never a reason to fall back.
func fetchPackageIndex() (*overlay.Catalog, error) {
	url := packageIndexURL()
	if url == "" {
		return nil, errNoPackageIndex
	}
	data, status, err := overlayGet(url)
	if err != nil {
		return nil, fmt.Errorf("fetch the package index: %w", err)
	}
	if status == http.StatusNotFound {
		return nil, errNoPackageIndex
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("fetch the package index: %s", neterr.StatusLabel(status))
	}
	sig, status, err := overlayGet(url + ".minisig")
	if err != nil {
		return nil, fmt.Errorf("fetch the package index signature: %w", err)
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("fetch the package index signature: %s", neterr.StatusLabel(status))
	}
	fetched, err := overlay.LoadCatalog(data, sig, overlayReleaseKey)
	if err != nil {
		return nil, err
	}
	known, err := knownPackageIndex()
	if err != nil {
		return nil, err
	}
	if fetched.Serial < known.Serial {
		return nil, fmt.Errorf("package index serial %d is older than serial %d, which this computer already verified; refusing it", fetched.Serial, known.Serial)
	}
	dir, err := overlayCacheDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// Remove the old signature first and write the new one last, so a
	// half-written pair never verifies.
	if err := os.Remove(filepath.Join(dir, overlay.CatalogName+".minisig")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := atomicfile.Write(filepath.Join(dir, overlay.CatalogName), data, 0o644); err != nil {
		return nil, err
	}
	if err := atomicfile.Write(filepath.Join(dir, overlay.CatalogName+".minisig"), sig, 0o644); err != nil {
		return nil, err
	}
	return fetched, nil
}

// checkAgainstPackageIndex compares a downloaded bundle with the index this
// machine knows, when it lists the pin. It reads no network.
func checkAgainstPackageIndex(pin string, tarGz []byte) error {
	c, err := knownPackageIndex()
	if err != nil {
		return err
	}
	if e, ok := c.Entry(pin); ok {
		return e.Matches(tarGz)
	}
	return nil
}
