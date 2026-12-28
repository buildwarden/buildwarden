// Package drivercmd implements the driver command contract
// (specs/driver-contract/v1.md) for a driver written in Go.
//
// A driver's main is one call, drivercmd.Main(d), with d its Driver: what
// describe reports and a function per command. Main dispatches the command
// argv[1] names, decodes and checks its request, resolves the driver's
// settings from the request's args and config_file and from the environment
// (Resolve), calls the command's function, and writes its result and exit
// code as the contract gives them. For run it speaks the message stream on
// standard input and output, and gives the driver a driver.Host over it.
//
// Main calls every command's function, run's Preflight and Run included, on
// the goroutine Main itself runs on. A driver whose platform needs one
// thread, the process's main thread, locks it in an init of its package main
// (runtime.LockOSThread) and may rely on that: the vz driver does.
//
// The Go types are not the contract: they may change with the kit, and the
// specification and its conformance suite are what a driver is held to.
package drivercmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
)

// The commands of the contract, as argv[1] names them.
const (
	CmdDescribe     = "describe"
	CmdRun          = "run"
	CmdReap         = "reap"
	CmdDoctor       = "doctor"
	CmdSetup        = "setup"
	CmdImagePrepare = "image-prepare"
	CmdImageList    = "image-list"
	CmdImageVerify  = "image-verify"
	CmdClean        = "clean"
	CmdAttach       = "attach"
	CmdExt          = "ext"
)

// Commands are the commands of the contract other than describe, in the
// order describe lists them.
var Commands = []string{CmdRun, CmdReap, CmdDoctor, CmdSetup, CmdImagePrepare,
	CmdImageList, CmdImageVerify, CmdClean, CmdAttach, CmdExt}

// flagCommands are the commands a driver's flag may name (v1.md, Flags).
var flagCommands = []string{CmdRun, CmdDoctor, CmdSetup, CmdImagePrepare, CmdClean}

// unprobed are the commands warden does not probe first, in which a request
// that is not a probe prints the old-name warnings (DRV-C11).
var unprobed = []string{CmdDoctor, CmdSetup, CmdImagePrepare, CmdImageList,
	CmdImageVerify, CmdExt}

// ContractVersions are the versions of the contract the kit speaks.
var ContractVersions = []int{1}

// Driver is one driver: what describe reports and a function per command.
// A nil function is a command the driver does not implement.
type Driver struct {
	// Describe is the driver's name, version, capabilities, settings, ext
	// commands and help.
	Describe Describe
	// Preflight is what a probe of run calls: the checks the driver makes
	// before it creates anything. It creates nothing. Nil makes none.
	Preflight func(ctx context.Context, start *driver.Start) error
	// Run is the build: it starts the relay, reports it through host,
	// starts the environment once host has claimed it, and tears down when
	// host.Wait returns. kept is what start.Keep left in place.
	Run func(ctx context.Context, start *driver.Start,
		host driver.Host) (kept []string, err error)
	// Reap removes what the build of req.BuildID left.
	Reap func(ctx context.Context, req *ReapRequest) (removed int, err error)
	// Doctor reports whether this host can run the driver's builds.
	Doctor func(ctx context.Context, req *DoctorRequest) (blocked bool, err error)
	// Setup makes the driver's one-time host changes.
	Setup func(ctx context.Context, req *SetupRequest) error
	// Prepare is image-prepare: it returns the prepared image's path, or ""
	// when it already reported the outcome.
	Prepare func(ctx context.Context, req *PrepareRequest) (path string, err error)
	// PrepareProbe is the probe of an image-prepare for a build (DRV-89), which
	// a driver that lists images has: the path of req's image when it is
	// prepared, "" when Prepare can prepare it now, else why it cannot. It
	// changes nothing.
	PrepareProbe func(ctx context.Context, req *PrepareRequest) (path string, err error)
	// List is image-list: it prints one line per image and returns how many.
	List func(ctx context.Context, req *ListRequest) (count int, err error)
	// Verify is image-verify: it prints one line per cached layer.
	Verify func(ctx context.Context, req *VerifyRequest) (checked, drift int, err error)
	// Clean removes the leftovers of every build not in req.KeepIDs.
	Clean func(ctx context.Context, req *CleanRequest) (removed int, err error)
	// Attach returns the shell's exit code, or an error when the attach
	// itself failed; Main writes the error to the result file.
	Attach func(ctx context.Context, req *AttachRequest) (exitCode int, err error)
	// Ext runs the driver's own subcommands with args as typed.
	Ext func(ctx context.Context, req *ExtRequest, args []string) error
}

