package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
	"github.com/buildwarden/buildwarden/driver/registry"
)

// The tests install the contract's fake, built at several versions: a driver's
// version is in its file, as a real one's is.

var fakes struct {
	sync.Mutex
	files map[string]string
}

// fakeDriver is the file of the fake at version.
func fakeDriver(t *testing.T, version string) string {
	t.Helper()
	fakes.Lock()
	defer fakes.Unlock()
	if f := fakes.files[version]; f != "" {
		return f
	}
	file := filepath.Join(testBinDir, "fakes", version, driverFileName("fake", isWindows))
	cmd := exec.Command(goCommand(), "build", "-ldflags", "-X main.version="+version, "-o",
		file, "github.com/buildwarden/buildwarden/conformance/driver/fake")
	cmd.Dir = filepath.Dir(filepath.Dir(goldenDir)) // cmd/warden: a test may have left it
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the fake %s: %v\n%s", version, err, out)
	}
	if fakes.files == nil {
		fakes.files = map[string]string{}
	}
	fakes.files[version] = file
	return file
}

// installBox is a registry in a directory, an empty folder to install into and
// a PATH of one empty directory.
type installBox struct {
	t                   *testing.T
	reg, folder, onPATH string
	log                 *bytes.Buffer
}

func newInstallBox(t *testing.T) *installBox {
	t.Helper()
	fakeDriver(t, "1.0.0") // while PATH still has go
	fakeDriver(t, "1.1.0")
	root := t.TempDir()
	b := &installBox{t: t, reg: filepath.Join(root, "registry"),
		folder: filepath.Join(root, "drivers"), onPATH: inDriverDir(t, ""),
		log: captureLog(t)}
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	t.Setenv("LOCALAPPDATA", filepath.Join(root, "cache"))
	t.Setenv(envDriverDir, b.folder)
	t.Setenv(envRegistries, b.reg)
	return b
}

// as makes warden the version v for the test.
func (b *installBox) as(v string) {
	was := version
	version = v
	b.t.Cleanup(func() { version = was })
}

// entry puts file in the registry reg and returns its entry, which is what the
// file says of itself, less what change changes.
func (b *installBox) entry(reg, file string, change map[string]any) map[string]any {
	b.t.Helper()
	out, err := exec.Command(file, "describe").Output()
	if err != nil {
		b.t.Fatal(err)
	}
	var says map[string]any
	if err := json.Unmarshal(out, &says); err != nil {
		b.t.Fatal(err)
	}
	e := map[string]any{}
	for _, m := range []string{"name", "version", "spec_version", "host", "guests",
		"external"} {
		if v, ok := says[m]; ok {
			e[m] = v
		}
	}
	digest, err := fileSHA256(file)
	if err != nil {
		b.t.Fatal(err)
	}
	at := fmt.Sprintf("files/%s-%s", e["name"], e["version"])
	b.put(filepath.Join(reg, filepath.FromSlash(at)), file)
	e["location"] = "../" + at + "#sha256:" + digest
	for k, v := range change {
		if v == nil {
			delete(e, k)
		} else {
			e[k] = v
		}
	}
	return e
}

func (b *installBox) put(to, file string) string {
	b.t.Helper()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := copyFile(file, to, 0o755); err != nil {
		b.t.Fatal(err)
	}
	return to
}

// list makes the entries what the registry reg says of name.
func (b *installBox) list(reg, name string, entries ...map[string]any) {
	b.t.Helper()
	data, err := json.Marshal(map[string]any{"registry_version": 1, "name": name,
		"entries": append([]map[string]any{}, entries...)})
	if err != nil {
		b.t.Fatal(err)
	}
	dir := filepath.Join(reg, "drivers")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		b.t.Fatal(err)
	}
	write(b.t, dir, name+".json", string(data))
}

// fakesListed lists the fake at each of versions.
func (b *installBox) fakesListed(versions ...string) {
	b.t.Helper()
	var es []map[string]any
	for _, v := range versions {
		es = append(es, b.entry(b.reg, fakeDriver(b.t, v), nil))
	}
	b.list(b.reg, "fake", es...)
}

// run runs warden driver args and returns its stdout, its own lines without the
// prefix and the config line, and its error.
func (b *installBox) run(args ...string) (string, []string, error) {
	b.t.Helper()
	b.log.Reset()
	out, err := runWarden(b.t, append([]string{"driver"}, args...)...)
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(b.log.String()), "\n") {
		l = strings.TrimPrefix(l, "[warden] ")
		if l != "" && !strings.HasPrefix(l, "config: ") {
			lines = append(lines, l)
		}
	}
	return out, lines, err
}

// says runs warden driver args, which succeeds and prints these lines of its own.
func (b *installBox) says(args []string, want ...string) string {
	b.t.Helper()
	out, lines, err := b.run(args...)
	if err != nil {
		b.t.Fatalf("warden driver %v: %v\n%s", args, err, strings.Join(lines, "\n"))
	}
	if got := strings.Join(lines, "\n"); got != strings.Join(want, "\n") {
		b.t.Errorf("warden driver %v says\n%s\nwant\n%s", args, got, strings.Join(want, "\n"))
	}
	return out
}

