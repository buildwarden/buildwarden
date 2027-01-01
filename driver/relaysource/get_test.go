package relaysource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
)

// The files of the test's release: a binary for two platforms, and a shape
// with two roles and a file in a directory below the release's.
var releaseFiles = map[string]string{
	"relay_linux_amd64":    string(elfHeader(62)) + "linux amd64",
	"relay_windows_amd64":  string(peHeader(0x8664)) + "windows amd64",
	"vm/vmlinuz":           "a kernel",
	"vm/initramfs cpio#gz": "an initramfs", // a name a URL has to escape
}

const twoRoles = "test-vm/v1"

// testManifest is the release's manifest, as a value a test can change.
func testManifest() map[string]any {
	file := func(name string) map[string]any {
		return map[string]any{"name": name, "size": len(releaseFiles[name]),
			"sha256": hexSHA256([]byte(releaseFiles[name]))}
	}
	binary := func(goos, arch, name string) map[string]any {
		return map[string]any{"os": goos, "arch": arch, "modes": []any{"vm"},
			"file": file(name)}
	}
	return map[string]any{
		"manifest_version": 1, "relay": "test-relay", "version": "1.2.3",
		"specs": []any{"relay-claim/v0.2.0"},
		"binaries": []any{
			binary("linux", "amd64", "relay_linux_amd64"),
			binary("windows", "amd64", "relay_windows_amd64"),
		},
		"shapes": []any{
			map[string]any{"shape": twoRoles, "os": "linux", "arch": "amd64",
				"files": map[string]any{"kernel": file("vm/vmlinuz"),
					"initramfs": file("vm/initramfs cpio#gz")}},
			// Of a platform only its own document states, and one that is an
			// image alone.
			map[string]any{"shape": "no-platform/v1",
				"files": map[string]any{"disk": file("vm/vmlinuz")}},
			map[string]any{"shape": "test-image/v1", "os": "linux", "arch": "amd64",
				"image": "registry.example/relay:1.2.3"},
		},
	}
}

