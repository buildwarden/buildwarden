package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/buildwarden/buildwarden/driver/drivercmd"
)

// Entry is a driver registry's entry: the driver's statement, then where its
// file is, with the file's digest. The registry keeps a release's entry byte
// for byte (docs/design/driver-registry.md, "The registry").
type Entry struct {
	drivercmd.Statement
	Location string `json:"location"`
}

const (
	// preRelease is one identifier of a version's pre-release.
	preRelease = `(0|[1-9]\d*|\d*[A-Za-z-][0-9A-Za-z-]*)`
	digestMark = "#sha256:"
	// maxLocation is the most bytes a registry takes in a location (REG-43).
	maxLocation = 2048
	// describeTimeout is what the contract's suite gives describe.
	describeTimeout = 10 * time.Second
)

var (
	nameForm = regexp.MustCompile(`^[a-z][a-z0-9]{0,31}$`)
	// fileForm is a driver's file in a release. Its name is the file's own,
	// which for a file of several drivers is none of theirs.
	fileForm = regexp.MustCompile(
		`^warden-driver-([a-z][a-z0-9]{0,31})-([a-z0-9]+)-([a-z0-9]+)(\.exe)?$`)
	// versionForm is a semantic version with no build metadata: a number of
	// the pre-release has no leading zero.
	versionForm = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)` +
		`(-` + preRelease + `(\.` + preRelease + `)*)?$`)
)

// hostPlatform is the platform this program runs on.
var hostPlatform = runtime.GOOS + "/" + runtime.GOARCH

// runEntry writes the entry of one driver of a file: from the file's own
// describe when this host is its platform, else from the statement given.
func runEntry(args []string, stdout io.Writer) error {
	flags := noFlags()
	name := flags.String("name", "", "the driver's name")
	base := flags.String("url", "", "the address the release's files are under")
	dir := flags.String("o", "", "the directory to write the entry to")
	stated := flags.String("statement", "", "a file with the driver's statement")
	rest, err := parse(flags, args, 1, 1, "name", "url", "o")
	if err != nil {
		return err
	}
	if !nameForm.MatchString(*name) {
		return &usageError{fmt.Sprintf("-name %q is no driver's name", *name)}
	}
	if err := checkBase(*base); err != nil {
		return err
	}
	file := rest[0]
	platform, err := platformOf(file)
	if err != nil {
		return err
	}
	st, err := statementOf(file, *name, platform, *stated)
	if err != nil {
		return err
	}
	digest, err := digestOf(file)
	if err != nil {
		return err
	}
	e := &Entry{*st, strings.TrimSuffix(*base, "/") + "/" + filepath.Base(file) +
		digestMark + digest}
	if err := e.check(*name, platform, filepath.Base(file)); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	data, err := e.encode()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		return err
	}
	out := filepath.Join(*dir, e.fileName())
	if err := os.WriteFile(out, data, 0o644); err != nil {
		return err
	}
	fmt.Fprintln(stdout, out)
	return nil
}

// checkBase refuses an address no file can be put under by adding its name.
func checkBase(base string) error {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.RawQuery != "" ||
		strings.ContainsAny(base, "?#") {
		return &usageError{fmt.Sprintf("-url %q is not an https address with no query "+
			"and no fragment", base)}
	}
	return nil
}

// statementOf is the statement of the driver name in file, which is for
// platform. A file this host can run is asked, and nothing else is taken for
// it; for any other the statement must be given, as a file.
func statementOf(file, name, platform, given string) (*drivercmd.Statement, error) {
	if platform == hostPlatform {
		if given != "" {
			return nil, fmt.Errorf("-statement is not taken for %s, which this host, "+
				"%s, runs: its describe is the statement", file, hostPlatform)
		}
		return describe(file, name)
	}
	if given == "" {
		return nil, fmt.Errorf("%s is for %s and this host is %s, so its describe cannot "+
			"be run: give the statement its source makes for %s with -statement", file,
			platform, hostPlatform, platform)
	}
	data, err := os.ReadFile(given)
	if err != nil {
		return nil, err
	}
	var st drivercmd.Statement
	if err := decode(data, &st); err != nil {
		return nil, fmt.Errorf("%s: %w", given, err)
	}
	if st.Host != platform {
		return nil, fmt.Errorf("%s: host is %q, and %s is for %s", given, st.Host, file,
			platform)
	}
	return &st, nil
}

// platformOf is the platform of a driver's file, which its name and the build
// information Go put in it must agree on.
func platformOf(file string) (string, error) {
	m := fileForm.FindStringSubmatch(filepath.Base(file))
	if m == nil {
		return "", fmt.Errorf("%s: want a file named warden-driver-<name>-<os>-<arch>, "+
			"with .exe for windows", file)
	}
	if (m[2] == "windows") != (m[4] == ".exe") {
		return "", fmt.Errorf("%s: want .exe for windows, and for nothing else", file)
	}
	named := m[2] + "/" + m[3]
	info, err := buildinfo.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("%s: want a program built by Go: %w", file, err)
	}
	set := map[string]string{}
	for _, s := range info.Settings {
		set[s.Key] = s.Value
	}
	if built := set["GOOS"] + "/" + set["GOARCH"]; built != named {
		return "", fmt.Errorf("%s is built for %s, not for %s", file, built, named)
	}
	return named, nil
}

// describe runs file's describe under the name a client gives it, which a
// driver of several names takes its own from, and returns the statement in it.
func describe(file, name string) (*drivercmd.Statement, error) {
	dir, err := os.MkdirTemp("", "driver-release-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	program := filepath.Join(dir, "warden-driver-"+name+filepath.Ext(filepath.Base(file)))
	if err := os.WriteFile(program, data, 0o755); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), describeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, drivercmd.CmdDescribe)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("describe of %s, as the driver %s: %w %s", file, name, err,
			strings.TrimSpace(stderr.String()))
	}
	// Not decode: describe prints more than the statement.
	var st drivercmd.Statement
	if err := json.Unmarshal(out, &st); err != nil {
		return nil, fmt.Errorf("describe of %s: %w", file, err)
	}
	return &st, nil
}

func digestOf(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// decode reads one JSON value, refusing a member v has not and anything after
// the value.
func decode(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("more than one JSON value")
	}
	return nil
}

// check refuses an entry that a registry would, and one that is not of the
// driver name, of platform or of the release's file.
func (e *Entry) check(name, platform, file string) error {
	switch {
	case !nameForm.MatchString(e.Name) || e.Name != name:
		return fmt.Errorf("name is %q, want %q", e.Name, name)
	case !versionForm.MatchString(e.Version):
		return fmt.Errorf("version is %q, want a semantic version with no build "+
			"metadata, as 1.0.0-dev.1", e.Version)
	case len(e.SpecVersion) == 0:
		return errors.New("spec_version is empty, want the driver contract's versions")
	case e.Host != platform:
		return fmt.Errorf("host is %q, want %q", e.Host, platform)
	}
	for _, v := range e.SpecVersion {
		if v < 1 {
			return fmt.Errorf("spec_version has %d, want versions from 1", v)
		}
	}
	if err := e.Check(); err != nil {
		return err
	}
	address, digest, _ := strings.Cut(e.Location, digestMark)
	if len(e.Location) > maxLocation {
		return fmt.Errorf("location has %d bytes, want at most %d", len(e.Location),
			maxLocation)
	}
	if !strings.HasPrefix(address, "https://") || !strings.HasSuffix(address, "/"+file) ||
		digest == "" {
		return fmt.Errorf("location is %q, want the https address of %s, then %s<digest>",
			e.Location, file, digestMark)
	}
	return nil
}

// encode is the entry as its file holds it.
func (e *Entry) encode() ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // a URL's & stays one
	enc.SetIndent("", "  ")
	if err := enc.Encode(e); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// fileName is the name of the entry's file in a release.
func (e *Entry) fileName() string {
	return "registry-entry-" + e.Name + "-" + strings.Replace(e.Host, "/", "-", 1) + ".json"
}

// runCheck holds an entry to its file: its form to the byte, the digest, the
// platform and, on a host that runs the file, the statement.
func runCheck(args []string, stdout io.Writer) error {
	rest, err := parse(noFlags(), args, 2, 2)
	if err != nil {
		return err
	}
	path, file := rest[0], rest[1]
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var e Entry
	if err := decode(data, &e); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	platform, err := platformOf(file)
	if err != nil {
		return err
	}
	if err := e.check(e.Name, platform, filepath.Base(file)); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if got := filepath.Base(path); got != e.fileName() {
		return fmt.Errorf("%s: want the name %s", path, e.fileName())
	}
	want, err := e.encode()
	if err != nil {
		return err
	}
	if !bytes.Equal(data, want) {
		return fmt.Errorf("%s: want the form driver-release entry writes:\n%s", path, want)
	}
	digest, err := digestOf(file)
	if err != nil {
		return err
	}
	// All that follows the first mark, where a registry's reader takes the digest
	// from, and not the location's end alone.
	if _, stated, _ := strings.Cut(e.Location, digestMark); stated != digest {
		return fmt.Errorf("%s: location is %s, and the digest of %s is %s", path,
			e.Location, file, digest)
	}
	if platform != hostPlatform {
		fmt.Fprintf(stdout, "%s: ok, the digest and the platform; describe was not run: "+
			"the file is for %s and this host is %s\n", path, platform, hostPlatform)
		return nil
	}
	st, err := describe(file, e.Name)
	if err != nil {
		return err
	}
	// As their files would be, so that a list left out and an empty one, which
	// say the same, are the same.
	described := Entry{*st, e.Location}
	got, err := described.encode()
	if err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return fmt.Errorf("%s: describe of %s gives another statement:\n%s", path, file,
			got)
	}
	fmt.Fprintf(stdout, "%s: ok, the digest, the platform and the statement; describe was "+
		"run\n", path)
	return nil
}
