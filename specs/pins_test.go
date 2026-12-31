package specs_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// pinDirs are the eight specifications tools/conformance/ pins.
var pinDirs = []string{"bootstrap-config", "collector-inputs", "collector-outputs",
	"driver-registry", "executor-initialize", "relay-claim", "relay-guest-api",
	"relay-release-forms"}

// pinTree is a checkout holding the eight go.mod files, each pinning its
// specification and the harness at version, the ledger's one, pinning its ten
// at version, the seams page, the copies of the embedded schemas, and a make
// that does nothing, so check-pins.sh reads only the pins.
func pinTree(t *testing.T, version string) (dir, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the pin scripts are POSIX sh")
	}
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("check-pins.sh needs jq")
	}
	dir = t.TempDir()
	const repo = "github.com/buildwarden/buildwarden-specs"
	for _, d := range pinDirs {
		mod := "module github.com/buildwarden/buildwarden/tools/conformance/" + d +
			"\n\ngo 1.26\n\nrequire (\n\t" + repo + "/conformance " + version +
			"\n\t" + repo + "/" + d + " " + version + "\n)\n"
		write(t, filepath.Join(dir, "tools", "conformance", d, "go.mod"), mod)
		write(t, filepath.Join(dir, "tools", "conformance", d, "go.sum"), "")
	}
	pinLedger(t, dir, func(string) string { return version })
	write(t, filepath.Join(dir, "driver", "relaysource", "v1.manifest.schema.json"), "{}\n")
	write(t, filepath.Join(dir, "internal", "drivers", "registry", "v1.driver.schema.json"), "{}\n")
	bin := filepath.Join(dir, "bin")
	write(t, filepath.Join(bin, "make"), "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(filepath.Join(bin, "make"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, bin + string(os.PathListSeparator) + os.Getenv("PATH")
}

// pinLedger writes dir's ledger pin module and its rows of the seams page, each
// of the ten at the version of its directory, and none at an empty one.
func pinLedger(t *testing.T, dir string, version func(string) string) {
	t.Helper()
	mod := "module github.com/buildwarden/buildwarden/tools/conformance/ledger\n\ngo 1.26\n\nrequire (\n"
	page := "# Seams\n"
	for _, d := range ledgerSpecs {
		v := version(d)
		if v == "" {
			continue
		}
		mod += "\t" + specsRepo + "/" + d + " " + v + " // indirect\n"
		page += fmt.Sprintf("| [x](%s/blob/%s/%s/v1.md) | `%s@%s` |\n", specsURL,
			seamRef(d, v), d, d, v)
	}
	write(t, filepath.Join(dir, "tools", "conformance", "ledger", "go.mod"), mod+")\n")
	write(t, filepath.Join(dir, "tools", "conformance", "ledger", "go.sum"), "")
	write(t, filepath.Join(dir, "docs", "book", "src", "concepts", "seams.md"), page)
}

