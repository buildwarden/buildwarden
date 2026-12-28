package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
)

var flagDriverListJSON bool

var driverCmd = &cobra.Command{
	Use:   "driver",
	Short: "Install drivers, and show the ones warden can find",
}

var driverListCmd = &cobra.Command{
	Use:   "list",
	Args:  cobra.NoArgs,
	Short: "List the drivers warden can find, and which file runs for each",
	Long: `List one entry per driver name: BuildWarden's own, found or not, and every
other warden-driver-<name> on PATH, installed with warden driver install or
beside warden. Each entry gives the driver's version, the file that would run and
where it was found (PATH, installed, beside-warden, or path when --driver or
WARDEN_DRIVER names the file), and beneath it every other copy in lookup order: the
ones an earlier copy shadows, and the ones that cannot be run (skipped). * marks
the driver that --driver, WARDEN_DRIVER or the config file names. A line under the
table is the folder drivers are installed in. No registry is read: a driver that is
not installed is "not found" here, though a build may download it.

It asks each driver shown for its version. One that does not answer has "-" and
the reason beneath it. With none named, warden driver which shows the driver a
build would use.`,
	RunE: runDriverList,
}

func init() {
	driverListCmd.Flags().BoolVar(&flagDriverListJSON, "json", false,
		"print one JSON object")
	driverCmd.AddCommand(driverListCmd)
	rootCmd.AddCommand(driverCmd)
}

func runDriverList(cmd *cobra.Command, _ []string) error {
	sel, notes := listedSelection()
	env, err := hostLookupEnv()
	if err != nil {
		return err
	}
	var splitErr error
	if sel != nil {
		// A name that is refused marks no row, and the line below says why.
		if *sel, splitErr = sel.split(); splitErr != nil {
			sel = nil
		}
	}
	list, selErr := listDrivers(env, sel)
	if splitErr != nil {
		selErr = splitErr
	}
	if selErr != nil {
		notes = append(notes, "the selected driver cannot be used: "+selErr.Error())
	} else if sel == nil {
		notes = append(notes, "no driver is named: `warden driver which` shows the one a "+
			"build would use")
	}
	askVersions(list)
	if selErr == nil && sel != nil && !isPathSelection(sel.value, env.windows) {
		if note := selectedNote(*sel, env, list); note != "" {
			notes = append(notes, note)
		}
	}
	if flagDriverListJSON {
		return printDriverListJSON(cmd.OutOrStdout(), list)
	}
	printDriverList(cmd.OutOrStdout(), list)
	for _, n := range append([]string{folderNote(env.installDir)}, notes...) {
		fmt.Fprintln(cmd.OutOrStdout(), driver.EscapeOutside(n))
	}
	return nil
}

// listedSelection is the driver that is named, nil when none is, and the lines on a
// config file that cannot be read or has a key that is refused: the list is shown
// all the same.
func listedSelection() (*selection, []string) {
	var notes []string
	cfg, err := resolveConfig()
	if err != nil {
		notes = append(notes, "the config file was not read: "+err.Error())
	}
	if cfg != nil {
		if err := checkDriverKeys(cfg); err != nil {
			notes = append(notes, err.Error())
		}
	}
	if err != nil {
		if flagDriver != "" {
			return &selection{value: flagDriver, source: sourceFlag}, notes
		}
		if v := os.Getenv(sourceEnv); v != "" {
			return &selection{value: v, source: sourceEnv}, notes
		}
		return nil, notes
	}
	if s, ok := namedDriver(cfg); ok {
		return &s, notes
	}
	return nil, notes
}

// selectedNote is the line on a selected name that is not installed, cannot be
// used, or is not of the version asked for; "" when there is nothing to say.
func selectedNote(sel selection, env lookupEnv, list []listedDriver) string {
	_, err := findDriver(sel, env)
	var none *notInstalledError
	if errors.As(err, &none) {
		return none.Error() + ": `warden driver which` shows what a build would do"
	}
	if err != nil {
		return "the selected driver cannot be used: " + err.Error()
	}
	for _, d := range list {
		if d.Name == sel.value && sel.version != "" && d.Version != sel.version {
			return fmt.Sprintf("%s asks for %s@%s, and that is not the version found",
				sel.source, sel.value, sel.version)
		}
	}
	return ""
}

// askVersions gives each driver of list the version its file says, or why it
// does not say one.
func askVersions(list []listedDriver) {
	for i := range list {
		d := &list[i]
		if d.Found == "" {
			continue
		}
		at := &foundDriver{Name: d.Name, Path: d.Path}
		bin, err := describeDriver(at, time.After)
		if err != nil {
			d.Error = firstLine(err)
			continue
		}
		d.Version = bin.desc.Version
	}
}