func (b *installBox) installedFile(name string) string {
	return filepath.Join(b.folder, driverFileName(name, isWindows))
}

// holds checks that the folder has these files, by the version of each, and
// nothing else but its lock.
func (b *installBox) holds(files map[string]string) {
	b.t.Helper()
	entries, err := os.ReadDir(b.folder)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		b.t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range entries {
		if e.Name() == lockName {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(e.Name(), driverPrefix), ".exe")
		bin, err := describeDriver(&foundDriver{Name: name,
			Path: filepath.Join(b.folder, e.Name())}, time.After)
		if err != nil {
			got[e.Name()] = err.Error()
			continue
		}
		got[name] = bin.desc.Version
	}
	if fmt.Sprint(got) != fmt.Sprint(files) {
		b.t.Errorf("the folder has %v, want %v", got, files)
	}
}

const thisPlatform = runtime.GOOS + "/" + runtime.GOARCH

// Installed from a directory, with each line it prints; again, which changes
// nothing; by number, which replaces it; and removed.
func TestDriverInstallFromDirectory(t *testing.T) {
	b := newInstallBox(t)
	b.fakesListed("1.0.0", "1.1.0")
	file := b.installedFile("fake")
	from := func(v string) string {
		return "copying fake " + v + " for " + thisPlatform + " from " +
			filepath.Join(b.reg, "files", "fake-"+v)
	}
	b.says([]string{"install", "fake@1.0.0"}, "registry: "+b.reg, from("1.0.0"),
		"installed fake 1.0.0: "+file)
	b.holds(map[string]string{"fake": "1.0.0"})

	const already = "fake 1.0.0 is already installed: warden driver upgrade fake installs a " +
		"newer one"
	b.says([]string{"install", "fake"}, already) // and not 1.1.0
	b.says([]string{"install", "fake@1.0.0"}, already)
	b.holds(map[string]string{"fake": "1.0.0"})

	b.says([]string{"install", "fake@1.1.0"}, "registry: "+b.reg, from("1.1.0"),
		"installed fake 1.1.0: "+file)
	b.holds(map[string]string{"fake": "1.1.0"})

	_, _, err := b.run("uninstall", "fake@1.0.0")
	wantFixable(t, err, "fake 1.1.0 is installed, not 1.0.0",
		"warden driver uninstall fake removes it")
	b.says([]string{"uninstall", "fake@1.1.0"}, "removed fake 1.1.0", "no driver fake is left")
	b.holds(map[string]string{})
	b.says([]string{"install", "fake"}, "registry: "+b.reg, from("1.1.0"),
		"installed fake 1.1.0: "+file)
	b.says([]string{"uninstall", "fake"}, "removed fake: "+file, "no driver fake is left")
	_, _, err = b.run("uninstall", "fake")
	wantFixable(t, err, "fake is not installed in "+b.folder, "")
}

// Over https: the address is said, and no password of the base is, in any
// line or error.
func TestDriverInstallOverHTTPS(t *testing.T) {
	b := newInstallBox(t)
	b.fakesListed("1.0.0")
	files := http.FileServer(http.Dir(b.reg))
	var users []string
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _, _ := r.BasicAuth()
		users = append(users, user)
		files.ServeHTTP(w, r)
	}))
	defer s.Close()
	t.Setenv("SSL_CERT_FILE", write(t, t.TempDir(), "ca.pem", string(pem.EncodeToMemory(
		&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}))))
	t.Setenv("SSL_CERT_DIR", "")
	t.Setenv("NO_PROXY", "*")
	t.Setenv(envRegistries, strings.Replace(s.URL, "https://", "https://ana:hidden@", 1)+"/")
	b.says([]string{"install", "fake"}, "registry: "+s.URL, "downloading fake 1.0.0 for "+
		thisPlatform+" from "+s.URL+"/files/fake-1.0.0",
		"installed fake 1.0.0: "+b.installedFile("fake"))
	if fmt.Sprint(users) != "[ana ana]" {
		t.Errorf("asked as %v", users)
	}
	_, lines, err := b.run("install", "nomad")
	if err == nil || strings.Contains(err.Error()+strings.Join(lines, ""), "hidden") {
		t.Errorf("a name it does not have: %v\n%v", err, lines)
	}
	s.Close()
	_, _, err = b.run("install", "nomad")
	if err == nil || strings.Contains(err.Error(), "hidden") ||
		!strings.Contains(err.Error(), s.URL+"/drivers/nomad.json") {
		t.Errorf("a registry that is down: %v", err)
	}
}

