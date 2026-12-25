package relaysource

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/internal/wholefile"
)

// Request is what Get needs to get a build's relay.
type Request struct {
	// Source is the driver's relay_source, or its own default source when
	// that is unset: a directory, a manifest or a single binary file, or an
	// https URL. The kit has no default of its own.
	Source string
	// Where is where Source was set, such as "in /etc/warden.toml" or "by
	// the driver's default", which a refusal names.
	Where string
	// Shapes is the driver's relay_shapes, and Compatible the entries it
	// declares in describe.capabilities.relay_shapes.
	Shapes     Preference
	Compatible []string
	// Arch is the architecture of the machine whose processor executes the
	// relay, as Go names it: what native stands for.
	Arch string
	// Check is what relay_verify asks for; the zero Check asks for nothing.
	Check Check
	// Dir is an existing directory of the build's own. The relay's files
	// are put in it.
	Dir string
	// CacheDir is warden's cache directory (driver.CacheDir). Files
	// downloaded from a release with a manifest are kept in its relay
	// directory.
	CacheDir string
	// Log, when set, is given each line for the user, without a prefix.
	Log func(string)
}

func (q Request) log(format string, args ...any) {
	if q.Log != nil {
		q.Log(fmt.Sprintf(format, args...))
	}
}

// Get gets the relay a build runs: it reads the release's manifest from the
// source, checks it when relay_verify is a digest, resolves the first entry
// of relay_shapes that the release carries, reads the memory the release
// states for it, copies that entry's files into q.Dir and checks the copies as
// relay_verify asks. The files of the relay it
// returns are those copies, so a file that changes at its source afterwards
// is never run.
//
// It reads q.Source and no other source, and runs nothing. What it refuses
// is a driver.FixableError that names the source.
func Get(ctx context.Context, q Request) (*Relay, error) {
	src, err := openSource(ctx, q)
	if err != nil {
		return nil, err
	}
	if src.single != nil {
		return getSingle(ctx, q, src)
	}
	rel := &manifestRelease{source: q.Source, digest: hexSHA256(src.manifest)}
	// Before the manifest is parsed, so that nothing of one the operator did
	// not ask for is used.
	if err := q.Check.checkRelease(rel); err != nil {
		return nil, err
	}
	badManifest := func(err error) error {
		return driver.Fixable(
			"set relay_source to a relay release's directory, manifest or URL",
			"the relay release's manifest %s (relay_source %s): %v",
			src.manifestName, q.Where, err)
	}
	if rel.manifest, err = parseManifest(src.manifest); err != nil {
		return nil, badManifest(err)
	}
	r, err := Resolve(q.Shapes, q.Compatible, q.Arch, rel, q.Check)
	if err != nil {
		return nil, err
	}
	r.Version, r.ManifestDigest = rel.manifest.version, rel.digest
	if r.MemoryMiB, err = rel.memory(r.Entry, q.Arch); err != nil {
		return nil, badManifest(err)
	}
	get := &getter{q: q, base: src.base, version: r.Version,
		cache: filepath.Join(q.CacheDir, "relay", cacheKey(q.Source, rel.digest))}
	if err := get.files(ctx, r); err != nil {
		return nil, err
	}
	if err := r.Verify(); err != nil {
		get.forget()
		return nil, err
	}
	return r, nil
}

// getSingle is Get for a single binary. The binary is copied first and
// everything is read of the copy: the platform its header states, and the
// digest relay_verify asks for.
func getSingle(ctx context.Context, q Request, src *source) (*Relay, error) {
	path := filepath.Join(q.Dir, "relay-"+string(RelayBinary))
	if err := src.single(ctx, path); err != nil {
		return nil, err
	}
	rel, err := SingleBinary(path, q.Source)
	if err != nil {
		return nil, err
	}
	r, err := Resolve(q.Shapes, q.Compatible, q.Arch, rel, q.Check)
	if err != nil {
		return nil, err
	}
	if _, windows := rel.Binary("windows", q.Arch); windows {
		if err := os.Rename(path, path+".exe"); err != nil {
			return nil, err
		}
		r.Files[RelayBinary] = RelayFile{Path: path + ".exe",
			Want: r.Files[RelayBinary].Want}
	}
	return r, r.Verify()
}

// cacheKey names the cache directory of one release: a digest of the source
// as it was configured and the digest of its manifest, so that a file is used
// again only while neither has changed (DRV-77). It is a key and no check.
func cacheKey(source, manifestDigest string) string {
	return hexSHA256([]byte(source + "\x00" + manifestDigest))
}

