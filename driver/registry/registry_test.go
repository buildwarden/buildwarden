package registry

import (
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

// However an address with a password is mistyped, it is refused by its place
// in the list, with how to write it, and no part of the password is shown. In
// each list "hid" and "den" are parts of a password or a token.
func TestParseListHidesPasswords(t *testing.T) {
	const (
		first = "registry 1 (not shown, as the list has an @ in it) "
		later = "registry 2 (not shown, as the list has an @ in it) "
		form  = "is not an https address or an absolute directory; in a user or a password, "
		path  = "has an @ after its host, "
	)
	refused := map[string]string{
		// The scheme is another, forgotten or mistyped.
		"http://ana:hidden@a.example/x":          first + form,
		"ana:hidden@a.example/x":                 first + form,
		"hidden@a.example/x":                     first + form,
		"https:/ana:hidden@a.example/x":          first + form,
		"https:ana:hidden@a.example/x":           first + form,
		"https//ana:hidden@a.example/x":          first + form,
		"https://https://ana:hidden@a.example/x": first + path,
		// A character that has to be escaped in a password is not.
		"https://hid/den@a.example/x":               first + path,
		"https://ana:12/hidden@a.example/x":         first + path,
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
		"https://ana:hidden%40a.example/x":    first + form,
		"https://ana:12/hidden%40a.example":   first + path,
		"https://ana:12/hidden%2540a.example": first + path,
		// The rest is not an address, or the list is separated otherwise.
		"https://ana:hidden@a.example/%zz":            first + form,
		"https://ana:hidden@a.example:x":              first + form,
		"https://ana:hidden@":                         first + form,
		"https://ana:hidden@a.example/x?key=hidden":   first + "has a query",
		"https://a.example;https://ana:hidden@b/x":    first + path,
		"https://a.example/x https://ana:hidden@b/x":  first + path,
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

// An @ is right in two places: after an address's user, whose password may hold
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
