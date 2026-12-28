package main

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/buildlink"
)

var version = "dev"

var (
	flagConfig  string
	flagDriver  string
	flagVerbose bool
	flagColor   string

	// Build/shell flags: one set, accepted by every driver; each driver
	// rejects only what it genuinely cannot use (validateFlagsForDriver).
	flagCapture    string
	flagOutput     string
	flagNoCompress bool
	flagDockerfile string
	flagScript     string
	flagImage      string
	flagGuest      string
	flagTimeout    string
	flagQuiet      bool
	flagCPUs       int
	flagMemoryMB   int
	flagKeepVMs    bool
	flagTempDir    string
	flagBuildLink  string

	flagNoAutoPrepare bool
	flagAutoUpdate    bool
)

var rootCmd = &cobra.Command{
	Use:           "warden",
	Version:       version,
	Short:         "Build software with a verifiable network ledger",
	SilenceUsage:  true,
	SilenceErrors: true,
}

var buildCmd = &cobra.Command{
	Use:   "build [directory]",
	Args:  cobra.MaximumNArgs(1),
	Short: "Run a build with network auditing",
	Long: `Run a build with full network auditing, on any driver.

The directory is the build context (default: the working directory).

What to build is named, never found: a Containerfile, which builds only in a
container, or a script, with the image it runs in. A script in a container
needs an image; in a VM it is optional. The first of these that names
anything is used, and nothing below it:
  - --dockerfile, --script and --image
  - WARDEN_DOCKERFILE, WARDEN_SCRIPT and WARDEN_IMAGE
  - dockerfile, script and image in [build.driver.<name>], then
    [build.guest.<os>], then [build] of warden.toml

A VM's image is a file, or a name its driver prepares, such as ubuntu:24.04.
A named image that is not on this machine yet is downloaded and prepared
before the build starts, unless --no-auto-prepare is given.

All network traffic during the build is recorded to a cryptographically
signed ledger. The output directory is printed on completion.`,
	Example: `  warden build --script build.sh
  warden build --guest container:linux --dockerfile Dockerfile
  warden build --guest container:linux --script build.sh --image alpine:3.21
  warden build --guest linux --script build.sh --image ubuntu:24.04
  warden build --guest windows --script win/build.ps1 --cpus 8 ./win`,
	RunE: runBuild,
}

var shellCmd = &cobra.Command{
	Use:   "shell [directory]",
	Args:  cobra.MaximumNArgs(1),
	Short: "Open an interactive shell in the build environment",
	Long: `Open an interactive shell in a network-audited build environment.

Useful for debugging builds or exploring what network requests a build makes.
All traffic is recorded to the ledger just as in a normal build. Drivers that
cannot attach an interactive session say so.

The environment is a build's, so what to build is named as for warden build.`,
	Example: `  warden shell --guest container:linux --dockerfile Dockerfile
  warden shell --guest container:linux --script build.sh --image alpine:3.21`,
	RunE: runShell,
}

