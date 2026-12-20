package overlay

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/irisbooks/iris/overlays"
)

var embeddedFingerprints, embeddedFingerprintError = parseFingerprints(overlays.Lock)

func parseFingerprints(lock string) (map[string]string, error) {
	out := map[string]string{}
	for _, line := range strings.Split(lock, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 3 || !ValidPin(fields[0]) {
			return nil, fmt.Errorf("invalid embedded release catalog entry %q", line)
		}
		hash, err := hex.DecodeString(fields[2])
		if err != nil || len(hash) != sha256.Size || strings.ToLower(fields[2]) != fields[2] || out[fields[0]] != "" {
			return nil, fmt.Errorf("invalid or duplicate embedded release fingerprint %s", fields[0])
		}
		out[fields[0]] = fields[2]
	}
	return out, nil
}

// packageFingerprint matches scripts/overlays-sync.sh's tree_hash: sorted
// relative paths, each prefixed by that file's SHA-256. Only source file bytes
// determine published identity; archive timestamps/compression do not.
// Callers supply a bounded bundle tree or the static vendored distribution.
func packageFingerprint(fsys fs.FS, dir string) (string, error) {
	var files []string
	var total int64
	err := fs.WalkDir(fsys, dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() || strings.ContainsAny(name, "\r\n") {
			return fmt.Errorf("invalid package fingerprint path %q", name)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		if info.Size() > maxBundleFileSize || total > maxBundleExpanded || len(files) >= maxBundleFiles {
			return fmt.Errorf("package fingerprint exceeds bundle limits")
		}
		files = append(files, name)
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	hash := sha256.New()
	for _, name := range files {
		raw, err := fs.ReadFile(fsys, name)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(hash, "%x  ./%s\n", sha256.Sum256(raw), strings.TrimPrefix(name, path.Clean(dir)+"/"))
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