// Describe is what the driver's describe reports, besides what the kit
// derives: the commands, the flags and keys, spec_version and host.
type Describe struct {
	Name    string
	Version string
	Vendor  string
	BugURL  string
	// Guests are the guests the driver runs on this host, each written in
	// full, <kind>:<os>/<arch> with the kind vm or container; the first is
	// what it runs when it is named and no guest is asked for.
	Guests []string
	// External is what the driver needs on the host that nothing installs
	// for it. Nil is nothing.
	External *External
	// Capabilities are reported as they are.
	Capabilities Capabilities
	// Settings are the driver's flags and keys; describe's flags and keys
	// are built from them.
	Settings []Setting
	// Ext are the driver's own subcommands.
	Ext []ExtCommand
	// Help is a paragraph of the driver's own per command.
	Help map[string]string
	// Commands, when not nil, are the commands describe lists, for a driver
	// linked into warden whose other commands warden serves. Otherwise the
	// kit lists the commands whose function is set.
	Commands []string
	// RelayChecks are the further relay_verify checks the driver offers
	// beside seam 8's named ones, each named in the key's usage; the kit
	// accepts them as relay_verify's value and the driver gives them their
	// meaning. None by default. They are not reported in describe.
	RelayChecks []string
}

// Capabilities are describe's capabilities (v1.md, describe).
type Capabilities struct {
	Shell  bool   `json:"shell"`
	Keep   string `json:"keep"`
	Exited bool   `json:"exited"`
	// Containerfile is no longer in the contract and is read by no
	// orchestrator (DRV-20). It is printed for a driver that still sets it.
	Containerfile  string   `json:"containerfile,omitempty"`
	ImageOS        []string `json:"image_os,omitempty"`
	DefaultImageOS string   `json:"default_image_os,omitempty"`
	// Images are the images Prepare takes by name, for builds that name one
	// (DRV-87). Absent is none.
	Images         []Image  `json:"images,omitempty"`
	ReservedRanges []string `json:"reserved_ranges,omitempty"`
	// RelayShapes are the driver's compatible entries: the relay's shapes,
	// <name>/v<N>, and binary entries, binary:<os>/<arch>, it can run or
	// build around (DRV-71). Absent is none, and every entry of the
	// relay_shapes key is then refused.
	RelayShapes []string `json:"relay_shapes,omitempty"`
}

// Image is an image a driver prepares by name.
type Image struct {
	Name string `json:"name"`
	// OS is the image's system, one of image_os.
	OS string `json:"os"`
	// Default marks the image a build of a guest of OS uses when it names none.
	Default bool `json:"default,omitempty"`
}

// ExtCommand is one of the driver's own subcommands.
type ExtCommand struct {
	Path  []string `json:"path"`
	Usage string   `json:"usage"`
}

// Streams are the terminal a command inherits; nil is the process's own.
type Streams struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
}

func (s *Streams) stdin() io.Reader {
	if s.Stdin == nil {
		return os.Stdin
	}
	return s.Stdin
}

func (s *Streams) stdout() io.Writer {
	if s.Stdout == nil {
		return os.Stdout
	}
	return s.Stdout
}

func (s *Streams) stderr() io.Writer {
	if s.Stderr == nil {
		return os.Stderr
	}
	return s.Stderr
}

// Every request type below carries the command's Settings, the ones for
// image-list and image-verify included: their requests name the config file
// too.

// ReapRequest is reap's request.
type ReapRequest struct {
	Streams
	BuildID   string
	TempDir   string
	StateFile string
	// Settings resolve on first read, from the build record's args and
	// config file (DRV-C10).
	Settings driver.Settings
}

