package analytics

import (
	"strings"
	"testing"
	"time"
)

// B12: a reporting currency takes the same scales as a book's, 0 to 8.
func TestReportingCurrencyScale(t *testing.T) {
	at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := CompileAvailable(Input{Currency: "BTC", Scale: 8, GeneratedAt: at}); err != nil {
		t.Fatalf("scale 8: %v", err)
	}
	if _, err := CompileAvailable(Input{Currency: "BTC", Scale: 9, GeneratedAt: at}); err == nil || !strings.Contains(err.Error(), "scale") {
		t.Fatalf("scale 9: %v", err)
	}
}
