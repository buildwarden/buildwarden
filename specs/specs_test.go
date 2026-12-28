// Package specs_test ties the ledger producer, the specification documents
// under specs/ and the book's mirror of them together (RELAY-05), the book's
// seams page to the pins of the seam specifications under tools/conformance/
// (TEST-05), the driver contract's schema to its document's examples, and the
// three Go copies of that contract's tables to its document. It holds no code
// of its own: specs/ is a documentation tree, and this test only reads it,
// through the exported relay and ledger APIs and, for the tables, the Go
// source that holds them.
package specs_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/buildwarden/buildwarden/ledger"
	"github.com/buildwarden/buildwarden/relay"
)

const draft202012 = "https://json-schema.org/draft/2020-12/schema"

// repo is the repository root as an fs.FS. io/fs paths always use forward
// slashes, so every check below is the same on Windows.
func repo() fs.FS { return lfFS{os.DirFS("..")} }

// lfFS reads every file with CRLF line ends as LF, so that a checkout with
// core.autocrlf on Windows reads the specifications as CI and Git hold them.
type lfFS struct{ fs.FS }

func (f lfFS) ReadFile(name string) ([]byte, error) {
	data, err := fs.ReadFile(f.FS, name)
	return bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")), err
}

// schemaIDs maps each specs/*/v*.schema.json file's $id to the files that
// declare it, after checking that each parses and declares the 2020-12 draft.
func schemaIDs(fsys fs.FS) (map[string][]string, error) {
	files, err := fs.Glob(fsys, "specs/*/v*.schema.json")
	if err != nil {
		return nil, fmt.Errorf("glob schemas: %w", err)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no specs/*/v*.schema.json found")
	}
	ids := map[string][]string{}
	for _, f := range files {
		data, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", f, err)
		}
		var s struct {
			Schema string `json:"$schema"`
			ID     string `json:"$id"`
		}
		if err := json.Unmarshal(data, &s); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if s.Schema != draft202012 {
			return nil, fmt.Errorf("%s: $schema = %q, want %q",
				f, s.Schema, draft202012)
		}
		if s.ID == "" {
			return nil, fmt.Errorf("%s: no $id", f)
		}
		ids[s.ID] = append(ids[s.ID], f)
	}
	return ids, nil
}

// checkSchemas fails when two schema files share an $id.
func checkSchemas(fsys fs.FS) error {
	ids, err := schemaIDs(fsys)
	if err != nil {
		return err
	}
	for id, files := range ids {
		if len(files) > 1 {
			return fmt.Errorf("$id %s declared by %d files: %s",
				id, len(files), strings.Join(files, ", "))
		}
	}
	return nil
}

// checkHeaderURIs fails unless each URI is the $id of exactly one schema file.
func checkHeaderURIs(fsys fs.FS, uris []string) error {
	ids, err := schemaIDs(fsys)
	if err != nil {
		return err
	}
	for _, u := range uris {
		if n := len(ids[u]); n != 1 {
			return fmt.Errorf("header schema %s is the $id of %d files, want 1", u, n)
		}
	}
	return nil
}

// checkBookMirror fails unless every specs/ document has a mirror page under
// docs/book/src/specs/ that includes it, listed in SUMMARY.md.
func checkBookMirror(fsys fs.FS) error {
	docs, err := fs.Glob(fsys, "specs/*/v*.md")
	if err != nil {
		return fmt.Errorf("glob documents: %w", err)
	}
	docs = append(docs, "specs/README.md")
	sort.Strings(docs)
	summary, err := fs.ReadFile(fsys, "docs/book/src/SUMMARY.md")
	if err != nil {
		return fmt.Errorf("read SUMMARY.md: %w", err)
	}
	for _, doc := range docs {
		mirror := path.Join("docs/book/src", doc)
		page, err := fs.ReadFile(fsys, mirror)
		if err != nil {
			return fmt.Errorf("%s has no book mirror page: %w", doc, err)
		}
		// The mirror sits under docs/book/src/, three directories below
		// the root, plus one per segment of the document's own path.
		up := strings.Repeat("../", 3+strings.Count(doc, "/"))
		want := "{{#include " + up + doc + "}}"
		if strings.TrimSpace(string(page)) != want {
			return fmt.Errorf("%s: want exactly %q", mirror, want)
		}
		entry := "(./" + strings.TrimPrefix(mirror, "docs/book/src/") + ")"
		if !bytes.Contains(summary, []byte(entry)) {
			return fmt.Errorf("SUMMARY.md does not list %s", mirror)
		}
	}
	return nil
}

// headerSchemas returns the schemas array of a ledger written by the relay
// with its defaults.
func headerSchemas(t *testing.T) []string {
	t.Helper()
	var buf bytes.Buffer
	l, err := relay.NewLedger(relay.LedgerConfig{Writer: &buf})
	if err != nil {
		t.Fatalf("NewLedger: %v", err)
	}
	l.Finish()
	h, _, err := ledger.ReadHeader(buf.Bytes())
	if err != nil {
		t.Fatalf("ReadHeader: %v", err)
	}
	if len(h.Meta.Schemas) == 0 {
		t.Fatal("relay header lists no schemas")
	}
	return h.Meta.Schemas
}

// draftMark opens a working draft's status block (specs/README.md).
const draftMark = "> **Working draft, unreleased.**"

// draftListed is how the index names a working draft.
const draftListed = "(working draft, unreleased)"

// checkDrafts fails a specs/ document that opens with a working draft's
// status block when the index does not list it as unreleased, or when base,
// the branch a pull request targets or a push is to, is main: a draft
// reaches main only finalized, when the program lands (RELAY-05).
func checkDrafts(fsys fs.FS, base string) error {
	docs, err := fs.Glob(fsys, "specs/*/v*.md")
	if err != nil {
		return fmt.Errorf("glob documents: %w", err)
	}
	index, err := fs.ReadFile(fsys, "specs/README.md")
	if err != nil {
		return fmt.Errorf("read the index: %w", err)
	}
	for _, doc := range docs {
		data, err := fs.ReadFile(fsys, doc)
		if err != nil {
			return fmt.Errorf("read %s: %w", doc, err)
		}
		if !bytes.Contains(data, []byte(draftMark)) {
			continue
		}
		if base == "main" {
			return fmt.Errorf("%s is a working draft: it reaches main only "+
				"finalized, when the program lands", doc)
		}
		link := "(" + strings.TrimPrefix(doc, "specs/") + ")"
		listed := false
		for _, line := range strings.Split(string(index), "\n") {
			if strings.Contains(line, link) && strings.Contains(line, draftListed) {
				listed = true
			}
		}
		if !listed {
			return fmt.Errorf("specs/README.md does not list %s as %s", doc,
				draftListed)
		}
	}
	return nil
}

// ciBase is the branch CI checks against: a pull request's base, or the
// branch a push is to; empty outside CI.
func ciBase() string {
	if b := os.Getenv("GITHUB_BASE_REF"); b != "" {
		return b
	}
	return os.Getenv("GITHUB_REF_NAME")
}

// TestDrafts: a working draft is listed as unreleased and kept off main.
func TestDrafts(t *testing.T) {
	const draftDoc = "specs/build-ledger/v2.md"
	draft := file("# Ledger wire format, v2\n\n" + draftMark + " Not a released version " +
		"of the ledger format.\n")
	listed := file("# index\n\n- [Ledger wire format, v2 (working draft, unreleased)]" +
		"(build-ledger/v2.md)\n")
	for _, tc := range []struct {
		name, base string
		index      *fstest.MapFile
		ok         bool
	}{
		{"listed, to the program trunk", "program/componentization", listed, true},
		{"listed, no CI", "", listed, true},
		{"to main", "main", listed, false},
		{"not listed", "program/componentization", file("# index\n"), false},
	} {
		m := fixture()
		m[draftDoc], m["specs/README.md"] = draft, tc.index
		if err := checkDrafts(m, tc.base); (err == nil) != tc.ok {
			t.Errorf("%s: checkDrafts = %v, want ok %v", tc.name, err, tc.ok)
		}
	}
	if err := checkDrafts(fixture(), "main"); err != nil {
		t.Errorf("no draft, on main: %v", err)
	}
	t.Setenv("GITHUB_BASE_REF", "")
	t.Setenv("GITHUB_REF_NAME", "main")
	if got := ciBase(); got != "main" {
		t.Errorf("a push to main: ciBase = %q", got)
	}
	t.Setenv("GITHUB_BASE_REF", "program/componentization")
	if got := ciBase(); got != "program/componentization" {
		t.Errorf("a pull request: ciBase = %q", got)
	}
}

func TestRepoSpecs(t *testing.T) {
	if err := checkDrafts(repo(), ciBase()); err != nil {
		t.Error(err)
	}
	if err := checkHeaderURIs(repo(), headerSchemas(t)); err != nil {
		t.Error(err)
	}
	if err := checkSchemas(repo()); err != nil {
		t.Error(err)
	}
	if err := checkBookMirror(repo()); err != nil {
		t.Error(err)
	}
}

// file returns an in-memory file holding text.
func file(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }

func schemaFile(id string) *fstest.MapFile {
	return file(`{"$schema": "` + draft202012 + `", "$id": "` + id + `"}`)
}

const (
	schemaA  = "specs/metadata-a/v1.schema.json"
	mirrorA  = "docs/book/src/specs/metadata-a/v1.md"
	summary  = "docs/book/src/SUMMARY.md"
	includeA = "{{#include ../../../../../specs/metadata-a/v1.md}}\n"

	includeIndex = "{{#include ../../../../specs/README.md}}\n"
)

// fixture is a minimal well-formed tree: one schema with its document, the
// index, their mirror pages and a SUMMARY.md listing both.
func fixture() fstest.MapFS {
	return fstest.MapFS{
		"specs/README.md":               file("# index\n"),
		"specs/metadata-a/v1.md":        file("# a\n"),
		schemaA:                         schemaFile("urn:a"),
		"docs/book/src/specs/README.md": file(includeIndex),
		mirrorA:                         file(includeA),
		summary: file("- [S](./specs/README.md)\n" +
			"  - [a](./specs/metadata-a/v1.md)\n"),
	}
}

func TestChecks(t *testing.T) {
	tests := []struct {
		name   string
		edit   func(fstest.MapFS)
		uris   []string
		wantOK bool
	}{
		{name: "clean", wantOK: true},
		{name: "header URI with no file", uris: []string{"urn:missing"}},
		{
			name: "duplicate $id",
			edit: func(m fstest.MapFS) {
				m["specs/metadata-b/v1.schema.json"] = schemaFile("urn:a")
			},
		},
		{
			name: "wrong $schema",
			edit: func(m fstest.MapFS) { m[schemaA] = file(`{"$id": "urn:a"}`) },
		},
		{
			name: "schema is not JSON",
			edit: func(m fstest.MapFS) { m[schemaA] = file(`{`) },
		},
		{
			name: "missing mirror page",
			edit: func(m fstest.MapFS) { delete(m, mirrorA) },
		},
		{
			name: "mirror includes the wrong path",
			edit: func(m fstest.MapFS) {
				m[mirrorA] = file(strings.Replace(includeA, "../", "", 1))
			},
		},
		{
			name: "mirror not in SUMMARY.md",
			edit: func(m fstest.MapFS) {
				m[summary] = file("- [S](./specs/README.md)\n")
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := fixture()
			if tt.edit != nil {
				tt.edit(m)
			}
			uris := append([]string{"urn:a"}, tt.uris...)
			var errs []error
			for _, err := range []error{
				checkHeaderURIs(m, uris), checkSchemas(m), checkBookMirror(m),
			} {
				if err != nil {
					errs = append(errs, err)
				}
			}
			if tt.wantOK && len(errs) > 0 {
				t.Fatalf("want clean, got %v", errs)
			}
			if !tt.wantOK && len(errs) == 0 {
				t.Fatal("want a failure, got none")
			}
		})
	}
}

// The seam specifications this repository pins, each in its own module
// tools/conformance/<directory>/go.mod, and the book page that links them.
const (
	specsRepo = "github.com/buildwarden/buildwarden-specs"
	seamsPage = "docs/book/src/concepts/seams.md"
)

var seamSpecs = []string{
	"bootstrap-config", "collector-inputs", "collector-outputs",
	"driver-registry", "executor-initialize", "relay-claim", "relay-guest-api",
	"relay-release-forms",
}

var (
	// pseudoRev captures the commit a pseudo-version names.
	pseudoRev = regexp.MustCompile(`[0-9]{14}-([0-9a-f]{12})$`)
	// specsLink captures the path after blob/ or tree/ of a link into the
	// specs repository: <ref>/<directory>/<one segment>.
	specsLink = regexp.MustCompile(
		`https://github\.com/buildwarden/buildwarden-specs/(?:blob|tree)/([^)\s]+)\)`)
	// pinCell captures a row's pin, shown as `<directory>@<version>`.
	pinCell = regexp.MustCompile("`([a-z-]+)@([^`]+)`")
)

// seamRef is the ref the seams page links a specification at, for the version
// its module pins: the tag <directory>/<version> for a release, and the
// twelve-digit commit of a pseudo-version. tools/conformance/pin-specs.sh
// writes the page with the same form.
func seamRef(dir, version string) string {
	if m := pseudoRev.FindStringSubmatch(version); m != nil {
		return m[1]
	}
	return dir + "/" + version
}

// pinnedVersion returns the version tools/conformance/<dir>/go.mod requires
// the specification's module at, in the one-line or the block form.
func pinnedVersion(fsys fs.FS, dir string) (string, error) {
	file := "tools/conformance/" + dir + "/go.mod"
	data, err := fs.ReadFile(fsys, file)
	if err != nil {
		return "", fmt.Errorf("read pin module: %w", err)
	}
	mod := specsRepo + "/" + dir
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) > 0 && f[0] == "require" {
			f = f[1:]
		}
		if len(f) >= 2 && f[0] == mod {
			return f[1], nil
		}
	}
	return "", fmt.Errorf("%s does not require %s", file, mod)
}

