package book

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

// EvidenceReference identifies declared source bytes. Shape validation alone
// never reads those bytes or establishes authenticity/correct transcription.
type EvidenceReference struct {
	Path    string `yaml:"path" json:"path"`
	Sha     string `yaml:"sha" json:"sha"`
	Locator string `yaml:"locator" json:"locator"`
}

var evidenceSHA = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func ValidateEvidenceReference(e EvidenceReference) error {
	if !strings.HasPrefix(e.Path, DirRaw+"/") || path.Clean(e.Path) != e.Path || strings.ContainsAny(e.Path, "\\\x00") || len(e.Path) > 1024 || !IsSyncable(e.Path) || !evidenceSHA.MatchString(e.Sha) || strings.TrimSpace(e.Locator) == "" || len(e.Locator) > 512 {
		return fmt.Errorf("evidence requires a syncable raw/ path, canonical sha256 hash and locator")
	}
	return nil
}
