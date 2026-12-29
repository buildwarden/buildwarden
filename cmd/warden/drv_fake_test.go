package main

import "testing"

// fakeSel is the fake, selected for a build of its first guest, of kind.
func fakeSel(t *testing.T, kind string) *selectedDriver {
	t.Helper()
	sd, err := findNamed(&Config{}, selection{value: useFake(t, kind), source: sourceFlag})
	if err != nil {
		t.Fatal(err)
	}
	sd.guest = statedGuest(sd.statement().guests[0])
	return sd
}
