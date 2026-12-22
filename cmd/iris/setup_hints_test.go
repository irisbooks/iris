package main

import (
	jsonv2 "encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"gopkg.in/yaml.v3"
)

func TestInitAndStatusGuideTheSameOfflineTaskWithoutChangingTheBook(t *testing.T) {
	_, root := equipmentContextBook(t)
	cfg := readBookConfig(t, root)
	before := map[string]string{}
	if err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		raw, err := os.ReadFile(path)
		before[path] = book.HashRawBytes(raw)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	status := captureStdout(t, func(e *env) int { return cmdStatus(e, []string{root}) })
	initialized := captureStdout(t, func(e *env) int { printInitResult(e, root, cfg); return 0 })
	for _, output := range []string{status, initialized} {
		if !strings.Contains(output, "jp.equipment") || !strings.Contains(output, "jp@2026.10.1-dev") || !strings.Contains(output, "does not establish eligibility") {
			t.Fatal("task help lost the exact source or its limits", output)
		}
	}
	if !strings.Contains(initialized, `iris status --task jp.equipment`) || !strings.Contains(status, "iris status --task <ID>") {
		t.Fatal("task help does not name how to read a task", status, initialized)
	}
	for path, expected := range before {
		raw, err := os.ReadFile(path)
		if err != nil || book.HashRawBytes(raw) != expected {
			t.Fatal("task help changed the Book", path, err)
		}
	}
	var result statusBody
	raw := captureStdout(t, func(e *env) int { return cmdStatus(e, []string{"--json", root}) })
	if err := jsonv2.Unmarshal([]byte(raw), &result); err != nil || result.PackageContext == nil || len(result.PackageContext.Tasks) != 1 || result.PackageContext.Tasks[0].ID != "jp.equipment" || result.PackageContext.DiagnosticCount != 0 {
		t.Fatal("structured status does not use the shared task catalog", raw, err)
	}
}

func TestStatusHintsKeepMissingAndOffSourcesExplicit(t *testing.T) {
	_, root := equipmentContextBook(t)
	cfg := readBookConfig(t, root)
	if err := os.Remove(filepath.Join(root, book.DirOverlayPackages, "jp@2026.10.1-dev.tar.gz")); err != nil {
		t.Fatal(err)
	}
	hints := loadSetupHints(root, cfg)
	if len(hints.Selected) != 1 || len(hints.Resolved) != 0 || len(hints.Tasks) != 0 || hints.DiagnosticCount == 0 {
		t.Fatal("missing copy became enabled task help", hints)
	}
	if _, err := os.Stat(filepath.Join(root, book.DirOverlayPackages, "jp@2026.10.1-dev.tar.gz")); !os.IsNotExist(err) {
		t.Fatal("status silently installed a missing copy", err)
	}
	cfg.Overlay, cfg.Overlays = "", []string{}
	raw, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, book.FileBook), raw, 0644); err != nil {
		t.Fatal(err)
	}
	hints = loadSetupHints(root, cfg)
	if len(hints.Selected) != 0 || len(hints.Resolved) != 0 || len(hints.Tasks) != 0 {
		t.Fatal("off status acquired a regional/default task", hints)
	}
	markBookAsArchive(t, root)
	var archived statusBody
	text := captureStdout(t, func(e *env) int { return cmdStatus(e, []string{"--json", root}) })
	if err := jsonv2.Unmarshal([]byte(text), &archived); err != nil || !archived.Archived || archived.PackageContext != nil {
		t.Fatal("archive status ran a live task lookup", text, err)
	}
}