// What an installed driver runs in place of is said, and what runs in place of
// it, when it is installed and when it is removed.
func TestDriverInstallSaysWhatBuildsUse(t *testing.T) {
	b := newInstallBox(t)
	// The test binary, which takes its name from its file.
	b.t.Setenv("WARDEN_TEST_GUESTS_qemu", "vm:linux/"+runtime.GOARCH)
	src := b.put(filepath.Join(t.TempDir(), driverFileName("qemu", isWindows)),
		testDriverPath)
	b.list(b.reg, "qemu", b.entry(b.reg, src, nil))
	file := b.installedFile("qemu")
	copying := "copying qemu 0.1.0 for " + thisPlatform + " from " +
		filepath.Join(b.reg, "files", "qemu-0.1.0")
	const old = "the old copy of qemu compiled into warden"
	b.says([]string{"install", "qemu"}, "registry: "+b.reg, copying,
		"installed qemu 0.1.0: "+file, "builds now use it in place of "+old)

	out := b.says([]string{"list"})
	wantIn(t, "driver list", out, "0.1.0", file+"  installed",
		"shadows the old copy compiled into warden",
		"warden driver install puts drivers in "+b.folder)

	b.says([]string{"uninstall", "qemu"}, "removed qemu: "+file, "builds now use "+old)
	_, _, err := b.run("uninstall", "qemu")
	wantFixable(t, err, "qemu is not installed in "+b.folder+"; builds use "+old+
		", and `warden driver` does not manage that", "")
	_, _, err = b.run("upgrade", "qemu")
	wantFixable(t, err, "qemu is not installed in "+b.folder+"; builds use "+old+
		", and `warden driver` does not manage that", "warden driver install qemu")

	first := b.put(filepath.Join(b.onPATH, driverFileName("qemu", isWindows)), src)
	b.says([]string{"install", "qemu"}, "registry: "+b.reg, copying,
		"installed qemu 0.1.0: "+file, "builds still use "+first+", which is on PATH")
	b.says([]string{"uninstall", "qemu"}, "removed qemu: "+file,
		"builds still use "+first+", which is on PATH")
}

// The copies beside warden are named by their path, and as old copies only
// where warden ships one.
func TestUsedCopy(t *testing.T) {
	for _, tc := range []struct{ name, found, want string }{
		{"vz", foundBeside, "the old copy of vz beside warden, /w/f"},
		{"nomad", foundBeside, "/w/f, which is beside warden"},
		{"nomad", foundPATH, "/w/f, which is on PATH"},
		{"qemu", foundLinked, "the old copy of qemu compiled into warden"},
	} {
		if got := usedCopy(tc.name, driverCopy{"/w/f", tc.found}); got != tc.want {
			t.Errorf("%v is %q", tc, got)
		}
	}
}

// What the driver needs and this machine lacks is said last, with the page.
func TestInstallSaysWhatIsMissing(t *testing.T) {
	log := captureLog(t)
	m := &driverManager{host: hostFacts{onPath: func(p string) bool { return p == "there" },
		registered: func(s string) (bool, error) {
			if s == "ask" {
				return false, errors.New("no service manager")
			}
			return false, nil
		}}}
	for _, tc := range []struct {
		external *drivercmd.External
		want     string
	}{
		{nil, ""},
		{&drivercmd.External{Executables: []string{"there"}}, ""},
		{&drivercmd.External{Executables: []string{"there", "qemu-img"},
			Instructions: "https://a.example/get"},
			"qemu-img is not on PATH, and qemu needs it: see https://a.example/get"},
		{&drivercmd.External{Executables: []string{"a"}, Services: []string{"vmms"}},
			"a is not on PATH, the Windows service vmms is not registered; qemu needs them"},
		{&drivercmd.External{Services: []string{"ask"}}, "cannot tell whether this machine " +
			"has what qemu needs: looking up the Windows service ask: no service manager"},
	} {
		log.Reset()
		m.sayLacks(registry.Entry{Statement: drivercmd.Statement{Name: "qemu",
			External: tc.external}})
		if got := strings.TrimPrefix(strings.TrimSpace(log.String()), "[warden] "); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.external, got, tc.want)
		}
	}
}

