//go:build linux

package main

import (
	"bytes"
	"crypto/sha1" //nolint:gosec // OpenSSL's subject hash is SHA-1 by definition
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// wardenCAPath is where the relay CA is kept on Linux guests; the systems' own
// certificate tools take it from here.
const wardenCAPath = "/usr/local/share/ca-certificates/warden-ca.crt"

// Where Linux systems keep trusted roots. OpenSSL reads a directory by the
// certificates' hash-named links; on Red Hat style systems /etc/ssl/certs is a
// link to pkiCerts, or holds links to the extracted bundles.
const (
	sslCerts  = "/etc/ssl/certs"
	pkiCerts  = "/etc/pki/tls/certs"
	caTrust   = "/etc/pki/ca-trust"
	hashedPEM = caTrust + "/extracted/pem/directory-hash"
)

// otherBundles are the bundles outside those directories, as patterns. Each that
// exists is given the relay CA alone.
var otherBundles = []string{
	"/etc/ssl/cert.pem",
	"/etc/pki/tls/cert.pem",
	pkiCerts + "/ca-bundle.crt",
	caTrust + "/extracted/pem/*-ca-bundle.pem",
	caTrust + "/extracted/openssl/ca-bundle.trust.crt",
}

// bundleNames are the bundles that a directory of certificates may hold links to.
var bundleNames = []string{"ca-bundle.crt", "ca-bundle.trust.crt", "ca-certificates.crt"}

// p11kitModule gives p11-kit two trust sources: the relay CA, and the folder
// where an administrator puts roots, so that a build can add its own, with
// `trust anchor` or a file there. The packaged file of the same name, whose
// place this one takes (pkcs11.conf(5)), has the distribution's folder too,
// /usr/share/pki/ca-trust-source. Without it no public root is in any file that
// update-ca-trust makes, Java's included. No package owns this file, so it
// outlasts a reinstall of either.
const (
	p11kitModulePath = "/etc/pkcs11/modules/p11-kit-trust.module"

	p11kitModule = `# Installed by warden-io: the relay's certificate, and what this system's
# administrator adds, are the trusted roots. The distribution's are not.
module: p11-kit-trust.so
priority: 1
trust-policy: yes
x-trust-lookup: pkcs11:library-description=PKCS%2311%20Kit%20Trust%20Module
disable-in: p11-kit-proxy
x-init-reserved: paths='` + wardenCAPath + `:` + caTrust + `/source'
`
)

// trustHook does again, in shell, what exclusive does to the certificate files,
// after an update-ca-certificates (Debian's, Alpine's) has put the system's
// roots back. It is told the CA's subject hash and touches nothing else.
const (
	trustHookPath = "/etc/ca-certificates/update.d/99warden"
	trustHook     = `#!/bin/sh
# Installed by warden-io: the relay's certificate is the only trusted root.
set -e
ca=` + wardenCAPath + `
real() { # where a path leads, whether or not that is there; Busybox and GNU differ in readlink -f
	p=$1 n=0
	while [ -L "$p" ]; do
		n=$((n + 1))
		[ $n -le 40 ] || return 1 # it leads back to itself
		to=$(readlink "$p")
		case $to in /*) p=$to ;; *) p=${p%%/*}/$to ;; esac
	done
	echo "$p"
}
new() { mkdir -p "${1%%/*}" && { rm -f "$1" || :; cat "$ca" > "$1" && chmod 644 "$1"; }; }
put() { # the certificate alone in a file, through its links
	if [ -L "$1" ]; then
		if f=$(real "$1") && new "$f" 2>/dev/null; then return; fi
		rm "$1" # its target cannot be written, or it leads back to itself
	fi
	new "$1"
}
bundle() { # whether it is a link by the name of a bundle, which stays
	[ -L "$1" ] || return 1
	case ${1##*/} in %[3]s) ;; *) return 1 ;; esac
}
fill() { # the certificate alone in a directory of certificates
	for l in "$1"/* "$1"/.[!.]*; do
		bundle "$l" || rm -rf "$l"
	done
	for l in "$1"/*; do # last, since one may lead to a file of this directory
		! bundle "$l" || put "$l"
	done
	new "$1/warden.crt"
	ln -s warden.crt "$1/%[1]s.0"
}
pki=
if [ -d ` + pkiCerts + ` ]; then
	pki=$(cd ` + pkiCerts + ` && pwd -P)
	h='[0-9a-f][0-9a-f]'
	for f in "$pki"/$h$h$h$h.[0-9]*; do
		[ ! -L "$f" ] || rm -f "$f"
	done
	ln -s "$ca" "$pki/%[1]s.0"
fi
certs=$(real ` + sslCerts + `)
mkdir -p "$certs"
certs=$(cd "$certs" && pwd -P)
if [ "$certs" != "$pki" ]; then
	fill "$certs"
	put "$certs/ca-certificates.crt"
fi
[ ! -d ` + hashedPEM + ` ] || fill ` + hashedPEM + `
for f in %[2]s; do
	if [ -e "$f" ] || [ -L "$f" ]; then put "$f"; fi
done
`
)

// guestFS is a guest's file system as the trust step sees it: the guest's own,
// with an empty root, or a directory that stands for one in a test. Every path
// given to it, and every link in it, is absolute from that root.
type guestFS struct{ root string }

var guest guestFS

func (g guestFS) at(p string) string { return g.root + p }

// real is p with its symbolic links followed, those of its directories too. What
// it leads to need not exist.
func (g guestFS) real(p string) (string, error) { return g.follow(p, 40) }

func (g guestFS) follow(p string, links int) (string, error) {
	p = path.Clean(p)
	if p == "/" {
		return p, nil
	}
	dir, err := g.follow(path.Dir(p), links)
	if err != nil {
		return "", err
	}
	p = path.Join(dir, path.Base(p))
	to, err := os.Readlink(g.at(p))
	if err != nil {
		return p, nil // no link, or nothing there
	}
	if links == 0 {
		return "", fmt.Errorf("%s: too many symbolic links", p)
	}
	if !path.IsAbs(to) {
		to = path.Join(dir, to)
	}
	return g.follow(to, links-1)
}

// through makes the file or directory p what it is to be: put does it, at the
// path it is given, which is where p's links lead. The links stay, since a
// package that owns one refuses, or undoes, what replaces it. Only a link that
// leads where put fails, as to a read-only mount, or back to itself, gives its
// place to what put makes: an image that takes its roots from such a store
// builds all the same.
func (g guestFS) through(p string, put func(at string) error) error {
	to, err := g.real(p)
	if err == nil {
		err = put(to)
	}
	if err == nil {
		return nil
	}
	dir, dirErr := g.real(path.Dir(p))
	if dirErr != nil {
		return err
	}
	p = path.Join(dir, path.Base(p))
	if _, notLink := os.Readlink(g.at(p)); notLink != nil || os.Remove(g.at(p)) != nil {
		return err
	}
	return put(p)
}

// write makes data the content of the file p, through its links.
func (g guestFS) write(p string, data []byte, mode os.FileMode) error {
	return g.through(p, func(to string) error {
		// A new file where that can be, since the extracted bundles are
		// read-only; one that cannot be removed, as a mount, is written in place.
		_ = os.Remove(g.at(to))
		if err := writeFileMkdir(g.at(to), data, mode); err != nil {
			return named(p, err)
		}
		return nil
	})
}

func (g guestFS) isDir(p string) bool {
	fi, err := os.Stat(g.at(p))
	return err == nil && fi.IsDir()
}

// bundle is the system's bundle of roots, "" when it has none.
func (g guestFS) bundle() string {
	for _, p := range systemBundles {
		to, err := g.real(p)
		if err != nil {
			continue
		}
		if _, err := os.Stat(g.at(to)); err == nil {
			return p
		}
	}
	return ""
}

// exclusive puts the relay CA in the place of the system's own roots: every TLS
// connection goes through the relay's MITM, so no other root can validate a real
// connection. On Red Hat style systems a build may add one of its own beside it
// (p11kitModule). It writes the files that programs read now, and sets each
// system's own tool to keep the distribution's roots out when the build runs it.
func (g guestFS) exclusive(ca []byte, cert *x509.Certificate) error {
	hash, err := subjectHash(cert)
	if err != nil {
		return err
	}
	if err := g.exclusiveDirs(ca, hash); err != nil {
		return err
	}
	for _, pattern := range otherBundles {
		found, err := filepath.Glob(g.at(pattern))
		if err != nil {
			return err
		}
		for _, f := range found {
			if err := g.write(strings.TrimPrefix(f, g.root), ca, 0o644); err != nil {
				return err
			}
		}
	}
	// A system without any certificates gets the bundle the baseline names.
	if g.bundle() == "" {
		if err := g.write(systemBundles[0], ca, 0o644); err != nil {
			return err
		}
	}
	if g.isDir(caTrust) {
		if err := g.write(p11kitModulePath, []byte(p11kitModule), 0o644); err != nil {
			return err
		}
	}
	return g.write(trustHookPath,
		fmt.Appendf(nil, trustHook, hash, strings.Join(otherBundles, " "),
			strings.Join(bundleNames, "|")), 0o755)
}

// exclusiveDirs leaves the relay CA the only certificate in the directories
// OpenSSL reads.
func (g guestFS) exclusiveDirs(ca []byte, hash string) error {
	pki := ""
	if g.isDir(pkiCerts) {
		var err error
		if pki, err = g.real(pkiCerts); err != nil {
			return err
		}
		if err := g.clearHashLinks(pki); err != nil {
			return err
		}
		if err := g.link(wardenCAPath, path.Join(pki, hash+".0")); err != nil {
			return err
		}
	}
	// Where the two are one directory it holds other files too, as a server's
	// own certificate, and its bundles are otherBundles'.
	if certs, err := g.real(sslCerts); err != nil || certs != pki {
		if err := g.through(sslCerts, func(certs string) error {
			if err := g.fill(certs, ca, hash); err != nil {
				return err
			}
			return g.write(path.Join(certs, "ca-certificates.crt"), ca, 0o644)
		}); err != nil {
			return err
		}
	}
	if g.isDir(hashedPEM) {
		return g.fill(hashedPEM, ca, hash)
	}
	return nil
}

// hashLink is the name of a link OpenSSL looks a certificate up by.
var hashLink = regexp.MustCompile(`^[0-9a-f]{8}\.[0-9]+$`)

func (g guestFS) clearHashLinks(dir string) error {
	entries, err := os.ReadDir(g.at(dir))
	if err != nil {
		return named(dir, err)
	}
	for _, e := range entries {
		if e.Type()&fs.ModeSymlink == 0 || !hashLink.MatchString(e.Name()) {
			continue
		}
		p := path.Join(dir, e.Name())
		if err := os.Remove(g.at(p)); err != nil {
			return named(p, err)
		}
	}
	return nil
}

// fill makes the relay CA the only certificate in dir, which holds nothing but
// certificates. Its links to a bundle stay, and are written through.
func (g guestFS) fill(dir string, ca []byte, hash string) error {
	if err := os.MkdirAll(g.at(dir), 0o755); err != nil {
		return named(dir, err)
	}
	entries, err := os.ReadDir(g.at(dir))
	if err != nil {
		return named(dir, err)
	}
	var bundles []string
	for _, e := range entries {
		p := path.Join(dir, e.Name())
		if e.Type()&fs.ModeSymlink != 0 && slices.Contains(bundleNames, e.Name()) {
			bundles = append(bundles, p)
		} else if err := os.RemoveAll(g.at(p)); err != nil {
			return named(p, err)
		}
	}
	// Last, since a link may lead to a file of this directory.
	for _, p := range bundles {
		if err := g.write(p, ca, 0o644); err != nil {
			return err
		}
	}
	if err := g.write(path.Join(dir, "warden.crt"), ca, 0o644); err != nil {
		return err
	}
	return g.link("warden.crt", path.Join(dir, hash+".0"))
}

func (g guestFS) link(to, p string) error {
	if err := os.Symlink(to, g.at(p)); err != nil {
		return named(p, err)
	}
	return nil
}

// updateTool is Debian's and Alpine's own tool, which adds what wardenCAPath's
// directory holds to the system's roots.
const updateTool = "update-ca-certificates"

// appendCA adds the relay CA, already at wardenCAPath, to the system's roots:
// with the system's tool, or, where there is none, at the end of its bundle.
func (g guestFS) appendCA(ca []byte, cert *x509.Certificate) error {
	how := updateTool
	if _, err := exec.LookPath(updateTool); err == nil {
		cmd := exec.Command(updateTool)
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s: %w", updateTool, err)
		}
	} else {
		b := g.bundle()
		if b == "" {
			return fmt.Errorf("the system has no CA bundle to append to: none of %s",
				strings.Join(systemBundles, ", "))
		}
		how = "the append"
		if err := g.appendTo(b, ca); err != nil {
			return named(b, err)
		}
	}
	b := g.bundle()
	if b == "" {
		return fmt.Errorf("the system has no CA bundle after %s", how)
	}
	to, err := g.real(b)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(g.at(to))
	if err != nil {
		return named(b, err)
	}
	if !holds(data, cert) {
		return fmt.Errorf("%s: it does not hold the relay's certificate after %s", b, how)
	}
	return nil
}

