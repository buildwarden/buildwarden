package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// With no driver's file there, each of BuildWarden's drivers is listed as not found:
// warden has none of its own.
func TestDriverListWithNoneInstalled(t *testing.T) {
	d := newLookupDirs(t)
	list, err := listDrivers(d.env(d.a), nil)
	if err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	printDriverList(&buf, list)
	if n := strings.Count(buf.String(), "not found"); n != len(bundledDrivers) {
		t.Errorf("%d of %d are not found:\n%s", n, len(bundledDrivers), buf.String())
	}
}

// driverListFixture is a lookup in which docker is on PATH and beside
// warden, nomad on PATH, and (on Unix) an unrunnable nomad earlier on PATH; and a
// file of the retired name container is in both places.
type driverListFixture struct {
	env         lookupEnv
	inA, inSelf string
}

func newDriverListFixture(t *testing.T) driverListFixture {
	t.Helper()
	d := newLookupDirs(t)
	f := driverListFixture{env: d.env(d.a, d.b), inA: put(t, d.a, "docker", 0o755),
		inSelf: put(t, d.self, "docker", 0o755)}
	put(t, d.a, "container", 0o755)
	put(t, d.self, "container", 0o755)
	put(t, d.b, "nomad", 0o755)
	if !isWindows {
		put(t, d.a, "nomad", 0o644)
	}
	return f
}

// driver list: BuildWarden's own names and every other warden-driver-* found,
// but for a file of the retired name, the selected one marked, and shadowed and
// skipped copies beneath.
func TestDriverList(t *testing.T) {
	f := newDriverListFixture(t)
	list, err := listDrivers(f.env, &selection{value: "docker", source: sourceFlag})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]listedDriver{}
	var names []string
	for _, l := range list {
		byName[l.Name] = l
		names = append(names, l.Name)
	}
	if strings.Join(names, " ") != "finch podman docker qemu vz hyperv firecracker nomad" {
		t.Errorf("names %v", names)
	}
	c := byName["docker"]
	if !c.Selected || c.Path != f.inA || c.Found != foundPATH ||
		len(c.Shadowed) != 1 || c.Shadowed[0] != (driverCopy{f.inSelf, foundBeside}) {
		t.Errorf("docker %+v", c)
	}
	if q := byName["qemu"]; q.Found != "" || q.Selected {
		t.Errorf("qemu %+v", q)
	}
	if n := byName["nomad"]; !isWindows && len(n.Skipped) != 1 {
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
	for _, src := range []string{sourceFlag, sourceEnv} {
		list, err := listDrivers(f.env, &selection{value: f.inSelf, source: src})
		if err != nil {
			t.Fatal(err)
		}
		at := slices.Index(bundledDrivers, "docker")
		c := list[at]
		if !c.Selected || c.Path != f.inSelf || c.Found != foundPath || c.Source != src ||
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
