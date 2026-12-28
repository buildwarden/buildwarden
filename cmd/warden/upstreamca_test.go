package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/hostroots"
)

// caCert makes a self-signed certificate and returns its DER bytes and its
// PEM encoding.
func caCert(t *testing.T, name string) (der, pemBytes []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err = x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return der, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

const caKeyBody = "SECRET-KEY-MATERIAL"

// caDirectory is the Validation plan's directory: a certificate, a
// certificate with its key, a DER .cer and a README. It returns the
// directory and the certificates a build sends from it.
func caDirectory(t *testing.T) (dir string, sent []byte) {
	t.Helper()
	dir = t.TempDir()
	_, a := caCert(t, "a")
	_, b := caCert(t, "b")
	der, _ := caCert(t, "c")
	key := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: []byte(caKeyBody)})
	write(t, dir, "a.pem", string(a))
	write(t, dir, "b.pem", string(b)+string(key))
	write(t, dir, "c.cer", string(der))
	write(t, dir, "README", "the corporate roots\n")
	return dir, append(append([]byte{}, a...), b...)
}

// caLines are the lines of caDirectory's report, in order: the per-file
// lines are those --verbose adds.
func caLines(dir string, verbose bool) []string {
	at := func(name string) string { return "upstream CA " + filepath.Join(dir, name) }
	var lines []string
	if verbose {
		lines = append(lines,
			at("README")+": not read: its name does not end in .pem, .crt or .cer",
			at("a.pem")+": 1 certificate to send")
	}
	lines = append(lines, "warning: "+at("b.pem")+": block 2 is an RSA PRIVATE KEY and is "+
		"not sent to the relay; a private key does not belong in a file of trust roots")
	if verbose {
		lines = append(lines, at("b.pem")+": 1 certificate to send; 1 block skipped")
	}
	return append(lines,
		at("c.cer")+": skipped: DER-encoded, and only PEM is read (to convert: "+
			"openssl x509 -inform der -in <file> -out <file>.pem)",
		"upstream CA "+dir+" (WARDEN_UPSTREAM_CA_CERTS): 2 certificates to send "+
			"from 2 files; 1 file skipped; 1 other entry not read")
}

// buildProject is the input of a build in a context of its own.
func buildProject(t *testing.T) *buildInput {
	t.Helper()
	return scriptIn(t.TempDir())
}

// buildLine is the arguments of a build or shell of the container driver in a
// context of its own, whose input is named in the environment.
func buildLine(t *testing.T) []string {
	t.Helper()
	dir := t.TempDir()
	nameInput(t, dir, "container")
	return []string{dir}
}

func caKeyFile(paths ...string) string {
	return "[relay]\nupstream_ca_certs = [" + strings.Join(quoteAll(paths), ", ") + "]\n"
}

func quoteAll(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = tomlString(s)
	}
	return out
}

// The variable replaces the key, split on the operating system's path-list
// separator; LoadConfig no longer adds it to the key. (This was
// TestLoadConfig_UpstreamCACertsEnv, which asserted the variable's paths
// appended to LoadConfig's result.)
func TestUpstreamCAPaths(t *testing.T) {
	sep := string(os.PathListSeparator)
	t.Run("the variable alone", func(t *testing.T) {
		inConfigFiles(t, "")
		t.Setenv(driver.CAFromEnv, "/path/to/ca.pem"+sep+"/other/ca.crt")
		cfg, err := LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.Relay.UpstreamCACerts) != 0 {
			t.Errorf("LoadConfig put the variable in the key: "+
				"%q", cfg.Relay.UpstreamCACerts)
		}
		paths, source, err := upstreamCAPaths(cfg)
		if err != nil || source != driver.CAFromEnv ||
			strings.Join(paths, "|") != "/path/to/ca.pem|/other/ca.crt" {
			t.Errorf("got %q from %s, %v", paths, source, err)
		}
	})
	t.Run("the key alone", func(t *testing.T) {
		inConfigFiles(t, caKeyFile("/my/corp-ca.pem"))
		cfg, err := LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		paths, source, err := upstreamCAPaths(cfg)
		if err != nil || source != driver.CAFromConfig ||
			strings.Join(paths, "|") != "/my/corp-ca.pem" {
			t.Errorf("got %q from %s, %v", paths, source, err)
		}
	})
	t.Run("an empty variable is not set", func(t *testing.T) {
		inConfigFiles(t, caKeyFile("/my/corp-ca.pem"))
		cfg, _ := LoadConfig()
		_, source, err := upstreamCAPaths(cfg)
		if err != nil || source != driver.CAFromConfig {
			t.Errorf("source %s, %v", source, err)
		}
	})
}

