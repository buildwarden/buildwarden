package main

import (
	"os"
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

func TestMain(m *testing.M) {
	// Before anything else, so that a test's child process that runs as
	// warden has it too: no test reads this host's own certificates.
	config.ReadHostRoots = wardentest.HostRoots
	wardentest.ClearLine = func() {
		// No command line has been scanned: the driver's flags are none.
		driverFlags = newScan()
		flagDriver, flagConfig, flagBuild.TempDir = "", "", ""
		rootCmd.PersistentFlags().Lookup("config").Changed = false
	}
	wardentest.OnConfigFlag = func(path string) { // as cobra records a flag that was given
		if err := rootCmd.PersistentFlags().Set("config", path); err != nil {
			panic(err)
		}
	}
	if os.Getenv(wardentest.EnvAsWarden) != "" {
		main()
		os.Exit(0)
	}
	wardentest.RunTests(m)
}
