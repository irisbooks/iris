// Package creation assembles ordinary Book files from static creation inputs.
// It never compiles or evaluates Overlay definitions, including on the cloud.
package creation

import (
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
)

// CommonPins is what every new Book starts with, in every region: the newest
// carried version of each package the starter list names for every region
// (overlays/starter.txt).
func CommonPins() []string {
	pins := []string{}
	for _, id := range overlay.StarterIDs() {
		if pin := overlay.EmbeddedDefaultPin(id); pin != "" {
			pins = append(pins, pin)
		}
	}
	return pins
}

// RegionPins are the packages the starter list suggests adding to a business
// Book of region, each at the newest version the package index built into
// this iris lists and this iris can run. iris doesn't carry them, so a new
// Book doesn't start with them; adding them downloads them. Reads no network.
func RegionPins(region string) []string {
	ids := overlay.RegionPackageIDs(region)
	if len(ids) == 0 {
		return nil
	}
	index, err := overlay.EmbeddedCatalog()
	if err != nil {
		return nil
	}
	var pins []string
	for _, id := range ids {
		best := ""
		for _, e := range index.Packages {
			pid, version := overlay.ParsePin(e.Pin)
			if pid != id || e.Withdrawn || e.RequiresBindings > overlay.BindingsVersion {
				continue
			}
			if _, bestVersion := overlay.ParsePin(best); best == "" || overlay.CompareVersions(version, bestVersion) > 0 {
				best = e.Pin
			}
		}
		if best != "" {
			pins = append(pins, best)
		}
	}
	return pins
}

// SeedFiles freezes the selected package copies before the selecting config.
func SeedFiles(cfg book.Config, chart string) ([]book.SeedFile, error) {
	pins := cfg.Overlays
	if pins == nil && cfg.Overlay != "" {
		pins = []string{cfg.Overlay}
	}
	copies, err := overlay.EmbeddedSeedFiles(pins)
	if err != nil {
		return nil, err
	}
	seeds, err := book.SeedFiles(cfg, chart)
	if err != nil {
		return nil, err
	}
	return append(copies, seeds...), nil
}

func InitBook(opts book.InitOptions) (book.Config, error) {
	opts, err := planInit(opts)
	if err != nil {
		return book.Config{}, err
	}
	return book.InitBook(opts)
}
