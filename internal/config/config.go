// Package config is what warden's configuration says: the file and its places,
// the values resolved from flags, the environment and the file, and what warden
// knows of a driver by name, as data (drivers.go). It imports no other package
// of internal/ that reads a driver or runs a build.
package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/buildlink"
	"github.com/buildwarden/buildwarden/relaycfg"
)

// Config is warden's configuration: what the one config file sets, by its
// tables, with what the environment and the flags set in place of it.
type Config struct {
	Runtime RuntimeSettings `toml:"runtime"`
	Relay   RelayConfig     `toml:"relay"`
	Build   BuildSettings   `toml:"build"`
	VM      VMConfig        `toml:"vm"`
	Output  OutputSettings  `toml:"output"`
	Drivers DriversConfig   `toml:"drivers"`
	// File is the absolute path of the one config file that was read, empty
	// when none was, and FileSource how it was chosen (configFromFlag,
	// configFromEnv or FoundInDir). Every message that names the file by
	// a path prints File through driver.EscapeOutside: the path can be the
	// working directory's, which a repository or an archive names.
	File       string `toml:"-"`
	FileSource string `toml:"-"`
	// Tree is the whole file as TOML gives it, the tables that are not warden's
	// too, which it looks in only to refuse a setting (CheckOldSettings).
	Tree map[string]any
}

// VMConfig holds warden's keys in [vm]: the defaults for the VM flags
// (--cpus, --memory; a flag always wins), the build link and the resolvers.
// The table's other keys are old names of the drivers' keys, which the
// drivers read (v1.md, Old names).
type VMConfig struct {
	CPUs     int `toml:"cpus"`
	MemoryMB int `toml:"memory_mb"`
	// BuildLink is the relay-to-build link (an advanced option; empty means
	// buildlink.DefaultCIDR), checked as the file loads. BuildLinkSource is
	// the base name of the config file when it set the key, the label
	// warden doctor prints.
	BuildLink       string `toml:"build_link"`
	BuildLinkSource string `toml:"-"`
	// DNS is [vm] dns, the relay's upstream resolvers for every VM driver, in
	// order and used exclusively; unset means the host's. It is checked as
	// the file loads into DNSAddrs, and DNSSource is the config file's base
	// name when it set the key.
	DNS       []string     `toml:"dns"`
	DNSAddrs  []netip.Addr `toml:"-"`
	DNSSource string       `toml:"-"`
	// UpstreamAllow is [vm] upstream_allow, the private addresses a build may
	// reach through every VM driver's relay; an empty list is no exceptions.
	// ResolveUpstreamAllow checks it. UpstreamAllowSource is the config file's
	// base name when it set the key.
	UpstreamAllow       []string `toml:"upstream_allow"`
	UpstreamAllowSource string   `toml:"-"`
	// AutoPrepare is [vm] auto_prepare, whether a build prepares its named or
	// default image when it is missing (unset is yes), and AutoUpdate [vm]
	// auto_update, whether it looks for newer media of it first
	// (resolveImageSettings).
	AutoPrepare *bool `toml:"auto_prepare"`
	AutoUpdate  *bool `toml:"auto_update"`
}

// RelayConfig is the [relay] table: the CA certificates the relay is sent to
// trust upstream, and how long it waits for downloads as a build completes.
type RelayConfig struct {
	UpstreamCACerts []string `toml:"upstream_ca_certs"`
	SystemCABundle  *bool    `toml:"system_ca_bundle"`
	// SystemCAUnchecked is checked where it is used (ResolveUnchecked), and
	// a pointer so that "" is a value, which is refused, and not unset.
	SystemCAUnchecked *string `toml:"system_ca_unchecked"`
	// MalformedCACerts is the same, checked by ResolveMalformed.
	MalformedCACerts *string `toml:"malformed_ca_certs"`
	// TrailingDownloadTimeout is [relay] trailing_download_timeout_seconds,
	// how long the relay waits at a build's completion for the downloads in
	// progress: 0 not at all, -1 without limit, else seconds. It is decoded
	// apart from the typed fields (trailingDownloadTimeout). TrailingSource is
	// the config file's name, for the messages that name it; empty for 0.
	TrailingDownloadTimeout int64  `toml:"-"`
	TrailingSource          string `toml:"-"`
}

