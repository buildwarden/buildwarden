package main

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/drivers"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// With no driver's file there, each of BuildWarden's drivers is listed as not found:
// warden has none of its own.
func TestDriverListWithNoneInstalled(t *testing.T) {
	d := wardentest.NewLookupDirs(t)
	list, err := drivers.List(lookupIn(t, d, d.A), nil)
	if err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	printDriverList(&buf, list)
	if n := strings.Count(buf.String(), "not found"); n != len(config.KnownDrivers) {
		t.Errorf("%d of %d are not found:\n%s", n, len(config.KnownDrivers), buf.String())
	}
}

// lookupIn is the environment of a lookup in d, with path as PATH and no folder
// drivers are installed in.
func lookupIn(t *testing.T, d wardentest.LookupDirs, path ...string) drivers.LookupEnv {
	t.Helper()
	t.Setenv("PATH", strings.Join(path, string(os.PathListSeparator)))
	env, err := drivers.HostLookupEnv()
	if err != nil {
		t.Fatal(err)
	}
	env.SelfDir, env.InstallDir = d.Self, ""
	return env
}

// driverListFixture is a lookup in which docker is on PATH and beside
// warden, nomad on PATH, and (on Unix) an unrunnable nomad earlier on PATH; and a
// file of the retired name container is in both places.
type driverListFixture struct {
	env         drivers.LookupEnv
	inA, inSelf string
}

func newDriverListFixture(t *testing.T) driverListFixture {
	t.Helper()
	d := wardentest.NewLookupDirs(t)
	f := driverListFixture{env: lookupIn(t, d, d.A, d.B), inA: wardentest.Put(t, d.A, "docker", 0o755),
		inSelf: wardentest.Put(t, d.Self, "docker", 0o755)}
	wardentest.Put(t, d.A, "container", 0o755)
	wardentest.Put(t, d.Self, "container", 0o755)
	wardentest.Put(t, d.B, "nomad", 0o755)
	if !drivers.IsWindows {
		wardentest.Put(t, d.A, "nomad", 0o644)
	}
	return f
}

// driver list: BuildWarden's own names and every other warden-driver-* found,
// but for a file of the retired name, the selected one marked, and shadowed and
// skipped copies beneath.
func TestDriverList(t *testing.T) {
	f := newDriverListFixture(t)
	list, err := drivers.List(f.env, &drivers.Selection{Value: "docker", Source: config.SourceFlag})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]drivers.Listed{}
	var names []string
	for _, l := range list {
		byName[l.Name] = l
		names = append(names, l.Name)
	}
	if strings.Join(names, " ") != "finch podman docker qemu vz hyperv firecracker nomad" {
		t.Errorf("names %v", names)
	}
	c := byName["docker"]
	if !c.Selected || c.Path != f.inA || c.Found != drivers.FoundOnPath ||
		len(c.Shadowed) != 1 || c.Shadowed[0] != (drivers.Copy{Path: f.inSelf, Found: drivers.FoundBeside}) {
		t.Errorf("docker %+v", c)
	}
	if q := byName["qemu"]; q.Found != "" || q.Selected {
		t.Errorf("qemu %+v", q)
	}
	if n := byName["nomad"]; !drivers.IsWindows && len(n.Skipped) != 1 {
		t.Errorf("nomad %+v, want its unrunnable copy skipped", n)
	}
	var buf strings.Builder
	printDriverList(&buf, list)
	if !strings.Contains(buf.String(), "shadows "+f.inSelf+" (beside warden)") {
		t.Errorf("driver list:\n%s", buf.String())
	}
}

// A path from the flag or the variable is listed under its name, with what
// the name would have found shadowed, and --json prints every field.
func TestDriverListPathSelection(t *testing.T) {
	f := newDriverListFixture(t)
	for _, src := range []string{config.SourceFlag, config.SourceEnv} {
		list, err := drivers.List(f.env, &drivers.Selection{Value: f.inSelf, Source: src})
		if err != nil {
			t.Fatal(err)
		}
		at := slices.Index(config.KnownDrivers, "docker")
		c := list[at]
		if !c.Selected || c.Path != f.inSelf || c.Found != drivers.FoundByPath || c.Source != src ||
			len(c.Shadowed) == 0 || c.Shadowed[0].Path != f.inA {
			t.Errorf("a path from %s: %+v", src, c)
		}
		var buf strings.Builder
		if err := printDriverListJSON(&buf, list); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Drivers []map[string]any `json:"drivers"`
		}
		if err := json.Unmarshal([]byte(buf.String()), &got); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"name", "path", "found", "source", "selected",
			"shadowed", "skipped", "version", "error"} {
			if _, ok := got.Drivers[at][k]; !ok {
				t.Errorf("driver list --json has no %s: %s", k, buf.String())
			}
		}
	}
}
