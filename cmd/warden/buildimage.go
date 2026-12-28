package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
)

// The image a VM build boots (specs/driver-contract/v1.md, Images by name): a
// name of the driver's own list is prepared by the driver when it is missing,
// before the build starts, and the build is given the file. Any other value is
// a file.

// imageSettings are what a build may do about its image, resolved from the
// flags and [vm].
type imageSettings struct {
	// prepare lets a missing image be prepared; noPrepare is what turned that
	// off, as an error says it, and prepareFix how to turn it on.
	prepare               bool
	noPrepare, prepareFix string
	// update has newer media looked for first, which updateSource set.
	// updateFlag says that it was the flag.
	update, updateFlag bool
	updateSource       string
	// updateAside says that --no-auto-prepare set [vm] auto_update aside.
	updateAside bool
}

// The flags of an image's preparing.
const (
	flagNameNoPrepare = "no-auto-prepare"
	flagNameUpdate    = "auto-update"
)

// resolveImageSettings is c's image settings, for a VM guest. A flag that was
// given replaces its key, with =false too. Preparing nothing and looking for
// newer media exclude each other: both at one level is an error, and otherwise
// the command line's stands.
func resolveImageSettings(cfg *Config, c *cobra.Command) (imageSettings, error) {
	noPrepareGiven := c.Flags().Changed(flagNameNoPrepare)
	updateGiven := c.Flags().Changed(flagNameUpdate)
	file := driver.EscapeOutside(cfg.File)
	keyOff := cfg.VM.AutoPrepare != nil && !*cfg.VM.AutoPrepare
	keyUpdate := cfg.VM.AutoUpdate != nil && *cfg.VM.AutoUpdate
	s := imageSettings{prepare: !keyOff, update: keyUpdate,
		noPrepare:    "[vm] auto_prepare is false in " + file,
		prepareFix:   "pass --no-auto-prepare=false",
		updateSource: "[vm] auto_update"}
	if noPrepareGiven {
		s.prepare = !flagNoAutoPrepare
		s.noPrepare, s.prepareFix = "--no-auto-prepare is set", "drop --no-auto-prepare"
	}
	if updateGiven {
		s.update, s.updateFlag, s.updateSource = flagAutoUpdate, true, "--auto-update"
	}
	switch {
	case s.prepare || !s.update:
	case noPrepareGiven && updateGiven:
		return s, driver.Fixable("keep one of them",
			"--no-auto-prepare and --auto-update are both set")
	case noPrepareGiven:
		s.update, s.updateAside = false, true
	case updateGiven:
		s.prepare = true
	default:
		return s, driver.Fixable("keep one of them", "auto_prepare = false and "+
			"auto_update = true are both set in [vm] of %s", file)
	}
	return s, nil
}

// buildImage finds the image of the VM build p, and has it prepared.
type buildImage struct {
	p   *prepared
	set imageSettings
	// value is the image as named, and source what named it; both are empty
	// when nothing did.
	value, source string
	// name is the listed image, or "" for the driver's default.
	name string
}

// images are the driver's images for the guest. Only a driver binary lists any.
func (b *buildImage) images() []describedImage {
	if b.p.sd.bin == nil {
		return nil
	}
	return b.p.sd.bin.desc.imagesFor(b.guestImageOS())
}

// guestImageOS is the guest's system as image_os writes it.
func (b *buildImage) guestImageOS() string {
	if b.p.sd.guest.os == "darwin" {
		return "macos"
	}
	return b.p.sd.guest.os
}

// readyImage finds the image that p's build boots, probes the driver's run with
// it, and prepares it when it is missing or an update is asked for. It sets the
// request's image to the prepared file; a default stays unnamed, as the driver
// has its own rules for the image it chose. A container's image is not touched.
func readyImage(p *prepared, c *cobra.Command, in *buildInput) error {
	if p.sd.guest.kind == kindContainer {
		return probeRun(p, false)
	}
	set, err := resolveImageSettings(p.cfg, c)
	if err != nil {
		return err
	}
	b := &buildImage{p: p, set: set, value: in.image, source: in.imageSource}
	byName, err := b.find()
	if err != nil {
		return err
	}
	if !byName {
		if set.update && set.updateFlag {
			return b.nothingToUpdate()
		}
		return probeRun(p, false)
	}
	return b.ready()
}

// find reports whether the image is one the driver prepares, named or its
// default, and refuses a value that is neither that nor a file.
func (b *buildImage) find() (bool, error) {
	list := b.images()
	if b.value == "" {
		return slices.ContainsFunc(list, func(i describedImage) bool {
			return i.Default
		}), nil
	}
	if slices.ContainsFunc(list, func(i describedImage) bool { return i.Name == b.value }) {
		b.name = b.value
		return true, nil
	}
	if strings.ContainsFunc(b.value, func(r rune) bool {
		return r == '/' || r < 0x80 && os.IsPathSeparator(uint8(r))
	}) || filepath.VolumeName(b.value) != "" {
		return false, nil // a path, which the driver judges
	}
	if _, err := os.Stat(b.value); !errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, b.refusal(list)
}

