package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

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