// Both set is the transitional error where the paths are used, build,
// shell and doctor, and nowhere else: clean, setup and image prepare load
// their configuration as before.
func TestUpstreamCAsBothSet(t *testing.T) {
	const msg = "WARDEN_UPSTREAM_CA_CERTS and [relay] upstream_ca_certs in "
	setup := func(t *testing.T) {
		inConfigFiles(t, caKeyFile("/etc/warden/corp.pem"))
		t.Setenv(driver.CAFromEnv, "/etc/warden/other.pem")
		t.Setenv("PATH", t.TempDir())
		t.Setenv(sourceEnv, oldCopyPath("container"))
	}
	for name, run := range map[string]func() error{
		"build": func() error { return runBuild(buildCmd, buildLine(t)) },
		"shell": func() error { return runShell(shellCmd, buildLine(t)) },
		"doctor": func() error {
			doctorCmd.SetOut(&bytes.Buffer{})
			defer doctorCmd.SetOut(nil)
			return doctorCmd.RunE(doctorCmd, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			setup(t)
			captureLog(t)
			err := run()
			var fe *driver.FixableError
			if !errors.As(err, &fe) || !strings.HasPrefix(fe.Msg, msg+configPath(t)) {
				t.Errorf("got %v, want the error %q", err, msg)
			}
		})
	}
	for name, run := range map[string]func() error{
		"clean":         func() error { return runClean(cleanCmd, nil) },
		"setup":         func() error { return setupCmd.RunE(setupCmd, nil) },
		"image prepare": func() error { return runImagePrepare(imagePrepareCmd, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			setup(t)
			captureLog(t)
			if _, err := resolveConfig(); err != nil {
				t.Fatalf("the configuration does not load: %v", err)
			}
			_ = captureStdout(t, func() {
				err := run()
				if err != nil && strings.Contains(err.Error(), driver.CAFromEnv) {
					t.Errorf("%s uses the CA paths: %v", name, err)
				}
			})
		})
	}
}

// The lines, in order after the config: line, on stderr with the prefix,
// with and without --verbose, the same with --quiet, and nothing on stdout;
// the request carries the certificates and nothing else.
func TestUpstreamCALinesOfABuild(t *testing.T) {
	for _, tc := range []struct {
		name           string
		verbose, quiet bool
	}{
		{"plain", false, false},
		{"--verbose", true, false},
		{"--quiet", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inConfigFiles(t, "")
			dir, sent := caDirectory(t)
			t.Setenv(driver.CAFromEnv, dir)
			flagVerbose, flagQuiet = tc.verbose, tc.quiet
			t.Cleanup(func() { flagVerbose, flagQuiet = false, false })
			stderr := captureLog(t)
			var req *driver.BuildRequest
			stdout := captureStdout(t, func() {
				cfg, err := announcedConfig()
				if err != nil {
					t.Fatal(err)
				}
				req, err = newRequest(cfg, linkedSel(cfg), buildProject(t))
				if err != nil {
					t.Fatal(err)
				}
			})
			want := "[warden] config: none (no --config, no WARDEN_CONFIG, no " +
				"./warden.toml): defaults apply\n"
			for _, l := range caLines(dir, tc.verbose) {
				want += "[warden] " + l + "\n"
			}
			// The host's own certificates are read after the configured
			// ones, and only --verbose counts them.
			if tc.verbose {
				want += "[warden] " + testHostRootsLine + "\n"
			}
			if stderr.String() != want {
				t.Errorf("stderr:\n%s\nwant:\n%s", stderr, want)
			}
			if stdout != "" {
				t.Errorf("stdout: %q", stdout)
			}
			if !bytes.Equal(req.UpstreamCACerts, sent) {
				t.Errorf("the request "+
					"carries:\n%s\nwant:\n%s", req.UpstreamCACerts, sent)
			}
			if bytes.Contains(req.UpstreamCACerts, []byte(caKeyBody)) {
				t.Error("the key beside a certificate is in the request")
			}
		})
	}
}

