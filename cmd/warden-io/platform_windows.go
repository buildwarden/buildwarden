//go:build windows

package main

import (
	"crypto/sha1" //nolint:gosec // the name certutil finds a certificate by
	"crypto/x509"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/buildwarden/buildwarden/bootstrap"
)

// wardenCADir is where the relay CA is written on Windows guests. Tools that
// bypass the system trust store (conda, pip, openssl-based) read the PEM here
// via the SSL_CERT_FILE / REQUESTS_CA_BUNDLE / ... environment variables.
func wardenCADir() string {
	if pd := os.Getenv("ProgramData"); pd != "" {
		return filepath.Join(pd, "warden")
	}
	return `C:\ProgramData\warden`
}

func wardenCABundlePath() string {
	return filepath.Join(wardenCADir(), "warden-ca.pem")
}

// takesBuildAddress: a launcher may give a Windows guest's address with --ip.
const takesBuildAddress = true

// configureNetwork points the guest at the relay: the relay's own names in the
// hosts file, and the relay as the DNS server of every interface. With selfIP
// ("192.0.2.2/30") it also gives the first physical interface that is up that
// address and a default route through the gateway; without, the NIC keeps the
// lease the relay serves on the build link, which is what warden's own launcher
// (warden-run.ps1) relies on.
//
// The step is judged by what is there afterwards, not by each command: a setting
// that an interface which is down, or already right, refuses is no failure.
func configureNetwork(gateway, selfIP string) error {
	ip, prefix := "", ""
	if selfIP != "" {
		var err error
		if ip, prefix, err = splitCIDR(selfIP); err != nil {
			return err
		}
	}

	// The relay serves its control endpoints on the magic hostnames
	// "artifacts" (ca.pem, heartbeat, exit, artifact POST) and "cwd"
	// (build script + context). They are looked up here before the DNS client
	// has taken the servers below.
	if err := writeRelayHostsEntries(gateway); err != nil {
		return named(hostsFilePath(), err)
	}

	set := fmt.Sprintf("Get-DnsClientServerAddress -AddressFamily IPv4 | "+
		"ForEach-Object { Set-DnsClientServerAddress "+
		"-InterfaceIndex $_.InterfaceIndex "+
		"-ServerAddresses '%s' -ErrorAction SilentlyContinue }; ", gateway)
	if ip != "" {
		set = fmt.Sprintf("$if = Get-NetAdapter -Physical | "+
			"Where-Object Status -eq 'Up' | Select-Object -First 1; "+
			"if (-not $if) { $if = Get-NetAdapter | "+
			"Select-Object -First 1 }; "+
			"New-NetIPAddress -InterfaceIndex $if.ifIndex "+
			"-IPAddress '%s' -PrefixLength %s "+
			"-DefaultGateway '%s' -ErrorAction SilentlyContinue | Out-Null; ",
			ip, prefix, gateway) + set
	}
	_, setErr := powershell(set)
	out, err := powershell(interfacesQuery)
	if err != nil {
		return fmt.Errorf("reading the interfaces' settings: %w", err)
	}
	if err := checkInterfaces(parseInterfaces(out), gateway, ip, prefix); err != nil {
		if setErr != nil {
			err = fmt.Errorf("%w (powershell.exe: %w)", err, setErr)
		}
		return err
	}
	return nil
}

// powershell runs the script and returns what it writes.
func powershell(script string) (string, error) {
	return runCommand("", "powershell.exe", "-NoProfile", "-NonInteractive",
		"-Command", script)
}

// interfacesQuery prints each interface that is up, one to a line: its name, its
// IPv4 DNS servers, its addresses and the next hops of its default routes,
// separated by tabs, each list by commas. Get-NetAdapter leaves out loopback. A
// cmdlet that is missing fails the query, and is not read as no interface.
const interfacesQuery = "$ErrorActionPreference = 'Stop'; " +
	"Get-NetAdapter | Where-Object Status -eq 'Up' | ForEach-Object { " +
	"$q = @{ InterfaceIndex = $_.ifIndex; ErrorAction = 'SilentlyContinue' }; " +
	"$dns = (Get-DnsClientServerAddress -AddressFamily IPv4 @q).ServerAddresses; " +
	"$ip = Get-NetIPAddress -AddressFamily IPv4 @q | " +
	"ForEach-Object { '{0}/{1}' -f $_.IPAddress, $_.PrefixLength }; " +
	"$via = (Get-NetRoute -DestinationPrefix '0.0.0.0/0' @q).NextHop; " +
	"($_.Name, ($dns -join ','), ($ip -join ','), ($via -join ',')) -join [char]9 }"