// checkSeamRefs fails unless the seams page shows each specification's pin as
// its module states it, and every link into the specs repository names a
// specification at the ref of that pin.
func checkSeamRefs(fsys fs.FS) error {
	page, err := fs.ReadFile(fsys, seamsPage)
	if err != nil {
		return fmt.Errorf("read seams page: %w", err)
	}
	pins := map[string]string{}
	for _, dir := range seamSpecs {
		if pins[dir], err = pinnedVersion(fsys, dir); err != nil {
			return err
		}
	}
	shown := map[string]bool{}
	for _, m := range pinCell.FindAllStringSubmatch(string(page), -1) {
		dir, version := m[1], m[2]
		want, ok := pins[dir]
		if !ok {
			continue
		}
		if shown[dir] {
			return fmt.Errorf("%s shows the pin of %s twice", seamsPage, dir)
		}
		shown[dir] = true
		if version != want {
			return fmt.Errorf("%s shows %s@%s; its module pins %s",
				seamsPage, dir, version, want)
		}
	}
	linked := map[string]bool{}
	for _, m := range specsLink.FindAllStringSubmatch(string(page), -1) {
		parts := strings.Split(m[1], "/")
		if len(parts) < 3 {
			return fmt.Errorf("%s: link %s names no specification", seamsPage, m[0])
		}
		dir := parts[len(parts)-2]
		ref := strings.Join(parts[:len(parts)-2], "/")
		want, ok := pins[dir]
		if !ok {
			return fmt.Errorf("%s: link %s is to %s, which is not pinned",
				seamsPage, m[0], dir)
		}
		if ref != seamRef(dir, want) {
			return fmt.Errorf("%s: link %s is at %s; %s is pinned at %s",
				seamsPage, m[0], ref, dir, seamRef(dir, want))
		}
		linked[parts[len(parts)-1]+" "+dir] = true
	}
	for _, dir := range seamSpecs {
		if !shown[dir] {
			return fmt.Errorf("%s does not show the pin of %s", seamsPage, dir)
		}
		if !linked["v1.md "+dir] {
			return fmt.Errorf("%s does not link %s/v1.md", seamsPage, dir)
		}
	}
	return nil
}

