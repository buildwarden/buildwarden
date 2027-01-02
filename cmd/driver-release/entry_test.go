package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/buildwarden/buildwarden/driver/drivercmd"
	"github.com/buildwarden/buildwarden/internal/drivers/registry"
)

const base = "https://example.com/releases/download/v1.2.3-dev.4"

// foreign is a platform that this host is not.
var foreign = map[bool]string{true: "linux/arm64", false: "darwin/arm64"}[runtime.GOOS == "darwin"]

// fileFor is the name of the driver file ctr for platform in a release.
func fileFor(platform string) string {
	name := "warden-driver-ctr-" + strings.Replace(platform, "/", "-", 1)
	if strings.HasPrefix(platform, "windows/") {
		name += ".exe"
	}
	return name
}

// build compiles the tests' driver for platform, of version, as path.
func build(t *testing.T, platform, version, path string) {
	t.Helper()
	goos, goarch, _ := strings.Cut(platform, "/")
	cmd := exec.Command("go", "build", "-ldflags", "-X main.version="+version, "-o", path,
		"./testdata/driver")
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build for %s: %v %s", platform, err, out)
	}
}

// writeStatement writes the statement of the driver finch, built from this
// source for platform, as edit leaves it, and returns its file.
func writeStatement(t *testing.T, platform string, edit func(*drivercmd.Statement)) string {
	t.Helper()
	ds := drivercmd.Describe{Name: "finch", Version: "1.2.3-dev.4",
		Guests:   []string{"container:linux/arm64"},
		External: &drivercmd.External{Executables: []string{"finch"}}}
	st, err := ds.Statement(platform)
	if err != nil {
		t.Fatal(err)
	}
	edit(st)
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "statement.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func unedited(*drivercmd.Statement) {}

func readEntry(t *testing.T, path string) (registry.Entry, []byte) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var e registry.Entry
	if err := decode(data, &e); err != nil {
		t.Fatal(err)
	}
	return e, data
}

// The form of an entry is what a registry keeps, to the byte: the golden file
// is the design's example, and is valid where a registry serves it, under the
// schema internal/drivers/registry reads its files with.
func TestEntryForm(t *testing.T) {
	const golden = "testdata/registry-entry-qemu-linux-amd64.json"
	e, data := readEntry(t, golden)
	if got, err := encode(e); err != nil || !bytes.Equal(got, data) {
		t.Errorf("the entry is written as (%v)\n%s\nwant\n%s", err, got, data)
	}
	if err := check(e, "qemu", "linux/amd64", "warden-driver-qemu-linux-amd64"); err != nil ||
		fileName(e) != filepath.Base(golden) {
		t.Errorf("the entry %s: %v", fileName(e), err)
	}
	sch, err := jsonschema.NewCompiler().Compile(
		"../../internal/drivers/registry/v1.driver.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	served, err := jsonschema.UnmarshalJSON(strings.NewReader(
		`{"registry_version": 1, "name": "qemu", "entries": [` + string(data) + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := sch.Validate(served); err != nil {
		t.Errorf("no registry takes the entry: %v", err)
	}
}

// One file of two names, for this host, gives two entries that differ in what
// describe says under each name, at one address, and each passes check, which
// says that it ran describe. A file with one more byte is refused, and so is
// a statement given for a file that can be asked.
func TestThisHostsFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, fileFor(hostPlatform))
	build(t, hostPlatform, "1.2.3-dev.4", file)
	var locations []string
	for _, name := range []string{"finch", "docker"} {
		code, out, errs := call("entry", "-name", name, "-url", base, "-o", dir, file)
		if code != 0 {
			t.Fatalf("entry of %s: exit %d %s", name, code, errs)
		}
		path := strings.TrimSpace(out)
		want := "registry-entry-" + name + "-" + runtime.GOOS + "-" + runtime.GOARCH + ".json"
		if filepath.Base(path) != want {
			t.Errorf("wrote %s, want %s", path, want)
		}
		e, _ := readEntry(t, path)
		if e.Name != name || e.Version != "1.2.3-dev.4" || e.External.Executables[0] != name {
			t.Errorf("the entry of %s is %+v", name, e)
		}
		locations = append(locations, e.Location)
		if code, out, errs := call("check", path, file); code != 0 ||
			!strings.Contains(out, "describe was run") {
			t.Errorf("check of %s: exit %d %q %s", name, code, out, errs)
		}
	}
	digest, err := digestOf(file)
	if err != nil {
		t.Fatal(err)
	}
	if want := base + "/" + filepath.Base(file) + "#sha256:" + digest; locations[0] != want ||
		locations[1] != want {
		t.Errorf("locations %q, want both %s", locations, want)
	}

	refused(t, "-statement is not taken for", "entry", "-name", "finch", "-url", base, "-o",
		dir, "-statement", writeStatement(t, hostPlatform, unedited), file)

	entry := filepath.Join(dir, "registry-entry-finch-"+runtime.GOOS+"-"+runtime.GOARCH+".json")
	data, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	// Another statement of the right form is caught only by running the file.
	changed := bytes.Replace(data, []byte("container:linux"), []byte("vm:linux"), 1)
	if err := os.WriteFile(entry, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	refused(t, "gives another statement", "check", entry, file)
	if err := os.WriteFile(entry, data, 0o600); err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// After its end, so that it is a Go program still and the digest alone is
	// another.
	if err := os.WriteFile(file, append(program, 0), 0o755); err != nil {
		t.Fatal(err)
	}
	refused(t, "and the digest of", "check", entry, file)
}

