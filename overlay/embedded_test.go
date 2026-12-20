package overlay

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// twoVersions is the embedded balancing function laid out as two released
// versions, the way the binary carries them after a second release.
func twoVersions(t *testing.T, older, newer string) fstest.MapFS {
	t.Helper()
	cur := Embedded()["journal-balance"].Pin()
	m := fstest.MapFS{}
	re := regexp.MustCompile(`(?m)^version: .*$`)
	err := fs.WalkDir(CatalogFS(), cur, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(CatalogFS(), p)
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, cur+"/")
		for _, v := range []string{older, newer} {
			b := data
			if rel == "overlay.yaml" {
				b = re.ReplaceAll(data, []byte("version: "+v))
			}
			m["journal-balance@"+v+"/"+rel] = &fstest.MapFile{Data: b}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// The newest version is the default and compiles up front; an older one
// compiles only when asked for, and both are reachable by pin.
func TestEmbeddedSet_NewestIsDefaultOlderLazy(t *testing.T) {
	s, err := newEmbeddedSet(twoVersions(t, "2026.09.1", "2026.10.1"))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.defaults["journal-balance"].Pin(); got != "journal-balance@2026.10.1" {
		t.Fatalf("default = %s, want the newest", got)
	}
	if _, ok := s.loaded["journal-balance@2026.09.1"]; ok {
		t.Fatal("the older version compiled at start-up")
	}
	old, err := s.version("journal-balance@2026.09.1")
	if err != nil || old == nil || old.Pin() != "journal-balance@2026.09.1" {
		t.Fatalf("older version: %v, %v", old, err)
	}
	if o, err := s.version("journal-balance@2026.08.1"); o != nil || err != nil {
		t.Fatalf("a version not carried: %v, %v", o, err)
	}
}

func TestEmbeddedSet_RefusesMislabelledDirectories(t *testing.T) {
	m := twoVersions(t, "2026.09.1", "2026.10.1")
	for p, f := range m {
		if strings.HasPrefix(p, "journal-balance@2026.10.1/") {
			m["journal-balance@2026.11.1/"+strings.TrimPrefix(p, "journal-balance@2026.10.1/")] = f
			delete(m, p)
		}
	}
	if _, err := newEmbeddedSet(m); err == nil || !strings.Contains(err.Error(), "holds journal-balance@2026.10.1") {
		t.Fatalf("directory named for another version: err = %v", err)
	}
	if _, err := newEmbeddedSet(fstest.MapFS{"journal-balance/overlay.yaml": {Data: []byte("id: journal-balance\n")}}); err == nil {
		t.Fatal("an unversioned directory was accepted")
	}
}

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"2026.09.1", "2026.10.1", -1},
		{"2026.10.1", "2026.09.2", 1},
		{"2026.09.10", "2026.09.9", 1},
		{"2026.09.1", "2026.09.1", 0},
	} {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}
