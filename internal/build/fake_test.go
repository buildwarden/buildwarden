package build

import (
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/drivers"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// guestKinds are the two kinds of guest a driver's guests are of.
var guestKinds = []string{config.KindContainer, config.KindVM}

// fakeSel is the fake, selected for a build of its first guest, of kind.
func fakeSel(t *testing.T, kind string) *drivers.Selected {
	t.Helper()
	var cfg config.Config
	cfg.Runtime.Driver, cfg.Runtime.DriverSource = wardentest.UseFake(t, kind), config.SourceFlag
	c, err := new(drivers.Chooser).SelectForBuild(&cfg, drivers.ReachInstalled)
	if err != nil {
		t.Fatal(err)
	}
	return c.Driver
}

// describedTest is the test driver, described, with the clock after.
func describedTest(t *testing.T, after func(time.Duration) <-chan time.Time) *drivers.Exec {
	t.Helper()
	clock := time.After // describe's own time limit is not the clock's
	d, err := drivers.Describe(&drivers.Found{Name: "tst", Path: wardentest.DriverPath,
		Found: drivers.FoundByPath, Source: config.SourceFlag},
		func(d time.Duration) <-chan time.Time { return clock(d) })
	if err != nil {
		t.Fatal(err)
	}
	clock = after
	return d
}
