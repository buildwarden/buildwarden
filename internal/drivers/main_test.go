package drivers

import (
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

func TestMain(m *testing.M) {
	// No test reads this host's own certificates.
	config.ReadHostRoots = wardentest.HostRoots
	wardentest.RunTests(m)
}
