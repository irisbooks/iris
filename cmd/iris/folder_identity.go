package main

import (
	"os"
	"path/filepath"
	"strings"
)

// storedFolderPath spells an existing folder the way its file system stores it.
// iris view keys a folder's server, port, recents and color on the path text, but
// macOS (and Windows, for letter case) reaches one folder by spellings that differ
// in Unicode form (NFC/NFD) or case, so each spelling would get a server of its
// own. Each segment becomes the directory entry the file system says it names.
// Nothing here applies Unicode or case rules itself: where the file system keeps
// such spellings apart, as Linux does, they are different folders and stay apart.
// Call it after filepath.EvalSymlinks, on an absolute path.
func storedFolderPath(path string) string {
	volume := filepath.VolumeName(path)
	sep := string(filepath.Separator)
	rest := path[len(volume):]
	if !strings.HasPrefix(rest, sep) {
		return path
	}
	out := volume + sep
	for _, name := range strings.Split(rest, sep) {
		if name != "" {
			out = filepath.Join(out, storedEntryName(out, name))
		}
	}
	return out
}

// storedEntryName is the entry in dir that name refers to: name itself when an
// entry is spelled exactly so, otherwise the entry that is the same file. A
// directory that can't be listed leaves the name as given.
func storedEntryName(dir, name string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return name
	}
	for _, entry := range entries {
		if entry.Name() == name {
			return name
		}
	}
	want, err := os.Lstat(filepath.Join(dir, name))
	if err != nil {
		return name
	}
	for _, entry := range entries {
		if info, err := os.Lstat(filepath.Join(dir, entry.Name())); err == nil && os.SameFile(want, info) {
			return entry.Name()
		}
	}
	return name
}
