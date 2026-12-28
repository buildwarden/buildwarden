package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// inRuntimeDrivers is inDriverDir with a driver for each of the three runtimes
// on PATH, and with nothing of this host's builds to read or clean.
func inRuntimeDrivers(t *testing.T, conf string) string {
	t.Helper()
	dir := inDriverDir(t, conf)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	for _, name := range runtimeDrivers {
		putTestDriver(t, dir, name, "container:linux/"+runtime.GOARCH)
	}
	return dir
}

// The old copy of the container driver, here beside warden, runs when it is
// named or in a list someone wrote, and never from the built-in list, whose
// error names what to install and the old copy, once each.
func TestOldCopyIsNeverPickedByItself(t *testing.T) {
	arch := runtime.GOARCH
	which := []string{"driver", "which", "--guest", "container:linux"}

	dir := inDriverDir(t, "")
	out, err := runWarden(t, which...)
	if err == nil || !strings.HasPrefix(out, "driver: none for container:linux/"+arch) ||
		strings.Contains(out, "\n  container ") {
		t.Errorf("with the old copy alone: %v\n%s", err, out)
	}
	const three = "install the driver of the runtime you have: warden-driver-finch, " +
		"warden-driver-podman or warden-driver-docker (" + runtimeDriversURL + ")"
	const others = ", ask for another guest with --guest, or name a driver with --driver"
	const old = "; --driver container runs the old copy that came with warden"
	noFit := func(want string) {
		t.Helper()
		_, err := runWarden(t, "build", "--guest", "container:linux")
		var msg string
		if err != nil {
			msg = err.Error()
		}
		wantFixable(t, err, msg, want)
		if !strings.Contains(msg, "\n  finch: not installed\n") {
			t.Errorf("the three are not listed: %s", msg)
		}
	}
	noFit(three + others + old)

	for _, args := range [][]string{{"--driver", "container"}, nil} {
		if args == nil {
			t.Setenv(envDriverPrefer, "vz,container")
		}
		out, err := runWarden(t, append(slices.Clone(which), args...)...)
		if err != nil || !strings.HasPrefix(out, "driver: container for ") {
			t.Errorf("named by %q or in a list: %v\n%s", args, err, out)
		}
	}

	// In a list that was tried, it is a candidate as any other, with its reason
	// and no line of its own.
	putTestDriver(t, dir, "container", "vm:plan9/"+arch)
	t.Setenv(envDriverPrefer, "finch,container")
	noFit("install the driver of the runtime you have: warden-driver-finch (" +
		runtimeDriversURL + ")" + others)
}

// Without the old copy the error does not name it, and a driver that is there
// without its program is not among those to install: its program is.
func TestNoContainerDriverFits(t *testing.T) {
	c := &driverChoice{guest: statedGuest("container:linux/arm64"),
		guestSource: sourceGuestFlag, candidates: []driverCandidate{
			{Name: "finch", State: candidatePassedOver, Reason: "not installed"},
			{Name: "podman", Path: "/x/warden-driver-podman", State: candidatePassedOver,
				Reason: "podman is not on PATH", install: "podman (see https://example.com/get)"},
			{Name: "docker", State: candidatePassedOver, Reason: "not installed"},
		}}
	wantFixable(t, c.explain(errNoneFits, sourceGuestFlag),
		"no driver fits container:linux/arm64 (--guest):\n  finch: not installed\n  "+
			"podman: podman is not on PATH\n  docker: not installed",
		"install the driver of the runtime you have: warden-driver-finch or "+
			"warden-driver-docker ("+runtimeDriversURL+"), or podman (see "+
			"https://example.com/get), ask for another guest with --guest, or name a driver "+
			"with --driver")
}

// Each setting of the old copy is refused for each of the three, alone, with
// what to write, and is not warden's to refuse for the old copy or for a driver
// of another kind (UX-03).
func TestOldSettings(t *testing.T) {
	const byRuntime = "name the runtime as the driver, as --driver docker"
	for _, tc := range []struct {
		conf, env string // env is WARDEN_CTR_CLI
		place     string // "" is one that is not refused
		fix       string // <name> is the driver's
	}{
		{env: "docker", place: envOldRuntime, fix: "unset it, and " + byRuntime},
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
				inConfigFiles(t, as(tc.conf)+"\n")
				t.Setenv(envOldRuntime, tc.env)
				cfg, err := LoadConfig()
				if err != nil {
					t.Fatal(err)
				}
				err = checkOldSettings(cfg, name)
				if tc.place == "" || name == "container" || name == "qemu" {
					if err != nil {
						t.Errorf("refused: %v", err)
					}
					return
				}
				place := as(tc.place)
				if tc.env == "" {
					place += " in " + configPath(t)
				}
				wantFixable(t, err, name+" does not read the settings of the old container "+
					"driver:\n  "+place+": "+as(tc.fix),
					"change each as its line says, or run the old copy with --driver container")
			})
		}
	}
}

