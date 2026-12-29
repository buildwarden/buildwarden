package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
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
			fmt.Fprintln(out, configLine(cfg))
		}
		if err != nil {
			return err
		}
		c, err := selectDriver(cfg, reachRegistry)
		if err != nil {
			return err
		}
		if c.sd.offer != nil {
			return c.notInstalledDoctor(cfg)
		}
		c.reportUnnamed(cfg.Output.Verbose, func(l string) { fmt.Fprintln(out, l) })
		sd := c.sd
		if err := checkOldSettings(cfg, sd.name()); err != nil {
			return err
		}
		if flagBuildLink != "" && !sd.caps().vm() {
			return driver.Fixable("", "--build-link requires a driver that "+
				"runs virtual machines")
		}
		blocked, err := doctorUpstreamCAs(out, cfg)
		if err != nil {
			return err
		}
		if sd.caps().vm() {
			if err := doctorUpstreamAllow(out, cfg); err != nil {
				return err
			}
		}
		doctorTrailing(out, cfg)
		failed, err := doctorBinary(out, cfg, sd, blocked)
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
		c, err := selectDriver(cfg, reachInstall)
		if err != nil {
			return err
		}
		c.reportUnnamed(cfg.Output.Verbose, log.Info)
		return setupBinary(cfg, c.sd)
	},
}

func init() {
	addBuildLinkFlag(doctorCmd)

	rootCmd.AddCommand(doctorCmd)
	rootCmd.AddCommand(setupCmd)
}

// hostRequest is the request of doctor and setup for a driver binary:
// {contract, vm, config_file, args, verbose}. vm carries the build link and
// [vm] dns, so that the driver's doctor reports the link and the resolvers a
// build would use.
func hostRequest(cfg *Config, sd *selectedDriver, command string) (map[string]any,
	error) {
	req := withConfig(map[string]any{"contract": sd.bin.contract,
		"args":    driverFlags.argsFor(command),
		"verbose": cfg.Output.Verbose}, absConfigFile(cfg))
	if sd.caps().vm() {
		link, source, err := resolveBuildLink(cfg)
		if err != nil {
			return nil, err
		}
		vm := map[string]any{"build_link": link.String(), "build_link_source": source,
			"dns": vmDNSStrings(cfg)}
		if source == "default" {
			vm["build_link"] = ""
		}
		req["vm"] = vm
	}
	return req, nil
}

// doctorBinary runs a driver binary's doctor after warden's own part of the
// report; blocked is whether warden's part blocks a build. It reports
// whether doctor fails, which it does when either part blocks (UX-09), and
// prints ok to out only when neither does: a blocked doctor ends with no
// extra line. A driver that lists no doctor leaves warden's part to decide.
func doctorBinary(out io.Writer, cfg *Config, sd *selectedDriver, blocked bool) (bool,
	error) {
	if sd.bin.desc.lists("doctor") {
		req, err := hostRequest(cfg, sd, "doctor")
		if err != nil {
			return false, err
		}
		res, err := sd.bin.call("doctor", req, callOpts{})
		if err != nil {
			return false, err
		}
		var driverBlocked bool
		_ = json.Unmarshal(res["blocked"], &driverBlocked)
		blocked = blocked || driverBlocked
	}
	if !blocked {
		fmt.Fprintln(out, "ok")
	}
	return blocked, nil
}

// setupBinary runs a driver binary's setup. A driver that lists none needs
// no host setup, and one that prepares images is pointed at image prepare.
func setupBinary(cfg *Config, sd *selectedDriver) error {
	if !sd.bin.desc.lists("setup") {
		line := fmt.Sprintf("--driver %s needs no host setup", sd.name())
		if sd.bin.desc.lists("image-prepare") {
			line += "; prepare a base image with 'warden image prepare'"
		}
		fmt.Println(line)
		return nil
	}
	req, err := hostRequest(cfg, sd, "setup")
	if err != nil {
		return err
	}
	_, err = sd.bin.call("setup", req, callOpts{})
	return err
}

// vmDNSStrings is [vm] dns as a request's vm.dns carries it: the addresses
// in order, and an empty list when none is set.
func vmDNSStrings(cfg *Config) []string {
	dns := []string{}
	for _, a := range cfg.VM.DNSAddrs {
		dns = append(dns, a.String())
	}
	return dns
}
