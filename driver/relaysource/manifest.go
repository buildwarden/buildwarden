package relaysource

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// manifestName is the file every release publishes at its base (FORM-1).
const manifestName = "relay-release.json"

// maxManifest is the longest manifest that is read. A release's is a few
// kilobytes; the limit is there so that a source that answers with something
// else does not fill the memory.
const maxManifest = 1 << 20

// manifestSchema is a copy of the schema of the release of seam 8 that
// tools/conformance/relay-release-forms/go.mod pins. make pin-specs writes it.
//
//go:embed v1.manifest.schema.json
var manifestSchema []byte

// manifest is what the kit reads of a relay-release.json.
type manifest struct {
	version  string
	binaries []manifestBinary
	shapes   []manifestShape
}

type manifestBinary struct {
	os, arch string
	memory   manifestMemory
	file     manifestFile
}

type manifestShape struct {
	shape, arch string
	memory      manifestMemory
	files       map[RelayRole]manifestFile
	image       string
}

type manifestFile struct {
	name   string
	size   int64
	sha256 string
}

func (f manifestFile) relayFile() RelayFile {
	return RelayFile{Name: f.name, Size: f.size, Stated: f.sha256}
}

// parseManifest reads a manifest and holds it to seam 8's form: UTF-8, its
// schema, and no platform given twice, which the schema cannot say (FORM-3,
// FORM-6). A shape or a role it does not know is no reason to refuse it.
//
// The manifest is read once: what the schema judged is what is used, taken by
// each member's exact name. encoding/json is not asked to fill a struct with
// it, since that matches a name in any letter case and so can take a member
// that the schema passed over as unknown.
func parseManifest(data []byte) (*manifest, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("is not UTF-8")
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("is not JSON: %w", err)
	}
	if err := uniqueMembers(data); err != nil {
		return nil, err
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(manifestSchema))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(manifestName, doc); err != nil {
		return nil, err
	}
	sch, err := c.Compile(manifestName)
	if err != nil {
		return nil, err
	}
	if err := sch.Validate(v); err != nil {
		return nil, fmt.Errorf("is not a relay release's manifest, version 1: %w", err)
	}
	m, err := newManifest(v)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, b := range m.binaries {
		p := b.os + "/" + b.arch
		if seen[p] {
			return nil, fmt.Errorf("gives two binaries for %s", p)
		}
		seen[p] = true
	}
	return m, nil
}

// uniqueMembers refuses JSON in which an object has a member twice, or two
// whose names differ only in letter case. Readers differ in which of two they
// take, so the one that is judged could be another than the one that is used.
// data has been read as one JSON value before.
func uniqueMembers(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	return uniqueIn(d)
}

// uniqueIn is uniqueMembers of the next value of d.
func uniqueIn(d *json.Decoder) error {
	tok, err := d.Token()
	if err != nil {
		return err
	}
	open, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	seen := map[string]string{}
	for d.More() {
		if open == '{' {
			key, err := d.Token()
			if err != nil {
				return err
			}
			name, _ := key.(string)
			first, twice := seen[foldCase(name)]
			if twice {
				return fmt.Errorf("gives an object's member %q twice, the second "+
					"time as %q", first, name)
			}
			seen[foldCase(name)] = name
		}
		if err := uniqueIn(d); err != nil {
			return err
		}
	}
	_, err = d.Token() // the end of the object or the array
	return err
}

// foldCase is the same for two names exactly when strings.EqualFold, and so
// encoding/json, takes one for the other.
func foldCase(name string) string {
	return strings.Map(func(r rune) rune {
		least := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			least = min(least, next)
		}
		return least
	}, name)
}

// newManifest takes from v, a manifest its schema has passed, the members the
// kit reads. The schema has held each to its type, and one that is absent is
// the zero value.
func newManifest(v any) (*manifest, error) {
	top, _ := v.(map[string]any)
	m := &manifest{version: member[string](top, "version")}
	for _, e := range member[[]any](top, "binaries") {
		b, _ := e.(map[string]any)
		file, err := newManifestFile(b["file"])
		if err != nil {
			return nil, err
		}
		m.binaries = append(m.binaries, manifestBinary{os: member[string](b, "os"),
			arch: member[string](b, "arch"), memory: newManifestMemory(b),
			file: file})
	}
	for _, e := range member[[]any](top, "shapes") {
		s, _ := e.(map[string]any)
		files := map[RelayRole]manifestFile{}
		for role, f := range member[map[string]any](s, "files") {
			file, err := newManifestFile(f)
			if err != nil {
				return nil, err
			}
			files[RelayRole(role)] = file
		}
		m.shapes = append(m.shapes, manifestShape{shape: member[string](s, "shape"),
			arch: member[string](s, "arch"), memory: newManifestMemory(s),
			files: files, image: member[string](s, "image")})
	}
	return m, nil
}

