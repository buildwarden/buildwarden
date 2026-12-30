//go:build windows

package main

import (
	"crypto/x509"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/bootstrap"
)

func TestScriptCommandRouting(t *testing.T) {
	tests := []struct {
		path     string
		wantExe  string // substring expected in Args[0]
		wantFlag string // substring expected somewhere in Args
	}{
		{`C:\warden\build.ps1`, "powershell", "-File"},
		{`C:\warden\build.cmd`, "cmd", "/c"},
		{`C:\warden\build.bat`, "cmd", "/c"},
		{`C:\warden\BUILD.PS1`, "powershell", "-File"}, // case-insensitive
		{`C:\warden\build`, "powershell", "-File"},     // default
	}

	for _, tt := range tests {
		cmd := scriptCommand(tt.path)
		if !strings.Contains(strings.ToLower(cmd.Args[0]), tt.wantExe) {
			t.Errorf("scriptCommand(%q): Args[0] = %q, want substring %q",
				tt.path, cmd.Args[0], tt.wantExe)
		}
		joined := strings.Join(cmd.Args, " ")
		if !strings.Contains(joined, tt.wantFlag) {
			t.Errorf("scriptCommand(%q): Args = %v, want flag %q",
				tt.path, cmd.Args, tt.wantFlag)
		}
		found := false
		for _, a := range cmd.Args {
			if a == tt.path {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("scriptCommand(%q): script path not in Args %v",
				tt.path, cmd.Args)
		}
	}
}

func TestWardenCABundlePath(t *testing.T) {
	t.Setenv("ProgramData", `C:\ProgramData`)
	got := wardenCABundlePath()
	if !strings.HasSuffix(got, `warden-ca.pem`) {
		t.Errorf("wardenCABundlePath() = %q, want suffix warden-ca.pem", got)
	}
	if !strings.Contains(got, "warden") {
		t.Errorf("wardenCABundlePath() = %q, want it under a warden dir", got)
	}
}

func TestSplitCIDR(t *testing.T) {
	cases := []struct {
		in         string
		wantIP     string
		wantPrefix string
	}{
		{"192.0.2.2/30", "192.0.2.2", "30"},
		{"192.168.1.5/24", "192.168.1.5", "24"},
		{"192.0.2.2", "192.0.2.2", "24"}, // bare address defaults to /24
	}
	for _, c := range cases {
		ip, prefix, err := splitCIDR(c.in)
		if err != nil || ip != c.wantIP || prefix != c.wantPrefix {
			t.Errorf("splitCIDR(%q) = (%q, %q), want (%q, %q)",
				c.in, ip, prefix, c.wantIP, c.wantPrefix)
		}
	}
	for _, bad := range []string{"relay", "192.0.2.2/33", "2001:db8::1/64", "'; exit"} {
		if _, _, err := splitCIDR(bad); err == nil {
			t.Errorf("splitCIDR(%q) is no error", bad)
		}
	}
}

// A rewrite keeps the other lines as they are and adds no empty one, however
// often it runs, and gives a last line without a newline one.
func TestWriteRelayHostsEntries(t *testing.T) {
	const relay = "192.0.2.1\tartifacts # warden-io\n192.0.2.1\tcwd # warden-io\n"
	for _, tc := range []struct{ name, was, want string }{
		{"none", "", relay},
		{"CRLF", "# a\r\n198.51.100.7 x\r\n", "# a\r\n198.51.100.7 x\r\n" + relay},
		{"no newline at the end", "198.51.100.7 x", "198.51.100.7 x\n" + relay},
		{"an earlier relay", "198.51.100.7 x\n\n192.0.2.9\tcwd # warden-io\n", "198.51.100.7 x\n\n" + relay},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("SystemRoot", t.TempDir())
			if err := writeFileMkdir(hostsFilePath(), []byte(tc.was), 0o644); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := writeRelayHostsEntries("192.0.2.1"); err != nil {
					t.Fatal(err)
				}
				got, err := os.ReadFile(hostsFilePath())
				if err != nil || string(got) != tc.want {
					t.Fatalf("the file is %q (%v), want %q", got, err, tc.want)
				}
			}
		})
	}
}

// ifLine is one interface as interfacesQuery prints it.
func ifLine(name, dns, addrs, via string) string {
	return strings.Join([]string{name, dns, addrs, via}, "\t") + "\r\n"
}

func TestCheckInterfaces(t *testing.T) {
	const gw = "192.0.2.1"
	for _, tc := range []struct {
		name, out, ip string
		want          string // a part of the error, "" for none
	}{
		{"leased", ifLine("Ethernet", gw, "192.0.2.2/30", gw), "", ""},
		{"no interface is up", "", "", ""},
		{"no interface is up, with an address", "", "192.0.2.2", ""},
		{"another DNS server", ifLine("Ethernet", "8.8.8.8", "192.0.2.2/30", gw), "",
			`DNS server of Ethernet: it is "8.8.8.8"`},
		{"a second DNS server", ifLine("Ethernet", gw+",8.8.8.8", "", ""), "", "DNS server of Ethernet"},
		{"one of two", ifLine("A", gw, "", "") + ifLine("B", "", "", ""), "", "DNS server of B"},
		{"placed", ifLine("A", gw, "198.51.100.7/8", "") + ifLine("B", gw, "192.0.2.2/30", gw), "192.0.2.2", ""},
		{"not placed", ifLine("Ethernet", gw, "198.51.100.7/8", gw), "192.0.2.2", "address 192.0.2.2/30"},
		{"no route", ifLine("Ethernet", gw, "192.0.2.2/30", ""), "192.0.2.2", "address 192.0.2.2/30"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkInterfaces(parseInterfaces(tc.out), gw, tc.ip, "30")
			if tc.want == "" && err != nil ||
				tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Errorf("got %v, want %q", err, tc.want)
			}
		})
	}
}

