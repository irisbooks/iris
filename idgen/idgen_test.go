package idgen

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	mrand "math/rand/v2"
	"strings"
	"testing"
)

func TestNewBookID_FormatAndUniqueness(t *testing.T) {
	a := NewBookID()
	b := NewBookID()
	if a == b {
		t.Fatalf("two fresh IDs collided: %q", a)
	}
	for _, id := range []BookID{a, b} {
		s := string(id)
		if !strings.HasPrefix(s, PrefixBook+"_") {
			t.Errorf("missing prefix: %q", s)
		}
		body := s[len(PrefixBook)+1:]
		if len(body) != encodedLen {
			t.Errorf("body length = %d, want %d (id=%q)", len(body), encodedLen, s)
		}
		for i := 0; i < len(body); i++ {
			if strings.IndexByte(alphabet, body[i]) < 0 {
				t.Errorf("invalid char %q in id %q", body[i], s)
			}
		}
	}
}

func TestParseBookID_RoundTrip(t *testing.T) {
	id := NewBookID()
	parsed, err := ParseBookID(string(id))
	if err != nil {
		t.Fatalf("ParseBookID: %v", err)
	}
	if parsed != id {
		t.Errorf("round-trip = %q, want %q", parsed, id)
	}
}

func TestParseBookID_CaseInsensitive(t *testing.T) {
	id := NewBookID()
	upper := strings.ToUpper(string(id))
	parsed, err := ParseBookID(upper)
	if err != nil {
		t.Fatalf("ParseBookID(upper): %v", err)
	}
	if parsed != id {
		t.Errorf("uppercase parse = %q, want %q", parsed, id)
	}
}

func TestParseBookID_AliasChars(t *testing.T) {
	// i/I/l/L → 1, o/O → 0. Body must be exactly encodedLen (26) chars.
	mistyped := "bk_iIlLoOabcdefghjkmnpqrstvwx"
	canonical := "bk_1111" + "00" + "abcdefghjkmnpqrstvwx"
	parsed, err := ParseBookID(mistyped)
	if err != nil {
		t.Fatalf("ParseBookID alias: %v", err)
	}
	if string(parsed) != canonical {
		t.Errorf("aliased parse = %q, want %q", parsed, canonical)
	}
}

func TestParseBookID_RejectWrongPrefix(t *testing.T) {
	id := NewSealID()
	if _, err := ParseBookID(string(id)); err == nil {
		t.Errorf("ParseBookID accepted seal id %q", id)
	}
}

func TestParseBookID_RejectShortBody(t *testing.T) {
	if _, err := ParseBookID("bk_short"); err == nil {
		t.Error("expected error for short body")
	}
}

func TestParseBookID_RejectInvalidChar(t *testing.T) {
	if _, err := ParseBookID("bk_!!!!!!!!!!!!!!!!!!!!!!!!!"); err == nil {
		t.Error("expected error for invalid chars")
	}
}

func TestParseBookID_RejectAllZero(t *testing.T) {
	allZero := "bk_" + strings.Repeat("0", encodedLen)
	if _, err := ParseBookID(allZero); err == nil {
		t.Error("expected error for all-zero (nil) ID")
	}
}

func TestPrefixesAreUnique(t *testing.T) {
	prefixes := []string{
		PrefixBook, PrefixLocalBook, PrefixSeal, PrefixAccessHistory, PrefixFileHistory,
		PrefixQuarantine, PrefixPAT,
	}
	seen := make(map[string]bool, len(prefixes))
	for _, p := range prefixes {
		if seen[p] {
			t.Errorf("duplicate prefix %q", p)
		}
		seen[p] = true
	}
}

func TestEncodeBytes_FixedVectors(t *testing.T) {
	// 16 zero bytes → 26 zero chars.
	zero := make([]byte, 16)
	if got := encodeBytes(zero); got != strings.Repeat("0", encodedLen) {
		t.Errorf("encodeBytes(zeros) = %q", got)
	}
	// 16 0xff bytes → 25 'z's preceded by '7' (high two bits zero, then
	// 128 ones in 5-bit chunks). Concretely: 130 bits, top 2 are 0, the
	// remaining 128 are 1 → first char is binary 00111 = '7', the rest
	// are binary 11111 = 'z'.
	all1 := make([]byte, 16)
	for i := range all1 {
		all1[i] = 0xff
	}
	want := "7" + strings.Repeat("z", encodedLen-1)
	if got := encodeBytes(all1); got != want {
		t.Errorf("encodeBytes(0xff*16) = %q, want %q", got, want)
	}
}