// Each failure leaves the folder as it was, with the driver it had, and names
// what the row of the design's table names.
func TestDriverInstallFails(t *testing.T) {
	b := newInstallBox(t)
	v10, v11 := fakeDriver(t, "1.0.0"), fakeDriver(t, "1.1.0")
	good := b.entry(b.reg, v10, nil)
	b.list(b.reg, "fake", good)
	if _, _, err := b.run("install", "fake"); err != nil {
		t.Fatal(err)
	}
	place := filepath.Join(b.reg, "drivers", "fake.json")
	location := filepath.Join(b.reg, "files", "fake-1.1.0")
	entry := "fake 1.1.0 for " + thisPlatform
	digest, err := fileSHA256(v11)
	if err != nil {
		t.Fatal(err)
	}
	zeros := strings.Repeat("0", 64)
	differs := func(member, says, lists string) string {
		return entry + " at " + location + ": the driver says its " + member + " is " + says +
			", and " + b.reg + " lists " + lists
	}
	const operator, later = "tell the registry's operator; nothing was installed",
		"try again later, or tell the registry's operator"
	for name, tc := range map[string]struct {
		change   map[string]any
		msg, fix string
	}{
		"the digest": {map[string]any{"location": "../files/fake-1.1.0#sha256:" + zeros},
			entry + ": " + location + ": its SHA-256 is " + digest + ", and the registry lists " +
				zeros, operator},
		"no file": {map[string]any{"location": "../files/gone"}, entry + ": " +
			filepath.Join(b.reg, "files", "gone") + ": there is no such file", operator},
		"guests": {map[string]any{"guests": []string{"vm:linux/mips"}},
			differs("guests", "container:linux/"+runtime.GOARCH, "vm:linux/mips"), operator},
		"spec_version": {map[string]any{"spec_version": []int{1, 2}},
			differs("spec_version", "1", "1, 2"), operator},
		"external": {map[string]any{"external": map[string]any{"executables": []string{"x"},
			"instructions": "https://github.com/buildwarden/buildwarden"}},
			differs("external.executables", "nothing", "x"), operator},
		"instructions": {map[string]any{"external": nil}, differs("external.instructions",
			"https://github.com/buildwarden/buildwarden", "nothing"), operator},
		"not a valid file": {map[string]any{"name": "vz"}, place + ": entry 1 (" +
			strings.Replace(entry, "fake ", "", 1) + `): its name is "vz"`, later},
		"another contract": {map[string]any{"spec_version": []int{2}}, "fake 1.1.0 of " + b.reg +
			" speaks driver contract 2, and warden speaks 1", "name another version, or update warden"},
	} {
		t.Run(name, func(t *testing.T) {
			b.list(b.reg, "fake", b.entry(b.reg, v11, tc.change))
			_, _, err := b.run("install", "fake@1.1.0")
			wantFixable(t, err, tc.msg, tc.fix)
			b.holds(map[string]string{"fake": "1.0.0"})
		})
	}

	// A version the file does not have: the name is one entry's, the file
	// another's.
	b.list(b.reg, "fake", b.entry(b.reg, v11, map[string]any{"version": "1.2.0"}))
	_, _, err = b.run("install", "fake@1.2.0")
	if err == nil || !strings.Contains(err.Error(), "its version is 1.1.0, and "+b.reg+
		" lists 1.2.0") {
		t.Errorf("another version: %v", err)
	}
	// A file that is not a driver.
	write(t, filepath.Join(b.reg, "files"), "text", "no program")
	b.list(b.reg, "fake", b.entry(b.reg, v11, map[string]any{"location": "../files/text"}))
	_, _, err = b.run("install", "fake@1.1.0")
	if err == nil || !strings.Contains(err.Error(), "is not a driver this warden can use") {
		t.Errorf("a file that is no program: %v", err)
	}
	b.holds(map[string]string{"fake": "1.0.0"})
}

// No command shows the password of an address that is mistyped, on stdout or
// stderr or in its error.
func TestDriverCommandsHidePasswords(t *testing.T) {
	b := newInstallBox(t)
	b.fakesListed("1.0.0")
	for _, list := range []string{
		"//ana:hidden@reg.invalid/drivers",
		"ana:hidden@reg.invalid/drivers",
		"https:/ana:hidden@reg.invalid/x",
		"https://ana:hidden,x@reg.invalid/x",
		"https://ana:hidden?x@reg.invalid/x",
		"https://ana:hidden%40reg.invalid/x",
		b.reg + ",https://ana:hidden?x@reg.invalid/x",
	} {
		t.Setenv(envRegistries, list)
		for _, c := range [][]string{{"install", "fake"}, {"refresh"}, {"outdated"},
			{"upgrade"}} {
			out, lines, err := b.run(c...)
			if err == nil || !strings.Contains(err.Error(), "(not shown") {
				t.Errorf("%s: %v: %v", list, c, err)
			}
			if shown := fmt.Sprint(out, lines, err); strings.Contains(shown, "hidden") {
				t.Errorf("%s: %v shows it: %s", list, c, shown)
			}
		}
	}
}

// connecting makes every https connection of the test with dial, whatever host it
// is to.
func connecting(t *testing.T, dial func(host string) (net.Conn, error)) {
	t.Helper()
	d, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		t.Fatal("no transport")
	}
	was, proxy := d.DialContext, d.Proxy
	t.Cleanup(func() { d.DialContext, d.Proxy = was, proxy })
	d.Proxy = nil
	d.DialContext = func(_ context.Context, _, address string) (net.Conn, error) {
		return dial(address)
	}
}