func init() {
	driver.WardenVersion = version
	// The parse must agree with the scan that selected the driver.
	rootCmd.PersistentPreRunE = func(c *cobra.Command, _ []string) error {
		return checkScan(c)
	}
	rootCmd.SetUsageTemplate(usageTemplate)
	rootCmd.PersistentFlags().StringVar(&flagConfig, "config", "",
		"config file to read, the only one that is "+
			"(default: WARDEN_CONFIG, then ./warden.toml if it exists)")
	rootCmd.PersistentFlags().StringVar(&flagDriver, "driver", "",
		"driver to run: finch, podman, docker, qemu, vz, hyperv or firecracker, "+
			"with @<version> for one version, or the name or path of another "+
			"driver binary (default: the first installed one that fits the guest "+
			"and this machine, else the first a build can download; see 'warden "+
			"driver which')")
	rootCmd.PersistentFlags().BoolVarP(&flagVerbose, "verbose", "v", false,
		"verbose output")
	rootCmd.PersistentFlags().StringVar(&flagColor, "color", "",
		"color output (auto, always, never)")

	for _, c := range []*cobra.Command{buildCmd, shellCmd} {
		f := c.Flags()
		f.StringVar(&flagCapture, "capture", "",
			"capture payloads (none, headers, bodies, all)")
		f.StringVarP(&flagOutput, "output", "o", "",
			"output directory for build results (default: warden-output)")
		f.BoolVar(&flagNoCompress, "no-compress", false,
			"disable zstd compression of the ledger and CA certificate")
		f.StringVar(&flagTimeout, "timeout", "",
			"maximum build duration (e.g., 10m, 1h)")
		f.StringVar(&flagDockerfile, "dockerfile", "",
			"Containerfile to build, in a container only (default: "+
				"WARDEN_DOCKERFILE, then dockerfile in warden.toml)")
		f.StringVar(&flagScript, "script", "",
			"script to run as the build (default: WARDEN_SCRIPT, then script in "+
				"warden.toml)")
		f.StringVar(&flagImage, "image", "",
			"what the script runs in: an image reference for a container; for a VM, "+
				"an image the driver prepares, such as ubuntu:24.04, or a disk "+
				"image file (default: WARDEN_IMAGE, then image in warden.toml)")
		f.BoolVar(&flagNoAutoPrepare, flagNameNoPrepare, false,
			"prepare no image: stop when the build's is not prepared on this "+
				"machine (VM drivers; default: [vm] auto_prepare)")
		f.BoolVar(&flagAutoUpdate, flagNameUpdate, false,
			"look for newer media of the build's named or default image first (VM "+
				"drivers; default: [vm] auto_update)")
		addGuestFlag(c)
		f.IntVar(&flagCPUs, "cpus", 0,
			"build VM vCPUs (VM drivers; default per driver)")
		f.IntVar(&flagMemoryMB, "memory", 0,
			"build VM memory in MiB (VM drivers; default per driver)")
		f.BoolVar(&flagKeepVMs, "keep-vms", false,
			"leave VMs, disks and the work dir in place for inspection (VM drivers)")
		f.StringVar(&flagTempDir, "tmpdir", "",
			"directory to create each build's private work dir in "+
				"(default: the OS temp dir)")
		addBuildLinkFlag(c)
	}
	buildCmd.Flags().BoolVarP(&flagQuiet, "quiet", "q", false,
		"do not echo the guest build console (still captured to build-output.log)")

	rootCmd.AddCommand(buildCmd)
	rootCmd.AddCommand(shellCmd)
}

func main() {
	rootCmd.SetFlagErrorFunc(flagError)
	fixableArgs(rootCmd)
	if err := execute(os.Args[1:]); err != nil {
		var es exitStatusError
		if errors.As(err, &es) {
			os.Exit(int(es))
		}
		// cobra reports an unknown subcommand as a plain error.
		if strings.HasPrefix(err.Error(), "unknown command ") {
			err = driver.Fixable("see 'warden --help'", "%v", err)
		}
		var fe *driver.FixableError
		if errors.As(err, &fe) {
			log.ErrorWithFix(err, fe.Fix)
			os.Exit(1)
		}
		var de *driverError
		if errors.As(err, &de) {
			de.report()
			os.Exit(1)
		}
		logError(err)
		os.Exit(1)
	}
}

// fixableArgs makes every command's argument-count errors FixableErrors, so
// a mistyped invocation is answered with its help pointer, not a bug link.
func fixableArgs(c *cobra.Command) {
	if args := c.Args; args != nil {
		c.Args = func(cmd *cobra.Command, a []string) error {
			if err := args(cmd, a); err != nil {
				help := fmt.Sprintf("see '%s --help'", cmd.CommandPath())
				return driver.Fixable(help, "%v", err)
			}
			return nil
		}
	}
	for _, sub := range c.Commands() {
		fixableArgs(sub)
	}
}

// resolveConfig loads the config file and applies the flags over it. The
// driver it selects is found later (selectDriver), after the caller has said
// which file it read: the file can be a repository's.
func resolveConfig() (*Config, error) {
	cfg, err := LoadConfig()
	if err != nil {
		return nil, err
	}
	// A background image prepare this run starts reads the same file.
	driver.ConfigFile = cfg.File

	if flagDriver != "" {
		cfg.Runtime.Driver, cfg.Runtime.DriverSource = flagDriver, sourceFlag
	}
	// The scan's value, which checkScan holds the parsed one to: the flag is
	// not every command's.
	if driverFlags.guestGiven {
		cfg.Runtime.Guest, cfg.Runtime.GuestSource = driverFlags.guestValue,
			sourceGuestFlag
	}
	if flagVerbose {
		cfg.Output.Verbose = true
	}
	if flagColor != "" {
		cfg.Output.Color = flagColor
	}
	setColorMode(cfg.Output.Color)
	return cfg, nil
}

// announcedConfig is resolveConfig for the commands that say on stderr which
// config file they read, before any other line. doctor says it in its
// report instead. A load that fails prints its error, which names the file.
func announcedConfig() (*Config, error) {
	cfg, err := resolveConfig()
	if cfg != nil && !driverFlags.announced { // the scan's download said it first
		log.Info(configLine(cfg))
		driverFlags.announced = true
	}
	if err != nil {
		return nil, err
	}
	return cfg, nil
}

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

