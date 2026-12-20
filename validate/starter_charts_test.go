package validate

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
)

// commentedAccountLine is a line of a starter chart's commented-out account
// block ("#   - path: …" and its "#     field: …" lines): the accounts a
// user switches on by deleting "# ".
var commentedAccountLine = regexp.MustCompile(`^#   (- path:|  \S)`)

// Every starter chart is valid as shipped and with every commented-out
// account switched on, so a user who uncomments accounts (an accumulated
// depreciation account with its asset, say) never gets a chart the write
// boundary refuses: a contra account's target, a section that fits the
// type and unique paths.
func TestStarterChartsValidWithEveryAccountUncommented(t *testing.T) {
	charts, err := fs.Glob(book.TemplatesFS, "templates/charts/*.yaml")
	if err != nil || len(charts) == 0 {
		t.Fatalf("starter charts: %v %v", charts, err)
	}
	for _, name := range charts {
		raw, err := book.TemplatesFS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(raw), "\n")
		uncommented := 0
		for i, l := range lines {
			if commentedAccountLine.MatchString(l) {
				lines[i] = "  " + l[len("#   "):]
				if strings.HasPrefix(lines[i], "  - path:") {
					uncommented++
				}
			}
		}
		for _, body := range []string{string(raw), strings.Join(lines, "\n")} {
			if _, err := ValidatePath("config/chart-of-accounts.yaml", []byte(body), "", 0); err != nil {
				t.Errorf("%s (%d accounts uncommented): %v", name, uncommented, err)
			}
		}
	}
}
