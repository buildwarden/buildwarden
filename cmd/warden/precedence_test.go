package main

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/fatih/color"

	"github.com/buildwarden/buildwarden/internal/build"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/drivers"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// precedenceLevel is one level of a key: the config file's (file holds the
// TOML), or a variable's or a flag's (set sets it). want is the value the
// key resolves to when this is the highest level set.
type precedenceLevel struct {
	name string
	file string
	set  func(t *testing.T)
	want string
}

// resetPrecedenceFlags clears, when the test ends, the flags this file sets
// that InConfigFiles does not reset, and the variables it reads.
func resetPrecedenceFlags(t *testing.T) {
	t.Helper()
	for _, name := range []string{"WARDEN_RELAY_IMAGE", "WARDEN_CTR_CLI", "WARDEN_VERBOSE",
		"NO_COLOR"} {
		t.Setenv(name, "")
	}
	noColor := color.NoColor
	t.Cleanup(func() {
		flagBuild.Output, flagBuild.Capture, flagBuild.BuildLink = "", "", ""
		flagColor = ""
		flagBuild.CPUs, flagBuild.MemoryMB = 0, 0
		flagBuild.NoCompress, flagVerbose = false, false
		color.NoColor = noColor
	})
}

func setEnv(name, v string) func(*testing.T) {
	return func(t *testing.T) { t.Setenv(name, v) }
}

func setFlag(p *string, v string) func(*testing.T) {
	return func(*testing.T) { *p = v }
}

func setIntFlag(p *int, v int) func(*testing.T) {
	return func(*testing.T) { *p = v }
}

