package main

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/buildlink"
)

// newRequest resolves config and flags into the BuildRequest every driver
// takes, for a build of in. Precedence everywhere: flag, then the environment
// variable, then the config file, then the driver's default.
func newRequest(cfg *Config, sd *selectedDriver, in *buildInput) (*driver.BuildRequest,
	error) {
	isVM := sd.caps().vm()
	// The driver's own flags it checks itself, in its probe.
	if err := validateFlagsForDriver(isVM); err != nil {
		return nil, err
	}

	capture, err := resolveCapture(cfg)
	if err != nil {
		return nil, err
	}
	timeout, err := resolveTimeout()
	if err != nil {
		return nil, err
	}
	tempDir, err := resolveTempDir(cfg)
	if err != nil {
		return nil, err
	}

	var link buildlink.Link
	var dns []netip.Addr
	var upstreamAllow []string
	if isVM {
		if link, _, err = resolveBuildLink(cfg); err != nil {
			return nil, err
		}
		dns = cfg.VM.DNSAddrs
		upstreamAllow, err = resolveUpstreamAllow(cfg, link, log.Info)
		if err != nil {
			return nil, err
		}
	}
	printTrailing(cfg, log.Info)

	// Read here, before the output directory, the work directory or the
	// relay exists; the claim sends what was read.
	cas, err := resolveCAs(cfg, log.Info)
	if err != nil {
		return nil, err
	}

	// The contract has a field for the image of each kind of guest.
	image, baseImage := in.image, ""
	if sd.guest.kind == kindContainer {
		image, baseImage = "", in.image
	}
	return &driver.BuildRequest{
		Script:        in.script,
		ContextDir:    in.contextDir,
		Image:         image,
		BaseImage:     baseImage,
		GuestOS:       sd.guest.os,
		Containerfile: in.containerfile,
		OutputDir:     resolveOutputDir(cfg),
		CaptureMode:   capture,
		Compress:      resolveCompress(cfg),
		Quiet:         flagQuiet,
		Timeout:       timeout,
		CPUs:          vmFlagOr(flagCPUs, cfg.VM.CPUs, isVM),
		MemoryMB:      vmFlagOr(flagMemoryMB, cfg.VM.MemoryMB, isVM),
		KeepVMs:       flagKeepVMs,
		BuildLink:     link,
		DNS:           dns,
		UpstreamAllow: upstreamAllow,

		TrailingDownloadTimeout: cfg.Relay.TrailingDownloadTimeout,

		TempDir:           tempDir,
		UpstreamCACerts:   cas.upstream,
		UpstreamCASource:  cas.source,
		UpstreamCALeftOut: cas.leftOut,
		HostRoots:         cas.host,
		UpstreamSystemCA:  resolveSystemCA(cfg),
		Stdin:             os.Stdin,
		Stdout:            os.Stdout,
		Stderr:            os.Stderr,
	}, nil
}

func validateFlagsForDriver(isVM bool) error {
	for _, f := range []struct {
		set  bool
		name string
	}{
		{flagCPUs != 0, "--cpus"},
		{flagMemoryMB != 0, "--memory"},
		{flagKeepVMs, "--keep-vms"},
		{flagBuildLink != "", "--build-link"},
		{flagNoAutoPrepare, "--" + flagNameNoPrepare},
		{flagAutoUpdate, "--" + flagNameUpdate},
	} {
		if f.set && !isVM {
			return driver.Fixable("",
				"%s requires a driver that runs virtual machines", f.name)
		}
	}
	return nil
}

// resolveCapture applies the flag, then warden.toml, then validates the mode.
func resolveCapture(cfg *Config) (string, error) {
	capture := flagCapture
	if capture == "" {
		capture = cfg.Build.Capture
	}
	if err := validateCapture(capture); err != nil {
		return "", err
	}
	return capture, nil
}

// resolveOutputDir applies the flag, then warden.toml, then the default.
func resolveOutputDir(cfg *Config) string {
	if flagOutput != "" {
		return flagOutput
	}
	if cfg.Build.OutputDir != "" {
		return cfg.Build.OutputDir
	}
	return "warden-output"
}

// resolveCompress is on by default; an explicit compress=false in config wins
// over the (negated) --no-compress flag's default.
func resolveCompress(cfg *Config) bool {
	if cfg.Build.Compress != nil && !*cfg.Build.Compress {
		return false
	}
	return !flagNoCompress
}