// DoctorRequest is doctor's request.
type DoctorRequest struct {
	Streams
	VM       *driver.StartVM
	Verbose  bool
	Settings driver.Settings
}

// SetupRequest is setup's request.
type SetupRequest struct {
	Streams
	VM       *driver.StartVM
	Verbose  bool
	Settings driver.Settings
}

// PrepareRequest is image-prepare's request.
type PrepareRequest struct {
	Streams
	OS     string
	Source string
	// ForBuild: Source is one of the driver's listed images, or "" for the
	// default, and is wanted for a build (DRV-88). With Update, which only
	// comes with it, newer media of the image is looked for first (DRV-90).
	ForBuild bool
	Update   bool
	Verbose  bool
	Settings driver.Settings
}

// ListRequest is image-list's request.
type ListRequest struct {
	Streams
	Settings driver.Settings
}

// VerifyRequest is image-verify's request.
type VerifyRequest struct {
	Streams
	Settings driver.Settings
}

// CleanRequest is clean's request.
type CleanRequest struct {
	Streams
	KeepIDs  []string
	Cache    bool
	TempDir  string
	Settings driver.Settings
}

// AttachRequest is attach's request.
type AttachRequest struct {
	Streams
	BuildID   string
	StateFile string
	// Settings resolve on first read, as reap's do.
	Settings driver.Settings
}

// ExtRequest is ext's request.
type ExtRequest struct {
	Streams
	Settings driver.Settings
}

// Request is one command's request, the fields of every command's in one
// value: Main decodes it from the request, and warden's linked transport
// builds it in memory. Start is run's start message.
type Request struct {
	Contract   int             `json:"contract"`
	Probe      bool            `json:"probe"`
	BuildID    string          `json:"build_id"`
	TempDir    string          `json:"tmpdir"`
	StateFile  string          `json:"state_file"`
	ConfigFile string          `json:"config_file"`
	Args       []string        `json:"args"`
	VM         *driver.StartVM `json:"vm"`
	Verbose    bool            `json:"verbose"`
	OS         string          `json:"os"`
	Source     string          `json:"source"`
	ForBuild   bool            `json:"for_build"`
	Update     bool            `json:"update"`
	KeepIDs    []string        `json:"keep_ids"`
	Cache      bool            `json:"cache"`

	// Start is run's start message; its own ConfigFile, Args and Probe are
	// the ones read.
	Start *driver.Start `json:"-"`
	// ExtArgs are ext's arguments, as typed.
	ExtArgs []string `json:"-"`
	// Environ is the environment settings are resolved against; nil is the
	// process's own.
	Environ []string `json:"-"`
	// Streams are the terminal of a command that inherits one.
	Streams `json:"-"`
}

// Result is what a command returned; Main writes the fields of its command
// to the result file.
type Result struct {
	Removed  int
	Blocked  bool
	Path     string
	Count    int
	Checked  int
	Drift    int
	ExitCode int
	Kept     []string
}

// Call runs one command of d with req, as Main does in a driver process;
// warden's linked transport calls it for a driver linked into warden. It
// resolves and checks the driver's settings with Resolve, prints their
// old-name warnings where the contract says (DRV-C11), answers a probe, and
// calls the command's function; host is run's, and nil for every other
// command. Its error is the command's failure, for ErrorObject to map.
func Call(ctx context.Context, d *Driver, command string, req *Request,
	host driver.Host) (*Result, error) {
	probe, set, err := settingsFor(d, command, req)
	if err != nil {
		return nil, err
	}
	if r, ok := set.(*resolved); ok {
		r.notices = req.stderr()
	}
	if probe || slices.Contains(unprobed, command) {
		for _, w := range set.Warnings() {
			fmt.Fprintln(req.stderr(), w)
		}
	}
	if probe && !asksDriver(command, req) {
		return &Result{}, nil
	}
	res, err := dispatch(ctx, d, command, req, set, host)
	if err == nil && (command == CmdReap || command == CmdAttach) && set.Err() != nil {
		err = set.Err()
	}
	return res, err
}

