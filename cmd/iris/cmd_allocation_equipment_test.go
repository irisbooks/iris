package main

import (
	"os"
	"path/filepath"
	"testing"
)

const equipmentGrossPath = "journals/2026-12/auto/dep-annual-equipment.md"

func copyEquipmentScenario(t *testing.T, name, parent string) string {
	t.Helper()
	source := filepath.Join("..", "..", "accounting", "allocation", "testdata", "mixed-equipment", name)
	target := filepath.Join(parent, name)
	if err := filepath.WalkDir(source, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(source, path)
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out := filepath.Join(target, rel)
		if err := os.MkdirAll(filepath.Dir(out), 0700); err != nil {
			return err
		}
		return os.WriteFile(out, raw, 0600)
	}); err != nil {
		t.Fatal(err)
	}
	return target
}
