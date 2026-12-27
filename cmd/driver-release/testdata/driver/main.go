// Command driver is the driver the tests release: one file of several names,
// which takes its own from its file name, as the container driver's does.
package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
)

var version = "dev"

func main() {
	program := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	name := strings.TrimPrefix(program, "warden-driver-")
	drivercmd.Main(&drivercmd.Driver{
		Describe: drivercmd.Describe{Name: name, Version: version,
			Guests:       []string{"container:linux/" + runtime.GOARCH},
			External:     &drivercmd.External{Executables: []string{name}},
			Capabilities: drivercmd.Capabilities{Keep: "none", Containerfile: "ignore"}},
		Run: func(context.Context, *driver.Start, driver.Host) ([]string, error) {
			return nil, nil
		},
		Reap: func(context.Context, *drivercmd.ReapRequest) (int, error) { return 0, nil }})
}
