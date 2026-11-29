package container

import (
	"strings"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
)

// Settings are the container driver's flags and keys
// (specs/driver-contract/v1.md, Configuration): the runtime and the relay
// image, each under its key in [driver.container] and its old name in
// [runtime], read until 1.0, with the two variables that set them; and
// whether a build starts a stopped finch VM, a key alone: a Bool flag in
// the kit can only turn a value on, and the override that matters is
// false, and the contract allows the driver no new variable (DRV-C9).
var Settings = []drivercmd.Setting{
	{Name: "runtime", Type: drivercmd.String, Flag: "runtime",
		Key: "driver.container.cli", Aliases: []string{"runtime.cli"},
		Env: "WARDEN_CTR_CLI", Commands: drivercmd.EveryCommand,
		Usage: "container runtime (finch, podman, docker)"},
	{Name: "relay-image", Type: drivercmd.String,
		Key:     "driver.container.relay_image",
		Aliases: []string{"runtime.relay_image"}, Env: "WARDEN_IMAGE",
		Commands: []string{drivercmd.CmdRun, drivercmd.CmdDoctor},
		Usage:    "relay image reference, or dev to build it from source"},
	{Name: "start-finch-vm", Type: drivercmd.Bool,
		Key:      "driver.container.start_finch_vm",
		Commands: []string{drivercmd.CmdRun, drivercmd.CmdDoctor},
		Usage:    "start a stopped finch VM for a build (default true)"},
}

// startFinchVM is whether a build starts finch's VM when it is stopped:
// [driver.container] start_finch_vm when set, used exclusively, else true
// (GLOBAL-10). where words its source for the messages: "the default", or
// "in <file>", the only level that sets it.
func startFinchVM(set driver.Settings) (start bool, where string) {
	v, ok := set.Bool("start-finch-vm")
	if !ok {
		return true, "the default"
	}
	return v, "in " + fileOf(set.Source("start-finch-vm"))
}

// fileOf is the file of a source the kit gives for a key read from one,
// "<file> [table] key".
func fileOf(source string) string {
	if i := strings.LastIndex(source, " ["); i >= 0 {
		return source[:i]
	}
	return source
}