// Every old setting that is set is named in one error, by build, shell, doctor
// and clean, before the driver is asked for more than its describe or anything
// is made; also where the new key is set too. driver which and the commands of
// the old copy go on.
func TestOldSettingsStopEveryCommand(t *testing.T) {
	inRuntimeDrivers(t, "[driver.container]\nrelay_image = \"r:1\"\n"+
		"[driver.podman]\nrelay_image = \"r:2\"\n[build]\nimage = \"i:1\"\n")
	t.Setenv(envOldRuntime, "docker")
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("WARDEN_TEST_LOG", log)
	for _, command := range []string{"build", "shell", "doctor", "clean"} {
		_, err := runWarden(t, command, "--driver", "podman")
		wantFixable(t, err, "podman does not read the settings of the old container driver:\n"+
			"  WARDEN_CTR_CLI: unset it, and name the runtime as the driver, as --driver docker\n"+
			"  [driver.container] relay_image in "+configPath(t)+": write it as [driver.podman] "+
			"relay_image",
			"change each as its line says, or run the old copy with --driver container")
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
			wantFixable(t, err, `unknown flag --runtime for driver "finch"`,
				"name the runtime as the driver: --driver "+want)
		}
	}
	// Another driver never had it: its error is any unknown flag's.
	putTestDriver(t, os.Getenv("PATH"), "one", "vm:linux/"+runtime.GOARCH)
	_, err := runWarden(t, "build", "--driver", "one", "--runtime=docker")
	wantFixable(t, err, `unknown flag --runtime for driver "one"`,
		"see 'warden build --driver one --help' for the flags this driver takes")
}

// [build.driver.container] is refused for a build of the three where their own
// table would be read, unless the input comes from that table or from above it.
func TestOldInputTable(t *testing.T) {
	const old = "[build.driver.container]\ndockerfile = \"df\"\n"
	for _, tc := range []struct {
		name, driver, conf string
		env                string // WARDEN_DOCKERFILE
		refused            bool
	}{
		{"alone", "podman", old, "", true},
		{"over a lower level", "docker", old + "[build]\ndockerfile = \"df\"\n", "", true},
		{"over the guest's level", "finch", old + "[build.guest.linux]\ndockerfile = \"df\"\n", "", true},
		{"under the driver's own", "podman", old + "[build.driver.podman]\ndockerfile = \"df\"\n", "",
			false},
		{"under the variable", "podman", old, "df", false},
		{"with a lower level alone", "podman", "[build]\ndockerfile = \"df\"\n", "", false},
		{"for the old copy", "container", old, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := inConfigFiles(t, tc.conf)
			write(t, dir, "df", "FROM alpine:3.21\n")
			cfg, err := LoadConfig()
			if err != nil {
				t.Fatal(err)
			}
			b := &inputFor{cfg: cfg, driver: tc.driver,
				guest: statedGuest("container:linux/amd64"), contextDir: dir}
			_, err = b.resolve(InputCfg{}, InputCfg{Dockerfile: tc.env})
			if !tc.refused {
				if err != nil {
					t.Error(err)
				}
				return
			}
			wantFixable(t, err, "[build.driver.container] in "+configPath(t)+" is the input of "+
				"the old container driver, and this build uses "+tc.driver,
				"write it as [build.driver."+tc.driver+"], or as [build] for every driver")
		})
	}
}

// clean names every live build of this user's to the driver as kept, of any
// driver: podman and the old copy can share one runtime (DRV-58).
func TestCleanKeepsEveryDriversLiveBuilds(t *testing.T) {
	inRuntimeDrivers(t, "")
	inLocks(t)
	for drv, id := range map[string]string{"podman": "aaaaaaaa", "container": "bbbbbbbb"} {
		live, err := startBuildRecord(buildRecord{Driver: drv, ID: id, Contract: contractVersion})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = live.end() }()
	}
	// A build that ended without removing its lock is not live.
	dead := buildFiles("container", "cccccccc") + ".lock"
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

// The old copy's row says what it is, only where there is one, and without
// widening the table for the rest.
func TestDriverListOldCopy(t *testing.T) {
	const line = "  the old container driver, used only when named: finch, podman and docker " +
		"replace it"
	d := newLookupDirs(t)
	list := func() string {
		t.Helper()
		all, err := listDrivers(d.env(d.a), nil)
		if err != nil {
			t.Fatal(err)
		}
		var buf strings.Builder
		printDriverList(&buf, all)
		return buf.String()
	}
	if out := list(); strings.Contains(out, "the old container driver") {
		t.Errorf("none is found:\n%s", out)
	}
	put(t, d.self, oldContainer, 0o755)
	out := list()
	if !strings.Contains(out, line+"\n") {
		t.Errorf("no line %q:\n%s", line, out)
	}
	for _, row := range strings.Split(out, "\n") {
		if strings.HasPrefix(row, "finch ") && len(row) > len(d.self)+80 {
			t.Errorf("the table is as wide as the old copy's line:\n%s", out)
		}
	}
}
