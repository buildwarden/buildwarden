package main

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/firecracker"
	"github.com/buildwarden/buildwarden/driver/hyperv"
	"github.com/buildwarden/buildwarden/driver/qemu"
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

With --driver, only that driver's cache is checked; otherwise every VM
driver's cache on this host.`,
	Example: `  warden image verify
  warden image verify --driver hyperv`,
	RunE: runImageVerify,
}

func init() {
	imageCmd.AddCommand(imageVerifyCmd)
}

func layerCaches(drv string) (map[string]*driver.LayerCache, error) {
	all := map[string]*driver.LayerCache{
		"qemu":        qemu.LayerCache(),
		"hyperv":      hyperv.LayerCache(),
		"firecracker": firecracker.LayerCache(),
	}
	if drv == "" {
		return all, nil
	}
	c, ok := all[drv]
	if !ok {
		return nil, driver.Fixable("warden image verify --driver "+
			"qemu|hyperv|vz|firecracker",
			"driver %q has no base-image layer cache on this host", drv)
	}
	return map[string]*driver.LayerCache{drv: c}, nil
}

// runImageVerify asks each driver in turn, in the bundled drivers' order
// (qemu, vz, hyperv, firecracker): its binary's image-verify, or for a
// driver linked into warden its layer cache. With --driver it asks that one
// alone.
func runImageVerify(_ *cobra.Command, _ []string) error {
	bins, err := verifyBinaries()
	if err != nil {
		return err
	}
	// A linked driver's cache is read here; a driver binary that keeps no
	// layer cache, the container driver's, gets layerCaches' refusal.
	var caches map[string]*driver.LayerCache
	if bin := bins[flagDriver]; bin == nil || !bin.desc.lists("image-verify") {
		if caches, err = layerCaches(flagDriver); err != nil {
			return err
		}
	}
	names := bundledDrivers
	if flagDriver != "" {
		names = []string{flagDriver}
	}
	drift := 0
	for _, name := range names {
		bin, cache := bins[name], caches[name]
		switch {
		case bin != nil && bin.desc.lists("image-verify"):
			res, err := bin.call("image-verify", withConfig(map[string]any{
				"contract": bin.contract}, unparsedConfigFile()), callOpts{})
			if err != nil {
				return err
			}
			drift += resultInt(res, "drift")
		case bin == nil && cache != nil:
			_, n, err := cache.Report(os.Stdout, name)
			if err != nil {
				return err
			}
			drift += n
		}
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

// verifyBinaries are the driver binaries image verify asks: the one --driver
// names, or the bundled names the lookup resolves to a binary.
func verifyBinaries() (map[string]*execDriver, error) {
	if flagDriver == "" {
		return bundledBinaries()
	}
	env, err := hostLookupEnv()
	if err != nil {
		return nil, err
	}
	fd, err := findDriver(selection{value: flagDriver, source: sourceFlag}, env)
	if err != nil {
		return nil, err
	}
	if fd.Linked {
		return map[string]*execDriver{}, nil
	}
	bin, err := describeDriver(fd, time.After)
	if err != nil {
		return nil, err
	}
	return map[string]*execDriver{flagDriver: bin}, nil
}