func TestSeamRefs(t *testing.T) {
	if err := checkSeamRefs(repo()); err != nil {
		t.Error(err)
	}
}

const (
	specsURL   = "https://" + specsRepo
	releasePin = "v0.1.0"
	commitPin  = "v0.0.0-20261116000050-bc03f6fdc96e"
)

// atTag and atCommit give the ref a fixture's page links a directory at.
func atTag(dir string) string { return dir + "/v0.1.0" }
func atCommit(string) string  { return "bc03f6fdc96e" }

// seamFixture is a tree whose eight pin modules each pin version, in the block
// form go mod tidy writes, and whose seams page shows each pin and links each
// specification at ref(directory).
func seamFixture(version string, ref func(string) string) fstest.MapFS {
	m := fstest.MapFS{}
	var page strings.Builder
	page.WriteString("| Specification | Pinned at |\n|---|---|\n")
	for _, dir := range seamSpecs {
		m["tools/conformance/"+dir+"/go.mod"] = file("module x/" + dir +
			"\n\ngo 1.26.3\n\nrequire (\n" +
			"\t" + specsRepo + "/conformance v0.1.0 // indirect\n" +
			"\t" + specsRepo + "/" + dir + " " + version + " // indirect\n)\n")
		fmt.Fprintf(&page,
			"| [%s](%s/blob/%s/%s/v1.md) ([cases](%s/tree/%s/%s/cases)) | `%s@%s` |\n",
			dir, specsURL, ref(dir), dir, specsURL, ref(dir), dir, dir, version)
	}
	m[seamsPage] = file(page.String())
	return m
}

