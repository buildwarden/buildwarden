package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestScriptDestPathPreservesBaseName(t *testing.T) {
	cases := []struct {
		script   string
		wantBase string
	}{
		{"build.sh", "build.sh"},
		{"build.ps1", "build.ps1"},
		{"build.bat", "build.bat"},
		{"nested/dir/custom-build.ps1", "custom-build.ps1"},
	}
	for _, c := range cases {
		got := scriptDestPath(c.script)
		if filepath.Base(got) != c.wantBase {
			t.Errorf("scriptDestPath(%q) base = %q, want %q",
				c.script, filepath.Base(got), c.wantBase)
		}
		if filepath.Dir(got) != filepath.Clean(os.TempDir()) {
			t.Errorf("scriptDestPath(%q) dir = %q, want temp dir %q",
				c.script, filepath.Dir(got), os.TempDir())
		}
	}
}

func TestDefaultScriptNameForPlatform(t *testing.T) {
	got := defaultScriptName()
	if got == "" {
		t.Fatal("defaultScriptName() is empty")
	}
	want := "build.sh"
	if runtime.GOOS == "windows" {
		want = "build.ps1"
	}
	if got != want {
		t.Errorf("defaultScriptName() = %q, want %q on %s",
			got, want, runtime.GOOS)
	}
	if !strings.HasPrefix(got, "build.") {
		t.Errorf("defaultScriptName() = %q, want a build.* name", got)
	}
}

func TestParseInitArgs(t *testing.T) {
	// "--hold" after a value flag is its value, and a value may be empty.
	a, err := parseInitArgs([]string{
		"--gateway=192.0.2.1", "--ip", "192.0.2.2/30", "--script=b.ps1",
		"--script", "c.ps1", "--workdir", "/work", "--hold",
	})
	want := initArgs{
		gateway: "192.0.2.1", selfIP: "192.0.2.2/30", script: "c.ps1",
		workdir: "/work", hold: true,
	}
	if err != nil || a != want {
		t.Errorf("parseInitArgs = %+v, %v, want %+v", a, err, want)
	}
	a, err = parseInitArgs([]string{"--workdir=", "--gateway", "--hold"})
	if want := (initArgs{gateway: "--hold"}); err != nil || a != want {
		t.Errorf("parseInitArgs = %+v, %v, want %+v", a, err, want)
	}
}

// The unknown flag that TestParseInitArgs once expected to be ignored is an
// error since executor-initialize's INIT-6: a misspelt flag took effect as none.
func TestParseInitArgsRefuses(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--gateway=192.0.2.1", "--unknown=x"}, `unknown argument "--unknown=x"`},
		{[]string{"--hold=true"}, `unknown argument "--hold=true"`},
		{[]string{"build.sh"}, `unknown argument "build.sh"`},
		{[]string{""}, `unknown argument ""`},
		{[]string{"--gateway=192.0.2.1", "--workdir"}, "--workdir needs a value"},
	} {
		if _, err := parseInitArgs(tc.args); err == nil || err.Error() != tc.want {
			t.Errorf("%q: %v, want %s", tc.args, err, tc.want)
		}
	}
}

// A guest that takes a build address, a Windows one, is held to the same on every
// host: what addresses refuses is refused before there is anything to wait for.
func TestAddresses(t *testing.T) {
	const gw = "192.0.2.1"
	for _, tc := range []struct {
		name          string
		a             initArgs
		envGW, envIP  string
		gateway, self string // what is taken
		err, posix    string // the error, and the one where no build address is taken
	}{
		{name: "none", err: "no gateway: pass --gateway=<address> or set WARDEN_GATEWAY"},
		{name: "the flag first", a: initArgs{gateway: gw}, envGW: "192.0.2.9", gateway: gw},
		{name: "the variable", envGW: "192.0.2.9", gateway: "192.0.2.9"},
		{name: "a name", a: initArgs{gateway: "relay"}, err: `--gateway "relay" is not an IPv4 address`},
		{name: "IPv6", a: initArgs{gateway: "2001:db8::1"},
			err: `--gateway "2001:db8::1" is not an IPv4 address`},
		{name: "a bad variable", envGW: "relay", err: `WARDEN_GATEWAY "relay" is not an IPv4 address`},
		{name: "--ip", a: initArgs{gateway: gw, selfIP: "192.0.2.2/30"}, envIP: "relay",
			gateway: gw, self: "192.0.2.2/30", posix: "--ip is for Windows guests only: remove it"},
		{name: "WARDEN_IP, with no prefix length", a: initArgs{gateway: gw}, envIP: "192.0.2.2",
			gateway: gw, self: "192.0.2.2/24", posix: "WARDEN_IP is for Windows guests only: unset it"},
		{name: "--ip, a name", a: initArgs{gateway: gw, selfIP: "relay"},
			err:   `--ip "relay" is not an IPv4 address, alone or with its prefix length`,
			posix: "--ip is for Windows guests only: remove it"},
		{name: "--ip, a prefix too long", a: initArgs{gateway: gw, selfIP: "192.0.2.2/33"},
			err:   `--ip "192.0.2.2/33" is not an IPv4 address, alone or with its prefix length`,
			posix: "--ip is for Windows guests only: remove it"},
		{name: "--ip, IPv6", a: initArgs{gateway: gw, selfIP: "2001:db8::1/64"},
			err:   `--ip "2001:db8::1/64" is not an IPv4 address, alone or with its prefix length`,
			posix: "--ip is for Windows guests only: remove it"},
		// What would otherwise be PowerShell's to read.
		{name: "WARDEN_IP, a command", a: initArgs{gateway: gw}, envIP: "'; exit",
			err:   `WARDEN_IP "'; exit" is not an IPv4 address, alone or with its prefix length`,
			posix: "WARDEN_IP is for Windows guests only: unset it"},
	} {
		for _, takesIP := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, takes an address %v", tc.name, takesIP), func(t *testing.T) {
				t.Setenv("WARDEN_GATEWAY", tc.envGW)
				t.Setenv("WARDEN_IP", tc.envIP)
				want, a := tc.err, tc.a
				if tc.posix != "" && !takesIP {
					want = tc.posix
				}
				err := addresses(&a, takesIP)
				if want != "" {
					if err == nil || err.Error() != want {
						t.Errorf("%v, want %s", err, want)
					}
					return
				}
				self := ""
				if a.self.IsValid() {
					self = a.self.String()
				}
				if err != nil || a.gateway != tc.gateway || self != tc.self {
					t.Errorf("gateway %q, address %q, %v, want %q and %q", a.gateway, self, err,
						tc.gateway, tc.self)
				}
			})
		}
	}
}

