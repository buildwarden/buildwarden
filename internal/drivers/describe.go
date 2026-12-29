package drivers

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
	"github.com/buildwarden/buildwarden/internal/config"
)

// Describe, the first command warden runs of any driver, and the checks of what it
// answers (specs/driver-contract/v1.md, Describe).

// Describe runs describe on the driver fd names and checks what it
// reports (DRV-36, DRV-38, DRV-69).
func Describe(fd *Found, after clock) (*Exec, error) {
	cmd := exec.Command(fd.Path, "describe")
	var stdout bytes.Buffer
	tail := &tailWriter{max: stderrTail}
	cmd.Stdout, cmd.Stderr = &stdout, tail
	code, err := runLimited(context.Background(), cmd, describeLimit, after)
	who := describedName(fd)
	switch {
	case errors.Is(err, errLimit):
		return nil, defectOf(who, nil, "did not answer describe within 10s", tail.String())
	case err != nil:
		return nil, driver.Fixable("check that the file is a driver for this system",
			"running driver %s: %v", who, err)
	case code != 0:
		return nil, defectOf(who, nil, fmt.Sprintf("exited %d from describe", code),
			tail.String())
	}
	// The versions first: a describe of another version is not held to this
	// one's schema.
	if other := otherContract(stdout.Bytes(), who); other != nil {
		return nil, other
	}
	desc, err := ParseDescription(stdout.Bytes(), fd.Name)
	if err != nil {
		return nil, defectOf(who, nil, "describe: "+err.Error(), tail.String())
	}
	return &Exec{Found: fd, Desc: desc, Contract: ContractVersion, after: after,
		teardown: config.DefaultTeardown}, nil
}

// describedName is how a message names the driver fd.
func describedName(fd *Found) string {
	return fmt.Sprintf("%q (%s)", fd.Name, driver.EscapeOutside(fd.Path))
}

// driverSchema is a copy of specs/driver-contract/v1.schema.json, which a
// test keeps identical to it.
//
//go:embed driver-contract-v1.schema.json
var driverSchema []byte

// validateSchema checks data against the definition def of the contract's
// schema.
func validateSchema(def string, data []byte) error {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(driverSchema))
	if err != nil {
		return err
	}
	m, _ := doc.(map[string]any)
	id, _ := m["$id"].(string)
	c := jsonschema.NewCompiler()
	if err := c.AddResource(id, doc); err != nil {
		return err
	}
	sch, err := c.Compile(id + "#/$defs/" + def)
	if err != nil {
		return err
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("is not JSON: %w", err)
	}
	if err := sch.Validate(v); err != nil {
		return fmt.Errorf("does not match the contract's schema: %w", err)
	}
	return nil
}

// ParseDescription checks a describe's output against the schema and the
// rules warden holds a driver to (DRV-36, DRV-38): one JSON object, the name
// looked up, run and reap listed, no flag of warden's on the same command and
// no key outside the driver's two tables.
func ParseDescription(out []byte, name string) (*Description, error) {
	out = bytes.TrimSpace(out)
	if bytes.Count(out, []byte("\n")) > 0 {
		var probe any
		dec := json.NewDecoder(bytes.NewReader(out))
		if dec.Decode(&probe) == nil && dec.More() {
			return nil, errors.New("printed more than one JSON object")
		}
	}
	if err := validateSchema("describe", out); err != nil {
		return nil, err
	}
	var d Description
	if err := json.Unmarshal(out, &d); err != nil {
		return nil, err
	}
	var raw struct {
		Commands []string `json:"commands"`
	}
	_ = json.Unmarshal(out, &raw)
	d.Commands = raw.Commands
	if d.Name != name {
		return nil, fmt.Errorf("name: the driver reports %q, and was looked up as %q",
			d.Name, name)
	}
	for _, c := range []string{"run", "reap"} {
		if !d.Lists(c) {
			return nil, fmt.Errorf("commands: %s is not listed", c)
		}
	}
	for _, f := range d.Flags {
		for _, c := range f.Commands {
			if reservedFlag(c, f.Name) {
				return nil, fmt.Errorf("flags: --%s is warden's own flag on %s",
					f.Name, c)
			}
		}
	}
	for _, k := range d.Keys {
		if err := checkKeyPlace(name, k); err != nil {
			return nil, fmt.Errorf("keys: %w", err)
		}
	}
	if err := d.checkImages(); err != nil {
		return nil, fmt.Errorf("capabilities.images: %w", err)
	}
	return &d, nil
}

