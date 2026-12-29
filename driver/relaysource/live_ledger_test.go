//go:build unix

package relaysource

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fxamacker/cbor/v2"

	"github.com/buildwarden/buildwarden/collector"
	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/ledger"
	"github.com/buildwarden/buildwarden/relaycfg"
)

// What a real relay writes, read here: the ledger verifies with the key of the
// claim, a changed byte does not, every record's metadata is of a published
// schema (RELAY-05), and what the collector keeps is what the ledger signs. The
// build asks for nothing outside: its script, its bootstrap config, a file of
// its context, the relay's trust store, and an upload.
func TestLiveLedger(t *testing.T) {
	needLive(t)
	src := t.TempDir()
	script := filepath.Join(t.TempDir(), "build.sh")
	for file, text := range map[string]string{script: "#!/bin/sh\nmake\n",
		filepath.Join(src, "main.c"): "int main(){}"} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	chain, env := liveEnvironment(t)
	s, guest := startPublished(t, getHostRelay(t),
		&driver.BuildRequest{ContextDir: src, Script: script}, env)

	served := map[string][]byte{}
	for url, want := range map[string]string{
		"http://artifacts/build-script": "#!/bin/sh\nmake\n",
		"http://artifacts/bootstrap":    "{",
		"http://cwd/main.c":             "int main(){}",
		"http://artifacts/ca.jks":       "\xfe\xed\xfe\xed", // the magic of a JKS keystore
	} {
		status, body, err := guest.fetch(http.MethodGet, url, nil)
		if err != nil || status != http.StatusOK || !strings.HasPrefix(string(body), want) {
			t.Fatalf("%s answered %d %.40q, %v", url, status, body, err)
		}
		served[url] = body
	}
	if status, err := guest.do(http.MethodGet, "http://cwd/missing"); err != nil ||
		status != http.StatusNotFound {
		t.Fatalf("a file that is not in the context answered %d, %v", status, err)
	}
	status, _, err := guest.fetch(http.MethodPost, "http://artifacts/dist/app.bin",
		[]byte("ARTIFACT"))
	if err != nil || status != http.StatusOK {
		t.Fatalf("the upload answered %d, %v", status, err)
	}
	data := s.end(t, guest)

	res := verifyLive(t, data)
	if hex.EncodeToString(res.Header.PubKey) != s.id.LedgerPublicKey {
		t.Error("the ledger's key is not the one the relay gave for its claim")
	}
	metas := checkLiveMetadata(t, res)
	for _, url := range []string{"http://artifacts/build-script", "http://cwd/main.c"} {
		checkServed(t, res, metas, url, served[url])
	}
	checkLiveArtifact(t, res, metas, s.out)

	if got := res.Header.Meta.Environment["type"]; got != ledger.EnvTypeVMDiskChain {
		t.Errorf("the header's environment is %v", res.Header.Meta.Environment)
	}
	landed, err := os.ReadFile(filepath.Join(s.out, collector.EnvironmentFile))
	if err != nil || !bytes.Equal(landed, chain) {
		t.Errorf("the environment kept is %q, %v", landed, err)
	}
	if rec, ok := ledger.EnvironmentRecord(res.Header, res.Records); !ok {
		t.Error("the ledger has no environment record")
	} else {
		checkHashes(t, res, rec, chain, "the environment")
	}

	// Changed in what a record says of the bytes of the context's file.
	block, err := ledger.ComputeHashBlock(res.Header.Meta.Hashes, served["http://cwd/main.c"])
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Clone(data)
	changed[bytes.Index(data, block)] ^= 1
	if res, err := ledger.Verify(changed); err == nil && res.Valid {
		t.Error("a ledger with a changed byte is valid")
	}
}