// asksDriver reports whether a probe of command with req has a function of the
// driver's to answer it, beside the kit's checks of the settings.
func asksDriver(command string, req *Request) bool {
	return command == CmdRun || command == CmdImagePrepare && req.ForBuild
}

// settingsFor checks req for command of d, and resolves the driver's
// settings from it; probe is whether it is a probe.
func settingsFor(d *Driver, command string, req *Request) (bool, driver.Settings, error) {
	if !slices.Contains(d.commands(), command) {
		return false, nil, &Error{Code: CodeUnsupportedCommand,
			Msg: fmt.Sprintf("driver %q does not implement %s", d.Describe.Name,
				command)}
	}
	probe, configFile, args := req.Probe, req.ConfigFile, req.Args
	if command == CmdRun {
		if req.Start == nil {
			return false, nil, invalid("run has no start message")
		}
		probe, configFile, args = req.Start.Probe, req.Start.ConfigFile, req.Start.Args
		req.Contract = req.Start.Contract
	}
	if err := checkContract(req.Contract, command); err != nil {
		return false, nil, err
	}
	if command == CmdImagePrepare {
		if err := checkForBuild(d, req); err != nil {
			return false, nil, err
		}
	}
	environ := req.Environ
	if environ == nil {
		environ = os.Environ()
	}
	relay := RelayKeys{Compatible: d.Describe.Capabilities.RelayShapes,
		Checks: d.Describe.RelayChecks}
	set, err := ResolveRelay(d.Describe.Name, d.Describe.Settings, relay, command, args,
		configFile, environ)
	return probe, set, err
}

// checkContract refuses a request with no version, or one the kit does not
// speak (DRV-69, DRV-70). ext started with none is DRV-34's.
func checkContract(v int, command string) error {
	switch {
	case v == 0 && command == CmdExt:
		return nil
	case v == 0:
		return invalid("the request carries no contract version")
	case !slices.Contains(ContractVersions, v):
		return &Error{Code: CodeUnsupportedContract,
			Msg: fmt.Sprintf("contract version %d is not one this driver speaks (%v)",
				v, ContractVersions),
			Fix: "update the driver, or the orchestrator, so they share a contract " +
				"version"}
	}
	return nil
}

// checkForBuild refuses an image-prepare for a build whose source is none of the
// images d lists for the request's os, and an update that is not for a build
// (DRV-88, DRV-90): the orchestrator has read the list.
func checkForBuild(d *Driver, req *Request) error {
	if !req.ForBuild {
		if req.Update {
			return invalid("update is set, and for_build is not")
		}
		return nil
	}
	if slices.ContainsFunc(d.Describe.Capabilities.Images, func(i Image) bool {
		return i.OS == req.OS && (i.Name == req.Source || req.Source == "" && i.Default)
	}) {
		return nil
	}
	return invalid("for_build is set, and %q is not a %s image the driver lists",
		req.Source, req.OS)
}

// prepare is image-prepare, or its probe for a build. One for a build has a
// path, unless it is a probe (DRV-88).
func prepare(ctx context.Context, d *Driver, req *Request, set driver.Settings) (string,
	error) {
	pr := &PrepareRequest{Streams: req.Streams, OS: req.OS, Source: req.Source,
		ForBuild: req.ForBuild, Update: req.Update, Verbose: req.Verbose, Settings: set}
	if req.Probe {
		return d.PrepareProbe(ctx, pr)
	}
	path, err := d.Prepare(ctx, pr)
	if err == nil && path == "" && req.ForBuild {
		err = errors.New("preparing the build's image gave no path")
	}
	return path, err
}

// checkGuest refuses a start whose guest_os none of the driver's guests has, in a
// probe and in a build alike, before any function of the driver's runs and
// so before any check of the host (DRV-84). An empty value is not listed.
func checkGuest(d *Driver, guest string) error {
	listed := GuestSystems(d.Describe.Guests)
	if slices.Contains(listed, guest) {
		return nil
	}
	return driver.Fixable("ask for the system of a guest the driver lists in guests",
		"guest_os %q is not one this driver runs (%s)", guest,
		strings.Join(listed, ", "))
}

