package config

import (
	"testing"

	"github.com/buildwarden/buildwarden/internal/wardentest"
)

func TestMain(m *testing.M) {
	// No test reads this host's own certificates.
	ReadHostRoots = wardentest.HostRoots
	wardentest.RunTests(m)
}
