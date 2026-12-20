// Package idgen provides Stripe-style prefixed display IDs.
//
// IDs are 26-char Crockford-base32 strings with a short type prefix:
//
//	bk_01arz3ndektsv4rrffq69g5fav   (book)
//	seal_2n4f8kp9r3wxym5hjqt6v7b0ez (seal)
//
// Storage column type is TEXT; the wire form, the DB column, and the
// in-memory typed wrapper (BookID, SealID, ...) are all the same string.
// There is no separate "internal" UUID — the prefixed string is the
// canonical identity of the entity.
//
// Encoding is Crockford base32 (lowercase): alphabet 0-9 + a-z minus
// i, l, o, u. The decoder is case-insensitive and aliases i/l → 1
// and o → 0, so transcribed IDs survive minor typos. Random
// distribution is preserved (no timestamp prefix) — DSQL writes don't
// hot-spot a single partition.
package idgen

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"os"
	"strings"
)

// Crockford base32 alphabet (lowercase, no i, l, o, u).
const alphabet = "0123456789abcdefghjkmnpqrstvwxyz"

// encodedLen is the body length (chars after "<prefix>_").
// 128 bits / 5 bits-per-char = 25.6, padded up to 26.
const encodedLen = 26

// Entity prefixes.
const (
	PrefixBook          = "bk"
	PrefixLocalBook     = "lb"
	PrefixSeal          = "seal"
	PrefixAccessHistory = "ah"
	PrefixFileHistory   = "fh"
	PrefixQuarantine    = "quar"
	PrefixPAT           = "pat"
)

// Typed wrappers. Each value is the full prefixed string (e.g.
// "bk_01arz3ndektsv4rrffq69g5fav"). Pass these around the codebase
// instead of bare strings so the compiler catches "passed a JournalID
// where a BookID was expected".
type (
	BookID          string
	LocalBookID     string
	SealID          string
	AccessHistoryID string
	FileHistoryID   string
	QuarantineID    string
	PATID           string
)

// Constructors — mint a fresh ID with 128 bits of crypto-random entropy.

func NewBookID() BookID                   { return BookID(mint(PrefixBook)) }
func NewLocalBookID() LocalBookID         { return LocalBookID(mint(PrefixLocalBook)) }
func NewSealID() SealID                   { return SealID(mint(PrefixSeal)) }
func NewAccessHistoryID() AccessHistoryID { return AccessHistoryID(mint(PrefixAccessHistory)) }
func NewFileHistoryID() FileHistoryID     { return FileHistoryID(mint(PrefixFileHistory)) }
func NewQuarantineID() QuarantineID       { return QuarantineID(mint(PrefixQuarantine)) }
func NewPATID() PATID                     { return PATID(mint(PrefixPAT)) }

// Validators — accept any case, normalize to lowercase, alias
// transcription typos (i/l → 1, o → 0), reject the all-zero sentinel.

func ParseBookID(s string) (BookID, error) {
	v, err := parse(PrefixBook, s)
	return BookID(v), err
}

func ParseLocalBookID(s string) (LocalBookID, error) {
	v, err := parse(PrefixLocalBook, s)
	return LocalBookID(v), err
}

func ParseSealID(s string) (SealID, error) {
	v, err := parse(PrefixSeal, s)
	return SealID(v), err
}

func ParseAccessHistoryID(s string) (AccessHistoryID, error) {
	v, err := parse(PrefixAccessHistory, s)
	return AccessHistoryID(v), err
}

func ParseFileHistoryID(s string) (FileHistoryID, error) {
	v, err := parse(PrefixFileHistory, s)
	return FileHistoryID(v), err
}

func ParseQuarantineID(s string) (QuarantineID, error) {
	v, err := parse(PrefixQuarantine, s)
	return QuarantineID(v), err
}

func ParsePATID(s string) (PATID, error) {
	v, err := parse(PrefixPAT, s)
	return PATID(v), err
}

// MustParse* panic on error. For tests and known-valid literals.

func MustParseBookID(s string) BookID {
	v, err := ParseBookID(s)
	if err != nil {
		panic(err)
	}
	return v
}

func MustParseLocalBookID(s string) LocalBookID {
	v, err := ParseLocalBookID(s)
	if err != nil {
		panic(err)
	}
	return v
}

// IsLocalBookID reports whether s is the on-disk form of a local book id
// (`lb_<26 lowercase Crockford>`). Pure shape check — does not normalize
// or alias-fix; mirrors what ParseLocalBookID accepts after a round-trip.
//
// Use this when you need a yes/no answer without consuming a fresh allocation
// or surfacing a parse error. The two-id design relies on lb_ vs bk_ being
// disjoint by prefix, so a true return rules out a server identity.
func IsLocalBookID(s string) bool {
	return hasCrockfordShape(s, PrefixLocalBook)
}

// IsBookID reports whether s is the on-disk form of a server book id
// (`bk_<26 lowercase Crockford>`). Disjoint from IsLocalBookID.
//
// Note: this does NOT accept legacy raw UUIDs. Callers that need to
// recognize linked-but-pre-display-id-rollout books should compose with
// their own UUID check (see cmd/desktop/sync.go:isLinkedBookID).
func IsBookID(s string) bool {
	return hasCrockfordShape(s, PrefixBook)
}