// resolveSystemCA defaults to trusting the host's CA certificates unless
// config opts out.
func resolveSystemCA(cfg *Config) bool {
	if cfg.Relay.SystemCABundle != nil {
		return *cfg.Relay.SystemCABundle
	}
	return true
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

// addGuestFlag registers --guest on a command that selects a driver as a
// build does (build, shell, driver which).
func addGuestFlag(c *cobra.Command) {
	c.Flags().StringVar(&flagGuest, "guest", "",
		"what the build runs in, [vm:|container:]<os>[/<arch>], such as windows or "+
			"container:linux (default: WARDEN_GUEST, then [runtime] guest, then a VM "+
			"of this machine's own system, or the named driver's first guest)")
}

// addBuildLinkFlag registers --build-link on a command (build, shell, doctor).
func addBuildLinkFlag(c *cobra.Command) {
	c.Flags().StringVar(&flagBuildLink, "build-link", "",
		"advanced: the VM drivers' relay-to-build link, a /30 "+
			"(default: [vm] build_link, then "+buildlink.DefaultCIDR+")")
}

// resolveBuildLink returns the build link and where it came from: the flag,
// then [vm] build_link (already checked at load), then the default. The flag
// is checked here, before any driver work.
func resolveBuildLink(cfg *Config) (buildlink.Link, string, error) {
	if flagBuildLink != "" {
		link, err := checkBuildLink(flagBuildLink)
		if err != nil {
			return buildlink.Link{}, "", driver.Fixable(
				fmt.Sprintf("pass --build-link a valid /30, e.g. --build-link %s",
					exampleBuildLink),
				"--build-link: %v", err)
		}
		return link, "--build-link", nil
	}
	if cfg.VM.BuildLink != "" {
		link, err := checkBuildLink(cfg.VM.BuildLink)
		if err != nil {
			return buildlink.Link{}, "", driver.Fixable("",
				"[vm] build_link in %s: %v", cfg.VM.BuildLinkSource, err)
		}
		return link, cfg.VM.BuildLinkSource, nil
	}
	return buildlink.Default(), "default", nil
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
	if sd.bin != nil {
		out, _ := filepath.Abs(req.OutputDir)
		if err := checkUTF8Paths(map[string]string{"context": req.ContextDir,
			"output": out, "temporary": req.TempDir}); err != nil {
			return nil, err
		}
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
	if p.sd.bin != nil {
		probe.Contract = p.sd.bin.contract
		return p.sd.bin.probeRun(probe)
	}
	// The probe is given a copy, so that what it resolves (a VM driver's
	// resolvers) is resolved again by the run.
	probeReq := *p.req
	_, err := callLinkedRun(context.Background(), p.sd.linked, p.sd.name(), p.cfg,
		&probeReq, probe, nil)
	return err
}

// newRecord is the record of the build p prepares (DRV-59): a driver binary's
// path and digest, or for a linked driver warden's own path.
func newRecord(p *prepared) buildRecord {
	rec := buildRecord{
		Driver: p.sd.name(), ID: p.id, Path: p.sd.found.Path, Linked: p.sd.linked != nil,
		Contract: contractVersion, TempDir: p.req.TempDir,
		StageDir: stageDir(p.req.TempDir, p.id), ConfigFile: absConfigFile(p.cfg),
		Args: driverFlags.argsFor("run"),
	}
	if p.sd.bin != nil {
		rec.Contract = p.sd.bin.contract
		rec.SHA256, _ = fileSHA256(p.sd.found.Path)
	}
	return rec
}

// absConfigFile is the absolute path of the config file warden read, or ""
// when it read none.
func absConfigFile(cfg *Config) string {
	if cfg.File == "" {
		return ""
	}
	if abs, err := filepath.Abs(cfg.File); err == nil {
		return abs
	}
	return cfg.File
}

func runBuild(c *cobra.Command, args []string) error {
	p, err := prepare(c, args, driver.ModeBuild)
	if err != nil {
		return err
	}
	out, err := runSequence(p, driver.ModeBuild)
	p.done(out.leftovers)
	if err != nil {
		return err
	}
	return reportBuild(out, p.req)
}

func runShell(c *cobra.Command, args []string) error {
	p, err := prepare(c, args, driver.ModeShell)
	if err != nil {
		return err
	}
	out, err := runSequence(p, driver.ModeShell)
	p.done(out.leftovers)
	if err != nil {
		return err
	}
	return reportShell(out)
}

// exitStatusError ends warden with that exit code, the outcome already
// reported.
type exitStatusError int

func (e exitStatusError) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

// Exit codes for build outcomes the user caused rather than warden: a
// --timeout expiring (as timeout(1) reports it) and an interrupt (128+SIGINT).
const (
	exitTimedOut    = 124
	exitInterrupted = 130
)
