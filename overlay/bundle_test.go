package overlay_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/overlaytest"
)

const nextJP = "jp-declining-balance@2099.01.1" // a version no binary embeds

func mintJP(t *testing.T, key *overlaytest.Key, version string) (tarGz, sig []byte) {
	t.Helper()
	tarGz, err := overlaytest.Bundle("jp-declining-balance", version)
	if err != nil {
		t.Fatal(err)
	}
	return tarGz, key.SignBundle(tarGz, "jp-declining-balance@"+version)
}

// A signed bundle loads as the version it names, its own golden suites
// run from the bundle, and the tarball is byte-for-byte reproducible.
func TestLoadBundle_RoundTrip(t *testing.T) {
	key := overlaytest.NewKey()
	tarGz, sig := mintJP(t, key, "2099.01.1")
	o, _, err := overlay.LoadBundle(tarGz, sig, nextJP, key.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	if o.Pin() != nextJP {
		t.Fatalf("pin = %s", o.Pin())
	}
	res, err := o.Tests(overlay.RunContext{})
	if err != nil || len(res) == 0 {
		t.Fatalf("tests from bundle: %d cases, err %v", len(res), err)
	}
	for _, r := range res {
		if !r.Passed() {
			t.Errorf("%s/%s: %v", r.Suite, r.Name, r.Failures)
		}
	}
	again, _ := overlaytest.Bundle("jp-declining-balance", "2099.01.1")
	if !bytes.Equal(tarGz, again) {
		t.Error("WriteBundle is not deterministic")
	}
}

func TestLoadBundle_Refuses(t *testing.T) {
	key := overlaytest.NewKey()
	tarGz, sig := mintJP(t, key, "2099.01.1")

	tampered := append([]byte(nil), tarGz...)
	tampered[len(tampered)/2] ^= 0xff
	if _, _, err := overlay.LoadBundle(tampered, sig, nextJP, key.PublicKey()); !errors.Is(err, overlay.ErrBadSignature) {
		t.Errorf("tampered bundle: err = %v, want ErrBadSignature", err)
	}
	if _, _, err := overlay.LoadBundle(tarGz, sig, nextJP, overlaytest.NewKey().PublicKey()); !errors.Is(err, overlay.ErrBadSignature) {
		t.Errorf("other key: err = %v, want ErrBadSignature", err)
	}
	// A validly signed bundle served under another version's name.
	if _, _, err := overlay.LoadBundle(tarGz, sig, "jp-declining-balance@2099.02.1", key.PublicKey()); !errors.Is(err, overlay.ErrBadSignature) {
		t.Errorf("renamed bundle: err = %v, want ErrBadSignature", err)
	}
	// Signed for the right name, but the tree inside says another version.
	inner, _ := overlaytest.Bundle("jp-declining-balance", "2099.03.1")
	if _, _, err := overlay.LoadBundle(inner, key.SignBundle(inner, nextJP), nextJP, key.PublicKey()); err == nil || !strings.Contains(err.Error(), "overlay.yaml says") {
		t.Errorf("mislabelled tree: err = %v", err)
	}
}

func rawTar(t *testing.T, entries ...*tar.Header) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, h := range entries {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			_, _ = tw.Write(bytes.Repeat([]byte("x"), int(h.Size)))
		}
	}
	_ = tw.Close()
	_ = zw.Close()
	return buf.Bytes()
}

