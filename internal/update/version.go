package update

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Release versions are stable vMAJOR.MINOR.PATCH tags. Development builds
// and prereleases are reported as unknown rather than silently downgraded.
var releaseVersion = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(\+[0-9A-Za-z.-]+)?$`)

func parseVersion(v string) ([3]uint64, error) {
	var parts [3]uint64
	m := releaseVersion.FindStringSubmatch(v)
	if m == nil {
		return parts, fmt.Errorf("%q is not a stable release version", v)
	}
	for i := range parts {
		n, err := strconv.ParseUint(m[i+1], 10, 64)
		if err != nil {
			return parts, err
		}
		parts[i] = n
	}
	return parts, nil
}

func compareVersions(a, b [3]uint64) int {
	for i := range a {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	return 0
}

func versionTag(v string) string { return "v" + strings.TrimPrefix(v, "v") }
