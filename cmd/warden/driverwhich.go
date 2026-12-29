package main

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/drivers"
)

var flagDriverWhichJSON bool

var driverWhichCmd = &cobra.Command{
	Use:   "which",
	Args:  cobra.NoArgs,
	Short: "Show the driver a build would use, and why",
	Long: `Show the driver a build here would use for the guest asked for, and why
each driver before it in the preference list was passed over.

It runs the drivers' describe, up to the one selected, and nothing else. When no
installed driver fits it reads the registry, as a build would, and says what the
build would download; it downloads nothing. It
exits 0 when a build would have a driver; otherwise it prints what it found,
then the build's error, and exits 1.`,
	Example: `  warden driver which
  warden driver which --guest windows
  warden driver which --guest container:linux --json`,
	RunE: runDriverWhich,
}

func init() {
	addGuestFlag(driverWhichCmd)
	driverWhichCmd.Flags().BoolVar(&flagDriverWhichJSON, "json", false,
		"print one JSON object")
	driverCmd.AddCommand(driverWhichCmd)
}

func runDriverWhich(cmd *cobra.Command, _ []string) error {
	cfg, err := announcedConfig()
	if err != nil {
		return err
	}
	c, err := driverFlags.SelectForBuild(cfg, drivers.ReachRegistry)
	out := cmd.OutOrStdout()
	switch {
	case flagDriverWhichJSON:
		if perr := printChoiceJSON(out, c); perr != nil {
			return perr
		}
	case len(c.Candidates) > 0:
		// Without a candidate the guest or the list is refused, and the error
		// is all there is to say.
		printChoice(out, c)
	}
	return err
}

// choiceJSON is driver which --json.
type choiceJSON struct {
	Guest       string `json:"guest"`
	GuestSource string `json:"guest_source"`
	// Driver is null when no driver fits.
	Driver       *string             `json:"driver"`
	DriverSource string              `json:"driver_source"`
	Candidates   []drivers.Candidate `json:"candidates"`
}

func printChoiceJSON(w io.Writer, c *drivers.Choice) error {
	j := choiceJSON{GuestSource: c.GuestSource, DriverSource: c.DriverSource,
		Candidates: append([]drivers.Candidate{}, c.Candidates...)}
	if c.Guest != (config.GuestSpec{}) {
		j.Guest = c.Guest.String()
	}
	if c.Driver != nil {
		name := c.Driver.Name()
		j.Driver = &name
	}
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(data))
	return err
}

// printChoice is driver which's report: the selection line, and for a list what
// became of each candidate. A named driver is the one line, which a refusal
// that has no guest to name leaves to the error, and a second one when it would be
// downloaded.
func printChoice(w io.Writer, c *drivers.Choice) {
	if c.GuestSource != "" {
		fmt.Fprintln(w, c.Line())
	}
	if c.Named && (c.Driver == nil || c.Driver.Offer == nil) {
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	for _, k := range c.Candidates {
		what := k.Reason
		switch {
		case k.State == drivers.CandidateSelected && k.Found == drivers.FoundRegistry:
			what = "fits (would download " + k.Version + " from " + k.Registry + ")"
		case k.State == drivers.CandidateSelected:
			what = "fits (" + driver.EscapeOutside(k.Path) + ")"
		case k.Reason == "":
			what = "not considered"
		}
		fmt.Fprintf(tw, "  %s\t%s\n", k.Name, what)
	}
	_ = tw.Flush()
}