// The precedence, key by key, as the design's table has it: for every key,
// each level that exists replaces the levels below it, flag over variable
// over the config file over the default. Each row sets the levels from the
// file up to one, and the value is that level's. A driver's own keys are resolved
// by the driver (driver/drivercmd's settings_test.go). [relay] upstream_ca_certs
// is not here: its variable replaces the key, and both set is the
// transitional error (TestUpstreamCAPaths, TestUpstreamCAsBothSet).
func TestPrecedenceKeyByKey(t *testing.T) {
	str := func(s string) string { return strconv.Quote(s) }
	resolved := func(f func(*config.Config) (string, error)) func(*testing.T, *config.Config) string {
		return func(t *testing.T, cfg *config.Config) string {
			v, err := f(cfg)
			if err != nil {
				t.Fatalf("resolving: %v", err)
			}
			return v
		}
	}
	keys := []struct {
		key    string
		def    string
		get    func(*testing.T, *config.Config) string
		levels []precedenceLevel
	}{
		{"[runtime] guest", "",
			resolved(func(c *config.Config) (string, error) {
				g, _, err := drivers.AskedGuest(c, "amd64")
				if g == (config.GuestSpec{}) {
					return "", err
				}
				return g.String(), err
			}),
			[]precedenceLevel{
				{name: "file", file: "[runtime]\nguest = \"linux\"\n",
					want: "vm:linux/amd64"},
				{name: "WARDEN_GUEST", set: setEnv(config.SourceGuestEnv, "windows/arm64"),
					want: "vm:windows/arm64"},
				{name: "--guest", set: func(*testing.T) {
					driverFlags.guestValue, driverFlags.guestGiven = "container:linux", true
				}, want: "container:linux/amd64"},
			}},
		{"[runtime] driver", "",
			func(_ *testing.T, c *config.Config) string { return c.Runtime.Driver },
			[]precedenceLevel{
				{name: "file", file: "[runtime]\ndriver = \"qemu\"\n",
					want: "qemu"},
				{name: "WARDEN_DRIVER", set: setEnv("WARDEN_DRIVER", "vz"),
					want: "vz"},
				{name: "--driver", set: setFlag(&flagDriver, "hyperv"),
					want: "hyperv"},
			}},
		{"[relay] system_ca_bundle", "true",
			func(_ *testing.T, c *config.Config) string {
				return fmt.Sprint(config.ResolveSystemCA(c))
			},
			[]precedenceLevel{
				{name: "file", file: "[relay]\nsystem_ca_bundle = false\n",
					want: "false"},
			}},
		{"[relay] system_ca_unchecked", "warn",
			resolved(func(c *config.Config) (string, error) {
				u, err := config.ResolveUnchecked(c)
				return string(u), err
			}),
			[]precedenceLevel{
				{name: "file", file: "[relay]\nsystem_ca_unchecked = \"stop\"\n",
					want: "stop"},
			}},
		{"[relay] malformed_ca_certs", "refuse",
			resolved(func(c *config.Config) (string, error) {
				m, err := config.ResolveMalformed(c)
				return string(m), err
			}),
			[]precedenceLevel{
				{name: "file", file: "[relay]\nmalformed_ca_certs = \"skip\"\n",
					want: "skip"},
			}},
		{"[build] output_dir", "warden-output",
			func(_ *testing.T, c *config.Config) string { return flagBuild.ResolveOutputDir(c) },
			[]precedenceLevel{
				{name: "file", file: "[build]\noutput_dir = \"from-file\"\n",
					want: "from-file"},
				{name: "-o", set: setFlag(&flagBuild.Output, "from-flag"),
					want: "from-flag"},
			}},
		{"[build] capture", "", resolved(flagBuild.ResolveCapture),
			[]precedenceLevel{
				{name: "file", file: "[build]\ncapture = \"headers\"\n",
					want: "headers"},
				{name: "--capture", set: setFlag(&flagBuild.Capture, "bodies"),
					want: "bodies"},
			}},
		{"[build] tmpdir", ".", func(t *testing.T, c *config.Config) string {
			v, err := build.ResolveTempDir(c, flagBuild.TempDir)
			if err != nil {
				t.Fatal(err)
			}
			return filepath.Base(v)
		}, []precedenceLevel{
			{name: "file",
				file: "[build]\ntmpdir = " + str(filepath.Join("x", "file-tmp")) +
					"\n", want: "file-tmp"},
			{name: "--tmpdir",
				set:  setFlag(&flagBuild.TempDir, filepath.Join("x", "flag-tmp")),
				want: "flag-tmp"},
		}},
		{"[vm] cpus", "0", func(_ *testing.T, c *config.Config) string {
			return fmt.Sprint(build.VMFlagOr(flagBuild.CPUs, c.VM.CPUs, true))
		}, []precedenceLevel{
			{name: "file", file: "[vm]\ncpus = 3\n", want: "3"},
			{name: "--cpus", set: setIntFlag(&flagBuild.CPUs, 5), want: "5"},
		}},
		{"[vm] memory_mb", "0", func(_ *testing.T, c *config.Config) string {
			return fmt.Sprint(build.VMFlagOr(flagBuild.MemoryMB, c.VM.MemoryMB, true))
		}, []precedenceLevel{
			{name: "file", file: "[vm]\nmemory_mb = 3072\n", want: "3072"},
			{name: "--memory", set: setIntFlag(&flagBuild.MemoryMB, 5120), want: "5120"},
		}},
		{"[vm] build_link", "default", func(t *testing.T, c *config.Config) string {
			_, source, err := config.ResolveBuildLink(c, flagBuild.BuildLink)
			if err != nil {
				t.Fatal(err)
			}
			return source
		}, []precedenceLevel{
			{name: "file", file: "[vm]\nbuild_link = " + str("100.126.255.252/30") + "\n",
				want: config.ProjectFile},
			{name: "--build-link", set: setFlag(&flagBuild.BuildLink, "100.126.255.252/30"),
				want: "--build-link"},
		}},
		{"[vm] dns", "[]", func(_ *testing.T, c *config.Config) string {
			return fmt.Sprint(c.VM.DNSAddrs)
		}, []precedenceLevel{
			{name: "file", file: wardentest.VMDNSFile(`"10.20.0.53"`), want: "[10.20.0.53]"},
		}},
		{"[vm] upstream_allow", "[]", func(_ *testing.T, c *config.Config) string {
			return fmt.Sprint(c.VM.UpstreamAllow)
		}, []precedenceLevel{
			{name: "file", file: wardentest.UpstreamAllowFile(`"10.20.0.80"`), want: "[10.20.0.80]"},
		}},
		{"[relay] trailing_download_timeout_seconds", "0",
			func(_ *testing.T, c *config.Config) string {
				return fmt.Sprint(c.Relay.TrailingDownloadTimeout)
			}, []precedenceLevel{
				{name: "file", file: wardentest.TrailingFile("30"), want: "30"},
			}},
		{"[output] color", "auto", func(_ *testing.T, c *config.Config) string {
			return c.Output.Color
		}, []precedenceLevel{
			{name: "file", file: "[output]\ncolor = \"always\"\n", want: "always"},
			{name: "NO_COLOR", set: setEnv("NO_COLOR", "1"), want: "never"},
			{name: "--color", set: setFlag(&flagColor, "always"), want: "always"},
		}},
	}
	for _, k := range keys {
		for n := 0; n <= len(k.levels); n++ {
			name, want := "default", k.def
			if n > 0 {
				name, want = k.levels[n-1].name, k.levels[n-1].want
			}
			t.Run(k.key+" from "+name, func(t *testing.T) {
				body := ""
				for _, l := range k.levels[:n] {
					body += l.file
				}
				wardentest.InConfigFiles(t, body)
				resetPrecedenceFlags(t)
				for _, l := range k.levels[:n] {
					if l.set != nil {
						l.set(t)
					}
				}
				cfg, err := resolveConfig()
				if err != nil {
					t.Fatalf("resolveConfig: %v", err)
				}
				if got := k.get(t, cfg); got != want {
					t.Errorf("got %q, want %q", got, want)
				}
			})
		}
	}
}