func (g guestFS) appendTo(p string, ca []byte) error {
	to, err := g.real(p)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(g.at(to), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.Write(append([]byte("\n"), ca...))
	return errors.Join(err, f.Close())
}

// holds says whether cert is one of the PEM certificates in bundle.
func holds(bundle []byte, cert *x509.Certificate) bool {
	for {
		var block *pem.Block
		if block, bundle = pem.Decode(bundle); block == nil {
			return false
		}
		if bytes.Equal(block.Bytes, cert.Raw) {
			return true
		}
	}
}

type asn1UTF8Value struct {
	Type  asn1.ObjectIdentifier
	Value string `asn1:"utf8"`
}

// asn1UTF8ValueSET encodes as an ASN.1 SET: encoding/asn1 picks SET for a
// slice type whose name ends in "SET".
type asn1UTF8ValueSET []asn1UTF8Value

// subjectHash is OpenSSL's X509_NAME_hash (`openssl x509 -subject_hash`): the
// first four bytes, little-endian, of the SHA-1 of the canonical subject. It
// names the c_rehash link OpenSSL looks the CA up by.
func subjectHash(cert *x509.Certificate) (string, error) {
	var seq pkix.RDNSequence
	if _, err := asn1.Unmarshal(cert.RawSubject, &seq); err != nil {
		return "", fmt.Errorf("parsing certificate subject: %w", err)
	}
	h := sha1.New() //nolint:gosec // see above
	for _, set := range seq {
		var canon asn1UTF8ValueSET
		for _, attr := range set {
			val, ok := attr.Value.(string)
			if !ok {
				continue
			}
			canon = append(canon,
				asn1UTF8Value{Type: attr.Type, Value: canonicalString(val)})
		}
		enc, err := asn1.Marshal(canon)
		if err != nil {
			return "", fmt.Errorf("encoding certificate subject: %w", err)
		}
		h.Write(enc)
	}
	s := hex.EncodeToString(h.Sum(nil))
	return s[6:8] + s[4:6] + s[2:4] + s[0:2], nil
}

// canonicalString applies OpenSSL's name canonicalization: leading and
// trailing whitespace removed, ASCII lowercased, runs of whitespace folded to
// one space.
func canonicalString(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	var inSpace bool
	for _, r := range s {
		switch {
		case r > 128:
			inSpace = false
			b.WriteRune(r)
		case unicode.IsSpace(r):
			if !inSpace {
				inSpace = true
				b.WriteRune(' ')
			}
		default:
			inSpace = false
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}
