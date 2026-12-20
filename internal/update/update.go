// Package update checks published iris releases and verifies replacements
// before touching the installed executable. It runs only when a person asks:
// `iris update`, or iris view's About section, whose automatic check is off
// until they tick it. Bookkeeping commands never call it.
package update

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/irisbooks/iris/internal/neterr"
	"github.com/irisbooks/iris/minisign"
)

const (
	DefaultBaseURL = "https://irisbooks.io/dl"
	// DefaultFallbackURL keeps every release. The CDN behind DefaultBaseURL
	// keeps only the newest (scripts/prod-downloads.sh).
	DefaultFallbackURL = "https://github.com/irisbooks/iris/releases"
)

// Client uses the same download layout as install.sh and install.ps1.
// PublicKey is supplied by the caller, never fetched from the network.
// Fallback, when set, is a GitHub releases URL for whatever BaseURL doesn't
// serve, or the only source when BaseURL is empty; every download is checked
// the same way wherever it came from. Asset is the binary's name before
// _<os>_<arch>: each edition of iris downloads its own.
type Client struct {
	BaseURL   string
	Fallback  string
	Asset     string
	PublicKey string
	HTTP      *http.Client
}

// DefaultAsset is the online edition's binary name, the one every installed
// iris before the editions downloads.
const DefaultAsset = "iris"

type Release struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion,omitempty"`
	Status          string `json:"status"`
	UpdateAvailable *bool  `json:"updateAvailable"`
}

