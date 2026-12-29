package main

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// The scan finds the driver before the parse, with three lines in
// particular: the ext form, a --driver read as another flag's value, and
// one after "--" (the design's Configuration, steps 1 and 4).
func TestScanAndParseAgree(t *testing.T) {
	t.Run("the ext form", func(t *testing.T) {
		name, rest, ok := extCommand([]string{"nomad", "job", "run", "--driver",
			"docker"}, isCommand)
		if ok && (name != "nomad" || !slices.Equal(rest, []string{"job", "run",
			"--driver", "docker"})) {
			t.Errorf("ext form = %q %q", name, rest)
		}
		if v, found := scanValue([]string{"build", "./ctx", "--", "--driver", "x"},
			"driver"); found {
			t.Errorf("the scan read --driver %q after --", v)
		}
	})
	t.Run("--driver read as the value of --greeting", func(t *testing.T) {
		inConfigFiles(t, "")
		useFake(t, kindVM)
		_, err := runWarden(t, "build", "--greeting", "--driver", "fake")
		wantFixable(t, err, "--driver was read as the value of --greeting",
			"give --greeting its value, or write --greeting=<value>")
	})
	t.Run("--config read as the value of --greeting", func(t *testing.T) {
		inConfigFiles(t, "")
		useFake(t, kindVM)
		cfg := write(t, t.TempDir(), "x.toml", "[runtime]\ndriver = \"fake\"\n")
		_, err := runWarden(t, "build", "--greeting", "--config", cfg)
		wantFixable(t, err, "--config was read as the value of --greeting",
			"give --greeting its value, or write --greeting=<value>")
	})
	t.Run("the driver selected from the file --config names", func(t *testing.T) {
		inConfigFiles(t, "")
		useFake(t, kindVM)
		cfg := write(t, t.TempDir(), "x.toml", "[runtime]\ndriver = \"fake\"\n")
		if _, err := runWarden(t, "build", "--config", cfg, "--greeting=a",
			"--help"); err != nil {
			t.Fatal(err)
		}
		if got := driverFlags.argsFor("run"); !slices.Equal(got,
			[]string{"--greeting=a"}) {
			t.Errorf("args = %q", got)
		}
	})
}

// DRV-62, DRV-63: a flag with a value is sent once per occurrence as
// --name=value, in the order typed and in either spelling, its bytes
// unchanged; a switch is settled by warden, the last value winning, and sent
// as --name only when it is on. A flag declared for every command the driver
// lists is accepted before the subcommand's name.
func TestDriverArgs(t *testing.T) {
	for _, tc := range []struct {
		line []string
		cmd  string
		want []string
	}{
		{[]string{"build", "--greeting", "hi", "--greeting=", "--help"}, "run",
			[]string{"--greeting=hi", "--greeting="}},
		{[]string{"--greeting", "hi", "build", "--help"}, "run",
			[]string{"--greeting=hi"}},
		{[]string{"image", "prepare", "--greeting", "good day", "--help"}, "image-prepare",
			[]string{"--greeting=good day"}},
		{[]string{"build", "--shout", "--greeting", "hi", "--help"}, "run",
			[]string{"--greeting=hi", "--shout"}},
		{[]string{"build", "--shout", "--shout=false", "--help"}, "run", []string{}},
	} {
		inConfigFiles(t, "")
		// The lines name no driver: the scan has to find it elsewhere than in them.
		t.Setenv(sourceEnv, useFake(t, kindContainer))
		if _, err := runWarden(t, tc.line...); err != nil {
			t.Fatalf("%q: %v", tc.line, err)
		}
		if got := driverFlags.argsFor(tc.cmd); !slices.Equal(got, tc.want) {
			t.Errorf("%q: args %q, want %q", tc.line, got, tc.want)
		}
	}
}

// Behaviour 1: help shows the selected driver's flags in a section of its
// own, and never fails for the driver's sake.
func TestHelpShowsTheDriversFlags(t *testing.T) {
	inConfigFiles(t, "")
	useFake(t, kindVM)
	out, err := runWarden(t, "build", "--driver", "fake", "--help")
	if err != nil || !strings.Contains(out, "Flags of driver \"fake\":") ||
		!strings.Contains(out, "--greeting") {
		t.Errorf("help with the fake: %v\n%s", err, out)
	}
	inConfigFiles(t, "")
	t.Setenv("PATH", t.TempDir())
	out, err = runWarden(t, "build", "--driver", "nomad", "--help")
	if err != nil || !strings.HasSuffix(strings.TrimSpace(out),
		"Flags of the driver: not shown: nomad is not installed") {
		t.Errorf("help with a driver that is not found: %v\n%s", err, out)
	}
}

// a27 (6): warden's own keys are read in any letter case. A driver's are not, and
// the driver refuses them (driver/drivercmd's TestResolveRefusesAnotherCase).
func TestWardensOwnKeysInAnyCase(t *testing.T) {
	inConfigFiles(t, "[Runtime]\ndriver = \"docker\"\n"+
		"[BUILD]\nteardown_timeout = \"90s\"\n")
	cfg, err := resolveConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Runtime.Driver != "docker" || cfg.Build.teardown() != 90*time.Second {
		t.Errorf("driver %q, teardown %v; want docker and 90s", cfg.Runtime.Driver,
			cfg.Build.teardown())
	}
}
