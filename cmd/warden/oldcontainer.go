package main

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
)

// The container driver became three, one for each runtime it could run. The
// name container stays with the old copy of it, built from this repository and
// put beside warden, until that copy is removed (K3b). It reads the settings
// it always has. The three read none of them, and by the contract a driver
// ignores every table but its own (DRV-C5), so that a setting of the old copy
// would be passed over in silence: warden refuses it instead, with what to
// write.

// oldContainer is the name of the old copy.
const oldContainer = "container"

// runtimeDrivers are the drivers that took its place, each named for the
// container runtime it runs, in the preference list's order.
var runtimeDrivers = []string{"finch", "podman", "docker"}

// runtimeDriversURL is where they come from.
const runtimeDriversURL = "https://github.com/buildwarden/buildwarden-driver-container"

// The variable and the flag that name the old copy's runtime.
const (
	envOldRuntime  = "WARDEN_CTR_CLI"
	oldRuntimeFlag = "runtime"
)

// checkOldSettings refuses the old copy's settings for one of the three
// drivers, naming each that is set and what to write in its place. It does so
// even where the new key is set too: one rule is easier to follow than which of
// the two wins. An empty variable is not set, and a key that is written is.
func checkOldSettings(cfg *Config, name string) error {
	if !slices.Contains(runtimeDrivers, name) {
		return nil
	}
	var lines []string
	if v := os.Getenv(envOldRuntime); v != "" {
		lines = append(lines, envOldRuntime+": unset it, and "+nameTheRuntime(v))
	}
	for _, table := range []string{"driver." + oldContainer, "runtime", "driver." + name} {
		for _, key := range []string{"cli", "relay_image", "start_finch_vm",
			"relay_source", "relay_shapes", "relay_verify"} {
			v, set := cfg.key(table, key)
			// In its own table a driver reads the keys that kept their names, and
			// [runtime] was the old name of the first two alone.
			own := table == "driver."+name
			if !set || own && strings.HasPrefix(key, "relay_") ||
				table == "runtime" && key != "cli" && key != "relay_image" {
				continue
			}
			lines = append(lines, fmt.Sprintf("[%s] %s in %s: %s", table, key,
				driver.EscapeOutside(cfg.File), oldKeyFix(name, key, v)))
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return driver.Fixable("change each as its line says, or run the old copy with "+
		"--driver "+oldContainer,
		"%s does not read the settings of the old container driver:\n  %s", name,
		strings.Join(lines, "\n  "))
}

// oldKeyFix is what to do with key, a key of the old copy's that holds v, for a
// build of the driver name.
func oldKeyFix(name, key string, v any) string {
	switch key {
	case "cli":
		return "remove it, and " + nameTheRuntime(v)
	case "start_finch_vm": // finch alone has a VM a build starts
		return "write it as [driver.finch] start_vm"
	}
	return "write it as [driver." + name + "] " + key
}

// nameTheRuntime is the fix for a setting that named the runtime v.
func nameTheRuntime(v any) string {
	return "name the runtime as the driver, as --driver " + runtimeNamed(v)
}

// runtimeNamed is v when it is one of the three runtimes, and otherwise all of
// them: no other value is repeated, as a repository's file may hold anything.
func runtimeNamed(v any) string {
	if i := slices.IndexFunc(runtimeDrivers, func(n string) bool { return v == n }); i >= 0 {
		return runtimeDrivers[i]
	}
	return driver.OrList(runtimeDrivers)
}

// key is what the config file holds at key of the dotted table, as it is
// spelt there, for a key that is not warden's to read.
func (cfg *Config) key(table, key string) (any, bool) {
	at := cfg.tree
	for _, part := range strings.Split(table, ".") {
		at, _ = at[part].(map[string]any)
	}
	v, ok := at[key]
	return v, ok
}