// netInterface is one interface as interfacesQuery prints it.
type netInterface struct {
	name            string
	dns, addrs, via []string
}

func parseInterfaces(out string) []netInterface {
	var ifs []netInterface
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(f) != 4 {
			continue
		}
		ifs = append(ifs, netInterface{name: f[0], dns: strings.Split(f[1], ","),
			addrs: strings.Split(f[2], ","), via: strings.Split(f[3], ",")})
	}
	return ifs
}

// checkInterfaces holds the interfaces that are up to what configureNetwork is
// to leave: the gateway as each one's DNS server, and, given an address, one that
// holds it with a default route through the gateway. With none up it says
// nothing: the relay wait that follows then fails, and names the addresses.
func checkInterfaces(ifs []netInterface, gateway, ip, prefix string) error {
	placed := ip == "" || len(ifs) == 0
	for _, i := range ifs {
		if !slices.Equal(i.dns, []string{gateway}) {
			return fmt.Errorf("DNS server of %s: it is %q and not %s", i.name,
				strings.Join(i.dns, ","), gateway)
		}
		placed = placed || slices.Contains(i.addrs, ip+"/"+prefix) &&
			slices.Contains(i.via, gateway)
	}
	if !placed {
		return fmt.Errorf("address %s/%s: no interface has it with a default route "+
			"through %s", ip, prefix, gateway)
	}
	return nil
}

// splitCIDR splits "192.0.2.2/30" into ("192.0.2.2", "30"). A bare address
// without a prefix defaults to /24.
func splitCIDR(cidr string) (ip, prefix string, err error) {
	if !strings.Contains(cidr, "/") {
		cidr += "/24"
	}
	p, err := netip.ParsePrefix(cidr)
	if err != nil || !p.Addr().Is4() {
		return "", "", fmt.Errorf("the build address %q is not an IPv4 address", cidr)
	}
	return p.Addr().String(), strconv.Itoa(p.Bits()), nil
}

// relayHostnames are the magic hosts the relay serves the build agent on.
// warden-io reaches them over HTTP (port 80), which the relay VM's iptables
// transparently redirects to the relay process.
var relayHostnames = []string{"artifacts", "cwd"}

// hostsFilePath returns the Windows hosts file path.
func hostsFilePath() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", "drivers", "etc", "hosts")
}

// writeRelayHostsEntries maps the relay magic hostnames to the relay/gateway
// IP in the Windows hosts file. It rewrites its own managed lines each call
// (idempotent) and preserves all other content. Requires admin (the boot task
// runs as SYSTEM).
func writeRelayHostsEntries(gateway string) error {
	const marker = "# warden-io"
	path := hostsFilePath()

	existing, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	var b strings.Builder
	// Lines gives no empty line after a file's last newline, so a rewrite adds
	// none (INIT-14); a last line without a newline is given one.
	for line := range strings.Lines(string(existing)) {
		if strings.Contains(line, marker) {
			continue // drop a prior managed entry
		}
		b.WriteString(strings.TrimSuffix(line, "\n"))
		b.WriteString("\n")
	}
	for _, name := range relayHostnames {
		fmt.Fprintf(&b, "%s\t%s %s\n", gateway, name, marker)
	}
	return os.WriteFile(path, []byte(b.String()), 0644)
}

// wardenDataDir holds the files warden-io derives for the build (the Java
// truststore, the shell environment).
func wardenDataDir() string { return wardenCADir() }

// bazelSystemRC is the system-wide bazelrc Bazel reads on Windows.
func bazelSystemRC() string {
	return filepath.Join(filepath.Dir(wardenCADir()), "bazel.bazelrc")
}