func TestLoadBundle_RefusesHostileEntries(t *testing.T) {
	key := overlaytest.NewKey()
	for name, h := range map[string]*tar.Header{
		"traversal": {Name: "jp-declining-balance/../../evil.yaml", Typeflag: tar.TypeReg, Size: 1, Mode: 0o644},
		"outside":   {Name: "us/overlay.yaml", Typeflag: tar.TypeReg, Size: 1, Mode: 0o644},
		"absolute":  {Name: "/jp-declining-balance/overlay.yaml", Typeflag: tar.TypeReg, Size: 1, Mode: 0o644},
		"symlink":   {Name: "jp-declining-balance/overlay.yaml", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
	} {
		t.Run(name, func(t *testing.T) {
			b := rawTar(t, h)
			if _, _, err := overlay.LoadBundle(b, key.SignBundle(b, nextJP), nextJP, key.PublicKey()); err == nil {
				t.Fatal("hostile entry accepted")
			}
		})
	}
}

type fakeSource map[string]*overlay.Overlay

func (f fakeSource) Lookup(pin string) (*overlay.Overlay, error) {
	if o := f[pin]; o != nil {
		return o, nil
	}
	return nil, overlay.ErrPinUnavailable
}

func loadNext(t *testing.T) *overlay.Overlay {
	t.Helper()
	key := overlaytest.NewKey()
	tarGz, sig := mintJP(t, key, "2099.01.1")
	o, _, err := overlay.LoadBundle(tarGz, sig, nextJP, key.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// A pin the binary does not embed resolves through the source, with no
// warning; without a source it falls back to the embedded version and
// says so.
func TestResolveFrom_PinnedVersionFromSource(t *testing.T) {
	next := loadNext(t)
	cfg := book.Config{Region: "JP", Overlay: nextJP}
	o, issues := overlay.ResolveFrom(cfg, fakeSource{nextJP: next})
	if o == nil || o.Pin() != nextJP || len(issues) != 0 {
		t.Fatalf("with source: %v, issues %v", o, issues)
	}
	o, issues = overlay.Resolve(cfg)
	if o != nil || len(issues) != 1 || issues[0].Severity != "error" {
		t.Fatalf("without source: %v, issues %v", o, issues)
	}
	if _, err := overlay.Pinned("jp-declining-balance@2099.09.9", fakeSource{}); !errors.Is(err, overlay.ErrPinUnavailable) {
		t.Fatalf("unpublished pin: err = %v", err)
	}
}

// A schedule recorded under the embedded version still replays after the
// book moves to a newer version: replay loads the version the record
// names instead of warning "recorded under …".
func TestReplay_RecordedUnderOlderVersion(t *testing.T) {
	embedded := overlay.Embedded()["jp-declining-balance"]
	res, err := embedded.RunRecipe("jp-declining-balance.teiritsu", embedded.Recipe("jp-declining-balance.teiritsu").FillOnlyValues(map[string]any{
		"cost": 1000000.0, "life": 8.0, "rate": 0.25, "guarantee": 0.07909, "revised": 0.334, "start": "2027-03",
	}), overlay.RunContext{})
	if err != nil {
		t.Fatal(err)
	}
	src := res.Source
	a := book.Asset{
		Name: "Lathe", FilePath: "assets/2026/lathe.md",
		AcquisitionDate: book.NewDate(2026, 4, 1), AcquisitionCost: 1_000_000, SalvageValue: 1, UsefulLifeMonths: 96,
		Method:       book.AssetMethodDecliningBalance,
		AssetAccount: "資産:工具器具備品", DepreciationExpenseAccount: "費用:減価償却費", AccumulatedDepreciationAccount: "資産:減価償却累計額",
		Schedule: res.Rows, ScheduleSource: &src,
	}
	next := loadNext(t)
	cfg := book.Config{Region: "JP", Overlay: nextJP}
	o, _ := overlay.ResolveFrom(cfg, fakeSource{nextJP: next, embedded.Pin(): embedded})
	for _, i := range o.ValidateAsset(cfg, a) {
		if i.MsgCode == bookmsg.OverlayReplayUnavailable || i.MsgCode == bookmsg.OverlayReplayMismatch {
			t.Fatalf("replay under the recorded version: %s %v", i.MsgCode, i.Args)
		}
	}
	a.Schedule[1].Amount++
	var mismatch bool
	for _, i := range o.ValidateAsset(cfg, a) {
		mismatch = mismatch || i.MsgCode == bookmsg.OverlayReplayMismatch
	}
	if !mismatch {
		t.Fatal("tampered row not caught when replaying an older version")
	}
}

// The release key is written down in several places (install.sh,
// install.ps1, the overlays repo's CI, this package); a bundle is only
// accepted if this copy is the key releases are really signed with.
func TestReleasePublicKeyMatchesInstallScript(t *testing.T) {
	raw, err := os.ReadFile("../../site/public/install.sh")
	if err != nil {
		t.Skip("install.sh not beside this module:", err)
	}
	m := regexp.MustCompile(`(?m)^MINISIGN_PUBKEY="([^"]+)"`).FindSubmatch(raw)
	if m == nil || string(m[1]) != overlay.ReleasePublicKey {
		t.Fatalf("install.sh MINISIGN_PUBKEY = %q, overlay.ReleasePublicKey = %q", m, overlay.ReleasePublicKey)
	}
}
