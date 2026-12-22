package pricestore

import (
	"testing"
	"time"

	"github.com/irisbooks/iris/money"
)

func fact(value, revision int64) Observation {
	return Observation{Unit: "BTC", Currency: "JPY", Date: "2026-10-07", Price: money.NewDecimal(value, 6), Source: "manual", Origin: OriginServer, Revision: revision, RecordedAt: time.Now()}
}
func edit(value, base int64, id string) Observation {
	o := fact(value, 0)
	o.Origin, o.BaseRevision, o.EditID = OriginLocal, base, id
	return o
}
func TestReconcileSameFactConvergesIgnoringClocks(t *testing.T) {
	local := edit(200, 42, "a")
	local.RecordedAt = time.Now().Add(100 * time.Hour)
	remote := fact(200, 43)
	c := foldCells([]Observation{fact(100, 42), local, remote})[local.key()]
	if c.pending != nil || c.effective().Revision != 43 {
		t.Fatalf("did not converge: %+v", c)
	}
}
func TestReconcileSourceOnlyChangeConflicts(t *testing.T) {
	local := edit(100, 42, "a")
	local.Source = "local-source"
	remote := fact(100, 43)
	remote.Source = "server-source"
	c := foldCells([]Observation{fact(100, 42), local, remote})[local.key()]
	if !c.conflicted() || c.effective().Source != "server-source" {
		t.Fatalf("lost provenance conflict: %+v", c)
	}
}
func TestReconcileLocalCorrectionAndServerCorrectionConflict(t *testing.T) {
	local := edit(120, 42, "a")
	c := foldCells([]Observation{fact(100, 42), local, fact(110, 43)})[local.key()]
	if !c.conflicted() || c.pending.Price != money.NewDecimal(120, 6) || c.effective().Price != money.NewDecimal(110, 6) {
		t.Fatalf("lost candidate or report fallback: %+v", c)
	}
}
func TestReconcileAckPreservesAndRebasesNewerLocalCapture(t *testing.T) {
	first := edit(110, 42, "first")
	next := edit(120, 42, "next")
	next.ParentEditID = first.EditID
	ack := fact(110, 43)
	ack.AckEditID = first.EditID
	c := foldCells([]Observation{fact(100, 42), first, next, ack})[first.key()]
	if c.pending == nil || c.pending.EditID != "next" || c.pending.BaseRevision != 43 || c.conflicted() {
		t.Fatalf("ack swallowed newer capture: %+v", c)
	}
	// A separate remote correction must still conflict with that capture.
	c = foldCells([]Observation{fact(100, 42), first, next, fact(130, 44), ack})[first.key()]
	if !c.conflicted() || c.effective().Price != money.NewDecimal(130, 6) {
		t.Fatalf("stale ack overwrote remote correction: %+v", c)
	}
}
func TestReconcileAppendOrderWinsOverDeviceClock(t *testing.T) {
	first, next := edit(110, 0, "first"), edit(120, 0, "next")
	first.RecordedAt = time.Now().Add(100 * time.Hour)
	c := foldCells([]Observation{first, next})[first.key()]
	if c.pending.Price != money.NewDecimal(120, 6) {
		t.Fatal("device clock chose the older local edit")
	}
}
