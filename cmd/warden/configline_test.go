package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/drivers"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// A path that holds a newline or an escape sequence is printed escaped, so
// the config: line stays one line and cannot forge or erase another, on
// stderr and in doctor's report alike. Its errors print it escaped too.
func TestConfigLineEscapesThePath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows file names cannot hold control characters")
	}
	const evil = "evil\n[warden] config: none\x1b[2K\x1b[1Ax"
	const shown = `evil\n[warden] config: none\x1b[2K\x1b[1Ax`
	setup := func(t *testing.T, body string) string {
		wardentest.InConfigFiles(t, "")
		parent := filepath.Dir(wardentest.ConfigPath(t))
		dir := filepath.Join(parent, evil)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		wardentest.Write(t, dir, config.ProjectFile, body)
		t.Chdir(dir)
		return filepath.Join(parent, shown, config.ProjectFile)
	}
	t.Run("the line", func(t *testing.T) {
		want := "[warden] config: " + setup(t, "") + " (found in the working directory)\n"
		t.Setenv("PATH", t.TempDir())
		stderr := wardentest.CaptureLog(t)
		_ = runClean(cleanCmd, nil)
		line, _, _ := strings.Cut(stderr.String(), "\n")
		if line+"\n" != want {
			t.Errorf("stderr starts %q, want %q", stderr.String(), want)
		}
		if strings.ContainsRune(line, 0x1b) {
			t.Errorf("the line holds an escape character: %q", line)
		}
	})
	t.Run("an error", func(t *testing.T) {
		path := setup(t, wardentest.NotTOML)
		_, err := config.Load(wardentest.ConfigFlag())
		if err == nil || !strings.Contains(err.Error(), "parsing "+path+":") {
			t.Fatalf("got %v, want it to name %s", err, path)
		}
		if strings.ContainsAny(err.Error(), "\n\x1b") {
			t.Errorf("the error holds a control character: %q", err)
		}
	})
}

// A driver the file names that warden cannot find is reported after the
// config: line, which says which file named it.
func TestConfigLineBeforeAnUnknownDriver(t *testing.T) {
	const msg = `driver "bogus" is not installed`
	wardentest.InConfigFiles(t, "[runtime]\ndriver = \"bogus\"\n")
	want := "config: " + wardentest.ConfigPath(t) + " (found in the working directory)"
	stderr := wardentest.CaptureLog(t)
	cfg, err := announcedConfig()
	if err != nil {
		t.Fatalf("announcedConfig: %v", err)
	}
	if _, err := driverFlags.SelectDriver(cfg, drivers.ReachInstall); err == nil || !strings.Contains(err.Error(), msg) {
		t.Fatalf("selectDriver: %v, want %s", err, msg)
	}
	if got := stderr.String(); got != "[warden] "+want+"\n" {
		t.Errorf("stderr is %q, want the config: line", got)
	}
	var report bytes.Buffer
	doctorCmd.SetOut(&report)
	t.Cleanup(func() { doctorCmd.SetOut(nil) })
	if err := doctorCmd.RunE(doctorCmd, nil); err == nil ||
		!strings.Contains(err.Error(), msg) {
		t.Fatalf("doctor: %v, want %s", err, msg)
	}
	if got := report.String(); got != want+"\n" {
		t.Errorf("doctor's report is %q, want the config: line", got)
	}
}