// oneLine is relay-claim's pin module with its requirement in the one-line
// form, at version.
func oneLine(version string) string {
	return "module x\n\nrequire " + specsRepo + "/relay-claim " + version + "\n"
}

func TestSeamRefChecks(t *testing.T) {
	rc := "tools/conformance/relay-claim/go.mod"
	tests := []struct {
		name   string
		fsys   fstest.MapFS
		edit   func(fstest.MapFS)
		wantOK bool
	}{
		{name: "release", fsys: seamFixture(releasePin, atTag), wantOK: true},
		{name: "commit", fsys: seamFixture(commitPin, atCommit), wantOK: true},
		{
			name: "one-line require",
			fsys: seamFixture(releasePin, atTag),
			edit: func(m fstest.MapFS) {
				m[rc] = file(oneLine("v0.1.0"))
			},
			wantOK: true,
		},
		{name: "commit pinned, page at a tag", fsys: seamFixture(commitPin, atTag)},
		{name: "release pinned, page at a commit",
			fsys: seamFixture(releasePin, atCommit)},
		{
			name: "module moved without the page",
			fsys: seamFixture(releasePin, atTag),
			edit: func(m fstest.MapFS) {
				m[rc] = file(oneLine("v0.2.0"))
			},
		},
		{
			name: "pin module missing",
			fsys: seamFixture(releasePin, atTag),
			edit: func(m fstest.MapFS) { delete(m, rc) },
		},
		{
			name: "pin not shown",
			fsys: seamFixture(releasePin, atTag),
			edit: func(m fstest.MapFS) {
				m[seamsPage] = file(strings.ReplaceAll(string(m[seamsPage].Data),
					"`relay-claim@v0.1.0`", "v0.1.0"))
			},
		},
		{
			name: "link to a directory that is not pinned",
			fsys: seamFixture(releasePin, atTag),
			edit: func(m fstest.MapFS) {
				m[seamsPage] = file(string(m[seamsPage].Data) +
					"[x](" + specsURL + "/blob/x/v1/build-ledger/v1.md)\n")
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := tt.fsys
			if tt.edit != nil {
				tt.edit(m)
			}
			err := checkSeamRefs(m)
			if tt.wantOK && err != nil {
				t.Fatalf("want clean, got %v", err)
			}
			if !tt.wantOK && err == nil {
				t.Fatal("want a failure, got none")
			}
		})
	}
}

