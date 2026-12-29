package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/drivers"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// inRuntimeDrivers is inDriverDir with a driver for each of the three runtimes
// on PATH, and with nothing of this host's builds to read or clean.
func inRuntimeDrivers(t *testing.T, conf string) string {
	t.Helper()
	dir := inDriverDir(t, conf)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	for _, name := range config.RuntimeDrivers {
		wardentest.PutTestDriver(t, dir, name, "container:linux/"+runtime.GOARCH)
	}
	return dir
}

// Each setting of the old copy is refused for each of the three, alone, with
// what to write, and is not warden's to refuse for a driver of another kind
// (UX-03).
func TestOldSettings(t *testing.T) {
	const byRuntime = "name the runtime as the driver, as --driver docker"
	for _, tc := range []struct {
		conf, env string // env is WARDEN_CTR_CLI
		place     string // "" is one that is not refused
		fix       string // <name> is the driver's
	}{
		{env: "docker", place: "WARDEN_CTR_CLI", fix: "unset it, and " + byRuntime},
		{conf: "[driver.container]\ncli = \"docker\"", place: "[driver.container] cli",
			fix: "remove it, and " + byRuntime},
		{conf: "[runtime]\ncli = \"docker\"", place: "[runtime] cli",
			fix: "remove it, and " + byRuntime},
		{conf: "[driver.<name>]\ncli = \"docker\"", place: "[driver.<name>] cli",
			fix: "remove it, and " + byRuntime},
		// No value but the three is repeated: a repository's file may hold anything.
		{conf: "[runtime]\ncli = \"./rt\"", place: "[runtime] cli", fix: "remove it, and name " +
			"the runtime as the driver, as --driver finch, podman or docker"},
		{conf: "[runtime]\ncli = [1]", place: "[runtime] cli", fix: "remove it, and name " +
			"the runtime as the driver, as --driver finch, podman or docker"},
		{conf: "[driver.container]\nrelay_image = \"r:1\"", place: "[driver.container] relay_image",
			fix: "write it as [driver.<name>] relay_image"},
		{conf: "[runtime]\nrelay_image = \"r:1\"", place: "[runtime] relay_image",
			fix: "write it as [driver.<name>] relay_image"},
		{conf: "[driver.container]\nstart_finch_vm = false",
			place: "[driver.container] start_finch_vm", fix: "write it as [driver.finch] start_vm"},
		{conf: "[driver.<name>]\nstart_finch_vm = false",
			place: "[driver.<name>] start_finch_vm", fix: "write it as [driver.finch] start_vm"},
		{conf: "[driver.container]\nrelay_source = \"image\"",
			place: "[driver.container] relay_source", fix: "write it as [driver.<name>] relay_source"},
		{conf: "[driver.container]\nrelay_shapes = \"/s\"",
			place: "[driver.container] relay_shapes", fix: "write it as [driver.<name>] relay_shapes"},
		{conf: "[driver.container]\nrelay_verify = \"off\"",
			place: "[driver.container] relay_verify", fix: "write it as [driver.<name>] relay_verify"},
		// What the three read themselves.
		{conf: "[driver.<name>]\nrelay_image = \"r:1\"\nrelay_source = \"image\"\n" +
			"[driver]\nrelay_source = \"image\""},
	} {
		for _, name := range []string{"finch", "podman", "docker", "container", "qemu"} {
			as := strings.NewReplacer("<name>", name).Replace
			t.Run(name+" "+tc.place+tc.env, func(t *testing.T) {
				wardentest.InConfigFiles(t, as(tc.conf)+"\n")
				t.Setenv("WARDEN_CTR_CLI", tc.env)
				cfg, err := config.Load(wardentest.ConfigFlag())
				if err != nil {
					t.Fatal(err)
				}
				err = drivers.CheckOldSettings(cfg, name)
				if tc.place == "" || name == "container" || name == "qemu" {
					if err != nil {
						t.Errorf("refused: %v", err)
					}
					return
				}
				place := as(tc.place)
				if tc.env == "" {
					place += " in " + wardentest.ConfigPath(t)
				}
				wardentest.WantFixable(t, err, name+" does not read the settings of the old container "+
					"driver:\n  "+place+": "+as(tc.fix),
					"change each as its line says")
			})
		}
	}
}

