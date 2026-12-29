package drivers

import (
	"errors"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/config"
)

func TestInputErrorsAreFixable(t *testing.T) {
	for name, err := range map[string]error{
		"driver":  CheckName("kvm-x"),
		"capture": config.ValidateCapture("everything"),
		"guest": namedChoice(fakeSel(t, config.KindVM)).RequireFit(
			&config.Config{Runtime: config.RuntimeSettings{Guest: "plan9"}}, ThisHost()),
	} {
		var fe *driver.FixableError
		if !errors.As(err, &fe) {
			t.Errorf("%s: %v is not a FixableError", name, err)
		}
	}
}

// namedChoice is the choice of the driver sd, named.
func namedChoice(sd *Selected) *Choice {
	return &Choice{Named: true, DriverSource: config.SourceFlag,
		Candidates: []Candidate{{Name: sd.Name(), State: CandidateSelected}}, Driver: sd}
}
