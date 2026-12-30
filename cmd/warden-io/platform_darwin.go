//go:build darwin

package main

import (
	"crypto/sha1" // the fingerprint that security prints, not a signature
	"crypto/x509"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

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

// installCA checks that the system trusts the relay CA, then puts it where
// programs look for certificates: the System keychain and /etc/ssl/cert.pem. The
// check comes first, so that a guest without the trust is left as it was. There
// is no exclusive trust on macOS guests.
func installCA(pem []byte, cert *x509.Certificate, mode string) error {
	if mode == bootstrap.TrustExclusive {
		return errors.New("exclusive trust is not supported on macOS guests: use append")
	}
	if err := os.WriteFile(tempCA, pem, 0o644); err != nil {
		return named(tempCA, err)
	}
	defer os.Remove(tempCA)
	if err := checkTrust(tempCA); err != nil {
		return err
	}
	if err := addToKeychain(tempCA, cert); err != nil {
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

// checkTrust reports a certificate that macOS does not trust. The launcher gives
// it that trust before the guest starts (INIT-21): macOS 27.2.1 lets no program in
// a guest without a user do it, root or not. A supported way to do it here would
// replace both halves; it is the idea macos-supported-root-trust.
func checkTrust(file string) error {
	if _, err := runCommand("", "security", "verify-cert", "-c", file); err != nil {
		return fmt.Errorf("macOS does not trust the relay's certificate, which this "+
			"guest's driver makes trusted before the guest starts: "+
			"security verify-cert: %w", err)
	}
	return nil
}

// systemKeychain is where macOS's own calls look a trusted certificate up: the
// trust settings name one only by its issuer and serial number.
const systemKeychain = "/Library/Keychains/System.keychain"

// addToKeychain puts the certificate in the System keychain, with no trust
// setting. The keychain's own list decides, since adding one that is there, as
// "warden-io trust" does in a build, is an error of the tool's.
func addToKeychain(file string, cert *x509.Certificate) error {
	_, addErr := runCommand("", "security", "add-certificates", "-k", systemKeychain, file)
	held, err := runCommand("", "security", "find-certificate", "-a", "-Z", systemKeychain)
	hash := fmt.Sprintf("SHA-1 hash: %X", sha1.Sum(cert.Raw))
	if err == nil && strings.Contains(held, hash) {
		return nil
	}
	if addErr != nil {
		err = addErr // it says why the certificate is not there
	}
	if err == nil {
		err = errors.New("it does not hold the relay's certificate after " +
			"security added it")
	}
	return named(systemKeychain, err)
}

// relayWaitDiagnostic adds nothing to a failed relay wait here: the launcher
// set the address before initialize ran.
func relayWaitDiagnostic() string { return "" }
