package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
)

// statusPackages is what `iris status` reads about the book's packages, all
// of it offline: the context (tasks, enabled and available packages,
// diagnostics), the resolved overlay, and what the package index on this
// computer offers beyond the book.
type statusPackages struct {
	context    overlay.Context
	contextErr error
	overlay    *overlay.Overlay
	warnings   []book.Issue
	// kept are package copies in the book that it doesn't select.
	kept  []string
	index *statusPackageIndex
}

// statusPackageIndex is the package index on this computer, compared with the
// book. Source is "built-in" (the index this iris was built with) or
// "fetched" (the one `iris overlay upgrade` or iris view last fetched);
// Refresh is the command that fetches a newer one, over the network.
type statusPackageIndex struct {
	Source    string                `json:"source"`
	Serial    int64                 `json:"serial"`
	Issued    string                `json:"issued,omitempty"`
	FetchedAt *time.Time            `json:"fetchedAt,omitempty"`
	Updates   []statusPackageUpdate `json:"updates"`
	NotInBook []string              `json:"notInBook"`
	Refresh   string                `json:"refresh"`
	Error     string                `json:"error,omitempty"`
}

// statusPackageUpdate is a newer version of a package the book has.
type statusPackageUpdate struct {
	Pin   string `json:"pin"`
	Newer string `json:"newer"`
}

const packageIndexRefresh = "iris overlay upgrade --dry-run"

func loadStatusPackages(root string, cfg book.Config, views []string, interactive bool) statusPackages {
	var out statusPackages
	out.context, out.contextErr = loadBookContext(root, "", "", views)
	out.overlay, out.warnings = resolveBookOverlay(root, cfg, interactive)
	pins, selected, err := viewPackagePins(viewBook{path: root, config: cfg})
	if err != nil {
		out.warnings = append(out.warnings, book.Issue{Severity: "warning", Code: "overlay.snapshot-invalid", Message: err.Error()})
	}
	for _, pin := range pins {
		if !selected[pin] {
			out.kept = append(out.kept, pin)
		}
	}
	out.index = loadStatusPackageIndex(pins, cfg.Region)
	return out
}

// loadStatusPackageIndex compares the book's packages with the index this
// computer has, without the network: newer versions of what the book has,
// and the newest version of each package it doesn't have, for its region or
// every region.
func loadStatusPackageIndex(bookPins []string, region string) *statusPackageIndex {
	out := &statusPackageIndex{Updates: []statusPackageUpdate{}, NotInBook: []string{}, Refresh: packageIndexRefresh}
	index, origin, err := knownPackageIndexOrigin()
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.Source, out.Serial, out.Issued = "built-in", index.Serial, index.Issued
	if origin.Fetched {
		out.Source = "fetched"
		if !origin.FetchedAt.IsZero() {
			at := origin.FetchedAt
			out.FetchedAt = &at
		}
	}
	for _, pin := range bookPins {
		if newer := packageUpdate(pin, index); newer != "" {
			out.Updates = append(out.Updates, statusPackageUpdate{Pin: pin, Newer: newer})
		}
	}
	for _, pin := range availablePackages(bookPins, index) {
		if r := packageRegion(pin, index); r == "" || strings.EqualFold(r, region) {
			out.NotInBook = append(out.NotInBook, pin)
		}
	}
	sort.Strings(out.NotInBook)
	return out
}

// packageRegion is the region a package version is for, "" for every region.
func packageRegion(pin string, index *overlay.Catalog) string {
	if e, listed := index.Entry(pin); listed {
		return e.Region
	}
	if o, _ := overlay.EmbeddedVersion(pin); o != nil {
		return o.Region
	}
	return ""
}

func printStatusPackages(s statusPackages, cfg book.Config) {
	selected := append([]string{}, selectedPins(cfg)...)
	sort.Strings(selected)
	resolved := make([]string, 0, len(s.context.Enabled))
	for _, p := range s.context.Enabled {
		resolved = append(resolved, p.Pin)
	}
	sort.Strings(resolved)
	switch {
	case len(selected) == 0:
		fmt.Println("  Packages:     none selected")
	default:
		fmt.Printf("  Packages:     %s\n", strings.Join(selected, ", "))
	}
	if len(resolved) > 0 && strings.Join(resolved, ",") != strings.Join(selected, ",") {
		fmt.Printf("  Resolved:     %s\n", strings.Join(resolved, ", "))
	}
	if len(s.kept) > 0 {
		fmt.Printf("  Not selected: %s (copied into the book)\n", strings.Join(s.kept, ", "))
	}
	if s.context.LocalLayer != "" {
		fmt.Printf("  Local layer:  book:%s\n", s.context.LocalLayer)
	}
	if ix := s.index; ix != nil {
		switch {
		case ix.Error != "":
			fmt.Printf("  Index:        unreadable: %s\n", ix.Error)
		case ix.Source == "fetched" && ix.FetchedAt != nil:
			fmt.Printf("  Index:        fetched %s (serial %d)\n", ix.FetchedAt.Local().Format("2006-01-02"), ix.Serial)
		case ix.Source == "fetched":
			fmt.Printf("  Index:        fetched (serial %d)\n", ix.Serial)
		default:
			issued, _, _ := strings.Cut(ix.Issued, "T")
			fmt.Printf("  Index:        built into iris (serial %d, %s)\n", ix.Serial, issued)
		}
		for _, u := range ix.Updates {
			fmt.Printf("  Newer:        %s (this book: %s)\n", u.Newer, u.Pin)
		}
		if len(ix.NotInBook) > 0 {
			fmt.Printf("  Not in book:  %s\n", strings.Join(ix.NotInBook, ", "))
		}
	}

	if s.contextErr != nil {
		fmt.Printf("  Problem:      %v\n", s.contextErr)
		return
	}
	if s.overlay != nil && len(s.overlay.Tasks) > 0 {
		fmt.Printf("Tasks (%d):\n", len(s.overlay.Tasks))
		width := 0
		for _, t := range s.overlay.Tasks {
			width = max(width, len(t.ID))
		}
		for _, t := range s.overlay.Tasks {
			fmt.Printf("  %-*s  %s\n", width, t.ID, t.Title)
		}
		fmt.Println("  Task metadata guides work; it does not establish eligibility or posting authority.")
	} else {
		fmt.Println("Tasks:          none; `iris status --packages` shows what the packages define")
	}
	if s.overlay != nil {
		recipes := make([]string, 0, len(s.overlay.Recipes))
		for _, r := range s.overlay.Recipes {
			recipes = append(recipes, r.ID)
		}
		guides := make([]string, 0, len(s.overlay.Guides))
		for _, g := range s.overlay.Guides {
			guides = append(guides, g.ID)
		}
		for _, list := range []struct {
			heading string
			ids     []string
		}{{"Recipes", recipes}, {"Guides", guides}} {
			if len(list.ids) == 0 {
				continue
			}
			fmt.Printf("%s (%d):\n", list.heading, len(list.ids))
			for _, id := range list.ids {
				fmt.Printf("  %s\n", id)
			}
		}
	}
	if len(s.context.Diagnostics) == 0 {
		fmt.Println("Diagnostics:    none")
		return
	}
	fmt.Println("Diagnostics:")
	for _, d := range s.context.Diagnostics {
		fmt.Printf("  %s %s: %s\n", d.Severity, d.Code, d.Message)
	}
}