// commands stands in for the system's tools: run is given each command line and
// answers for it.
func commands(t *testing.T, run func(line string) (string, error)) {
	was := runCommand
	t.Cleanup(func() { runCommand = was })
	runCommand = func(_, name string, args ...string) (string, error) {
		return run(name + " " + strings.Join(args, " "))
	}
}

// The network step is judged by what is there afterwards, and names what is not.
func TestConfigureNetwork(t *testing.T) {
	t.Setenv("SystemRoot", t.TempDir())
	if err := writeFileMkdir(hostsFilePath(), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	state := ifLine("Ethernet", "192.0.2.1", "192.0.2.2/30", "192.0.2.1")
	var setErr error
	commands(t, func(line string) (string, error) {
		if strings.HasSuffix(line, interfacesQuery) {
			return state, nil
		}
		return "", setErr
	})
	setErr = errors.New("an interface that is down refused")
	if err := configureNetwork("192.0.2.1", "192.0.2.2/30"); err != nil {
		t.Errorf("everything is as it must be, and yet: %v", err)
	}
	state = ifLine("Ethernet", "", "", "")
	if err := configureNetwork("192.0.2.1", ""); err == nil ||
		!strings.Contains(err.Error(), "Ethernet") || !strings.Contains(err.Error(), "refused") {
		t.Errorf("%v, want the interface and why", err)
	}
	// A directory in the file's place is a hosts file that cannot be written.
	t.Setenv("SystemRoot", t.TempDir())
	if err := os.MkdirAll(hostsFilePath(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := configureNetwork("192.0.2.1", ""); err == nil ||
		!strings.HasPrefix(err.Error(), hostsFilePath()+": ") {
		t.Errorf("%v, want an error of the hosts file", err)
	}
}

func TestInstallCA(t *testing.T) {
	t.Setenv("ProgramData", t.TempDir())
	cert := &x509.Certificate{Raw: []byte("der")}
	var add, store error
	ran := 0
	commands(t, func(line string) (string, error) {
		ran++
		if strings.Contains(line, "-addstore") {
			return "", add
		}
		return "", store
	})
	// Exclusive stops before it changes any trust.
	if err := installCA([]byte("pem"), cert, bootstrap.TrustExclusive); err == nil ||
		err.Error() != "exclusive trust is not supported on Windows guests: use append" {
		t.Errorf("exclusive: %v", err)
	}
	if ran != 0 || findCABundle() != "" {
		t.Error("exclusive changed the guest's trust")
	}
	if err := installCA([]byte("pem"), cert, bootstrap.TrustAppend); err != nil || findCABundle() == "" {
		t.Errorf("append: %v, bundle %q", err, findCABundle())
	}
	add = errors.New("access is denied")
	if err := installCA([]byte("pem"), cert, bootstrap.TrustAppend); err != nil {
		t.Errorf("the store holds the certificate, and yet: %v", err)
	}
	store = errors.New("not found")
	if err := installCA([]byte("pem"), cert, bootstrap.TrustAppend); err == nil ||
		!strings.HasPrefix(err.Error(), "certutil.exe: ") || !strings.Contains(err.Error(), "access is denied") {
		t.Errorf("%v, want certutil's own reason", err)
	}
}

// TestRenderNICAddrs covers the failed relay wait's diagnostic: a leased
// address, Windows' self-assigned WellKnown one (no lease), and none at all.
func TestRenderNICAddrs(t *testing.T) {
	const noLease = "WellKnown, no DHCP lease from the relay"
	for _, tc := range []struct {
		name, out, want string
	}{
		{
			name: "leased",
			out: "Ethernet\t100.64.0.2\tDhcp\r\n" +
				"Loopback Pseudo-Interface 1\t127.0.0.1\tWellKnown\r\n",
			want: "Ethernet has 100.64.0.2 (Dhcp)",
		},
		{
			name: "wellknown",
			out:  "Ethernet\t169.254.12.34\tWellKnown\r\n",
			want: "Ethernet has 169.254.12.34 (" + noLease + ")",
		},
		{
			name: "missing",
			out:  "Loopback Pseudo-Interface 1\t127.0.0.1\tWellKnown\r\n",
			want: "no IPv4 address on any interface",
		},
		{
			name: "two",
			out:  "Ethernet\t169.254.1.2\tWellKnown\nEthernet 2\t192.0.2.5\tManual\n",
			want: "Ethernet has 169.254.1.2 (" + noLease + "); " +
				"Ethernet 2 has 192.0.2.5 (Manual)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := renderNICAddrs(parseNICAddrs(tc.out)); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
