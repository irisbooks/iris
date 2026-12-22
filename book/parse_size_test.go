package book

import (
	"errors"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book/booktext"
)

// Journals had a pre-parse byte cap and the config/asset parsers did not,
// even though all of them reach yaml.Unmarshal from the same sync write path.
// yaml.v3 already refuses alias fan-out and deep nesting, so the exposure is
// resource exhaustion rather than RCE — but the bound should not depend on
// which filename the bytes arrived under.
func TestConfigParsersRejectOversizedInput(t *testing.T) {
	oversized := []byte(strings.Repeat("x", booktext.MaxConfigBytes+1))

	t.Run("book.yaml", func(t *testing.T) {
		if _, err := ParseConfigBytes(oversized); !errors.Is(err, ErrConfigTooLarge) {
			t.Fatalf("ParseConfigBytes: err = %v, want ErrConfigTooLarge", err)
		}
	})
	t.Run("chart-of-accounts.yaml", func(t *testing.T) {
		if _, err := ParseChartBytes(oversized); !errors.Is(err, ErrConfigTooLarge) {
			t.Fatalf("ParseChartBytes: err = %v, want ErrConfigTooLarge", err)
		}
	})
	t.Run("rules.yaml", func(t *testing.T) {
		if _, err := ParseRulesBytes(oversized); !errors.Is(err, ErrConfigTooLarge) {
			t.Fatalf("ParseRulesBytes: err = %v, want ErrConfigTooLarge", err)
		}
	})
	t.Run("asset", func(t *testing.T) {
		if _, err := ParseAssetBytes("assets/x.md", oversized, 0); !errors.Is(err, ErrConfigTooLarge) {
			t.Fatalf("ParseAssetBytes: err = %v, want ErrConfigTooLarge", err)
		}
	})
}

// The cap must not reject anything a real book contains. A config at exactly
// the limit is accepted (the check is > not >=); it then fails on content, not
// on size, which is what we want the boundary to mean.
func TestConfigSizeCapBoundaryIsNotTooLarge(t *testing.T) {
	atLimit := []byte(strings.Repeat("x", booktext.MaxConfigBytes))
	if _, err := ParseConfigBytes(atLimit); errors.Is(err, ErrConfigTooLarge) {
		t.Fatal("input exactly at MaxConfigBytes must not be rejected for size")
	}
}