// Every old setting that is set is named in one error, by build, shell, doctor
// and clean, before the driver is asked for more than its describe or anything
// is made; also where the new key is set too. driver which goes on.
func TestOldSettingsStopEveryCommand(t *testing.T) {
	inRuntimeDrivers(t, "[driver.container]\nrelay_image = \"r:1\"\n"+
		"[driver.podman]\nrelay_image = \"r:2\"\n[build]\nimage = \"i:1\"\n")
	t.Setenv("WARDEN_CTR_CLI", "docker")
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("WARDEN_TEST_LOG", log)
	for _, command := range []string{"build", "shell", "doctor", "clean"} {
		_, err := runWarden(t, command, "--driver", "podman")
		wardentest.WantFixable(t, err, "podman does not read the settings of the old container driver:\n"+
			"  WARDEN_CTR_CLI: unset it, and name the runtime as the driver, as --driver docker\n"+
			"  [driver.container] relay_image in "+wardentest.ConfigPath(t)+": write it as [driver.podman] "+
			"relay_image",
			"change each as its line says")
	}
	if data, err := os.ReadFile(log); err == nil {
		t.Errorf("the driver was asked:\n%s", data)
	}
	wantNotRun(t, filepath.Join(t.TempDir(), "none"))
	if _, err := runWarden(t, "driver", "which", "--driver", "podman"); err != nil {
		t.Errorf("driver which: %v", err)
	}
}

// --runtime, which the three do not have, is refused with the driver to name.
func TestOldRuntimeFlag(t *testing.T) {
	inRuntimeDrivers(t, "")
	for given, want := range map[string]string{"--runtime=docker": "docker",
		"--runtime=nerdctl": "finch, podman or docker"} {
		for _, command := range []string{"build", "shell", "doctor", "clean"} {
			_, err := runWarden(t, command, "--driver", "finch", given)
			wardentest.WantFixable(t, err, `unknown flag --runtime for driver "finch"`,
				"name the runtime as the driver: --driver "+want)
		}
	}
	// Another driver never had it: its error is any unknown flag's.
	wardentest.PutTestDriver(t, os.Getenv("PATH"), "one", "vm:linux/"+runtime.GOARCH)
	_, err := runWarden(t, "build", "--driver", "one", "--runtime=docker")
	wardentest.WantFixable(t, err, `unknown flag --runtime for driver "one"`,
		"see 'warden build --driver one --help' for the flags this driver takes")
}

// clean names every live build of this user's to the driver as kept, of any
// driver: podman and the old copy can share one runtime (DRV-58).
func TestCleanKeepsEveryDriversLiveBuilds(t *testing.T) {
	inRuntimeDrivers(t, "")
	wardentest.InLocks(t)
	for drv, id := range map[string]string{"podman": "aaaaaaaa", "container": "bbbbbbbb"} {
		live, err := drivers.StartRecord(drivers.Record{Driver: drv, ID: id, Contract: drivers.ContractVersion})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = live.End() }()
	}
	// A build that ended without removing its lock is not live.
	dead := drivers.BuildFiles("container", "cccccccc") + ".lock"
	if err := os.WriteFile(dead, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("WARDEN_TEST_LOG", log)
	if _, err := runWarden(t, "clean", "--driver", "podman"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, line := range strings.Split(string(data), "\n") {
		if request, ok := strings.CutPrefix(line, "clean "); ok {
			var got struct {
				KeepIDs []string `json:"keep_ids"`
			}
			if err := json.Unmarshal([]byte(request), &got); err != nil {
				t.Fatal(err)
			}
			kept = got.KeepIDs
		}
	}
	slices.Sort(kept)
	if !slices.Equal(kept, []string{"aaaaaaaa", "bbbbbbbb"}) {
		t.Errorf("clean was sent keep_ids %v, want both live builds alone:\n%s", kept, data)
	}
}
