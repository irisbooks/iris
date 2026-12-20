package source

import (
	"strings"
	"testing"
)

func TestRenderProductionHostsAndOfflineReferences(t *testing.T) {
	input := "# Reference\n\n" +
		"`https://irisbooks.jp` 'https://irisbooks.jp' https://irisbooks.jp/api https://irisbooks.jp?x=1\n" +
		"https://dev.irisbooks.jp https://beta.irisbooks.jp https://irisbooks.jp.example.org\n" +
		"[Sync](cli-reference.md#iris-sync) [Concepts](concepts.md)\n" +
		"[Schedule](book-format-reference.md#schedule--recording-the-table-instead-of-computing-it)\n" +
		"<!-- human-only:start -->Read the entire getting started guide first.<!-- human-only:end -->\n" +
		"<!-- maintainer note -->\n```yaml\nstatus: draft\n```\n"
	got, err := Render(input, "https://irisbooks.io")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"`https://irisbooks.io`", "'https://irisbooks.io'", "https://irisbooks.io/api", "https://irisbooks.io?x=1", "https://dev.irisbooks.jp", "https://beta.irisbooks.jp", "https://irisbooks.jp.example.org", "Sync (`iris docs cli-reference --section iris-sync`)", "Concepts (`iris docs concepts`)", "```yaml\nstatus: draft\n```"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "Read the entire") || strings.Contains(got, "<!--") {
		t.Fatal("human navigation or maintainer comments leaked", got)
	}
	if !strings.Contains(got, "`iris docs book-format-reference --section schedule-recording-the-table-instead-of-computing-it`") {
		t.Fatal("web anchor was not normalized to the runtime section ID", got)
	}
}

func TestRenderRejectsIncompleteAudienceBlocks(t *testing.T) {
	for _, input := range []string{"<!-- human-only:start -->text", "text<!-- human-only:end -->", "<!-- human-only:start --><!-- human-only:start -->text<!-- human-only:end -->"} {
		if _, err := Render(input, "https://irisbooks.io"); err == nil {
			t.Fatal("incomplete audience block accepted")
		}
	}
}

// Agent-only text is the inverse of human-only: kept for agents, its markers
// dropped. The web feed links chapters to the published pages.
func TestRenderKeepsAgentOnlyAndWebLinksPages(t *testing.T) {
	input := "# Guide\n\n<!-- agent-only:start -->\nAsk before installing.\n<!-- agent-only:end -->\n\n" +
		"<!-- human-only:start -->Read the whole guide.<!-- human-only:end -->\n" +
		"[Sync](cli-reference.md#iris-sync) [Home](index.md) [Docs](https://irisbooks.jp/docs/)\n"
	offline, err := Render(input, "https://irisbooks.io")
	if err != nil {
		t.Fatal(err)
	}
	web, err := RenderWeb(input, "https://irisbooks.io")
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range []string{offline, web} {
		if !strings.Contains(got, "Ask before installing.") || strings.Contains(got, "Read the whole") || strings.Contains(got, "<!--") {
			t.Errorf("audience blocks rendered wrongly:\n%s", got)
		}
	}
	for _, want := range []string{"[Sync](https://irisbooks.io/docs/en/cli-reference/#iris-sync)", "[Home](https://irisbooks.io/docs/en/)", "[Docs](https://irisbooks.io/docs/)"} {
		if !strings.Contains(web, want) {
			t.Errorf("web render missing %q:\n%s", want, web)
		}
	}
	for _, input := range []string{
		"<!-- agent-only:start -->text",
		"text<!-- agent-only:end -->",
		"<!-- agent-only:start --><!-- human-only:start -->x<!-- human-only:end --><!-- agent-only:end -->",
		"<!-- agent-only:begin -->text",
	} {
		if _, err := RenderWeb(input, "https://irisbooks.io"); err == nil {
			t.Errorf("accepted malformed audience blocks: %s", input)
		}
	}
}

// Region rules live in the packages' own docs in the overlays repository,
// which the manual links with overlay: targets. Offline, the bare target also
// names the bundled package list.
func TestRenderOverlayLinks(t *testing.T) {
	input := "[Packages](overlay:) [Balance](overlay:journal-balance) [Tax](overlay:xx-tax) [Guide](overlay:region/xx)\n"
	const repo = "https://github.com/irisbooks/overlays/blob/main/"
	got, err := Render(input, "https://irisbooks.io")
	if err != nil {
		t.Fatal(err)
	}
	if want := "[Packages](" + repo + "README.md) (offline: `iris docs package-list`) [Balance](" + repo + "journal-balance/README.md) [Tax](" + repo + "XX/xx-tax/README.md) [Guide](" + repo + "XX/README.md)\n"; got != want {
		t.Errorf("Render:\n got %q\nwant %q", got, want)
	}
	web, err := RenderWeb(input, "https://irisbooks.io")
	if err != nil {
		t.Fatal(err)
	}
	if want := "[Packages](" + repo + "README.md) [Balance](" + repo + "journal-balance/README.md) [Tax](" + repo + "XX/xx-tax/README.md) [Guide](" + repo + "XX/README.md)\n"; web != want {
		t.Errorf("RenderWeb:\n got %q\nwant %q", web, want)
	}
	for target, want := range map[string]string{
		"":                "README.ja.md",
		"journal-balance": "journal-balance/README.ja.md",
		"jp-tax-filing":   "JP/jp-tax-filing/README.ja.md",
		"region/jp":       "JP/README.ja.md",
	} {
		if got := OverlayURL("ja", target); got != repo+want {
			t.Errorf("OverlayURL(ja, %q) = %s", target, got)
		}
	}
}