// doctor prints the same lines in its report, on stdout without the prefix,
// after its config: line, and always the count of the host's certificates,
// which it reads even when a configured path is refused; with a path a build refuses it prints BLOCKED and
// exits 1. Run in a child process, since doctor ends the process itself;
// the container driver finds a docker that answers. A blocked doctor prints
// no ok line.
func TestUpstreamCALinesOfDoctor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake docker is a shell script")
	}
	missing := filepath.Join(t.TempDir(), "roots.pem")
	noCert := t.TempDir()
	write(t, noCert, "site.pem", "not a certificate\n")
	for _, tc := range []struct {
		name, paths string
		lines       func(dir string) []string
		exit        int
	}{
		{"a directory that gives certificates", "", func(dir string) []string {
			return append(caLines(dir, false), testHostRootsLine,
				"container runtime: docker", "ok")
		}, 0},
		{"a path that does not exist", missing, func(string) []string {
			return []string{
				"upstream CA: BLOCKED: upstream CA path " + missing +
					" (from WARDEN_UPSTREAM_CA_CERTS) does not exist",
				"upstream CA: to fix: name an existing file or directory of PEM " +
					"certificates, or remove the path",
				testHostRootsLine,
				"container runtime: docker",
			}
		}, 1},
		{"a path that gives no certificate", noCert, func(string) []string {
			at := "upstream CA " + filepath.Join(noCert, "site.pem")
			return []string{
				at + ": skipped: no PEM block in it",
				"upstream CA: BLOCKED: upstream CA path " + noCert +
					" (from WARDEN_UPSTREAM_CA_CERTS) gives no certificate " +
					"to send: 1 file skipped",
				"upstream CA: to fix: put at least one well-formed PEM " +
					"certificate that warden can read in a .pem, .crt or .cer file there, or remove the path",
				testHostRootsLine,
				"container runtime: docker",
			}
		}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inConfigFiles(t, "")
			paths := tc.paths
			if paths == "" {
				paths, _ = caDirectory(t)
			}
			bin := t.TempDir()
			writeScript(t, filepath.Join(bin, "docker"), "#!/bin/sh\necho 27.3.1\n")
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			child := exec.Command(self, "-test.run=^TestDoctorChild$")
			child.Env = append(os.Environ(), doctorChildEnv+"="+oldCopyPath("container"),
				driver.CAFromEnv+"="+paths, "PATH="+bin)
			var stdout, stderr bytes.Buffer
			child.Stdout, child.Stderr = &stdout, &stderr
			err = child.Run()
			exit := 0
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				exit = ee.ExitCode()
			}
			want := doctorChildRan + "\n" +
				"config: none (no --config, no WARDEN_CONFIG, no " +
				"./warden.toml): defaults apply\n" +
				strings.Join(tc.lines(paths), "\n") + "\n"
			got := strings.TrimSuffix(stdout.String(), "PASS\n")
			if got != want || exit != tc.exit {
				t.Errorf("exit %d, stdout:\n%s\nwant exit %d, "+
					"stdout:\n%s", exit, got, tc.exit, want)
			}
			if strings.Contains(stderr.String(), "upstream CA") {
				t.Errorf("doctor put a CA line on stderr: %s", stderr.String())
			}
		})
	}
}

