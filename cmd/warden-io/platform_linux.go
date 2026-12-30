//go:build linux

package main

import (
	"crypto/x509"
	"fmt"
	"net/netip"
	"os"
	"os/exec"

	"github.com/buildwarden/buildwarden/bootstrap"
)

// scriptCommand builds the command to execute the fetched build script,
// preferring bash when available and falling back to POSIX sh.
func scriptCommand(path string) *exec.Cmd {
	shell := "/bin/sh"
	if _, err := os.Stat("/bin/bash"); err == nil {
		shell = "/bin/bash"
	}
	return exec.Command(shell, path)
}

// systemBundles are the files Linux systems keep every trusted root in, in the
// order they are looked up.
var systemBundles = []string{
	"/etc/ssl/certs/ca-certificates.crt",
	"/etc/pki/tls/certs/ca-bundle.crt",
	"/etc/ssl/cert.pem",
}

// findCABundle returns the path to the system CA bundle for use as
// SSL_CERT_FILE and friends.
func findCABundle() string { return guest.bundle() }

// defaultScriptName is the build script fetched from the relay when the caller
// does not specify one.
func defaultScriptName() string { return "build.sh" }

// takesBuildAddress: the launcher, or the relay's lease, sets a Linux guest's
// address before initialize runs.
const takesBuildAddress = false

func configureNetwork(gateway string, _ netip.Prefix) error {
	// Write resolv.conf pointing DNS at the relay gateway
	resolv := fmt.Sprintf("nameserver %s\n", gateway)
	if err := os.WriteFile("/etc/resolv.conf", []byte(resolv), 0644); err != nil {
		return fmt.Errorf("writing resolv.conf: %w", err)
	}

	return nil
}

// wardenDataDir holds the files warden-io derives for the build (the Java
// truststore, the shell environment).
func wardenDataDir() string { return "/etc/warden" }

// bazelSystemRC is the system-wide bazelrc Bazel reads on Linux.
func bazelSystemRC() string { return "/etc/bazel.bazelrc" }

// installCA installs the relay CA as a system root: exclusively (the only
// root) or appended to the existing ones. See bootstrap.Trust*.
func installCA(pem []byte, cert *x509.Certificate, mode string) error {
	if err := guest.write(wardenCAPath, pem, 0o644); err != nil {
		return err
	}
	if mode == bootstrap.TrustExclusive {
		return guest.exclusive(pem, cert)
	}
	return guest.appendCA(pem, cert)
}

// relayWaitDiagnostic adds nothing to a failed relay wait here: the launcher
// set the address before initialize ran.
func relayWaitDiagnostic() string { return "" }