func write(t *testing.T, p, text string) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// script runs a tools/conformance script in dir with the environment.
func script(t *testing.T, dir, name string, env ...string) (string, error) {
	t.Helper()
	self, err := filepath.Abs(filepath.Join("..", "tools", "conformance", name))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", self)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// A pull request to main, one to a program trunk and the weekly run on main,
// which has no base, may pin a release or a pre-release of the specifications and
// the harness, and no other suffix. main once took releases alone. What that was
// for holds: a pin on main is a tag nobody can move, so no commit reaches it
// (TestCheckPinsSuiteAtACommit, TestCheckPinsLedger).
func TestCheckPinsTags(t *testing.T) {
	for version, pinned := range map[string]bool{"v1.2.0": true, "v1.2.0-dev.3": true,
		"v1.2.0-rc.1": true, "v1.2.0-beta.1": false, "v1.2.0-dev": false} {
		dir, path := pinTree(t, version)
		for _, base := range []string{"main", "program/componentization", ""} {
			out, err := script(t, dir, "check-pins.sh", "PATH="+path, "GITHUB_BASE_REF="+base)
			if pinned && err != nil {
				t.Errorf("%s, base %q: %v\n%s", version, base, err, out)
			}
			if !pinned && (err == nil || !strings.Contains(out, "at "+version+", not a tag")) {
				t.Errorf("%s, base %q: want a refusal, got %v\n%s", version, base, err, out)
			}
		}
	}
}

// SPECS=newest moves every pin to a pre-release where that is the highest
// version, on the branch main as well, and the pin job of a pull request to main
// takes what it wrote.
func TestPinSpecsNewestOnMain(t *testing.T) {
	const (
		harness = specsRepo + "/conformance"
		newest  = "v0.2.0-dev.1"
	)
	dir, path := pinTree(t, "v0.1.0")
	if out, err := exec.Command("git", "-C", dir, "init", "-q", "-b", "main").
		CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	proxy := t.TempDir()
	proxyModule(t, proxy, "conformance", []string{"v0.3.0-dev.11"}, "",
		map[string]string{"c.go": "package conformance\n"})
	tags := []string{"v0.1.0", newest}
	page := filepath.Join(dir, "docs", "book", "src", "concepts", "seams.md")
	cells := readTree(t, dir)["docs/book/src/concepts/seams.md"]
	for _, d := range pinDirs {
		proxyModule(t, proxy, d, tags, "\nrequire "+harness+" v0.3.0-dev.11\n",
			map[string]string{"cmd/bw-conformance-" + d + "/main.go": "package main\n\nimport _ \"" +
				harness + "\"\n\nfunc main() {}\n",
				"v1.manifest.schema.json": "{}\n", "v1.driver.schema.json": "{}\n"})
		cells += "| `" + d + "@v0.1.0` |\n"
	}
	write(t, page, cells)
	for _, d := range ledgerSpecs {
		proxyModule(t, proxy, d, tags, "", map[string]string{"spec.go": "package spec\n"})
	}
	env := append(proxyEnv(t, proxy), "PATH="+path, "REF=")
	if out, err := script(t, dir, "pin-specs.sh", append(env, "SPECS=newest")...); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	after := readTree(t, dir)
	for _, d := range pinDirs {
		mod := after["tools/conformance/"+d+"/go.mod"]
		if !strings.Contains(mod, "/"+d+" "+newest) || strings.Contains(mod, "replace") {
			t.Errorf("%s is not pinned at %s alone:\n%s", d, newest, mod)
		}
	}
	for _, d := range ledgerSpecs {
		if mod := after["tools/conformance/ledger/go.mod"]; !strings.Contains(mod, "/"+d+" "+newest) {
			t.Errorf("%s is not pinned at %s:\n%s", d, newest, mod)
		}
	}

	// The job's own make pin-specs, which must change nothing.
	self, err := filepath.Abs(filepath.Join("..", "tools", "conformance", "pin-specs.sh"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "bin", "make"), `#!/bin/sh
for a; do case "$a" in SPECS=*) SPECS=${a#SPECS=} ;; esac; done
export SPECS
exec sh '`+self+`'
`)
	if out, err := script(t, dir, "check-pins.sh", append(env, "GITHUB_BASE_REF=main")...); err != nil {
		t.Errorf("the pin job: %v\n%s", err, out)
	}
}

// The ledger's ten may be at a commit to a program trunk alone, all ten are
// there, and those at a commit are at one.
func TestCheckPinsLedger(t *testing.T) {
	const other = "v0.0.0-20261117000050-0123456789ab"
	but := func(dir, version string) func(string) string {
		return func(d string) string {
			if d == dir {
				return version
			}
			return commitPin
		}
	}
	for _, tc := range []struct {
		name, base string
		version    func(string) string
		want       string // in the refusal; empty when the pins pass
	}{
		{"a commit to a program trunk", "program/componentization",
			but("", ""), ""},
		{"a commit beside a release", "program/componentization",
			but("metadata-artifact", "v0.1.0"), ""},
		{"a commit to main", "main", but("", ""),
			"pins build-ledger at " + commitPin + ", not a tag"},
		// The workflow's scheduled run has no base, and is on main.
		{"a commit and no base", "", but("", ""), "not a tag"},
		{"one is missing", "program/componentization", but("metadata-artifact", ""),
			"does not require " + specsRepo + "/metadata-artifact"},
		{"two commits", "program/componentization", but("metadata-artifact", other),
			"those at a commit name one"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, path := pinTree(t, "v1.2.0")
			pinLedger(t, dir, tc.version)
			out, err := script(t, dir, "check-pins.sh", "PATH="+path,
				"GITHUB_BASE_REF="+tc.base)
			if tc.want == "" && err != nil {
				t.Fatalf("refused: %v\n%s", err, out)
			}
			if tc.want != "" && (err == nil || !strings.Contains(out, tc.want)) {
				t.Fatalf("want a refusal with %q, got %v\n%s", tc.want, err, out)
			}
		})
	}
}

