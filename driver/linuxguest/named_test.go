package linuxguest

import (
	"bytes"
	"errors"
	"io"
	stdlog "log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
)

// mediaServer serves an image's media, and counts what is asked of it.
type mediaServer struct {
	*httptest.Server
	gets, heads atomic.Int32

	mu       sync.Mutex
	content  string
	modified time.Time // none is not sent
	hold     chan struct{}
	cut      bool   // end the response halfway
	redirect string // the address every request is sent on to
}

func (m *mediaServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	content, modified, hold, cut := m.content, m.modified, m.hold, m.cut
	redirect := m.redirect
	m.mu.Unlock()
	if redirect != "" {
		http.Redirect(w, r, redirect, http.StatusFound)
		return
	}
	if !modified.IsZero() {
		w.Header().Set("Last-Modified", modified.UTC().Format(http.TimeFormat))
	}
	if r.Method == http.MethodHead {
		m.heads.Add(1)
		return
	}
	m.gets.Add(1)
	if hold != nil {
		<-hold
	}
	if cut {
		w.Header().Set("Content-Length", "1000000")
	}
	_, _ = io.WriteString(w, content)
}

// change makes f's changes to what m serves.
func (m *mediaServer) change(f func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f()
}

func (m *mediaServer) set(content string, modified time.Time) {
	m.change(func() { m.content, m.modified = content, modified })
}

// newMedia gives the test an image cache of its own, and a server that every
// image's media comes from.
func newMedia(t *testing.T) *mediaServer {
	t.Helper()
	home := t.TempDir()
	for _, v := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(v, home)
	}
	// The server is local: no proxy of the machine's is asked for it.
	t.Setenv("NO_PROXY", "127.0.0.1")
	t.Setenv("no_proxy", "127.0.0.1")
	m := &mediaServer{content: "media 1", modified: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	m.Server = httptest.NewServer(m)
	t.Cleanup(m.Close)
	old := imageURL
	imageURL = func(name string) string { return m.URL + "/" + name }
	t.Cleanup(func() { imageURL = old })
	return m
}

func mustPrepare(t *testing.T, name string, update bool) (path, log string) {
	t.Helper()
	var said bytes.Buffer
	path, err := PrepareNamed(name, update, &said)
	if err != nil {
		t.Fatalf("PrepareNamed(%s, update %v): %v\n%s", name, update, err, &said)
	}
	return path, said.String()
}

func wantContent(t *testing.T, path, want string) {
	t.Helper()
	if b, err := os.ReadFile(path); err != nil || string(b) != want {
		t.Errorf("%s holds %q (%v), want %q", path, b, err, want)
	}
}

// Each name is downloaded over https from its distribution's host, for this
// machine's processor, and no two share an address or a file.
func TestImageNamesAddresses(t *testing.T) {
	newMedia(t) // for the cache; the addresses are cloudImageURL's
	arch := map[string][]string{"amd64": {"amd64", "x86_64"}, "arm64": {"arm64", "aarch64"}}
	host := map[string]string{
		"alpine": "https://dl-cdn.alpinelinux.org/", "debian": "https://cloud.debian.org/",
		"ubuntu": "https://cloud-images.ubuntu.com/",
	}
	urls, paths := map[string]bool{}, map[string]bool{}
	for _, name := range ImageNames() {
		url, path := cloudImageURL(name), imagePath(name)
		distro, _, _ := strings.Cut(name, ":")
		if !strings.HasPrefix(url, host[distro]) || host[distro] == "" {
			t.Errorf("%s is downloaded from %q", name, url)
		}
		if a := arch[runtime.GOARCH]; a != nil && !strings.Contains(url, a[0]) &&
			!strings.Contains(url, a[1]) {
			t.Errorf("%s is downloaded from %q, which is not for %s", name, url, runtime.GOARCH)
		}
		if urls[url] || paths[path] {
			t.Errorf("%s shares its address %s or its file %s", name, url, path)
		}
		urls[url], paths[path] = true, true
		if got := ImageName(path); got != name {
			t.Errorf("ImageName(%s) = %q, want %q", path, got, name)
		}
	}
	if got := ImageName("/some/disk.qcow2"); got != "" {
		t.Errorf("ImageName of another file = %q", got)
	}
}