// A download over HTTP and one over HTTPS are in the ledger, and with capture
// on their bodies are with the collector, the same as the build got.
func TestLiveLedgerOfDownloads(t *testing.T) {
	needLive(t)
	s, guest := startPublished(t, getHostRelay(t), &driver.BuildRequest{CaptureMode: "all",
		UpstreamSystemCA: true, HostRoots: liveRoots(t)}, nil)
	served := map[string][]byte{}
	for _, url := range []string{"http://github.com/", "https://github.com/"} {
		status, body, err := guest.fetch(http.MethodGet, url, nil)
		// 502 is the relay's own answer to a site it does not reach.
		if err != nil || status == http.StatusBadGateway {
			t.Fatalf("%s answered %d, %v", url, status, err)
		}
		served[url] = body
	}
	res := verifyLive(t, s.end(t, guest))
	metas := checkLiveMetadata(t, res)
	for url := range served {
		if openOf(res, metas, url) == nil {
			t.Errorf("no OPEN record for %s", url)
		}
	}
	if res.Header.Meta.Environment != nil {
		t.Errorf("the header has the environment %v, and the claim named none",
			res.Header.Meta.Environment)
	}
	files, err := filepath.Glob(filepath.Join(s.out, "captures", "*"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(files, func(f string) bool {
		got, err := os.ReadFile(f)
		return err == nil && len(got) > 0 && bytes.Equal(got, served["https://github.com/"])
	}) {
		t.Errorf("no capture holds the page the build got (%d bytes): %v",
			len(served["https://github.com/"]), files)
	}
}

// verifyLive verifies a finished build's ledger.
func verifyLive(t *testing.T, data []byte) *ledger.VerifyResult {
	t.Helper()
	res, err := ledger.Verify(data)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Valid || res.Unclosed != 0 || res.TotalRecords == 0 {
		t.Fatalf("valid %v, with %d signature errors and %d of %d records' channels not closed",
			res.Valid, res.SigErrors, res.Unclosed, res.TotalRecords)
	}
	return res
}

// ledgerSchemas are the directories of the specifications repository that hold a
// schema of the ledger's format.
var ledgerSchemas = []string{"metadata-artifact", "metadata-environment",
	"metadata-environment-container", "metadata-http-body", "metadata-http-headers",
	"metadata-http-open", "metadata-redacted", "environment-oci-image",
	"environment-vm-disk-chain"}

// specSchema is the part of a published schema the check of a
// ledger's metadata needs: its top-level property names and whether others are
// forbidden.
type specSchema struct {
	file       string
	properties map[string]bool
	closed     bool
}

// loadSpecSchemas maps each published schema's $id to its top-level shape, of
// the versions that tools/conformance/ledger/ pins. It fails when a pinned
// directory holds no schema, so that the check never passes against nothing.
func loadSpecSchemas(t *testing.T) map[string]specSchema {
	t.Helper()
	var files []string
	for _, name := range ledgerSchemas {
		dir := pinnedSpec(t, "ledger", name)
		found, err := filepath.Glob(filepath.Join(dir, "v*.schema.json"))
		if err != nil || len(found) == 0 {
			t.Fatalf("the pin of %s holds no v*.schema.json: %v, %v", name, found, err)
		}
		files = append(files, found...)
	}
	schemas := map[string]specSchema{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var s struct {
			ID         string                     `json:"$id"`
			Properties map[string]json.RawMessage `json:"properties"`
			// Raw, because an absent keyword (any key allowed) differs from
			// false, and a schema-valued keyword is not a bool at all.
			Additional json.RawMessage `json:"additionalProperties"`
		}
		if err := json.Unmarshal(data, &s); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		props := map[string]bool{}
		for k := range s.Properties {
			props[k] = true
		}
		schemas[s.ID] = specSchema{file: f, properties: props,
			closed: bytes.Equal(bytes.TrimSpace(s.Additional), []byte("false"))}
	}
	return schemas
}

// checkLiveMetadata checks that every schema the header names is a published
// one, and every record's metadata against the one it names, and returns the
// metadata decoded, nil for a record with none. A schema that forbids other
// properties sees no top-level key outside its own; the check is shallow on
// purpose: it needs no JSON Schema validator and still catches a relay writing
// a field the schema does not define.
func checkLiveMetadata(t *testing.T, res *ledger.VerifyResult) []map[string]any {
	t.Helper()
	schemas := loadSpecSchemas(t)
	ids := res.Header.Meta.Schemas
	if len(ids) == 0 {
		t.Fatal("the header names no schema")
	}
	for _, id := range ids {
		if _, ok := schemas[id]; !ok {
			t.Errorf("the header names %s, which no pinned schema is", id)
		}
	}
	metas := make([]map[string]any, len(res.Records))
	for i, rec := range res.Records {
		if rec.SchemaIndex == ledger.SchemaNoMetadata {
			continue
		}
		if int(rec.SchemaIndex) >= len(ids) {
			t.Errorf("record %d (%s): schema index %d outside the header's %d schemas", i,
				rec.TypeName(), rec.SchemaIndex, len(ids))
			continue
		}
		s := schemas[ids[rec.SchemaIndex]]
		if err := cbor.Unmarshal(rec.Metadata, &metas[i]); err != nil {
			t.Errorf("record %d (%s): metadata of %s is not a CBOR map: %v", i,
				rec.TypeName(), s.file, err)
			continue
		}
		for k := range metas[i] {
			if s.closed && !s.properties[k] {
				t.Errorf("record %d (%s): key %q is not a property of %s", i, rec.TypeName(),
					k, s.file)
			}
		}
	}
	return metas
}

// openOf is the OPEN record of the request for url, or nil.
func openOf(res *ledger.VerifyResult, metas []map[string]any, url string) *ledger.Record {
	for i, rec := range res.Records {
		if rec.Type == ledger.RecordOpen && metas[i]["url"] == url {
			return &res.Records[i]
		}
	}
	return nil
}

// checkServed checks that the input the relay served for url is recorded as
// the bytes the build got, and closes as a response body of status 200.
func checkServed(t *testing.T, res *ledger.VerifyResult, metas []map[string]any, url string,
	body []byte) {
	t.Helper()
	open := openOf(res, metas, url)
	if open == nil {
		t.Errorf("no OPEN record for %s", url)
		return
	}
	for i, rec := range res.Records {
		if rec.Type != ledger.RecordClose || !bytes.Equal(rec.OpenSig, open.Signature) {
			continue
		}
		if id := res.Header.Meta.Schemas[rec.SchemaIndex]; !strings.HasSuffix(id,
			"/http-body.json") {
			t.Errorf("%s closes with metadata of %s", url, id)
		}
		if want := map[string]any{"status": uint64(http.StatusOK)}; !reflect.DeepEqual(
			metas[i], want) {
			t.Errorf("%s closes with %v, want %v", url, metas[i], want)
		}
		checkHashes(t, res, rec, body, url)
		return
	}
	t.Errorf("no CLOSE record for %s", url)
}

// checkHashes checks that rec records payload.
func checkHashes(t *testing.T, res *ledger.VerifyResult, rec ledger.Record, payload []byte,
	what string) {
	t.Helper()
	want, err := ledger.ComputeHashBlock(res.Header.Meta.Hashes, payload)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rec.HashBlock, want) || rec.AbsPayloadSize() != int64(len(payload)) {
		t.Errorf("%s: the ledger does not record the same bytes", what)
	}
}

// checkLiveArtifact checks the upload: kept by the collector, and signed.
func checkLiveArtifact(t *testing.T, res *ledger.VerifyResult, metas []map[string]any,
	out string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(out, "artifacts", "dist", "app.bin"))
	if err != nil || string(got) != "ARTIFACT" {
		t.Fatalf("the artifact kept is %q, %v", got, err)
	}
	for i, rec := range res.Records {
		if rec.Type == ledger.RecordArtifact && metas[i]["name"] == "dist/app.bin" {
			checkHashes(t, res, rec, got, "the artifact")
			return
		}
	}
	t.Errorf("no ARTIFACT record of dist/app.bin: %v", metas)
}

// liveEnvironment is a disk chain of one disk, as a VM driver describes the
// environment it boots, and the claim's field that names it.
func liveEnvironment(t *testing.T) ([]byte, *relaycfg.Environment) {
	t.Helper()
	chain := ledger.VMDiskChain{Type: ledger.EnvTypeVMDiskChain, Driver: "test",
		GuestOS: "linux", Arch: "amd64", Layers: []ledger.DiskLayer{{
			Role: ledger.LayerRoleDisk, Name: "a.qcow2", SHA256: strings.Repeat("0", 64),
			Size: 1, Source: ledger.LayerSource{Kind: ledger.SourceLocal}}}}
	payload, err := chain.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	meta, err := cbor.Marshal(map[string]any{"type": ledger.EnvTypeVMDiskChain})
	if err != nil {
		t.Fatal(err)
	}
	return payload, &relaycfg.Environment{Type: ledger.EnvTypeVMDiskChain, Payload: payload,
		Metadata: meta}
}
