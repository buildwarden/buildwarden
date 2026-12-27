package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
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

// Each refusal names what was given, and none shows a password, or a query or
// a fragment, where a token can stand.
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
		"https://a.example/x?key=hidden":       `"https://a.example/x?..." has a query`,
		"https://a.example/#hidden":            `"https://a.example/#..." has a query`,
	} {
		if _, err := ParseList(list); err == nil || !strings.HasPrefix(err.Error(), want) ||
			strings.Contains(err.Error(), "hidden") {
			t.Errorf("%q: %v, want %s", list, err, want)
		}
	}
}

// An address with a password that is mistyped so that it is none is refused by
// its place in the list, with how to write it, and no part of the password is
// shown. In each list "hid" and "den" are parts of a password or a token. What
// is an address all the same is TestParseListNamesByPlace's.
func TestParseListHidesPasswords(t *testing.T) {
	const (
		first = "registry 1 (not shown, as the list has an @ in it) "
		later = "registry 2 (not shown, as the list has an @ in it) "
		form  = "is not an https address or an absolute directory; in a user or a password, "
	)
	refused := map[string]string{
		// The scheme is another, forgotten or mistyped.
		"http://ana:hidden@a.example/x": first + form,
		"ana:hidden@a.example/x":        first + form,
		"hidden@a.example/x":            first + form,
		"https:/ana:hidden@a.example/x": first + form,
		"https:ana:hidden@a.example/x":  first + form,
		"https//ana:hidden@a.example/x": first + form,
		// A character that has to be escaped in a password is not.
		"https://ana:hid/den@a.example/x":           first + form,
		"https://ana:hid?den@a.example/x":           first + form,
		"https://hid?den@a.example/x":               first + "has a query",
		"https://hid#den@a.example/x":               first + "has a query",
		"https://ana:hid%xden@a.example/x":          first + form,
		"https://ana:hid den@a.example/x":           first + form,
		`https://ana:hid\den@a.example/x`:           first + form,
		"https://ana:hid,den@a.example/x":           first + form,
		"https://hid,den@a.example/x":               later + form,
		"https://ana:12,hidden@a.example/x":         later + form,
		"https://a.example,https://ana:hid?den@b/x": later + form,
		// The @ is written as in a password.
		"https://ana:hidden%40a.example/x": first + form,
		// The rest is not an address, or the list is separated otherwise.
		"https://ana:hidden@a.example/%zz":            first + form,
		"https://ana:hidden@a.example:x":              first + form,
		"https://ana:hidden@":                         first + form,
		"https://ana:hidden@a.example/x?key=hidden":   first + "has a query",
		"https://a.example/x\nhttps://ana:hidden@b/x": first + form,
	}
	if runtime.GOOS != "windows" { // where some of these are not absolute
		const gone = "has an @ in it, does not start with https:// and is not a directory"
		for list, want := range map[string]string{
			"//ana:hidden@a.example/x":     first + gone,
			"//hidden@a.example/x":         first + gone,
			"///ana:hidden@a.example/x":    first + gone,
			"/ana:hidden@a.example/x":      first + gone,
			"//ana:hidden%40a.example/x":   first + gone,
			"https://hid,/den@a.example/x": later + gone,
		} {
			refused[list] = want
		}
	}
	for list, want := range refused {
		_, err := ParseList(list)
		if err == nil || !strings.HasPrefix(err.Error(), want) ||
			!strings.HasSuffix(err.Error(), "as %2F %3F %23 %40 %2C and %25") {
			t.Errorf("%q: %v, want %s", list, err, want)
			continue
		}
		for _, part := range []string{"hid", "den", "ana"} {
			if strings.Contains(err.Error(), part) {
				t.Errorf("%q: the error shows %q: %v", list, part, err)
			}
		}
	}
}

