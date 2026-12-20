package book

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// RegionDefaults describes per-region configuration defaults applied when
// a book is created. Universal fields only — jurisdiction-specific
// rules live in the region's overlay (`iris/overlays/<id>@<version>/`), not here.
// Adding a region = adding an entry below (plus an overlay when it has
// rules).
type RegionDefaults struct {
	Currency string // ISO 4217
	Language string // ISO 639-1
	// TimeZone is where the book's dates are kept; nil for a region with
	// more than one zone, which falls back to UTC (see Location). Fixed
	// zones only: they need no tzdata in the binary or the Lambda.
	TimeZone *time.Location
}

// regions is the registry of known regions. Universal columns only.
var regions = map[string]RegionDefaults{
	"JP": {Currency: "JPY", Language: "ja", TimeZone: time.FixedZone("JST", 9*60*60)}, // no daylight saving
	"US": {Currency: "USD", Language: "en"},
}

// Regions lists the supported region codes in order, for a form that offers them.
func Regions() []string {
	return slices.Sorted(maps.Keys(regions))
}

// LookupRegion returns defaults for a region code, or an error if unknown.
func LookupRegion(code string) (RegionDefaults, error) {
	d, ok := regions[code]
	if !ok {
		return RegionDefaults{}, fmt.Errorf("unknown region %q (supported: JP, US)", code)
	}
	return d, nil
}

// RegionLanguage returns a known region's primary language, or "" for an
// unknown code. It never chooses a region.
func RegionLanguage(region string) string {
	return regions[region].Language
}

// RegionCurrency returns a known region's primary currency, or "" for an
// unknown code.
func RegionCurrency(region string) string {
	return regions[region].Currency
}

// ResolveRegionCurrency is the creation rule every surface shares. A new
// book names its region explicitly; nothing defaults it, because a wrong
// guess changes the chart, packages and time zone. An omitted currency
// follows the region (JP → JPY, US → USD). Both come back upper-cased.
func ResolveRegionCurrency(region, currency string) (string, string, error) {
	region = strings.ToUpper(strings.TrimSpace(region))
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if region == "" {
		return "", "", fmt.Errorf("region is required (supported: JP, US)")
	}
	d, err := LookupRegion(region)
	if err != nil {
		return "", "", err
	}
	if currency == "" {
		currency = d.Currency
	}
	return region, currency, nil
}

// currencyScale records the conventional minor-unit exponent for every
// currency we want to warn about. ISO 4217 covers ~180 codes; this map
// covers the ones any plausible user will hit. Unknown codes return
// (0, false) — the create-book path then defaults to 0 and the
// validator stays silent (we don't have a basis to warn on).
//
// Why these specifically:
//   - 0: whole-unit currencies (no subunit denomination)
//   - 2: vast majority (cents / pence / 円⁻²-style)
//   - 3: Gulf-state dinars + a few others use mils (1/1000)
//
// Keep alphabetical inside each scale bucket so additions are obvious in
// diffs.
var currencyScale = map[string]int{
	// scale 0
	"BIF": 0, "CLP": 0, "DJF": 0, "GNF": 0, "ISK": 0, "JPY": 0, "KMF": 0,
	"KRW": 0, "LAK": 0, "PYG": 0, "RWF": 0, "UGX": 0, "UYI": 0, "VND": 0,
	"VUV": 0, "XAF": 0, "XOF": 0, "XPF": 0,
	// scale 2
	"AED": 2, "ARS": 2, "AUD": 2, "BRL": 2, "CAD": 2, "CHF": 2, "CNY": 2,
	"CZK": 2, "DKK": 2, "EUR": 2, "GBP": 2, "HKD": 2, "HUF": 2, "IDR": 2,
	"ILS": 2, "INR": 2, "MXN": 2, "MYR": 2, "NOK": 2, "NZD": 2, "PHP": 2,
	"PLN": 2, "RUB": 2, "SAR": 2, "SEK": 2, "SGD": 2, "THB": 2, "TRY": 2,
	"TWD": 2, "USD": 2, "VEF": 2, "ZAR": 2,
	// scale 3
	"BHD": 3, "IQD": 3, "JOD": 3, "KWD": 3, "LYD": 3, "OMR": 3, "TND": 3,
}

// DefaultScale reports the conventional minor-unit exponent for a
// currency code, used for omitted book scales and undeclared currency units.
// The bool is true when the code is in the well-known
// table — callers use that to decide whether silence (unknown code,
// scale=0 is the safe default) or a warning (known code, user wrote a
// non-conventional scale) is appropriate.
func DefaultScale(currency string) (int, bool) {
	s, ok := currencyScale[currency]
	return s, ok
}

// KnownCurrencies lists, sorted, the currency codes DefaultScale knows: the
// units a book can put on a line without declaring them.
func KnownCurrencies() []string {
	return slices.Sorted(maps.Keys(currencyScale))
}

// DefaultUnits is the empty starter unit table for new books. The book's
// currency needs no unit entry. Known currencies resolve via built-in
// precision; book.yaml entries override it or declare custom units.
// The region argument is retained for callers that resolve region defaults.
func DefaultUnits(region string) []UnitDef {
	_ = region
	return nil
}
