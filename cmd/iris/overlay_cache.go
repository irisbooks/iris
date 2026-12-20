package main

import (
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/neterr"
	"github.com/irisbooks/iris/overlay"
)

// Published overlay versions this binary does not embed.
//
// A book may pin a version released after this binary was built. Such a
// version is fetched only by an explicit command (`iris overlay fetch`,
// `iris overlay upgrade`) — never by `iris validate` — from the release of
// the same name on github.com/irisbooks/overlays, verified against the
// release key, and kept in the user-config tier:
// ~/.config/irisbooks/overlays/<id>@<version>.tar.gz + .minisig. Installation
// copies the verified bytes into authoritative Book content. Runtime reads
// use that copy exclusively, never this distribution cache.
const (
	overlaysDirEnv     = "IRISBOOKS_OVERLAYS_DIR" // cache dir override
	overlaysURLEnv     = "IRISBOOKS_OVERLAYS_URL" // release-asset base override
	overlaysAPIEnv     = "IRISBOOKS_OVERLAYS_API" // releases-list endpoint override
	defaultOverlaysURL = "https://github.com/irisbooks/overlays/releases/download"
	defaultOverlaysAPI = "https://api.github.com/repos/irisbooks/overlays/releases?per_page=100"
	overlaysRepoURL    = "https://github.com/irisbooks/overlays"
	maxOverlayDownload = 4 << 20
)

// overlayReleaseKey verifies fetched bundles; tests swap in a throwaway key.
var overlayReleaseKey = overlay.ReleasePublicKey

func overlayCacheDir() (string, error) {
	if d := os.Getenv(overlaysDirEnv); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "irisbooks", "overlays"), nil
}

// cliOverlaySource is an installation source: the verified cache only.
type cliOverlaySource struct{ dir string }