func hasCrockfordShape(s, prefix string) bool {
	pfx := prefix + "_"
	if len(s) != len(pfx)+encodedLen || s[:len(pfx)] != pfx {
		return false
	}
	for i := len(pfx); i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			continue
		}
		if c >= 'a' && c <= 'z' && c != 'i' && c != 'l' && c != 'o' && c != 'u' {
			continue
		}
		return false
	}
	return true
}

func MustParseSealID(s string) SealID {
	v, err := ParseSealID(s)
	if err != nil {
		panic(err)
	}
	return v
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// rng is the random source mint() pulls from. Defaults to crypto/rand;
// init() swaps it to a deterministic ChaCha8 stream when IRIS_IDGEN_SEED
// is set, so end-to-end specs get stable IDs across runs.
var rng io.Reader = rand.Reader

// init swaps rng to a deterministic stream when IRIS_IDGEN_SEED is set.
// The seed is a decimal uint64; an unparseable value panics so a typo'd
// CI invocation can't silently degrade to crypto/rand and break assertions.
// The env var must be set before any ID is minted (i.e. at process start);
// production builds with no env var keep crypto/rand.
func init() {
	raw := os.Getenv("IRIS_IDGEN_SEED")
	if raw == "" {
		return
	}
	var seed uint64
	if _, err := fmt.Sscanf(raw, "%d", &seed); err != nil {
		panic(fmt.Errorf("idgen: IRIS_IDGEN_SEED=%q: %w", raw, err))
	}
	// Expand the uint64 seed to ChaCha8's 32-byte key via SHA-256 so
	// nearby seeds (1, 2, 3) produce well-separated streams.
	var key [32]byte
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], seed)
	key = sha256.Sum256(buf[:])
	rng = mrand.NewChaCha8(key)
}

// mint generates a fresh prefixed ID.
func mint(prefix string) string {
	var raw [16]byte
	if _, err := io.ReadFull(rng, raw[:]); err != nil {
		panic(fmt.Errorf("idgen: rng read: %w", err))
	}
	return prefix + "_" + encodeBytes(raw[:])
}

// parse validates an ID against the expected prefix and returns the
// canonical (lowercase, alias-normalized) form.
func parse(expectedPrefix, s string) (string, error) {
	lower := strings.ToLower(s)
	pfx := expectedPrefix + "_"
	if !strings.HasPrefix(lower, pfx) {
		return "", fmt.Errorf("idgen: expected prefix %q, got %q", expectedPrefix, prefixOf(lower))
	}
	body := lower[len(pfx):]
	if len(body) != encodedLen {
		return "", fmt.Errorf("idgen: expected %d-char body, got %d", encodedLen, len(body))
	}
	normalized := make([]byte, encodedLen)
	allZero := true
	for i := 0; i < encodedLen; i++ {
		c := body[i]
		switch c {
		case 'i', 'l':
			c = '1'
		case 'o':
			c = '0'
		}
		if strings.IndexByte(alphabet, c) < 0 {
			return "", fmt.Errorf("idgen: invalid char %q at position %d", body[i], i)
		}
		normalized[i] = c
		if c != '0' {
			allZero = false
		}
	}
	if allZero {
		return "", errors.New("idgen: nil ID rejected")
	}
	return pfx + string(normalized), nil
}

// prefixOf extracts the prefix component (before "_") for error messages.
func prefixOf(s string) string {
	i := strings.IndexByte(s, '_')
	if i < 0 {
		return s
	}
	return s[:i]
}

// encodeBytes converts 16 bytes to a 26-char Crockford-base32 string.
//
// Bit layout: byte[0] is the high-order byte. The 26 chars carry 130
// bits; the high 2 bits of char[0] are always zero (we feed in 128
// bits of entropy). Direct 5-bit packing rather than big.Int — runs
// in a tight loop with no allocation.
func encodeBytes(b []byte) string {
	if len(b) != 16 {
		panic(fmt.Errorf("idgen: encodeBytes expects 16 bytes, got %d", len(b)))
	}
	var out [encodedLen]byte
	// Pack into a 130-bit number with the 16 bytes in the low 128 bits,
	// then shift out 5 bits at a time (high bits first).
	//
	//   bit position: 129 ............. 0
	//   contents:      00 | byte[0..15]
	//
	// We extract chars from char[0] (highest 5 bits) to char[25]
	// (lowest 5 bits).
	for i := 0; i < encodedLen; i++ {
		// Bit offset of this char's highest bit, measured from bit 0
		// (the lowest bit of byte[15]). char[0] starts at bit 125.
		bit := (encodedLen - 1 - i) * 5
		// Read the 5 bits at [bit, bit+5).
		byteIdx := 15 - bit/8
		bitIdx := bit % 8
		var v uint16
		v = uint16(b[byteIdx]) >> bitIdx
		// If the 5-bit window straddles a byte boundary, pull bits
		// from the next byte up.
		if bitIdx+5 > 8 && byteIdx > 0 {
			v |= uint16(b[byteIdx-1]) << (8 - bitIdx)
		}
		out[i] = alphabet[v&0x1f]
	}
	return string(out[:])
}
