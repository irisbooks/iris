package main

import (
	jsonv2 "encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReportCommandsComposeMultipleViews(t *testing.T) {
	path := sharedViewBook(t)
	assetPath := filepath.Join(path, "assets/2026/laptop.md")
	before, err := os.ReadFile(assetPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"tb", "--as-of", "2026-12-31"},
		{"pl", "--from", "2026-01-01", "--to", "2026-12-31"},
		{"bs", "--as-of", "2026-12-31"},
		{"ledger", "--account", "Assets:Bank", "--as-of", "2026-12-31"},
		{"sum", "--by", "account", "--from", "2026-01-01", "--to", "2026-12-31"},
	} {
		t.Run(args[0], func(t *testing.T) {
			cmdArgs := append(append([]string(nil), args...), "--view", "assets-management", "--view", "inventory-average", "--mode", "comparison", path)
			var code int
			out := captureStdout(t, func(e *env) int {
				code = cmdReport(e, withJSON(cmdArgs))
				return code
			})
			if code != 0 {
				t.Fatalf("exit %d: %s", code, out)
			}
			var response struct {
				Net       string `json:"net"`
				Selection struct {
					Views         []string `json:"views"`
					ViewConflicts string   `json:"viewConflicts"`
				} `json:"selection"`
			}
			if err := jsonv2.Unmarshal([]byte(out), &response); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(response.Selection.Views, []string{"assets-management", "inventory-average"}) || response.Selection.ViewConflicts != "error" {
				t.Fatal(out)
			}
			if args[0] == "pl" && response.Net != "-315000" {
				t.Fatal(out)
			}
		})
	}
	after, err := os.ReadFile(assetPath)
	if err != nil || string(before) != string(after) {
		t.Fatal("composed report changed source", err)
	}
}

func TestReportViewConflictsAndFirstWins(t *testing.T) {
	path := sharedViewBook(t)
	for _, tc := range []struct {
		names  []string
		profit int64
	}{
		{[]string{"assets-management", "assets-tax", "inventory-average"}, -315000},
		{[]string{"assets-tax", "assets-management", "inventory-average"}, -171000},
	} {
		args := []string{"pl", "--mode", "comparison", "--from", "2026-01-01", "--to", "2026-12-31"}
		for _, name := range tc.names {
			args = append(args, "--view", name)
		}
		var stderr string
		if code := silenceCapture(t, &stderr, func(e *env) int { return cmdReport(e, withJSON(append(args, path))) }); code == 0 || !strings.Contains(stderr, "useful_life_months") || !strings.Contains(stderr, "conflicting views") {
			t.Fatalf("expected conflict, exit %d: %s", code, stderr)
		}
		var code int
		out := captureStdout(t, func(e *env) int {
			code = cmdReport(e, withJSON(append(args, "--view-conflicts", "first-wins", path)))
			return code
		})
		var response struct {
			Net       string `json:"net"`
			Selection struct {
				Views         []string `json:"views"`
				ViewConflicts string   `json:"viewConflicts"`
			} `json:"selection"`
		}
		if err := jsonv2.Unmarshal([]byte(out), &response); err != nil {
			t.Fatal(err)
		}
		if code != 0 || response.Net != fmt.Sprint(tc.profit) || !reflect.DeepEqual(response.Selection.Views, tc.names) || response.Selection.ViewConflicts != "first-wins" {
			t.Fatal(code, out)
		}
	}
	for _, flags := range [][]string{
		{"--view", "management", "--view", "missing"},
		{"--view", "management", "--view", "management"},
		{"--view-conflicts", "last-wins"},
	} {
		args := append(append([]string{"pl", "--mode", "comparison"}, flags...), path)
		if code := silence(t, func(e *env) int { return cmdReport(e, withJSON(args)) }); code == 0 {
			t.Fatal("invalid selection accepted", flags)
		}
	}
}
