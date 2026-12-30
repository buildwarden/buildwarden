//go:build darwin

package main

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/bootstrap"
)

// guestFiles moves what the network and trust steps write into a directory of
// the test's.
func guestFiles(t *testing.T) string {
	dir := t.TempDir()
	for v, name := range map[*string]string{
		&resolverDir: "resolver", &resolvConf: "resolv.conf",
		&systemCertPEM: "cert.pem", &tempCA: "warden-ca.pem",
	} {
		was := *v
		t.Cleanup(func() { *v = was })
		*v = filepath.Join(dir, name)
	}
	return dir
}

// commands stands in for the system's tools: each command line that run does not
// answer succeeds with no output. It returns what was run, with its input.
func commands(t *testing.T, run func(stdin, line string) (string, error)) *[]string {
	var ran []string
	was := runCommand
	t.Cleanup(func() { runCommand = was })
	runCommand = func(stdin, name string, args ...string) (string, error) {
		line := name + " " + strings.Join(args, " ")
		ran = append(ran, line+"|"+stdin)
		return run(stdin, line)
	}
	return &ran
}

const shownDNS = `<dictionary> {
  ServerAddresses : <array> {
    0 : 192.0.2.1
  }
  SupplementalMatchDomains : <array> {
    0 :
  }
}
`

func TestConfigureNetwork(t *testing.T) {
	for _, tc := range []struct {
		name  string
		shown string
		fail  bool   // scutil fails
		block string // a directory in this file's place: it cannot be written
		want  string // the error's start; "" for none
	}{
		{name: "set", shown: shownDNS},
		{name: "not taken", shown: "  No such key\n", want: dnsService + ": its DNS server is not 192.0.2.1"},
		{name: "another server", shown: strings.ReplaceAll(shownDNS, "192.0.2.1", "192.0.2.10"),
			want: dnsService + ": its DNS server"},
		{name: "scutil fails", shown: shownDNS, fail: true, want: dnsService + ": scutil: "},
		{name: "resolver file", shown: shownDNS, block: "resolver/cwd", want: "resolver/cwd: "},
		{name: "resolv.conf", shown: shownDNS, block: "resolv.conf", want: "resolv.conf: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := guestFiles(t)
			if tc.block != "" {
				if err := os.MkdirAll(filepath.Join(dir, tc.block), 0o755); err != nil {
					t.Fatal(err)
				}
				tc.want = filepath.Join(dir, tc.want)
			}
			commands(t, func(stdin, _ string) (string, error) {
				if strings.HasPrefix(stdin, "show ") {
					return tc.shown, nil
				}
				if tc.fail {
					return "", errors.New("exit status 1")
				}
				return "", nil
			})
			err := configureNetwork("192.0.2.1", netip.Prefix{})
			if tc.want == "" && err != nil ||
				tc.want != "" && (err == nil || !strings.HasPrefix(err.Error(), tc.want)) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
			if err != nil {
				return
			}
			for _, f := range []string{"resolver/artifacts", "resolver/cwd", "resolv.conf"} {
				if b, _ := os.ReadFile(filepath.Join(dir, f)); string(b) != "nameserver 192.0.2.1\n" {
					t.Errorf("%s is %q", f, b)
				}
			}
		})
	}
}

// The certificate goes into the keychain with the right opened for that one
// command and put back, whatever came of it.
func TestInstallCA(t *testing.T) {
	read := "security authorizationdb read " + trustRight + "|"
	allow := "security authorizationdb write " + trustRight + " allow|"
	restore := "security authorizationdb write " + trustRight + "|<what it was>"
	const add = "security add-trusted-cert"
	for _, tc := range []struct {
		name string
		fail string // the command line's start that fails
		want string // a part of the error; "" for none
		ran  []string
	}{
		{name: "taken", ran: []string{read, allow, add, restore}},
		{name: "refused", fail: add, want: "security add-trusted-cert: exit status 1",
			ran: []string{read, allow, add, restore}},
		// The keychain decides: where it takes the certificate without the
		// right, nothing failed.
		{name: "the right cannot be read", fail: strings.TrimSuffix(read, "|"),
			ran: []string{read, add}},
		{name: "the right stays open", fail: strings.TrimSuffix(restore, "|<what it was>") + "$",
			want: "putting com.apple.trust-settings.admin back",
			ran:  []string{read, allow, add, restore}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			guestFiles(t)
			ran := commands(t, func(_, line string) (string, error) {
				if tc.fail != "" && strings.HasPrefix(line+"$", tc.fail) {
					return "", errors.New("exit status 1")
				}
				if strings.Contains(line, " read ") {
					return "<what it was>", nil
				}
				return "", nil
			})
			err := installCA([]byte("pem\n"), nil, bootstrap.TrustAppend)
			if tc.want == "" && err != nil ||
				tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Errorf("got %v, want %q", err, tc.want)
			}
			if !slices.EqualFunc(*ran, tc.ran, strings.HasPrefix) {
				t.Errorf("ran %q, want %q", *ran, tc.ran)
			}
			// cert.pem no longer stands in for the keychain.
			if _, statErr := os.Stat(systemCertPEM); (statErr == nil) != (err == nil) {
				t.Errorf("cert.pem: %v, after %v", statErr, err)
			}
			if _, err := os.Stat(tempCA); err == nil {
				t.Error("the temporary file is left")
			}
		})
	}
}

// Exclusive stops before it changes any trust.
func TestInstallCAExclusive(t *testing.T) {
	guestFiles(t)
	ran := commands(t, func(string, string) (string, error) { return "", nil })
	err := installCA([]byte("pem"), nil, bootstrap.TrustExclusive)
	if err == nil || err.Error() != "exclusive trust is not supported on macOS guests: use append" {
		t.Errorf("got %v", err)
	}
	if _, statErr := os.Stat(systemCertPEM); len(*ran) != 0 || statErr == nil {
		t.Errorf("it changed the guest's trust: ran %q", *ran)
	}
}