func (s cliOverlaySource) Lookup(pin string) (*overlay.Overlay, error) {
	tarGz, err := os.ReadFile(filepath.Join(s.dir, overlay.BundleName(pin)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", overlay.ErrPinUnavailable, pin)
	}
	if err != nil {
		return nil, err
	}
	sig, err := os.ReadFile(filepath.Join(s.dir, overlay.BundleName(pin)+".minisig"))
	if err != nil {
		return nil, fmt.Errorf("overlay cache %s: %w", pin, err)
	}
	o, _, err := overlay.LoadBundle(tarGz, sig, pin, overlayReleaseKey)
	return o, err
}

func overlaySource() overlay.Source {
	dir, err := overlayCacheDir()
	if err != nil {
		return nil
	}
	return cliOverlaySource{dir: dir}
}

// firstSource looks a pin up in each source in turn; a source that answers
// with an error other than "not here" stops the lookup.
type firstSource []overlay.Source

func (s firstSource) Lookup(pin string) (*overlay.Overlay, error) {
	for _, src := range s {
		if src == nil {
			continue
		}
		o, err := src.Lookup(pin)
		if err == nil && o != nil {
			return o, nil
		}
		if err != nil && !errors.Is(err, overlay.ErrPinUnavailable) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("%w: %s", overlay.ErrPinUnavailable, pin)
}

// publishedOverlay resolves exact Book copies; every CLI runtime path uses
// this function or
// resolveBookOverlay (which adds the book layer).
func publishedOverlay(bookPath string, cfg book.Config) (*overlay.Overlay, []book.Issue) {
	return overlay.ResolveFrom(cfg, bookOverlaySource(bookPath))
}

func bookOverlaySource(root string) overlay.BookSource {
	return overlay.BookSource{FS: os.DirFS(root), PublicKey: overlayReleaseKey, TrustedLocal: func(sha string) bool { return isTrustedOverlay(root, sha) }}
}

var overlayHTTP = &http.Client{Timeout: 30 * time.Second}

func overlayGet(url string) ([]byte, int, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "iris/"+version)
	resp, err := neterr.Do(overlayHTTP, req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOverlayDownload+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if len(body) > maxOverlayDownload {
		return nil, resp.StatusCode, fmt.Errorf("%s: larger than %d bytes", url, maxOverlayDownload)
	}
	return body, resp.StatusCode, nil
}

// fetchOverlay returns the overlay pin names — embedded, cached, or
// downloaded now, verified, and then cached. A bundle that does not
// verify is never written to the cache.
func fetchOverlay(pin string) (*overlay.Overlay, error) {
	if o, err := distributionOverlay(pin); err == nil {
		return o, nil
	} else if !errors.Is(err, overlay.ErrPinUnavailable) {
		return nil, err
	}
	base := defaultOverlaysURL
	if u := os.Getenv(overlaysURLEnv); u != "" {
		base = strings.TrimSuffix(u, "/")
	}
	name := overlay.BundleName(pin)
	tarGz, status, err := overlayGet(base + "/" + pin + "/" + name)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", pin, err)
	}
	if status == http.StatusNotFound {
		return nil, fmt.Errorf("%w: %s is not a release of %s", overlay.ErrPinUnavailable, pin, overlaysRepoURL)
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: %s", pin, neterr.StatusLabel(status))
	}
	sig, status, err := overlayGet(base + "/" + pin + "/" + name + ".minisig")
	if err != nil {
		return nil, fmt.Errorf("fetch %s signature: %w", pin, err)
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("fetch %s signature: %s", pin, neterr.StatusLabel(status))
	}
	o, _, err := overlay.LoadBundle(tarGz, sig, pin, overlayReleaseKey)
	if err != nil {
		return nil, err
	}
	if err := checkAgainstPackageIndex(pin, tarGz); err != nil {
		return nil, err
	}
	dir, err := overlayCacheDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// Signature last: a cache entry counts only once both halves are down.
	if err := writeFileAtomic(filepath.Join(dir, name), tarGz); err != nil {
		return nil, err
	}
	if err := writeFileAtomic(filepath.Join(dir, name+".minisig"), sig); err != nil {
		return nil, err
	}
	return o, nil
}

func writeFileAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".overlay-write-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Chmod(0o644); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// errNoOverlayReleases: the overlays repo has no release of the id —
// either the region has no overlay yet, or its versions are all built
// into this iris and none has been released as a bundle since.
var errNoOverlayReleases = errors.New("no published releases")

// The releases API returns at most 100 per page, newest first; a package
// that hasn't released lately sits on a later page. maxReleasePages bounds
// a listing that never ends.
const (
	releasePageSize = 100
	maxReleasePages = 50
)

// releaseListing answers which published releases exist for one command,
// reading them at most once however many packages it asks about: the
// package index when one is published, else the releases listing.
type releaseListing struct {
	listed bool
	index  *overlay.Catalog
	tags   []string
	err    error
}

func (r *releaseListing) latest(id string) (string, error) {
	if !r.listed {
		r.index, r.err = fetchPackageIndex()
		if errors.Is(r.err, errNoPackageIndex) {
			r.tags, r.err = listOverlayReleaseTags()
		}
		r.listed = true
	}
	if r.err != nil {
		return "", r.err
	}
	if r.index != nil {
		if pin := r.index.Latest(id); pin != "" {
			return pin, nil
		}
		return "", fmt.Errorf("%w: the package index lists no release of %s", errNoOverlayReleases, id)
	}
	best := ""
	for _, tag := range r.tags {
		if rid, v := overlay.ParsePin(tag); rid == id && v != "" && (best == "" || overlay.CompareVersions(v, best) > 0) {
			best = v
		}
	}
	if best == "" {
		return "", fmt.Errorf("%w: %s has no releases of %s", errNoOverlayReleases, overlaysRepoURL, id)
	}
	return id + "@" + best, nil
}

// listOverlayReleaseTags pages through the releases list and returns every
// tag that is neither a draft nor a pre-release.
func listOverlayReleaseTags() ([]string, error) {
	api := defaultOverlaysAPI
	if u := os.Getenv(overlaysAPIEnv); u != "" {
		api = u
	}
	sep := "?"
	if strings.Contains(api, "?") {
		sep = "&"
	}
	if !strings.Contains(api, "per_page=") {
		api += fmt.Sprintf("%sper_page=%d", sep, releasePageSize)
		sep = "&"
	}
	var tags []string
	for page := 1; page <= maxReleasePages; page++ {
		body, status, err := overlayGet(fmt.Sprintf("%s%spage=%d", api, sep, page))
		if err != nil {
			return nil, fmt.Errorf("list releases: %w", err)
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("list releases: %s", neterr.StatusLabel(status))
		}
		var releases []struct {
			Tag        string `json:"tag_name"`
			Draft      bool   `json:"draft"`
			Prerelease bool   `json:"prerelease"`
		}
		if err := jsonv2.Unmarshal(body, &releases); err != nil {
			return nil, fmt.Errorf("list releases: %w", err)
		}
		for _, r := range releases {
			if !r.Draft && !r.Prerelease {
				tags = append(tags, r.Tag)
			}
		}
		if len(releases) < releasePageSize {
			return tags, nil
		}
	}
	return nil, fmt.Errorf("list releases: more than %d pages of %d", maxReleasePages, releasePageSize)
}

// distributionOverlay is installation-only. Never use it for Book execution.
func distributionOverlay(pin string) (*overlay.Overlay, error) {
	if !overlay.ValidPin(pin) {
		return nil, fmt.Errorf("invalid exact overlay pin %q", pin)
	}
	if o, err := overlay.EmbeddedVersion(pin); err != nil || o != nil {
		return o, err
	}
	return overlay.Pinned(pin, overlaySource())
}

func distributionSnapshot(pin string) (overlay.Snapshot, error) {
	if s, err := overlay.EmbeddedSnapshot(pin); err == nil {
		return s, nil
	} else if !errors.Is(err, overlay.ErrPinUnavailable) {
		return s, err
	}
	if _, err := fetchOverlay(pin); err != nil {
		return overlay.Snapshot{}, err
	}
	return cachedSnapshot(pin)
}

// cachedSnapshot is pin's release as this computer downloaded it, its
// signature verified again, or ErrPinUnavailable when the cache doesn't hold
// both halves (fetchOverlay writes the signature last). Reads no network.
func cachedSnapshot(pin string) (overlay.Snapshot, error) {
	if !overlay.ValidPin(pin) {
		return overlay.Snapshot{}, fmt.Errorf("invalid exact overlay pin %q", pin)
	}
	dir, err := overlayCacheDir()
	if err != nil {
		return overlay.Snapshot{}, err
	}
	data, err := os.ReadFile(filepath.Join(dir, overlay.BundleName(pin)))
	if errors.Is(err, fs.ErrNotExist) {
		return overlay.Snapshot{}, fmt.Errorf("%w: %s", overlay.ErrPinUnavailable, pin)
	} else if err != nil {
		return overlay.Snapshot{}, err
	}
	sig, err := os.ReadFile(filepath.Join(dir, overlay.BundleName(pin)+".minisig"))
	if errors.Is(err, fs.ErrNotExist) {
		return overlay.Snapshot{}, fmt.Errorf("%w: %s", overlay.ErrPinUnavailable, pin)
	} else if err != nil {
		return overlay.Snapshot{}, err
	}
	return overlay.SignedSnapshot(data, sig, pin, overlayReleaseKey)
}

type distributionSource struct{}

func (distributionSource) Lookup(pin string) (*overlay.Overlay, error) {
	return distributionOverlay(pin)
}