// NewClient downloads from base. The default base falls back to the GitHub
// releases; a chosen one (IRIS_DL_BASE, a test or staging host) does not.
func NewClient(base string) *Client {
	fallback := ""
	if base == "" {
		base, fallback = DefaultBaseURL, DefaultFallbackURL
	}
	return &Client{BaseURL: strings.TrimRight(base, "/"), Fallback: fallback, Asset: DefaultAsset, PublicKey: minisign.ReleasePublicKey, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

// NewGitHubClient downloads only from GitHub releases at releases
// (DefaultFallbackURL when empty).
func NewGitHubClient(releases string) *Client {
	if releases == "" {
		releases = DefaultFallbackURL
	}
	return &Client{Fallback: strings.TrimRight(releases, "/"), Asset: DefaultAsset, PublicKey: minisign.ReleasePublicKey, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

// fetch reads <version>/<file> or latest/<file> under BaseURL, else from
// Fallback, whose GitHub releases name them download/<version>/<file> and
// latest/download/<file>. When both fail, the base's error is the one that
// explains it (offline, say).
func (c *Client) fetch(ctx context.Context, path string, max int64) ([]byte, error) {
	var baseErr error
	if c.BaseURL != "" || c.Fallback == "" {
		b, err := c.get(ctx, c.BaseURL, c.BaseURL+"/"+path, path, max)
		if err == nil || c.Fallback == "" || ctx.Err() != nil {
			return b, err
		}
		baseErr = err
	}
	b, err := c.get(ctx, c.Fallback, c.Fallback+"/"+releasePath(path), path, max)
	if err != nil && baseErr != nil {
		return nil, baseErr
	}
	return b, err
}

// releasePath is path in a GitHub release's layout.
func releasePath(path string) string {
	if name, ok := strings.CutPrefix(path, "latest/"); ok {
		return "latest/download/" + name
	}
	return "download/" + path
}

func (c *Client) get(ctx context.Context, base, address, path string, max int64) ([]byte, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("invalid download base URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	// The bytes are checked against signed checksums, so they must arrive
	// exactly as published: no transparent decoding of a .gz.
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := neterr.Do(c.HTTP, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", path, neterr.StatusLabel(resp.StatusCode))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("download %s exceeds %d bytes", path, max)
	}
	return b, nil
}

func (c *Client) Check(ctx context.Context, current string) (Release, error) {
	r := Release{CurrentVersion: current, Status: "check_failed"}
	b, err := c.fetch(ctx, "latest/version.txt", 128)
	if err != nil {
		return r, err
	}
	return Evaluate(current, strings.TrimSpace(string(b)))
}

// Evaluate compares the running version with a published one, so a result
// fetched earlier can be reported again without the network.
func Evaluate(current, latest string) (Release, error) {
	r := Release{CurrentVersion: current, Status: "check_failed"}
	lv, err := parseVersion(latest)
	if err != nil {
		return r, fmt.Errorf("invalid published version: %w", err)
	}
	r.LatestVersion = versionTag(latest)
	cv, err := parseVersion(current)
	if err != nil {
		r.Status = "development"
		return r, nil
	}
	available := compareVersions(cv, lv) < 0
	r.UpdateAvailable = &available
	switch compareVersions(cv, lv) {
	case -1:
		r.Status = "update_available"
	case 0:
		r.Status = "up_to_date"
	case 1:
		r.Status = "newer_than_latest"
	}
	return r, nil
}

// AssetName is the online edition's binary for this platform.
func AssetName() string { return assetName(DefaultAsset) }

// AssetName is the binary this client downloads for this platform.
func (c *Client) AssetName() string {
	if c.Asset == "" {
		return AssetName()
	}
	return assetName(c.Asset)
}

func assetName(asset string) string {
	name := asset + "_" + runtime.GOOS + "_" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

func (c *Client) DownloadURL(version string) string {
	if c.BaseURL == "" {
		return c.Fallback + "/" + releasePath(version+"/"+c.AssetName())
	}
	return c.BaseURL + "/" + version + "/" + c.AssetName()
}

// Install stages in the executable's directory so replacement stays on the
// same filesystem. Signature, exact asset checksum and executable version
// must all pass. An error before replacement leaves the old file intact.
func (c *Client) Install(ctx context.Context, target, version string) error {
	if _, err := parseVersion(version); err != nil {
		return err
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		return fmt.Errorf("unsupported OS %s", runtime.GOOS)
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return fmt.Errorf("unsupported architecture %s", runtime.GOARCH)
	}
	st, err := os.Stat(target)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", target)
	}
	base := versionTag(version) + "/"
	sums, err := c.fetch(ctx, base+"checksums.txt", 1<<20)
	if err != nil {
		return err
	}
	sig, err := c.fetch(ctx, base+"checksums.txt.minisig", 8192)
	if err != nil {
		return err
	}
	if _, err := minisign.Verify(sums, sig, c.PublicKey); err != nil {
		return fmt.Errorf("verify release signature: %w", err)
	}
	want, err := assetChecksum(sums, c.AssetName())
	if err != nil {
		return err
	}
	binary, err := c.fetchExecutable(ctx, base, sums)
	if err != nil {
		return err
	}
	got := sha256.Sum256(binary)
	if hex.EncodeToString(got[:]) != want {
		return fmt.Errorf("checksum mismatch for %s", c.AssetName())
	}
	pattern := ".iris-update-*"
	if runtime.GOOS == "windows" {
		pattern += ".exe"
	}
	f, err := os.CreateTemp(filepath.Dir(target), pattern)
	if err != nil {
		return fmt.Errorf("stage update beside %s: %w", target, err)
	}
	stage := f.Name()
	defer os.Remove(stage)
	if _, err = f.Write(binary); err == nil {
		err = f.Chmod(st.Mode().Perm() | 0o100)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	// A valid signature alone does not bind an old signed binary to the
	// version.txt fetched above. Check its baked-in version before installing.
	// Every release answers `version` this way (`iris --version` is the
	// documented form), so this works whichever release is downloaded.
	verifyCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(verifyCtx, stage, "version").Output()
	if err != nil {
		return fmt.Errorf("verify downloaded executable: %w", err)
	}
	if strings.TrimSpace(string(out)) != "iris "+version && strings.TrimSpace(string(out)) != "iris "+strings.TrimPrefix(version, "v") {
		return fmt.Errorf("downloaded executable reports %q, expected iris %s", strings.TrimSpace(string(out)), version)
	}
	if err := replaceExecutable(stage, target); err != nil {
		if runtime.GOOS == "windows" {
			return fmt.Errorf("replace %s: %w; stop IrisBooks MCP servers and retry", target, err)
		}
		return fmt.Errorf("replace %s: %w", target, err)
	}
	return nil
}

// maxExecutable bounds the executable, compressed or not.
const maxExecutable = 128 << 20

// fetchExecutable downloads the gzipped executable when the signed checksums
// list one, since it is under half the size, and the bare one for a release
// from before the .gz files. Either way the caller checks the bytes it returns
// against the bare executable's signed checksum.
func (c *Client) fetchExecutable(ctx context.Context, base string, sums []byte) ([]byte, error) {
	packed := c.AssetName() + ".gz"
	want, err := assetChecksum(sums, packed)
	if errors.Is(err, errNoChecksum) {
		return c.fetch(ctx, base+c.AssetName(), maxExecutable)
	}
	if err != nil {
		return nil, err
	}
	gz, err := c.fetch(ctx, base+packed, maxExecutable)
	if err != nil {
		return nil, err
	}
	if got := sha256.Sum256(gz); hex.EncodeToString(got[:]) != want {
		return nil, fmt.Errorf("checksum mismatch for %s", packed)
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", packed, err)
	}
	binary, err := io.ReadAll(io.LimitReader(zr, maxExecutable+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", packed, err)
	}
	if len(binary) > maxExecutable {
		return nil, fmt.Errorf("%s unpacks to more than %d bytes", packed, maxExecutable)
	}
	return binary, nil
}

var errNoChecksum = errors.New("missing checksum")

func assetChecksum(sums []byte, asset string) (string, error) {
	want := ""
	for _, line := range strings.Split(string(sums), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != asset {
			continue
		}
		if want != "" {
			return "", fmt.Errorf("duplicate checksum for %s", asset)
		}
		hash, err := hex.DecodeString(fields[0])
		if err != nil || len(hash) != sha256.Size {
			return "", fmt.Errorf("invalid checksum for %s", asset)
		}
		want = strings.ToLower(fields[0])
	}
	if want == "" {
		return "", fmt.Errorf("%w for %s", errNoChecksum, asset)
	}
	return want, nil
}