// Description is a driver's describe, as warden reads it.
type Description struct {
	SpecVersion  []int              `json:"spec_version"`
	Name         string             `json:"name"`
	Version      string             `json:"version"`
	Vendor       string             `json:"vendor"`
	BugURL       string             `json:"bug_url"`
	Host         string             `json:"host"`
	Guests       []string           `json:"guests"`
	External     drivercmd.External `json:"external"`
	Commands     []string
	Capabilities struct {
		Shell          bool     `json:"shell"`
		Keep           string   `json:"keep"`
		Exited         bool     `json:"exited"`
		ImageOS        []string `json:"image_os"`
		DefaultImageOS string   `json:"default_image_os"`
		ReservedRanges []string `json:"reserved_ranges"`
		// Images are the images it prepares by name (DRV-87).
		Images []Image `json:"images"`
	} `json:"capabilities"`
	Flags []Flag              `json:"flags"`
	Keys  []describedKey      `json:"keys"`
	Ext   []describedExt      `json:"ext"`
	Help  map[string]string   `json:"help"`
	Extra map[string]struct{} `json:"-"`
}

// Caps is the description's capabilities, with its guests, as the build
// sequence uses them.
func (d *Description) Caps() Capabilities {
	c := d.Capabilities
	return Capabilities{Guests: d.Guests, Shell: c.Shell, Keep: c.Keep, Exited: c.Exited}
}

// statement is what selection reads of the description.
func (d *Description) statement() driverStatement {
	return driverStatement{host: d.Host, guests: d.Guests, versions: d.SpecVersion,
		external: d.External}
}

// Lists reports whether the driver implements command.
func (d *Description) Lists(command string) bool { return slices.Contains(d.Commands, command) }

// ImagesFor are the images the driver lists for system, as image_os writes it.
func (d *Description) ImagesFor(system string) []Image {
	var out []Image
	for _, i := range d.Capabilities.Images {
		if i.OS == system {
			out = append(out, i)
		}
	}
	return out
}

// checkImages refuses a list of images that the schema cannot see is wrong:
// one with no command to prepare them, or of a system that is not in image_os,
// given twice, or a second default for its system (DRV-87).
func (d *Description) checkImages() error {
	names, defaults := map[string]bool{}, map[string]bool{}
	for _, i := range d.Capabilities.Images {
		switch {
		case !d.Lists("image-prepare"):
			return errors.New("image-prepare is not listed")
		case !slices.Contains(d.Capabilities.ImageOS, i.OS):
			return fmt.Errorf("%s is for %q, which is not in image_os", i.Name, i.OS)
		case names[i.Name]:
			return fmt.Errorf("%s is given twice", i.Name)
		case i.Default && defaults[i.OS]:
			return fmt.Errorf("%s is a second default for %s", i.Name, i.OS)
		}
		names[i.Name] = true
		defaults[i.OS] = defaults[i.OS] || i.Default
	}
	return nil
}

// Flag is one of describe's flags.
type Flag struct {
	Name     string   `json:"name"`
	Value    bool     `json:"value"`
	Commands []string `json:"commands"`
	Usage    string   `json:"usage"`
}

// describedKey is one of describe's keys.
type describedKey struct {
	Key      string   `json:"key"`
	Type     string   `json:"type"`
	Aliases  []string `json:"aliases"`
	Commands []string `json:"commands"`
	Usage    string   `json:"usage"`
}

// describedExt is one of describe's ext commands.
type describedExt struct {
	Path  []string `json:"path"`
	Usage string   `json:"usage"`
}

// Image is one of describe's images.
type Image struct {
	Name    string `json:"name"`
	OS      string `json:"os"`
	Default bool   `json:"default"`
}

// Capabilities is what a driver's describe reports under capabilities, and
// its guests (specs/driver-contract/v1.md, describe), as warden uses them.
type Capabilities struct {
	// Guests are the guests it runs, <kind>:<os>/<arch>; the first is the
	// default.
	Guests []string
	// Shell: run takes mode shell, and attach is implemented.
	Shell bool
	// Keep is what --keep-vms leaves: running, stopped or none.
	Keep string
	// Exited: it reports a relay or environment that stopped on its own.
	Exited bool
}

// VM reports whether the driver boots a build machine, and so takes start.vm
// and the VM flags: one of its guests is a vm:.
func (c Capabilities) VM() bool { return drivercmd.RunsVM(c.Guests) }

// The values of capabilities.keep.
const (
	keepRunning = "running"
	keepStopped = "stopped"
	KeepNone    = "none"
)

// otherContractError is a driver that speaks other contract versions than
// warden's only, with as much of its statement as could be read.
type otherContractError struct {
	err    error
	stated driverStatement
}

func (e *otherContractError) Error() string { return e.err.Error() }