// getter gets the files of one relay.
type getter struct {
	q       Request
	base    base
	version string
	cache   string
	said    bool
	cached  []string
}

// roleForm is a role as seam 8's schema has it. A role is a part of a file's
// name here.
var roleForm = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// staysInside reports whether a release's file name, joined to the release's
// base, stays below it: a relative path of slash-separated segments, none of
// them empty, "." or ".." (FORM-4), and no backslash, which separates them on
// Windows.
func staysInside(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.Contains(name, `\`)
}

// files puts the files of r into the request's directory and points r at
// them. It holds each role and name to its form itself, before anything is
// written or asked for, and does not lean on the manifest's schema for it.
func (g *getter) files(ctx context.Context, r *Relay) error {
	for _, role := range sortedRoles(r.Files) {
		name := r.Files[role].Name
		if !roleForm.MatchString(string(role)) {
			return g.q.unreadable(name, fmt.Errorf(
				"the role %q leaves the build's directory", role))
		}
		if !staysInside(name) {
			return g.q.unreadable(name, errors.New("the name leaves the release"))
		}
	}
	for _, role := range sortedRoles(r.Files) {
		f := r.Files[role]
		dst := filepath.Join(g.q.Dir, "relay-"+string(role))
		mode := fs.FileMode(0o644)
		if role == RelayBinary {
			mode = 0o755
			if e, err := ParseEntry(r.Entry); err == nil && e.Binary != nil &&
				e.Binary.OS == "windows" {
				dst += ".exe" // Windows starts no program without it
			}
		}
		src, err := g.local(ctx, f.Name)
		if err != nil {
			return err
		}
		if err := copyFile(src, dst, mode); err != nil {
			return g.q.unreadable(f.Name, err)
		}
		f.Path = dst
		r.Files[role] = f
	}
	return nil
}

// local is the path of the release's file name on this host: its own place
// for a local source, else the cache's, into which it is downloaded unless
// it is there.
func (g *getter) local(ctx context.Context, name string) (string, error) {
	if g.base.url == "" {
		local := filepath.FromSlash(name)
		if !filepath.IsLocal(local) { // a drive or a device name on Windows
			return "", g.q.unreadable(name, errors.New("the name leaves the release"))
		}
		return filepath.Join(g.base.dir, local), nil
	}
	path := filepath.Join(g.cache, hexSHA256([]byte(name)))
	g.cached = append(g.cached, path)
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		return path, nil
	}
	if !g.said {
		g.said = true
		g.q.log("Downloading relay %s from %s", driver.EscapeOutside(g.version),
			g.q.Source)
	}
	if err := os.MkdirAll(g.cache, 0o755); err != nil {
		return "", err
	}
	if err := downloadTo(ctx, g.q, g.base.url+"/"+escapeName(name), path); err != nil {
		return "", g.q.unreachable(name, err)
	}
	return path, nil
}

// forget removes the relay's files from the cache after a failed check, so
// that the next build asks the source for them again and is not held to a
// bad download.
func (g *getter) forget() {
	for _, p := range g.cached {
		os.Remove(p)
	}
}

// unreadable is the refusal of a file of the release that a local source
// does not give.
func (q Request) unreadable(name string, err error) error {
	return driver.Fixable(
		"check that the release is complete, or set relay_source to one that is",
		"cannot read %s of the relay release %s (relay_source %s): %v",
		driver.EscapeOutside(name), q.Source, q.Where, err)
}

// unreachable is the refusal of a file that a URL does not give.
func (q Request) unreachable(name string, err error) error {
	return driver.Fixable(
		"check the network and the proxy settings (HTTPS_PROXY, NO_PROXY), or set "+
			"relay_source to a mirror or to a directory that holds the release",
		"cannot download %s of the relay release %s (relay_source %s): %v",
		driver.EscapeOutside(name), q.Source, q.Where, err)
}

// copyFile copies src to dst with the permissions mode, leaving no part of
// one behind on a failure.
func copyFile(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if info, err := in.Stat(); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a file", src)
	}
	return wholefile.Write(dst, mode, func(w io.Writer) error {
		_, err := io.Copy(w, in)
		return err
	})
}

// isURL reports whether a source is meant as a URL and not as a path.
func isURL(source string) bool { return strings.Contains(source, "://") }
