// Package release decides which released version of a package iris offers:
// to a new Book, as an update, as an upgrade, as an addition, and in the
// package list of the bundled manual. Every one of them asks Newest, so they
// never disagree about which version is the newest one this iris can use.
//
// It sits below overlay so that bundleddocs, which overlay imports, can use
// it too.
package release

import (
	"strconv"
	"strings"
)

// Bindings is the version of the binding contract this iris implements.
// overlay.BindingsVersion is the same constant and documents what each
// version adds.
const Bindings = 7

// Version is one released version of a package: listed by a package index,
// carried by this iris, or both.
type Version struct {
	Pin              string
	RequiresBindings int
	Withdrawn        bool
	Carried          bool
}

// Filter says which versions count. The zero Filter counts what this iris
// offers: a version it can run (requires_bindings at most Bindings) that
// the index doesn't withdraw.
type Filter struct {
	// IncludeWithdrawn counts versions the index withdraws.
	IncludeWithdrawn bool
	// IncludeNewer counts versions that need a newer iris.
	IncludeNewer bool
	// CarriedOnly counts only the versions this iris carries, for where it
	// can't download a package.
	CarriedOnly bool
}

// Newest is the pin of the newest version of package id among versions that
// f counts, or "" when f counts none.
func Newest(id string, versions []Version, f Filter) string {
	best, bestVersion := "", ""
	for _, v := range versions {
		pid, version, _ := strings.Cut(v.Pin, "@")
		switch {
		case pid != id || version == "":
		case v.Withdrawn && !f.IncludeWithdrawn:
		case v.RequiresBindings > Bindings && !f.IncludeNewer:
		case f.CarriedOnly && !v.Carried:
		case best == "" || Compare(version, bestVersion) > 0:
			best, bestVersion = v.Pin, version
		}
	}
	return best
}

// Compare orders package versions (YYYY.MM.N) numerically, field by field;
// a non-numeric field compares as text.
func Compare(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var x, y string
		if i < len(as) {
			x = as[i]
		}
		if i < len(bs) {
			y = bs[i]
		}
		xi, xerr := strconv.Atoi(x)
		yi, yerr := strconv.Atoi(y)
		switch {
		case xerr == nil && yerr == nil && xi != yi:
			if xi < yi {
				return -1
			}
			return 1
		case (xerr != nil || yerr != nil) && x != y:
			return strings.Compare(x, y)
		}
	}
	return 0
}
