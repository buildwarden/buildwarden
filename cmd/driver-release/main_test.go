package main

import (
	"bytes"
	"strings"
	"testing"
)

// call runs the program with args and returns its exit code and its output.
func call(args ...string) (code int, stdout, stderr string) {
	var out, errs bytes.Buffer
	code = run(args, &out, &errs)
	return code, out.String(), errs.String()
}

// refused fails the test unless args are refused, with exit 1 and want in
// what is said.
func refused(t *testing.T, want string, args ...string) {
	t.Helper()
	code, out, errs := call(args...)
	if code != 1 || out != "" || !strings.Contains(errs, want) {
		t.Errorf("%q: exit %d, stdout %q, stderr %q; want exit 1 with %q", args, code, out,
			errs, want)
	}
}

// Called wrongly it exits 2 and prints how each command is called, so that a
// workflow's mistake is not taken for a refused release.
func TestCalledWrongly(t *testing.T) {
	for want, args := range map[string][]string{
		"no command":             {},
		`no command "publish"`:   {"publish"},
		"0 arguments":            {"check-tag"},
		"2 arguments: a b":       {"check-tag", "a", "b"},
		"-name is required":      {"entry", "-url", "https://x.org/r", "-o", "d", "f"},
		"-url is required":       {"entry", "-name", "qemu", "-o", "d", "f"},
		"-o is required":         {"licenses", "./cmd/warden"},
		"-host":                  {"entry", "-host", "linux/amd64"},
		"1 arguments: entry":     {"check", "entry"},
		`-name "QEMU"`:           {"entry", "-name", "QEMU", "-url", "https://x.org/r", "-o", "d", "f"},
		`-url "http://x.org/r"`:  {"entry", "-name", "qemu", "-url", "http://x.org/r", "-o", "d", "f"},
		`-url "https://x.org/?`:  {"entry", "-name", "qemu", "-url", "https://x.org/?a=b", "-o", "d", "f"},
		`-url "https://x.org/#"`: {"entry", "-name", "qemu", "-url", "https://x.org/#", "-o", "d", "f"},
	} {
		code, out, errs := call(args...)
		if code != 2 || out != "" || !strings.Contains(errs, want) ||
			!strings.Contains(errs, "driver-release licenses -o <file>") {
			t.Errorf("%q: exit %d, stdout %q, stderr %q; want exit 2 with %q and the usage",
				args, code, out, errs, want)
		}
	}
}
