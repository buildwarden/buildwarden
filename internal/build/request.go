package build

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/buildlink"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/console"
	"github.com/buildwarden/buildwarden/internal/drivers"
)

// Flags are a build's flags: one set, accepted by every driver; each driver
// rejects only what it genuinely cannot use (CheckFor).
type Flags struct {
	Capture    string
	Output     string
	NoCompress bool
	Dockerfile string
	Script     string
	Image      string
	Timeout    string
	Quiet      bool
	CPUs       int
	MemoryMB   int
	KeepVMs    bool
	TempDir    string
	BuildLink  string

	NoAutoPrepare bool
	AutoUpdate    bool

	// Changed reports whether the line gave the flag name, a zero value too.
	Changed func(name string) bool
	// DriverArgs are the driver's own flags.
	DriverArgs drivers.TypedFlags
}

// NewRequest resolves config and flags into the BuildRequest every driver
// takes, for a build of in. Precedence everywhere: flag, then the environment
// variable, then the config file, then the driver's default.
func (f *Flags) NewRequest(
	cfg *config.Config,
	sd *drivers.Selected,
	in *buildInput,
) (*driver.BuildRequest,
	error) {
	isVM := sd.Caps().VM()
	// The driver's own flags it checks itself, in its probe.
	if err := f.CheckFor(isVM); err != nil {
		return nil, err
	}

	capture, err := f.ResolveCapture(cfg)
	if err != nil {
		return nil, err
	}
	timeout, err := f.resolveTimeout()
	if err != nil {
		return nil, err
	}
	tempDir, err := ResolveTempDir(cfg, f.TempDir)
	if err != nil {
		return nil, err
	}

	var link buildlink.Link
	var dns []netip.Addr
	var upstreamAllow []string
	if isVM {
		if link, _, err = config.ResolveBuildLink(cfg, f.BuildLink); err != nil {
			return nil, err
		}
		dns = cfg.VM.DNSAddrs
		upstreamAllow, err = config.ResolveUpstreamAllow(cfg, link, console.Log.Info)
		if err != nil {
			return nil, err
		}
	}
	config.PrintTrailing(cfg, console.Log.Info)

	// Read here, before the output directory, the work directory or the
	// relay exists; the claim sends what was read.
	cas, err := config.ResolveCAs(cfg, console.Log.Info)
	if err != nil {
		return nil, err
	}

	// The contract has a field for the image of each kind of guest.
	image, baseImage := in.image, ""
	if sd.Guest.Kind == config.KindContainer {
		image, baseImage = "", in.image
	}
	return &driver.BuildRequest{
		Script:        in.script,
		ContextDir:    in.contextDir,
		Image:         image,
		BaseImage:     baseImage,
		GuestOS:       sd.Guest.OS,
		Containerfile: in.containerfile,
		OutputDir:     f.ResolveOutputDir(cfg),
		CaptureMode:   capture,
		Compress:      f.ResolveCompress(cfg),
		Quiet:         f.Quiet,
		Timeout:       timeout,
		CPUs:          VMFlagOr(f.CPUs, cfg.VM.CPUs, isVM),
		MemoryMB:      VMFlagOr(f.MemoryMB, cfg.VM.MemoryMB, isVM),
		KeepVMs:       f.KeepVMs,
		BuildLink:     link,
		DNS:           dns,
		UpstreamAllow: upstreamAllow,

		TrailingDownloadTimeout: cfg.Relay.TrailingDownloadTimeout,

		TempDir:           tempDir,
		UpstreamCACerts:   cas.Upstream,
		UpstreamCASource:  cas.Source,
		UpstreamCALeftOut: cas.LeftOut,
		HostRoots:         cas.Host,
		UpstreamSystemCA:  config.ResolveSystemCA(cfg),
		Stdin:             os.Stdin,
		Stdout:            os.Stdout,
		Stderr:            os.Stderr,
	}, nil
}

// CheckFor refuses a flag that only a driver of virtual machines takes, for one
// that is not (isVM).
func (f *Flags) CheckFor(isVM bool) error {
	for _, vm := range []struct {
		set  bool
		name string
	}{
		{f.CPUs != 0, "--cpus"},
		{f.MemoryMB != 0, "--memory"},
		{f.KeepVMs, "--keep-vms"},
		{f.BuildLink != "", "--build-link"},
		{f.NoAutoPrepare, "--" + FlagNoPrepare},
		{f.AutoUpdate, "--" + FlagUpdate},
	} {
		if vm.set && !isVM {
			return driver.Fixable("",
				"%s requires a driver that runs virtual machines", vm.name)
		}
	}
	return nil
}

// ResolveCapture applies the flag, then warden.toml, then validates the mode.
func (f *Flags) ResolveCapture(cfg *config.Config) (string, error) {
	capture := f.Capture
	if capture == "" {
		capture = cfg.Build.Capture
	}
	if err := config.ValidateCapture(capture); err != nil {
		return "", err
	}
	return capture, nil
}

// ResolveOutputDir applies the flag, then warden.toml, then the default.
func (f *Flags) ResolveOutputDir(cfg *config.Config) string {
	if f.Output != "" {
		return f.Output
	}
	if cfg.Build.OutputDir != "" {
		return cfg.Build.OutputDir
	}
	return "warden-output"
}

// ResolveCompress is on by default; an explicit compress=false in config wins
// over the (negated) --no-compress flag's default.
func (f *Flags) ResolveCompress(cfg *config.Config) bool {
	if cfg.Build.Compress != nil && !*cfg.Build.Compress {
		return false
	}
	return !f.NoCompress
}

