package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/console"
	"github.com/buildwarden/buildwarden/internal/drivers"
)

// Host commands, the same shape for every driver:
//
//	warden doctor --driver <d>   read-only preflight; non-zero exit when blocked
//	warden setup  --driver <d>   one-time, idempotent host preparation

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Preflight the host for the selected driver",
	Long: `Read-only preflight for the selected driver: the one named (--driver,
WARDEN_DRIVER or the config file), else the one a build would use. The
report's first line says which config file was read and how it was chosen
(--config, WARDEN_CONFIG, or ./warden.toml found in the working directory).
With no driver named, the next line says which driver was selected.

The driver checks what its builds need of the host.

A driver that runs virtual machines also reports its build link (the
relay-to-build /30, from --build-link, [vm] build_link or the default) and
where it came from, and whether a host interface overlaps it. It prints the
relay's upstream resolvers and their source ([vm] dns, or the host's), or the
refusal a build would get, which fails doctor. With [vm] upstream_allow set, it
prints the private addresses builds may reach through the relay.
With [relay] trailing_download_timeout_seconds set, every driver's doctor
prints how long the relay waits at a build's completion for downloads.

With upstream CA paths configured (WARDEN_UPSTREAM_CA_CERTS, else [relay]
upstream_ca_certs), every driver's doctor reads them as a build would and
prints the same lines: each block or file that is skipped, with its reason,
and each path's count of certificates to send. A path a build would refuse
(it does not exist, cannot be read, gives no certificate, or gives a malformed
one unless [relay] malformed_ca_certs is "skip" or "allow") is BLOCKED and
fails doctor. It also reads the host's own CA certificates, which each build
sends to its relay, and prints how many are sent, from where, and how many
were left out; a host that has none to read, or one that is malformed, fails
doctor. So does a setting of the old container driver.

Exits non-zero when a required capability is unmet, so it is usable as a CI
or agent gate.

See "warden doctor --driver <name> --help" for what a driver does and takes.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := resolveConfig()
		out := cmd.OutOrStdout()
		if cfg != nil {
			fmt.Fprintln(out, config.FileLine(cfg))
		}
		if err != nil {
			return err
		}
		c, err := driverFlags.SelectDriver(cfg, drivers.ReachRegistry)
		if err != nil {
			return err
		}
		if c.Driver.Offer != nil {
			return c.NotInstalledDoctor(cfg)
		}
		c.ReportUnnamed(cfg.Output.Verbose, func(l string) { fmt.Fprintln(out, l) })
		sd := c.Driver
		if err := drivers.CheckOldSettings(cfg, sd.Name()); err != nil {
			return err
		}
		if flagBuild.BuildLink != "" && !sd.Caps().VM() {
			return driver.Fixable("", "--build-link requires a driver that "+
				"runs virtual machines")
		}
		blocked, err := config.DoctorUpstreamCAs(out, cfg)
		if err != nil {
			return err
		}
		if sd.Caps().VM() {
			if err := config.DoctorUpstreamAllow(
				out,
				cfg,
				flagBuild.BuildLink,
			); err != nil {
				return err
			}
		}
		config.DoctorTrailing(out, cfg)
		failed, err := drivers.HostCall{
			Config:    cfg,
			Driver:    sd,
			Args:      driverFlags.TypedFlags,
			BuildLink: flagBuild.BuildLink,
		}.Doctor(
			out,
			blocked,
		)
		if failed {
			os.Exit(1)
		}
		return err
	},
}

var setupCmd = &cobra.Command{
	Use:   "setup",
	Short: "Prepare the host for the selected driver (one time, idempotent)",
	Long: `One-time, idempotent host preparation for the selected driver: the one
named (--driver, WARDEN_DRIVER or the config file), else the one a build would
use. A driver that is not installed is downloaded first, as a build does.

A driver that needs no host setup says so; base images are prepared with
'warden image prepare'.

See "warden setup --driver <name> --help" for what a driver does and takes.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := announcedConfig()
		if err != nil {
			return err
		}
		c, err := driverFlags.SelectDriver(cfg, drivers.ReachInstall)
		if err != nil {
			return err
		}
		c.ReportUnnamed(cfg.Output.Verbose, console.Log.Info)
		return drivers.HostCall{
			Config: cfg,
			Driver: c.Driver,
			Args:   driverFlags.TypedFlags,
		}.Setup()
	},
}

func init() {
	addBuildLinkFlag(doctorCmd)

	rootCmd.AddCommand(doctorCmd)
	rootCmd.AddCommand(setupCmd)
}