// folderNote is the line that names the folder dir.
func folderNote(dir string) string {
	if dir == "" {
		return "there is no folder to install drivers in: set " + envDriverDir
	}
	return "warden driver install puts drivers in " + dir
}

func printDriverListJSON(w io.Writer, list []listedDriver) error {
	if list == nil {
		list = []listedDriver{}
	}
	data, err := json.Marshal(map[string]any{"drivers": list})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(data))
	return err
}

// foundLabel is how the table's FOUND column says where a driver was found.
func foundLabel(d listedDriver) string {
	switch d.Found {
	case foundBeside:
		return "beside warden"
	case foundPath:
		return "path (" + d.Source + ")"
	case "":
		return "not found"
	}
	return d.Found
}

func printDriverList(w io.Writer, list []listedDriver) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\t\tVERSION\tRUNS\tFOUND")
	for _, d := range list {
		mark := ""
		if d.Selected {
			mark = "*"
		}
		runs := driver.EscapeOutside(d.Path)
		if d.Found == "" {
			runs = "-"
		}
		version := driver.EscapeOutside(d.Version)
		if version == "" {
			version = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", d.Name, mark, version, runs, foundLabel(d))
		if d.Error != "" {
			fmt.Fprintf(tw, "\t\t\t  gives no version: %s\t\n",
				driver.EscapeOutside(d.Error))
		}
		for _, s := range d.Shadowed {
			where := ""
			switch s.Found {
			case foundBeside:
				where = " (beside warden)"
			case foundInstalled:
				where = " (installed)"
			}
			fmt.Fprintf(tw, "\t\t\t  shadows %s%s\t\n", driver.EscapeOutside(s.Path),
				where)
		}
		for _, s := range d.Skipped {
			fmt.Fprintf(tw, "\t\t\t  skips %s (%s)\t\n", driver.EscapeOutside(s.Path),
				s.Reason)
		}
	}
	_ = tw.Flush()
}

// extCommand reports whether args, warden's arguments, are the ext form
// `warden <name> <args...>` (DRV-11, DRV-29): a first argument that is not a
// flag and not a warden command, and names a driver warden can find, or is the
// retired name, which runExt refuses. ok is false when the line is warden's own,
// or the name finds no driver, which is then cobra's unknown-command error.
func extCommand(args []string) (name string, rest []string, ok bool) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return "", nil, false
	}
	name = args[0]
	for _, c := range rootCmd.Commands() {
		if c.Name() == name || c.HasAlias(name) {
			return "", nil, false
		}
	}
	if contains(wardenCommands, name) || strings.HasPrefix(name, "__") ||
		checkDriverName(name) != nil {
		return "", nil, false
	}
	env, err := hostLookupEnv()
	if err != nil || name == oldContainer {
		return name, args[1:], true // runExt reports it
	}
	fd, err := findByName(name, env)
	if err != nil && fd != nil {
		return "", nil, false
	}
	return name, args[1:], true
}

// runExt runs `warden <name> <args...>` as the driver's ext <args...>, with
// the arguments as typed, and returns warden's exit code. Its config file is
// the one WARDEN_CONFIG names, else ./warden.toml, named without being
// parsed: no flag of warden's stands before <name>.
func runExt(name string, rest []string) error {
	if name == oldContainer {
		e := &retiredDriverError{place: "the driver of this command"}
		return driver.Fixable("name the runtime you have, as warden docker", "%s",
			e.Error())
	}
	env, err := hostLookupEnv()
	if err != nil {
		return err
	}
	fd, err := findByName(name, env)
	if err != nil {
		return err
	}
	bin, err := describeDriver(fd, time.After)
	if err != nil {
		return err
	}
	if len(rest) == 1 && (rest[0] == "--help" || rest[0] == "-h") || len(rest) == 0 {
		fmt.Printf("The commands of the driver %q (warden %s <command>):\n", name, name)
		for _, e := range bin.desc.Ext {
			fmt.Printf("  %-24s %s\n", strings.Join(e.Path, " "), e.Usage)
		}
		if len(rest) == 0 && len(bin.desc.Ext) > 0 {
			return exitStatusError(1)
		}
		return nil
	}
	if len(bin.desc.Ext) == 0 || !bin.desc.lists("ext") {
		return driver.Fixable("", "the driver %q has no commands of its own", name)
	}
	_, err = bin.call("ext", withConfig(map[string]any{"contract": bin.contract},
		unparsedConfigFile()), callOpts{argv: rest})
	var es exitStatusError
	if errors.As(err, &es) {
		return es
	}
	return err
}
