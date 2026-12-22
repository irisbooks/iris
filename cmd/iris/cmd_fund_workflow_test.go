package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/irisbooks/iris/accounting/networth"
)

func copyFundBook(t *testing.T, parent string) string {
	t.Helper()
	root := filepath.Join(parent, "fund")
	if err := os.CopyFS(root, os.DirFS("../../analytics/testdata/fund-book")); err != nil {
		t.Fatal(err)
	}
	return root
}

func fundCLIWorth(t *testing.T, root, date string) networth.Statement {
	t.Helper()
	out, rc := captureBoth(t, func(e *env) int { return cmdNetworth(e, []string{"--json", "--as-of", date, root}) })
	var statement networth.Statement
	if err := unmarshalReport(out, &statement); err != nil || rc != 0 {
		t.Fatal(out, rc, err)
	}
	return statement
}
