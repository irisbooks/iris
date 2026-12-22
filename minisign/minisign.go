// Package minisign verifies IrisBooks release signatures without an external executable.
package minisign

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"golang.org/x/crypto/blake2b"
	"strings"
)

// ReleasePublicKey is the key used for iris binaries and region overlays.
const ReleasePublicKey = "RWRln0tEJszZEcTL7VcSL5XR+zcAA2FyqnfOAeLDnwaE7LAa7E3tJCCJ"

// ErrBadSignature means the message or trusted comment failed verification,
// or the signature is not one (malformed).
var ErrBadSignature = errors.New("signature does not verify")

// Verify checks a minisign signature (legacy "Ed" or prehashed
// "ED") and its global signature over the trusted comment, returning the
// trusted comment. Format: https://jedisct1.github.io/minisign/
func Verify(msg, sig []byte, pubkey string) (string, error) {
	pk, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubkey))
	if err != nil || len(pk) != 2+8+ed25519.PublicKeySize || string(pk[:2]) != "Ed" {
		return "", fmt.Errorf("malformed minisign public key")
	}
	lines := strings.Split(strings.ReplaceAll(string(sig), "\r\n", "\n"), "\n")
	if len(lines) < 4 || !strings.HasPrefix(lines[0], "untrusted comment:") || !strings.HasPrefix(lines[2], "trusted comment: ") {
		return "", fmt.Errorf("%w: malformed minisign signature", ErrBadSignature)
	}
	s, err := base64.StdEncoding.DecodeString(strings.TrimSpace(lines[1]))
	if err != nil || len(s) != 2+8+ed25519.SignatureSize {
		return "", fmt.Errorf("%w: malformed minisign signature", ErrBadSignature)
	}
	global, err := base64.StdEncoding.DecodeString(strings.TrimSpace(lines[3]))
	if err != nil || len(global) != ed25519.SignatureSize {
		return "", fmt.Errorf("%w: malformed minisign signature", ErrBadSignature)
	}
	if binary.LittleEndian.Uint64(s[2:10]) != binary.LittleEndian.Uint64(pk[2:10]) {
		return "", fmt.Errorf("%w: signed by another key", ErrBadSignature)
	}
	key := ed25519.PublicKey(pk[10:])
	signed := msg
	switch string(s[:2]) {
	case "ED":
		h := blake2b.Sum512(msg)
		signed = h[:]
	case "Ed":
	default:
		return "", fmt.Errorf("unsupported minisign algorithm %q", s[:2])
	}
	if !ed25519.Verify(key, signed, s[10:]) {
		return "", ErrBadSignature
	}
	comment := strings.TrimPrefix(lines[2], "trusted comment: ")
	if !ed25519.Verify(key, append(append([]byte(nil), s[10:]...), comment...), global) {
		return "", fmt.Errorf("%w: trusted comment", ErrBadSignature)
	}
	return comment, nil
}