// An address with an @ anywhere but after its user is accepted, and is named by
// its place wherever it or the place of a file under it is shown. Its other
// neighbors in the list are shown.
func TestParseListNamesByPlace(t *testing.T) {
	for _, base := range []string{
		// Right, as on a host that serves name@version.
		"https://cdn.example/gh/acme/registry@1.2.0",
		"https://cdn.example/gh/acme/registry%401.2.0/",
		"https://cdn.example/@acme/registry",
		"https://ana:hidden@cdn.example/@acme/registry",
		"https://cdn.example/x/../@acme//./registry",
		"HTTPS://cdn.example/@acme/registry",
		// A mistyped password, with a / that is not escaped, or in the host.
		"https://hid/den@a.example/x",
		"https://ana:12/hidden@a.example/x",
		"https://ana:hid@den/x@a.example/x",
		"https://ana:12/hidden%40a.example",
		"https://ana:12/hidden%2540a.example",
		"https://ana:12/hidden%25252540a.example",
		"https://ana:12/hidden%25%34%30a.example",
		"https://hidden%2540a.example/x",
		"https://hidden%252540a.example/x",
		"https://https://ana:hidden@a.example/x",
		"https://a.example;https://ana:hidden@b/x",
		"https://a.example/x https://ana:hidden@b/x",
	} {
		regs, err := ParseList("https://first.example," + base)
		if err != nil {
			t.Errorf("%q: %v", base, err)
			continue
		}
		r := regs[1]
		if regs[0].String() != "https://first.example" || r.String() != "registry 2" ||
			fmt.Sprintf("%v %+v", r, r) != "registry 2 registry 2" {
			t.Errorf("%q is shown as %v", base, regs)
		}
		if got := r.place("qemu").String(); got != "drivers/qemu.json of registry 2" {
			t.Errorf("%q: a driver's file is at %s", base, got)
		}
		if got, err := r.Address(Entry{Name: "qemu", Location: "../files/q"}); err != nil ||
			got != "files/q of registry 2" {
			t.Errorf("%q: a relative location is at %q, %v", base, got, err)
		}
		_, err = ParseList(base + "," + base)
		if err == nil || err.Error() != "registry 2 is given twice" {
			t.Errorf("%q twice: %v", base, err)
		}
	}
}

// An @ is right in two other places: after an address's user, whose password may hold
// any character when it is escaped, and in the name of a directory that is
// there, as a shared folder named for an account is.
func TestParseListTakesAnAt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Drive-ana@example.com")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	regs, err := ParseList(dir + ",https://ana%40corp:a%2Fb%3Fc%23d%40e%2Cf%25@a.example/x")
	if err != nil {
		t.Fatal(err)
	}
	if regs[0].String() != driver.EscapeOutside(dir) || regs[1].String() != "https://a.example/x" {
		t.Errorf("read as %v", regs)
	}
	if pw, _ := regs[1].url.User.Password(); pw != "a/b?c#d@e,f%" {
		t.Errorf("the password is %q", pw)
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
	// A registry that is named by its place: a location shows no part of its
	// address that the location does not have itself.
	hidden := parseOne(t, "https://a.example/gh/acme/registry@1.2.0")
	for loc, want := range map[string]string{
		"../files/q":           "files/q of registry 1",
		"../files/fake@1.0.0":  "files/fake@1.0.0 of registry 1",
		"q?x=1":                "drivers/q?x=1 of registry 1",
		"..":                   "registry 1",
		"../../other/q":        "../../other/q of registry 1",
		"../../../x/q":         "../../../x/q of registry 1",
		"https://b.example/q":  "https://b.example/q",
		"https://a.example/x?": "/x? on the host of registry 1",
		"https://u:hidden@A.example:443/gh/acme/x/../registry%401.2.0/q": "q of registry 1",
	} {
		if got, err := hidden.Address(Entry{Name: "qemu", Location: loc}); err != nil ||
			got != want {
			t.Errorf("%s is at %q, %v, want %q", loc, got, err, want)
		}
	}
	for _, tc := range []struct {
		reg       Registry
		loc, want string
	}{
		{over, "/etc/passwd", "is a path of this machine"},
		{over, "C:/windows/qemu.exe", "is a path of this machine"},
		{in, "q?hidden=1", "has a query"},
		{in, "hidden%zz", "is not a URI reference"},
		{over, "http://u:hidden@b.example/q", "is not at an https address"},
	} {
		if got, err := tc.reg.Address(Entry{Name: "qemu", Location: tc.loc}); err == nil ||
			!strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "hidden") {
			t.Errorf("%s in %s: %q, %v, want %s", tc.loc, tc.reg, got, err, tc.want)
		}
	}
}
