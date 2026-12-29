package drivers

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/console"
)

// AskEveryDriver calls command of every installed driver that lists it, in
// driver list's order, and gives each answer to got. A driver that cannot be
// asked does not hide the images of the rest: it is reported, the rest are
// asked, and warden exits 1. FileOf is the config file, for the drivers.
func AskEveryDriver(command, configFile string, got func(map[string]json.RawMessage)) error {
	env, err := HostLookupEnv()
	if err != nil {
		return err
	}
	var failed error
	for _, name := range listedNames(env, nil) {
		if err := askDriver(name, env, command, configFile, got); err != nil {
			console.Log.ErrorWithFix(
				fmt.Errorf("driver %q: %w", name, err),
				fixOf(err),
			)
			failed = console.ExitStatusError(1)
		}
	}
	return failed
}

// askDriver is AskEveryDriver for one name. One that is not installed, or does
// not list command, has nothing to be asked.
func askDriver(name string, env LookupEnv, command, configFile string,
	got func(map[string]json.RawMessage)) error {
	fd, err := findByName(name, env)
	if err != nil && fd != nil {
		return nil // not found
	}
	if err != nil {
		return err
	}
	bin, err := Describe(fd, time.After)
	if err != nil || !bin.Desc.Lists(command) {
		return err
	}
	res, err := bin.Call(command, WithConfig(map[string]any{"contract": bin.Contract},
		configFile), CallOptions{})
	if err == nil {
		got(res)
	}
	return err
}

// ImageCall is warden image prepare, as the command line gave it.
type ImageCall struct {
	Config *config.Config
	Driver *Selected
	// OS and source are --os and --source, and named the arguments.
	OS, Source string
	Named      []string
	Args       TypedFlags
}

// Prepare is a driver's image prepare: --os defaults to the driver's
// default_image_os, and a system it lists no image for is refused before it is
// run.
func (i ImageCall) Prepare() error {
	cfg, sd, bin := i.Config, i.Driver, i.Driver.Bin
	if !bin.Desc.Lists("image-prepare") {
		return driver.Fixable("", "driver %q prepares no images", sd.Name())
	}
	osName := i.OS
	if osName == "" {
		osName = bin.Desc.Capabilities.DefaultImageOS
	}
	if prepares := bin.Desc.Capabilities.ImageOS; !slices.Contains(prepares, osName) {
		return driver.Fixable("", "driver %q prepares no %s image (it prepares: %s)",
			sd.Name(), osName, strings.Join(prepares, ", "))
	}
	source, err := imageSource(i.Source, i.Named)
	if err != nil {
		return err
	}
	req := WithConfig(map[string]any{"contract": bin.Contract, "os": osName,
		"source": source, "args": i.Args.ArgsFor("image-prepare"),
		"verbose": cfg.Output.Verbose},
		config.AbsFile(cfg))
	res, err := bin.Call("image-prepare", req, CallOptions{})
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
