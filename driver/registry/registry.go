// Package registry is the client side of driver registries: it reads the files
// of a registry, picks an entry and fetches the driver an entry names
// (driver-registry, version 1, in buildwarden/buildwarden-specs; the REG
// numbers in this package's comments are its requirements). A registry is a
// set of static files under an https address or in a directory.
//
// It is the one definition in this repository of an entry's form, of a
// driver's version and its order, and of a digest.
package registry

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
)

// Registry is one registry, by its base (REG-1).
type Registry struct {
	url *url.URL // nil for a directory
	dir string
}

// ParseList reads the registries list names, in its order, separated by
// commas. Each is an https address or an absolute directory: a relative one
// would be another directory in each one warden is started from. The error
// never holds a password: where the list has an @ in it, a refused registry is
// named by its place in the list, not shown.
func ParseList(list string) ([]Registry, error) {
	var out []Registry
	seen := map[string]bool{}
	for i, part := range strings.Split(list, ",") {
		part = strings.TrimSpace(part)
		// The whole list is tested, not the part: a comma in a password splits
		// it, and the part before the comma holds the password but no @.
		name := fmt.Sprintf("registry %d (not shown, as the list has an @ in it)", i+1)
		if !strings.Contains(list, "@") {
			name = quoted(part)
		}
		r, err := parse(part, name)
		if err != nil {
			return nil, err
		}
		// String is of a parsed registry, without its user and password.
		if seen[r.String()] {
			return nil, fmt.Errorf("%q is given twice", r.String())
		}
		seen[r.String()] = true
		out = append(out, r)
	}
	return out, nil
}

// parse reads one registry's base; name is how an error shows it.
func parse(base, name string) (Registry, error) {
	if filepath.IsAbs(base) {
		return Registry{dir: filepath.Clean(base)}, nil
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.Opaque != "" {
		return Registry{}, fmt.Errorf("%s is not an https address or an "+
			"absolute directory", name)
	}
	if strings.ContainsAny(base, "?#") { // an empty query or fragment too
		return Registry{}, fmt.Errorf("%s has a query or a fragment, which a registry's "+
			"address cannot have", name)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = strings.TrimRight(u.RawPath, "/")
	return Registry{url: u}, nil
}

// quoted is a value refused as an address, quoted as a message shows it, and
// without its query, where a signature or a token can stand. A value with an
// @ in it is not shown at all: a user and a password stand before one, and no
// reading of a value that may not parse removes them reliably (a scheme
// forgotten, a "?" in the password).
func quoted(address string) string {
	if strings.Contains(address, "@") {
		return "(not shown, as it has an @ in it)"
	}
	rest, _, query := strings.Cut(address, "?")
	if query {
		rest += "?..."
	}
	return fmt.Sprintf("%q", driver.EscapeOutside(rest))
}

// String is the registry's base as it may be shown: without a user or a
// password, and without a slash at its end.
func (r Registry) String() string {
	if r.url != nil {
		return shown(r.url)
	}
	return driver.EscapeOutside(r.dir)
}

func shown(u *url.URL) string {
	c := *u
	c.User = nil
	return c.String()
}

// place is where the file of the driver called name is (REG-2).
func (r Registry) place(name string) source {
	if r.url != nil {
		return source{url: r.url.JoinPath("drivers", name+".json")}
	}
	return source{path: filepath.Join(r.dir, "drivers", name+".json")}
}

// source is a file to read: an https URL, or a file of this machine.
type source struct {
	url  *url.URL
	path string
}

func (s source) String() string {
	if s.url != nil {
		return driver.EscapeOutside(shown(s.url))
	}
	return driver.EscapeOutside(s.path)
}

// Address is where the driver of e is, as r lists it: what a user is shown
// before it is fetched, without the digest or a password.
func (r Registry) Address(e Entry) (string, error) {
	s, err := r.locate(e)
	if err != nil {
		return "", err
	}
	return s.String(), nil
}

// FromDirectory reports whether the driver of e is a file of this machine, to
// be copied and not downloaded.
func (r Registry) FromDirectory(e Entry) bool {
	s, err := r.locate(e)
	return err == nil && s.url == nil
}

// locate resolves the location of e against the driver file that lists it
// (REG-23). A registry read over the network does not name files of this
// machine (REG-24).
func (r Registry) locate(e Entry) (source, error) {
	ref, _, _ := strings.Cut(e.Location, "#")
	if absolutePath(ref) {
		if r.url != nil {
			return source{}, fmt.Errorf("its location %q is a path of this machine, "+
				"which a registry at an https address cannot name", ref)
		}
		return localFile(ref)
	}
	u, err := url.Parse(ref)
	if err != nil {
		return source{}, fmt.Errorf("its location %q: %w", ref, err)
	}
	place := r.place(e.Name)
	switch {
	case place.url != nil:
		u = place.url.ResolveReference(u)
		if u.Scheme != "https" {
			return source{}, fmt.Errorf("its location %q is not at an https address",
				ref)
		}
		return source{url: u}, nil
	case u.Scheme == "https":
		return source{url: u}, nil
	}
	rel, err := unescape(ref)
	if err != nil {
		return source{}, err
	}
	return source{path: filepath.Join(filepath.Dir(place.path), filepath.FromSlash(rel))}, nil
}

// absolutePath reports whether the reference ref is an absolute path: from
// the root, or from a drive of Windows.
func absolutePath(ref string) bool {
	return (strings.HasPrefix(ref, "/") && !strings.HasPrefix(ref, "//")) || onDrive(ref)
}

func onDrive(ref string) bool {
	return len(ref) >= 2 && ref[1] == ':' &&
		('a' <= ref[0]|0x20 && ref[0]|0x20 <= 'z')
}

func localFile(ref string) (source, error) {
	path, err := unescape(ref)
	if err != nil {
		return source{}, err
	}
	path = filepath.FromSlash(path)
	if onDrive(ref) && !filepath.IsAbs(path) {
		return source{}, fmt.Errorf("its location %q is not an absolute path of this "+
			"machine", ref)
	}
	return source{path: path}, nil
}

// unescape is the path the reference ref writes: a reference is a URI's, so a
// space in a file's name is %20 in it.
func unescape(ref string) (string, error) {
	if strings.Contains(ref, "?") {
		return "", fmt.Errorf("its location %q has a query, and names a file", ref)
	}
	path, err := url.PathUnescape(ref)
	if err != nil {
		return "", fmt.Errorf("its location %q: %w", ref, err)
	}
	return path, nil
}

// errNotThere is the outcome of a file that is not there: a 404, or no file in
// a directory (REG-4).
var errNotThere = errors.New("there is no such file")