// refusal is the error for a value that is no name of list, the driver's images
// for the guest, and no file.
func (b *buildImage) refusal(list []describedImage) error {
	name := b.p.sd.name()
	if len(list) > 0 {
		var all, near []string
		for _, i := range list {
			all = append(all, i.Name)
			distro, _, _ := strings.Cut(i.Name, ":")
			if b.value == distro || b.value == distro+":latest" {
				near = append(near, i.Name)
			}
		}
		if len(near) > 0 {
			return driver.Fixable("name "+orList(near),
				"the image %q (%s) is not specific enough", b.value, b.source)
		}
		return driver.Fixable("name "+orList(all)+", or correct the path",
			"the image %q (%s) is not one the %s driver prepares, and there is no "+
				"such file", b.value, b.source, name)
	}
	if b.p.sd.bin != nil && len(b.p.sd.bin.desc.Capabilities.Images) > 0 {
		fix := "name a file"
		if slices.Contains(b.p.sd.bin.desc.Capabilities.ImageOS, b.guestImageOS()) {
			fix += ", or leave the image out to use the one prepared with " +
				b.prepareCommand("")
		}
		return driver.Fixable(fix, "the image %q (%s) is not one the %s driver prepares "+
			"for a %s guest, and there is no such file", b.value, b.source, name,
			b.p.sd.guest.os)
	}
	who, old := driverCalled(b.p.sd)
	fix := b.filesOnlyFix()
	if old && name == "qemu" && b.p.sd.guest.os == "linux" {
		// The one old copy whose separate driver takes names.
		fix = "install the separate qemu driver, which takes names, with `warden " +
			"driver install qemu` or from " +
			"https://github.com/buildwarden/buildwarden-driver-qemu; or " + fix
	}
	return driver.Fixable(fix, "%s takes an image as a file only, and there is no file "+
		"%s (%s)", who, driver.EscapeOutside(b.value), b.source)
}

// shellWord is a value that a fix's command can show as it is: it can be a
// repository's, and the command is copied into a shell.
var shellWord = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]*$`)

// shellPath is the path of a file as an argument that a fix's command can show:
// as it is, or quoted for the system's shells. It is "" for a path that no one
// form gives to all of them: Windows' two shells quote differently, so there only
// what both leave alone in double quotes is quoted, and a character that does not
// print cannot be copied.
func shellPath(path string, windows bool) string {
	switch {
	case driver.EscapeOutside(path) != path:
		return ""
	case windows && windowsPlainPath.MatchString(path),
		!windows && plainPath.MatchString(path):
		return path
	case !windows:
		return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
	case windowsQuotedPath.MatchString(path):
		return `"` + path + `"`
	}
	return ""
}

var (
	plainPath         = regexp.MustCompile(`^[\pL\pN/._+:@-]+$`)
	windowsPlainPath  = regexp.MustCompile(`^[\pL\pN\\/._:-]+$`)
	windowsQuotedPath = regexp.MustCompile(`^[\pL\pN\\/._:+@~&(),;=' -]+$`)
)

// filesOnlyFix is what to do with a driver that takes files only.
func (b *buildImage) filesOnlyFix() string {
	switch {
	case !b.p.sd.lists("image-prepare") || !shellWord.MatchString(b.value):
		return "name a file"
	case b.p.sd.guest.os != "linux":
		return "name a file, or leave the image out to use the one the driver has " +
			"prepared"
	}
	return "run " + b.prepareCommand(b.value) + ", and name the file it prints; or " +
		"correct the path"
}

// prepareCommand is the command that prepares source, or with none the driver's
// own image, for the guest.
func (b *buildImage) prepareCommand(source string) string {
	sd := b.p.sd
	named, usual := sd.name(), defaultImageOS(sd.name())
	if sd.bin != nil {
		usual = sd.bin.desc.Capabilities.DefaultImageOS
	}
	if sd.found.Found == foundPath {
		if named = shellPath(sd.found.Path, isWindows); named == "" {
			named = "<the driver's file>"
		}
	}
	cmd := "warden image prepare --driver " + named
	if b.guestImageOS() != usual {
		cmd += " --os " + b.guestImageOS()
	}
	if source != "" {
		cmd += " " + source
	}
	return cmd
}

// driverCalled is how an error names a driver that takes files only, and
// whether it is an old copy: one built from this repository, compiled into
// warden or beside it, whose driver now has a repository of its own.
func driverCalled(sd *selectedDriver) (string, bool) {
	switch {
	case sd.linked != nil:
		return "the " + sd.name() + " driver compiled into warden, an old copy,", true
	case sd.found.Found == foundBeside && contains(bundledDrivers, sd.name()) &&
		sd.bin.desc.BugURL == bugURL:
		return "the " + sd.name() + " driver beside warden, an old copy,", true
	}
	return fmt.Sprintf("the %s driver (%s)", sd.name(),
		driver.EscapeOutside(sd.found.Path)), false
}