// RuntimeSettings is warden's keys in [runtime]: the driver and the guest. The
// table's other keys are the old container driver's old names, which it reads
// (v1.md, Old names).
type RuntimeSettings struct {
	// Driver selects the driver, by name or, from the flag or the variable,
	// by path; DriverSource says which set it: SourceFlag, SourceEnv, or
	// empty for the config file.
	Driver       string `toml:"driver"`
	DriverSource string `toml:"-"`
	// Guest is the guest asked for, a guest spec, checked where it is used
	// (AskedGuest); GuestSource says which set it: SourceGuestFlag,
	// SourceGuestEnv, or empty for the config file.
	Guest       string `toml:"guest"`
	GuestSource string `toml:"-"`
}

// DriversConfig is [drivers], the preference list a driver is selected from
// when none is named. Its lists are checked where they are used
// (preferenceList); nil is a list that is not set, and an empty one is an
// error.
type DriversConfig struct {
	Prefer []string `toml:"prefer"`
	// Guest is [drivers.guest.<os>], the list for guests of one system, by
	// its name.
	Guest map[string]GuestDrivers `toml:"guest"`
	// EnvPrefer is WARDEN_DRIVER_PREFER, its names separated by commas.
	EnvPrefer string `toml:"-"`
	// Install says whether a build downloads a driver that is not installed,
	// "auto" or "never". Any type is read, so that another one is refused with
	// the two values (installSetting). EnvInstall is WARDEN_DRIVER_INSTALL.
	Install    any    `toml:"install"`
	EnvInstall string `toml:"-"`
	// Registries and Dir are keys a config file may not have, of any type:
	// they are read only to be refused (CheckKeys).
	Registries any `toml:"registries"`
	Dir        any `toml:"dir"`
}

// GuestDrivers is one [drivers.guest.<os>].
type GuestDrivers struct {
	Prefer []string `toml:"prefer"`
}

// ProjectFile is the config file read when none is named: the one of this
// name in the working directory, when it exists.
const ProjectFile = "warden.toml"

// How the config file was chosen, as Config.FileSource holds it and as the
// config: line and the errors print it.
const (
	configFromFlag = "--config"
	configFromEnv  = "WARDEN_CONFIG"
	FoundInDir     = "found in the working directory"
)

// BuildSettings is [build]: the input at each level, and what warden does with the output.
type BuildSettings struct {
	// InputSettings is the build's input for every guest and driver. Guest is
	// [build.guest.<os>], by a guest's system, and Driver
	// [build.driver.<name>]: each replaces the ones before it whole
	// (inputFor.resolve).
	InputSettings
	Guest     map[string]InputSettings `toml:"guest"`
	Driver    map[string]InputSettings `toml:"driver"`
	Context   string                   `toml:"context"`
	Capture   string                   `toml:"capture"`
	OutputDir string                   `toml:"output_dir"`
	Compress  *bool                    `toml:"compress"`
	// TempDir is where each build's private work dir is created; --tmpdir
	// wins, and empty means the OS temp dir.
	TempDir string `toml:"tmpdir"`
	// TeardownTimeout is [build] teardown_timeout, how long a driver binary
	// is given to answer stop and then to reap; zero is not set. It is
	// decoded apart from the typed fields (teardownTimeout).
	TeardownTimeout time.Duration `toml:"-"`
}

// The teardown wait's default and bounds ([build] teardown_timeout).
const (
	DefaultTeardown = 60 * time.Second
	minTeardown     = time.Second
	maxTeardown     = time.Hour
)

// Teardown is the teardown wait: [build] teardown_timeout, else 60 s.
func (b BuildSettings) Teardown() time.Duration {
	if b.TeardownTimeout == 0 {
		return DefaultTeardown
	}
	return b.TeardownTimeout
}