// pinSuite writes dir's pin module of one specification: at version, naming the
// harness at v0.3.0-dev.11, with the lines after it.
func pinSuite(t *testing.T, dir, d, version, after string) {
	t.Helper()
	write(t, filepath.Join(dir, "tools", "conformance", d, "go.mod"),
		"module github.com/buildwarden/buildwarden/tools/conformance/"+d+
			"\n\ngo 1.26\n\nrequire (\n\t"+specsRepo+"/conformance v0.3.0-dev.11"+
			"\n\t"+specsRepo+"/"+d+" "+version+"\n)\n"+after)
}

// A specification may be at a commit to a program trunk alone, with at most the
// harness it names taken from the same commit. This test once held every
// specification but the ledger's to a tag on a program trunk too; since
// then a suite may be pinned there before its tag, as the ledger's ten could.
// What it was for holds: no commit reaches main, nor any other replace line.
func TestCheckPinsSuiteAtACommit(t *testing.T) {
	const (
		trunk   = "program/componentization"
		harness = specsRepo + "/conformance"
		replace = "\nreplace " + harness + " v0.3.0-dev.11 => "
	)
	for _, tc := range []struct {
		name, base, version, after string
		want                       string // in the refusal; empty when the pins pass
	}{
		{"with the harness at the commit", trunk, commitPin,
			replace + harness + " " + commitPin + "\n", ""},
		{"with a harness that is tagged", trunk, commitPin, "", ""},
		{"to main", "main", commitPin, replace + harness + " " + commitPin + "\n",
			"pins relay-claim at " + commitPin + ", not a tag"},
		// The workflow's scheduled run has no base, and is on main.
		{"and no base", "", commitPin, "", "pins relay-claim at " + commitPin},
		{"with the harness at another commit", trunk, commitPin,
			replace + harness + " v0.0.0-20261117000050-0123456789ab\n",
			"may be replaced, by the harness at that commit"},
		{"with the harness in a directory", trunk, commitPin, replace + "../conformance\n",
			"may be replaced, by the harness at that commit"},
		{"with another module replaced", trunk, commitPin,
			"\nreplace example.com/x => " + harness + " " + commitPin + "\n",
			"may be replaced, by the harness at that commit"},
		{"a release with a replace line", trunk, "v1.2.0",
			replace + harness + " " + commitPin + "\n",
			"carries a replace line for " + harness},
		{"a pre-release with a replace line, to main", "main", "v1.2.0-dev.1",
			replace + harness + " " + commitPin + "\n",
			"carries a replace line for " + harness},
		{"a pre-release with a replace line, and no base", "", "v1.2.0-dev.1",
			replace + harness + " " + commitPin + "\n",
			"carries a replace line for " + harness},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, path := pinTree(t, "v1.2.0")
			pinSuite(t, dir, "relay-claim", tc.version, tc.after)
			out, err := script(t, dir, "check-pins.sh", "PATH="+path,
				"GITHUB_BASE_REF="+tc.base)
			if tc.want == "" && err != nil {
				t.Fatalf("refused: %v\n%s", err, out)
			}
			if tc.want != "" && (err == nil || !strings.Contains(out, tc.want)) {
				t.Fatalf("want a refusal with %q, got %v\n%s", tc.want, err, out)
			}
		})
	}
}

// A suite's pin at a commit stays as it is while another specification moves,
// and one that is neither at a commit nor on a release stops the move.
func TestPinSpecsLeavesASuiteAtACommit(t *testing.T) {
	const replace = "\nreplace " + specsRepo + "/conformance v0.3.0-dev.11 => " +
		specsRepo + "/conformance " + commitPin + "\n"
	for version, stops := range map[string]bool{commitPin: false, "v1.2.0": true} {
		dir, path := pinTree(t, "v0.1.0")
		pinSuite(t, dir, "relay-claim", version, replace)
		before := readTree(t, dir)
		out, err := script(t, dir, "pin-specs.sh", append(ledgerProxy(t, ""),
			"PATH="+path, "REF=", "SPECS=metadata-artifact@v0.2.0")...)
		if stops != (err != nil) || stops && !strings.Contains(out, "relay-claim is pinned at v1.2.0") {
			t.Fatalf("relay-claim at %s with a replace line: %v\n%s", version, err, out)
		}
		const mod = "tools/conformance/relay-claim/go.mod"
		if after := readTree(t, dir); after[mod] != before[mod] {
			t.Errorf("relay-claim's pin at %s changed:\n%s", version, after[mod])
		}
	}
}

