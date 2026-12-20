package book

import (
	"fmt"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/jsonx"
)

const extraNumberFixture = `meta:
  original: &numbers
    tiny: 1e-400
    huge: 1e400
    wide: 123456789012345678901234567890
    quoted: "1e400"
    ordinary: 1.25
    integer: 42
  alias: *numbers
  override: {<<: *numbers, tiny: 2.5}
`

// plainExtraNumberFixture carries the same numbers without anchors: config and
// asset sources refuse aliases and merge keys.
const plainExtraNumberFixture = `meta:
  original:
    tiny: 1e-400
    huge: 1e400
    wide: 123456789012345678901234567890
    quoted: "1e400"
    ordinary: 1.25
    integer: 42
  override: {tiny: 2.5}
`

func checkExtraNumbers(t *testing.T, extra map[string]any) {
	t.Helper()
	raw, err := EncodeExtraJSON(extra)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"tiny":1e-400`, `"huge":1e400`, `"wide":123456789012345678901234567890`, `"quoted":"1e400"`, `"ordinary":1.25`, `"integer":42`, `"tiny":2.5`} {
		if !strings.Contains(string(raw), want) {
			t.Fatal("source number/merge/string changed", want, string(raw))
		}
	}
	meta := extra["meta"].(map[string]any)
	original := meta["original"].(map[string]any)
	if original["ordinary"] != float64(1.25) || original["integer"] != int(42) || original["quoted"] != "1e400" {
		t.Fatal("ordinary extension types changed", original)
	}
}

func TestExceptionalExtraNumbersSurviveConfigAssetJournalAndYAMLRoundTrip(t *testing.T) {
	cfg, err := ParseConfigBytes([]byte("currency: JPY\n" + plainExtraNumberFixture))
	if err != nil {
		t.Fatal(err)
	}
	checkExtraNumbers(t, cfg.Extra)
	raw, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err = ParseConfigBytes(raw)
	if err != nil {
		t.Fatal("config round trip", err, string(raw))
	}
	checkExtraNumbers(t, cfg.Extra)

	a, err := ParseAssetBytes("assets/test.md", []byte("---\nname: Test\nacquisition_date: 2026-10-24\nacquisition_cost: 1\nmethod: expensed\n"+plainExtraNumberFixture+"---\n"), 0)
	if err != nil {
		t.Fatal(err)
	}
	checkExtraNumbers(t, a.Extra)
	raw, err = SerializeAsset(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	a, err = ParseAssetBytes("assets/test.md", raw, 0)
	if err != nil {
		t.Fatal("asset round trip", err, string(raw))
	}
	checkExtraNumbers(t, a.Extra)

	lineExtra := "  " + strings.ReplaceAll(strings.TrimSuffix(plainExtraNumberFixture, "\n"), "\n", "\n  ") + "\n"
	j, err := ParseJournalBytes("journals/test.md", []byte("---\ndate: 2026-10-24\nstatus: draft\nlines:\n- account: Assets:Cash\n  debit: 1\n"+lineExtra+"- {account: Income:Test, credit: 1}\n---\n"), 0, Units{})
	if err != nil {
		t.Fatal(err)
	}
	checkExtraNumbers(t, j.Lines[0].Extra)
	raw, err = SerializeJournal(j, 0, Units{})
	if err != nil {
		t.Fatal(err)
	}
	j, err = ParseJournalBytes("journals/test.md", raw, 0, Units{})
	if err != nil {
		t.Fatal("journal round trip", err, string(raw))
	}
	checkExtraNumbers(t, j.Lines[0].Extra)
}

func TestConfigAssetAndJournalRefuseYAMLAliasesAndMerges(t *testing.T) {
	for name, fixture := range map[string]string{
		"alias": extraNumberFixture,
		"merge": "base: &base {a: 1}\nmeta: {<<: *base}\n",
	} {
		if _, err := ParseConfigBytes([]byte("currency: JPY\n" + fixture)); err == nil {
			t.Fatal("config accepted", name)
		}
		if _, err := ParseAssetBytes("assets/test.md", []byte("---\nname: Test\nacquisition_date: 2026-10-24\nacquisition_cost: 1\nmethod: expensed\n"+fixture+"---\n"), 0); err == nil {
			t.Fatal("asset accepted", name)
		}
		if _, err := ParseJournalBytes("journals/test.md", []byte("---\ndate: 2026-10-24\nstatus: draft\n"+fixture+"lines:\n- {account: Assets:Cash, debit: 1}\n- {account: Income:Test, credit: 1}\n---\n"), 0, Units{}); err == nil {
			t.Fatal("journal accepted", name)
		}
	}
}

// One anchored scalar referenced thousands of times must not be re-scanned
// per reference; journals refuse aliases before any struct decode.
func TestJournalRefusesAliasAmplification(t *testing.T) {
	var b strings.Builder
	b.WriteString("---\ndate: 2026-10-24\nstatus: draft\npad: &S " + strings.Repeat("1", 256<<10) + "\nlines:\n")
	for i := 0; i < 4; i++ {
		b.WriteString("- {account: Assets:Cash, debit: 1")
		for k := 0; k < 200; k++ {
			fmt.Fprintf(&b, ", k%d: *S", k)
		}
		b.WriteString("}\n")
	}
	b.WriteString("---\n")
	if _, err := ParseJournalBytes("journals/test.md", []byte(b.String()), 0, Units{}); err == nil || !strings.Contains(err.Error(), "YAML aliases") {
		t.Fatal("amplified journal accepted", err)
	}
}

func TestPreserveExtraNumbersChargesAliasedScalarBytes(t *testing.T) {
	var src strings.Builder
	src.WriteString("pad: &S " + strings.Repeat("1", 64<<10) + "\n")
	for k := 0; k < 64; k++ {
		fmt.Fprintf(&src, "k%d: *S\n", k)
	}
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(src.String()), &node); err != nil {
		t.Fatal(err)
	}
	var extra map[string]any
	if err := node.Decode(&extra); err != nil {
		t.Fatal(err)
	}
	if err := preserveExtraNumbers(extra, node.Content[0]); err == nil {
		t.Fatal("aliased scalar scanned without a byte bound")
	}
}

func TestExtraNumberCannotMarshalNonNumericJSON(t *testing.T) {
	for _, value := range []ExtraNumber{"true", "null", `"1"`, "NaN", "1e400,\"extra\":1"} {
		if _, err := jsonx.Marshal(value); err == nil {
			t.Fatal("non-number became raw JSON", value)
		}
		if _, err := yaml.Marshal(value); err == nil {
			t.Fatal("non-number became YAML", value)
		}
	}
}

// yaml.v3 writes a whole float as `1`, which reads back as an int: a value
// would change type, and in a map with an int key 1 as well, the rewritten
// keys would collide and the file would no longer read.
func TestWholeExtraFloatsReadBackAsFloats(t *testing.T) {
	source := []byte("---\nschema_version: 1\ndate: 2026-01-01\nstatus: posted\nlines:\n  - {account: Assets:Cash, debit: 1}\n  - {account: Income:Sales, credit: 1}\nmeta:\n  ratio: 1.0\n  keys: {0: int, 0.0: float, 1e3: big}\n---\n")
	j, err := ParseJournalBytes("journals/2026-01/x.md", source, 0, Units{})
	if err != nil {
		t.Fatal(err)
	}
	written, err := SerializeJournal(j, 0, Units{})
	if err != nil {
		t.Fatal(err)
	}
	again, err := ParseJournalBytes("journals/2026-01/x.md", written, 0, Units{})
	if err != nil {
		t.Fatalf("the rewritten journal doesn't read: %v\n%s", err, written)
	}
	meta := again.Extra["meta"].(map[string]any)
	keys := meta["keys"].(map[any]any)
	if meta["ratio"] != float64(1) || keys[0] != "int" || keys[float64(0)] != "float" || keys[float64(1000)] != "big" {
		t.Fatalf("types changed through a write: %#v\n%s", meta, written)
	}
}
