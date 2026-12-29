package main

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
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
	c, err := driverFlags.selectForBuild(cfg, reachRegistry)
	out := cmd.OutOrStdout()
	switch {
	case flagDriverWhichJSON:
		if perr := c.printJSON(out); perr != nil {
			return perr
		}
	case len(c.candidates) > 0:
		// Without a candidate the guest or the list is refused, and the error
		// is all there is to say.
		c.print(out)
	}
	return err
}

// choiceJSON is driver which --json.
type choiceJSON struct {
	Guest       string `json:"guest"`
	GuestSource string `json:"guest_source"`
	// Driver is null when no driver fits.
	Driver       *string           `json:"driver"`
	DriverSource string            `json:"driver_source"`
	Candidates   []driverCandidate `json:"candidates"`
}

func (c *driverChoice) printJSON(w io.Writer) error {
	j := choiceJSON{GuestSource: c.guestSource, DriverSource: c.driverSource,
		Candidates: append([]driverCandidate{}, c.candidates...)}
	if c.guest != (guestSpec{}) {
		j.Guest = c.guest.String()
	}
	if c.sd != nil {
		name := c.sd.name()
		j.Driver = &name
	}
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(data))
	return err
}

// print is driver which's report: the selection line, and for a list what
// became of each candidate. A named driver is the one line, which a refusal
// that has no guest to name leaves to the error, and a second one when it would be
// downloaded.
func (c *driverChoice) print(w io.Writer) {
	if c.guestSource != "" {
		fmt.Fprintln(w, c.line())
	}
	if c.named && (c.sd == nil || c.sd.offer == nil) {
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	for _, k := range c.candidates {
		what := k.Reason
		switch {
		case k.State == candidateSelected && k.Found == foundRegistry:
			what = "fits (would download " + k.Version + " from " + k.Registry + ")"
		case k.State == candidateSelected:
			what = "fits (" + driver.EscapeOutside(k.Path) + ")"
		case k.Reason == "":
			what = "not considered"
		}
		fmt.Fprintf(tw, "  %s\t%s\n", k.Name, what)
	}
	_ = tw.Flush()
}
