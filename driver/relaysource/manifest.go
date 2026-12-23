package relaysource

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	Version  string `json:"version"`
	Binaries []struct {
		OS   string       `json:"os"`
		Arch string       `json:"arch"`
		File manifestFile `json:"file"`
	} `json:"binaries"`
	Shapes []struct {
		Shape string                     `json:"shape"`
		Arch  string                     `json:"arch"`
		Files map[RelayRole]manifestFile `json:"files"`
		Image string                     `json:"image"`
	} `json:"shapes"`
}

type manifestFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func (f manifestFile) relayFile() RelayFile {
	return RelayFile{Name: f.Name, Size: f.Size, Stated: f.SHA256}
}

// parseManifest reads a manifest and holds it to seam 8's form: UTF-8, its
// schema, and no platform given twice, which the schema cannot say (FORM-3,
// FORM-6). A shape or a role it does not know is no reason to refuse it.
func parseManifest(data []byte) (*manifest, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("is not UTF-8")
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("is not JSON: %w", err)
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
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, b := range m.Binaries {
		p := b.OS + "/" + b.Arch
		if seen[p] {
			return nil, fmt.Errorf("gives two binaries for %s", p)
		}
		seen[p] = true
	}
	return &m, nil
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

// Shape looks for the shape's entry for arch. An entry that gives no
// platform is for the one its own document states (FORM-14), which the kit
// does not know, so it is not available here.
func (r *manifestRelease) Shape(s Shape, arch string) (ShapeEntry, bool) {
	for _, e := range r.manifest.Shapes {
		if e.Shape != string(s) || e.Arch != arch {
			continue
		}
		files := map[RelayRole]RelayFile{}
		for role, f := range e.Files {
			files[role] = f.relayFile()
		}
		return ShapeEntry{Files: files, Image: e.Image}, true
	}
	return ShapeEntry{}, false
}

func (r *manifestRelease) Binary(goos, goarch string) (RelayFile, bool) {
	for _, b := range r.manifest.Binaries {
		if b.OS == goos && b.Arch == goarch {
			return b.File.relayFile(), true
		}
	}
	return RelayFile{}, false
}

func hexSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