// teardownTimeout reads [build] teardown_timeout from the file's bytes, apart
// from Config's typed fields, so that a value of the wrong type gets the
// key's own message. It is refused as the file loads (UX-08), and the
// default is not used in its place (GLOBAL-10).
func teardownTimeout(path string, data []byte) (time.Duration, error) {
	var f struct {
		Build struct {
			TeardownTimeout any `toml:"teardown_timeout"`
		} `toml:"build"`
	}
	if _, err := toml.Decode(string(data), &f); err != nil {
		return 0, nil // the typed decode reports the syntax
	}
	v := f.Build.TeardownTimeout
	if v == nil {
		return 0, nil
	}
	shown := driver.EscapeOutside(path)
	fix := "set it to a duration from 1s to 1h, such as \"90s\", or remove it to " +
		"wait the default 60s"
	s, ok := v.(string)
	if !ok {
		return 0, driver.Fixable(fix, "[build] teardown_timeout in %s: %v is not a "+
			"duration", shown, v)
	}
	d, err := time.ParseDuration(s)
	switch {
	case err != nil:
		return 0, driver.Fixable(fix, "[build] teardown_timeout in %s: %q is not a "+
			"duration", shown, s)
	case d < minTeardown:
		return 0, driver.Fixable(fix, "[build] teardown_timeout in %s: %q is below the "+
			"minimum of 1s", shown, s)
	case d > maxTeardown:
		return 0, driver.Fixable(fix, "[build] teardown_timeout in %s: %q is above the "+
			"maximum of 1h", shown, s)
	}
	return d, nil
}

// OutputSettings is [output].
type OutputSettings struct {
	Color   string `toml:"color"`
	Verbose bool   `toml:"verbose"`
}

// FileOf chooses the one config file a command reads and says how it was
// chosen: the file --config names, else the one WARDEN_CONFIG names, else
// warden.toml in the working directory when it exists, else none (an empty
// path). The path is absolute. A source that a higher one replaces is not
// looked at, so a named file is the only one that is ever opened. Nothing
// here falls through on a failure: an empty --config is an error because the
// next source down can be the warden.toml of a repository the caller meant
// not to use, and a working directory's warden.toml that cannot be examined
// is an error, not "no file".
//
// given says whether --config was given, and value is its path.
func FileOf(given bool, value string) (path, source string, err error) {
	if given {
		if value == "" {
			return "", "", driver.Fixable("pass --config the path of a config "+
				"file, or drop the flag to use WARDEN_CONFIG or ./warden.toml",
				"--config was given an empty path")
		}
		path, err = filepath.Abs(value)
		return path, configFromFlag, err
	}
	if named := os.Getenv(configFromEnv); named != "" {
		path, err = filepath.Abs(named)
		return path, configFromEnv, err
	}
	if path, err = filepath.Abs(ProjectFile); err != nil {
		return "", "", err
	}
	switch _, err := os.Stat(path); {
	case err == nil:
		return path, FoundInDir, nil
	case errors.Is(err, fs.ErrNotExist):
		return "", "", nil
	default:
		return "", "", unreadableConfig(path, FoundInDir, err)
	}
}