// ledgerProxy is a Go module proxy on disk with the ten of the ledger, each at
// v0.1.0 and at commitPin, but for untagged, which has no v0.1.0, and
// metadata-artifact, which has v0.2.0 too. It returns the environment that
// makes the go command use it and nothing else. GOPROXY is a list split at
// commas, so no test that calls it has one in its name, which is in its path.
func ledgerProxy(t *testing.T, untagged string) []string {
	t.Helper()
	proxy := t.TempDir()
	for _, d := range ledgerSpecs {
		tags := []string{"v0.1.0"}
		switch d {
		case untagged:
			tags = nil
		case "metadata-artifact":
			tags = append(tags, "v0.2.0")
		}
		proxyModule(t, proxy, d, tags, "", map[string]string{"spec.go": "package spec\n"})
	}
	return proxyEnv(t, proxy)
}

// proxyModule puts a module of the specs repository, the directory d with the
// files, in a proxy: at each of tags and at commitPin.
func proxyModule(t *testing.T, proxy, d string, tags []string, require string, files map[string]string) {
	t.Helper()
	mod := specsRepo + "/" + d
	at := filepath.Join(proxy, filepath.FromSlash(mod), "@v")
	write(t, filepath.Join(at, "list"), strings.Join(tags, "\n")+"\n")
	info := `{"Version": "%s", "Time": "2026-11-16T00:00:50Z"}`
	write(t, filepath.Join(at, "bc03f6fdc96e.info"), fmt.Sprintf(info, commitPin))
	files = maps.Clone(files)
	files["go.mod"] = "module " + mod + "\n\ngo 1.26\n" + require
	for _, v := range append(tags, commitPin) {
		write(t, filepath.Join(at, v+".info"), fmt.Sprintf(info, v))
		write(t, filepath.Join(at, v+".mod"), files["go.mod"])
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		for name, text := range files {
			w, err := z.Create(mod + "@" + v + "/" + name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte(text)); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(at, v+".zip"), buf.String())
	}
}

func proxyEnv(t *testing.T, proxy string) []string {
	t.Helper()
	return []string{"GOPROXY=file://" + filepath.ToSlash(proxy), "GOSUMDB=off",
		"GOPRIVATE=", "GONOPROXY=", "GOFLAGS=-modcacherw", "GOTOOLCHAIN=local",
		"GOMODCACHE=" + t.TempDir()}
}

// A suite's pin at a commit takes the harness from that commit whether or not the
// harness's version has its tag on another commit. The pin job writes every pin
// again and wants no change, so a pin that depended on the tag would fail each
// pull request from the moment somebody pushed one.
func TestPinSpecsSuiteOutlastsTheHarnessTag(t *testing.T) {
	const (
		mod     = "tools/conformance/relay-claim/go.mod"
		harness = specsRepo + "/conformance"
		replace = "replace " + harness + " v0.3.0-dev.11 => " + harness + " " + commitPin + "\n"
	)
	for name, tags := range map[string][]string{"no tag": nil, "tagged": {"v0.3.0-dev.11"}} {
		t.Run(name, func(t *testing.T) {
			dir, path := pinTree(t, "v0.1.0")
			write(t, filepath.Join(dir, "docs", "book", "src", "concepts", "seams.md"),
				"| `relay-claim@v0.1.0` |\n")
			proxy := t.TempDir()
			proxyModule(t, proxy, "conformance", tags, "",
				map[string]string{"c.go": "package conformance\n"})
			proxyModule(t, proxy, "relay-claim", nil, "\nrequire "+harness+" v0.3.0-dev.11\n",
				map[string]string{"cmd/bw-conformance-relay-claim/main.go": "package main\n\nimport _ \"" +
					harness + "\"\n\nfunc main() {}\n"})
			out, err := script(t, dir, "pin-specs.sh", append(proxyEnv(t, proxy),
				"PATH="+path, "REF=", "SPECS=relay-claim@bc03f6fdc96e")...)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if got := readTree(t, dir)[mod]; !strings.Contains(got, replace) {
				t.Errorf("the pin does not take the harness from the commit:\n%s", got)
			}
		})
	}
}

