package build

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/script"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/drivers"
)

// A build's input is what a user names, never a file that happens to be in the
// directory: a Containerfile, or a script with an image. It is set at one of
// five levels, and the highest level that sets anything is used alone, so a
// mistake there stops the build instead of reaching for a lower one.

// inputNames is what sets each part of the input at a level: flags, variables
// or keys.
type inputNames struct{ Dockerfile, Script, image string }

// The names at the levels.
var (
	inputFlags = inputNames{"--dockerfile", "--script", "--image"}
	inputVars  = inputNames{"WARDEN_DOCKERFILE", "WARDEN_SCRIPT", "WARDEN_IMAGE"}
	inputKeys  = inputNames{"dockerfile", "script", "image"}
)

// envRelayImage names a container driver's relay image. It was WARDEN_IMAGE,
// which is now the build's image.
const envRelayImage = "WARDEN_RELAY_IMAGE"

// inputLevel is one level a build's input can be set at.
type inputLevel struct {
	config.InputSettings
	names inputNames
	// table is the level's table, such as [build]; empty for the command line
	// and the environment. file is the config file's path, for the errors.
	table, file string
	// add and drop are the verbs of its fixes.
	add, drop string
}

// isSet reports whether the level sets anything.
func (l *inputLevel) isSet() bool { return l.InputSettings != config.InputSettings{} }

// source is what set a part, as the input line and the errors show it in
// parentheses: the flag, the variable or the table.
func (l *inputLevel) source(name string) string {
	if l.table != "" {
		return l.table
	}
	return name
}

// setting is what set a part, as an error's subject: a key with its table and
// file, or the flag or variable.
func (l *inputLevel) setting(name string) string {
	if l.table != "" {
		return name + " in " + l.table + " of " + l.file
	}
	return name
}

// sources are what the level sets, a table once.
func (l *inputLevel) sources() []string {
	if l.table != "" {
		return []string{l.table}
	}
	var out []string
	for _, p := range [][2]string{{l.Dockerfile, l.names.Dockerfile},
		{l.Script, l.names.Script}, {l.Image, l.names.image}} {
		if p[0] != "" {
			out = append(out, p[1])
		}
	}
	return out
}

// checkParts refuses parts that do not make one input: levels are not mixed, so
// an image alone has no script to run in it, and a Containerfile's image is
// its FROM.
func (l *inputLevel) checkParts() error {
	n := l.names
	relay := ""
	if n == inputVars {
		// Who set WARDEN_IMAGE for the relay finds its new name here.
		relay = "; for the container driver's relay image, use " + envRelayImage
	}
	switch {
	case l.Dockerfile != "" && l.Script != "" && l.table != "":
		return driver.Fixable("keep one of them", "%s in %s sets both %s and %s",
			l.table, l.file, n.Dockerfile, n.Script)
	case l.Dockerfile != "" && l.Script != "":
		return driver.Fixable("keep one of them", "%s and %s are both set",
			n.Dockerfile, n.Script)
	case l.Dockerfile != "" && l.Image != "":
		return driver.Fixable(fmt.Sprintf("%s %s, or name a script with %s in place "+
			"of %s%s", l.drop, n.image, n.Script, n.Dockerfile, relay),
			"%s does not go with %s: a Containerfile's image is its FROM",
			l.setting(n.image), n.Dockerfile)
	case l.Image != "" && l.Script == "":
		return driver.Fixable(fmt.Sprintf("%s %s too, or %s %s%s", l.add, n.Script,
			l.drop, n.image, relay),
			"%s names an image, and %s names no script to run in it",
			l.setting(n.image), n.Script)
	}
	return nil
}

// buildInput is a build's input as resolved.
type buildInput struct {
	// containerfile or script is the file's absolute path; the other is empty.
	containerfile, script string
	// image is what a script runs in, as given, or the Containerfile's FROM. It
	// is empty for a script whose VM boots its driver's own image.
	image string
	// imageSource is what named a script's image, as the input line says it.
	imageSource string
	// contextDir is the build context, absolute.
	contextDir string
	// line is the input line.
	line string
}

// inputFor is what of a build its input is resolved for.
type inputFor struct {
	cfg *config.Config
	// driver is the selected driver's name, and guest what the build runs in,
	// by GuestSource.
	driver      string
	guest       config.GuestSpec
	guestSource string
	// contextDir is the build context, which a Containerfile's COPYs name.
	contextDir string
}

