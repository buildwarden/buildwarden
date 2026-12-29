package config

import (
	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/buildlink"
)

// What warden knows of BuildWarden's own drivers before it has found one. Each
// comes from its own repository and is a driver like any other: this file is data,
// and beside it only a message about an old setting names a driver. What a driver
// can run is what it says of itself, and no code goes by its name.

// RuntimeDrivers are the drivers named for the container runtime each runs, in the
// preference list's order. They took the old container driver's place.
var RuntimeDrivers = []string{"finch", "podman", "docker"}

// RuntimeDriversURL is where they come from.
const RuntimeDriversURL = "https://github.com/buildwarden/buildwarden-driver-container"

// KnownDrivers are BuildWarden's drivers, in the order driver list prints them,
// before every other driver it finds.
var KnownDrivers = append(append([]string{}, RuntimeDrivers...), "qemu", "vz", "hyperv",
	"firecracker")

// DefaultPrefer is the preference list when none is configured. It is one list for
// every host: what a driver states does the work a list per host would.
var DefaultPrefer = append([]string{"vz", "hyperv", "firecracker", "qemu"},
	RuntimeDrivers...)

// ExampleDriver is the driver an example names, and ExampleRuntimeDriver one of
// RuntimeDrivers for an example that names a second.
const (
	ExampleDriver        = "qemu"
	ExampleRuntimeDriver = "podman"
)

// InstallHint is a driver, a guest it runs on a host, and the programs it needs there.
type InstallHint struct {
	Driver, Host, Guest string
	Needs               []string
}

// InstallHints are BuildWarden's drivers of virtual machines by what they run
// where, for the one message that names a driver to install without having read a
// registry. Nothing is selected by it.
var InstallHints = []InstallHint{
	{"vz", "darwin/arm64", "vm:darwin/arm64", nil},
	{"hyperv", "windows/amd64", "vm:windows/amd64", nil},
	{"firecracker", "linux/amd64", "vm:linux/amd64", []string{"firecracker"}},
	{"qemu", "darwin/arm64", "vm:linux/arm64", []string{"qemu-system-aarch64"}},
	{"qemu", "darwin/arm64", "vm:windows/arm64", []string{"qemu-system-aarch64"}},
	{"qemu", "linux/arm64", "vm:linux/arm64", []string{"qemu-system-aarch64"}},
	{"qemu", "linux/arm64", "vm:windows/arm64", []string{"qemu-system-aarch64"}},
	{"qemu", "linux/amd64", "vm:linux/amd64", []string{"qemu-system-x86_64"}},
	{"qemu", "linux/amd64", "vm:windows/amd64", []string{"qemu-system-x86_64"}},
}

// linkRanges are the fixed ranges that BuildWarden's drivers use, each stated in
// its driver's repository; a build link must be disjoint from all of them. The
// Hyper-V NAT is not one: it is read back from the host, and the hyperv
// driver checks the link against it at build start and in doctor.
var linkRanges = []buildlink.Range{
	{Name: "the container driver's network", CIDR: driver.ContainerBaseCIDR},
	{Name: "the firecracker driver's upstream range", CIDR: "100.64.88.0/22"},
	{Name: "qemu's user-mode network", CIDR: "10.0.2.0/24"},
}

// OldKeyNames are the old names of config keys that version 1 of the driver
// contract lists, by driver, each with its key (DRV-C11).
var OldKeyNames = map[string]map[string]string{
	"container": {"runtime.cli": "driver.container.cli",
		"runtime.relay_image": "driver.container.relay_image"},
	"qemu": {"vm.image_refresh_after": "driver.image_refresh_after",
		"vm.image_min_grace": "driver.image_min_grace"},
	"hyperv": {"vm.image_refresh_after": "driver.image_refresh_after",
		"vm.image_min_grace":      "driver.image_min_grace",
		"vm.network":              "driver.hyperv.network",
		"vm.windows_image":        "driver.hyperv.windows_image",
		"vm.windows_image_update": "driver.hyperv.windows_image_update"},
}