// A path a build cannot use stops it before the output directory or the
// work directory is made.
func TestUpstreamCAErrorsStopABuildBeforeAnythingIsMade(t *testing.T) {
	sep := string(os.PathListSeparator)
	noCert := filepath.Join(t.TempDir(), "site.key")
	if err := os.WriteFile(noCert, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY",
		Bytes: []byte(caKeyBody)}), 0o600); err != nil {
		t.Fatal(err)
	}
	_, good := caCert(t, "good")
	goodFile := filepath.Join(t.TempDir(), "good.pem")
	if err := os.WriteFile(goodFile, good, 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "roots.pem")
	for _, tc := range []struct {
		name, variable, msg string
	}{
		{"does not exist", missing, "upstream CA path " + missing +
			" (from WARDEN_UPSTREAM_CA_CERTS) does not exist"},
		{"gives no certificate", noCert, "upstream CA path " + noCert +
			" (from WARDEN_UPSTREAM_CA_CERTS) gives no certificate to send: it " +
			"holds " +
			"1 PEM block and none is a certificate that can be sent"},
		{"an empty entry", goodFile + sep, "WARDEN_UPSTREAM_CA_CERTS has an empty entry"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wd := inConfigFiles(t, "")
			t.Setenv(sourceEnv, oldCopyPath("container"))
			t.Setenv(driver.CAFromEnv, tc.variable)
			tmp := t.TempDir()
			flagTempDir, flagOutput = tmp, filepath.Join(wd, "out")
			t.Cleanup(func() { flagOutput = "" })
			captureLog(t)
			err := runBuild(buildCmd, buildLine(t))
			var fe *driver.FixableError
			if !errors.As(err, &fe) || fe.Msg != tc.msg {
				t.Fatalf("got %v, want %q", err, tc.msg)
			}
			if _, err := os.Stat(flagOutput); !os.IsNotExist(err) {
				t.Errorf("the output directory was made: %v", err)
			}
			if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
				t.Errorf("the work directory was made: %v", entries)
			}
		})
	}
}

// No configured path: nothing is printed, and the request carries no
// configured certificate, only the host's; with system_ca_bundle = false not
// those either, which --verbose says.
func TestNoUpstreamCAPath(t *testing.T) {
	inConfigFiles(t, "")
	stderr := captureLog(t)
	cfg, err := resolveConfig()
	if err != nil {
		t.Fatal(err)
	}
	req, err := newRequest(cfg, linkedSel(cfg), buildProject(t))
	if err != nil {
		t.Fatal(err)
	}
	if req.UpstreamCACerts != nil || req.HostRoots == nil || stderr.Len() != 0 {
		t.Errorf("request %q, %v, printed %q", req.UpstreamCACerts, req.HostRoots,
			stderr)
	}

	inConfigFiles(t, "[relay]\nsystem_ca_bundle = false\n")
	flagVerbose = true
	t.Cleanup(func() { flagVerbose = false })
	if cfg, err = resolveConfig(); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	req, err = newRequest(cfg, linkedSel(cfg), buildProject(t))
	if err != nil {
		t.Fatal(err)
	}
	if req.HostRoots != nil || req.UpstreamSystemCA || !strings.Contains(stderr.String(),
		"host CA certificates: not sent (system_ca_bundle = false)") {
		t.Errorf("system_ca_bundle = false: %+v, printed %q", req.HostRoots, stderr)
	}
}

