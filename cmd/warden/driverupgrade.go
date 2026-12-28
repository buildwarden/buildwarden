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
	"github.com/buildwarden/buildwarden/driver/registry"
)

// warden driver refresh, outdated and upgrade: the installed drivers against
// warden's copies of what the registries said. Only refresh reads a registry
// that there is a copy of.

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

// installedNames are the names of the drivers in the folder.
func (m *driverManager) installedNames() []string {
	return namesIn([]string{m.env.installDir}, m.env.windows)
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

// comparison is an installed driver against what its registry has.
type comparison struct {
	cur installedDriver
	// got is what the registry said, with no File when none was read.
	got registry.Reading
	// newer is the entry to upgrade to, nil when there is none.
	newer *registry.Entry
	// note is why the driver cannot be compared, and is left as it is.
	note string
}

// compare holds the installed driver called name to its registry's copy. The
// error is a registry that failed, or a folder that cannot be read.
func (m *driverManager) compare(name string) (comparison, error) {
	cur, err := m.installed(name)
	c := comparison{cur: cur}
	switch {
	case err != nil:
		return c, err
	case !cur.there:
		return c, m.notInFolder(name, "warden driver install "+name)
	case cur.err != nil:
		c.note = cur.unusable().Error()
		return c, nil
	case !registry.ValidVersion(cur.desc.Version):
		c.note = fmt.Sprintf("%s is not compared: %q is not a semantic version", name,
			cur.desc.Version)
		return c, nil
	}
	got, err := m.owner(name, false)
	var none *noRegistryHasError
	if errors.As(err, &none) {
		c.note = cur.String() + " is not compared: " + err.Error()
		return c, nil
	}
	if err != nil {
		return c, err
	}
	c.got = got
	e, ok := got.File.Newest(m.platform(), []int{contractVersion}, m.pre)
	if ok && registry.CompareVersions(e.Version, cur.desc.Version) > 0 {
		c.newer = &e
	}
	return c, nil
}

const allNewest = "every installed driver is the newest its registry has"

// asRead says how old what a command worked from is, the oldest of cs, and
// nothing when it read no registry's file.
func asRead(cs []comparison) string {
	var oldest time.Time
	for _, c := range cs {
		if at := c.got.At; !at.IsZero() && (oldest.IsZero() || at.Before(oldest)) {
			oldest = at
		}
	}
	if oldest.IsZero() {
		return ""
	}
	return "as read on " + oldest.Local().Format("2006-01-02 15:04") +
		": warden driver refresh reads the registries again"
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

func (m *driverManager) noneInstalled() string {
	return "no driver is installed in " + driver.EscapeOutside(m.env.installDir)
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

// upgrade installs the newest entry of each of names, or of every installed
// driver, that is newer than what is installed. The first that fails stops,
// and those before it stay.
func (m *driverManager) upgrade(names []string) error {
	if len(names) == 0 {
		if names = m.installedNames(); len(names) == 0 {
			log.Info(m.noneInstalled())
			return nil
		}
	}
	var cs []comparison
	for _, n := range names {
		c, err := m.compare(n)
		if err != nil {
			return err
		}
		cs = append(cs, c)
		switch {
		case c.note != "":
			log.Info(driver.EscapeOutside(c.note + "; it is left as it is"))
		case c.newer == nil:
			log.Info(c.cur.String() + " is the newest that " +
				c.got.Registry.String() + " has for this warden")
		default:
			if _, err := m.place(c.got.Registry, *c.newer,
				driverRequest{n, c.newer.Version}, false); err != nil {
				return err
			}
		}
	}
	if read := asRead(cs); read != "" {
		log.Info(read)
	}
	return nil
}
