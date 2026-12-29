package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/buildwarden/buildwarden/driver"
)

// askEveryDriver calls command of every installed driver that lists it, in
// driver list's order, and gives each answer to got. A driver that cannot be
// asked does not hide the images of the rest: it is reported, the rest are
// asked, and warden exits 1. configFile is the config file, for the drivers.
func askEveryDriver(command, configFile string, got func(map[string]json.RawMessage)) error {
	env, err := hostLookupEnv()
	if err != nil {
		return err
	}
	var failed error
	for _, name := range listedNames(env, nil) {
		if err := askDriver(name, env, command, configFile, got); err != nil {
			log.ErrorWithFix(fmt.Errorf("driver %q: %w", name, err), fixOf(err))
			failed = exitStatusError(1)
		}
	}
	return failed
}

// askDriver is askEveryDriver for one name. One that is not installed, or does
// not list command, has nothing to be asked.
func askDriver(name string, env lookupEnv, command, configFile string,
	got func(map[string]json.RawMessage)) error {
	fd, err := findByName(name, env)
	if err != nil && fd != nil {
		return nil // not found
	}
	if err != nil {
		return err
	}
	bin, err := describeDriver(fd, time.After)
	if err != nil || !bin.desc.lists(command) {
		return err
	}
	res, err := bin.call(command, withConfig(map[string]any{"contract": bin.contract},
		configFile), callOpts{})
	if err == nil {
		got(res)
	}
	return err
}

// imageCall is warden image prepare, as the command line gave it.
type imageCall struct {
	cfg *Config
	sd  *selectedDriver
	// os and source are --os and --source, and named the arguments.
	os, source string
	named      []string
	args       driverArgs
}

// prepare is a driver's image prepare: --os defaults to the driver's
// default_image_os, and a system it lists no image for is refused before it is
// run.
func (i imageCall) prepare() error {
	cfg, sd, bin := i.cfg, i.sd, i.sd.bin
	if !bin.desc.lists("image-prepare") {
		return driver.Fixable("", "driver %q prepares no images", sd.name())
	}
	osName := i.os
	if osName == "" {
		osName = bin.desc.Capabilities.DefaultImageOS
	}
	if prepares := bin.desc.Capabilities.ImageOS; !contains(prepares, osName) {
		return driver.Fixable("", "driver %q prepares no %s image (it prepares: %s)",
			sd.name(), osName, strings.Join(prepares, ", "))
	}
	source, err := imageSource(i.source, i.named)
	if err != nil {
		return err
	}
	req := withConfig(map[string]any{"contract": bin.contract, "os": osName,
		"source": source, "args": i.args.argsFor("image-prepare"),
		"verbose": cfg.Output.Verbose},
		absConfigFile(cfg))
	res, err := bin.call("image-prepare", req, callOpts{})
	if err != nil {
		return err
	}
	var path string
	_ = json.Unmarshal(res["path"], &path)
	if path != "" {
		fmt.Fprintf(os.Stderr, "Base image ready: %s\n", path)
	}
	return nil
}

// imageSource resolves the image source from --source and the positional [source]
// argument, rejecting a conflicting pair.
func imageSource(source string, args []string) (string, error) {
	if len(args) > 0 {
		if source != "" && source != args[0] {
			return "", driver.Fixable("", "give the source once: [source] or --source")
		}
		source = args[0]
	}
	return source, nil
}