// checkStart checks start's guest, and that an image to come is a probe's and
// has no image beside it (DRV-91).
func checkStart(d *Driver, s *driver.Start) error {
	if err := checkGuest(d, s.GuestOS); err != nil {
		return err
	}
	if s.ImagePending && (!s.Probe || s.Image != "") {
		return invalid("image_pending is set in a build, or beside an image")
	}
	return nil
}

func dispatch(ctx context.Context, d *Driver, command string, req *Request,
	set driver.Settings, host driver.Host) (*Result, error) {
	res := &Result{}
	var err error
	switch command {
	case CmdRun:
		if err := checkStart(d, req.Start); err != nil {
			return nil, err
		}
		req.Start.Settings = set
		if req.Start.Probe {
			if d.Preflight != nil {
				err = d.Preflight(ctx, req.Start)
			}
			return res, err
		}
		if host == nil {
			return nil, errors.New("run needs a host")
		}
		res.Kept, err = d.Run(ctx, req.Start, host)
	case CmdReap:
		res.Removed, err = d.Reap(ctx, &ReapRequest{Streams: req.Streams,
			BuildID: req.BuildID, TempDir: req.TempDir, StateFile: req.StateFile,
			Settings: set})
	case CmdDoctor:
		res.Blocked, err = d.Doctor(ctx, &DoctorRequest{Streams: req.Streams, VM: req.VM,
			Verbose: req.Verbose, Settings: set})
	case CmdSetup:
		err = d.Setup(ctx, &SetupRequest{Streams: req.Streams, VM: req.VM,
			Verbose: req.Verbose, Settings: set})
	case CmdImagePrepare:
		res.Path, err = prepare(ctx, d, req, set)
	case CmdImageList:
		res.Count, err = d.List(ctx, &ListRequest{Streams: req.Streams, Settings: set})
	case CmdImageVerify:
		res.Checked, res.Drift, err = d.Verify(ctx, &VerifyRequest{Streams: req.Streams,
			Settings: set})
	case CmdClean:
		res.Removed, err = d.Clean(ctx, &CleanRequest{Streams: req.Streams,
			KeepIDs: req.KeepIDs, Cache: req.Cache, TempDir: req.TempDir,
			Settings: set})
	case CmdAttach:
		res.ExitCode, err = d.Attach(ctx, &AttachRequest{Streams: req.Streams,
			BuildID: req.BuildID, StateFile: req.StateFile, Settings: set})
	case CmdExt:
		err = d.Ext(ctx, &ExtRequest{Streams: req.Streams, Settings: set}, req.ExtArgs)
	}
	return res, err
}

// commands are the commands d lists in describe.
func (d *Driver) commands() []string {
	if d.Describe.Commands != nil {
		return d.Describe.Commands
	}
	set := map[string]bool{
		CmdRun: d.Run != nil, CmdReap: d.Reap != nil, CmdDoctor: d.Doctor != nil,
		CmdSetup: d.Setup != nil, CmdImagePrepare: d.Prepare != nil,
		CmdImageList: d.List != nil, CmdImageVerify: d.Verify != nil,
		CmdClean: d.Clean != nil, CmdAttach: d.Attach != nil, CmdExt: d.Ext != nil,
	}
	var out []string
	for _, c := range Commands {
		if set[c] {
			out = append(out, c)
		}
	}
	return out
}

// resultFields is the result file's object for command.
func resultFields(command string, res *Result) map[string]any {
	switch command {
	case CmdReap, CmdClean:
		return map[string]any{"removed": res.Removed}
	case CmdDoctor:
		return map[string]any{"blocked": res.Blocked}
	case CmdImagePrepare:
		return map[string]any{"path": res.Path}
	case CmdImageList:
		return map[string]any{"count": res.Count}
	case CmdImageVerify:
		return map[string]any{"checked": res.Checked, "drift": res.Drift}
	}
	return map[string]any{}
}
