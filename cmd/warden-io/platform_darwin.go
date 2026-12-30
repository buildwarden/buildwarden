//go:build darwin

package main

import (
	"crypto/x509"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"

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

// findCABundle returns the path to the combined CA bundle for use as
// SSL_CERT_FILE and friends.
func findCABundle() string {
	if _, err := os.Stat("/etc/ssl/cert.pem"); err == nil {
		return "/etc/ssl/cert.pem"
	}
	return ""
}

// defaultScriptName is the build script fetched from the relay when the caller
// does not specify one.
func defaultScriptName() string { return "build.sh" }

// takesBuildAddress: the launcher sets a macOS guest's address before initialize
// runs.
const takesBuildAddress = false

// What the network and trust steps write, each a variable so that a test writes
// elsewhere.
var (
	resolverDir   = "/etc/resolver"
	resolvConf    = "/etc/resolv.conf"
	systemCertPEM = "/etc/ssl/cert.pem"
	tempCA        = "/tmp/warden-ca.pem"
)

// dnsService is the DNS setting initialize adds to the system's configuration.
const dnsService = "State:/Network/Service/warden/DNS"

// configureNetwork points name resolution at the relay: a resolver file for each
// of the relay's own names, for the tools that bypass mDNSResponder, resolv.conf,
// and the system's DNS setting, which it reads back.
func configureNetwork(gateway string, _ netip.Prefix) error {
	nameserver := []byte("nameserver " + gateway + "\n")
	for _, p := range []string{
		filepath.Join(resolverDir, "artifacts"),
		filepath.Join(resolverDir, "cwd"),
		resolvConf,
	} {
		if err := writeFileMkdir(p, nameserver, 0o644); err != nil {
			return named(p, err)
		}
	}
	_, setErr := runCommand(fmt.Sprintf(`d.init
d.add ServerAddresses * %s
d.add SupplementalMatchDomains * ""
set %s
`, gateway, dnsService), "scutil")
	shown, err := runCommand("show "+dnsService+"\n", "scutil")
	if err = errors.Join(setErr, err); err != nil {
		return fmt.Errorf("%s: scutil: %w", dnsService, err)
	}
	if m := dnsServer.FindStringSubmatch(shown); m == nil || m[1] != gateway {
		return fmt.Errorf("%s: its DNS server is not %s after scutil set it",
			dnsService, gateway)
	}
	return nil
}

// dnsServer finds the one server of a DNS setting as scutil shows it.
var dnsServer = regexp.MustCompile(`ServerAddresses : <array> \{\s*0 : (\S+)\s*\}`)

// wardenDataDir holds the files warden-io derives for the build (the Java
// truststore, the shell environment).
func wardenDataDir() string { return "/etc/warden" }

// bazelSystemRC is the system-wide bazelrc Bazel reads on macOS.
func bazelSystemRC() string { return "/etc/bazel.bazelrc" }

// installCA adds the relay CA to the System keychain as a trusted root, and to
// /etc/ssl/cert.pem for the programs that read that. There is no exclusive trust
// on macOS guests.
func installCA(pem []byte, _ *x509.Certificate, mode string) error {
	if mode == bootstrap.TrustExclusive {
		return errors.New("exclusive trust is not supported on macOS guests: use append")
	}
	if err := os.WriteFile(tempCA, pem, 0o644); err != nil {
		return named(tempCA, err)
	}
	defer os.Remove(tempCA)
	if err := trustRoot(tempCA); err != nil {
		return err
	}
	existing, err := os.ReadFile(systemCertPEM)
	if err != nil && !os.IsNotExist(err) {
		return named(systemCertPEM, err)
	}
	combined := append(append(existing, '\n'), pem...)
	if err := os.WriteFile(systemCertPEM, combined, 0o644); err != nil {
		return named(systemCertPEM, err)
	}
	return nil
}

// trustRight is the authorization that a change of the system's trust settings
// needs. macOS gives it by a dialog, which a guest without a user cannot answer,
// root or not.
const trustRight = "com.apple.trust-settings.admin"

// trustRoot makes the certificate in the file a trusted root of the system. For
// that one command it allows the right without a dialog, and then puts back what
// the right was: a guest whose right is left open is a failure too.
func trustRoot(file string) (err error) {
	was, authErr := runCommand("", "security", "authorizationdb", "read", trustRight)
	if authErr == nil {
		defer func() {
			if _, e := runCommand(was, "security", "authorizationdb", "write",
				trustRight); e != nil {
				err = errors.Join(err, fmt.Errorf("security authorizationdb: "+
					"putting %s back: %w", trustRight, e))
			}
		}()
		_, authErr = runCommand("", "security", "authorizationdb", "write",
			trustRight, "allow")
	}
	_, err = runCommand("", "security", "add-trusted-cert", "-d", "-r", "trustRoot",
		"-k", "/Library/Keychains/System.keychain", file)
	if err != nil {
		err = fmt.Errorf("security add-trusted-cert: %w", err)
		if authErr != nil {
			err = fmt.Errorf("%w (and security authorizationdb: %w)", err, authErr)
		}
	}
	return err
}

// relayWaitDiagnostic adds nothing to a failed relay wait here: the launcher
// set the address before initialize ran.
func relayWaitDiagnostic() string { return "" }