// A mistyped password can leave an address all the same, with an @ after its
// host or in it. Each command then says that registry 1 cannot be read, and why,
// and shows no part of it on stdout or stderr.
func TestDriverCommandsHideMistypedAddresses(t *testing.T) {
	b := newInstallBox(t)
	b.put(b.installedFile("fake"), fakeDriver(t, "1.0.0"))
	connecting(t, func(host string) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Name: host,
			Server: host, Err: "no such host", IsNotFound: true}}
	})
	for _, list := range []string{
		"https://ana:12/hidden@reg.invalid/x",
		"https://hidden/x@reg.invalid/x",
		"https://hidden/x%40reg.invalid/x",
		"https://ana:12/hidden%252540reg.invalid",
		"https://hidden%2540reg.invalid/x",
		"https://hidden%252540reg.invalid/x",
	} {
		t.Setenv(envRegistries, list)
		for _, c := range [][]string{{"install", "fake@1.1.0"}, {"refresh"}, {"outdated"},
			{"outdated", "--json"}, {"upgrade"}} {
			out, lines, err := b.run(c...)
			shown := fmt.Sprint(out, lines, err)
			if err == nil || !strings.Contains(shown,
				"drivers/fake.json of registry 1: no such host") {
				t.Errorf("%s: %v: %s", list, c, shown)
			}
			for _, part := range []string{"hidden", "ana", "reg.invalid"} {
				if strings.Contains(shown, part) {
					t.Errorf("%s: %v shows %q: %s", list, c, part, shown)
				}
			}
		}
	}
}

// A registry on a host that serves name@version: every command works with it,
// and each names it by its place in the list.
func TestDriverRegistryWithAnAt(t *testing.T) {
	const version = "/gh/acme/registry@1.2.0"
	b := newInstallBox(t)
	root := b.reg
	b.reg = filepath.Join(root, filepath.FromSlash(version))
	var asked []string
	files := http.FileServer(http.Dir(root))
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		files.ServeHTTP(w, r)
	}))
	defer s.Close()
	t.Setenv("SSL_CERT_FILE", write(t, t.TempDir(), "ca.pem", string(pem.EncodeToMemory(
		&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}))))
	t.Setenv("SSL_CERT_DIR", "")
	connecting(t, func(string) (net.Conn, error) {
		return net.Dial("tcp", s.Listener.Addr().String())
	})
	empty := t.TempDir()
	file := b.installedFile("fake")
	for _, base := range []string{ // the server's certificate is for example.com
		"https://example.com/gh/acme/registry@1.2.0",
		"https://example.com/gh/acme/registry%401.2.0/",
		"https://ana:secret@example.com/gh/acme/registry@1.2.0",
	} {
		t.Setenv(envRegistries, empty+","+base)
		b.fakesListed("1.0.0")
		asked = nil
		from := func(v string) string {
			return "downloading fake " + v + " for " + thisPlatform + " from files/fake-" + v +
				" of registry 2"
		}
		b.says([]string{"install", "fake"}, "registry: registry 2", from("1.0.0"),
			"installed fake 1.0.0: "+file)
		if fmt.Sprint(asked) != "["+version+"/drivers/fake.json "+version+"/files/fake-1.0.0]" {
			t.Errorf("%s: asked for %v", base, asked)
		}
		b.fakesListed("1.0.0", "1.1.0")
		b.says([]string{"refresh"}, "read fake: registry 2")
		if out := sinceRead(b.says([]string{"outdated"})); out != "NAME  INSTALLED  NEWEST  "+
			"REGISTRY\nfake  1.0.0      1.1.0   registry 2\n"+readLine+"\n" {
			t.Errorf("%s: outdated:\n%s", base, out)
		}
		if out := b.says([]string{"outdated", "--json"}); !strings.Contains(out,
			`"registry":"registry 2"`) {
			t.Errorf("%s: outdated --json: %s", base, out)
		}
		_, lines, err := b.run("upgrade")
		if err != nil || len(lines) != 4 || lines[0] != "registry: registry 2" ||
			lines[1] != from("1.1.0") {
			t.Errorf("%s: upgrade: %v\n%v", base, err, lines)
		}
		_, lines, err = b.run("upgrade")
		if err != nil || lines[0] != "fake 1.1.0 is the newest that registry 2 has for this "+
			"warden" {
			t.Errorf("%s: upgrade again: %v\n%v", base, err, lines)
		}
		_, _, err = b.run("install", "nomad")
		wantFixable(t, err, `no registry has a driver "nomad" (read: `+empty+", registry 2)",
			"check the name, and WARDEN_REGISTRIES")
		_, _, err = b.run("install", "fake@3.0.0")
		wantFixable(t, err, "registry 2 has no fake 3.0.0 for "+thisPlatform+
			"; it has 1.1.0, 1.0.0", "name one of them")
		b.list(b.reg, "fake", b.entry(b.reg, fakeDriver(t, "1.0.0"),
			map[string]any{"location": "../files/fake-1.0.0#sha256:" + strings.Repeat("0", 64)}))
		_, _, err = b.run("install", "fake@1.0.0")
		if err == nil || !strings.Contains(err.Error(), "fake 1.0.0 for "+thisPlatform+
			": files/fake-1.0.0 of registry 2: its SHA-256 is ") {
			t.Errorf("%s: another digest: %v", base, err)
		}
		if _, _, err := b.run("uninstall", "fake"); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(driver.CacheDir()); err != nil { // two are one registry
			t.Fatal(err)
		}
	}
}

