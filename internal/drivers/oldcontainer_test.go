package drivers

import (
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// A driver that is there without its program is not among those to install: its
// program is.
func TestNoContainerDriverFits(t *testing.T) {
	c := &Choice{Guest: config.StatedGuest("container:linux/arm64"),
		GuestSource: config.SourceGuestFlag, Candidates: []Candidate{
			{Name: "finch", State: CandidatePassedOver, Reason: "not installed"},
			{Name: "podman", Path: "/x/warden-driver-podman", State: CandidatePassedOver,
				Reason: "podman is not on PATH", install: "podman (see https://example.com/get)"},
			{Name: "docker", State: CandidatePassedOver, Reason: "not installed"},
		}}
	wardentest.WantFixable(t, c.Explain(ErrNoneFits, config.SourceGuestFlag),
		"no driver fits container:linux/arm64 (--guest):\n  finch: not installed\n  "+
			"podman: podman is not on PATH\n  docker: not installed",
		"install the driver of the runtime you have: warden-driver-finch or "+
			"warden-driver-docker ("+config.RuntimeDriversURL+"), or podman (see "+
			"https://example.com/get), ask for another guest with --guest, or name a driver "+
			"with --driver")
}
