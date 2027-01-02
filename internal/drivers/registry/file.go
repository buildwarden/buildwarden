package registry

import (
	"bytes"
	_ "embed" // the schema below
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
)

// fileSchema is a copy of the schema of the release of driver-registry that
// tools/conformance/driver-registry/go.mod pins. make pin-specs writes it.
//
//go:embed v1.driver.schema.json
var fileSchema []byte

// fileVersion is the registry_version this package reads.
const fileVersion = 1

// File is what a registry says of one driver: the file drivers/<name>.json.
type File struct {
	Name    string
	Entries []Entry
}

// Entry is one released build of a driver for one host platform: what the
// driver states of itself, and where its file is. Its JSON is the entry a
// release makes, in cmd/driver-release; a registry's file is read by parseFile.
type Entry struct {
	drivercmd.Statement
	// Location is as the registry gives it, with its digest.
	Location string `json:"location"`
	// Yanked is why the entry is withdrawn, and empty for one that is not. Only
	// a registry says it, so it is no member of the entry a release makes.
	Yanked string `json:"-"`
}

// DigestMark is what stands in a location between the file's address and its
// digest (REG-25).
const DigestMark = "#sha256:"

// digestForm is a location's fragment with its #.
var digestForm = regexp.MustCompile(`^` + DigestMark + `[0-9a-f]{64}$`)

// Digest is the SHA-256 of e's file in hexadecimal, and empty when the registry
// gives none, which is allowed (REG-27). It is all that follows the first mark,
// so that a second mark is part of a digest no file has.
func (e Entry) Digest() string {
	_, digest, _ := strings.Cut(e.Location, DigestMark)
	return digest
}

// parseFile reads the file of the driver called name and holds it to the
// specification as a whole: one entry that is not valid refuses it (REG-38).
// A member it does not know is passed over (REG-39).
//
// What the schema judged is what is used, taken by each member's exact name.
// encoding/json is not asked to fill a struct with it, since that matches a
// name in any letter case and so can take a member the schema passed over as
// unknown.
func parseFile(name string, data []byte) (*File, error) {
	v, err := decodeFile(data)
	if err != nil {
		return nil, err
	}
	top, _ := v.(map[string]any)
	f := &File{Name: member[string](top, "name")}
	if f.Name != name {
		return nil, fmt.Errorf("is of the driver %q, not %q", f.Name, name)
	}
	seen := map[string]bool{}
	for i, x := range member[[]any](top, "entries") {
		m, _ := x.(map[string]any)
		e := newEntry(m)
		if err := e.check(name); err != nil {
			return nil, fmt.Errorf("entry %d (%s for %s): %w",
				i+1, e.Version, e.Host, err)
		}
		if key := e.Version + " " + e.Host; seen[key] {
			return nil, fmt.Errorf("has two entries of %s for %s", e.Version, e.Host)
		} else {
			seen[key] = true
		}
		f.Entries = append(f.Entries, e)
	}
	return f, nil
}

// decodeFile reads data as JSON and holds it to the schema.
func decodeFile(data []byte) (any, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("is not UTF-8")
	}
	if bytes.HasPrefix(data, []byte("\ufeff")) {
		return nil, errors.New("starts with a byte order mark, which JSON does not have")
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("is not JSON: %s", driver.EscapeOutside(err.Error()))
	}
	if top, ok := v.(map[string]any); ok {
		if n, ok := top["registry_version"].(json.Number); ok && !isFileVersion(n) {
			return nil, fmt.Errorf("has registry_version %.20s, and this warden "+
				"reads %d: a newer warden may read it", n, fileVersion)
		}
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(fileSchema))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("driver.json", doc); err != nil {
		return nil, err
	}
	sch, err := c.Compile("driver.json")
	if err != nil {
		return nil, err
	}
	if err := sch.Validate(v); err != nil {
		return nil, fmt.Errorf("is not a driver's file of a registry: %s",
			firstReason(err))
	}
	return v, nil
}