// readConfigFile returns the bytes of the config file FileOf chose, or
// the error that says why it cannot be read. No other file is tried in its
// place. The working directory's file must be a regular file once links are
// followed: nobody named it, and a repository can make it a link to a device
// (/dev/zero, a terminal) that would exhaust memory or wait for ever. For the
// same reason it is read up to maxProjectConfig and no further, counted as
// read: a link to a procfs file such as /proc/self/pagemap passes as an
// empty regular file and gives far more. A file named with --config or
// WARDEN_CONFIG is read whole, whatever kind it is.
func readConfigFile(path, source string) ([]byte, error) {
	info, err := os.Stat(path)
	switch {
	case err != nil:
	case info.IsDir():
		err = errIsDirectory
	case source == FoundInDir && !info.Mode().IsRegular():
		err = errNotRegular
	}
	var data []byte
	switch {
	case err != nil:
	case source == FoundInDir:
		data, err = readProjectConfig(path)
	default:
		data, err = os.ReadFile(path)
	}
	if err == nil {
		return data, nil
	}
	if errors.Is(err, errTooLarge) {
		return nil, driver.Fixable("make it 1 MiB or smaller, or name it with "+
			"--config or WARDEN_CONFIG, which reads it whatever its size",
			"cannot read config file %s (%s): %v", driver.EscapeOutside(path),
			source, err)
	}
	if source == FoundInDir {
		return nil, unreadableConfig(path, source, err)
	}
	shown := driver.EscapeOutside(path)
	fix := "pass --config an existing file, or drop it to use WARDEN_CONFIG " +
		"or ./warden.toml"
	if source == configFromEnv {
		fix = "set WARDEN_CONFIG to an existing file, or unset it to use " +
			"./warden.toml"
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, driver.Fixable(fix, "config file %s (from %s) does not exist",
			shown, source)
	case errors.Is(err, errIsDirectory):
		return nil, driver.Fixable(fix, "config file %s (from %s) is a directory",
			shown, source)
	}
	return nil, unreadableConfig(path, source, err)
}

// maxProjectConfig is how many bytes of the working directory's warden.toml
// are read: 1 MiB, far past any real config file.
const maxProjectConfig = 1 << 20

// configBlock is how much each read of the working directory's warden.toml
// asks for: 64 KiB, a multiple of 8, because /proc/self/pagemap refuses a
// read of any other length.
const configBlock = 1 << 16

// errTooLarge marks a working directory's warden.toml that gives more than
// maxProjectConfig bytes, 1 MiB, when read.
var errTooLarge = errors.New("larger than 1 MiB")

// readProjectConfig reads the working directory's warden.toml through
// readCapped.
func readProjectConfig(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return readCapped(f)
}

// readCapped reads r to its end, or errTooLarge once it has given more than
// maxProjectConfig bytes. Every read asks for a whole configBlock, so it reads
// at most maxProjectConfig+configBlock bytes, and the count is of the bytes
// read: a procfs file that stat reports as empty, or a reader that never
// ends, costs no more than that. A read error before the cap is returned as
// it is.
func readCapped(r io.Reader) ([]byte, error) {
	var data []byte
	block := make([]byte, configBlock)
	for {
		n, err := r.Read(block)
		data = append(data, block[:n]...)
		switch {
		case len(data) > maxProjectConfig:
			return nil, errTooLarge
		case errors.Is(err, io.EOF):
			return data, nil
		case err != nil:
			return nil, err
		}
	}
}

// errIsDirectory marks a config file path that names a directory.
var errIsDirectory = errors.New("is a directory")

// errNotRegular marks a working directory's warden.toml that is a device, a
// pipe or a socket, or a link to one.
var errNotRegular = errors.New("not a regular file")

// unreadableConfig is the error for a config file that exists and cannot be
// read; the reason is the operating system's. For a named file its source
// follows "from", as in the other errors that name one.
func unreadableConfig(path, source string, err error) error {
	if source != FoundInDir {
		source = "from " + source
	}
	return driver.Fixable("make it readable, or name another file with "+
		"--config or WARDEN_CONFIG",
		"cannot read config file %s (%s): %s", driver.EscapeOutside(path),
		source, OSReason(err))
}

// OSReason is the operating system's reason for a failed file operation,
// without the operation and the path that *fs.PathError puts before it,
// escaped for printing.
func OSReason(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return driver.EscapeOutside(err.Error())
}

// FileLine says which config file a command read and how it was chosen.
// Every command that reads configuration prints it, so that the working
// directory's file is never used without a word. The path is escaped: a
// directory whose name holds a newline or an escape sequence would
// otherwise print a second line, or erase this one, in a terminal.
func FileLine(cfg *Config) string {
	if cfg.File == "" {
		return "config: none (no --config, no WARDEN_CONFIG, no " +
			"./warden.toml): defaults apply"
	}
	return "config: " + driver.EscapeOutside(cfg.File) + " (" + cfg.FileSource + ")"
}

