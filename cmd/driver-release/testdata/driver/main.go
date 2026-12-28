// Command driver is the driver the tests release: one file of several names,
// which takes its own from its file name, as the container driver's does.
package main

import (
	"context"
	"runtime"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
)

var version = "dev"

func main() {
	drivercmd.MainOf([]string{"finch", "podman", "docker"}, driverOf)
}

func driverOf(name string) *drivercmd.Driver {
	return &drivercmd.Driver{
		Describe: drivercmd.Describe{Name: name, Version: version,
			Guests:       []string{"container:linux/" + runtime.GOARCH},
			External:     &drivercmd.External{Executables: []string{name}},
			Capabilities: drivercmd.Capabilities{Keep: "none"}},
		Run: func(context.Context, *driver.Start, driver.Host) ([]string, error) {
			return nil, nil
		},
		Reap: func(context.Context, *drivercmd.ReapRequest) (int, error) { return 0, nil }}
}
