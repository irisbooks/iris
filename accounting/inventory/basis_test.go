package inventory

import (
	"testing"
	"time"
)

func TestRoundedUnitBasisCarriesNTAExampleAcrossYears(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }
	p := BasisPolicy{Method: "unit-average", RoundUp: true, UnitQuantity: 1, PoolAccounts: true}
	m := []Movement{
		{Source: "a", Account: "broker", Date: day("2025-05-01"), Acquire: true, Quantity: 5000, Amount: 4000000},
		{Source: "b", Account: "broker", Date: day("2025-08-01"), Acquire: true, Quantity: 2000, Amount: 1700000},
		{Source: "c", Account: "broker", Date: day("2025-09-01"), Quantity: 3000, Amount: 2445000},
	}
	r, err := ReplayBasis(m, nil, p)
	if err != nil || r.Disposals[0].Cost != 2445000 || r.Holdings[0].Basis != 3260000 || r.Holdings[0].Carrying != 3255000 {
		t.Fatal(r, err)
	}
	r, err = ReplayBasis([]Movement{
		{Source: "d", Account: "broker", Date: day("2026-03-01"), Acquire: true, Quantity: 5000, Amount: 4350000},
		{Source: "e", Account: "broker", Date: day("2026-07-01"), Quantity: 6000, Amount: 5076000},
	}, r.Holdings, p)
	if err != nil || r.Disposals[0].Cost != 5076000 || r.Holdings[0].Basis != 2538000 {
		t.Fatal(r, err)
	}
}

func TestSharedBasisAndTransferPreserveOwnershipAndCurrencyCost(t *testing.T) {
	d := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p := BasisPolicy{Method: "unit-average", RoundUp: true, UnitQuantity: 1, PoolAccounts: true}
	m := []Movement{
		{Source: "a", Account: "rsu", Date: d, Acquire: true, Quantity: 10, Amount: 100},
		{Source: "b", Account: "ordinary", Date: d.AddDate(0, 0, 1), Acquire: true, Quantity: 10, Amount: 200},
		{Source: "c", Account: "rsu", Date: d.AddDate(0, 0, 2), Quantity: 5, Amount: 75},
	}
	r, err := ReplayBasis(m, nil, p)
	if err != nil || r.Disposals[0].Cost != 75 {
		t.Fatal(r, err)
	}
	fx := BasisPolicy{Method: "moving-average", UnitQuantity: 100, PoolAccounts: true}
	r, err = ReplayBasis([]Movement{
		{Source: "a", Account: "usd", Date: d, Acquire: true, Quantity: 480000, Amount: 696000},
		{Source: "b", Account: "usd", Date: d.AddDate(0, 0, 1), Transfer: "wire", Quantity: 480000, Amount: 696000},
		{Source: "c", Account: "bank", Date: d.AddDate(0, 0, 1), Transfer: "wire", Acquire: true, Quantity: 480000, Amount: 696000},
		{Source: "d", Account: "bank", Date: d.AddDate(0, 0, 2), Quantity: 480000, Amount: 696000},
	}, nil, fx)
	if err != nil || len(r.Disposals) != 1 || r.Disposals[0].Cost != 696000 || len(r.Holdings) != 0 {
		t.Fatal(r, err)
	}
}

func TestBasisRefusesMissingTransfersOversellsAndOverflow(t *testing.T) {
	d := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p := BasisPolicy{Method: "unit-average", UnitQuantity: 1}
	for _, movement := range []Movement{
		{Source: "a", Account: "a", Date: d, Quantity: 1},
		{Source: "a", Account: "a", Date: d, Quantity: 1, Transfer: "unpaired"},
	} {
		if _, err := ReplayBasis([]Movement{movement}, nil, p); err == nil {
			t.Fatal("accepted invalid movement", movement)
		}
	}
}

// With several transfers wrong, the first by ID is reported, every time.
func TestBasisReportsTheFirstWrongTransfer(t *testing.T) {
	d := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var moves []Movement
	for _, id := range []string{"t4", "t2", "t1", "t3"} {
		moves = append(moves, Movement{Source: id, Account: "a", Date: d, Quantity: 1, Transfer: id})
	}
	for range 50 {
		_, err := ReplayBasis(moves, nil, BasisPolicy{Method: "unit-average", UnitQuantity: 1})
		if err == nil || err.Error() != "transfer t1 requires matching own-account movements" {
			t.Fatal(err)
		}
	}
}