// Load reads the one config file (FileOf) and applies the
// environment variables over it. It reads no other file and merges none.
// WARDEN_UPSTREAM_CA_CERTS is not applied here: it replaces [relay]
// upstream_ca_certs, and upstreamCAPaths reads both. given and flag are
// FileOf's.
func Load(given bool, flag string) (*Config, error) {
	path, source, err := FileOf(given, flag)
	if err != nil {
		return nil, err
	}
	cfg := &Config{
		Output: OutputSettings{Color: "auto"},
	}
	var data []byte
	if path != "" {
		if data, err = readConfigFile(path, source); err != nil {
			return nil, err
		}
	}
	// TRANSITIONAL(one-config-file)
	if err := formerUserConfig(path); err != nil {
		return nil, err
	}
	if path != "" {
		if err := decodeConfig(path, data, cfg); err != nil {
			return nil, err
		}
		cfg.File, cfg.FileSource = path, source
	}

	// Environment variable overrides. WARDEN_CTR_CLI and WARDEN_RELAY_IMAGE are
	// a container driver's, which it reads (DRV-C9). The build's input is
	// resolved apart (inputFor.resolve).
	if d := os.Getenv("WARDEN_DRIVER"); d != "" {
		cfg.Runtime.Driver, cfg.Runtime.DriverSource = d, SourceEnv
	}
	if g := os.Getenv(SourceGuestEnv); g != "" {
		cfg.Runtime.Guest, cfg.Runtime.GuestSource = g, SourceGuestEnv
	}
	cfg.Drivers.EnvPrefer = os.Getenv(EnvDriverPrefer)
	cfg.Drivers.EnvInstall = os.Getenv(EnvDriverInstall)
	if os.Getenv("NO_COLOR") != "" {
		cfg.Output.Color = "never"
	}
	if os.Getenv("WARDEN_VERBOSE") != "" {
		cfg.Output.Verbose = true
	}

	return cfg, nil
}

// decodeConfig decodes the config file's bytes into cfg and makes the checks
// that are made as the file loads ([vm] build_link, [vm] dns, [build]
// teardown_timeout, [relay] trailing_download_timeout_seconds). Its messages
// and the source labels it sets print the path escaped.
func decodeConfig(file string, data []byte, cfg *Config) error {
	path := driver.EscapeOutside(file)
	md, err := toml.Decode(string(data), cfg)
	if err != nil {
		return driver.Fixable("fix the TOML syntax in "+path, "parsing %s: %v", path, err)
	}
	if _, err := toml.Decode(string(data), &cfg.Tree); err != nil {
		return err
	}
	if cfg.Build.TeardownTimeout, err = teardownTimeout(file, data); err != nil {
		return err
	}
	cfg.Relay.TrailingDownloadTimeout, err = trailingDownloadTimeout(file, data)
	if err != nil {
		return err
	}
	if cfg.Relay.TrailingDownloadTimeout != 0 {
		cfg.Relay.TrailingSource = driver.EscapeOutside(filepath.Base(file))
	}
	if md.IsDefined("vm", "build_link") {
		if _, err := checkBuildLink(cfg.VM.BuildLink); err != nil {
			return driver.Fixable(
				fmt.Sprintf("set [vm] build_link in %s to a valid /30, e.g. "+
					"build_link = %q, or remove it to use the default",
					path, exampleBuildLink),
				"[vm] build_link in %s: %v", path, err)
		}
		cfg.VM.BuildLinkSource = driver.EscapeOutside(filepath.Base(file))
	}
	if md.IsDefined("vm", "dns") {
		if len(cfg.VM.DNS) == 0 {
			return driver.Fixable("remove [vm] dns from "+path+" to use the host's "+
				"resolvers", "[vm] dns in %s is empty", path)
		}
		// The claim's own check of upstream_dns. The build link and each
		// driver's reachability rule wait for the driver, at build start and
		// in doctor: a loopback resolver is usable by vz's host-side relay.
		addrs, err := relaycfg.ParseUpstreamDNS(cfg.VM.DNS, nil)
		if err != nil {
			return driver.Fixable(
				fmt.Sprintf("set [vm] dns in %s to IPv4 addresses of DNS "+
					"servers, e.g. dns = [%q], or remove [vm] dns to use the "+
					"host's resolvers", path, exampleDNS),
				"[vm] dns in %s: %v", path, err)
		}
		cfg.VM.DNSAddrs = addrs
		cfg.VM.DNSSource = driver.EscapeOutside(filepath.Base(file))
	}
	if len(cfg.VM.UpstreamAllow) > 0 {
		cfg.VM.UpstreamAllowSource = driver.EscapeOutside(filepath.Base(file))
	}
	return nil
}

