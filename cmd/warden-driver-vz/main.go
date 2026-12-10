// Command warden-driver-vz is the vz driver
// (specs/driver-contract/v1.md): warden runs it to build in a macOS VM on
// Apple's Virtualization.framework. It is the process that holds the
// virtualization entitlement: on an Apple Silicon Mac it is built with cgo
// and signed (make build), and warden itself needs neither.
package main

import (
	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
	"github.com/buildwarden/buildwarden/driver/vz"
)

func main() {
	// The layer stamp of a prepared image carries the driver's version.
	driver.WardenVersion = vz.Version
	drivercmd.Main(vz.Command())
}
