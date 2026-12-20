package overlay

import (
	"testing"

	"github.com/irisbooks/iris/book"
)

// A settings form needs every declared book field with its guard evaluated
// against the config being edited, not just the first validation failure.
func TestBookSettingsEvaluatesGuardsAndEveryField(t *testing.T) {
	o, err := EmbeddedVersion("jp-tax-classification@2026.10.1")
	if err != nil || o == nil {
		t.Fatal(o, err)
	}
	byPath := func(cfg book.Config) map[string]BookSetting {
		out := map[string]BookSetting{}
		for _, s := range o.BookSettings(cfg, nil) {
			out[s.Path] = s
		}
		return out
	}
	base := book.Config{Region: "JP", Currency: "JPY", Scale: 0}

	unset := byPath(base)
	if len(unset) != 5 || unset["book.consumption_tax"].Set || unset["book.consumption_tax.method"].Applies || unset["book.consumption_tax.status"].Problem != nil {
		t.Fatalf("an undetermined book has nothing to fix: %+v", unset)
	}

	taxable := base
	taxable.Extra = map[string]any{"consumption_tax": map[string]any{"status": "taxable", "method": "simplified"}}
	got := byPath(taxable)
	if !got["book.consumption_tax.status"].Set || got["book.consumption_tax.status"].Value != "taxable" || got["book.consumption_tax.status"].Problem != nil {
		t.Fatalf("%+v", got["book.consumption_tax.status"])
	}
	if !got["book.consumption_tax.business_class"].Applies {
		t.Fatal("business class applies under simplified taxation")
	}
	if accounting := got["book.consumption_tax.accounting"]; !accounting.Applies || accounting.Problem == nil {
		t.Fatalf("a required, applying, absent field reports its problem: %+v", accounting)
	}

	wrong := base
	wrong.Extra = map[string]any{"consumption_tax": map[string]any{"status": "maybe"}}
	if byPath(wrong)["book.consumption_tax.status"].Problem == nil {
		t.Fatal("a value outside the declared choices is a problem")
	}
}
