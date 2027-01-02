package ledger_test

import (
	"bytes"
	"testing"

	"github.com/fxamacker/cbor/v2"

	"github.com/buildwarden/buildwarden/internal/ledgertest"
	"github.com/buildwarden/buildwarden/ledger"
)

// verified is the result of a ledger that must verify, with every channel
// closed.
func verified(t *testing.T, l *ledgertest.Ledger, records int) *ledger.VerifyResult {
	t.Helper()
	res, err := ledger.Verify(l.Bytes())
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !res.Valid || res.SigErrors != 0 {
		t.Fatalf("invalid, with %d signature errors", res.SigErrors)
	}
	if res.TotalRecords != records || len(res.Records) != records {
		t.Fatalf("%d records, want %d", res.TotalRecords, records)
	}
	if res.Unclosed != 0 {
		t.Fatalf("%d channels not closed", res.Unclosed)
	}
	return res
}

// The header is read as it was written: the scheme, the sizes, the key and
// the metadata.
func TestVerifyHeader(t *testing.T) {
	l := ledgertest.New(t, map[string]any{"type": "container", "digest": "sha256:abc"})
	h := verified(t, l, 0).Header
	if h.Version != 1 || h.SigScheme != "ed25519-sha512" || h.SigSize != 64 ||
		h.HashBlockSize != 32+32+20+16 || !bytes.Equal(h.PubKey, l.PublicKey()) {
		t.Errorf("header %+v", h)
	}
	if len(h.Meta.Hashes) != 4 || len(h.Meta.Schemas) != 6 ||
		h.Meta.Environment["type"] != "container" ||
		h.Meta.Environment["digest"] != "sha256:abc" {
		t.Errorf("metadata %+v", h.Meta)
	}
}

// httpFlow is one request with its headers out, its response's headers in and
// the body in.
func httpFlow(t *testing.T) *ledgertest.Ledger {
	l := ledgertest.New(t, nil)
	open := l.Open(ledgertest.HTTPOpen, map[string]any{
		"method": "GET", "url": "https://example.com/pkg.tar.gz", "protocol": "HTTP/1.1"})
	request := []byte("GET /pkg.tar.gz HTTP/1.1\r\nHost: example.com\r\n\r\n")
	headers := map[string]any{"headers": [][]string{{"X-Request-Id", "abc123"}}}
	l.Record(ledger.RecordCheckpoint, open, -len(request), request, ledgertest.HTTPHeaders,
		headers)
	response := []byte("HTTP/1.1 200 OK\r\nContent-Length: 11\r\n\r\n")
	l.Record(ledger.RecordCheckpoint, open, len(response), response, ledgertest.HTTPHeaders,
		headers)
	l.Record(ledger.RecordClose, open, 11, []byte("hello world"), ledgertest.HTTPBody,
		map[string]any{"status": 200})
	return l
}

func TestVerifyHTTPFlow(t *testing.T) {
	res := verified(t, httpFlow(t), 4)
	for i, want := range []struct {
		typ       byte
		direction string
		size      int64
	}{
		{ledger.RecordOpen, "", 0},
		{ledger.RecordCheckpoint, "out", 47},
		{ledger.RecordCheckpoint, "in", 39},
		{ledger.RecordClose, "in", 11},
	} {
		rec := res.Records[i]
		if rec.Type != want.typ || rec.Direction() != want.direction ||
			rec.AbsPayloadSize() != want.size {
			t.Errorf("record %d: %s %q of %d bytes, want %+v", i, rec.TypeName(),
				rec.Direction(), rec.AbsPayloadSize(), want)
		}
	}
	var open map[string]any
	if err := cbor.Unmarshal(res.Records[0].Metadata, &open); err != nil ||
		open["url"] != "https://example.com/pkg.tar.gz" {
		t.Errorf("the OPEN record's metadata: %v, %v", open, err)
	}
	want, err := ledger.ComputeHashBlock(res.Header.Meta.Hashes, []byte("hello world"))
	if err != nil || !bytes.Equal(res.Records[3].HashBlock, want) {
		t.Errorf("the body's hashes are %x, want %x (%v)", res.Records[3].HashBlock, want, err)
	}
}

// An artifact closes its channel, one with no bytes too, which has no hashes.
func TestVerifyArtifact(t *testing.T) {
	for _, payload := range []string{"build output binary", ""} {
		l := ledgertest.New(t, nil)
		open := l.Open(0, nil)
		l.Record(ledger.RecordArtifact, open, -len(payload), []byte(payload),
			ledgertest.Artifact, map[string]any{"name": "app", "context": map[string]any{}})
		rec := verified(t, l, 2).Records[1]
		if rec.Type != ledger.RecordArtifact || rec.SchemaIndex != ledgertest.Artifact ||
			(rec.HashBlock != nil) != (payload != "") {
			t.Errorf("%q: %+v", payload, rec)
		}
	}
}

// Channels may be open at once and close in any order, and one that is left
// open is counted.
func TestVerifyMultipleChannels(t *testing.T) {
	l := ledgertest.New(t, nil)
	one, two := l.Open(0, nil), l.Open(0, nil)
	l.Record(ledger.RecordClose, two, 6, []byte("second"), 0, nil)
	res, err := ledger.Verify(l.Bytes())
	if err != nil || !res.Valid || res.Unclosed != 1 {
		t.Fatalf("with one channel open: %+v, %v", res, err)
	}
	l.Record(ledger.RecordClose, one, 5, []byte("first"), 0, nil)
	verified(t, l, 4)
}

// No signed byte of a ledger can change without the ledger becoming invalid
// or unreadable: each byte of the header's prefix and of every record's signed
// part is flipped in turn.
func TestVerifyFindsEveryChangedByte(t *testing.T) {
	data := httpFlow(t).Bytes()
	header, off, err := ledger.ReadHeader(data)
	if err != nil {
		t.Fatal(err)
	}
	signed := make([]int, 0, len(data))
	for i := range len(header.PrefixBytes) + header.SigSize {
		signed = append(signed, i)
	}
	for off < len(data) {
		rec, n, err := ledger.ReadRecord(data[off:], header.SigSize, header.HashBlockSize)
		if err != nil {
			t.Fatal(err)
		}
		// The type, the last signature, the channel, the size, the hashes and
		// the record's own signature. What follows is the metadata, which no
		// signature covers (build-ledger/v1.md in buildwarden-specs).
		end := off + 1 + len(rec.PrevSig) + len(rec.OpenSig) + 8 + len(rec.HashBlock) +
			len(rec.Signature)
		for i := off; i < end; i++ {
			signed = append(signed, i)
		}
		off += n
	}
	for _, i := range signed {
		changed := bytes.Clone(data)
		changed[i] ^= 0xff
		if res, err := ledger.Verify(changed); err == nil && res.Valid {
			t.Errorf("byte %d of %d changed, and the ledger is valid", i, len(data))
		}
	}
}