// A host whose certificates cannot be read stops the build before anything is
// made, and blocks doctor; what was read with a warning does not, and the
// warning is printed on each build.
func TestHostRootsProblems(t *testing.T) {
	inConfigFiles(t, "")
	t.Setenv(sourceEnv, oldCopyPath("container"))
	t.Cleanup(func() { readHostRoots = testHostRoots })
	readHostRoots = func(string, hostroots.Unchecked, hostroots.Malformed) (*hostroots.Roots, error) {
		return nil, errors.New("no bundle")
	}
	captureLog(t)
	tmp := t.TempDir()
	flagTempDir = tmp
	err := runBuild(buildCmd, buildLine(t))
	var fe *driver.FixableError
	if !errors.As(err, &fe) || fe.Msg != "the host's CA certificates: no bundle" ||
		!strings.Contains(fe.Fix, "system_ca_bundle = false") {
		t.Errorf("a build: %v", err)
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("the work directory was made: %v", entries)
	}
	var out bytes.Buffer
	blocked, err := doctorUpstreamCAs(&out, &Config{})
	if err != nil || !blocked || !strings.Contains(out.String(),
		"host CA certificates: BLOCKED: the host's CA certificates: no bundle\n") {
		t.Errorf("doctor: blocked %v, %v:\n%s", blocked, err, &out)
	}

	readHostRoots = func(dir string, u hostroots.Unchecked, _ hostroots.Malformed) (*hostroots.Roots, error) {
		r, err := testHostRoots(dir, u, hostroots.RefuseMalformed)
		r.Warnings = []string{"warning: only the installed ones"}
		return r, err
	}
	stderr := captureLog(t)
	cfg, err := resolveConfig()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newRequest(cfg, linkedSel(cfg), buildProject(t)); err != nil {
		t.Fatal(err)
	}
	if stderr.String() != "[warden] warning: only the installed ones\n" {
		t.Errorf("printed %q", stderr)
	}
}

// system_ca_unchecked on a host that lacks a list to check its roots against:
// unset and "warn" go on, and "stop" refuses a build and a shell before
// anything is made, and blocks doctor. The host is a fake that answers as
// Windows does (driver/hostroots' TestWindowsMissingLists).
func TestSystemCAUnchecked(t *testing.T) {
	t.Cleanup(func() { readHostRoots = testHostRoots })
	const warning = "warning: not checked"
	readHostRoots = func(dir string, u hostroots.Unchecked, _ hostroots.Malformed) (*hostroots.Roots, error) {
		if u == hostroots.StopUnchecked {
			return nil, &hostroots.UncheckedError{Missing: []string{"the list"}}
		}
		r, err := testHostRoots(dir, u, hostroots.RefuseMalformed)
		r.Warnings = []string{warning}
		return r, err
	}
	for _, conf := range []string{"", "[relay]\nsystem_ca_unchecked = \"warn\"\n"} {
		inConfigFiles(t, conf)
		stderr := captureLog(t)
		cfg, err := resolveConfig()
		if err != nil {
			t.Fatal(err)
		}
		req, err := newRequest(cfg, linkedSel(cfg), buildProject(t))
		if err != nil || req.HostRoots == nil || stderr.String() != "[warden] "+warning+"\n" {
			t.Errorf("%q: %v, printed %q", conf, err, stderr)
		}
	}
	refusedCASetting(t, "[relay]\nsystem_ca_unchecked = \"stop\"\n", func(string) string {
		return "the host's CA certificates: they cannot be checked against the list, " +
			"which this host does not have"
	}, "[relay] system_ca_unchecked = \"warn\"", "upstream_ca_certs")
}

// Any other value is refused on every system, the empty string and another
// letter case included, naming the file and the key. The host is not read. A
// run that sends none of the host's roots does not use the key, and so does
// not check it (UX-08).
func TestSystemCAUncheckedRefused(t *testing.T) {
	t.Cleanup(func() { readHostRoots = testHostRoots })
	readHostRoots = func(string, hostroots.Unchecked, hostroots.Malformed) (*hostroots.Roots, error) {
		t.Error("the host's certificates were read")
		return nil, errors.New("read")
	}
	for _, value := range []string{"", "Stop", "ignore"} {
		key := "system_ca_unchecked = \"" + value + "\"\n"
		refusedCASetting(t, "[relay]\n"+key, func(file string) string {
			return "[relay] system_ca_unchecked in " + file + ": \"" + value +
				"\" is not \"warn\" or \"stop\""
		}, "\"warn\" or \"stop\"")

		inConfigFiles(t, "[relay]\nsystem_ca_bundle = false\n"+key)
		captureLog(t)
		cfg, err := resolveConfig()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := newRequest(cfg, linkedSel(cfg), buildProject(t)); err != nil {
			t.Errorf("%q with system_ca_bundle = false: %v", value, err)
		}
	}
}

