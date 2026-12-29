package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/buildwarden/buildwarden/driver"
)

// extCommand reports whether args, warden's arguments, are the ext form
// `warden <name> <args...>` (DRV-11, DRV-29): a first argument that is not a
// flag and not a warden command, and names a driver warden can find, or is the
// retired name, which runExt refuses. ok is false when the line is warden's own,
// or the name finds no driver, which is then cobra's unknown-command error.
func extCommand(args []string) (name string, rest []string, ok bool) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return "", nil, false
	}
	name = args[0]
	for _, c := range rootCmd.Commands() {
		if c.Name() == name || c.HasAlias(name) {
			return "", nil, false
		}
	}
	if contains(wardenCommands, name) || strings.HasPrefix(name, "__") ||
		checkDriverName(name) != nil {
		return "", nil, false
	}
	env, err := hostLookupEnv()
	if err != nil || name == oldContainer {
		return name, args[1:], true // runExt reports it
	}
	fd, err := findByName(name, env)
	if err != nil && fd != nil {
		return "", nil, false
	}
	return name, args[1:], true
}

// runExt runs `warden <name> <args...>` as the driver's ext <args...>, with
// the arguments as typed, and returns warden's exit code. Its config file is
// the one WARDEN_CONFIG names, else ./warden.toml, named without being
// parsed: no flag of warden's stands before <name>.
func runExt(name string, rest []string) error {
	if name == oldContainer {
		e := &retiredDriverError{place: "the driver of this command"}
		return driver.Fixable("name the runtime you have, as warden docker", "%s",
			e.Error())
	}
	env, err := hostLookupEnv()
	if err != nil {
		return err
	}
	fd, err := findByName(name, env)
	if err != nil {
		return err
	}
	bin, err := describeDriver(fd, time.After)
	if err != nil {
		return err
	}
	if len(rest) == 1 && (rest[0] == "--help" || rest[0] == "-h") || len(rest) == 0 {
		fmt.Printf("The commands of the driver %q (warden %s <command>):\n", name, name)
		for _, e := range bin.desc.Ext {
			fmt.Printf("  %-24s %s\n", strings.Join(e.Path, " "), e.Usage)
		}
		if len(rest) == 0 && len(bin.desc.Ext) > 0 {
			return exitStatusError(1)
		}
		return nil
	}
	if len(bin.desc.Ext) == 0 || !bin.desc.lists("ext") {
		return driver.Fixable("", "the driver %q has no commands of its own", name)
	}
	_, err = bin.call("ext", withConfig(map[string]any{"contract": bin.contract},
		unparsedConfigFile()), callOpts{argv: rest})
	var es exitStatusError
	if errors.As(err, &es) {
		return es
	}
	return err
}