// What is refused before a registry is read, and by which it has.
func TestDriverInstallRefuses(t *testing.T) {
	b := newInstallBox(t)
	refuses := func(args []string, msg, fix string) {
		t.Helper()
		_, _, err := b.run(args...)
		wantFixable(t, err, msg, fix)
		b.holds(map[string]string{})
	}
	refuses([]string{"install", "fake@1"}, `"1" is not a version`,
		"give the version in full, as fake@1.0.0")
	refuses([]string{"install", "fake@"}, `"" is not a version`,
		"give the version in full, as fake@1.0.0")
	refuses([]string{"install", "fake", "build"}, `"build" is a warden command, not a driver`,
		"choose a driver by another name")
	for _, c := range [][]string{{"install", "fake"}, {"uninstall", "fake"}, {"refresh"},
		{"outdated"}, {"upgrade"}} {
		refuses(append(c, "--driver", "fake"), "warden driver "+c[0]+" takes no --driver",
			"give the driver's name as an argument")
	}
	refuses([]string{"install", "fake"}, `no registry has a driver "fake" (read: `+b.reg+")",
		"check the name, and WARDEN_REGISTRIES")

	const other = "plan9/mips"
	fake := fakeDriver(t, "1.0.0")
	for _, c := range [][]string{{"install", "fake"}, {"refresh"}, {"outdated"}, {"upgrade"}} {
		t.Setenv(envRegistries, "")
		refuses(c, "no driver registry is configured", "set WARDEN_REGISTRIES to a registry's "+
			"https address or directory, such as WARDEN_REGISTRIES=/srv/warden-registry; "+
			"separate several by commas")
		// With an @ in the list, the refused registry is named by its place.
		t.Setenv(envRegistries, "http://ana:hidden@a.example/x")
		refuses(c, "WARDEN_REGISTRIES: registry 1 (not shown, as the list has an @ in it) "+
			"is not an https address or an "+
			"absolute directory; in a user or a password, write / ? # @ , and % as "+
			"%2F %3F %23 %40 %2C and %25", "give each registry's https address, or its directory as an "+
			"absolute path, once, separated by commas")
	}
	t.Setenv(envRegistries, b.reg)

	b.list(b.reg, "fake", b.entry(b.reg, fake, map[string]any{"host": other}))
	refuses([]string{"install", "fake"}, b.reg+" has no fake that this warden can install on "+
		thisPlatform+":\n  1.0.0 for "+other+": for another host",
		"use another driver on this machine")
	refuses([]string{"install", "fake@1.0.0"}, b.reg+" has no fake 1.0.0 for "+thisPlatform+
		", but for "+other+"; it has no version of fake for "+thisPlatform,
		"use another driver on this machine")
	b.list(b.reg, "fake")
	refuses([]string{"install", "fake"}, b.reg+" has no fake that this warden can install on "+
		thisPlatform+":\n  it lists no version", "use another driver on this machine")

	b.as("1.0.0")
	b.list(b.reg, "fake", b.entry(b.reg, fake, map[string]any{"yanked": "a\nbug"}),
		b.entry(b.reg, fake, map[string]any{"version": "2.0.0", "spec_version": []int{2}}),
		b.entry(b.reg, fake, map[string]any{"version": "1.5.0-dev.1"}))
	refuses([]string{"install", "fake"}, b.reg+" has no fake that this warden can install on "+
		thisPlatform+":\n  2.0.0 for "+thisPlatform+": speaks driver contract 2, and warden "+
		"speaks 1\n  1.5.0-dev.1 for "+thisPlatform+": a pre-release, which is installed only "+
		"by its number\n  1.0.0 for "+thisPlatform+`: withdrawn: a\nbug`,
		"update warden, or name a version, as fake@1.5.0-dev.1")
	refuses([]string{"install", "fake@3.0.0"}, b.reg+" has no fake 3.0.0 for "+thisPlatform+
		"; it has 2.0.0, 1.5.0-dev.1, 1.0.0", "name one of them")

	// A withdrawn version asked for by number is installed, and its reason said.
	_, lines, err := b.run("install", "fake@1.0.0")
	if err != nil || lines[0] != `fake 1.0.0 is withdrawn: a\nbug` {
		t.Errorf("a withdrawn version by number: %v\n%v", err, lines)
	}
}

// Whether a pre-release is the newest depends on warden's own version (REG-32).
func TestDriverInstallPreReleases(t *testing.T) {
	fakeDriver(t, "1.2.0-dev.1") // while PATH still has go
	for warden, want := range map[string]string{"1.0.0": "1.1.0", "1.0.0-dev.1": "1.2.0-dev.1",
		"dev": "1.2.0-dev.1"} {
		b := newInstallBox(t)
		b.as(warden)
		b.fakesListed("1.1.0", "1.2.0-dev.1", "1.0.0")
		if _, _, err := b.run("install", "fake"); err != nil {
			t.Fatal(err)
		}
		b.holds(map[string]string{"fake": want})
	}
}