func TestNewSealID_DistinctPrefix(t *testing.T) {
	id := NewSealID()
	if !strings.HasPrefix(string(id), PrefixSeal+"_") {
		t.Errorf("seal id missing prefix: %q", id)
	}
}

func TestNewLocalBookID_FormatAndUniqueness(t *testing.T) {
	a := NewLocalBookID()
	b := NewLocalBookID()
	if a == b {
		t.Fatalf("two fresh lb_ ids collided: %q", a)
	}
	for _, id := range []LocalBookID{a, b} {
		s := string(id)
		if !strings.HasPrefix(s, PrefixLocalBook+"_") {
			t.Errorf("missing lb_ prefix: %q", s)
		}
		body := s[len(PrefixLocalBook)+1:]
		if len(body) != encodedLen {
			t.Errorf("body length = %d, want %d (id=%q)", len(body), encodedLen, s)
		}
		for i := 0; i < len(body); i++ {
			if strings.IndexByte(alphabet, body[i]) < 0 {
				t.Errorf("invalid char %q in id %q", body[i], s)
			}
		}
	}
}

func TestParseLocalBookID_RoundTrip(t *testing.T) {
	id := NewLocalBookID()
	parsed, err := ParseLocalBookID(string(id))
	if err != nil {
		t.Fatalf("ParseLocalBookID: %v", err)
	}
	if parsed != id {
		t.Errorf("round-trip = %q, want %q", parsed, id)
	}
}

// The two prefixes must be mutually exclusive — a lb_ id must not parse
// as a server bk_ id, and vice versa. This is the load-bearing invariant
// of the whole two-id design.
func TestBookAndLocalBookID_DisjointByPrefix(t *testing.T) {
	bk := NewBookID()
	lb := NewLocalBookID()

	if _, err := ParseBookID(string(lb)); err == nil {
		t.Errorf("ParseBookID accepted local id %q", lb)
	}
	if _, err := ParseLocalBookID(string(bk)); err == nil {
		t.Errorf("ParseLocalBookID accepted server id %q", bk)
	}
}

func TestParseLocalBookID_RejectAllZero(t *testing.T) {
	allZero := PrefixLocalBook + "_" + strings.Repeat("0", encodedLen)
	if _, err := ParseLocalBookID(allZero); err == nil {
		t.Error("expected error for all-zero (nil) lb_ id")
	}
}

// TestSeededRNG_Deterministic asserts that the same seed produces the
// same ID sequence — this is the load-bearing invariant for replayable
// E2E specs. We bypass init() by swapping rng directly (init runs once
// at package load and the env var is not the only seam users have).
func TestSeededRNG_Deterministic(t *testing.T) {
	// Mirror init()'s seed-expansion exactly so this test catches drift
	// between the env-var entry point and the test-side seeder.
	seedRNG := func(seed uint64) {
		var buf [8]byte
		binary.BigEndian.PutUint64(buf[:], seed)
		key := sha256.Sum256(buf[:])
		rng = mrand.NewChaCha8(key)
	}
	defer func() {
		// Restore the production default so other tests in the
		// package don't get a continuation of the deterministic stream.
		rng = rand.Reader
	}()

	mintN := func(n int) []BookID {
		out := make([]BookID, n)
		for i := range out {
			out[i] = NewBookID()
		}
		return out
	}

	seedRNG(42)
	first := mintN(5)
	seedRNG(42)
	second := mintN(5)
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("seed-replay diverged at %d: %q vs %q", i, first[i], second[i])
		}
	}

	// Different seed → different stream (collision would be a 1-in-2^128
	// fluke; if it ever fires, look at the seeder before the universe).
	seedRNG(43)
	other := mintN(5)
	if other[0] == first[0] {
		t.Fatalf("seeds 42 and 43 produced same first ID %q", first[0])
	}
}

func BenchmarkNewBookID(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_ = NewBookID()
	}
}

func BenchmarkParseBookID(b *testing.B) {
	id := string(NewBookID())
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = ParseBookID(id)
	}
}