// orList is names as a choice: a, b or c.
func orList(names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " or " + names[last]
}

// nothingToUpdate is the error of --auto-update for a build whose image is not
// one the driver prepares. The key is not used for such a build.
func (b *buildImage) nothingToUpdate() error {
	what, example := "this build names no image", ""
	if b.value != "" {
		what = "this build's image is a file"
	}
	if list := b.images(); len(list) > 0 {
		example = ", or name an image, such as " + list[len(list)-1].Name
	}
	return driver.Fixable("drop --auto-update"+example,
		"--auto-update looks for a newer named image, and %s", what)
}

// shown is how the lines and the errors name the image.
func (b *buildImage) shown() string {
	if b.name == "" {
		return "the " + b.p.sd.name() + " driver's default image"
	}
	return b.name
}

// ready has the image prepared, once the driver has passed a build of it.
func (b *buildImage) ready() error {
	path, err := b.prepare(context.Background(), map[string]any{"probe": true},
		callOpts{limit: probeLimit})
	if err != nil {
		return err
	}
	if path == "" && !b.set.prepare {
		return b.notPrepared()
	}
	if b.name != "" {
		b.p.req.Image = path
	}
	if err := probeRun(b.p, path == ""); err != nil {
		return err
	}
	how := "already prepared"
	if path == "" || b.set.update {
		if path == "" {
			log.Info("image: " + b.shown() + " is not prepared on this machine; " +
				"preparing it now (--no-auto-prepare turns this off)")
		} else {
			log.Info("image: " + b.shown() + ": looking for a newer one (" +
				b.set.updateSource + ")")
		}
		if path, err = b.prepareNow(); err != nil {
			return err
		}
		how = "prepared"
	}
	line := fmt.Sprintf("image: %s, %s: %s", b.shown(), how, driver.EscapeOutside(path))
	if b.set.updateAside {
		line += " (not checked for a newer one: --no-auto-prepare)"
	}
	log.Info(line)
	if b.name != "" {
		b.p.req.Image = path
	}
	return nil
}

// notPrepared is the error of a missing image that may not be prepared.
func (b *buildImage) notPrepared() error {
	what := b.shown()
	if b.name != "" {
		what = fmt.Sprintf("the image %s (%s)", b.name, b.source)
	}
	return driver.Fixable(fmt.Sprintf("run %s, or %s", b.prepareCommand(b.name),
		b.set.prepareFix), "%s is not prepared on this machine, and %s", what,
		b.set.noPrepare)
}

// prepare calls the driver's image-prepare for the build's image, with more
// set in the request, and returns the path it answers, "" for none.
func (b *buildImage) prepare(ctx context.Context, more map[string]any,
	o callOpts) (string, error) {
	bin := b.p.sd.bin
	req := withConfig(map[string]any{"contract": bin.contract, "os": b.guestImageOS(),
		"source": b.name, "for_build": true,
		"args":    driverFlags.argsFor("image-prepare"),
		"verbose": b.p.cfg.Output.Verbose}, absConfigFile(b.p.cfg))
	for k, v := range more {
		req[k] = v
	}
	o.ctx = ctx
	res, err := bin.call("image-prepare", req, o)
	if err != nil {
		return "", err
	}
	var path string
	_ = json.Unmarshal(res["path"], &path)
	if path != "" && !filepath.IsAbs(path) {
		return "", bin.defect(fmt.Sprintf("answered image-prepare with the path %q, "+
			"which is not absolute", path), "")
	}
	return path, nil
}

// prepareNow prepares or updates the image. It takes as long as a download, so
// Ctrl-C ends the driver with whatever it started, and then the build, which
// has made nothing yet.
func (b *buildImage) prepareNow() (string, error) {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigs)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got os.Signal
	done, watched := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(watched)
		select {
		case got = <-sigs:
			cancel()
		case <-done:
		}
	}()
	more := map[string]any{}
	if b.set.update {
		more["update"] = true
	}
	path, err := b.prepare(ctx, more, callOpts{ownGroup: true})
	close(done)
	<-watched
	switch {
	case got != nil:
		return "", stoppedPreparing(got)
	case err != nil:
		return "", err
	case path == "":
		return "", b.p.sd.bin.defect("answered image-prepare for a build with no path", "")
	}
	return path, nil
}

// stoppedPreparing is warden's exit when sig came while an image was being
// prepared: a build's own (UX-09).
func stoppedPreparing(sig os.Signal) error {
	if sig == os.Interrupt {
		fmt.Fprintln(os.Stderr, "warden: interrupted while preparing the image")
		return exitStatusError(exitInterrupted)
	}
	fmt.Fprintln(os.Stderr, "warden: terminated (SIGTERM) while preparing the image")
	return exitStatusError(1)
}