// ResolveInput is the input of a build that command, build or shell, runs with
// args on sd.
func (f *Flags) ResolveInput(cfg *config.Config, sd *drivers.Selected, command string,
	args []string) (*buildInput, error) {
	path := "."
	if len(args) > 0 {
		path = args[0]
	}
	contextDir, err := buildContext(command, path)
	if err != nil {
		return nil, err
	}
	flags, err := f.inputGiven()
	if err != nil {
		return nil, err
	}
	b := inputFor{cfg: cfg, driver: sd.Name(), guest: sd.Guest,
		guestSource: sd.GuestSource, contextDir: contextDir}
	return b.resolve(flags, inputFromEnv())
}

// inputGiven is the command line's level. An empty flag is an error: the caller
// meant to name something, and the next level is not what they meant.
func (f *Flags) inputGiven() (config.InputSettings, error) {
	in := config.InputSettings{Dockerfile: f.Dockerfile, Script: f.Script, Image: f.Image}
	for _, part := range []struct{ value, name, what string }{
		{in.Dockerfile, inputFlags.Dockerfile, "a Containerfile"},
		{in.Script, inputFlags.Script, "a script"},
		{in.Image, inputFlags.image, "an image"},
	} {
		if part.value == "" && f.Changed(strings.TrimPrefix(part.name, "--")) {
			return in, driver.Fixable(
				"name "+part.what+" with "+part.name+", or drop it",
				"%s was given an empty value",
				part.name,
			)
		}
	}
	return in, nil
}

// inputFromEnv is the environment's level. An empty variable is not set.
func inputFromEnv() config.InputSettings {
	return config.InputSettings{Dockerfile: os.Getenv(inputVars.Dockerfile),
		Script: os.Getenv(inputVars.Script), Image: os.Getenv(inputVars.image)}
}

// levels are the levels that can set b's input, the highest first.
func (b *inputFor) levels(flags, env config.InputSettings) []*inputLevel {
	out := []*inputLevel{
		{InputSettings: flags, names: inputFlags, add: "give", drop: "drop"},
		{InputSettings: env, names: inputVars, add: "set", drop: "unset"},
	}
	for _, t := range []struct {
		table string
		in    config.InputSettings
	}{
		{b.driverTable(), b.cfg.Build.Driver[b.driver]},
		{b.guestTable(), b.cfg.Build.Guest[b.guest.OS]},
		{"[build]", b.cfg.Build.InputSettings},
	} {
		out = append(
			out,
			&inputLevel{
				InputSettings: t.in,
				names:         inputKeys,
				table:         t.table,
				file: driver.EscapeOutside(
					b.cfg.File,
				),
				add:  "set",
				drop: "remove",
			},
		)
	}
	return out
}

func (b *inputFor) driverTable() string { return "[build.driver." + b.driver + "]" }
func (b *inputFor) guestTable() string  { return "[build.guest." + b.guest.OS + "]" }

// configName is how a fix names the config file to write in: the file that was
// named, which is then the only one read, else warden.toml.
func (b *inputFor) configName() string {
	if b.cfg.File != "" && b.cfg.FileSource != config.FoundInDir {
		return driver.EscapeOutside(b.cfg.File)
	}
	return config.ProjectFile
}

// container reports whether the build runs in a container, the one kind of
// guest that takes a Containerfile.
func (b *inputFor) container() bool { return b.guest.Kind == config.KindContainer }

// resolve finds the build's input in flags, env and the config file, and
// checks it whole, before the driver is probed or anything is made.
func (b *inputFor) resolve(flags, env config.InputSettings) (*buildInput, error) {
	levels := b.levels(flags, env)
	used := slices.IndexFunc(levels, (*inputLevel).isSet)
	if used < 0 || levels[used].table != "" {
		if err := checkInputTables(b.cfg); err != nil {
			return nil, err
		}
	}
	if err := b.checkOldTable(levels, used); err != nil {
		return nil, err
	}
	if used < 0 {
		return nil, b.nothingNamed()
	}
	l := levels[used]
	if err := l.checkParts(); err != nil {
		return nil, err
	}
	in, err := b.resolveAt(l)
	if err != nil {
		return nil, err
	}
	in.line = inputLine(l, in, levels[used+1:])
	return in, nil
}