// exampleDNS is the resolver address [vm] dns fixes suggest.
const exampleDNS = "10.20.0.53"

// exampleBuildLink is the valid non-default value fixes suggest.
const exampleBuildLink = "100.126.255.252/30"

// checkBuildLink parses a configured build link and checks it against
// BuildWarden's own ranges.
func checkBuildLink(s string) (buildlink.Link, error) {
	link, err := buildlink.Parse(s)
	if err != nil {
		return buildlink.Link{}, err
	}
	if err := link.Disjoint(linkRanges); err != nil {
		return buildlink.Link{}, err
	}
	return link, nil
}

// ValidateCapture refuses a capture mode that is none of the three.
func ValidateCapture(c string) error {
	switch c {
	case "", "none", "headers", "bodies", "all":
		return nil
	default:
		return driver.Fixable("",
			"invalid capture mode %q (valid: none, headers, bodies, all)", c)
	}
}

// InputSettings is a build's input as a table of the config file sets it: [build],
// [build.guest.<os>] and [build.driver.<name>] each hold one.
type InputSettings struct {
	Dockerfile string `toml:"dockerfile"`
	Script     string `toml:"script"`
	Image      string `toml:"image"`
}

// ResolveBuildLink returns the build link and where it came from: the flag,
// then [vm] build_link (already checked at load), then the default. The flag
// is checked here, before any driver work.
func ResolveBuildLink(cfg *Config, flag string) (buildlink.Link, string, error) {
	if flag != "" {
		link, err := checkBuildLink(flag)
		if err != nil {
			return buildlink.Link{}, "", driver.Fixable(
				fmt.Sprintf("pass --build-link a valid /30, e.g. --build-link %s",
					exampleBuildLink),
				"--build-link: %v", err)
		}
		return link, "--build-link", nil
	}
	if cfg.VM.BuildLink != "" {
		link, err := checkBuildLink(cfg.VM.BuildLink)
		if err != nil {
			return buildlink.Link{}, "", driver.Fixable("",
				"[vm] build_link in %s: %v", cfg.VM.BuildLinkSource, err)
		}
		return link, cfg.VM.BuildLinkSource, nil
	}
	return buildlink.Default(), "default", nil
}

// AbsFile is the absolute path of the config file warden read, or ""
// when it read none.
func AbsFile(cfg *Config) string {
	if cfg.File == "" {
		return ""
	}
	if abs, err := filepath.Abs(cfg.File); err == nil {
		return abs
	}
	return cfg.File
}

// The flags, the variables and the keys that name a driver and a guest, as the
// lines and the errors give what named one.
const (
	SourceFlag        = "--driver"
	SourceEnv         = "WARDEN_DRIVER"
	SourceFile        = "config"
	SourceGuestFlag   = "--guest"
	SourceGuestEnv    = "WARDEN_GUEST"
	SourceGuestConfig = "[runtime] guest"
)

// The variables that replace keys of [drivers].
const (
	EnvDriverPrefer  = "WARDEN_DRIVER_PREFER"
	EnvDriverInstall = "WARDEN_DRIVER_INSTALL"
)

// Key is what the config file holds at key of the dotted table, as it is
// spelt there, for a key that is not warden's to read.
func (cfg *Config) Key(table, key string) (any, bool) {
	at := cfg.Tree
	for _, part := range strings.Split(table, ".") {
		at, _ = at[part].(map[string]any)
	}
	v, ok := at[key]
	return v, ok
}