// Under sudo the commands leave nothing in the user's folder; with
// WARDEN_DRIVER_DIR given to sudo they work.
func TestDriverCommandsUnderSudo(t *testing.T) {
	if isWindows {
		t.Skip("Windows has no sudo that sets SUDO_USER")
	}
	b := newInstallBox(t)
	b.fakesListed("1.0.0")
	home := t.TempDir()
	was := thisFolderHost
	t.Cleanup(func() { thisFolderHost = was })
	dir := ""
	thisFolderHost = func() folderHost {
		return folderFor(runtime.GOOS, home, 0, map[string]string{"HOME": t.TempDir(),
			"SUDO_USER": "ana", envDriverDir: dir})
	}
	for _, c := range [][]string{{"install", "fake"}, {"uninstall", "fake"}, {"refresh"},
		{"outdated"}, {"upgrade"}} {
		_, _, err := b.run(c...)
		wantFixable(t, err, "drivers are installed for one user, and this is sudo",
			"run it without sudo: sudo warden finds your drivers; for a folder of the whole "+
				"machine give sudo WARDEN_DRIVER_DIR=<directory>")
	}
	if left, _ := os.ReadDir(home); len(left) != 0 {
		t.Errorf("the user's home has %v", left)
	}
	// Lookup has the user's folder all the same.
	f, err := hostDriverFolder()
	if err != nil {
		t.Fatal(err)
	}
	file := b.put(filepath.Join(f.dir, driverFileName("fake", isWindows)),
		fakeDriver(t, "1.0.0"))
	if out := b.says([]string{"list"}); !strings.Contains(out, file+"  installed") {
		t.Errorf("driver list under sudo:\n%s", out)
	}
	dir = b.folder
	if _, _, err := b.run("install", "fake"); err != nil {
		t.Fatal(err)
	}
	b.holds(map[string]string{"fake": "1.0.0"})

	thisFolderHost = func() folderHost { return folderFor(runtime.GOOS, "", 1000, nil) }
	_, _, err = b.run("install", "fake")
	wantFixable(t, err, "this system names no directory for a user's programs, so there is no "+
		"folder to keep drivers in", "set WARDEN_DRIVER_DIR to an absolute directory")
}

// A build that needs the installed file stops each command that would replace
// or remove it: a live build, and one that ended early. A record of another
// file, or of a linked driver, does not.
func TestDriverInUse(t *testing.T) {
	b := newInstallBox(t)
	b.fakesListed("1.0.0")
	if _, _, err := b.run("install", "fake"); err != nil {
		t.Fatal(err)
	}
	b.fakesListed("1.0.0", "1.1.0")
	file := b.installedFile("fake")
	commands := []struct {
		args []string
		what string
	}{{[]string{"install", "fake@1.1.0"}, "fake 1.0.0"}, {[]string{"upgrade"}, "fake 1.0.0"},
		{[]string{"uninstall", "fake"}, "fake"}, {[]string{"uninstall", "fake@1.0.0"}, "fake 1.0.0"}}
	// Upgrade works from the copy, which is older than 1.1.0's entry.
	if _, _, err := b.run("refresh"); err != nil {
		t.Fatal(err)
	}
	stopped := func(msg, fix string) {
		t.Helper()
		for _, c := range commands {
			_, _, err := b.run(c.args...)
			wantFixable(t, err, msg+c.what, fix)
			b.holds(map[string]string{"fake": "1.0.0"})
		}
	}
	live, err := startBuildRecord(buildRecord{Driver: "fake", ID: "k3v9x2ab", Path: file})
	if err != nil {
		t.Fatal(err)
	}
	stopped("build k3v9x2ab is running with ", "wait for the build, or stop it")
	live.keep()
	stopped("build k3v9x2ab, which ended early or was kept, still needs ",
		"warden clean --driver fake")
	lock, _, err := driver.TryBuildLock(live.lock.Path())
	if err != nil || lock == nil {
		t.Fatalf("the ended build's lock was not released: %v", err)
	}
	if err := removeBuildFiles(buildFiles("fake", "k3v9x2ab"), lock); err != nil {
		t.Fatal(err)
	}
	for id, rec := range map[string]buildRecord{"aaaaaaaa": {Path: file, Linked: true},
		"bbbbbbbb": {Path: fakeDriver(t, "1.0.0")}} {
		rec.Driver, rec.ID = "fake", id
		l, err := startBuildRecord(rec)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = l.end() }()
	}
	if _, _, err := b.run("upgrade"); err != nil {
		t.Error(err)
	}
	b.holds(map[string]string{"fake": "1.1.0"})
}