// manifestMemory is an entry's memory_mib as the manifest gives it. It is kept
// unread: a shape's is its own document's member, so the kit's schema does not
// hold it to a form, and a malformed one is no reason to refuse a release
// that runs another entry (FORM-16).
type manifestMemory struct {
	given bool
	value any
}

func newManifestMemory(entry map[string]any) manifestMemory {
	v, ok := entry["memory_mib"]
	return manifestMemory{given: ok, value: v}
}

// mebibytes reads m, 0 for one that is not given. The number is JSON's, whose
// whole numbers include 512.0 and 5.12e2, as the schema's do.
func (m manifestMemory) mebibytes(entry string) (int, error) {
	if !m.given {
		return 0, nil
	}
	n, _ := m.value.(json.Number)
	f, err := n.Float64()
	switch {
	case err == nil && f >= 1 && f == math.Trunc(f) && f <= math.MaxInt32:
		return int(f), nil
	case n != "" && f > math.MaxInt32: // 1e999 too, which is +Inf and an error
		return 0, fmt.Errorf("gives %s a memory_mib that cannot be read: %s", entry, n)
	}
	return 0, fmt.Errorf("gives %s a memory_mib that is not a whole number of at "+
		"least 1", entry)
}

func newManifestFile(v any) (manifestFile, error) {
	f, _ := v.(map[string]any)
	name, number := member[string](f, "name"), member[json.Number](f, "size")
	size, err := number.Int64()
	if err != nil { // a whole number to the schema, as 1e30 is, and too long
		return manifestFile{}, fmt.Errorf("gives %q a size that cannot be read: %s",
			name, number)
	}
	return manifestFile{name: name, size: size, sha256: member[string](f, "sha256")}, nil
}

// member is the member of o with exactly this name.
func member[T any](o map[string]any, name string) T {
	v, _ := o[name].(T)
	return v
}

// manifestRelease is the Release a manifest describes.
type manifestRelease struct {
	source   string
	digest   string
	manifest *manifest
}

func (r *manifestRelease) Source() string          { return r.source }
func (r *manifestRelease) SingleBinary() bool      { return false }
func (r *manifestRelease) Digest() (string, error) { return r.digest, nil }

// shape is the shape's entry for arch. An entry that gives no platform is for
// the one its own document states (FORM-14), which the kit does not know, so
// it is not available here.
func (r *manifestRelease) shape(s Shape, arch string) (manifestShape, bool) {
	for _, e := range r.manifest.shapes {
		if e.shape == string(s) && e.arch == arch {
			return e, true
		}
	}
	return manifestShape{}, false
}

func (r *manifestRelease) binary(goos, goarch string) (manifestBinary, bool) {
	for _, b := range r.manifest.binaries {
		if b.os == goos && b.arch == goarch {
			return b, true
		}
	}
	return manifestBinary{}, false
}

func (r *manifestRelease) Shape(s Shape, arch string) (ShapeEntry, bool) {
	e, ok := r.shape(s, arch)
	if !ok {
		return ShapeEntry{}, false
	}
	files := map[RelayRole]RelayFile{}
	for role, f := range e.files {
		files[role] = f.relayFile()
	}
	return ShapeEntry{Files: files, Image: e.image}, true
}

func (r *manifestRelease) Binary(goos, goarch string) (RelayFile, bool) {
	b, ok := r.binary(goos, goarch)
	if !ok {
		return RelayFile{}, false
	}
	return b.file.relayFile(), true
}

// memory is the memory the release states for an entry it carries, as
// relay_shapes lists it, on a machine of the architecture arch; 0 is none.
func (r *manifestRelease) memory(entry, arch string) (int, error) {
	e, err := ParseEntry(entry)
	if err != nil {
		return 0, err
	}
	if e.Binary != nil {
		p := e.Binary.Resolve(arch)
		b, _ := r.binary(p.OS, p.Arch)
		return b.memory.mebibytes(entry)
	}
	s, _ := r.shape(e.Shape, arch)
	return s.memory.mebibytes(entry)
}

func hexSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