// resolveTimeout parses the --timeout flag; empty means no timeout.
func resolveTimeout() (time.Duration, error) {
	if flagTimeout == "" {
		return 0, nil
	}
	timeout, err := time.ParseDuration(flagTimeout)
	if err != nil {
		return 0, driver.Fixable(
			"give a Go duration such as 30s, 10m or 1h",
			"invalid --timeout: %v", err)
	}
	return timeout, nil
}

// resolveTempDir applies the flag, then warden.toml, and makes it absolute.
func resolveTempDir(cfg *Config) (string, error) {
	tempDir := flagTempDir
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

// vmFlagOr returns flag when set or when the driver is not a VM driver;
// otherwise the config default (VM-only flags default per driver).
func vmFlagOr(flag, conf int, isVM bool) int {
	if flag != 0 || !isVM {
		return flag
	}
	return conf
}

// prepared is a build or shell that prepare readied: its configuration and
// request, its driver, and the build's ID and hold on its lock and record.
type prepared struct {
	cfg  *Config
	req  *driver.BuildRequest
	sd   *selectedDriver
	id   string
	live *liveBuild
	// done removes the stage directory and then the build's lock and record,
	// or, with keep, leaves the record and lock for warden clean.
	done func(keep bool)
}

// checkUse refuses a shell of a driver that has none, which stays in the
// environment a build would have and does not move to a driver that has one, and
// the old container driver's settings for a driver that took its place.
func checkUse(cfg *Config, sd *selectedDriver, mode string) error {
	if mode == driver.ModeShell && !sd.caps().Shell {
		return driver.Fixable("use warden build, or warden shell --guest container:linux",
			"warden shell is not supported by --driver %s", sd.name())
	}
	return checkOldSettings(cfg, sd.name())
}

// prepare resolves everything a build or shell needs, probes the driver's run
// and has the build's image prepared, then makes the build ID, takes the
// build's lock and writes its record, and creates the output directory with
// driver.json and stages the build script, in that order (DRV-33, DRV-45,
// DRV-56). A shell needs a driver with capabilities.shell.
func prepare(c *cobra.Command, args []string, mode string) (*prepared, error) {
	cfg, err := announcedConfig()
	if err != nil {
		return nil, err
	}
	choice, err := selectForBuild(cfg, reachInstall)
	if err != nil {
		return nil, err
	}
	choice.report(cfg.Output.Verbose, log.Info)
	sd := choice.sd
	if err := checkUse(cfg, sd, mode); err != nil {
		return nil, err
	}
	in, err := resolveInput(cfg, sd, c, args)
	if err != nil {
		return nil, err
	}
	log.Info(in.line)
	req, err := newRequest(cfg, sd, in)
	if err != nil {
		return nil, err
	}
	p := &prepared{cfg: cfg, req: req, sd: sd}
	out, _ := filepath.Abs(req.OutputDir)
	if err := checkUTF8Paths(map[string]string{"context": req.ContextDir,
		"output": out, "temporary": req.TempDir}); err != nil {
		return nil, err
	}
	if err := readyImage(p, c, in); err != nil {
		return nil, err
	}
	dj, err := newDriverJSON(sd)
	if err != nil {
		return nil, err
	}
	p.id = driver.RandAlphaNum(8)
	if p.live, err = startBuildRecord(newRecord(p)); err != nil {
		return nil, err
	}
	unstage, err := stageBuild(req, p.id, dj)
	if err != nil {
		_ = p.live.end()
		return nil, err
	}
	p.done = func(keep bool) {
		unstage()
		if keep {
			p.live.keep()
			return
		}
		if err := p.live.end(); err != nil {
			log.Info(fmt.Sprintf("warning: removing the build's lock and record: %v",
				err))
		}
	}
	return p, nil
}

// probeRun probes the driver's run before anything is created (DRV-33).
// imagePending says that the image it will boot is still to be prepared.
func probeRun(p *prepared, imagePending bool) error {
	probe := newStart(p.cfg, p.req, p.sd.caps(), "", "", "")
	probe.Probe, probe.ImagePending = true, imagePending
	probe.Contract = p.sd.bin.contract
	return p.sd.bin.probeRun(probe)
}

// newRecord is the record of the build p prepares (DRV-59): the driver's
// path and digest with it.
func newRecord(p *prepared) buildRecord {
	rec := buildRecord{
		Driver: p.sd.name(), ID: p.id, Path: p.sd.found.Path,
		Contract: p.sd.bin.contract, TempDir: p.req.TempDir,
		StageDir: stageDir(p.req.TempDir, p.id), ConfigFile: absConfigFile(p.cfg),
		Args: driverFlags.argsFor("run"),
	}
	rec.SHA256, _ = fileSHA256(p.sd.found.Path)
	return rec
}
