package main

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	// Before anything else, so that a test's child process that runs as
	// warden has it too: no test reads this host's own certificates.
	readHostRoots = testHostRoots
	clearLine = func() {
		// No command line has been scanned: the driver's flags are none.
		driverFlags = newScan()
		flagDriver, flagConfig, flagBuild.tempDir = "", "", ""
		rootCmd.PersistentFlags().Lookup("config").Changed = false
	}
	onConfigFlag = func(path string) { // as cobra records a flag that was given
		if err := rootCmd.PersistentFlags().Set("config", path); err != nil {
			panic(err)
		}
	}
	if os.Getenv(envTestAsWarden) != "" {
		main()
		os.Exit(0)
	}
	runTests(m)
}
