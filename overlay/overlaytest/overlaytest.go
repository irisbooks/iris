// Package overlaytest mints signed overlay bundles for tests: a throwaway
// minisign key and bundles of the embedded overlays under any version, so
// the fetch / cache / replay paths can be exercised without the release
// key. Import it from tests only.
package overlaytest

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io/fs"
	"regexp"
	"testing/fstest"

	"golang.org/x/crypto/blake2b"

	"github.com/irisbooks/iris/overlay"
)

// Key is a minisign key pair.
type Key struct {
	sk ed25519.PrivateKey
	id [8]byte
}

// NewKey returns a fresh key.
func NewKey() *Key {
	_, sk, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	k := &Key{sk: sk}
	if _, err := rand.Read(k.id[:]); err != nil {
		panic(err)
	}
	return k
}

// PublicKey is the minisign public key line (what `minisign -P` takes).
func (k *Key) PublicKey() string {
	b := append([]byte("Ed"), k.id[:]...)
	b = append(b, k.sk.Public().(ed25519.PublicKey)...)
	return base64.StdEncoding.EncodeToString(b)
}

// Sign returns a prehashed ("ED") minisign signature file over msg with
// the given trusted comment — what `minisign -S -t <comment>` writes.
func (k *Key) Sign(msg []byte, trustedComment string) []byte {
	h := blake2b.Sum512(msg)
	sig := ed25519.Sign(k.sk, h[:])
	line := append([]byte("ED"), k.id[:]...)
	line = append(line, sig...)
	global := ed25519.Sign(k.sk, append(append([]byte(nil), sig...), trustedComment...))
	return []byte(fmt.Sprintf("untrusted comment: test\n%s\ntrusted comment: %s\n%s\n",
		base64.StdEncoding.EncodeToString(line), trustedComment, base64.StdEncoding.EncodeToString(global)))
}

// SignBundle signs a bundle the way `make publish.overlay` does: the
// trusted comment names the pin.
func (k *Key) SignBundle(tarGz []byte, pin string) []byte {
	return k.Sign(tarGz, "overlay:"+pin)
}

var versionLine = regexp.MustCompile(`(?m)^version: .*$`)

// Bundle builds a bundle of the newest embedded version of overlay id with
// its version set to version — a stand-in for a release this binary does
// not embed.
func Bundle(id, version string) ([]byte, error) {
	cur := overlay.Embedded()[id]
	if cur == nil {
		return nil, fmt.Errorf("no embedded overlay %s", id)
	}
	src, err := fs.Sub(overlay.CatalogFS(), cur.Pin())
	if err != nil {
		return nil, err
	}
	m := fstest.MapFS{}
	err = fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		if p == "overlay.yaml" {
			data = versionLine.ReplaceAll(data, []byte("version: "+version))
		}
		m[id+"/"+p] = &fstest.MapFile{Data: data, Mode: 0o644}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := overlay.WriteBundle(&buf, m, id); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