// The driver contract (seam 9) is specified here, in specs/driver-contract/,
// until it moves to the specifications repository. Its document's JSON
// examples are each a code block whose info string names the definition of
// v1.schema.json the example is an instance of.
const (
	driverContractDoc    = "specs/driver-contract/v1.md"
	driverContractSchema = "specs/driver-contract/v1.schema.json"
)

// driverContractDefs are the definitions every one of which the document
// shows an example of: describe, each message, each request, each result and
// the error object.
var driverContractDefs = []string{
	"describe", "describe-flag", "describe-key",
	"start", "relay-started", "claimed", "environment-started", "exited", "stop",
	"stopped", "failed",
	"reap", "doctor", "setup", "image-prepare", "image-list", "image-verify",
	"clean", "attach", "ext",
	"reap-result", "doctor-result", "setup-result", "image-prepare-result",
	"image-list-result", "image-verify-result", "clean-result", "attach-result",
	"error",
}

// example is one JSON code block of a document: the definition its info
// string names, its text and the line it starts on.
type example struct {
	def, text string
	line      int
}

// jsonExamples returns the document's fenced code blocks whose info string
// starts with "json", and fails for one that names no definition.
func jsonExamples(doc string) ([]example, error) {
	var out []example
	var cur *example
	var body strings.Builder
	for i, line := range strings.Split(doc, "\n") {
		switch {
		case cur == nil && strings.HasPrefix(line, "```json"):
			def := strings.TrimSpace(strings.TrimPrefix(line, "```json"))
			if def == "" {
				return nil, fmt.Errorf("line %d: an example names no definition",
					i+1)
			}
			cur = &example{def: def, line: i + 1}
			body.Reset()
		case cur != nil && strings.HasPrefix(line, "```"):
			cur.text = body.String()
			out = append(out, *cur)
			cur = nil
		case cur != nil:
			body.WriteString(line + "\n")
		}
	}
	if cur != nil {
		return nil, fmt.Errorf("line %d: an example is not closed", cur.line)
	}
	return out, nil
}

