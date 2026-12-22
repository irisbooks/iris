package analytics

import (
	"reflect"
	"slices"
	"testing"
)

// The order a book's journals arrive in changes no row of the dataset (I4):
// the record fields of journal lines follow the journal paths, as the assets'
// do.
func TestCompileIgnoresJournalOrder(t *testing.T) {
	in := goldenInput()
	want, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	reversed := goldenInput()
	for i := range reversed.Books {
		slices.Reverse(reversed.Books[i].Journals)
	}
	got, err := Compile(reversed)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("reversing the journals changed the dataset:\nrecord fields %+v\nthen %+v", want.RecordFields, got.RecordFields)
	}
}