// checkOldTable refuses a [build.driver.container] where a build of one of the
// drivers that took its place would read its own table: with nothing set there
// or above it, the old table would be passed over in silence for a lower level.
// used is the index in levels of the one the input comes from, or -1.
func (b *inputFor) checkOldTable(levels []*inputLevel, used int) error {
	own := slices.IndexFunc(levels, func(l *inputLevel) bool {
		return l.table == b.driverTable()
	})
	if !slices.Contains(config.RuntimeDrivers, b.driver) || used >= 0 && used <= own ||
		b.cfg.Build.Driver[drivers.OldContainer] == (config.InputSettings{}) {
		return nil
	}
	return driver.Fixable("write it as "+b.driverTable()+", or as [build] for every driver",
		"[build.driver.%s] in %s is the input of the old container driver, and "+
			"this build uses %s", drivers.OldContainer,
		driver.EscapeOutside(b.cfg.File), b.driver)
}

// resolveAt is the input l sets, whose parts go together, checked for the guest.
func (b *inputFor) resolveAt(l *inputLevel) (*buildInput, error) {
	if l.Dockerfile != "" {
		return b.containerfileAt(l)
	}
	path, err := inputFile("script", l.Script, l.source(l.names.Script))
	if err != nil {
		return nil, err
	}
	in := &buildInput{script: path, image: l.Image, contextDir: b.contextDir}
	if l.Image != "" {
		in.imageSource = l.source(l.names.image)
	}
	if !b.container() {
		return in, nil
	}
	switch in.image {
	case "":
		return nil, driver.Fixable("name one with it, as "+exampleImage(l),
			"%s (%s) needs an image to run in %s", driver.EscapeOutside(l.Script),
			l.source(l.names.Script), b.guest)
	case emptyImage:
		return nil, driver.Fixable("name one that can run it, as "+exampleImage(l),
			"%s (%s) is no image to run %s in", in.image, l.source(l.names.image),
			driver.EscapeOutside(l.Script))
	}
	return in, checkImageReference(in.image, l.source(l.names.image))
}

// containerfileAt is the input of a level that sets a Containerfile. Its image is
// the one its FROM names.
func (b *inputFor) containerfileAt(l *inputLevel) (*buildInput, error) {
	source := l.source(l.names.Dockerfile)
	shown := driver.EscapeOutside(l.Dockerfile)
	if !b.container() {
		return nil, driver.Fixable(fmt.Sprintf("use --guest container:linux%s, or "+
			"name a script with --script or in %s of %s", b.dropDriver(),
			b.driverTable(), b.configName()),
			"%s (%s) is a Containerfile, which builds only in a container, and this "+
				"build runs in %s (%s)", shown, source, b.guest, b.guestSource)
	}
	path, err := inputFile("Containerfile", l.Dockerfile, source)
	if err != nil {
		return nil, err
	}
	res, err := script.Translate(path, b.contextDir)
	switch {
	case errors.Is(err, script.ErrNoFrom) || err == nil && res.Image == emptyImage:
		return nil, driver.Fixable("give it a FROM image",
			"%s (%s) names no image to run its steps in", shown, source)
	case err != nil:
		return nil, driver.Fixable("change that instruction, or name a script and "+
			"its image in place of the Containerfile", "%s (%s): %s", shown, source,
			driver.EscapeOutside(err.Error()))
	}
	return &buildInput{containerfile: path, image: res.Image, contextDir: b.contextDir},
		checkImageReference(res.Image, shown+"'s FROM")
}

// emptyImage is the one name that is no image: a container runtime has nothing
// to pull for it, and so nothing that would run a step or a script.
const emptyImage = "scratch"

// exampleImage is how to name an image beside the script l sets.
func exampleImage(l *inputLevel) string {
	switch {
	case l.table != "":
		return l.names.image + ` = "alpine:3.21" in ` + l.table
	case l.names == inputVars:
		return l.names.image + "=alpine:3.21"
	}
	return l.names.image + " alpine:3.21"
}

// dropDriver continues a fix that asks for a container guest, for a build whose
// driver was named: the name has to go too.
func (b *inputFor) dropDriver() string {
	sel, named := drivers.Named(b.cfg)
	switch {
	case !named:
		return ""
	case sel.Source == config.SourceFlag:
		return " and drop --driver"
	case sel.Source == config.SourceEnv:
		return " and unset " + config.SourceEnv
	}
	return " and remove [runtime] driver from " + driver.EscapeOutside(b.cfg.File)
}

