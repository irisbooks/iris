package main

import (
	jsonv2 "encoding/json/v2"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booksync"
	binaryupdate "github.com/irisbooks/iris/internal/update"
)

// The edition seams. These run in both editions and check the running one,
// so the published source (the oss edition, built with no tags) runs them too.

// onlineCommands are the commands only the online edition has.
var onlineCommands = []string{"clone", "seal", "reopen", "view", "sync", "diff", "price sync", "mcp", "api"}

// commandPaths walks the command table: every path, with its entry.
func commandPaths(prefix string, level []cmd, visit func(path string, c cmd)) {
	for _, c := range level {
		path := strings.TrimSpace(prefix + " " + c.name)
		visit(path, c)
		commandPaths(path, c.subcommands, visit)
	}
}

func TestEachCommandIsInItsEdition(t *testing.T) {
	var missing []string
	commandPaths("", commands, func(path string, c cmd) {
		if c.run == nil {
			missing = append(missing, path)
		}
	})
	switch edition.name {
	case "online":
		if len(missing) > 0 {
			t.Fatalf("online edition: no implementation registered for %v (registerOnline in edition_online.go)", missing)
		}
	case "oss":
		if !slices.Equal(missing, onlineCommands) {
			t.Fatalf("oss edition lacks %v; want exactly the online commands %v", missing, onlineCommands)
		}
	default:
		t.Fatalf("edition %q", edition.name)
	}
}

// Every hook is set, so a shared command calls one without checking.
func TestEditionHooksAreSet(t *testing.T) {
	hooks := reflect.ValueOf(edition)
	for i := range hooks.NumField() {
		if f := hooks.Field(i); f.Kind() != reflect.Bool && f.IsZero() {
			t.Errorf("the %s edition doesn't set %s", edition.name, hooks.Type().Field(i).Name)
		}
	}
}

// In the oss edition an online command answers with one line naming the
// edition that has it, and help leaves it out.
func TestOnlineCommandsNameTheirEdition(t *testing.T) {
	if edition.name != "oss" {
		t.Skip("the oss edition's answer")
	}
	isolateCredentials(t)
	t.Chdir(t.TempDir())
	for _, path := range onlineCommands {
		out, stderr, code := captureCLI(t, strings.Fields(path))
		want := "iris: `iris " + path + "` is in the online edition of iris; this is the oss edition.\n"
		if code != 2 || out != "" || stderr != want {
			t.Errorf("%s: exit=%d stdout=%q stderr=%q", path, code, out, stderr)
		}
	}
	help, _, code := captureCLI(t, []string{"--help", "--full"})
	if code != 0 {
		t.Fatalf("--help --full: exit %d", code)
	}
	for _, path := range onlineCommands {
		if strings.Contains(help, "## iris "+path+"\n") {
			t.Errorf("help lists %s", path)
		}
	}
	usage, _, _ := captureCLI(t, []string{"price", "--help"})
	if strings.Contains(usage, "|sync>") || strings.Contains(usage, "\n  sync ") {
		t.Errorf("iris price --help names sync:\n%s", usage)
	}
}

// Each edition updates to its own binary: the online edition from
// irisbooks.io/dl with the GitHub releases behind it, the oss edition from
// the GitHub releases only.
func TestUpdateDownloadsThisEditionsBinary(t *testing.T) {
	isolateCredentials(t)
	t.Setenv("IRIS_DL_BASE", "")
	t.Setenv("IRIS_API_ENDPOINT", "")
	c := edition.releaseClient()
	suffix := "_" + runtime.GOOS + "_" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		suffix += ".exe"
	}
	switch edition.name {
	case "online":
		if c.BaseURL != binaryupdate.DefaultBaseURL || c.Fallback != binaryupdate.DefaultFallbackURL || c.AssetName() != "iris"+suffix {
			t.Fatalf("online client: base %q fallback %q asset %q", c.BaseURL, c.Fallback, c.AssetName())
		}
	case "oss":
		want := binaryupdate.DefaultFallbackURL + "/download/v1.2.3/iris-oss" + suffix
		if c.BaseURL != "" || c.Fallback != binaryupdate.DefaultFallbackURL || c.DownloadURL("v1.2.3") != want {
			t.Fatalf("oss client: base %q fallback %q download %q; want %q", c.BaseURL, c.Fallback, c.DownloadURL("v1.2.3"), want)
		}
	}
}

// A folder the online edition linked is plain files to the oss edition: its
// seal state is unknown there, and year-end creates the next folder as with
// --local, naming the edition that syncs the cloud book.
func TestOSSTreatsALinkedBookAsPlainFiles(t *testing.T) {
	if edition.name != "oss" {
		t.Skip("the oss edition's answer")
	}
	isolateCredentials(t)
	bookPath := yearendTestBook(t)
	if err := booksync.SetBookID(bookPath, "bk_01arz3ndektsv4rrffq69g5fav"); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := captureCLI(t, []string{"status", "--book-path", bookPath, "--json"})
	if code != 0 {
		t.Fatalf("status: exit %d: %s", code, stderr)
	}
	var status struct {
		SealStatus yearSealStatus `json:"sealStatus"`
	}
	if err := jsonv2.Unmarshal([]byte(out), &status); err != nil || status.SealStatus.State != "unknown" || !strings.Contains(status.SealStatus.Reason, "online edition") {
		t.Fatalf("status seal state: %v %+v", err, status.SealStatus)
	}
	out, stderr, code = captureCLI(t, []string{"yearend", bookPath})
	if code != 0 || !strings.Contains(out, "the online edition of iris creates and syncs the cloud book") {
		t.Fatalf("yearend: exit=%d stdout=%s stderr=%s", code, out, stderr)
	}
	if _, err := os.Stat(filepath.Join(nextBook(bookPath), book.FileBook)); err != nil {
		t.Fatalf("yearend did not create the next book: %v", err)
	}
}
