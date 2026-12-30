//go:build linux

package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestSubjectHashMatchesOpenSSL pins subjectHash to `openssl x509 -hash` for
// subjects created with `openssl req -subj` (OpenSSL 3.5).
func TestSubjectHashMatchesOpenSSL(t *testing.T) {
	for _, tc := range []struct {
		name pkix.Name
		want string
	}{
		{pkix.Name{Organization: []string{"W"}, CommonName: "warden test CA"}, "01c21f41"},
		{pkix.Name{CommonName: "  BuildWarden   Relay CA "}, "281e2dfe"},
	} {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: tc.name,
			NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		got, err := subjectHash(cert)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("subjectHash(%q) = %s, want %s", tc.name.String(), got, tc.want)
		}
	}
}

// testCA is a self-signed certificate, as PEM and parsed.
func testCA(t *testing.T, name string) ([]byte, *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), cert
}

// tree makes a guest's file system: a path that ends in "/" is a directory, one
// whose content starts with "-> " a link, and any other a file.
func tree(t *testing.T, files map[string]string) guestFS {
	t.Helper()
	g := guestFS{root: t.TempDir()}
	for p, content := range files {
		var err error
		if to, ok := strings.CutPrefix(content, "-> "); ok {
			_ = os.MkdirAll(filepath.Dir(g.at(p)), 0o755)
			err = os.Symlink(to, g.at(p))
		} else if strings.HasSuffix(p, "/") {
			err = os.MkdirAll(g.at(p), 0o755)
		} else {
			err = writeFileMkdir(g.at(p), []byte(content), 0o444)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return g
}

// lookup is what g has at p: "-> <target>" for a link, a file's content, "" for
// nothing.
func (g guestFS) lookup(p string) string {
	if to, err := os.Readlink(g.at(p)); err == nil {
		return "-> " + to
	}
	b, _ := os.ReadFile(g.at(p))
	return string(b)
}

const (
	oldRoots = "every public root\n"
	tlsPEM   = "/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem"
	trustCRT = "/etc/pki/ca-trust/extracted/openssl/ca-bundle.trust.crt"
)

// After exclusive no file that a program reads roots from holds another root,
// and every link a package owns is still that link, whatever the system's
// layout. The conformance suite judges the same with each system's own OpenSSL.
func TestExclusiveLayouts(t *testing.T) {
	ca, cert := testCA(t, "relay")
	hash, err := subjectHash(cert)
	if err != nil {
		t.Fatal(err)
	}
	extracted := map[string]string{
		tlsPEM: oldRoots, trustCRT: oldRoots,
		"/etc/pki/ca-trust/extracted/pem/email-ca-bundle.pem":          oldRoots,
		"/etc/pki/ca-trust/extracted/pem/directory-hash/Some_Root.pem": oldRoots,
		"/etc/pki/ca-trust/extracted/pem/directory-hash/01419da9.0":    "-> Some_Root.pem",
		"/etc/pki/ca-trust/extracted/pem/directory-hash/ca-bundle.crt": "-> ../tls-ca-bundle.pem",
		"/etc/pki/tls/certs/01419da9.0":                                "-> /etc/pki/ca-trust/extracted/pem/directory-hash/Some_Root.pem",
		"/etc/pki/tls/certs/localhost.crt":                             "a server's own",
		"/etc/ssl/cert.pem":                                            "-> " + tlsPEM,
	}
	with := func(more map[string]string) map[string]string {
		out := maps.Clone(extracted)
		maps.Copy(out, more)
		return out
	}
	for _, tc := range []struct {
		name  string
		files map[string]string
		links []string // kept as they were
		only  []string // files that hold the relay CA alone, through links
		same  []string // not touched
	}{
		{
			name: "Debian",
			files: map[string]string{
				"/etc/ssl/certs/ca-certificates.crt":       oldRoots,
				"/etc/ssl/certs/Some_Root.pem":             "-> /usr/share/ca-certificates/Some_Root.crt",
				"/etc/ssl/certs/01419da9.0":                "-> Some_Root.pem",
				"/etc/ssl/certs/java/cacerts":              oldRoots,
				"/usr/share/ca-certificates/Some_Root.crt": oldRoots,
			},
			only: []string{"/etc/ssl/certs/ca-certificates.crt"},
			same: []string{"/usr/share/ca-certificates/Some_Root.crt"},
		},
		{
			name: "Alpine",
			files: map[string]string{
				"/etc/ssl/certs/ca-certificates.crt": oldRoots,
				"/etc/ssl/cert.pem":                  "-> certs/ca-certificates.crt",
			},
			links: []string{"/etc/ssl/cert.pem"},
			only:  []string{"/etc/ssl/certs/ca-certificates.crt", "/etc/ssl/cert.pem"},
		},
		{
			name: "Enterprise Linux",
			files: with(map[string]string{
				"/etc/ssl/certs":                         "-> /etc/pki/tls/certs",
				"/etc/pki/tls/cert.pem":                  "-> " + tlsPEM,
				"/etc/pki/tls/certs/ca-bundle.crt":       "-> " + tlsPEM,
				"/etc/pki/tls/certs/ca-bundle.trust.crt": "-> " + trustCRT,
			}),
			links: []string{"/etc/ssl/certs", "/etc/ssl/cert.pem", "/etc/pki/tls/cert.pem",
				"/etc/pki/tls/certs/ca-bundle.crt", "/etc/pki/tls/certs/ca-bundle.trust.crt"},
			only: []string{tlsPEM, trustCRT, "/etc/pki/ca-trust/extracted/pem/email-ca-bundle.pem"},
			same: []string{"/etc/pki/tls/certs/localhost.crt"},
		},
		{
			name: "Fedora",
			files: with(map[string]string{
				"/etc/ssl/certs/ca-certificates.crt": "-> " + tlsPEM,
				"/etc/ssl/certs/ca-bundle.crt":       "-> " + tlsPEM,
				"/etc/ssl/certs/ca-bundle.trust.crt": "-> " + trustCRT,
			}),
			links: []string{"/etc/ssl/certs/ca-certificates.crt", "/etc/ssl/certs/ca-bundle.crt",
				"/etc/ssl/certs/ca-bundle.trust.crt", "/etc/ssl/cert.pem"},
			only: []string{tlsPEM, trustCRT},
			same: []string{"/etc/pki/tls/certs/localhost.crt"},
		},
		{name: "no certificates", files: map[string]string{"/etc/": ""},
			only: []string{"/etc/ssl/certs/ca-certificates.crt"}},
		{name: "a dangling bundle",
			files: map[string]string{"/etc/ssl/certs": "-> /etc/pki/tls/certs", "/etc/pki/tls/certs/": ""},
			links: []string{"/etc/ssl/certs"}, only: []string{"/etc/ssl/certs/ca-certificates.crt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := tree(t, tc.files)
			// Twice: what the first run leaves must not stop a second.
			for range 2 {
				if err := g.write(wardenCAPath, ca, 0o644); err != nil {
					t.Fatal(err)
				}
				if err := g.exclusive(ca, cert); err != nil {
					t.Fatal(err)
				}
			}
			for _, p := range tc.links {
				if got := g.lookup(p); got != tc.files[p] {
					t.Errorf("%s was %q and is %q", p, tc.files[p], got)
				}
			}
			for _, p := range tc.only {
				to, err := g.real(p)
				if err != nil {
					t.Fatal(err)
				}
				if got := g.lookup(to); got != string(ca) {
					t.Errorf("%s holds %q", p, got)
				}
			}
			for _, p := range tc.same {
				if got := g.lookup(p); got != tc.files[p] {
					t.Errorf("%s was changed to %q", p, got)
				}
			}
			for _, d := range []string{sslCerts, pkiCerts, hashedPEM} {
				if g.isDir(g.mustReal(t, d)) {
					g.onlyHash(t, d, hash)
				}
			}
			if b := g.bundle(); b == "" {
				t.Error("the baseline finds no bundle")
			}
			if has := g.lookup(p11kitModulePath) != ""; has != g.isDir(caTrust) {
				t.Errorf("p11-kit's module written: %v", has)
			}
		})
	}
}

func (g guestFS) mustReal(t *testing.T, p string) string {
	t.Helper()
	to, err := g.real(p)
	if err != nil {
		t.Fatal(err)
	}
	return to
}

// onlyHash holds dir to one hash-named link, the relay CA's, that leads to it.
func (g guestFS) onlyHash(t *testing.T, dir, hash string) {
	t.Helper()
	dir = g.mustReal(t, dir)
	entries, err := os.ReadDir(g.at(dir))
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, e := range entries {
		if hashLink.MatchString(e.Name()) {
			found = append(found, e.Name())
		}
	}
	if !slices.Equal(found, []string{hash + ".0"}) {
		t.Errorf("%s has the certificate links %q", dir, found)
		return
	}
	if to := g.mustReal(t, dir+"/"+found[0]); !strings.Contains(g.lookup(to), "BEGIN CERTIFICATE") {
		t.Errorf("%s/%s leads to %s, which holds no certificate", dir, found[0], to)
	}
}

// The step that cannot write a file fails, and names it: a directory in a
// bundle's place stands for one that cannot be written, as root or not.
func TestExclusiveNamesWhatFails(t *testing.T) {
	ca, cert := testCA(t, "relay")
	g := tree(t, map[string]string{"/etc/ssl/cert.pem/in": "the way"})
	err := g.exclusive(ca, cert)
	if err == nil || !strings.HasPrefix(err.Error(), "/etc/ssl/cert.pem: ") {
		t.Errorf("%v, want an error of /etc/ssl/cert.pem", err)
	}
}

// Append without the system's tool adds to the first bundle there is, through
// its links; with the tool, a failure stops, and so does a bundle that does not
// hold the certificate afterwards.
func TestAppendCA(t *testing.T) {
	ca, cert := testCA(t, "relay")
	other, _ := testCA(t, "public")
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	el := func() guestFS {
		return tree(t, map[string]string{
			"/etc/pki/tls/certs/ca-bundle.crt": "-> " + tlsPEM, tlsPEM: string(other)})
	}
	g := el()
	if os.Geteuid() != 0 { // the extracted bundle is read-only to all but root
		if err := os.Chmod(g.at(tlsPEM), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.appendCA(ca, cert); err != nil {
		t.Fatal(err)
	}
	if got, want := g.lookup(tlsPEM), string(other)+"\n"+string(ca); got != want {
		t.Errorf("the bundle is %q, want %q", got, want)
	}
	if err := tree(t, nil).appendCA(ca, cert); err == nil ||
		!strings.HasPrefix(err.Error(), "the system has no CA bundle to append to") {
		t.Errorf("no bundle: %v", err)
	}
	for script, want := range map[string]string{
		"exit 3": "update-ca-certificates: exit status 3",
		"exit 0": "/etc/pki/tls/certs/ca-bundle.crt: it does not hold the relay's certificate " +
			"after update-ca-certificates",
	} {
		if err := os.WriteFile(filepath.Join(bin, updateTool),
			[]byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := el().appendCA(ca, cert); err == nil || err.Error() != want {
			t.Errorf("a tool that does %q: %v, want %s", script, err, want)
		}
	}
}