// nothingNamed is the error of a build with no input at any level.
func (b *inputFor) nothingNamed() error {
	tables := fmt.Sprintf("[build], %s or %s of %s", b.guestTable(), b.driverTable(),
		b.configName())
	fix := "name a script with --script, WARDEN_SCRIPT, or script in " + tables +
		"; to build a Dockerfile, use --guest container:linux --dockerfile Dockerfile" +
		b.dropDriver()
	if b.container() {
		fix = "name a Containerfile with --dockerfile, WARDEN_DOCKERFILE, or " +
			"dockerfile in " + tables + "; or a script and its image, as " +
			"--script build.sh --image alpine:3.21"
	}
	return driver.Fixable(fix, "nothing names what to build in %s", b.guest)
}

// inputLine says what the build uses and what set it, and names every lower
// level that set something too: it is passed over whole, and a value that is
// not used must not be ignored in silence.
func inputLine(l *inputLevel, in *buildInput, lower []*inputLevel) string {
	line := "input: " + driver.EscapeOutside(l.Dockerfile)
	if l.Script != "" {
		line = "input: script " + driver.EscapeOutside(l.Script)
		if in.image != "" {
			line += " in " + driver.EscapeOutside(in.image)
		}
	}
	line += " (" + strings.Join(l.sources(), ", ")
	var unused []string
	for _, o := range lower {
		if o.isSet() {
			unused = append(unused, o.sources()...)
		}
	}
	if len(unused) > 0 {
		line += "; not used: " + strings.Join(unused, ", ")
	}
	return line + ")"
}

// inputFile is the absolute path of the file value names, which source set, or
// why it cannot be the build's kind of file.
func inputFile(kind, value, source string) (string, error) {
	abs, err := filepath.Abs(value)
	if err != nil {
		return "", err
	}
	who := fmt.Sprintf("the %s %s (%s)", kind, driver.EscapeOutside(value), source)
	where := driver.EscapeOutside(abs)
	info, err := os.Stat(abs)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", driver.Fixable("correct the path: a relative one is taken from the "+
			"directory warden runs in", "%s does not exist: %s", who, where)
	case err == nil && info.IsDir():
		return "", driver.Fixable("name the file itself", "%s is a directory: %s", who,
			where)
	case err == nil && info.Mode().IsRegular():
		var f *os.File
		if f, err = os.Open(abs); err == nil {
			_ = f.Close()
		}
	}
	if err != nil {
		return "", driver.Fixable("make it readable, or name another file",
			"%s cannot be read: %s: %s", who, where, config.OSReason(err))
	}
	return abs, nil
}

// checkImageReference refuses a container guest's image that is not a
// reference, by the rule the container driver has for its relay's: the value
// reaches the container runtime's command line, where one that starts with a
// dash would be an option of it.
func checkImageReference(image, source string) error {
	bad := func(r rune) bool { return r == ' ' || !unicode.IsPrint(r) }
	if utf8.ValidString(image) && !strings.HasPrefix(image, "-") &&
		!strings.ContainsFunc(image, bad) {
		return nil
	}
	return driver.Fixable("name an image, such as alpine:3.21",
		"the image %q (%s) is not an image reference", image, source)
}

// checkInputTables refuses a [build.guest.<system>] and a [build.driver.<name>]
// that no build would ever read, as [build.guest.Windows].
func checkInputTables(cfg *config.Config) error {
	file := driver.EscapeOutside(cfg.File)
	for _, system := range slices.Sorted(maps.Keys(cfg.Build.Guest)) {
		if !config.GuestSystemForm.MatchString(system) {
			return driver.Fixable("name the table by a guest's system alone, in "+
				"lower case, as [build.guest.windows]",
				"[build.guest] in %s: %q is not a guest's system", file, system)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.Build.Driver)) {
		if drivers.CheckName(name) != nil {
			return driver.Fixable("name the table by a driver's name, as "+
				"[build.driver."+config.ExampleRuntimeDriver+"]",
				"[build.driver] in %s: %q is not a driver's name", file, name)
		}
	}
	return nil
}

// buildContext is the absolute path of the build's context, the directory path
// names. command is the one that takes it.
func buildContext(command, path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", driver.Fixable("", "cannot access %q: %v", path, err)
	}
	if !info.IsDir() {
		return "", driver.Fixable("give the directory, and name the file with "+
			"--dockerfile or --script", "%s is a file, and %s takes a directory",
			driver.EscapeOutside(path), command)
	}
	return filepath.Abs(path)
}
