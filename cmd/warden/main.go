package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/buildlink"
	"github.com/buildwarden/buildwarden/internal/build"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/console"
	"github.com/buildwarden/buildwarden/internal/drivers"
)

var version = "dev"

var (
	flagConfig  string
	flagDriver  string
	flagVerbose bool
	flagColor   string

	// flagBuild are the flags of a build and a shell, but for the guest, which
	// driver which has too.
	flagBuild build.Flags
	flagGuest string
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
		"driver to run: "+driver.OrList(config.KnownDrivers)+", with @<version> for one "+
			"version, or the name or path of another driver binary (default: the "+
			"first installed one that fits the guest and this machine, else the "+
			"first a build can download; see 'warden "+
			"driver which')")
	rootCmd.PersistentFlags().BoolVarP(&flagVerbose, "verbose", "v", false,
		"verbose output")
	rootCmd.PersistentFlags().StringVar(&flagColor, "color", "",
		"color output (auto, always, never)")

	for _, c := range []*cobra.Command{buildCmd, shellCmd} {
		f := c.Flags()
		f.StringVar(&flagBuild.Capture, "capture", "",
			"capture payloads (none, headers, bodies, all)")
		f.StringVarP(&flagBuild.Output, "output", "o", "",
			"output directory for build results (default: warden-output)")
		f.BoolVar(&flagBuild.NoCompress, "no-compress", false,
			"disable zstd compression of the ledger and CA certificate")
		f.StringVar(&flagBuild.Timeout, "timeout", "",
			"maximum build duration (e.g., 10m, 1h)")
		f.StringVar(&flagBuild.Dockerfile, "dockerfile", "",
			"Containerfile to build, in a container only (default: "+
				"WARDEN_DOCKERFILE, then dockerfile in warden.toml)")
		f.StringVar(&flagBuild.Script, "script", "",
			"script to run as the build (default: WARDEN_SCRIPT, then script in "+
				"warden.toml)")
		f.StringVar(&flagBuild.Image, "image", "",
			"what the script runs in: an image reference for a container; for a VM, "+
				"an image the driver prepares, such as ubuntu:24.04, or a disk "+
				"image file (default: WARDEN_IMAGE, then image in warden.toml)")
		f.BoolVar(&flagBuild.NoAutoPrepare, build.FlagNoPrepare, false,
			"prepare no image: stop when the build's is not prepared on this "+
				"machine (VM drivers; default: [vm] auto_prepare)")
		f.BoolVar(&flagBuild.AutoUpdate, build.FlagUpdate, false,
			"look for newer media of the build's named or default image first (VM "+
				"drivers; default: [vm] auto_update)")
		addGuestFlag(c)
		f.IntVar(&flagBuild.CPUs, "cpus", 0,
			"build VM vCPUs (VM drivers; default per driver)")
		f.IntVar(&flagBuild.MemoryMB, "memory", 0,
			"build VM memory in MiB (VM drivers; default per driver)")
		f.BoolVar(&flagBuild.KeepVMs, "keep-vms", false,
			"leave VMs, disks and the work dir in place for inspection (VM drivers)")
		f.StringVar(&flagBuild.TempDir, "tmpdir", "",
			"directory to create each build's private work dir in "+
				"(default: the OS temp dir)")
		addBuildLinkFlag(c)
	}
	buildCmd.Flags().BoolVarP(&flagBuild.Quiet, "quiet", "q", false,
		"do not echo the guest build console (still captured to build-output.log)")

	rootCmd.AddCommand(buildCmd)
	rootCmd.AddCommand(shellCmd)
}

func main() {
	rootCmd.SetFlagErrorFunc(flagError)
	fixableArgs(rootCmd)
	if err := execute(os.Args[1:]); err != nil {
		var es console.ExitStatusError
		if errors.As(err, &es) {
			os.Exit(int(es))
		}
		// cobra reports an unknown subcommand as a plain error.
		if strings.HasPrefix(err.Error(), "unknown command ") {
			err = driver.Fixable("see 'warden --help'", "%v", err)
		}
		var fe *driver.FixableError
		if errors.As(err, &fe) {
			console.Log.ErrorWithFix(err, fe.Fix)
			os.Exit(1)
		}
		var de *drivers.Error
		if errors.As(err, &de) {
			de.Report()
			os.Exit(1)
		}
		console.LogError(err)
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
// driver it selects is found later (SelectDriver), after the caller has said
// which file it read: the file can be a repository's.
func resolveConfig() (*config.Config, error) {
	cfg, err := config.Load(rootFlagChanged("config"), flagConfig)
	if err != nil {
		return nil, err
	}
	// A background image prepare this run starts reads the same file.
	driver.ConfigFile = cfg.File

	if flagDriver != "" {
		cfg.Runtime.Driver, cfg.Runtime.DriverSource = flagDriver, config.SourceFlag
	}
	// The scan's value, which checkScan holds the parsed one to: the flag is
	// not every command's.
	if driverFlags.guestGiven {
		cfg.Runtime.Guest, cfg.Runtime.GuestSource = driverFlags.guestValue,
			config.SourceGuestFlag
	}
	if flagVerbose {
		cfg.Output.Verbose = true
	}
	if flagColor != "" {
		cfg.Output.Color = flagColor
	}
	console.SetColorMode(cfg.Output.Color)
	return cfg, nil
}

// announcedConfig is resolveConfig for the commands that say on stderr which
// config file they read, before any other line. doctor says it in its
// report instead. A load that fails prints its error, which names the file.
func announcedConfig() (*config.Config, error) {
	cfg, err := resolveConfig()
	if err != nil {
		return nil, err
	}
	driverFlags.Announce(cfg)
	return cfg, nil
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
	c.Flags().StringVar(&flagBuild.BuildLink, "build-link", "",
		"advanced: the VM drivers' relay-to-build link, a /30 "+
			"(default: [vm] build_link, then "+buildlink.DefaultCIDR+")")
}

// lineFlags are the flags of the line of c, a build or a shell, as parsed.
func lineFlags(c *cobra.Command) *build.Flags {
	flagBuild.Changed, flagBuild.DriverArgs = c.Flags().Changed, driverFlags.TypedFlags
	return &flagBuild
}

// prepareLine readies the build or shell of the command line c with args.
func prepareLine(c *cobra.Command, args []string, mode string) (*build.Prepared, error) {
	cfg, err := announcedConfig()
	if err != nil {
		return nil, err
	}
	return build.Prepare(cfg, &driverFlags.Chooser, lineFlags(c),
		build.Line{Name: c.CommandPath(), Args: args, Mode: mode})
}

func runBuild(c *cobra.Command, args []string) error {
	p, err := prepareLine(c, args, driver.ModeBuild)
	if err != nil {
		return err
	}
	out, err := build.Run(p, driver.ModeBuild)
	p.Done(out.Leftovers)
	if err != nil {
		return err
	}
	return build.ReportBuild(out, p.Req)
}

func runShell(c *cobra.Command, args []string) error {
	p, err := prepareLine(c, args, driver.ModeShell)
	if err != nil {
		return err
	}
	out, err := build.Run(p, driver.ModeShell)
	p.Done(out.Leftovers)
	if err != nil {
		return err
	}
	return build.ReportShell(out)
}
