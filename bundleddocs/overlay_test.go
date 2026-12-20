package bundleddocs

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/overlays"
)

// The package list is one topic after the manual's chapters, built from the
// embedded package index: every package it lists appears once, at its newest
// version, with its documentation in the overlays repository.
func TestPackageListFollowsTheManual(t *testing.T) {
	index, err := Read(Query{})
	if err != nil {
		t.Fatal(err)
	}
	last := index.Topics[len(index.Topics)-1]
	if last.ID != PackageListTopic || last.Kind != KindOverlay {
		t.Fatalf("package list is not the last topic: %+v", last)
	}
	for _, topic := range index.Topics[:len(index.Topics)-1] {
		if topic.Kind != KindManual {
			t.Fatalf("only the package list is outside the manual: %+v", topic)
		}
	}
	doc, err := Read(Query{Topic: PackageListTopic, Full: true})
	if err != nil {
		t.Fatal(err)
	}
	_, ids, _ := overlayDocs()
	if len(ids) == 0 {
		t.Fatal("no packages listed")
	}
	for _, id := range ids {
		if strings.Count(doc.Markdown, "`"+id+"@") != 1 || !strings.Contains(string(overlays.Catalog), `"pin": "`+id+"@") {
			t.Errorf("%s: not listed exactly once from the index", id)
		}
		if !strings.Contains(doc.Markdown, "Docs: https://github.com/irisbooks/overlays/blob/main/") {
			t.Errorf("%s: no documentation address", id)
		}
	}
	// The index may list a newer version of a carried package than this
	// iris carries (published before it was vendored); it still comes with it.
	if !strings.Contains(doc.Markdown, "The complete and latest list") || !strings.Contains(doc.Markdown, "(comes with this iris") {
		t.Errorf("package list missing its note or the carried packages:\n%.600s", doc.Markdown)
	}
}

func TestPackageListComposition(t *testing.T) {
	index := []byte(`{"schema": 1, "serial": 3, "issued": "2026-11-30T02:07:17Z", "packages": [
		{"pin": "xx-tax@2026.1.1", "title": {"en": "Old"}, "summary": {"en": "Old."}, "withdrawn": false},
		{"pin": "xx-tax@2026.10.1", "title": {"en": "Tax", "ja": "税"}, "summary": {"en": "Computes tax.", "ja": "税を計算します。"}, "withdrawn": false},
		{"pin": "xx-tax@2026.11.1", "title": {"en": "Broken"}, "summary": {"en": "Withdrawn."}, "withdrawn": true},
		{"pin": "balance@2026.10.1", "title": {"ja": "残高"}, "summary": {}, "withdrawn": false},
		{"pin": "carry@2026.11.2", "title": {"en": "Carry"}, "summary": {}, "withdrawn": false},
		{"pin": "gone@2026.10.1", "title": {"en": "Gone"}, "summary": {}, "withdrawn": true}
	]}`)
	carried := fstest.MapFS{
		"balance@2026.10.1/overlay.yaml": {Data: []byte("id: balance\n")},
		// Published after this iris was built: the index lists a newer version.
		"carry@2026.11.1/overlay.yaml": {Data: []byte("id: carry\n")},
	}
	doc, ids, err := packageList(index, carried)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(ids, " ") != "balance carry xx-tax" {
		t.Fatalf("want common packages first, withdrawn ones left out: %v", ids)
	}
	const repo = "https://github.com/irisbooks/overlays/blob/main/"
	for _, want := range []string{
		"# Available packages\n\n> **From the package index this iris embeds** (published 2026-11-30), not part of the manual.",
		"The complete and latest list, with each package's documentation, is in the overlays repository: " + repo + "README.md\n",
		"\n## Every region\n\n- **残高** `balance@2026.10.1` (comes with this iris)\n  Docs: " + repo + "balance/README.md\n",
		"- **Carry** `carry@2026.11.2` (comes with this iris at 2026.11.1; newer versions download)\n  Docs: " + repo + "carry/README.md\n",
		"\n## Region XX\n\nRegion guide: " + repo + "XX/README.md\n\n- **Tax** `xx-tax@2026.10.1` (downloads when added): Computes tax.\n  Docs: " + repo + "XX/xx-tax/README.md\n",
		"\n## Use a package in a book\n",
	} {
		if !strings.Contains(doc.markdown, want) {
			t.Errorf("missing %q in:\n%s", want, doc.markdown)
		}
	}
	if strings.Contains(doc.markdown, "Broken") || strings.Contains(doc.markdown, "Gone") || strings.Contains(doc.markdown, "Old") {
		t.Errorf("withdrawn or superseded version listed:\n%s", doc.markdown)
	}
}

// Package and region docs are not topics: a package ID, or an overlay/<id>
// or region/<cc> topic, gets the repository address instead.
func TestPackageTopicsPointAtTheRepository(t *testing.T) {
	_, ids, _ := overlayDocs()
	for topic, want := range map[string]string{
		ids[0]:                  ids[0] + "/README.md",
		"overlay/" + ids[0]:     ids[0] + "/README.md",
		"overlay/jp-tax-filing": "JP/jp-tax-filing/README.md",
		"region/jp":             "JP/README.md",
	} {
		_, err := Read(Query{Topic: topic})
		if err == nil || !strings.Contains(err.Error(), "https://github.com/irisbooks/overlays/blob/main/"+want) || !strings.Contains(err.Error(), "iris docs package-list") {
			t.Errorf("%s: %v", topic, err)
		}
	}
	for _, topic := range []string{"region/us", "overlay/no-such-package"} {
		_, err := Read(Query{Topic: topic})
		if err == nil || !strings.Contains(err.Error(), "names nothing in this iris's package index") {
			t.Errorf("%s: %v", topic, err)
		}
	}
}
