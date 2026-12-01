package check

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestTaggedFor: a Go file counts for a platform by its name's suffix or
// by a //go:build line that names a system; an untagged file, and a tag
// that is no system, count for none (FLOW-17).
func TestTaggedFor(t *testing.T) {
	list := []string{"linux", "windows", "darwin"}
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{"driver/firecracker/slots_linux.go", "package x\n", []string{"linux"}},
		{"a/b_windows_test.go", "package x\n", []string{"windows"}},
		{"a/b_darwin_arm64.go", "package x\n", []string{"darwin"}},
		{"a/b.go", "package x\n", nil},
		{"a/b_test.go", "// A comment.\n\npackage x\n", nil},
		{"a/b.go", "//go:build windows\n\npackage x\n", []string{"windows"}},
		{"a/b_unix.go", "//go:build unix\n\npackage x\n", []string{"linux", "darwin"}},
		{"a/b.go", "//go:build !windows\n\npackage x\n", []string{"linux", "darwin"}},
		{"a/b.go", "// Doc.\n\n//go:build linux && !cgo\n\npackage x\n", []string{"linux"}},
		{"a/b.go", "//go:build darwin || (linux && amd64)\n\npackage x\n",
			[]string{"linux", "darwin"}},
		{"a/b.go", "//go:build cgo\n\npackage x\n", nil},
		{"a/b.go", "//go:build freebsd\n\npackage x\n", nil},
		{"a/b.go", "package x\n\n//go:build windows\n", nil},
	} {
		if got := taggedFor(tc.name, tc.text, list); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("taggedFor(%s, %q) = %v, want %v", tc.name, tc.text, got, tc.want)
		}
	}
}

// platformProfile is a profile file whose platform gate prints the GOOS it
// was run with, for two systems no test host is.
const platformProfile = "version: 1\ntrunk: main\nfast_gate:\n  - [git, --version]\n" +
	"platform_gate:\n  goos: [plan9, solaris]\n  command: [go, env, GOOS]\n"

// TestPlatformGate: the fast gate runs the platform gate's command with
// GOOS set, once for each listed system whose build-tagged files the
// branch changes, and for no other; without -run it is reported as
// skipped, which fails the step as a fast-gate command does (FLOW-17).
func TestPlatformGate(t *testing.T) {
	env, f, clone := twoRepos(t, 3, platformProfile)
	branchIn(t, clone, "spec.md")
	branchIn(t, clone, "pkg/plain.go")
	gates := func() []string {
		var out []string
		for _, r := range named(Phase(env, f)) {
			if strings.HasPrefix(r.Name, "GOOS=") {
				out = append(out, r.Name+": "+r.Info)
			}
		}
		return out
	}
	env.Run = true
	if got := gates(); len(got) != 0 {
		t.Errorf("no build-tagged file changed: %v", got)
	}

	branchIn(t, clone, "pkg/slots_plan9.go")
	want := []string{"GOOS=plan9 go env GOOS in o/specs: plan9"}
	if got := gates(); !reflect.DeepEqual(got, want) {
		t.Errorf("a plan9 file changed: %v, want %v", got, want)
	}
	env.Run = false
	r := result(t, Phase(env, f), "GOOS=plan9 go env GOOS in o/specs")
	if r.OK || r.Info != "skipped (run with -run)" {
		t.Errorf("without -run: %+v", r)
	}
	env.Run = true

	tagged := filepath.Join(clone, "pkg", "both.go")
	if err := os.WriteFile(tagged, []byte("//go:build plan9 || solaris\n\npackage pkg\n"),
		0o644); err != nil {
		t.Fatal(err)
	}
	git(t, clone, "add", ".")
	git(t, clone, "commit", "-q", "-m", "both")
	git(t, clone, "push", "-q", "origin", "feat/demo")
	want = append(want, "GOOS=solaris go env GOOS in o/specs: solaris")
	if got := gates(); !reflect.DeepEqual(got, want) {
		t.Errorf("a file tagged for both changed: %v, want %v", got, want)
	}

	// A tagged file the branch added and removed again is no change.
	git(t, clone, "rm", "-q", "pkg/both.go")
	git(t, clone, "commit", "-q", "-m", "drop")
	git(t, clone, "push", "-q", "origin", "feat/demo")
	if got := gates(); !reflect.DeepEqual(got, want[:1]) {
		t.Errorf("after the tagged file was deleted: %v, want %v", got, want[:1])
	}
}
