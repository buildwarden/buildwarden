package main

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
)

// `warden image` prepares and lists build-guest base images. One verb,
// `prepare`, covers every driver: it acquires the base (download, restore or
// install), verifies it, readies it for headless builds, and records it where
// `warden build --driver <d>` finds it. Every input a driver needs is a flag;
// nothing is prompted for. Re-running prepare is safe: cached work is reused.

var (
	flagImgOS     string
	flagImgSource string
)

var imageCmd = &cobra.Command{
	Use:   "image",
	Short: "Prepare and list build-guest base images",
}

var imagePrepareCmd = &cobra.Command{
	Use:   "prepare [source]",
	Args:  cobra.MaximumNArgs(1),
	Short: "Acquire, verify and ready a build-guest base image",
	Long: `Acquire, verify and ready a build-guest base image.

A build prepares an image that it names, such as ubuntu:24.04, by itself, for a
driver that takes names. Prepare it here first to have builds download no image,
with auto_prepare = false in [vm] of warden.toml.

The driver comes from --driver, WARDEN_DRIVER or warden.toml, else it is the
one a build would use. --os defaults to the driver's own. [source] (or --source)
is what the driver prepares the image from: a name, a local path or a URL.

See "warden image prepare --driver <name> --help" for what a driver does and takes.`,
	Example: `  warden image prepare
  warden image prepare ubuntu:24.04
  warden image prepare --driver <name> --os linux ./disk.qcow2`,
	RunE: runImagePrepare,
}

var imageListCmd = &cobra.Command{
	Use:   "list",
	Short: "List prepared build-guest base images for every installed driver",
	Args:  cobra.NoArgs,
	RunE:  runImageList,
}

func init() {
	f := imagePrepareCmd.Flags()
	f.StringVar(&flagImgOS, "os", "", "guest OS: macos, linux or windows (default per driver)")
	f.StringVar(&flagImgSource, "source", "",
		"image source: local path or URL (same as [source])")

	imageCmd.AddCommand(imagePrepareCmd)
	imageCmd.AddCommand(imageListCmd)
	rootCmd.AddCommand(imageCmd)
}

func runImagePrepare(cmd *cobra.Command, args []string) error {
	cfg, err := announcedConfig()
	if err != nil {
		return err
	}
	c, err := selectDriver(cfg, reachInstall)
	if err != nil {
		return err
	}
	c.reportUnnamed(cfg.Output.Verbose, log.Info)
	return prepareBinary(cfg, c.sd, args)
}

// imageSource resolves the image source from --source and the positional [source]
// argument, rejecting a conflicting pair.
func imageSource(args []string) (string, error) {
	source := flagImgSource
	if len(args) > 0 {
		if source != "" && source != args[0] {
			return "", driver.Fixable("", "give the source once: [source] or --source")
		}
		source = args[0]
	}
	return source, nil
}

func runImageList(_ *cobra.Command, _ []string) error {
	found := false
	err := askEveryDriver("image-list", func(res map[string]json.RawMessage) {
		found = found || resultInt(res, "count") > 0
	})
	if err == nil && !found {
		fmt.Println("No prepared images. Run 'warden image prepare --driver <driver>'.")
	}
	return err
}

// unparsedConfigFile is the config file of an invocation that loads no
// configuration, named without being parsed, or "" for none.
func unparsedConfigFile() string {
	path, _, err := configFile()
	if err != nil {
		return ""
	}
	return path
}