// A file this host cannot run takes its entry from the statement given, which
// is asked for and must be of its platform, name and form; check then says
// that it did not run describe.
func TestAnotherPlatformsFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, fileFor(foreign))
	build(t, foreign, "1.2.3-dev.4", file)
	entry := []string{"entry", "-name", "finch", "-url", base + "/", "-o", dir}
	refused(t, "with -statement", append(entry, file)...)
	given := func(edit func(*drivercmd.Statement)) []string {
		return append(entry, "-statement", writeStatement(t, foreign, edit), file)
	}
	for want, edit := range map[string]func(*drivercmd.Statement){
		`host is "plan9/arm"`:         func(s *drivercmd.Statement) { s.Host = "plan9/arm" },
		`name is "podman"`:            func(s *drivercmd.Statement) { s.Name = "podman" },
		`version is "dev"`:            func(s *drivercmd.Statement) { s.Version = "dev" },
		`version is "v1.0.0"`:         func(s *drivercmd.Statement) { s.Version = "v1.0.0" },
		`version is "1.0.0+build"`:    func(s *drivercmd.Statement) { s.Version = "1.0.0+build" },
		`version is "1.0.0-dev.01"`:   func(s *drivercmd.Statement) { s.Version = "1.0.0-dev.01" },
		"spec_version is empty":       func(s *drivercmd.Statement) { s.SpecVersion = nil },
		"spec_version has 0":          func(s *drivercmd.Statement) { s.SpecVersion = []int{0} },
		"guests is empty":             func(s *drivercmd.Statement) { s.Guests = nil },
		`external.executables: "a/b"`: func(s *drivercmd.Statement) { s.External.Executables[0] = "a/b" },
	} {
		refused(t, want, given(edit)...)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.json")); len(left) != 0 {
		t.Errorf("a refused entry left %q", left)
	}
	code, out, errs := call(given(unedited)...)
	if code != 0 {
		t.Fatalf("exit %d %s", code, errs)
	}
	path := strings.TrimSpace(out)
	code, out, errs = call("check", path, file)
	if code != 0 || !strings.Contains(out, "describe was not run: the file is for "+foreign) {
		t.Errorf("check: exit %d %q %s", code, out, errs)
	}

	// What a registry would keep must be entry's own bytes, under its name.
	_, data := readEntry(t, path)
	for want, edited := range map[string][]byte{
		"want the form driver-release entry writes": bytes.TrimSpace(data),
		`unknown field "yanked"`: bytes.Replace(data, []byte("{\n"),
			[]byte("{\n  \"yanked\": \"no\",\n"), 1),
		"more than one JSON value": append(bytes.Clone(data), '{'),
		"want the https address of": bytes.Replace(data, []byte("warden-driver-ctr-"),
			[]byte("warden-driver-other-"), 1),
		// Its end is the file's digest, and what follows the first mark is not.
		"and the digest of": bytes.Replace(data, []byte("#sha256:"),
			[]byte("#sha256:x#sha256:"), 1),
	} {
		if err := os.WriteFile(path, edited, 0o600); err != nil {
			t.Fatal(err)
		}
		refused(t, want, "check", path, file)
	}
	renamed := filepath.Join(dir, "entry.json")
	if err := os.WriteFile(renamed, data, 0o600); err != nil {
		t.Fatal(err)
	}
	refused(t, "want the name registry-entry-finch-", "check", renamed, file)
}

// A file whose name is not a release's, says another platform than it was
// built for, or is no Go program has no entry.
func TestFileRefused(t *testing.T) {
	dir := t.TempDir()
	built := filepath.Join(dir, "built")
	build(t, foreign, "1.2.3", built)
	program, err := os.ReadFile(built)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		data []byte
		want string
	}{
		"warden-driver-ctr":                   {program, "want a file named"},
		"ctr-linux-amd64":                     {program, "want a file named"},
		"warden-driver-ctr-windows-amd64":     {program, "want .exe for windows"},
		"warden-driver-ctr-linux-amd64.exe":   {program, "want .exe for windows"},
		"warden-driver-ctr-linux-riscv64":     {program, "is built for " + foreign},
		"warden-driver-ctr-windows-amd64.exe": {[]byte("#!/bin/sh\n"), "want a program built by Go"},
	} {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, tc.data, 0o755); err != nil {
			t.Fatal(err)
		}
		refused(t, tc.want, "entry", "-name", "finch", "-url", base, "-o", dir, file)
	}
}