// driverContractCompiler loads the contract's schema from fsys.
func driverContractCompiler(fsys fs.FS) (*jsonschema.Compiler, string, error) {
	data, err := fs.ReadFile(fsys, driverContractSchema)
	if err != nil {
		return nil, "", err
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", driverContractSchema, err)
	}
	m, ok := doc.(map[string]any)
	if !ok {
		return nil, "", fmt.Errorf("%s is not an object", driverContractSchema)
	}
	id, _ := m["$id"].(string)
	c := jsonschema.NewCompiler()
	if err := c.AddResource(id, doc); err != nil {
		return nil, "", err
	}
	return c, id, nil
}

// checkDriverContractExamples validates every example of the document
// against the definition it names, and fails when a definition of
// driverContractDefs has no example.
func checkDriverContractExamples(fsys fs.FS) error {
	doc, err := fs.ReadFile(fsys, driverContractDoc)
	if err != nil {
		return err
	}
	exs, err := jsonExamples(string(doc))
	if err != nil {
		return fmt.Errorf("%s: %w", driverContractDoc, err)
	}
	c, id, err := driverContractCompiler(fsys)
	if err != nil {
		return err
	}
	if _, err := c.Compile(id); err != nil {
		return fmt.Errorf("%s: %w", driverContractSchema, err)
	}
	shown := map[string]bool{}
	for _, ex := range exs {
		sch, err := c.Compile(id + "#/$defs/" + ex.def)
		if err != nil {
			return fmt.Errorf("%s:%d: definition %q: %w", driverContractDoc, ex.line,
				ex.def, err)
		}
		v, err := jsonschema.UnmarshalJSON(strings.NewReader(ex.text))
		if err != nil {
			return fmt.Errorf("%s:%d: not JSON: %w", driverContractDoc, ex.line, err)
		}
		if err := sch.Validate(v); err != nil {
			return fmt.Errorf("%s:%d: not a valid %s: %w", driverContractDoc, ex.line,
				ex.def, err)
		}
		shown[ex.def] = true
	}
	for _, def := range driverContractDefs {
		if !shown[def] {
			return fmt.Errorf("%s shows no example of %s", driverContractDoc, def)
		}
	}
	return nil
}

func TestDriverContractExamples(t *testing.T) {
	if err := checkDriverContractExamples(repo()); err != nil {
		t.Error(err)
	}
}

