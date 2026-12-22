package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
)

func TestAssetInputAggregateScheduleBudget(t *testing.T) {
	root := copyEquipmentScenario(t, "business", t.TempDir())
	path := filepath.Join(root, "assets/2026/equipment.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.Replace(string(raw), "useful_life_months: 48", fmt.Sprint("useful_life_months: ", book.MaxAssetScheduleRows), 1))
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// Each individual source is tiny and within the native row bound. The
	// complete request still has a shared limit across all assets.
	for i := 0; i < 24; i++ {
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), fmt.Sprintf("%02d.md", i)), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if assets, err := loadAllAssets(root); err != nil || len(assets) != 24 {
		t.Fatal("within-budget Book refused", len(assets), err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAllAssets(root); err == nil || !strings.Contains(err.Error(), "100000 aggregate") {
		t.Fatal("aggregate native work escaped the request budget", err)
	}
}

func TestAssetInputAggregateBytesCannotBypassRowBudget(t *testing.T) {
	root := copyEquipmentScenario(t, "business", t.TempDir())
	path := filepath.Join(root, "assets/2026/equipment.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, bytes.Repeat([]byte("x"), booktext.MaxConfigBytes-len(raw))...)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// Modest schedules with large prose bodies can stay below the row/file
	// budgets while retaining excessive source bytes. Count the bytes read.
	for i := 0; i < 257; i++ {
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), fmt.Sprintf("%03d.md", i)), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := loadAllAssets(root); err == nil || !strings.Contains(err.Error(), "64 MiB aggregate") {
		t.Fatal("aggregate source bound was bypassed", err)
	}
}