// Every command that reads configuration says which file it read, without
// --verbose: build, shell, clean, setup and image prepare on stderr with the
// [warden] prefix, as their first line and with nothing of it on stdout;
// doctor as the first line of its report, on stdout.
func TestConfigLineOnEveryCommandThatReadsConfiguration(t *testing.T) {
	// Each command is stopped soon after its configuration has loaded: build
	// and shell are named no input, and the others are the fake's.
	onStderr := map[string]func() error{
		"build":         func() error { return runBuild(buildCmd, nil) },
		"shell":         func() error { return runShell(shellCmd, nil) },
		"clean":         func() error { return runClean(cleanCmd, nil) },
		"setup":         func() error { return setupCmd.RunE(setupCmd, nil) },
		"image prepare": func() error { return runImagePrepare(imagePrepareCmd, nil) },
	}
	for name, run := range onStderr {
		t.Run(name, func(t *testing.T) {
			wardentest.InConfigFiles(t, "[output]\nverbose = false\n")
			t.Setenv("PATH", t.TempDir())
			t.Setenv(config.SourceEnv, wardentest.UseFake(t, config.KindContainer))
			want := "[warden] config: " + wardentest.ConfigPath(t) +
				" (found in the working directory)\n"
			stderr := wardentest.CaptureLog(t)
			stdout := wardentest.CaptureStdout(t, func() { _ = run() })
			if !strings.HasPrefix(stderr.String(), want) {
				t.Errorf("stderr starts %q, want %q", stderr.String(), want)
			}
			if strings.Contains(stdout, "config:") {
				t.Errorf("the config line is on stdout: %q", stdout)
			}
		})
	}
	t.Run("doctor", func(t *testing.T) {
		wardentest.InConfigFiles(t, "[output]\nverbose = false\n")
		t.Setenv("PATH", t.TempDir())
		t.Setenv(config.SourceEnv, wardentest.UseFake(t, config.KindContainer))
		want := "config: " + wardentest.ConfigPath(t) + " (found in the working directory)\n"
		stderr := wardentest.CaptureLog(t)
		var report bytes.Buffer
		doctorCmd.SetOut(&report)
		t.Cleanup(func() { doctorCmd.SetOut(nil) })
		_ = doctorCmd.RunE(doctorCmd, nil)
		if !strings.HasPrefix(report.String(), want) {
			t.Errorf("doctor's report starts %q, want %q", report.String(), want)
		}
		if strings.Contains(stderr.String(), "config:") {
			t.Errorf("doctor's config line is on stderr: %q", stderr.String())
		}
	})
}

// A load that fails prints its error, which names the file, and no config:
// line.
func TestNoConfigLineWhenTheLoadFails(t *testing.T) {
	wardentest.InConfigFiles(t, "")
	wardentest.GiveConfigFlag(t, filepath.Join(t.TempDir(), "missing.toml"))
	stderr := wardentest.CaptureLog(t)
	var report bytes.Buffer
	doctorCmd.SetOut(&report)
	t.Cleanup(func() { doctorCmd.SetOut(nil) })
	for name, run := range map[string]func() error{
		"build":  func() error { return runBuild(buildCmd, nil) },
		"doctor": func() error { return doctorCmd.RunE(doctorCmd, nil) },
	} {
		if err := run(); err == nil {
			t.Errorf("%s: no error for a named file that does not exist", name)
		}
	}
	if got := stderr.String() + report.String(); got != "" {
		t.Errorf("a failed load printed %q", got)
	}
}

// The file a command read is recorded for the background image prepare,
// absolute, and none is recorded when none was read.
func TestConfigFileRecordedForTheDetachedPrepare(t *testing.T) {
	t.Cleanup(func() { driver.ConfigFile = "" })
	t.Run("a file", func(t *testing.T) {
		wardentest.InConfigFiles(t, "")
		path := wardentest.Write(t, t.TempDir(), "ci.toml", "")
		wardentest.GiveConfigFlag(t, path)
		if _, err := resolveConfig(); err != nil || driver.ConfigFile != path {
			t.Errorf("recorded %q, %v; want %s", driver.ConfigFile, err, path)
		}
	})
	t.Run("none", func(t *testing.T) {
		wardentest.InConfigFiles(t, "")
		if _, err := resolveConfig(); err != nil || driver.ConfigFile != "" {
			t.Errorf("recorded %q, %v; want none", driver.ConfigFile, err)
		}
	})
}