// resolveTimeout parses the --timeout flag; empty means no timeout.
func (f *Flags) resolveTimeout() (time.Duration, error) {
	if f.Timeout == "" {
		return 0, nil
	}
	timeout, err := time.ParseDuration(f.Timeout)
	if err != nil {
		return 0, driver.Fixable(
			"give a Go duration such as 30s, 10m or 1h",
			"invalid --timeout: %v", err)
	}
	return timeout, nil
}

// ResolveTempDir applies the flag, then warden.toml, and makes it absolute.
func ResolveTempDir(cfg *config.Config, flag string) (string, error) {
	tempDir := flag
	if tempDir == "" {
		tempDir = cfg.Build.TempDir
	}
	if tempDir == "" {
		return "", nil
	}
	abs, err := filepath.Abs(tempDir)
	if err != nil {
		return "", driver.Fixable("", "invalid --tmpdir: %v", err)
	}
	return abs, nil
}

// VMFlagOr returns flag when set or when the driver is not a VM driver;
// otherwise the config default (VM-only flags default per driver).
func VMFlagOr(flag, conf int, isVM bool) int {
	if flag != 0 || !isVM {
		return flag
	}
	return conf
}

// Prepared is a build or shell that prepare readied: its configuration and
// request, its driver, and the build's ID and hold on its lock and record.
type Prepared struct {
	cfg   *config.Config
	flags *Flags
	Req   *driver.BuildRequest
	sd    *drivers.Selected
	id    string
	live  *drivers.LiveBuild
	// Done removes the stage directory and then the build's lock and record,
	// or, with keep, leaves the record and lock for warden clean.
	Done func(keep bool)
}

// checkUse refuses a shell of a driver that has none, which stays in the
// environment a build would have and does not move to a driver that has one, and
// the old container driver's settings for a driver that took its place.
func checkUse(cfg *config.Config, sd *drivers.Selected, mode string) error {
	if mode == driver.ModeShell && !sd.Caps().Shell {
		return driver.Fixable("use warden build, or warden shell --guest container:linux",
			"warden shell is not supported by --driver %s", sd.Name())
	}
	return drivers.CheckOldSettings(cfg, sd.Name())
}

// Line is the command that builds, as an error names it, its arguments,
// and the mode of the build sequence it runs.
type Line struct {
	Name string
	Args []string
	Mode string
}

// Prepare resolves everything a build or shell needs, probes the driver's run
// and has the build's image prepared, then makes the build ID, takes the
// build's lock and writes its record, and creates the output directory with
// driver.json and stages the build script, in that order (DRV-33, DRV-45,
// DRV-56). A shell needs a driver with capabilities.shell.
func Prepare(cfg *config.Config, pick *drivers.Chooser, f *Flags, line Line) (*Prepared,
	error) {
	choice, err := pick.SelectForBuild(cfg, drivers.ReachInstall)
	if err != nil {
		return nil, err
	}
	choice.Report(cfg.Output.Verbose, console.Log.Info)
	sd := choice.Driver
	if err := checkUse(cfg, sd, line.Mode); err != nil {
		return nil, err
	}
	in, err := f.ResolveInput(cfg, sd, line.Name, line.Args)
	if err != nil {
		return nil, err
	}
	console.Log.Info(in.line)
	req, err := f.NewRequest(cfg, sd, in)
	if err != nil {
		return nil, err
	}
	p := &Prepared{cfg: cfg, flags: f, Req: req, sd: sd}
	out, _ := filepath.Abs(req.OutputDir)
	if err := drivers.CheckUTF8Paths(map[string]string{"context": req.ContextDir,
		"output": out, "temporary": req.TempDir}); err != nil {
		return nil, err
	}
	if err := readyImage(p, in); err != nil {
		return nil, err
	}
	dj, err := drivers.NewJSON(sd)
	if err != nil {
		return nil, err
	}
	p.id = driver.RandAlphaNum(8)
	if p.live, err = drivers.StartRecord(newRecord(p)); err != nil {
		return nil, err
	}
	unstage, err := stageBuild(req, p.id, dj)
	if err != nil {
		_ = p.live.End()
		return nil, err
	}
	p.Done = func(keep bool) {
		unstage()
		if keep {
			p.live.Keep()
			return
		}
		if err := p.live.End(); err != nil {
			console.Log.Info(
				fmt.Sprintf("warning: removing the build's lock and record: %v",
					err),
			)
		}
	}
	return p, nil
}

// ProbeRun probes the driver's run before anything is created (DRV-33).
// imagePending says that the image it will boot is still to be prepared.
func probeRun(p *Prepared, imagePending bool) error {
	probe := newStart(p.cfg, p.flags, p.Req, p.sd.Caps(), "", "", "")
	probe.Probe, probe.ImagePending = true, imagePending
	probe.Contract = p.sd.Bin.Contract
	return p.sd.Bin.ProbeRun(probe)
}

// newRecord is the record of the build p prepares (DRV-59): the driver's
// path and digest with it.
func newRecord(p *Prepared) drivers.Record {
	rec := drivers.Record{
		Driver: p.sd.Name(), ID: p.id, Path: p.sd.Found.Path,
		Contract: p.sd.Bin.Contract, TempDir: p.Req.TempDir,
		StageDir: drivers.StageDir(p.Req.TempDir, p.id), ConfigFile: config.AbsFile(p.cfg),
		Args: p.flags.DriverArgs.ArgsFor("run"),
	}
	rec.SHA256, _ = drivers.FileSHA256(p.sd.Found.Path)
	return rec
}
