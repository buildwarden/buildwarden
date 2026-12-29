package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
)

var driverInstallCmd = &cobra.Command{
	Use:   "install <name>[@<version>]...",
	Args:  cobra.MinimumNArgs(1),
	Short: "Install drivers from a registry",
	Long: `Install each named driver from the first registry that has it: the newest
version for this machine, or the one given. The registries are BuildWarden's own
(https://buildwarden.github.io/buildwarden-registry), or those WARDEN_REGISTRIES
names in its place.

A build, a shell, warden setup and warden image prepare install the driver they
need by themselves, unless [drivers] install or WARDEN_DRIVER_INSTALL is "never".

A driver that is installed already is left as it is. A version given by number
replaces it, and so does warden driver upgrade; neither does while a build of
yours uses the driver, or while warden clean still needs it. The builds of other
users, root's included, are not checked: in a folder that several users share,
see first that nobody's build needs the driver.

The driver's file is compared with the digest its registry lists, when it lists
one, and is then run once, to compare what it says of itself with what the
registry says. A file that differs is removed and is not installed. Installing a
driver is trusting its registry: a driver runs on this machine with your rights.

A released warden installs a pre-release only when it is given by number.`,
	Example: `  warden driver install qemu
  warden driver install qemu@1.2.0 podman
  WARDEN_REGISTRIES=https://example.com/drivers warden driver install qemu`,
	RunE: runDriverInstall,
}

var driverUninstallCmd = &cobra.Command{
	Use:   "uninstall <name>[@<version>]",
	Args:  cobra.ExactArgs(1),
	Short: "Remove an installed driver",
	Long: `Remove a driver that warden driver install installed. With a version it is
removed only if that version is the one installed.

It is not removed while a build of yours uses it, or while warden clean still
needs it. The builds of other users, root's included, are not checked: in a
folder that several users share, see first that nobody's build needs the driver.

It says what builds use for the name from then on. It does not remove a driver on
PATH or beside warden.`,
	RunE: runDriverUninstall,
}

func init() {
	driverCmd.AddCommand(driverInstallCmd, driverUninstallCmd)
}

func runDriverInstall(cmd *cobra.Command, args []string) error {
	ctx, stop := interruptible(cmd)
	defer stop()
	m, err := newDriverManager(ctx, "install")
	if err != nil {
		return err
	}
	reqs, err := parseDriverRequests(args)
	if err != nil {
		return err
	}
	for _, r := range reqs {
		if err := refuseRetired(r.name, "install"); err != nil {
			return err
		}
	}
	if err := m.withRegistries(); err != nil {
		return err
	}
	for _, r := range reqs {
		if err := m.install(r); err != nil {
			return m.ended(err)
		}
	}
	return nil
}

func runDriverUninstall(cmd *cobra.Command, args []string) error {
	ctx, stop := interruptible(cmd)
	defer stop()
	m, err := newDriverManager(ctx, "uninstall")
	if err != nil {
		return err
	}
	reqs, err := parseDriverRequests(args)
	if err != nil {
		return err
	}
	return m.ended(m.uninstall(reqs[0]))
}

// newDriverManager checks what the five commands have in common, before any of
// them reads or changes a thing.
func newDriverManager(ctx context.Context, command string) (*driverManager, error) {
	cfg, err := announcedConfig()
	if err != nil {
		return nil, err
	}
	if flagDriver != "" {
		return nil, driver.Fixable("give the driver's name as an argument",
			"warden driver %s takes no --driver", command)
	}
	if err := checkDriverKeys(cfg); err != nil {
		return nil, err
	}
	folder, err := hostDriverFolder()
	if err != nil {
		return nil, err
	}
	if folder.sudo {
		return nil, driver.Fixable("run it without sudo: sudo warden finds your drivers; "+
			"for a folder of the whole machine give sudo "+envDriverDir+"=<directory>",
			"drivers are installed for one user, and this is sudo")
	}
	return folderManager(ctx, folder)
}

var flagDriverOutdatedJSON bool

var driverRefreshCmd = &cobra.Command{
	Use:   "refresh",
	Args:  cobra.NoArgs,
	Short: "Read the registries again",
	Long: `Read again, from the registries (BuildWarden's own, or those of
WARDEN_REGISTRIES), what they say of each
installed driver and of each driver warden has a copy of. warden driver outdated
and warden driver upgrade work from those copies. It installs nothing.

A driver whose registry fails is named and the others are read; the exit code is
then 1, and warden keeps the copy it had.`,
	RunE: runDriverRefresh,
}

var driverOutdatedCmd = &cobra.Command{
	Use:   "outdated",
	Args:  cobra.NoArgs,
	Short: "List the installed drivers that have a newer version",
	Long: `List the installed drivers for which their registry has a newer version that
warden driver upgrade would install, from warden's copy of what the registry
said. The last line says when that was read: warden driver refresh reads it again.

It covers the drivers that warden driver install installed. One it cannot
compare is named on stderr: a driver whose version is not a semantic version, or
that no registry has.`,
	RunE: runDriverOutdated,
}

var driverUpgradeCmd = &cobra.Command{
	Use:   "upgrade [<name>...]",
	Short: "Install the newest version of the installed drivers",
	Long: `Install the newest version of each named driver, or of every installed one, when
its registry has a newer one than is installed. It works from warden's copy of
what the registry said, as warden driver outdated does: run warden driver refresh
first for what the registry has now.

A driver that a build of yours uses, or that warden clean still needs, is not
replaced. The builds of other users, root's included, are not checked: in a
folder that several users share, see first that nobody's build needs the driver.`,
	RunE: runDriverUpgrade,
}

