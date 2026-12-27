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
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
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
// would be another directory in each one warden is started from.
//
// No message shows a password, by one rule: an @ is accepted only where it
// cannot end a mistyped password, which is after the user of an address and in
// the path of a directory that is there. So an accepted registry can be shown,
// without its user. A refused one is shown only when the whole list has no @,
// and is else named by its place: a comma in a password splits it, and the
// part before the comma has no @.
func ParseList(list string) ([]Registry, error) {
	var out []Registry
	seen := map[string]bool{}
	for i, part := range strings.Split(list, ",") {
		part = strings.TrimSpace(part)
		r, err := parse(part)
		if err != nil && hasAt(list) {
			return nil, fmt.Errorf("registry %d (not shown, as the list has an @ "+
				"in it) %w; in a user or a password, write / ? # @ , and %% as "+
				"%%2F %%3F %%23 %%40 %%2C and %%25", i+1, err)
		}
		if err != nil {
			// A token can stand in a query or a fragment.
			if end := strings.IndexAny(part, "?#"); end >= 0 {
				part = part[:end+1] + "..."
			}
			return nil, fmt.Errorf("%q %w", driver.EscapeOutside(part), err)
		}
		if seen[r.String()] {
			return nil, fmt.Errorf("%q is given twice", r.String())
		}
		seen[r.String()] = true
		out = append(out, r)
	}
	return out, nil
}

// at is an @, or one escaped as an address can write it, any number of times.
var at = regexp.MustCompile(`@|%(25)*40`)

func hasAt(s string) bool { return at.MatchString(s) }

// parse reads one registry's base. Its error says what is wrong and never
// repeats the base or a part of it.
func parse(base string) (Registry, error) {
	if filepath.IsAbs(base) {
		// "//user:password@host" is an absolute path too.
		if hasAt(base) && !isDirectory(base) {
			return Registry{}, errors.New("has an @ in it, does not start with " +
				"https:// and is not a directory that is there")
		}
		return Registry{dir: filepath.Clean(base)}, nil
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.Opaque != "" {
		return Registry{}, errors.New("is not an https address or an absolute directory")
	}
	if strings.ContainsAny(base, "?#") { // an empty query or fragment too
		return Registry{}, errors.New("has a query or a fragment, which a registry's " +
			"address cannot have")
	}
	// A "/" in a password ends the host there, and the rest is taken as a path.
	if hasAt(u.Path) {
		return Registry{}, errors.New("has an @ after its host, which a registry's " +
			"address cannot have")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = strings.TrimRight(u.RawPath, "/")
	return Registry{url: u}, nil
}

// isDirectory reports whether path is a directory that is there. One on a
// server that does not answer is not, after the time a registry's file has.
func isDirectory(path string) bool {
	return bounded(context.Background(), fileTime, fileTime,
		func(context.Context, func()) error {
			info, err := os.Stat(path)
			if err == nil && !info.IsDir() {
				err = errNotThere
			}
			return err
		}) == nil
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
// machine (REG-24). An error does not repeat the location, which can hold a
// password where it is not what its author meant; its caller names the entry.
func (r Registry) locate(e Entry) (source, error) {
	ref, _, _ := strings.Cut(e.Location, "#")
	if absolutePath(ref) {
		if r.url != nil {
			return source{}, errors.New("its location is a path of this machine, " +
				"which a registry at an https address cannot name")
		}
		return localFile(ref)
	}
	u, err := url.Parse(ref)
	if err != nil {
		return source{}, errors.New("its location is not a URI reference")
	}
	place := r.place(e.Name)
	switch {
	case place.url != nil:
		u = place.url.ResolveReference(u)
		if u.Scheme != "https" {
			return source{}, errors.New("its location is not at an https address")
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
		return source{}, errors.New("its location is not an absolute path of this machine")
	}
	return source{path: path}, nil
}

// unescape is the path the reference ref writes: a reference is a URI's, so a
// space in a file's name is %20 in it.
func unescape(ref string) (string, error) {
	if strings.Contains(ref, "?") {
		return "", errors.New("its location has a query, and names a file")
	}
	path, err := url.PathUnescape(ref)
	if err != nil {
		return "", errors.New("its location has a % that no two hexadecimal digits follow")
	}
	return path, nil
}

// errNotThere is the outcome of a file that is not there: a 404, or no file in
// a directory (REG-4).
var errNotThere = errors.New("there is no such file")