// readTree is every file under dir, by its path.
func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := fs.WalkDir(os.DirFS(dir), ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		files[p] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// make pin-specs moves the ledger's ten together or by name, the module and the
// page at once, and changes nothing when it fails.
func TestPinSpecsLedger(t *testing.T) {
	all := func(v string) func(string) string { return func(string) string { return v } }
	artifact := func(v, rest string) func(string) string {
		return func(d string) string {
			if d == "metadata-artifact" {
				return v
			}
			return rest
		}
	}
	for _, tc := range []struct {
		name, specs, untagged string
		start                 string
		want                  func(string) string // nil when it fails
		says                  string              // in the failure
	}{
		{"all ten to a release", "ledger@v0.1.0", "", commitPin, all("v0.1.0"), ""},
		{"all ten to a commit", "ledger@bc03f6fdc96e", "", "v0.1.0", all(commitPin), ""},
		{"one and the rest stay at a commit", "metadata-artifact@v0.2.0", "", commitPin,
			artifact("v0.2.0", commitPin), ""},
		{"one to a commit", "metadata-artifact@bc03f6fdc96e", "", "v0.1.0",
			artifact(commitPin, "v0.1.0"), ""},
		{"one has no such version", "ledger@v0.2.0", "", commitPin, nil,
			"cannot resolve " + specsRepo + "/build-ledger@v0.2.0"},
		{"to the latest when one has no tag", "latest", "metadata-redacted", commitPin, nil,
			"have no tag yet: metadata-redacted\n"},
		{"named twice", "ledger@v0.1.0 build-ledger@v0.1.0", "", commitPin, nil,
			"build-ledger is named twice"},
		{"neither a version nor a commit", "ledger@main", "", commitPin, nil,
			"or a commit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, path := pinTree(t, "v0.1.0")
			pinLedger(t, dir, func(string) string { return tc.start })
			before := readTree(t, dir)
			out, err := script(t, dir, "pin-specs.sh", append(ledgerProxy(t, tc.untagged),
				"PATH="+path, "REF=", "SPECS="+tc.specs)...)
			if tc.want == nil {
				if err == nil || !strings.Contains(out, tc.says) {
					t.Fatalf("want a failure with %q, got %v\n%s", tc.says, err, out)
				}
				if !maps.Equal(before, readTree(t, dir)) {
					t.Error("it failed and changed a file")
				}
				return
			}
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			after := readTree(t, dir)
			const module, page = "tools/conformance/ledger/go.mod", "docs/book/src/concepts/seams.md"
			for _, d := range ledgerSpecs {
				v := tc.want(d)
				if !strings.Contains(after[module], specsRepo+"/"+d+" "+v+" // indirect\n") {
					t.Errorf("the module does not pin %s at %s:\n%s", d, v, after[module])
				}
				row := fmt.Sprintf("/blob/%s/%s/v1.md) | `%s@%s` |\n", seamRef(d, v), d, d, v)
				if !strings.Contains(after[page], row) {
					t.Errorf("the page has no %q:\n%s", row, after[page])
				}
			}
			// The other specifications' pins stay.
			for p, text := range before {
				if p != page && !strings.HasPrefix(p, "tools/conformance/ledger/") &&
					after[p] != text {
					t.Errorf("%s changed", p)
				}
			}
		})
	}
}

// check-pins.sh runs make pin-specs again, so one of the ten edited by hand, in
// the module or on the page, does not pass.
func TestCheckPinsLedgerEditedByHand(t *testing.T) {
	dir, path := pinTree(t, "v0.1.0")
	env := append(ledgerProxy(t, ""), "PATH="+path, "REF=")
	if out, err := script(t, dir, "pin-specs.sh", append(env, "SPECS=ledger@v0.1.0")...); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// A make that moves the ledger's pins as make pin-specs does, and leaves the
	// suites', whose commands it would build.
	self, err := filepath.Abs(filepath.Join("..", "tools", "conformance", "pin-specs.sh"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "bin", "make"), `#!/bin/sh
for a; do case "$a" in SPECS=*) all=${a#SPECS=} ;; esac; done
SPECS=
for s in $all; do
	case "$s" in build-ledger@* | metadata-* | environment-*) SPECS="$SPECS $s" ;; esac
done
export SPECS
exec sh '`+self+`'
`)
	check := func() (string, error) {
		return script(t, dir, "check-pins.sh", append(env, "GITHUB_BASE_REF=main")...)
	}
	if out, err := check(); err != nil {
		t.Fatalf("as written: %v\n%s", err, out)
	}
	for _, p := range []string{"tools/conformance/ledger/go.mod", "docs/book/src/concepts/seams.md"} {
		file := filepath.Join(dir, filepath.FromSlash(p))
		written, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		edited := regexp.MustCompile("(metadata-artifact[ @])v0.1.0").
			ReplaceAllString(string(written), "${1}v0.2.0")
		if edited == string(written) {
			t.Fatalf("%s does not pin metadata-artifact", p)
		}
		write(t, file, edited)
		if out, err := check(); err == nil || !strings.Contains(out, "changed what the modules name") {
			t.Errorf("%s edited: %v\n%s", p, err, out)
		}
		// The check has written both again for the edited version.
		pinLedger(t, dir, func(string) string { return "v0.1.0" })
		if out, err := script(t, dir, "pin-specs.sh",
			append(env, "SPECS=ledger@v0.1.0")...); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
}
