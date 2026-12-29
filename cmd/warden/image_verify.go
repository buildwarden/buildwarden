package main

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/drivers"
)

var imageVerifyCmd = &cobra.Command{
	Use:   "verify",
	Args:  cobra.NoArgs,
	Short: "Re-hash cached base-image layers and report drift",
	Long: `Re-hash, in full, every base-image file a driver has recorded in its
layer cache (the hashes builds put in the ledger's environment record).

Builds reuse a cached hash while the file's size and modification time are
unchanged; verify reads every byte instead. A file whose contents changed is
re-recorded as a local file (its download/prepare provenance no longer
applies) and a missing file is dropped. Exits 1 if anything drifted.

With --driver, only that driver's cache is checked; otherwise that of every
driver installed on this host.`,
	Example: `  warden image verify
  warden image verify --driver <name>`,
	RunE: runImageVerify,
}

func init() {
	imageCmd.AddCommand(imageVerifyCmd)
}

// runImageVerify asks every installed driver that keeps images to verify them, or
// with --driver that one alone.
func runImageVerify(_ *cobra.Command, _ []string) error {
	if flagDriver != "" {
		return verifyNamed()
	}
	drift, asked := 0, false
	err := drivers.AskEveryDriver(
		"image-verify",
		unparsedConfigFile(),
		func(res map[string]json.RawMessage) {
			asked = true
			drift += drivers.ResultInt(res, "drift")
		},
	)
	if err == nil && !asked {
		fmt.Println("Nothing to verify: no installed driver keeps base images.")
	}
	if drift > 0 {
		return finishVerify(drift)
	}
	return err
}

// finishVerify is image verify's exit: 1 when anything drifted.
func finishVerify(drift int) error {
	if drift > 0 {
		return fmt.Errorf("%d cached layer(s) changed or missing", drift)
	}
	return nil
}

// verifyNamed is image verify of the driver that --driver names, which has to keep
// images.
func verifyNamed() error {
	sel, err := drivers.Selection{Value: flagDriver, Source: config.SourceFlag}.Split()
	if err != nil {
		var retired *drivers.RetiredError
		if errors.As(err, &retired) { // the command takes no --guest
			err = retired.Fixable(config.SourceGuestEnv)
		}
		return err
	}
	env, err := drivers.HostLookupEnv()
	if err != nil {
		return err
	}
	fd, err := drivers.Find(sel, env)
	if err != nil {
		return err
	}
	sd, err := drivers.DescribeFound(fd)
	if err != nil {
		return err
	}
	bin := sd.Bin
	if sel.Version != "" && bin.Desc.Version != sel.Version {
		return drivers.OtherVersion(sel, sd)
	}
	if !bin.Desc.Lists("image-verify") {
		return driver.Fixable("", "driver %q keeps no base images on this host", fd.Name)
	}
	res, err := bin.Call("image-verify", drivers.WithConfig(map[string]any{
		"contract": bin.Contract}, unparsedConfigFile()), drivers.CallOptions{})
	if err != nil {
		return err
	}
	return finishVerify(drivers.ResultInt(res, "drift"))
}
