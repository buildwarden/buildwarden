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
	// hidden is what messages call a registry whose address they must not
	// show, "registry 2" for the second of the list, and else empty.
	hidden string
}

// ParseList reads the registries list names, in its order, separated by
// commas. Each is an https address or an absolute directory: a relative one
// would be another directory in each one warden is started from.
//
// No message shows a password. An @ in an address that is not the one after its
// user is right in a path (https://cdn.example/registry@1.2.0), and is also
// where a password ends that was mistyped (a / in it ends the host). The two
// cannot be told apart, so such an address is accepted and never shown: String
// says how a registry is shown, and source.shown how a file of one is. What is
// refused is shown only when the whole list has no @, and is else named by its
// place: a comma in a password splits it, and the part before the comma has no @.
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
		if r.url != nil && hasAt(r.base()) {
			r.hidden = fmt.Sprintf("registry %d", i+1)
		}
		if seen[r.base()] {
			if r.hidden != "" {
				return nil, fmt.Errorf("%s is given twice", r)
			}
			return nil, fmt.Errorf("%q is given twice", r.String())
		}
		seen[r.base()] = true
		out = append(out, r)
	}
	return out, nil
}

var escaped = regexp.MustCompile(`%[0-9a-fA-F]{2}`)

// hasAt reports whether s has an @, or one escaped as an address can write it,
// however often.
func hasAt(s string) bool {
	for !strings.Contains(s, "@") {
		next := escaped.ReplaceAllStringFunc(s, func(e string) string {
			c, _ := url.PathUnescape(e) // e has the form of an escape
			return c
		})
		if next == s {
			return false
		}
		s = next
	}
	return true
}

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

// String is the registry as every message names it: its base without a user or a
// password, and without a slash at its end, or "registry 2" when that has an @
// (ParseList).
func (r Registry) String() string {
	if r.hidden != "" {
		return r.hidden
	}
	return driver.EscapeOutside(r.base())
}

// base is the registry's base without its user, which tells it from another. It
// is not for a message: that is String.
func (r Registry) base() string {
	if r.url != nil {
		return withoutUser(r.url)
	}
	return r.dir
}

func withoutUser(u *url.URL) string {
	c := *u
	c.User = nil
	return c.String()
}

// place is where the file of the driver called name is (REG-2).
func (r Registry) place(name string) source {
	if r.url != nil {
		u := r.url.JoinPath("drivers", name+".json")
		return source{url: u, shown: r.shown(u, "drivers/"+name+".json")}
	}
	return onDisk(filepath.Join(r.dir, "drivers", name+".json"))
}

// source is a file to read: an https URL, or a file of this machine.
type source struct {
	url  *url.URL
	path string
	// shown is what messages call the file.
	shown string
}

func (s source) String() string { return s.shown }

func onDisk(path string) source {
	return source{path: path, shown: driver.EscapeOutside(path)}
}

// shown is the address u of a file that r serves or lists as messages show it,
// without a user. Of a registry whose address is not shown it repeats no part of
// that address: a file under the base is "files/qemu of registry 2". relative is
// the location as the registry gives it when it is a relative one, which u was
// made from with parts of the base, and else empty.
func (r Registry) shown(u *url.URL, relative string) string {
	name := withoutUser(u)
	if r.hidden != "" && strings.EqualFold(u.Hostname(), r.url.Hostname()) {
		// Both without . and .. in them, which one alone may have.
		base := strings.TrimRight(r.url.JoinPath().Path, "/") + "/"
		path := u.JoinPath().Path
		rest, under := strings.CutPrefix(path, base)
		switch {
		case path+"/" == base, under && rest == "":
			name = r.hidden
		case under:
			file := url.URL{Path: rest, RawQuery: u.RawQuery}
			name = file.String() + " of " + r.hidden
		case relative != "":
			name = relative + " of " + r.hidden
		default:
			name = u.RequestURI() + " on the host of " + r.hidden
		}
	}
	return driver.EscapeOutside(name)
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
		relative := ref
		if u.IsAbs() {
			relative = ""
		}
		u = place.url.ResolveReference(u)
		if u.Scheme != "https" {
			return source{}, errors.New("its location is not at an https address")
		}
		return source{url: u, shown: r.shown(u, relative)}, nil
	case u.Scheme == "https":
		return source{url: u, shown: r.shown(u, "")}, nil
	}
	rel, err := unescape(ref)
	if err != nil {
		return source{}, err
	}
	return onDisk(filepath.Join(filepath.Dir(place.path), filepath.FromSlash(rel))), nil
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
	return onDisk(path), nil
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