func init() {
	driverOutdatedCmd.Flags().BoolVar(&flagDriverOutdatedJSON, "json", false,
		"print one JSON object")
	driverCmd.AddCommand(driverRefreshCmd, driverOutdatedCmd, driverUpgradeCmd)
}

// interruptible is cmd's context, which ends when the user stops warden, so
// that what a command was fetching is removed.
func interruptible(cmd *cobra.Command) (context.Context, context.CancelFunc) {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	return signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
}

// newRegistryManager is newDriverManager with the registries read.
func newRegistryManager(ctx context.Context, command string) (*driverManager, error) {
	m, err := newDriverManager(ctx, command)
	if err != nil {
		return nil, err
	}
	return m, m.withRegistries()
}

func runDriverRefresh(cmd *cobra.Command, _ []string) error {
	ctx, stop := interruptible(cmd)
	defer stop()
	m, err := newRegistryManager(ctx, "refresh")
	if err != nil {
		return err
	}
	names := m.installedNames()
	for _, r := range m.regs {
		for _, n := range m.copies.Names(r) {
			if driverNameRE.MatchString(n) {
				names = append(names, n)
			}
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	if len(names) == 0 {
		log.Info("nothing to read again: no driver is installed, and there is no copy " +
			"of what a registry said")
		return nil
	}
	failed := false
	for _, n := range names {
		got, err := m.owner(n, true)
		var none *noRegistryHasError
		switch {
		case err != nil && ctx.Err() != nil:
			return m.ended(err)
		case errors.As(err, &none):
			log.Info("read " + n + ": no registry has it")
		case err != nil:
			failed = true
			log.Error(driver.EscapeOutside(n + " was not read: " + err.Error()))
		default:
			log.Info("read " + n + ": " + got.Registry.String())
		}
	}
	if failed {
		return exitStatusError(1)
	}
	return nil
}

func runDriverOutdated(cmd *cobra.Command, _ []string) error {
	ctx, stop := interruptible(cmd)
	defer stop()
	m, err := newRegistryManager(ctx, "outdated")
	if err != nil {
		return err
	}
	var cs []comparison
	failed := false
	for _, n := range m.installedNames() {
		c, err := m.compare(n)
		if err != nil && ctx.Err() != nil {
			return m.ended(err)
		}
		if err != nil {
			failed = true
			log.Error(driver.EscapeOutside(n + " was not compared: " + err.Error()))
			continue
		}
		if c.note != "" {
			log.Info(driver.EscapeOutside(c.note))
		}
		cs = append(cs, c)
	}
	out := cmd.OutOrStdout()
	if flagDriverOutdatedJSON {
		err = printOutdatedJSON(out, cs)
	} else {
		m.printOutdated(out, cs, failed)
	}
	if err == nil && failed {
		return exitStatusError(1)
	}
	return err
}

// outdatedDriver is one entry of driver outdated --json.
type outdatedDriver struct {
	Name      string    `json:"name"`
	Installed string    `json:"installed"`
	Newest    string    `json:"newest"`
	Registry  string    `json:"registry"`
	ReadAt    time.Time `json:"read_at"`
}

func printOutdatedJSON(w io.Writer, cs []comparison) error {
	list := []outdatedDriver{}
	for _, c := range cs {
		if c.newer != nil {
			list = append(list, outdatedDriver{Name: c.cur.name,
				Installed: c.cur.desc.Version, Newest: c.newer.Version,
				Registry: c.got.Registry.String(), ReadAt: c.got.At})
		}
	}
	data, err := json.Marshal(map[string]any{"drivers": list})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(data))
	return err
}

func (m *driverManager) printOutdated(w io.Writer, cs []comparison, failed bool) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	rows := 0
	for _, c := range cs {
		if c.newer == nil {
			continue
		}
		if rows == 0 {
			fmt.Fprintln(tw, "NAME\tINSTALLED\tNEWEST\tREGISTRY")
		}
		rows++
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", c.cur.name, c.cur.desc.Version,
			c.newer.Version, driver.EscapeOutside(c.got.Registry.String()))
	}
	_ = tw.Flush()
	read := asRead(cs)
	switch {
	case len(cs) == 0 && !failed:
		fmt.Fprintln(w, m.noneInstalled())
	case rows == 0 && read != "" && !failed:
		fmt.Fprintln(w, allNewest)
	}
	if read != "" {
		fmt.Fprintln(w, read)
	}
}

func runDriverUpgrade(cmd *cobra.Command, args []string) error {
	ctx, stop := interruptible(cmd)
	defer stop()
	m, err := newDriverManager(ctx, "upgrade")
	if err != nil {
		return err
	}
	for _, n := range args {
		if err := checkDriverName(n); err != nil {
			return err
		}
		if err := refuseRetired(n, "upgrade"); err != nil {
			return err
		}
		path := filepath.Join(m.env.installDir, driverFileName(n, m.env.windows))
		if _, err := os.Lstat(path); err != nil {
			return m.notInFolder(n, "warden driver install "+n)
		}
	}
	if err := m.withRegistries(); err != nil {
		return err
	}
	return m.ended(m.upgrade(args))
}