// Looking an image up creates nothing and asks the network for nothing,
// whether it is there or not; preparing it downloads it once.
func TestPrepareNamedOnce(t *testing.T) {
	m := newMedia(t)
	if path, err := PreparedImage("alpine:3.21", io.Discard); path != "" || err != nil {
		t.Fatalf("PreparedImage before = %q, %v", path, err)
	}
	if _, err := os.Stat(driver.CacheDir()); !os.IsNotExist(err) {
		t.Errorf("looking the image up made %s (%v)", driver.CacheDir(), err)
	}
	path, log := mustPrepare(t, "alpine:3.21", false)
	wantContent(t, path, "media 1")
	if !strings.Contains(log, "[warden] downloading "+m.URL+"/alpine:3.21\n") {
		t.Errorf("log = %q", log)
	}
	if got, err := PreparedImage("alpine:3.21", io.Discard); got != path || err != nil {
		t.Errorf("PreparedImage after = %q, %v; want %q", got, err, path)
	}
	if again, _ := mustPrepare(t, "alpine:3.21", false); again != path {
		t.Errorf("prepared again at %q, not %q", again, path)
	}
	if g, h := m.gets.Load(), m.heads.Load(); g != 1 || h != 0 {
		t.Errorf("%d downloads and %d looks, want 1 and 0", g, h)
	}
	// The download is recorded as warden image list and verify read it.
	if src, ok := LayerCache().Source(path); !ok || src.URL != m.URL+"/alpine:3.21" {
		t.Errorf("recorded source = %+v, %v", src, ok)
	}
	if left, _ := filepath.Glob(filepath.Join(ImageDir(), "*.partial")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

// A copy that is not what was recorded is not used: it counts as missing, and
// is downloaded again.
func TestDamagedCopy(t *testing.T) {
	newMedia(t)
	path, _ := mustPrepare(t, "alpine:3.21", false)
	if err := os.WriteFile(path, []byte("spoiled"), 0o644); err != nil {
		t.Fatal(err)
	}
	var said bytes.Buffer
	if got, err := PreparedImage("alpine:3.21", &said); got != "" || err != nil {
		t.Errorf("PreparedImage = %q, %v", got, err)
	}
	want := "[warden] the prepared copy " + path +
		" is damaged: its digest is not the one recorded\n"
	if said.String() != want {
		t.Errorf("said %q, want %q", said.String(), want)
	}
	wantContent(t, path, "spoiled") // looking changes nothing
	mustPrepare(t, "alpine:3.21", false)
	wantContent(t, path, "media 1")
}

func TestUpdateNamed(t *testing.T) {
	first := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, c := range []struct {
		name     string
		modified time.Time
		content  string
		says     string
	}{
		{"older media", first.Add(-time.Hour), "media 1", "alpine:3.21 is the newest"},
		{"the same media", first, "media 1", "alpine:3.21 is the newest"},
		{"newer media", first.Add(time.Hour), "media 2", "a newer alpine:3.21 is there"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMedia(t)
			path, _ := mustPrepare(t, "alpine:3.21", false)
			m.set("media 2", c.modified)
			got, log := mustPrepare(t, "alpine:3.21", true)
			if got != path || !strings.Contains(log, c.says) {
				t.Errorf("updated %q to %q, saying %q", path, got, log)
			}
			wantContent(t, path, c.content)
		})
	}
}

// An update of an image that is not there is its first download, which needs no
// look for a newer one.
func TestUpdateMissing(t *testing.T) {
	m := newMedia(t)
	path, _ := mustPrepare(t, "alpine:3.21", true)
	wantContent(t, path, "media 1")
	if g, h := m.gets.Load(), m.heads.Load(); g != 1 || h != 0 {
		t.Errorf("%d downloads and %d looks, want 1 and 0", g, h)
	}
}

// An update that cannot look stops, keeps the copy, and does not call it the
// newest.
func TestUpdateCannotLook(t *testing.T) {
	for name, stop := range map[string]func(m *mediaServer){
		"the server is gone": func(m *mediaServer) { m.Close() },
		"it gives no date":   func(m *mediaServer) { m.set("media 2", time.Time{}) },
	} {
		t.Run(name, func(t *testing.T) {
			m := newMedia(t)
			path, _ := mustPrepare(t, "alpine:3.21", false)
			stop(m)
			var said bytes.Buffer
			_, err := PrepareNamed("alpine:3.21", true, &said)
			if err == nil || !strings.HasPrefix(err.Error(),
				"could not look for a newer alpine:3.21 at "+m.URL+"/alpine:3.21: ") {
				t.Errorf("err = %v", err)
			}
			if strings.Contains(said.String(), "newest") {
				t.Errorf("said %q", said.String())
			}
			wantContent(t, path, "media 1")
		})
	}
}

// Two that need one missing image download it once; the second waits, and says
// so.
func TestPrepareNamedTwiceAtOnce(t *testing.T) {
	m := newMedia(t)
	m.change(func() { m.hold = make(chan struct{}) })
	type result struct {
		path, log string
		err       error
	}
	done := make(chan result, 2)
	waiting := make(chan struct{}, 2)
	for range 2 {
		go func() {
			var said waitLog
			said.waiting = waiting
			path, err := PrepareNamed("alpine:3.21", false, &said)
			done <- result{path, said.String(), err}
		}()
	}
	select {
	case <-waiting: // one downloads, and the other has met its lock
	case <-time.After(time.Minute):
		t.Error("neither said that it waits")
	}
	close(m.hold)
	a, b := <-done, <-done
	if a.err != nil || b.err != nil || a.path != b.path {
		t.Fatalf("prepared %+v and %+v", a, b)
	}
	if g := m.gets.Load(); g != 1 {
		t.Errorf("%d downloads, want 1", g)
	}
	wantContent(t, a.path, "media 1")
}

// waitLog tells waiting when the wait for another process is said.
type waitLog struct {
	bytes.Buffer
	waiting chan struct{}
}

func (w *waitLog) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "is preparing alpine:3.21; waiting for it") {
		w.waiting <- struct{}{}
	}
	return w.Buffer.Write(p)
}

