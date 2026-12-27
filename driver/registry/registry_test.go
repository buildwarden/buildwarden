package registry

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseList(t *testing.T) {
	dir := t.TempDir()
	got, err := ParseList("https://a.example/base/, " + dir + ",https://u:secret@b.example:8443")
	if err != nil {
		t.Fatal(err)
	}
	var shown []string
	for _, r := range got {
		shown = append(shown, r.String())
	}
	// No slash at an end, so that one registry is one copy, and no password.
	want := "https://a.example/base " + dir + " https://b.example:8443"
	if strings.Join(shown, " ") != want {
		t.Errorf("read as %v", shown)
	}
	if p := got[0].place("qemu").String(); p != "https://a.example/base/drivers/qemu.json" {
		t.Errorf("a driver's file is at %s", p)
	}
	if p := got[1].place("qemu").String(); p != filepath.Join(dir, "drivers", "qemu.json") {
		t.Errorf("a driver's file is at %s", p)
	}
}

// Each refusal names what was given, and none shows a password or a query,
// where a token can stand.
func TestParseListRefuses(t *testing.T) {
	const neither = " is not an https address or an absolute directory"
	for list, want := range map[string]string{
		"http://a.example/x":                   `"http://a.example/x"` + neither,
		"ftp://a.example":                      `"ftp://a.example"` + neither,
		"registry":                             `"registry"` + neither,
		"./registry":                           `"./registry"` + neither,
		"https://":                             `"https://"` + neither,
		"https:/a.example":                     `"https:/a.example"` + neither,
		"":                                     `""` + neither,
		"https://a.example,":                   `""` + neither,
		"https://a.example,https://a.example/": `"https://a.example" is given twice`,
		"https://a.example/x?key=secret":       "has a query or a fragment",
		"https://a.example/#secret":            "has a query or a fragment",
		// A list with an @ in it names a refused registry by its place: what
		// stands before an @ cannot be removed reliably from a value that does
		// not parse. These were shown without their user before; the intent,
		// a refusal that names the registry and no password, holds.
		"http://user:secret@a.example/x":          "registry 1 (not shown" + ", as the list has an @ in it)" + neither,
		"https://user:secret@a.example/%zz":       "registry 1 (not shown",
		"https://user:se/cret@secret@a.example:x": "registry 1 (not shown",
		// The forms of f1: the scheme forgotten or mistyped, a comma in the
		// password, which splits the list before its @, and a "?" in it.
		"user:secret@a.example/drivers":            "registry 1 (not shown",
		"https:/user:secret@a.example/x":           "registry 1 (not shown",
		"https://user:secret,x@a.example/x":        "registry 1 (not shown",
		"https://a.example,https://user:sec?ret@b": "registry 2 (not shown",
	} {
		_, err := ParseList(list)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %s", list, err, want)
		}
		if err != nil && strings.Contains(err.Error(), "secret") &&
			!strings.Contains(list, "#secret") {
			t.Errorf("%q: the error shows it: %v", list, err)
		}
	}
}

// Where an entry's file is, for the three forms of a location and the two of
// a base (REG-23, REG-24).
func TestAddress(t *testing.T) {
	dir := t.TempDir()
	regs, err := ParseList("https://u:secret@a.example/base," + dir)
	if err != nil {
		t.Fatal(err)
	}
	over, in := regs[0], regs[1]
	abs, absRef := "/opt/drivers/qemu", "/opt/drivers/qemu"
	if runtime.GOOS == "windows" {
		abs, absRef = `C:\drivers\qemu`, "C:/drivers/qemu"
	}
	digest := "#sha256:" + strings.Repeat("a", 64)
	for _, tc := range []struct {
		reg       Registry
		loc, want string
		copied    bool
	}{
		{over, "https://b.example/q?x=1", "https://b.example/q?x=1", false},
		{over, "../files/q", "https://a.example/base/files/q", false},
		{over, "q", "https://a.example/base/drivers/q", false},
		{in, "https://b.example/q", "https://b.example/q", false},
		{in, "../files/a%20q", filepath.Join(dir, "files", "a q"), true},
		{in, absRef, abs, true},
	} {
		e := Entry{Name: "qemu", Location: tc.loc + digest}
		got, err := tc.reg.Address(e)
		if err != nil || got != tc.want || tc.reg.FromDirectory(e) != tc.copied {
			t.Errorf("%s in %s is at %q, %v", tc.loc, tc.reg, got, err)
		}
	}
	for _, tc := range []struct {
		reg       Registry
		loc, want string
	}{
		{over, "/etc/passwd", "is a path of this machine"},
		{over, "C:/windows/qemu.exe", "is a path of this machine"},
		{in, "q?x=1", "has a query"},
	} {
		if got, err := tc.reg.Address(Entry{Name: "qemu", Location: tc.loc}); err == nil ||
			!strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s in %s: %q, %v, want %s", tc.loc, tc.reg, got, err, tc.want)
		}
	}
}
