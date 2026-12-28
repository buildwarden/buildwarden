package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/buildlink"
	"github.com/buildwarden/buildwarden/driver/firecracker"
	"github.com/buildwarden/buildwarden/driver/hyperv"
	"github.com/buildwarden/buildwarden/driver/qemu"
)

// Host commands, the same shape for every driver:
//
//	warden doctor --driver <d>   read-only preflight; non-zero exit when blocked
//	warden setup  --driver <d>   one-time, idempotent host preparation
//
// Driver-specific machinery with no analog elsewhere (the Hyper-V privileged
// helper service) stays under `warden hyperv`.

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Preflight the host for the selected driver",
	Long: `Read-only preflight for the selected driver: the one named (--driver,
WARDEN_DRIVER or the config file), else the one a build would use. The
report's first line says which config file was read and how it was chosen
(--config, WARDEN_CONFIG, or ./warden.toml found in the working directory).
With no driver named, the next line says which driver was selected.

  finch, podman, docker
             the container runtime of that name is installed and running
  qemu       qemu-system-* and qemu-img are on PATH; relay VM assets exist
  vz         Apple Silicon macOS; warden-driver-vz built with cgo and signed
             with the virtualization entitlement
  hyperv     hypervisor and management stack present; which privilege tier this
             process holds and which operations run, delegate, or are blocked
  firecracker  /dev/kvm, the firecracker binary and boot assets, network slots
             owned by this user and their sysctls, an off-host resolver,
             reflink on the cache, orphaned VMMs; run as root it also checks
             the bridge table, WARDEN-FC rules and FORWARD policy

Every VM driver also reports its build link (the relay-to-build /30, from
--build-link, [vm] build_link or the default) and where it came from, whether
a host interface overlaps it, and the state of each launcher asset's
link-channel stamp (current, missing or stale, with the one-time rebuild).
A missing or stale stamp fails doctor on the hyperv relay boot VHDX and the
vz prepared image, which every build uses; on the qemu and firecracker
direct-boot initramfs it is reported only. Each VM driver also prints the
relay's upstream resolvers and their source ([vm] dns, or the host's), or
the refusal a build would get, which fails doctor. With [vm] upstream_allow
set, it prints the private addresses builds may reach through the relay.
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
doctor.
With finch, podman or docker, a relay image that is not shaped
like an image reference fails doctor with the error a build would get, and so
does a setting of the old container driver.

Exits non-zero when a required capability is unmet, so it is usable as a CI
or agent gate.`,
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
		c, err := selectDriver(cfg)
		if err != nil {
			return err
		}
		c.reportUnnamed(cfg.Output.Verbose, func(l string) { fmt.Fprintln(out, l) })
		sd := c.sd
		drv := sd.name()
		if err := checkOldSettings(cfg, drv); err != nil {
			return err
		}
		if flagBuildLink != "" && !sd.caps().vm() {
			return driver.Fixable("", "--build-link requires a VM driver "+
				"(--driver qemu, vz, hyperv or firecracker)")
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
		if sd.bin != nil {
			failed, err := doctorBinary(out, cfg, sd, blocked)
			if failed {
				os.Exit(1)
			}
			return err
		}
		set, err := linkedSettings(cfg, sd, "doctor")
		if err != nil {
			return err
		}
		var link buildlink.Link
		var vmDNS []netip.Addr
		if isVMDriver(drv) {
			var source string
			if link, source, err = resolveBuildLink(cfg); err != nil {
				return err
			}
			if driver.ReportBuildLink(out, link, source, launcherStamps(drv)) {
				blocked = true
			}
			vmDNS = cfg.VM.DNSAddrs
		}
		switch drv {
		case "hyperv":
			detected := hyperv.Detect(hypervNetwork(set))
			if hyperv.Doctor(out, detected, link, vmDNS) || blocked {
				os.Exit(1)
			}
			return nil
		case "firecracker":
			if firecracker.Doctor(out, link, vmDNS) || blocked {
				os.Exit(1)
			}
			return nil
		case "qemu":
			if err = qemu.Preflight(); err == nil &&
				driver.ReportResolvers(out, qemu.Resolvers, link, vmDNS) {
				blocked = true
			}
		}
		if err != nil {
			return err
		}
		if blocked {
			os.Exit(1)
		}
		fmt.Fprintln(out, "ok")
		return nil
	},
}

