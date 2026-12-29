// Package ledgertest writes build ledgers for tests: small ones, signed as
// build-ledger/v1.md in buildwarden-specs says, without a relay. What a real relay writes is
// tested on the released relay, in the live tests of driver/relaysource.
package ledgertest

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha512"
	"encoding/binary"
	"testing"

	"github.com/fxamacker/cbor/v2"

	"github.com/buildwarden/buildwarden/ledger"
)

// Hashes are the algorithms of a ledger's hash blocks.
var Hashes = []string{"blake2b_256", "sha256", "sha1", "md5"}

// The schemas a ledger's header lists, by their index in its records. The ids
// are the published ones (each v1.schema.json there).
const (
	HTTPOpen = iota
	HTTPHeaders
	HTTPBody
	Artifact
	Redacted
	Environment
)

var schemas = []string{
	HTTPOpen:    "https://github.com/buildwarden/buildwarden/schemas/v1/http-open.json",
	HTTPHeaders: "https://github.com/buildwarden/buildwarden/schemas/v1/http-headers.json",
	HTTPBody:    "https://github.com/buildwarden/buildwarden/schemas/v1/http-body.json",
	Artifact:    "https://github.com/buildwarden/buildwarden/schemas/v1/artifact.json",
	Redacted:    "https://github.com/buildwarden/buildwarden/schemas/v1/redacted.json",
	Environment: "https://github.com/buildwarden/buildwarden/schemas/v1/environment.json",
}

// Ledger is a ledger being written.
type Ledger struct {
	t    testing.TB
	key  ed25519.PrivateKey
	data bytes.Buffer
	prev []byte // the last signature
}

// New is a ledger of a header alone. environment is the header's label, nil for
// none. Its key is always the same, so that a ledger is the same every time.
func New(t testing.TB, environment map[string]any) *Ledger {
	t.Helper()
	l := &Ledger{t: t, key: ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))}
	none, err := ledger.ComputeHashBlock(Hashes, nil)
	if err != nil {
		t.Fatal(err)
	}
	pub := l.PublicKey()
	prefix := append([]byte("BLDL\x01"), "ed25519-sha512\x00"...)
	prefix = binary.BigEndian.AppendUint16(prefix, ed25519.SignatureSize)
	prefix = binary.BigEndian.AppendUint16(prefix, uint16(len(none)))
	prefix = binary.BigEndian.AppendUint16(prefix, uint16(len(pub)))
	prefix = append(prefix, pub...)
	l.prev = l.sign(prefix)
	l.data.Write(prefix)
	l.data.Write(l.prev)
	l.metadata(ledger.HeaderMeta{Hashes: Hashes, Schemas: schemas, Environment: environment})
	return l
}

// PublicKey is the key that the ledger is signed with.
func (l *Ledger) PublicKey() []byte {
	pub, ok := l.key.Public().(ed25519.PublicKey)
	if !ok {
		l.t.Fatal("not an Ed25519 key")
	}
	return pub
}

// Open writes an OPEN record and returns its signature, which names the channel.
// metadata is encoded as CBOR; with nil the record has none and schema is not
// used.
func (l *Ledger) Open(schema byte, metadata any) []byte {
	l.t.Helper()
	return l.Record(ledger.RecordOpen, nil, 0, nil, schema, metadata)
}

// Record writes a record of the type typ on the channel open. payload is what
// it records, sent to the build when size is positive and by it when negative;
// size is payload's length with that sign.
func (l *Ledger) Record(typ byte, open []byte, size int, payload []byte, schema byte,
	metadata any) []byte {
	l.t.Helper()
	if size != len(payload) && size != -len(payload) {
		l.t.Fatalf("a payload of %d bytes and the size %d", len(payload), size)
	}
	rec := append([]byte{typ}, l.prev...)
	rec = append(rec, open...)
	rec = binary.BigEndian.AppendUint64(rec, uint64(int64(size)))
	if size != 0 {
		block, err := ledger.ComputeHashBlock(Hashes, payload)
		if err != nil {
			l.t.Fatal(err)
		}
		rec = append(rec, block...)
	}
	l.prev = l.sign(rec)
	l.data.Write(rec)
	l.data.Write(l.prev)
	if metadata == nil {
		l.data.WriteByte(ledger.SchemaNoMetadata)
		return l.prev
	}
	l.data.WriteByte(schema)
	l.metadata(metadata)
	return l.prev
}

// Bytes is the ledger as written so far.
func (l *Ledger) Bytes() []byte { return bytes.Clone(l.data.Bytes()) }

func (l *Ledger) metadata(v any) {
	l.t.Helper()
	data, err := cbor.Marshal(v)
	if err != nil {
		l.t.Fatal(err)
	}
	l.data.Write(binary.BigEndian.AppendUint32(nil, uint32(len(data))))
	l.data.Write(data)
}

func (l *Ledger) sign(input []byte) []byte {
	digest := sha512.Sum512(input)
	return ed25519.Sign(l.key, digest[:])
}