// Two installs at once: one waits for the other, and finds the driver there.
func TestDriverInstallWaits(t *testing.T) {
	b := newInstallBox(t)
	b.fakesListed("1.0.0")
	if err := os.MkdirAll(b.folder, 0o755); err != nil {
		t.Fatal(err)
	}
	// What a killed warden leaves goes with the next install.
	left := filepath.Join(b.folder, scratchPrefix+"1")
	if err := os.Mkdir(left, 0o755); err != nil {
		t.Fatal(err)
	}
	m := func() *driverManager {
		m, err := newDriverManager(context.Background(), "install")
		if err == nil {
			err = m.withRegistries()
		}
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	first, second := m(), m()
	unlock, err := first.lockFolder()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the scratch directory is still there: %v", err)
	}
	waiting := &lockedLines{}
	log.out = waiting
	done := make(chan error, 1)
	go func() { done <- second.install(driverRequest{name: "fake"}) }()
	waiting.waitFor(t, "another warden is changing "+b.folder+": waiting for it")
	b.put(b.installedFile("fake"), fakeDriver(t, "1.0.0")) // the first's install
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	waiting.waitFor(t, "fake 1.0.0 is already installed")
	b.holds(map[string]string{"fake": "1.0.0"})
}

// An installed file that is no driver any more is not taken for one: it can be
// removed, or replaced by number, and nothing else is done with it.
func TestBrokenInstalledDriver(t *testing.T) {
	b := newInstallBox(t)
	b.fakesListed("1.0.0")
	broken := func() {
		t.Helper()
		b.put(b.installedFile("fake"), write(t, t.TempDir(), "text", "no program"))
	}
	broken()
	const fix = "warden driver uninstall fake, then install it again"
	_, _, err := b.run("install", "fake")
	var fe *driver.FixableError
	if !errors.As(err, &fe) || fe.Fix != fix ||
		!strings.HasPrefix(fe.Msg, "the installed driver fake cannot be used: ") {
		t.Errorf("install: %v", err)
	}
	if _, _, err = b.run("uninstall", "fake@1.0.0"); err == nil ||
		!strings.Contains(err.Error(), "does not say its version") {
		t.Errorf("uninstall by number: %v", err)
	}
	for _, c := range []string{"outdated", "upgrade"} {
		_, lines, err := b.run(c)
		if err != nil || len(lines) != 1 || !strings.Contains(lines[0], "cannot be used") {
			t.Errorf("%s: %v\n%v", c, err, lines)
		}
	}
	out := b.says([]string{"list"})
	wantIn(t, "driver list", out, "gives no version: ")
	if _, _, err := b.run("install", "fake@1.0.0"); err != nil {
		t.Error(err)
	}
	b.holds(map[string]string{"fake": "1.0.0"})
	broken()
	if _, _, err := b.run("uninstall", "fake"); err != nil {
		t.Error(err)
	}
	b.holds(map[string]string{})
}

// warden clean --cache removes the copies of the registries' files, and never
// an installed driver, also where the folder lies in the cache's directory, as
// the default one does on Windows.
func TestCleanCacheKeepsDrivers(t *testing.T) {
	b := newInstallBox(t)
	b.folder = filepath.Join(driver.CacheDir(), "drivers")
	t.Setenv(envDriverDir, b.folder)
	b.fakesListed("1.0.0")
	if _, _, err := b.run("install", "fake"); err != nil {
		t.Fatal(err)
	}
	copies := filepath.Join(driver.CacheDir(), "registries")
	if _, err := os.Stat(copies); err != nil {
		t.Fatal(err)
	}
	if _, err := runWarden(t, "clean", "--driver", "fake", "--cache"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(copies); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the copies are still there: %v", err)
	}
	b.holds(map[string]string{"fake": "1.0.0"})
	if n := dirSize(driver.CacheDir(), installedFolders()); n != 0 {
		t.Errorf("%d bytes of cache are left", n)
	}
}

// A kept folder is spared, and not counted, when it is named otherwise than
// the walk finds it: with a separator at its end, and on Windows in other
// letter case, where such a folder of installed drivers was deleted.
func TestRemoveAllButKeepsAFolderNamedOtherwise(t *testing.T) {
	dir := t.TempDir()
	kept := filepath.Join(dir, "Local", "warden", "tools")
	if err := os.MkdirAll(kept, 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{kept + string(filepath.Separator)}
	if runtime.GOOS == "windows" {
		names = append(names, strings.ToLower(kept), strings.ToUpper(kept))
	}
	for _, name := range names {
		for _, f := range []string{filepath.Join(kept, "warden-driver-fake"),
			filepath.Join(dir, "Local", "warden", "copy")} {
			if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if n := dirSize(dir, []string{name}); n != 1 {
			t.Errorf("%s: %d bytes counted, want the 1 of the copy", name, n)
		}
		if err := removeAllBut(dir, []string{name}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(kept, "warden-driver-fake")); err != nil {
			t.Fatalf("%s: the installed driver is gone: %v", name, err)
		}
	}
}
