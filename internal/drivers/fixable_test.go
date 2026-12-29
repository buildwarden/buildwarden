package main

import (
	"errors"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
)

func TestInputErrorsAreFixable(t *testing.T) {
	for name, err := range map[string]error{
		"driver":  checkDriverName("kvm-x"),
		"capture": validateCapture("everything"),
		"guest": namedChoice(fakeSel(t, kindVM)).requireFit(
			&Config{Runtime: RuntimeConfig{Guest: "plan9"}}, thisHost()),
	} {
		var fe *driver.FixableError
		if !errors.As(err, &fe) {
			t.Errorf("%s: %v is not a FixableError", name, err)
		}
	}
}

// namedChoice is the choice of the driver sd, named.
func namedChoice(sd *selectedDriver) *driverChoice {
	return &driverChoice{named: true, driverSource: sourceFlag,
		candidates: []driverCandidate{{Name: sd.name(), State: candidateSelected}}, sd: sd}
}
