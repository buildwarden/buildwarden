package drivers

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/console"
)

// ExtCommand reports whether args, warden's arguments, are the ext form
// `warden <name> <args...>` (DRV-11, DRV-29): a first argument that is not a
// flag and not a warden command, and names a driver warden can find, or is the
// retired name, which RunExt refuses. ok is false when the line is warden's own,
// or the name finds no driver, which is then cobra's unknown-command error.
func ExtCommand(
	args []string,
	isCommand func(name string) bool,
) (name string, rest []string, ok bool) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return "", nil, false
	}
	name = args[0]
	if isCommand(name) || slices.Contains(wardenCommands, name) ||
		strings.HasPrefix(name, "__") ||
		CheckName(name) != nil {
		return "", nil, false
	}
	env, err := HostLookupEnv()
	if err != nil || name == OldContainer {
		return name, args[1:], true // RunExt reports it
	}
	fd, err := findByName(name, env)
	if err != nil && fd != nil {
		return "", nil, false
	}
	return name, args[1:], true
}

// RunExt runs `warden <name> <args...>` as the driver's ext <args...>, with
// the arguments as typed, and returns warden's exit code. Its config file is
// FileOf, named without being parsed: no flag of warden's stands before <name>.
func RunExt(name string, rest []string, configFile string) error {
	if name == OldContainer {
		e := &RetiredError{place: "the driver of this command"}
		return driver.Fixable("name the runtime you have, as warden docker", "%s",
			e.Error())
	}
	env, err := HostLookupEnv()
	if err != nil {
		return err
	}
	fd, err := findByName(name, env)
	if err != nil {
		return err
	}
	bin, err := Describe(fd, time.After)
	if err != nil {
		return err
	}
	if len(rest) == 1 && (rest[0] == "--help" || rest[0] == "-h") || len(rest) == 0 {
		fmt.Printf("The commands of the driver %q (warden %s <command>):\n", name, name)
		for _, e := range bin.Desc.Ext {
			fmt.Printf("  %-24s %s\n", strings.Join(e.Path, " "), e.Usage)
		}
		if len(rest) == 0 && len(bin.Desc.Ext) > 0 {
			return console.ExitStatusError(1)
		}
		return nil
	}
	if len(bin.Desc.Ext) == 0 || !bin.Desc.Lists("ext") {
		return driver.Fixable("", "the driver %q has no commands of its own", name)
	}
	_, err = bin.Call("ext", WithConfig(map[string]any{"contract": bin.Contract},
		configFile), CallOptions{Argv: rest})
	var es console.ExitStatusError
	if errors.As(err, &es) {
		return es
	}
	return err
}