// The levels that can turn a setting one way only, asserted as far as they
// can say (the design's table hands on what they cannot): --no-compress turns
// compression off and cannot undo the file's false; -v and WARDEN_VERBOSE
// turn verbose on.
func TestPrecedenceOneWayLevels(t *testing.T) {
	for _, tc := range []struct {
		name, file string
		set        func(*testing.T)
		get        func(*config.Config) bool
		want       bool
	}{
		{"compress by default", "", nil, flagBuild.ResolveCompress, true},
		{"compress = false", "[build]\ncompress = false\n", nil, flagBuild.ResolveCompress, false},
		{"--no-compress over compress = true", "[build]\ncompress = true\n",
			func(*testing.T) { flagBuild.NoCompress = true }, flagBuild.ResolveCompress, false},
		{"verbose by default", "", nil, verbose, false},
		{"verbose = true", "[output]\nverbose = true\n", nil, verbose, true},
		{"WARDEN_VERBOSE over verbose = false", "[output]\nverbose = false\n",
			setEnv("WARDEN_VERBOSE", "1"), verbose, true},
		{"-v over verbose = false", "[output]\nverbose = false\n",
			func(*testing.T) { flagVerbose = true }, verbose, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wardentest.InConfigFiles(t, tc.file)
			resetPrecedenceFlags(t)
			if tc.set != nil {
				tc.set(t)
			}
			cfg, err := resolveConfig()
			if err != nil {
				t.Fatalf("resolveConfig: %v", err)
			}
			if got := tc.get(cfg); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func verbose(c *config.Config) bool { return c.Output.Verbose }

// TestLoadConfig_Defaults is UX-07's automated part: with no file named, none
// in the working directory and no variable set, every setting is its default
// and no file is read.
func TestLoadConfig_Defaults(t *testing.T) {
	wardentest.InConfigFiles(t, "")
	resetPrecedenceFlags(t)
	t.Setenv(config.EnvDriverInstall, "") // every other test turns downloads off
	cfg, err := resolveConfig()
	if err != nil {
		t.Fatalf("resolveConfig: %v", err)
	}
	want := &config.Config{Output: config.OutputSettings{Color: "auto"}}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("got  %+v\nwant %+v", cfg, want)
	}
	if line := config.FileLine(cfg); !strings.HasPrefix(line, "config: none") {
		t.Errorf("config line %q", line)
	}
}