// An argument that is refused is no failed step: initialize ends at once, and
// nothing is asked of a relay that would answer (INIT-43), on every system.
func TestRefusedArgumentsAskNothing(t *testing.T) {
	asked := 0
	atRelay(t, func(http.ResponseWriter, *http.Request) { asked++ })
	t.Setenv("SystemRoot", t.TempDir()) // the hosts file, should the network step run
	t.Setenv("WARDEN_GATEWAY", "")
	for _, tc := range []struct {
		envIP string
		args  []string
	}{
		{"", nil},
		{"", []string{"--gateway=relay"}},
		{"", []string{"--gateway=192.0.2.1", "--unknown"}},
		{"", []string{"--gateway=192.0.2.1", "--workdir"}},
		{"", []string{"--gateway=192.0.2.1", "--ip=relay"}},
		{"relay", []string{"--gateway=192.0.2.1"}},
	} {
		t.Setenv("WARDEN_IP", tc.envIP)
		if code := runInitialize(tc.args); code != 1 || asked != 0 {
			t.Errorf("%q with WARDEN_IP=%q: exit status %d after %d requests, want 1 and none",
				tc.args, tc.envIP, code, asked)
		}
	}
}

// A failure is one line, whatever the error: it is what the build's output shows.
func TestFailLine(t *testing.T) {
	got := failLine("setup", errors.Join(errors.New("a"), errors.New("b")))
	if want := "warden-io: setup: a; b\n"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestShellEnvScript(t *testing.T) {
	got := shellEnvScript(map[string]string{"B": "it's", "A": "1"}, "/work")
	want := "export A='1'\nexport B='it'\\''s'\ncd '/work'\n"
	if got != want {
		t.Errorf("shellEnvScript = %q, want %q", got, want)
	}
}

// A failed network step is reported although it comes before the wait for the
// relay: once that answers, so that a relay still starting does not lose it, and
// never with --hold, which has no build to report on.
func TestNetworkFailureIsReported(t *testing.T) {
	for _, tc := range []struct {
		name string
		hold bool
		want []string
	}{
		{name: "a build", want: []string{"GET /health", "GET /health",
			"POST /v1/output warden-io: network config: hosts: denied\n", "POST /v1/complete?code=1"}},
		{name: "--hold", hold: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			atRelay(t, func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				got = append(got, strings.TrimSuffix(r.Method+" "+r.RequestURI+" "+string(body), " "))
				if len(got) == 1 {
					w.WriteHeader(http.StatusServiceUnavailable)
				}
			})
			a := initArgs{gateway: "192.0.2.1", hold: tc.hold}
			if code := networkFailed(a, errors.New("hosts: denied")); code != 1 {
				t.Errorf("exit status %d, want 1", code)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("the relay was asked %q, want %q", got, tc.want)
			}
		})
	}
}

// A failure before the script reaches the relay as the build's output, and then
// as its completion; a relay that refuses the first is still told the second.
func TestReportFailure(t *testing.T) {
	var got []string
	atRelay(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.Host+r.RequestURI+" "+string(body))
		w.WriteHeader(http.StatusInternalServerError)
	})
	reportFailure("192.0.2.1", "warden-io: setup: no\n")
	want := []string{"POST 192.0.2.1:8300/v1/output warden-io: setup: no\n",
		"POST 192.0.2.1:8300/v1/complete?code=1 "}
	if !slices.Equal(got, want) {
		t.Errorf("the relay was asked %q, want %q", got, want)
	}
}
