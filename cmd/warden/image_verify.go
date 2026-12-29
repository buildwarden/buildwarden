package main

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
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
	err := askEveryDriver(
		"image-verify",
		unparsedConfigFile(),
		func(res map[string]json.RawMessage) {
			asked = true
			drift += resultInt(res, "drift")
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
	sel, err := selection{value: flagDriver, source: sourceFlag}.split()
	if err != nil {
		var retired *retiredDriverError
		if errors.As(err, &retired) { // the command takes no --guest
			err = retired.fixable(sourceGuestEnv)
		}
		return err
	}
	env, err := hostLookupEnv()
	if err != nil {
		return err
	}
	fd, err := findDriver(sel, env)
	if err != nil {
		return err
	}
	sd, err := describeFound(fd)
	if err != nil {
		return err
	}
	bin := sd.bin
	if sel.version != "" && bin.desc.Version != sel.version {
		return otherVersion(sel, sd)
	}
	if !bin.desc.lists("image-verify") {
		return driver.Fixable("", "driver %q keeps no base images on this host", fd.Name)
	}
	res, err := bin.call("image-verify", withConfig(map[string]any{
		"contract": bin.contract}, unparsedConfigFile()), callOpts{})
	if err != nil {
		return err
	}
	return finishVerify(resultInt(res, "drift"))
}