// The schema refuses what the document says is not valid, so that its
// examples' passing means something.
func TestDriverContractSchemaRefuses(t *testing.T) {
	c, id, err := driverContractCompiler(repo())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ def, doc string }{
		{"describe", describeWith(`["run", "reap"]`, `["run"]`)},
		{"describe", describeWith(`"name": "x"`, `"name": "Bad-Name"`)},
		// The statement's fields: each required one missing (contract is
		// spec_version's old name), and each of another form.
		{"describe", describeWith(`"spec_version"`, `"contract"`)},
		{"describe", describeWith(`"host": "linux/amd64",`, ``)},
		{"describe", describeWith(`"guests": ["vm:linux/amd64"],`, ``)},
		{"describe", describeWith(`"spec_version": [1]`, `"spec_version": []`)},
		{"describe", describeWith(`"spec_version": [1]`, `"spec_version": [1, 1]`)},
		{"describe", describeWith(`"host": "linux/amd64"`, `"host": "linux"`)},
		{"describe", describeWith(`["vm:linux/amd64"]`, `[]`)},
		{"describe", describeWith(`["vm:linux/amd64"]`, `["linux/amd64"]`)},
		{"describe", describeWith(`["vm:linux/amd64"]`, `["vm:linux"]`)},
		{"describe", describeWith(`["vm:linux/amd64"]`,
			`["vm:linux/amd64", "vm:linux/amd64"]`)},
		{"describe", describeWith(`["finch"]`, `["/usr/bin/finch"]`)},
		{"describe", describeWith(`["finch"]`, `["finch", "finch"]`)},
		{"describe", describeWith(`["Svc"]`, `["A Service"]`)},
		{"describe", describeWith(`https://example.com`, `http://example.com`)},
		{"describe-flag", `{"name": "x", "value": true, "commands": ["image-list"],
		  "usage": "u"}`},
		{"describe-key", `{"key": "vm.network", "type": "string", "commands": ["run"],
		  "usage": "u"}`},
		{"describe-key", `{"key": "driver.x.k", "type": "duration", "commands": ["run"],
		  "usage": "u"}`},
		{"start", `{"type": "start", "contract": 1, "mode": "build", "guest_os": "linux",
		  "context_dir": "/c"}`},
		{"start", `{"type": "start", "contract": 1, "mode": "build", "guest_os": "linux",
		  "context_dir": "/c", "probe": true, "claim_token": "t"}`},
		{"start", `{"type": "start", "contract": 1, "mode": "build", "guest_os": "linux",
		  "context_dir": "/c", "probe": true, "collector": {}}`},
		{"start", startWithToken("ABC", hexToken)},
		// The claim token's form (DRV-85): the suite's old 16 characters,
		// upper-case hex, and one digit short and over.
		{"start", startWithToken("k3v9x2ab", "a1b2c3d4e5f6g7h8")},
		{"start", startWithToken("k3v9x2ab", strings.ToUpper(hexToken))},
		{"start", startWithToken("k3v9x2ab", hexToken[1:])},
		{"start", startWithToken("k3v9x2ab", hexToken+"0")},
		{"relay-started", `{"type": "relay-started", "guest_os": "linux",
		  "claim": {"network": "unix", "address": "/s"}}`},
		// The images by name (DRV-87): an empty list, a name that is a path, a
		// name with no os; and what only a probe, or a request for a build, has
		// (DRV-91, DRV-90).
		{"describe", describeWithImages(`[]`)},
		{"describe", describeWithImages(`[{"name": "./x:1", "os": "linux"}]`)},
		{"describe", describeWithImages(`[{"name": "X:1", "os": "linux"}]`)},
		{"describe", describeWithImages(`[{"name": "x:1"}]`)},
		{"start", strings.Replace(startWithToken("k3v9x2ab", hexToken), `"mode"`,
			`"image_pending": true, "mode"`, 1)},
		{"start", `{"type": "start", "contract": 1, "mode": "build", "guest_os": "linux",
		  "context_dir": "/c", "probe": true, "image": "/i", "image_pending": true}`},
		{"start", `{"type": "start", "contract": 1, "mode": "build", "guest_os": "linux",
		  "context_dir": "/c", "probe": true, "image_pending": false}`},
		{"image-prepare", `{"contract": 1, "os": "linux", "update": true}`},
		{"image-prepare", `{"contract": 1, "os": "linux", "for_build": false,
		  "update": true}`},
		{"stop", `{"type": "stop", "reason": "bored"}`},
		{"failed", `{"type": "failed"}`},
		{"error", `{"code": "oops", "msg": "m"}`},
		{"start", `{"type": "start", "contract": 1, "mode": "build", "guest_os": "linux",
		  "context_dir": "/c", "probe": true, "args": ["-x"]}`},
		{"clean", `{"contract": 1}`},
	} {
		sch, err := c.Compile(id + "#/$defs/" + tc.def)
		if err != nil {
			t.Fatal(err)
		}
		v, err := jsonschema.UnmarshalJSON(strings.NewReader(tc.doc))
		if err != nil {
			t.Fatalf("%s: %v", tc.doc, err)
		}
		if sch.Validate(v) == nil {
			t.Errorf("%s accepted %s", tc.def, tc.doc)
		}
	}
}