// refusedCASetting runs a build, a shell and doctor's CA report with conf:
// each gives msg, for the config file's path, and a fix that has every one of
// fixes, and nothing is made.
func refusedCASetting(t *testing.T, conf string, msg func(file string) string,
	fixes ...string) {
	t.Helper()
	for name, run := range map[string]func([]string) error{
		"build": func(line []string) error { return runBuild(buildCmd, line) },
		"shell": func(line []string) error { return runShell(shellCmd, line) },
	} {
		wd := inConfigFiles(t, conf)
		t.Setenv(sourceEnv, oldCopyPath("container"))
		captureLog(t)
		tmp := t.TempDir()
		flagTempDir, flagOutput = tmp, filepath.Join(wd, "out")
		err := run(buildLine(t))
		flagOutput = ""
		var fe *driver.FixableError
		if !errors.As(err, &fe) || fe.Msg != msg(configPath(t)) {
			t.Fatalf("%s with %q: %v, want %q", name, conf, err, msg(configPath(t)))
		}
		for _, fix := range fixes {
			if !strings.Contains(fe.Fix, fix) {
				t.Errorf("%s: the fix %q does not say %q", name, fe.Fix, fix)
			}
		}
		if _, err := os.Stat(filepath.Join(wd, "out")); !os.IsNotExist(err) {
			t.Errorf("%s made the output directory: %v", name, err)
		}
		if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
			t.Errorf("%s made the work directory: %v", name, entries)
		}
	}
	inConfigFiles(t, conf)
	cfg, err := resolveConfig()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	blocked, err := doctorUpstreamCAs(&out, cfg)
	want := "host CA certificates: BLOCKED: " + msg(configPath(t)) + "\n"
	if err != nil || !blocked || !strings.HasPrefix(out.String(), want) {
		t.Errorf("doctor: blocked %v, %v:\n%s\nwant %s", blocked, err, &out, want)
	}
}

