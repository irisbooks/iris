package overlay

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/irisbooks/iris/overlay/release"
	"github.com/irisbooks/iris/overlays"
)

// What every new Book starts with must be carried, be for every region, and
// need nothing else. A region's suggested packages must be listed in the
// package index built into iris (iris init prints their versions from it), be
// for that region, and need nothing outside the two lists: adding them never
// leaves a dependency missing.
func TestStarterListIsCarriedAndSelfContained(t *testing.T) {
	index, err := EmbeddedCatalog()
	if err != nil {
		t.Fatal(err)
	}
	byRegion := map[string][]string{}
	seen := map[string]bool{}
	for _, line := range strings.Split(overlays.Starter, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if len(fields) != 2 || (fields[0] != "*" && !regexp.MustCompile(`^[A-Z]{2}$`).MatchString(fields[0])) {
			t.Fatalf("starter line %q is not <region|*> <package id>", line)
		}
		region, id := fields[0], fields[1]
		if seen[id] {
			t.Fatal("listed twice", id)
		}
		seen[id] = true
		byRegion[region] = append(byRegion[region], id)
	}
	for _, id := range byRegion["*"] {
		o, err := EmbeddedVersion(EmbeddedDefaultPin(id))
		if err != nil || o == nil {
			t.Fatal("every-region starter package not carried", id, err)
		}
		if o.Region != "" {
			t.Fatalf("%s is for region %q, listed for every region", id, o.Region)
		}
		for need := range o.RequiresOverlays {
			if !slices.Contains(byRegion["*"], need) {
				t.Fatalf("%s needs %s, which a new Book doesn't start with", id, need)
			}
		}
	}
	if !slices.Equal(StarterIDs(), byRegion["*"]) {
		t.Fatal("StarterIDs", StarterIDs())
	}
	for region, ids := range byRegion {
		if region == "*" {
			continue
		}
		for _, id := range ids {
			e, ok := index.Entry(index.Newest(id, release.Filter{}))
			if !ok {
				t.Fatalf("%s's suggested package %s is not in the package index", region, id)
			}
			if e.Region != region {
				t.Fatalf("%s is for region %q, suggested for %s", e.Pin, e.Region, region)
			}
			for need := range e.RequiresOverlays {
				if !slices.Contains(ids, need) && !slices.Contains(byRegion["*"], need) {
					t.Fatalf("%s needs %s, which is neither in a new Book nor suggested for %s", e.Pin, need, region)
				}
			}
		}
		if !slices.Equal(RegionPackageIDs(strings.ToLower(region)), ids) {
			t.Fatal("RegionPackageIDs order for", region, RegionPackageIDs(region))
		}
	}
	if RegionPackageIDs("") != nil || RegionPackageIDs("ZZ") != nil {
		t.Fatal("no region, or one without suggestions, suggests nothing")
	}
}

// The binary carries exactly the newest vendored version of each package every
// new Book starts with: nothing older, no region's packages and nothing else.
// Every other released version is a download away (the package index lists it).
func TestBinaryCarriesTheStarterSet(t *testing.T) {
	vendored := EmbeddedPins() // TestMain: every vendored version
	restore := UseCatalogForTests(overlays.FS)
	defer restore()
	newest := map[string]string{}
	for _, pin := range vendored {
		id, version := ParsePin(pin)
		if _, current := ParsePin(newest[id]); newest[id] == "" || CompareVersions(version, current) > 0 {
			newest[id] = pin
		}
	}
	var want []string
	for _, id := range StarterIDs() {
		want = append(want, newest[id])
	}
	slices.Sort(want)
	if got := EmbeddedPins(); !slices.Equal(got, want) {
		t.Fatalf("the binary carries %v, want the starter set %v", got, want)
	}
	if len(want) >= len(vendored) {
		t.Fatal("the starter set should leave released versions out of the binary", want)
	}
}
