package main

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
)

var imageVerifyCmd = &cobra.Command{
	Use:   "verify",
	Args:  cobra.NoArgs,
	Short: "Re-hash cached base-image layers and report drift",
	Long: `Re-hash, in full, every base-image file a VM driver has recorded in its
layer cache (the hashes builds put in the ledger's environment record).

Builds reuse a cached hash while the file's size and modification time are
unchanged; verify reads every byte instead. A file whose contents changed is
re-recorded as a local file (its download/prepare provenance no longer
applies) and a missing file is dropped. Exits 1 if anything drifted.

With --driver, only that driver's cache is checked; otherwise that of every VM
driver installed on this host.`,
	Example: `  warden image verify
  warden image verify --driver hyperv`,
	RunE: runImageVerify,
}

func init() {
	imageCmd.AddCommand(imageVerifyCmd)
}

// runImageVerify asks the image-verify of each of BuildWarden's drivers that is
// installed, in their order, or with --driver of that one alone.
func runImageVerify(_ *cobra.Command, _ []string) error {
	bins, names, err := verifyBinaries()
	if err != nil {
		return err
	}
	drift, asked := 0, false
	for _, name := range names {
		bin := bins[name]
		if bin == nil || !bin.desc.lists("image-verify") {
			continue
		}
		asked = true
		res, err := bin.call("image-verify", withConfig(map[string]any{
			"contract": bin.contract}, unparsedConfigFile()), callOpts{})
		if err != nil {
			return err
		}
		drift += resultInt(res, "drift")
	}
	if !asked {
		fmt.Println("Nothing to verify: no installed driver keeps base images.")
	}
	return finishVerify(drift)
}

// finishVerify is image verify's exit: 1 when anything drifted.
func finishVerify(drift int) error {
	if drift > 0 {
		return fmt.Errorf("%d cached layer(s) changed or missing", drift)
	}
	return nil
}

// verifyBinaries are the drivers image verify asks, and their names in order: the
// one --driver names, which has to keep images, or the bundled ones that are
// installed.
func verifyBinaries() (map[string]*execDriver, []string, error) {
	if flagDriver == "" {
		bins, err := bundledBinaries()
		return bins, bundledDrivers, err
	}
	sel, err := selection{value: flagDriver, source: sourceFlag}.split()
	if err != nil {
		var retired *retiredDriverError
		if errors.As(err, &retired) { // the command takes no --guest
			err = retired.fixable(sourceGuestEnv)
		}
		return nil, nil, err
	}
	env, err := hostLookupEnv()
	if err != nil {
		return nil, nil, err
	}
	fd, err := findDriver(sel, env)
	if err != nil {
		return nil, nil, err
	}
	sd, err := describeFound(fd)
	if err != nil {
		return nil, nil, err
	}
	if sel.version != "" && sd.bin.desc.Version != sel.version {
		return nil, nil, otherVersion(sel, sd)
	}
	if !sd.bin.desc.lists("image-verify") {
		return nil, nil, driver.Fixable("warden image verify --driver "+
			"qemu|hyperv|vz|firecracker",
			"driver %q has no base-image layer cache on this host", fd.Name)
	}
	return map[string]*execDriver{fd.Name: sd.bin}, []string{fd.Name}, nil
}