// v2Cert is a certificate of X.509 version 2, which is malformed: caCert's
// with its version changed, as nothing here looks at its signature.
func v2Cert(t *testing.T, name string) (*x509.Certificate, []byte) {
	t.Helper()
	der, _ := caCert(t, name)
	der = bytes.Replace(der, []byte{0xa0, 3, 2, 1, 2}, []byte{0xa0, 3, 2, 1, 1}, 1)
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// malformed_ca_certs, for a host and a configured path that each give one
// malformed certificate: unset and "refuse" stop a build and a shell before
// anything is made, with one error that names both, and block doctor; "skip"
// and "allow" go on. A certificate's own text is escaped wherever it is shown.
func TestMalformedCACerts(t *testing.T) {
	t.Cleanup(func() { readHostRoots = testHostRoots })
	hosts, _ := v2Cert(t, "the host's\x1b")
	const reason = "it is of X.509 version 2"
	bad := []hostroots.LeftOut{{Cert: hosts, From: "the store", Reason: reason}}
	readHostRoots = func(dir string, u hostroots.Unchecked,
		m hostroots.Malformed) (*hostroots.Roots, error) {
		if m == hostroots.RefuseMalformed {
			return nil, &hostroots.MalformedError{Certs: bad}
		}
		r, err := testHostRoots(dir, u, m)
		if m == hostroots.SkipMalformed {
			r.LeftOut = bad
			r.Warnings = []string{"warning: not sent: the host's\x1b"}
		}
		return r, err
	}
	_, mine := v2Cert(t, "mine")
	_, good := caCert(t, "good")
	file := filepath.Join(t.TempDir(), "corp.pem")
	if err := os.WriteFile(file, append(bytes.Clone(good), mine...), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{"", "malformed_ca_certs = \"refuse\"\n"} {
		inConfigFiles(t, caKeyFile(file)+key)
		t.Setenv(sourceEnv, oldCopyPath("container"))
		captureLog(t)
		tmp := t.TempDir()
		flagTempDir = tmp
		for name, err := range map[string]error{
			"build": runBuild(buildCmd, buildLine(t)),
			"shell": runShell(shellCmd, buildLine(t)),
		} {
			var fe *driver.FixableError
			if !errors.As(err, &fe) || !strings.Contains(fe.Msg, "CN=mine (SHA-256 ") ||
				!strings.Contains(fe.Msg, "from "+file+": "+reason) ||
				!strings.Contains(fe.Msg, "CN=the host's\\x1b (SHA-256 ") ||
				!strings.Contains(fe.Msg, "from the store: "+reason) ||
				!strings.Contains(fe.Fix, "[relay] malformed_ca_certs = \"skip\"") {
				t.Errorf("%s with %q: %v", name, key, err)
			}
		}
		if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
			t.Errorf("the work directory was made: %v", entries)
		}
		cfg, err := resolveConfig()
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		blocked, err := doctorUpstreamCAs(&out, cfg)
		if err != nil || !blocked ||
			!strings.Contains(out.String(), "upstream CA: BLOCKED: malformed CA certificates: CN=mine") ||
			!strings.Contains(out.String(), "host CA certificates: BLOCKED: malformed CA "+
				"certificates: CN=the host's\\x1b") {
			t.Errorf("doctor: blocked %v, %v:\n%s", blocked, err, &out)
		}
	}
	for value, sent := range map[string][]byte{
		"skip": good, "allow": append(bytes.Clone(good), mine...)} {
		inConfigFiles(t, caKeyFile(file)+"malformed_ca_certs = \""+value+"\"\n")
		stderr := captureLog(t)
		cfg, err := resolveConfig()
		if err != nil {
			t.Fatal(err)
		}
		req, err := newRequest(cfg, linkedSel(cfg), buildProject(t))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(req.UpstreamCACerts, sent) ||
			(len(req.UpstreamCALeftOut) == 1) != (value == "skip") {
			t.Errorf("%s: sends %s, leaves out %v", value, req.UpstreamCACerts,
				req.UpstreamCALeftOut)
		}
		for _, line := range []string{"block 2 skipped: a malformed CERTIFICATE (" + reason,
			"[warden] warning: not sent: the host's\\x1b\n"} {
			if strings.Contains(stderr.String(), line) != (value == "skip") {
				t.Errorf("%s: printed\n%q", value, stderr)
			}
		}
	}
}

// Any other value is refused where there are certificates to look at, the
// host's or configured ones, and not read where there are none (UX-08).
func TestMalformedCACertsRefused(t *testing.T) {
	_, good := caCert(t, "good")
	file := filepath.Join(t.TempDir(), "corp.pem")
	if err := os.WriteFile(file, good, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"", "Refuse", "warn"} {
		key := "malformed_ca_certs = \"" + value + "\"\n"
		msg := func(file string) string {
			return "[relay] malformed_ca_certs in " + file + ": \"" + value +
				"\" is not \"refuse\", \"skip\" or \"allow\""
		}
		refusedCASetting(t, "[relay]\n"+key, msg, "\"refuse\", \"skip\" or \"allow\"")

		request := func(conf string) error {
			inConfigFiles(t, conf)
			captureLog(t)
			cfg, err := resolveConfig()
			if err != nil {
				t.Fatal(err)
			}
			_, err = newRequest(cfg, linkedSel(cfg), buildProject(t))
			return err
		}
		const none = "system_ca_bundle = false\n"
		var fe *driver.FixableError
		if err := request(caKeyFile(file) + none + key); !errors.As(err, &fe) ||
			fe.Msg != msg(configPath(t)) {
			t.Errorf("%q with a configured path alone: %v", value, err)
		}
		if err := request("[relay]\n" + none + key); err != nil {
			t.Errorf("%q with no certificate at all: %v", value, err)
		}
	}
}