var setupCmd = &cobra.Command{
	Use:   "setup",
	Short: "Prepare the host for the selected driver (one time, idempotent)",
	Long: `One-time, idempotent host preparation for the selected driver: the one
named (--driver, WARDEN_DRIVER or the config file), else the one a build would
use.

  hyperv   create the durable network builds reuse: --slots Private build
           switches (default 4, at most 64) named <network>-0 to
           <network>-<N-1> (--network, default warden-dev), one per
           concurrent build, plus an Internal NAT switch, host IP and NAT
           rule for relay egress, which every build uses. Slot switches
           above N with nothing attached are removed; the single <network>
           Private switch of earlier setups is retired when nothing is
           attached to it. Either refuses, naming the VMs, when one is in
           use. Run from an elevated terminal; afterwards builds run as a
           Hyper-V Administrators member with no elevation. Existing
           resources are verified, not recreated.
  firecracker  as root (sudo), create --slots network slots (default 16, at
           most 256) owned by the invoking user: a bridge and three TAPs
           each, their sysctls, the warden_fc bridge table and the WARDEN-FC
           iptables chains. Refuses, printing the fix, on a host whose filter
           FORWARD policy is ACCEPT or whose firewalld or nftables would drop
           the relays' traffic. Runtime state: re-run after every reboot.

Other drivers need no host setup; their base images are prepared with
'warden image prepare'.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := announcedConfig()
		if err != nil {
			return err
		}
		c, err := selectDriver(cfg)
		if err != nil {
			return err
		}
		c.reportUnnamed(cfg.Output.Verbose, log.Info)
		sd := c.sd
		if sd.bin != nil {
			return setupBinary(cfg, sd)
		}
		var set driver.Settings
		if sd.lists("setup") {
			if set, err = linkedSettings(cfg, sd, "setup"); err != nil {
				return err
			}
		}
		slots, _ := settingInt(set, "slots")
		if sd.name() == "firecracker" {
			return firecracker.RunSetup(cmd.OutOrStdout(),
				firecracker.SetupOptions{Slots: slots})
		}
		if sd.name() != "hyperv" {
			fmt.Fprintf(cmd.OutOrStdout(),
				"--driver %s needs no host setup; "+
					"prepare a base image with 'warden image prepare'\n",
				sd.name())
			return nil
		}
		link, _, err := resolveBuildLink(cfg)
		if err != nil {
			return err
		}
		natPrefix, _ := set.String("nat-prefix")
		hostIP, _ := set.String("host-ip")
		return hyperv.RunSetup(cmd.Context(), cmd.OutOrStdout(), hyperv.SetupOptions{
			BuildLink:  link,
			SwitchName: hypervNetwork(set),
			NATPrefix:  natPrefix,
			HostIP:     hostIP,
			Slots:      slots,
			Verbose:    cfg.Output.Verbose,
		})
	},
}

var hypervCmd = &cobra.Command{
	Use:   "hyperv",
	Short: "Hyper-V privileged helper service (Windows host)",
}

var hypervServiceCmd = &cobra.Command{
	Use:   "service",
	Short: "Manage the privileged Hyper-V helper service (LocalSystem)",
	Long: `The privileged helper is a LocalSystem Windows service that performs ONLY
host network standup (New-VMSwitch / New-NetNat / New-NetIPAddress) on behalf of
non-elevated builds, over a named pipe ACL'd to Administrators and Hyper-V
Administrators. With it installed, 'warden build --driver hyperv' runs entirely
without elevation and stands up a fresh isolated network per build (no shared
durable switch). VM lifecycle always runs in-process; only network standup is
delegated.`,
}

func init() {
	addBuildLinkFlag(doctorCmd)

	hypervServiceCmd.AddCommand(&cobra.Command{
		Use:   "install",
		Short: "Install and start the privileged helper service (run once, elevated)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runServiceOp(cmd.OutOrStdout(), "install",
				"privileged Hyper-V helper installed and started.",
				hyperv.InstallService)
		},
	})
	hypervServiceCmd.AddCommand(&cobra.Command{
		Use:   "uninstall",
		Short: "Stop and remove the privileged helper service (elevated)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runServiceOp(cmd.OutOrStdout(), "uninstall",
				"privileged Hyper-V helper removed.",
				hyperv.UninstallService)
		},
	})
	hypervServiceCmd.AddCommand(&cobra.Command{
		Use: "run",
		Short: "Run the privileged helper " +
			"(invoked by the SCM; or in a console to smoke-test)",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			return runServiceOp(cmd.OutOrStdout(), "run", "",
				func() error { return hyperv.RunService(ctx) })
		},
	})
	hypervCmd.AddCommand(hypervServiceCmd)

	rootCmd.AddCommand(doctorCmd)
	rootCmd.AddCommand(setupCmd)
	rootCmd.AddCommand(hypervCmd)
}

// launcherStamps lists the linked driver's launcher assets that carry a
// link-channel stamp.
func launcherStamps(drv string) []driver.LauncherStamp {
	switch drv {
	case "qemu":
		return qemu.LauncherStamps()
	case "firecracker":
		return firecracker.LauncherStamps()
	case "hyperv":
		return hyperv.LauncherStamps()
	}
	return nil
}

// hypervNetwork is the durable switch a Hyper-V build reuses: hyperv's
// network setting (--network, [driver.hyperv] network or its old name),
// else the default.
func hypervNetwork(set driver.Settings) string {
	if v, _ := set.String("network"); v != "" {
		return v
	}
	return hyperv.DefaultDevSwitch
}

// settingInt is an integer setting of set, which may be nil for a command
// the driver does not list.
func settingInt(set driver.Settings, name string) (int, bool) {
	if set == nil {
		return 0, false
	}
	return set.Int(name)
}

// runServiceOp runs a privileged-helper lifecycle operation and reports it. The
// operation is taken as a func value, not called inline, so the always-failing
// non-Windows stubs are not folded into an always-true error check
// (staticcheck SA4023); the platform split stays in the hyperv package.
func runServiceOp(out io.Writer, label, okMsg string, op func() error) error {
	if err := op(); err != nil {
		return fmt.Errorf("hyperv service %s: %w", label, err)
	}
	if okMsg != "" {
		fmt.Fprintln(out, okMsg)
	}
	return nil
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