func (e *otherContractError) Unwrap() error { return e.err }

// otherContract is the error of a describe that lists contract versions and
// not warden's, or nil. The driver's host and guests are read when they have
// this version's form, and left out otherwise.
func otherContract(out []byte, who string) *otherContractError {
	var raw map[string]json.RawMessage
	var st driverStatement
	if json.Unmarshal(out, &raw) != nil ||
		json.Unmarshal(raw["spec_version"], &st.versions) != nil ||
		len(st.versions) == 0 || slices.Contains(st.versions, ContractVersion) {
		return nil
	}
	if json.Unmarshal(raw["host"], &st.host) != nil || !platformForm.MatchString(st.host) {
		st.host = ""
	}
	if json.Unmarshal(raw["guests"], &st.guests) != nil ||
		slices.ContainsFunc(st.guests, func(g string) bool {
			return !config.StatedGuestForm.MatchString(g)
		}) {
		st.guests = nil
	}
	return &otherContractError{stated: st, err: driver.Fixable("update the driver, or "+
		"warden, so they share a contract version",
		"driver %s %s", who, st.otherVersions())}
}

// platformForm is the form of a platform a driver states, <os>/<arch>.
var platformForm = regexp.MustCompile(`^[a-z0-9]+/[a-z0-9]+$`)

// reservedFlags are warden's flag names by contract command; those under ""
// are warden's on every command (v1.md, Reserved flag names).
var reservedFlags = map[string][]string{
	"": {"driver", "config", "verbose", "color", "help", "version"},
	"run": {"capture", "output", "no-compress", "timeout", "tmpdir", "quiet", "guest",
		"dockerfile", "script", "image", "cpus", "memory", "keep-vms", "build-link",
		"no-auto-prepare", "auto-update"},
	"doctor":        {"build-link"},
	"image-prepare": {"os", "source"},
	"clean":         {"cache"},
}

func reservedFlag(command, name string) bool {
	return slices.Contains(reservedFlags[""], name) ||
		slices.Contains(reservedFlags[command], name)
}

// commonKeys are the common keys of contract version 1. warden reads none of
// their values: it only refuses a describe that lists one out of its place
// (DRV-38, DRV-C4).
var commonKeys = []string{"image_refresh_after", "image_min_grace",
	"relay_shapes", "relay_source", "relay_verify", "relay_memory_mb", "relay_cpus"}

// checkKeyPlace refuses a key outside the driver's place in the config file,
// a driver.<key> that is not a common key, and an old name the specification
// does not list for the driver's name (DRV-38, DRV-C4, DRV-C11).
func checkKeyPlace(name string, k describedKey) error {
	own := "driver." + name + "."
	rest, isDriver := strings.CutPrefix(k.Key, "driver.")
	switch {
	case strings.HasPrefix(k.Key, own):
		if slices.Contains(commonKeys, strings.TrimPrefix(k.Key, own)) {
			return fmt.Errorf("%s is the override of a common key, which is listed "+
				"as driver.%s", k.Key, strings.TrimPrefix(k.Key, own))
		}
	case isDriver && !strings.Contains(rest, "."):
		if !slices.Contains(commonKeys, rest) {
			return fmt.Errorf("%s is not a common key of contract version 1", k.Key)
		}
	default:
		return fmt.Errorf("%s is outside [driver] and [driver.%s]", k.Key, name)
	}
	for _, a := range k.Aliases {
		if config.OldKeyNames[name][a] != k.Key {
			return fmt.Errorf("%s is not an old name of %s for a driver named %q",
				a, k.Key, name)
		}
	}
	return nil
}

// TypedFlags are a driver's flags as its describe declares them, and what the
// command line gave of them.
type TypedFlags struct {
	Flags []Flag
	// Args are the flags as typed, one --name=value per occurrence of a flag
	// with a value; switches are the switches' last values.
	Args     []string
	Switches map[string]bool
}

// ArgsFor are the driver's args for command: each occurrence of a flag with
// a value in the order typed, then each switch that is on (DRV-62, DRV-63).
func (a *TypedFlags) ArgsFor(command string) []string {
	out := []string{}
	for _, arg := range a.Args {
		name, _, _ := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		if a.declares(command, name) {
			out = append(out, arg)
		}
	}
	for _, f := range a.Flags {
		if !f.Value && a.Switches[f.Name] && slices.Contains(f.Commands, command) {
			out = append(out, "--"+f.Name)
		}
	}
	return out
}

func (a *TypedFlags) declares(command, name string) bool {
	return slices.ContainsFunc(a.Flags, func(f Flag) bool {
		return f.Name == name && slices.Contains(f.Commands, command)
	})
}