// describeWith is a valid describe with old replaced by with.
func describeWith(old, with string) string {
	const valid = `{"spec_version": [1], "name": "x", "version": "1",
	  "host": "linux/amd64", "guests": ["vm:linux/amd64"],
	  "external": {"executables": ["finch"], "services": ["Svc"],
	    "instructions": "https://example.com/get"},
	  "commands": ["run", "reap"], "capabilities": {"shell": false, "keep": "none",
	  "exited": false}}`
	if !strings.Contains(valid, old) {
		panic("the valid describe has no " + old)
	}
	return strings.Replace(valid, old, with, 1)
}

// describeWithImages is a valid describe but for what images makes it.
func describeWithImages(images string) string {
	return describeWith(`"exited": false`, `"exited": false, "image_os": ["linux"],
	  "images": `+images)
}

// hexToken is a claim token of the form DRV-85 gives.
const hexToken = "9f2c4e7a1b3d5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8"

// startWithToken is a start message for a build, valid but for what its build
// ID and claim token make it.
func startWithToken(id, token string) string {
	return fmt.Sprintf(`{"type": "start", "contract": 1, "build_id": %q, "mode": "build",
	  "claim_token": %q, "guest_os": "linux", "context_dir": "/c",
	  "build_script": "/s", "diagnostics_dir": "/o", "state_file": "/f"}`, id, token)
}

// The start and the describe the refusals above alter are valid as they are,
// so each is refused for what was altered alone.
func TestDriverContractSchemaAccepts(t *testing.T) {
	c, id, err := driverContractCompiler(repo())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ def, doc string }{
		{"start", startWithToken("k3v9x2ab", hexToken)},
		{"describe", describeWith("", "")},
		// A capability of an earlier text, which a driver's binary still prints
		// (DRV-20).
		{"describe", describeWith(`"exited": false`,
			`"exited": false, "containerfile": "translate"`)},
		{"describe", describeWithImages(`[{"name": "x:1.0_a-b", "os": "linux"},
		  {"name": "y", "os": "linux", "default": true}]`)},
		{"start", `{"type": "start", "contract": 1, "mode": "build", "guest_os": "linux",
		  "context_dir": "/c", "probe": true, "image": "", "image_pending": true}`},
		{"image-prepare", `{"contract": 1, "os": "linux", "source": "x:1",
		  "for_build": true, "update": true}`},
	} {
		def, doc := tc.def, tc.doc
		sch, err := c.Compile(id + "#/$defs/" + def)
		if err != nil {
			t.Fatal(err)
		}
		v, err := jsonschema.UnmarshalJSON(strings.NewReader(doc))
		if err != nil {
			t.Fatal(err)
		}
		if err := sch.Validate(v); err != nil {
			t.Errorf("%s refused: %v", def, err)
		}
	}
}

// A json example with no definition named, one that does not match its
// definition, and a definition without an example each fail the check.
func TestDriverContractExampleChecks(t *testing.T) {
	schema, err := fs.ReadFile(repo(), driverContractSchema)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := fs.ReadFile(repo(), driverContractDoc)
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(string) string{
		"no definition named": func(s string) string {
			return s + "\n```json\n{}\n```\n"
		},
		"an example that does not match": func(s string) string {
			return s + "\n```json stop\n{\"type\": \"stop\"}\n```\n"
		},
		"a definition without an example": func(s string) string {
			return strings.Replace(s, "```json claimed\n",
				"```json environment-started\n", 1)
		},
	} {
		m := fstest.MapFS{
			driverContractSchema: &fstest.MapFile{Data: schema},
			driverContractDoc:    file(edit(string(doc))),
		}
		if err := checkDriverContractExamples(m); err == nil {
			t.Errorf("%s: want a failure, got none", name)
		}
	}
}
