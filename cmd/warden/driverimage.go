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
// asked, and warden exits 1.
func askEveryDriver(command string, got func(map[string]json.RawMessage)) error {
	env, err := hostLookupEnv()
	if err != nil {
		return err
	}
	var failed error
	for _, name := range listedNames(env, nil) {
		if err := askDriver(name, env, command, got); err != nil {
			log.ErrorWithFix(fmt.Errorf("driver %q: %w", name, err), fixOf(err))
			failed = exitStatusError(1)
		}
	}
	return failed
}

// askDriver is askEveryDriver for one name. One that is not installed, or does
// not list command, has nothing to be asked.
func askDriver(name string, env lookupEnv, command string,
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
		unparsedConfigFile()), callOpts{})
	if err == nil {
		got(res)
	}
	return err
}

// prepareBinary is a driver's image prepare: --os defaults to the driver's
// default_image_os, and a system it lists no image for is refused before it is
// run.
func prepareBinary(cfg *Config, sd *selectedDriver, args []string) error {
	bin := sd.bin
	if !bin.desc.lists("image-prepare") {
		return driver.Fixable("", "driver %q prepares no images", sd.name())
	}
	osName := flagImgOS
	if osName == "" {
		osName = bin.desc.Capabilities.DefaultImageOS
	}
	if prepares := bin.desc.Capabilities.ImageOS; !contains(prepares, osName) {
		return driver.Fixable("", "driver %q prepares no %s image (it prepares: %s)",
			sd.name(), osName, strings.Join(prepares, ", "))
	}
	source, err := imageSource(args)
	if err != nil {
		return err
	}
	req := withConfig(map[string]any{"contract": bin.contract, "os": osName,
		"source": source, "args": driverFlags.argsFor("image-prepare"),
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
