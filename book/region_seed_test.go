package book

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestChartTemplateRegionFallback pins that a region without a chart of
// its own gets the region-neutral default — never another region's chart
// (a US book once received the Japanese 青色申告 chart, in Japanese).
func TestChartTemplateRegionFallback(t *testing.T) {
	const neutral = "not tied to any country"
	cases := []struct {
		region, variant, language string
		want, wantNot             string
	}{
		{"JP", "", "ja", "青色申告", neutral},
		{"JP", "", "en", "青色申告", neutral},
		{"US", "", "en", neutral, "青色申告"},
		{"US", "it", "en", neutral, "青色申告"},
		{"US", "", "ja", neutral, "青色申告"},
	}
	for _, c := range cases {
		b, err := ChartTemplate(c.region, c.variant, c.language)
		if err != nil {
			t.Fatalf("ChartTemplate(%s,%s,%s): %v", c.region, c.variant, c.language, err)
		}
		got := string(b)
		if !strings.Contains(got, c.want) {
			t.Errorf("ChartTemplate(%s,%s,%s) lacks %q", c.region, c.variant, c.language, c.want)
		}
		if strings.Contains(got, c.wantNot) {
			t.Errorf("ChartTemplate(%s,%s,%s) contains %q", c.region, c.variant, c.language, c.wantNot)
		}
	}
}

// TestInstallSampleOutsideJP pins that the demo book of a non-JP region
// uses only accounts its starter chart carries, writes amounts in the
// book's currency scale, and carries no Japan-only payees.
func TestInstallSampleOutsideJP(t *testing.T) {
	root := filepath.Join(t.TempDir(), "book")
	cfg, err := InitBook(InitOptions{Path: root, Name: "sample-us", Region: "US"})
	if err != nil {
		t.Fatalf("InitBook: %v", err)
	}
	if err := InstallSample(root, cfg); err != nil {
		t.Fatalf("InstallSample: %v", err)
	}
	chart, err := ParseChartFile(filepath.Join(root, FileChart))
	if err != nil {
		t.Fatalf("ParseChartFile: %v", err)
	}
	known := map[string]bool{}
	for _, a := range chart.Accounts {
		known[a.Path] = true
	}

	var files int
	err = filepath.WalkDir(filepath.Join(root, DirJournals), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, banned := range []string{"Daiso", "Konbini", "Convenience-store"} {
			if strings.Contains(string(raw), banned) {
				t.Errorf("%s: Japan-only sample text %q in a US book", filepath.Base(p), banned)
			}
		}
		if strings.HasSuffix(p, "-starbucks-meeting.md") && !strings.Contains(string(raw), "debit: 7.80") {
			t.Errorf("%s: want the ¥780 sample amount written as 7.80 in a USD book:\n%s", filepath.Base(p), raw)
		}
		j, err := ParseJournalBytes(p, raw, cfg.Scale, cfg.UnitTable())
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(p), err)
			return nil
		}
		for _, l := range j.Lines {
			if !known[l.Account] {
				t.Errorf("%s: account %q is not in the starter chart", filepath.Base(p), l.Account)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk journals: %v", err)
	}
	if files != 40 {
		t.Errorf("sample journals = %d, want 40", files)
	}
}

// TestChartVariants pins that the variant choice is derived from the
// embedded charts: JP offers its industry variants, a region without
// variant charts offers the general one only.
func TestChartVariants(t *testing.T) {
	if got := strings.Join(ChartVariants("JP"), ","); got != "general,food,it" {
		t.Errorf("ChartVariants(JP) = %s, want general,food,it", got)
	}
	if got := strings.Join(ChartVariants("US"), ","); got != "general" {
		t.Errorf("ChartVariants(US) = %s, want general", got)
	}
}
