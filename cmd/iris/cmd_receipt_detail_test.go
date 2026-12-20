package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/irisbooks/iris/book"
)

func receiptSourceSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == book.DirIris {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		raw, err := os.ReadFile(path)
		if err == nil {
			result[filepath.ToSlash(rel)] = string(raw)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}
