package hostroots

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Go's own variables and places for a Linux host's CA certificates
// (crypto/x509, root_unix.go and root_linux.go).
const (
	certFileEnv = "SSL_CERT_FILE"
	certDirEnv  = "SSL_CERT_DIR"
)

var bundlePlaces = []string{
	"/etc/ssl/certs/ca-certificates.crt",                // Debian, Ubuntu, Gentoo
	"/etc/pki/tls/certs/ca-bundle.crt",                  // Fedora, RHEL 6
	"/etc/ssl/ca-bundle.pem",                            // openSUSE
	"/etc/pki/tls/cacert.pem",                           // OpenELEC
	"/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem", // CentOS, RHEL 7
	"/etc/ssl/cert.pem",                                 // Alpine
}

// readBundles reads a Linux host's CA certificates: those of the first
// bundle of places that exists or, where SSL_CERT_FILE or SSL_CERT_DIR is
// set, what they name and nothing else. A variable's path that cannot be
// read is an error (GLOBAL-10).
func readBundles(getenv func(string) string, places []string, now time.Time) (*Roots, error) {
	b := newBuilder(now)
	file, dirs := getenv(certFileEnv), getenv(certDirEnv)
	if file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", certFileEnv, err)
		}
		b.addPEM(data, file, nil)
	}
	if dirs != "" {
		for _, dir := range strings.Split(dirs, ":") {
			if err := b.addDir(dir); err != nil {
				return nil, fmt.Errorf("%s: %w", certDirEnv, err)
			}
		}
	}
	if file != "" || dirs != "" {
		return &b.Roots, nil
	}
	for _, p := range places {
		data, err := os.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		b.addPEM(data, p, nil)
		return &b.Roots, nil
	}
	return nil, fmt.Errorf("there is no bundle at %s", strings.Join(places, ", "))
}

// addDir takes the certificates of every regular file of dir, links
// followed.
func (b *builder) addDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		info, err := os.Stat(p)
		if err == nil && !info.Mode().IsRegular() {
			continue
		}
		var data []byte
		if err == nil {
			data, err = os.ReadFile(p)
		}
		if err != nil {
			b.LeftOut = append(b.LeftOut, LeftOut{Name: p, From: dir,
				Reason: "it cannot be read: " + err.Error()})
			continue
		}
		b.addPEM(data, p, nil)
	}
	return nil
}