// isFileVersion takes 1.0 and 1e0 as well: to JSON Schema, and so to the
// specification, they are the integer 1.
func isFileVersion(n json.Number) bool {
	f, err := n.Float64()
	return err == nil && f == fileVersion
}

// maxReason is the most of a schema's reason that is shown: it can repeat a
// value of the file, of any length.
const maxReason = 300

// firstReason is the first thing the schema found wrong, on one line: where it
// is in the file, and what is wrong there.
func firstReason(err error) string {
	var ve *jsonschema.ValidationError
	if errors.As(err, &ve) {
		for len(ve.Causes) > 0 {
			ve = ve.Causes[0]
		}
		err = ve
	}
	s := err.Error()
	if _, after, ok := strings.Cut(s, "\n- "); ok {
		s = after
	}
	if s = driver.EscapeOutside(s); len(s) > maxReason {
		s = strings.ToValidUTF8(s[:maxReason], "") + "..."
	}
	return s
}

// newEntry takes from m, an entry the schema has passed, the members warden
// reads. relay is held to its form by the schema and is not used.
func newEntry(m map[string]any) Entry {
	e := Entry{Statement: drivercmd.Statement{Name: member[string](m, "name"),
		Version: member[string](m, "version"), Host: member[string](m, "host"),
		Guests: strs(m, "guests")},
		Location: member[string](m, "location"), Yanked: member[string](m, "yanked")}
	for _, n := range member[[]any](m, "spec_version") {
		e.SpecVersion = append(e.SpecVersion, integer(n))
	}
	if x, ok := m["external"].(map[string]any); ok {
		e.External = &drivercmd.External{
			Executables:  strs(x, "executables"),
			Services:     strs(x, "services"),
			Instructions: member[string](x, "instructions"),
		}
	}
	return e
}

// check holds e to what the schema cannot say.
func (e Entry) check(name string) error {
	if e.Name != name {
		return fmt.Errorf("its name is %q", e.Name)
	}
	if !ValidVersion(e.Version) {
		return errors.New("its version is not a semantic version")
	}
	if e.External != nil && e.External.Instructions != "" {
		if u, err := url.Parse(e.External.Instructions); err != nil || u.Host == "" {
			return errors.New("its external.instructions is not an https URL")
		}
	}
	return checkLocation(e.Location)
}

// checkLocation refuses a location of none of the three forms of REG-23, and a
// fragment that is not a SHA-256 digest: one of an algorithm this package does
// not know must not be passed over (REG-26). The error does not repeat the
// location, which can hold a password in a form that nothing removes reliably;
// parseFile names the entry.
func checkLocation(location string) error {
	ref, fragment, has := strings.Cut(location, "#")
	if has && !digestForm.MatchString("#"+fragment) {
		return errors.New("its location has a fragment that is not sha256: and 64 " +
			"lowercase hexadecimal digits")
	}
	if absolutePath(ref) {
		return nil
	}
	u, err := url.Parse(ref)
	switch {
	case err != nil:
	case u.Scheme == "https" && u.Hostname() != "":
		return nil
	case u.Scheme == "" && u.Host == "" && u.Path != "" && !strings.HasPrefix(ref, "//"):
		return nil
	}
	return errors.New("its location is not an https URL, an absolute path or a " +
		"relative reference")
}

// member is the member of o with exactly this name.
func member[T any](o map[string]any, name string) T {
	v, _ := o[name].(T)
	return v
}

func strs(o map[string]any, name string) []string {
	var out []string
	for _, v := range member[[]any](o, name) {
		s, _ := v.(string)
		out = append(out, s)
	}
	return out
}

// integer is a whole number of the file. One too large for an int, which no
// version warden knows is, becomes the largest there is.
func integer(v any) int {
	n, _ := v.(json.Number)
	f, _ := n.Float64()
	return int(min(f, math.MaxInt32))
}
