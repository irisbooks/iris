package main

import (
	jsonv2 "encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
)

// status lists what the package index on this computer offers beyond the
// book, for the book's region, without the network; it says where that index
// came from and marks the command that fetches a newer one as network.
func TestStatusListsTheKnownIndexOffline(t *testing.T) {
	isolateCredentials(t)
	t.Setenv(overlaysDirEnv, t.TempDir()) // nothing fetched: the index built into iris
	dir := t.TempDir()
	for _, region := range []string{"JP", "US"} {
		if _, stderr, code := captureCLI(t, []string{"init", "--region", region, "--name", "Status " + region, filepath.Join(dir, region)}); code != 0 {
			t.Fatal(stderr)
		}
	}
	var jp, us statusBody
	for _, c := range []struct {
		region string
		out    *statusBody
	}{{"JP", &jp}, {"US", &us}} {
		raw, stderr, code := captureCLI(t, []string{"status", "--json", filepath.Join(dir, c.region)})
		if code != 0 {
			t.Fatal(stderr)
		}
		if err := jsonv2.Unmarshal([]byte(raw), c.out); err != nil {
			t.Fatal(err, raw)
		}
		if c.out.PackageIndex == nil || c.out.PackageIndex.Source != "built-in" || c.out.PackageIndex.Refresh != "iris overlay upgrade --dry-run" || c.out.Context == nil || c.out.Packages == nil {
			t.Fatalf("%s: %+v", c.region, c.out)
		}
	}
	if len(jp.PackageIndex.NotInBook) == 0 {
		t.Fatal("a JP book is offered no JP package from the index")
	}
	for _, pin := range us.PackageIndex.NotInBook {
		if strings.HasPrefix(pin, "jp-") {
			t.Fatalf("a US book is offered %s", pin)
		}
	}

	text, _, code := captureCLI(t, []string{"status", filepath.Join(dir, "JP")})
	for _, want := range []string{"Index:        built into iris", "Not in book:", "Tasks (", "(network) fetch the newest package index", "iris status --task <ID>"} {
		if code != 0 || !strings.Contains(text, want) {
			t.Errorf("status text lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "iris sync ") {
		t.Errorf("a book that is not online is told to sync:\n%s", text)
	}
}

// --packages is the selected packages in full, and refuses a task or record.
func TestStatusPackagesFlag(t *testing.T) {
	isolateCredentials(t)
	root := reportTestBook(t)
	text, _, code := captureCLI(t, []string{"status", "--packages", root})
	if code != 0 || !strings.Contains(text, "Package: ") || !strings.Contains(text, "completion ") {
		t.Fatalf("exit=%d\n%s", code, text)
	}
	if _, _, code := captureCLI(t, []string{"status", "--packages", "--task", "journal-balance.journal", root}); code != 2 {
		t.Fatalf("--packages with --task: exit=%d", code)
	}
}

// A package setting that can't be read fails --packages, as validate fails,
// rather than listing what is left.
func TestStatusPackagesFailsOnAnUnreadableSetting(t *testing.T) {
	isolateCredentials(t)
	path := composedDemoBook(t)
	raw, err := os.ReadFile(filepath.Join(path, book.FileBook))
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(path, book.FileBook), strings.ReplaceAll(string(raw), "jp-sales-demo@2026.10.1", "missing@1"))
	for _, args := range [][]string{{"status", "--packages", path}, {"status", "--packages", "--json", path}} {
		out, stderr, code := captureCLI(t, args)
		if code != 1 || stderr == "" {
			t.Errorf("%v: exit=%d stdout=%s stderr=%s", args, code, out, stderr)
		}
	}
}