func encode(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// writeRelease writes the release to a new directory.
func writeRelease(t *testing.T, manifest string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range releaseFiles {
		write(t, filepath.Join(dir, filepath.FromSlash(name)), body)
	}
	write(t, filepath.Join(dir, manifestName), manifest)
	return dir
}

// site is an https server of a release. It records each path asked of it.
type site struct {
	*httptest.Server
	mu    sync.Mutex
	files map[string]string
	asked []string
	// answer, when set, is asked first and reports whether it answered.
	answer func(w http.ResponseWriter, r *http.Request) bool
}

func (s *site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.asked = append(s.asked, r.URL.Path)
	body, ok := s.files[r.URL.Path]
	answer := s.answer
	s.mu.Unlock()
	if answer != nil && answer(w, r) {
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	fmt.Fprint(w, body)
}

// took is the paths asked since the last call.
func (s *site) took() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.asked
	s.asked = nil
	return a
}

func (s *site) put(path, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[path] = body
}

// serveRelease serves the release under /rel/, with no wait between the
// attempts.
func serveRelease(t *testing.T, manifest string) *site {
	t.Helper()
	s := &site{files: map[string]string{"/rel/" + manifestName: manifest}}
	for name, body := range releaseFiles {
		s.files["/rel/"+name] = body
	}
	s.Server = httptest.NewTLSServer(s)
	t.Cleanup(s.Close)
	oldTransport, oldPause, oldStall := transport, retryPause, stall
	transport, retryPause = s.Client().Transport, 0
	t.Cleanup(func() { transport, retryPause, stall = oldTransport, oldPause, oldStall })
	return s
}

// request is the request of a driver whose relay_shapes is entries, and the
// lines it is given for the user.
func request(t *testing.T, source string, entries ...string) (Request, *[]string) {
	t.Helper()
	var lines []string
	return Request{Source: source, Where: "in w.toml",
		Shapes: Preference{Entries: entries, Where: "in w.toml"},
		Compatible: []string{twoRoles, "no-platform/v1", "test-image/v1",
			linuxNative, "binary:windows/native"},
		Arch: "amd64", Dir: t.TempDir(), CacheDir: t.TempDir(),
		Log: func(s string) { lines = append(lines, s) }}, &lines
}

func check(t *testing.T, value string) Check {
	t.Helper()
	c, err := ParseCheck(value, "in w.toml")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// wantFixable fails unless err is a FixableError whose message holds each of
// parts.
func wantFixable(t *testing.T, err error, parts ...string) {
	t.Helper()
	var fe *driver.FixableError
	if !errors.As(err, &fe) {
		t.Fatalf("%v (%T), want a FixableError", err, err)
	}
	if fe.Fix == "" {
		t.Errorf("%q says no fix", fe.Msg)
	}
	for _, p := range parts {
		if !strings.Contains(fe.Msg, p) {
			t.Errorf("%q does not say %q", fe.Msg, p)
		}
	}
}

func content(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Every kind of source gives the same relay: a directory, a manifest file, a
// release's URL with and without a slash at its end, and its manifest's URL.
// The files are copies in the build's directory.
func TestGetSources(t *testing.T) {
	m := encode(t, testManifest())
	dir := writeRelease(t, m)
	s := serveRelease(t, m)
	for _, src := range []string{dir, filepath.Join(dir, manifestName),
		s.URL + "/rel", s.URL + "/rel/", s.URL + "/rel/" + manifestName} {
		for _, verify := range []string{"none", "manifest",
			"sha256:" + hexSHA256([]byte(m))} {
			q, _ := request(t, src, linuxNative)
			q.Check = check(t, verify)
			r, err := Get(context.Background(), q)
			if err != nil {
				t.Fatalf("%s, %s: %v", src, verify, err)
			}
			f := r.Files[RelayBinary]
			if r.Version != "1.2.3" || r.Origin != src ||
				r.ManifestDigest != hexSHA256([]byte(m)) || r.Entry != linuxNative {
				t.Errorf("%s: %+v", src, r)
			}
			if filepath.Dir(f.Path) != q.Dir ||
				content(t, f.Path) != releaseFiles["relay_linux_amd64"] {
				t.Errorf("%s: %+v is not a copy in %s", src, f, q.Dir)
			}
			if info, _ := os.Stat(f.Path); runtime.GOOS != "windows" &&
				info.Mode().Perm() != 0o755 {
				t.Errorf("%s: mode %v", src, info.Mode())
			}
		}
	}
}

// A shape's files are handed over by role, whatever its roles are, from a
// directory and from a URL.
func TestGetShapeWithTwoRoles(t *testing.T) {
	m := encode(t, testManifest())
	s := serveRelease(t, m)
	for _, src := range []string{writeRelease(t, m), s.URL + "/rel"} {
		q, _ := request(t, src, twoRoles, linuxNative)
		q.Check = check(t, "manifest")
		r, err := Get(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		if r.Shape != twoRoles || len(r.Files) != 2 ||
			content(t, r.Files[RelayKernel].Path) != "a kernel" ||
			content(t, r.Files[RelayInitramfs].Path) != "an initramfs" {
			t.Errorf("%s: %+v", src, r)
		}
	}
}

// A shape without a platform is not available (FORM-14), and the next entry
// is used. One that is an image is handed over as its reference, unless a
// check was asked for: the manifest has no digest to check it by.
func TestGetShapesOfOtherKinds(t *testing.T) {
	dir := writeRelease(t, encode(t, testManifest()))
	q, _ := request(t, dir, "no-platform/v1", "test-image/v1")
	r, err := Get(context.Background(), q)
	if err != nil || r.Image != "registry.example/relay:1.2.3" || len(r.Files) != 0 {
		t.Errorf("%+v, %v", r, err)
	}
	q.Check = check(t, "manifest")
	_, err = Get(context.Background(), q)
	wantFixable(t, err, "test-image/v1", "is an image", "relay_verify = manifest")
}

// A Windows binary is given the name Windows starts it by, from a manifest
// and as a single binary.
func TestGetWindowsBinary(t *testing.T) {
	dir := writeRelease(t, encode(t, testManifest()))
	for _, src := range []string{dir, filepath.Join(dir, "relay_windows_amd64")} {
		q, _ := request(t, src, "binary:windows/native")
		q.Check = check(t, "sha256:"+hexSHA256([]byte(releaseFiles["relay_windows_amd64"])))
		if src == dir {
			q.Check = check(t, "manifest")
		}
		r, err := Get(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		if p := r.Files[RelayBinary].Path; filepath.Base(p) != "relay-binary.exe" ||
			content(t, p) != releaseFiles["relay_windows_amd64"] {
			t.Errorf("%s: %s", src, p)
		}
	}
}

// A single binary, as a path and as a URL under which there is no manifest:
// its digest is checked, and it is downloaded for each build.
func TestGetSingleBinary(t *testing.T) {
	s := serveRelease(t, "")
	body := releaseFiles["relay_linux_amd64"]
	path := filepath.Join(t.TempDir(), "relay")
	write(t, path, body)
	for _, src := range []string{path, s.URL + "/rel/relay_linux_amd64"} {
		q, lines := request(t, src, twoRoles, linuxNative)
		q.Check = check(t, "sha256:"+hexSHA256([]byte(body)))
		for range 2 {
			s.took()
			r, err := Get(context.Background(), q)
			if err != nil {
				t.Fatal(err)
			}
			if f := r.Files[RelayBinary]; content(t, f.Path) != body ||
				r.Version != "" || r.ManifestDigest != "" {
				t.Errorf("%s: %+v", src, r)
			}
			if src == path {
				continue
			}
			want := []string{"/rel/relay_linux_amd64/" + manifestName,
				"/rel/relay_linux_amd64"}
			if got := s.took(); !slices.Equal(got, want) {
				t.Errorf("asked %v, want %v", got, want)
			}
		}
		if src != path && !slices.Equal(*lines, []string{"Downloading relay from " + src,
			"Downloading relay from " + src}) {
			t.Errorf("said %q", *lines)
		}
		q.Check = check(t, "sha256:"+strings.Repeat("0", 64))
		_, err := Get(context.Background(), q)
		wantFixable(t, err, "binary", src, strings.Repeat("0", 64))
		q.Check = check(t, "manifest")
		_, err = Get(context.Background(), q)
		wantFixable(t, err, src, "no manifest")
	}
}

// 410 is as good as 404 for "no manifest here"; any other failure is the
// build's error and the URL is not read as a binary. A URL that names the
// manifest never is.
func TestGetURLIsSingleOnlyWhenGone(t *testing.T) {
	for _, tc := range []struct {
		status int
		source string
		single bool
	}{
		{http.StatusGone, "/rel/relay_linux_amd64", true},
		{http.StatusForbidden, "/rel/relay_linux_amd64", false},
		{http.StatusInternalServerError, "/rel/relay_linux_amd64", false},
		{http.StatusNotFound, "/rel/" + manifestName, false},
	} {
		s := serveRelease(t, "")
		s.answer = func(w http.ResponseWriter, r *http.Request) bool {
			if strings.HasSuffix(r.URL.Path, manifestName) {
				w.WriteHeader(tc.status)
				return true
			}
			return false
		}
		q, _ := request(t, s.URL+tc.source, linuxNative)
		_, err := Get(context.Background(), q)
		if tc.single {
			if err != nil {
				t.Errorf("%d: %v", tc.status, err)
			}
			continue
		}
		wantFixable(t, err, q.Source, "in w.toml", fmt.Sprint(tc.status))
		if slices.Contains(s.took(), "/rel/relay_linux_amd64") {
			t.Errorf("%d: the URL was read as a binary", tc.status)
		}
	}
}

// Each source that is refused before anything is asked of it. The message
// does not repeat a URL that may hold a secret.
func TestGetRefusesSources(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none")
	script := filepath.Join(t.TempDir(), "relay.sh")
	write(t, script, "#!/bin/sh\n")
	for source, want := range map[string]string{
		"":                              "is empty",
		"http://h.example/r":            "not https",
		"file:///opt/relay":             "not https",
		"https://me:hunter2@h.example":  "user name or a password",
		"https://hunter2@h.example/r":   "user name or a password",
		"https://h.example/r?t=hunter2": "a query",
		"https://h.example/r?":          "a query",
		"https://h.example/r#hunter2":   "a fragment",
		"https:///r":                    "no host",
		"https://h.example/%zzhunter2":  "cannot",
		missing:                         missing,
		t.TempDir():                     manifestName,
		script:                          "executable header",
	} {
		q, lines := request(t, source, linuxNative)
		_, err := Get(context.Background(), q)
		if source == "https://h.example/%zzhunter2" {
			want = "is not a URL that can be read"
		}
		wantFixable(t, err, want)
		if strings.Contains(err.Error(), "hunter2") || len(*lines) != 0 {
			t.Errorf("%q: %v, %q", source, err, *lines)
		}
	}
}

// Each manifest that is refused. Nothing it names is read.
func TestGetRefusesManifests(t *testing.T) {
	change := func(f func(m map[string]any)) string {
		m := testManifest()
		f(m)
		return encode(t, m)
	}
	good := encode(t, testManifest())
	named := func(name string) string {
		return strings.Replace(good, `"relay_linux_amd64"`, encode(t, name), 1)
	}
	// beside puts a second member before or after the first one's text.
	beside := func(member, other string, before bool) string {
		if before {
			return strings.Replace(good, member, other+","+member, 1)
		}
		return strings.Replace(good, member, member+","+other, 1)
	}
	size := fmt.Sprintf(`"size":%d`, len(releaseFiles["relay_linux_amd64"]))
	for name, tc := range map[string]struct{ manifest, want string }{
		"not JSON":        {`{"manifest_version": 1`, "is not JSON"},
		"two values":      {good + good, "is not JSON"},
		"not UTF-8":       {strings.Replace(good, "test-relay", "\xff", 1), "UTF-8"},
		"another version": {strings.Replace(good, `"manifest_version":1`, `"manifest_version":2`, 1), "version 1"},
		// The relay's releases before 1.0.0-dev.1 name it, and none since does.
		"the mode host": {strings.Replace(good, `"modes":["vm"]`, `"modes":["host","vm"]`, 1), "modes"},
		"no binaries":   {change(func(m map[string]any) { delete(m, "binaries") }), "binaries"},
		"a platform twice": {change(func(m map[string]any) {
			b, _ := m["binaries"].([]any)
			m["binaries"] = append(b, b[0])
		}), "two binaries for linux/amd64"},
		"a name above":     {named("../relay"), "name"},
		"an absolute name": {named("/etc/passwd"), "name"},
		"a backslash":      {named(`..\relay`), "name"},
		"too long":         {strings.Repeat(" ", maxManifest) + good, "1 MiB"},
		// What one reader takes from the first of two members and another from
		// the last, or from either, is refused wherever it is, in an entry that
		// is not used and in a member the schema does not know too.
		"a version twice":     {beside(`"version":"1.2.3"`, `"version":"6.6.6"`, true), `"version" twice`},
		"a version in a case": {beside(`"version":"1.2.3"`, `"Version":"6.6.6"`, false), `"version" twice`},
		// Go's own reader takes U+017F for an s.
		"a version in another letter": {beside(`"version":"1.2.3"`, `"ver\u017fion":"6.6.6"`, false),
			`"version" twice`},
		"binaries twice": {beside(`"relay":"test-relay"`, `"Binaries":[]`, false), `"binaries" twice`},
		"twice in what is not known": {beside(`"relay":"test-relay"`, `"more":[{"a":1,"a":1}]`, false),
			`"a" twice`},
		"a size no file has": {strings.Replace(good, size, `"size":1e30`, 1), "size"},
	} {
		t.Run(name, func(t *testing.T) {
			s := serveRelease(t, tc.manifest)
			src := s.URL + "/rel"
			q, lines := request(t, src, linuxNative)
			_, err := Get(context.Background(), q)
			wantFixable(t, err, tc.want, src)
			// Asked for once: what was sent would only be sent again.
			if got := s.took(); !slices.Equal(got, []string{"/rel/" + manifestName}) ||
				len(*lines) != 0 {
				t.Errorf("asked for %v and said %q", got, *lines)
			}
			if name == "too long" {
				return // spaces before a file's "{" make it no manifest to a path
			}
			dir := writeRelease(t, tc.manifest)
			q, _ = request(t, dir, linuxNative)
			_, err = Get(context.Background(), q)
			wantFixable(t, err, tc.want, dir)
		})
	}
}

// A manifest whose shape gives its files twice, once with roles that leave the
// directory: the schema judges one of the two and must not leave the other to
// be used. Nothing is written or asked for.
func TestGetRefusesFilesGivenTwice(t *testing.T) {
	good := encode(t, testManifest())
	bad := encode(t, map[string]any{"x/../../evil": map[string]any{
		"name": "vm/vmlinuz", "size": 8, "sha256": strings.Repeat("0", 64)}})
	const files = `"files":{"initramfs"`
	for name, member := range map[string]string{"twice": "files", "in another case": "Files"} {
		t.Run(name, func(t *testing.T) {
			m := strings.Replace(good, files, encode(t, member)+":"+bad+","+files, 1)
			if m == good {
				t.Fatal("the manifest was not changed")
			}
			s := serveRelease(t, m)
			for _, src := range []string{writeRelease(t, m), s.URL + "/rel"} {
				q, _ := request(t, src, twoRoles)
				// The directory from which the role leads out of q.Dir.
				if err := os.Mkdir(filepath.Join(q.Dir, "relay-x"), 0o755); err != nil {
					t.Fatal(err)
				}
				_, err := Get(context.Background(), q)
				wantFixable(t, err, `"`+member+`" twice`, src)
				if _, err := os.Stat(filepath.Join(filepath.Dir(q.Dir), "evil")); err == nil {
					t.Error("a file was written outside the build's directory")
				}
			}
			if got := s.took(); !slices.Equal(got, []string{"/rel/" + manifestName}) {
				t.Errorf("asked %v", got)
			}
		})
	}
}

// A member that is alone in another letter case is one the schema does not
// know: it is ignored, as any other, and not read as the one it resembles.
func TestGetMembersByExactName(t *testing.T) {
	m := strings.Replace(encode(t, testManifest()), `"shapes":`, `"Shapes":`, 1)
	q, _ := request(t, writeRelease(t, m), twoRoles, linuxNative)
	r, err := Get(context.Background(), q)
	if err != nil || r.Entry != linuxNative {
		t.Errorf("%+v, %v", r, err)
	}
}

// A role or a name that leaves its directory is refused where the file is
// written or asked for, whatever has read the manifest: here nothing has.
func TestGetterRefusesNamesThatLeave(t *testing.T) {
	s := serveRelease(t, encode(t, testManifest()))
	dir := writeRelease(t, encode(t, testManifest()))
	for _, tc := range []struct{ role, name string }{
		{"x/../../evil", "vm/vmlinuz"}, {`x\..\..\evil`, "vm/vmlinuz"}, {"..", "vm/vmlinuz"},
		{"", "vm/vmlinuz"}, {"Kernel", "vm/vmlinuz"},
		{"kernel", "../other"}, {"kernel", "vm/../../other"}, {"kernel", "/etc/passwd"},
		{"kernel", `..\other`}, {"kernel", "vm//vmlinuz"}, {"kernel", "."}, {"kernel", ""},
	} {
		for _, b := range []base{{dir: dir}, {url: s.URL + "/rel"}} {
			q, _ := request(t, "the source", twoRoles)
			g := &getter{q: q, base: b, cache: t.TempDir()}
			err := g.files(context.Background(), &Relay{Files: map[RelayRole]RelayFile{
				RelayRole(tc.role): {Name: tc.name}}})
			wantFixable(t, err, "leaves", "the source")
			if left, _ := os.ReadDir(q.Dir); len(left) != 0 || len(s.took()) != 0 {
				t.Errorf("%+v: wrote %v, or asked for it", tc, left)
			}
		}
	}
}

// Downloaded files are kept under a key of the source and its manifest, and
// used again while neither changes (DRV-77); the manifest is asked for on
// each build. Local sources are not kept.
func TestGetCache(t *testing.T) {
	m := encode(t, testManifest())
	s := serveRelease(t, m)
	q, lines := request(t, s.URL+"/rel", linuxNative)
	get := func(want ...string) {
		t.Helper()
		s.took()
		q.Dir = t.TempDir()
		if _, err := Get(context.Background(), q); err != nil {
			t.Fatal(err)
		}
		if got := s.took(); !slices.Equal(got, want) {
			t.Errorf("asked %v, want %v", got, want)
		}
	}
	get("/rel/"+manifestName, "/rel/relay_linux_amd64")
	get("/rel/" + manifestName)
	if want := []string{"Downloading relay 1.2.3 from " + s.URL + "/rel"}; !slices.Equal(*lines, want) {
		t.Errorf("said %q, want %q", *lines, want)
	}
	// The same release from another source value, and another manifest at the
	// same one: neither uses what was kept.
	q.Source += "/"
	get("/rel/"+manifestName, "/rel/relay_linux_amd64")
	s.put("/rel/"+manifestName, m+"\n")
	get("/rel/"+manifestName, "/rel/relay_linux_amd64")

	q, _ = request(t, writeRelease(t, m), linuxNative)
	if _, err := Get(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(q.CacheDir); len(left) != 0 {
		t.Errorf("a local source left %v in the cache", left)
	}
}

// A source that fails is the error even when the cache has its files: what
// an earlier build got is not used in its place (FORM-23).
func TestGetNoOldFilesForAFailedSource(t *testing.T) {
	s := serveRelease(t, encode(t, testManifest()))
	q, _ := request(t, s.URL+"/rel", linuxNative)
	if _, err := Get(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	s.Close()
	_, err := Get(context.Background(), q)
	wantFixable(t, err, q.Source, manifestName)
}

// A download that breaks off is tried again, three times in all, and leaves
// nothing in the cache or the build's directory when it never completes.
func TestGetInterruptedDownload(t *testing.T) {
	for _, tc := range []struct {
		broken int
		ok     bool
	}{{2, true}, {3, false}} {
		s := serveRelease(t, encode(t, testManifest()))
		n := 0
		s.answer = func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.HasSuffix(r.URL.Path, "relay_linux_amd64") || n == tc.broken {
				return false
			}
			n++
			w.Header().Set("Content-Length", "100000")
			fmt.Fprint(w, "half of it")
			return true
		}
		q, lines := request(t, s.URL+"/rel", linuxNative)
		_, err := Get(context.Background(), q)
		if (err == nil) != tc.ok {
			t.Fatalf("%d broken downloads: %v", tc.broken, err)
		}
		// One line for the download and one for each time it is tried again.
		if len(*lines) != 3 || !strings.Contains((*lines)[1], "trying again") {
			t.Errorf("said %q", *lines)
		}
		if tc.ok {
			continue
		}
		wantFixable(t, err, "relay_linux_amd64", q.Source)
		for _, root := range []string{q.Dir, q.CacheDir} {
			_ = filepath.WalkDir(root, func(p string, d os.DirEntry, _ error) error {
				if !d.IsDir() {
					t.Errorf("%s was left", p)
				}
				return nil
			})
		}
	}
}

// A 5xx is tried three times, a 4xx once, and a server that stops sending is
// given up on.
func TestGetRetries(t *testing.T) {
	for _, tc := range []struct{ status, asked int }{{503, 3}, {403, 1}} {
		s := serveRelease(t, "")
		s.answer = func(w http.ResponseWriter, _ *http.Request) bool {
			w.WriteHeader(tc.status)
			return true
		}
		q, _ := request(t, s.URL+"/rel", linuxNative)
		_, err := Get(context.Background(), q)
		wantFixable(t, err, fmt.Sprint(tc.status))
		if got := len(s.took()); got != tc.asked {
			t.Errorf("%d: asked %d times, want %d", tc.status, got, tc.asked)
		}
	}
	s := serveRelease(t, "")
	stall = 50 * time.Millisecond
	s.answer = func(w http.ResponseWriter, r *http.Request) bool {
		fmt.Fprint(w, "{")
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
		return true
	}
	q, _ := request(t, s.URL+"/rel", linuxNative)
	_, err := Get(context.Background(), q)
	wantFixable(t, err, errStalled.Error())
}

// A body that ends in good order only because the download was given up on is
// not taken as whole, and one that ends by itself is. (TestGetRetries' server
// that stops sending ends its answer so, now and then.)
func TestCanceledDownloadIsNotWhole(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		ctx, cancel := context.WithCancelCause(context.Background())
		defer cancel(nil)
		var want error
		if canceled {
			want = errStalled
			cancel(want)
		}
		timer := time.NewTimer(time.Hour)
		defer timer.Stop()
		data, err := io.ReadAll(&stallReader{ctx: ctx, r: strings.NewReader("half"),
			timer: timer})
		if string(data) != "half" || !errors.Is(err, want) {
			t.Errorf("canceled %v: read %q, %v, want %v", canceled, data, err, want)
		}
	}
}

// A redirect is followed to https and to nothing else, once; and a failure
// after one does not print the address it led to, which can be signed.
func TestGetRedirects(t *testing.T) {
	s := serveRelease(t, encode(t, testManifest()))
	to := ""
	s.answer = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/moved/"+manifestName {
			return false
		}
		http.Redirect(w, r, to, http.StatusFound)
		return true
	}
	q, _ := request(t, s.URL+"/moved", "test-image/v1")
	to = s.URL + "/rel/" + manifestName + "?sig=hunter2"
	if _, err := Get(context.Background(), q); err != nil {
		t.Errorf("a redirect to https: %v", err)
	}
	s.took()
	to = strings.Replace(to, "https:", "http:", 1)
	_, err := Get(context.Background(), q)
	wantFixable(t, err, "not https")
	if strings.Contains(err.Error(), "hunter2") || len(s.took()) != 1 {
		t.Errorf("a redirect to http: %v", err)
	}
	to = "https://127.0.0.1:1/?sig=hunter2"
	if _, err := Get(context.Background(), q); err == nil ||
		strings.Contains(err.Error(), "hunter2") {
		t.Errorf("a redirect to nowhere: %v", err)
	}
}

// Each check against a file that is not the one the manifest states: with
// none it is used, unhashed; with the others it stops the build, no later
// entry is tried, and the bad download is not kept for the next build.
func TestGetChecksChangedFile(t *testing.T) {
	m := encode(t, testManifest())
	digest := "sha256:" + hexSHA256([]byte(m))
	good := releaseFiles["relay_linux_amd64"]
	for name, changed := range map[string]string{
		"longer":           good + "x",
		"of the same size": strings.Replace(good, "linux", "LINUX", 1),
	} {
		for _, verify := range []string{"none", "manifest", digest} {
			t.Run(name+" "+verify[:4], func(t *testing.T) {
				s := serveRelease(t, m)
				s.put("/rel/relay_linux_amd64", changed)
				dir := writeRelease(t, m)
				write(t, filepath.Join(dir, "relay_linux_amd64"), changed)
				for _, src := range []string{dir, s.URL + "/rel"} {
					q, _ := request(t, src, linuxNative, twoRoles)
					q.Check = check(t, verify)
					r, err := Get(context.Background(), q)
					if verify == "none" {
						if err != nil || content(t, r.Files[RelayBinary].Path) != changed {
							t.Errorf("%s: %+v, %v", src, r, err)
						}
						continue
					}
					wantFixable(t, err, "relay_linux_amd64", src, q.Check.Asked)
					if slices.Contains(s.took(), "/rel/vm/vmlinuz") {
						t.Error("the next entry was tried")
					}
					if src == dir {
						continue
					}
					s.put("/rel/relay_linux_amd64", good)
					if _, err := Get(context.Background(), q); err != nil {
						t.Errorf("after the source was put right: %v", err)
					}
				}
			})
		}
	}
}

// The operator's digest is compared before the manifest is parsed.
func TestGetChecksManifestFirst(t *testing.T) {
	dir := writeRelease(t, "{not a manifest")
	q, _ := request(t, dir, linuxNative)
	q.Check = check(t, "sha256:"+strings.Repeat("0", 64))
	_, err := Get(context.Background(), q)
	wantFixable(t, err, "the relay's manifest", dir, strings.Repeat("0", 64))
}

// A file the manifest names and the source lacks is an error that names it.
func TestGetMissingFile(t *testing.T) {
	m := encode(t, testManifest())
	dir := writeRelease(t, m)
	if err := os.Remove(filepath.Join(dir, "relay_linux_amd64")); err != nil {
		t.Fatal(err)
	}
	s := serveRelease(t, m)
	delete(s.files, "/rel/relay_linux_amd64")
	for _, src := range []string{dir, s.URL + "/rel"} {
		q, _ := request(t, src, linuxNative, twoRoles)
		_, err := Get(context.Background(), q)
		wantFixable(t, err, "relay_linux_amd64", src, "in w.toml")
	}
}

// No entry available names the list and the source, and downloads nothing.
func TestGetNoEntry(t *testing.T) {
	s := serveRelease(t, encode(t, testManifest()))
	q, lines := request(t, s.URL+"/rel", linuxNative)
	q.Arch = "arm64"
	_, err := Get(context.Background(), q)
	wantFixable(t, err, linuxNative, q.Source, "arm64")
	if len(*lines) != 0 || len(s.took()) != 1 {
		t.Errorf("said %q", *lines)
	}
}