// installCA writes the relay's per-build CA to a known path (for tools that
// read an explicit bundle) and imports it into the machine Root store via
// certutil so Schannel-based tooling trusts the MITM CA. What counts is that the
// store then holds the certificate. There is no exclusive trust on Windows
// guests.
func installCA(pem []byte, cert *x509.Certificate, mode string) error {
	if mode == bootstrap.TrustExclusive {
		return errors.New("exclusive trust is not supported on Windows guests: use append")
	}
	bundle := wardenCABundlePath()
	if err := writeFileMkdir(bundle, pem, 0o644); err != nil {
		return named(bundle, err)
	}
	_, addErr := runCommand("", "certutil.exe", "-addstore", "-f", "Root", bundle)
	id := fmt.Sprintf("%x", sha1.Sum(cert.Raw)) //nolint:gosec // how certutil names one
	if _, err := runCommand("", "certutil.exe", "-store", "Root", id); err != nil {
		if addErr != nil {
			err = addErr
		}
		return fmt.Errorf("certutil.exe: the machine's Root store does not hold the "+
			"certificate: %w", err)
	}
	return nil
}

// findCABundle returns the path to the written CA bundle if it exists, for use
// as SSL_CERT_FILE and friends.
func findCABundle() string {
	if bundle := wardenCABundlePath(); fileExists(bundle) {
		return bundle
	}
	return ""
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// scriptCommand builds the command to execute the fetched build script,
// selected by extension: .ps1 via PowerShell, .cmd/.bat via cmd, and anything
// else defaulting to PowerShell.
func scriptCommand(path string) *exec.Cmd {
	switch {
	case strings.HasSuffix(strings.ToLower(path), ".cmd"),
		strings.HasSuffix(strings.ToLower(path), ".bat"):
		return exec.Command("cmd.exe", "/c", path)
	default:
		return exec.Command("powershell.exe",
			"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", path)
	}
}

// defaultScriptName is the build script fetched from the relay when the caller
// does not specify one. Windows guests default to a PowerShell script.
func defaultScriptName() string { return "build.ps1" }

// nicAddr is one IPv4 address on a guest interface and how Windows got it
// (Get-NetIPAddress's PrefixOrigin: Dhcp, Manual, WellKnown, ...).
type nicAddr struct {
	alias, ip, origin string
}

// relayWaitDiagnostic names the guest's IPv4 addresses and their origin, so
// a failed relay wait on a NIC that got no lease from the relay says so.
func relayWaitDiagnostic() string {
	const query = "Get-NetIPAddress -AddressFamily IPv4 | ForEach-Object { " +
		"'{0}{3}{1}{3}{2}' -f $_.InterfaceAlias, $_.IPAddress, $_.PrefixOrigin, " +
		"[char]9 }"
	out, err := powershell(query)
	if err != nil {
		return fmt.Sprintf("IPv4 addresses unavailable: %s", err)
	}
	return renderNICAddrs(parseNICAddrs(out))
}

// parseNICAddrs reads relayWaitDiagnostic's tab-separated query output,
// skipping loopback addresses and malformed lines.
func parseNICAddrs(out string) []nicAddr {
	var addrs []nicAddr
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(f) != 3 || strings.HasPrefix(f[1], "127.") {
			continue
		}
		addrs = append(addrs, nicAddr{alias: f[0], ip: f[1], origin: f[2]})
	}
	return addrs
}

// renderNICAddrs renders the addresses for a failed relay wait. A WellKnown
// 169.254 address is Windows' self-assigned one: the NIC got no lease.
func renderNICAddrs(addrs []nicAddr) string {
	if len(addrs) == 0 {
		return "no IPv4 address on any interface"
	}
	parts := make([]string, 0, len(addrs))
	for _, a := range addrs {
		origin := a.origin
		if origin == "WellKnown" && strings.HasPrefix(a.ip, "169.254.") {
			origin += ", no DHCP lease from the relay"
		}
		parts = append(parts,
			fmt.Sprintf("%s has %s (%s)", a.alias, a.ip, origin))
	}
	return strings.Join(parts, "; ")
}
