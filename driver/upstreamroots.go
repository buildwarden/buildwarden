package driver

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/buildwarden/buildwarden/driver/hostroots"
	"github.com/buildwarden/buildwarden/relaycfg"
)

// UpstreamRootsFile is the file of a build's output that holds the CA
// certificates its relay was given.
const UpstreamRootsFile = "upstream-roots.pem"

// goRelayKeepsRoots is the warning of a build that asked for no CA
// certificates at all and was claimed by a relay that has its own.
//
// TRANSITIONAL(go-relay)
const goRelayKeepsRoots = "warning: this build trusts no CA certificates, which asks for HTTP " +
	"only, but its relay cannot do that: it still trusts CA certificates of its own"

// setUpstreamRoots puts the request's CA certificates into the claim: one
// entry for the host's and one for the configured, or null for none.
func setUpstreamRoots(cfg *relaycfg.Config, req *BuildRequest) {
	for _, bundle := range [][]byte{req.HostRoots.PEM(), req.UpstreamCACerts} {
		if len(bundle) > 0 {
			cfg.UpstreamCACerts = append(cfg.UpstreamCACerts, string(bundle))
		}
	}
	if !req.UpstreamSystemCA {
		f := false
		cfg.UpstreamSystemCA = &f
	}
}

// writeUpstreamRoots writes upstream-roots.pem: every certificate of the
// claim, in the claim's order and with the same bytes, each under comment
// lines that describe it, then the certificates that were left out, as
// comments alone. What the host's could not be checked against or read
// from, which the build has warned of, is said above them all.
func writeUpstreamRoots(outputDir string, req *BuildRequest) error {
	var b bytes.Buffer
	b.WriteString("" +
		"# The CA certificates this build's relay was told to trust for its HTTPS\n" +
		"# connections, exactly as sent. Written by warden just before the build; not\n" +
		"# signed, and not in the ledger.\n" +
		// TRANSITIONAL(go-relay)
		"# A relay that has CA certificates of its own (the Go relay) trusts those\n" +
		"# too, unless system_ca_bundle = false is set together with upstream_ca_certs.\n")
	if req.HostRoots != nil {
		for _, line := range req.HostRoots.Warnings {
			fmt.Fprintf(&b, "#\n# %s\n", EscapeOutside(line))
		}
	}
	sent := 0
	write := func(cert *x509.Certificate, from string) {
		sent++
		b.WriteString("\n")
		describeCert(&b, cert)
		fmt.Fprintf(&b, "# From: %s\n", EscapeOutside(from))
		b.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}))
	}
	if req.HostRoots != nil {
		for _, r := range req.HostRoots.Sent {
			write(r.Cert, r.From)
		}
	}
	for rest := req.UpstreamCACerts; ; {
		var block *pem.Block
		if block, rest = pem.Decode(rest); block == nil {
			break
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return fmt.Errorf("writing %s: %w", UpstreamRootsFile, err)
		}
		write(cert, req.UpstreamCASource)
	}
	if sent == 0 {
		b.WriteString("\n# None: the relay was given no CA certificate.\n")
	}
	if req.HostRoots != nil {
		writeLeftOut(&b, "the host's", req.HostRoots.LeftOut)
	}
	writeLeftOut(&b, "the configured", req.UpstreamCALeftOut)
	path := filepath.Join(outputDir, UpstreamRootsFile)
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", UpstreamRootsFile, err)
	}
	return nil
}

func writeLeftOut(b *bytes.Buffer, whose string, certs []hostroots.LeftOut) {
	if len(certs) == 0 {
		return
	}
	fmt.Fprintf(b, "\n# %d of %s CA certificates were not sent:\n", len(certs), whose)
	for _, l := range certs {
		b.WriteString("#\n")
		if l.Cert == nil {
			fmt.Fprintf(b, "# Certificate: %s\n", EscapeOutside(l.Name))
		} else {
			describeCert(b, l.Cert)
		}
		fmt.Fprintf(b, "# From: %s\n# Left out: %s\n", EscapeOutside(l.From),
			EscapeOutside(l.Reason))
	}
}

// describeCert writes a certificate's comment lines. Its subject is a
// stranger's text, so it is escaped onto one line.
func describeCert(b *bytes.Buffer, cert *x509.Certificate) {
	fmt.Fprintf(b, "# Subject: %s\n# SHA-256: %X\n# Expires: %s\n",
		EscapeOutside(cert.Subject.String()), sha256.Sum256(cert.Raw),
		cert.NotAfter.UTC().Format(time.RFC3339))
}