// A download that ends early leaves nothing that a build would use, and says
// what curl said; the part that a killed one leaves is not used either.
func TestInterruptedDownload(t *testing.T) {
	m := newMedia(t)
	m.change(func() { m.cut = true })
	_, err := PrepareNamed("alpine:3.21", false, io.Discard)
	if err == nil || !strings.HasPrefix(err.Error(),
		"could not download alpine:3.21 from "+m.URL+"/alpine:3.21: curl: (") {
		t.Errorf("err = %v", err)
	}
	path := imagePath("alpine:3.21")
	if err := os.WriteFile(path+".partial", []byte("half of a longer image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := PreparedImage("alpine:3.21", io.Discard); got != "" || err != nil {
		t.Errorf("PreparedImage = %q, %v", got, err)
	}
	m.change(func() { m.cut = false })
	mustPrepare(t, "alpine:3.21", false)
	wantContent(t, path, "media 1")
}

// An image's server may send the download and the look on to another address, as
// a distribution does to its mirrors: one of https is followed, and no other is
// asked for anything, since TLS is all that vouches for an image.
func TestRedirectsStayOnHTTPS(t *testing.T) {
	m := newMedia(t)
	path, _ := mustPrepare(t, "alpine:3.21", false)
	var asked atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.Header().Set("Last-Modified", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat))
		_, _ = io.WriteString(w, "a mirror's media")
	}))
	defer plain.Close()
	// curl does not trust this server's certificate: that curl went there to see
	// it is what shows the redirect followed.
	reached := make(chan struct{}, 100)
	secure := httptest.NewUnstartedServer(http.NotFoundHandler())
	secure.Config.ErrorLog = stdlog.New(io.Discard, "", 0)
	secure.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			reached <- struct{}{}
		}
	}
	secure.StartTLS()
	defer secure.Close()
	for _, c := range []struct {
		name, image string // the look is alpine's, prepared above; debian's is downloaded
		says        string
	}{
		{"the download", "debian:bookworm", "could not download debian:bookworm from "},
		{"the look", "alpine:3.21", "could not look for a newer alpine:3.21 at "},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, to := range []*httptest.Server{plain, secure} {
				m.change(func() { m.redirect = to.URL + "/media" })
				_, err := PrepareNamed(c.image, true, io.Discard)
				if err == nil || !strings.HasPrefix(err.Error(), c.says) {
					t.Errorf("redirected to %s: err = %v", to.URL, err)
				}
			}
			if n := asked.Load(); n != 0 {
				t.Errorf("the http address was asked %d times", n)
			}
			select {
			case <-reached:
			case <-time.After(10 * time.Second):
				t.Error("the https address was not asked")
			}
			for len(reached) > 0 {
				<-reached
			}
		})
	}
	wantContent(t, path, "media 1")
	if _, err := os.Stat(imagePath("debian:bookworm")); !os.IsNotExist(err) {
		t.Errorf("an image was kept (%v)", err)
	}
}

// A disk that is full, or an image that cannot be put there, is not reported as
// the network's failure, which curl's own words of a broken pipe would be.
func TestDownloadNotWritten(t *testing.T) {
	for _, c := range []struct {
		name string
		stop func(t *testing.T, partial string) error // t is the subtest's, which it may skip
		says string
	}{
		{"a full disk", func(t *testing.T, partial string) error {
			if _, err := os.Stat("/dev/full"); err != nil {
				t.Skip("this system has no /dev/full")
			}
			return os.Symlink("/dev/full", partial)
		}, "no space left on device"},
		{"a file that cannot be made", func(_ *testing.T, partial string) error {
			return os.Mkdir(partial, 0o755)
		}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMedia(t)
			// Longer than a pipe holds, so that curl fails too.
			m.set(strings.Repeat("media", 1<<18), time.Time{})
			path := cachedImagePath("alpine:3.21")
			if err := c.stop(t, path+".partial"); err != nil {
				t.Fatal(err)
			}
			_, err := PrepareNamed("alpine:3.21", false, io.Discard)
			var fe *driver.FixableError
			if !errors.As(err, &fe) || !strings.Contains(err.Error(), c.says) ||
				!strings.HasPrefix(fe.Fix, "check the space and the permissions of "+ImageDir()) {
				t.Errorf("err = %v, fix %q", err, fe)
			}
		})
	}
}

// Without curl a missing image cannot be prepared, and a prepared one is used.
func TestPreparedImageNoCurl(t *testing.T) {
	newMedia(t)
	path, _ := mustPrepare(t, "alpine:3.21", false)
	t.Setenv("PATH", t.TempDir())
	if got, err := PreparedImage("alpine:3.21", io.Discard); got != path || err != nil {
		t.Errorf("PreparedImage(prepared) = %q, %v", got, err)
	}
	if _, err := PreparedImage("ubuntu:24.04", io.Discard); err == nil ||
		!strings.Contains(err.Error(), "needs curl") {
		t.Errorf("PreparedImage(missing) = %v", err)
	}
}
