package main

import "testing"

// A driver that is there without its program is not among those to install: its
// program is.
func TestNoContainerDriverFits(t *testing.T) {
	c := &driverChoice{guest: statedGuest("container:linux/arm64"),
		guestSource: sourceGuestFlag, candidates: []driverCandidate{
			{Name: "finch", State: candidatePassedOver, Reason: "not installed"},
			{Name: "podman", Path: "/x/warden-driver-podman", State: candidatePassedOver,
				Reason: "podman is not on PATH", install: "podman (see https://example.com/get)"},
			{Name: "docker", State: candidatePassedOver, Reason: "not installed"},
		}}
	wantFixable(t, c.explain(errNoneFits, sourceGuestFlag),
		"no driver fits container:linux/arm64 (--guest):\n  finch: not installed\n  "+
			"podman: podman is not on PATH\n  docker: not installed",
		"install the driver of the runtime you have: warden-driver-finch or "+
			"warden-driver-docker ("+runtimeDriversURL+"), or podman (see "+
			"https://example.com/get), ask for another guest with --guest, or name a driver "+
			"with --driver")
}
