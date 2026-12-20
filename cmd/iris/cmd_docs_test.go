package main

import (
	"bytes"
	jsonv2 "encoding/json/v2"
	"os"
	"strings"
	"testing"
)

func TestDocsCLIWithoutBookAndWithFlagsAfterTopic(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("IRIS_API_ENDPOINT", "http://127.0.0.1:1")
	for _, args := range [][]string{nil, {"concepts", "--json"}, {"concepts", "--full", "--json"}, {"cli-reference", "--json", "--section", "iris-sync"}, {"book-format-reference", "--list"}, {"--help"}} {
		var stdout, stderr bytes.Buffer
		if code := runDocs(args, &stdout, &stderr); code != 0 {
			t.Fatalf("%v: %d %s", args, code, stderr.String())
		}
		if strings.Contains(strings.Join(args, " "), "--json") {
			var result docsResponse
			if err := jsonv2.Unmarshal(stdout.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Version != version || result.Source != "bundled" || result.Language != "en" || result.Words == 0 {
				t.Fatalf("missing provenance or docs: %+v", result)
			}
			if len(args) == 2 && args[0] == "concepts" && (result.Markdown != "" || len(result.Sections) == 0) {
				t.Fatal("topic default read the chapter", result)
			}
		}
	}
	entries, err := os.ReadDir(".")
	if err != nil || len(entries) != 0 {
		t.Fatal("docs wrote files", err)
	}
	for _, args := range [][]string{{"missing"}, {"--section", "iris-sync"}, {"--full"}, {"concepts", "--full", "--list"}, {"concepts", "--full", "--section", "books"}, {"cli-reference", "--section", "missing"}, {"concepts", "extra"}, {"--lang", "en"}, {"--lang", "ja"}, {"--unknown"}} {
		var stdout, stderr bytes.Buffer
		if code := runDocs(args, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
			t.Fatalf("bad selection %v: %d %s", args, code, stdout.String())
		}
	}
	for args, want := range map[string]string{
		"cli-reference --section sync":      "(did you mean iris-sync, ",
		"cli-ref":                           "(did you mean cli-reference?)",
		"cli-refrence":                      "(did you mean cli-reference?)",
		"consepts":                          "(did you mean concepts?)",
		"cli-reference --section iris-synk": "(did you mean iris-sync?)",
		"region/us":                         "\"region/us\" names nothing in this iris's package index (iris docs package-list)",
	} {
		var stdout, stderr bytes.Buffer
		if code := runDocs(strings.Fields(args), &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), want) {
			t.Errorf("%s: exit %d, want %q in %s", args, code, want, stderr.String())
		}
	}
}

// The package list comes from the embedded package index, offline and
// without a book, marked apart from the manual in the text listing and the
// JSON. A package's own docs are an address in the overlays repository.
func TestDocsCLIMarksPackageList(t *testing.T) {
	t.Chdir(t.TempDir())
	var stdout, stderr bytes.Buffer
	if code := runDocs(nil, &stdout, &stderr); code != 0 {
		t.Fatalf("%d %s", code, stderr.String())
	}
	listing := stdout.String()
	header := strings.Index(listing, "Packages — not the manual")
	list := strings.Index(listing, "  package-list ")
	if header < 0 || list < header || strings.Index(listing, "  concepts ") > header {
		t.Fatalf("package list not separated from the manual:\n%s", listing)
	}
	stdout.Reset()
	if code := runDocs([]string{"package-list", "--json", "--full"}, &stdout, &stderr); code != 0 {
		t.Fatalf("%d %s", code, stderr.String())
	}
	var result docsResponse
	if err := jsonv2.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Source != "bundled" || result.Kind != "overlay" || !strings.Contains(result.Markdown, "`jp-tax-filing@") || !strings.Contains(result.Markdown, "complete and latest list") {
		t.Fatalf("package list missing: %+v", result.Result.Topic)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runDocs([]string{"jp-tax-filing"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "https://github.com/irisbooks/overlays/blob/main/JP/jp-tax-filing/README.md") {
		t.Fatalf("package ID: %d %s", code, stderr.String())
	}
}
