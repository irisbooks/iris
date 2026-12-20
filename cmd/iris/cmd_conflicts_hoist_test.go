package main

import (
	"reflect"
	"testing"
)

func TestHoistFlags(t *testing.T) {
	vf := map[string]bool{"keep": true}
	cases := []struct {
		in, want []string
	}{
		{[]string{"a.md", "--keep", "cloud"}, []string{"--keep", "cloud", "a.md"}},
		{[]string{"--keep", "cloud", "a.md"}, []string{"--keep", "cloud", "a.md"}},
		{[]string{"a.md", "--keep=mine"}, []string{"--keep=mine", "a.md"}},
		{[]string{"a.md", "b/", "--keep", "cloud"}, []string{"--keep", "cloud", "a.md", "b/"}},
		{[]string{"a.md"}, []string{"a.md"}},
	}
	for _, c := range cases {
		if got := hoistFlags(c.in, vf); !reflect.DeepEqual(got, c.want) {
			t.Errorf("hoistFlags(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}
