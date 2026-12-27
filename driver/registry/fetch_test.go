package registry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
)

// serve starts an https registry that answers as h does, whose certificate
// SSL_CERT_FILE names, and returns it with its server.
func serve(t *testing.T, h http.HandlerFunc) (Registry, *httptest.Server) {
	t.Helper()
	s := httptest.NewUnstartedServer(h)
	s.Config.ErrorLog = nil
	s.StartTLS()
	t.Cleanup(s.Close)
	certs := filepath.Join(t.TempDir(), "ca.pem")
	write(t, certs, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE",
		Bytes: s.Certificate().Raw})))
	t.Setenv(envCertFile, certs)
	t.Setenv(envCertDir, "")
	t.Setenv("NO_PROXY", "*")
	return parseOne(t, s.URL), s
}

func parseOne(t *testing.T, base string) Registry {
	t.Helper()
	regs, err := ParseList(base)
	if err != nil {
		t.Fatal(err)
	}
	return regs[0]
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// limit shortens the bounds for a test.
func limit(t *testing.T, all, gap time.Duration) {
	t.Helper()
	oldFile, oldAll, oldGap, oldAbandon := fileTime, programTime, programGap, abandon
	fileTime, programTime, programGap, abandon = all, all, gap, 10*time.Millisecond
	t.Cleanup(func() {
		fileTime, programTime, programGap, abandon = oldFile, oldAll, oldGap, oldAbandon
	})
}

func TestRead(t *testing.T) {
	text := encode(t, testFile(testEntry()))
	user := ""
	reg, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		name, _, _ := r.BasicAuth()
		user += r.Method + r.URL.Path + name + " "
		if r.URL.Path != "/drivers/qemu.json" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, text)
	})
	dir := t.TempDir()
	write(t, filepath.Join(dir, "drivers", "qemu.json"), text)
	reg.url.User = nil
	for _, r := range []Registry{reg, parseOne(t, dir)} {
		f, err := r.Read(t.Context(), "qemu")
		if err != nil || f == nil || len(f.Entries) != 1 {
			t.Errorf("%s: %+v, %v", r, f, err)
		}
		if f, err := r.Read(t.Context(), "vz"); f != nil || err != nil {
			t.Errorf("%s has vz: %+v, %v", r, f, err)
		}
	}
	// A user of the base is sent, and shown nowhere.
	withUser := parseOne(t, strings.Replace(reg.String(), "https://", "https://ana:pw@", 1))
	if _, err := withUser.Read(t.Context(), "qemu"); err != nil {
		t.Error(err)
	}
	if want := "GET/drivers/qemu.json GET/drivers/vz.json GET/drivers/qemu.jsonana "; user != want {
		t.Errorf("asked %q, want %q", user, want)
	}
}

// A registry that fails is never one that does not have the name, and the
// error has the file's place, and no password.
func TestReadFails(t *testing.T) {
	big := false
	_, s := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		if big {
			_, _ = io.WriteString(w, strings.Repeat(" ", maxFile+1))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	})
	reg := parseOne(t, strings.Replace(s.URL, "https://", "https://ana:hidden@", 1))
	fails := func(r Registry, want string) {
		t.Helper()
		f, err := r.Read(t.Context(), "qemu")
		var fe *FileError
		if f != nil || !errors.As(err, &fe) || !strings.Contains(err.Error(), want) ||
			!strings.Contains(fe.Place, "qemu.json") || strings.Contains(err.Error(), "hidden") {
			t.Errorf("%s: %+v, %v, want %q", r, f, err, want)
		}
	}
	fails(reg, "the server answered 500 Internal Server Error")
	big = true
	fails(reg, "is longer than 4 MiB")
	s.Close()
	fails(reg, "refused")
	dir := t.TempDir()
	write(t, filepath.Join(dir, "drivers", "qemu.json"), "{}")
	fails(parseOne(t, dir), "is not a driver's file of a registry")
	if err := os.MkdirAll(filepath.Join(dir, "b", "drivers", "qemu.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	fails(parseOne(t, filepath.Join(dir, "b")), "qemu.json") // a directory cannot be read
}

// Redirects: ten to https are followed, an eleventh and one to http are not,
// and no error names an address one led to.
func TestRedirects(t *testing.T) {
	var most int
	var last string
	reg, s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		n := len(r.URL.Query().Get("n"))
		switch {
		case n < most:
			http.Redirect(w, r, "/x?n="+strings.Repeat("1", n+1), http.StatusFound)
		case last != "":
			http.Redirect(w, r, last, http.StatusFound)
		default:
			fmt.Fprint(w, encode(t, testFile()))
		}
	})
	most = 10
	if f, err := reg.Read(t.Context(), "qemu"); err != nil || f == nil {
		t.Errorf("ten redirects: %v", err)
	}
	for _, tc := range []struct {
		most       int
		last, want string
	}{
		{11, "", "redirects more than 10 times"},
		{0, strings.Replace(s.URL, "https", "http", 1) + "/?sig=hidden", "is not https"},
		{0, "https://127.0.0.1:1/?sig=hidden", "refused"},
		{0, "https://127.0.0.1:1/%zz?sig=hidden", "redirects to what is not an address"},
		{0, "https://127.0.0.1:x/?sig=hidden", "redirects to what is not an address"},
	} {
		most, last = tc.most, tc.last
		_, err := reg.Read(t.Context(), "qemu")
		if err == nil || !strings.Contains(err.Error(), tc.want) ||
			strings.Contains(err.Error(), "hidden") {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

// dialing makes every connection of the test with dial.
func dialing(t *testing.T, dial func(address string) (net.Conn, error)) {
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

// Go's and the system's errors of a request name the host, which can be a part
// of a password, and repeat what the server sent. An error says what kind of
// failure it was, and has none of that: in each, "hidden" is what may not show.
func TestFailuresHoldNoAddress(t *testing.T) {
	const base = "https://hidden/x@a.example"
	_, s := serve(t, func(http.ResponseWriter, *http.Request) {})
	fails := func(what, want string, dial func(address string) (net.Conn, error)) {
		t.Helper()
		dialing(t, dial)
		reg := parseOne(t, base)
		_, err := reg.Read(t.Context(), "qemu")
		if err == nil || err.Error() != "drivers/qemu.json of registry 1: "+want {
			t.Errorf("%s: %v, want %s", what, err, want)
		}
		err = reg.Fetch(t.Context(), Entry{Name: "qemu", Location: "../q"},
			filepath.Join(t.TempDir(), "q"))
		if err == nil || err.Error() != "q of registry 1: "+want {
			t.Errorf("%s, of a driver: %v, want %s", what, err, want)
		}
	}
	// failing is a connection that is not made, as net reports it.
	failing := func(op string, err error) func(string) (net.Conn, error) {
		return func(address string) (net.Conn, error) {
			return nil, &net.OpError{Op: op, Net: "tcp hidden " + address, Err: err}
		}
	}
	fails("no address", "no such host",
		failing("dial", &net.DNSError{Name: "hidden", Err: "no such host", IsNotFound: true}))
	fails("no DNS", "the lookup of its host failed",
		failing("dial", &net.DNSError{Name: "hidden", Err: "hidden", IsTimeout: true}))
	fails("refused", syscall.ECONNREFUSED.Error(),
		failing("dial", os.NewSyscallError("connect", syscall.ECONNREFUSED)))
	fails("the proxy", "cannot reach the proxy HTTPS_PROXY names: no such host",
		failing("proxyconnect", &net.DNSError{Name: "hidden", IsNotFound: true}))
	fails("slow", "the connection timed out", failing("dial", os.ErrDeadlineExceeded))
	fails("an error of no kind", "the connection failed, or its answer is not valid",
		failing("dial", errors.New("hidden")))
	// The server's certificate is for example.com.
	fails("another host's certificate", "the certificate is for another host",
		func(string) (net.Conn, error) { return net.Dial("tcp", s.Listener.Addr().String()) })
}

// What a server or a proxy sends that is no answer is not repeated either.
func TestBadAnswersAreNotRepeated(t *testing.T) {
	var raw string
	reg, _ := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		c, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = io.WriteString(c, raw)
		_ = c.Close()
	})
	for _, tc := range []struct{ answer, want string }{
		{"HTTP/1.1 302 Found\r\nLocation: https://a.example/\x01?sig=hidden\r\n\r\n",
			"its answer is not valid"},
		{"HTTP/1.1 hidden\r\n\r\n", "its answer is not valid"},
		{"HTTP/1.1 500 hidden\r\n\r\n", "the server answered 500 Internal Server Error"},
		{"", "ended before the whole answer"},
		{"HTTP/1.1 200 OK\r\nContent-Length: 9\r\n\r\n{", "ended before the whole answer"},
		{"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\nhidden\r\n",
			"its answer is not valid"},
	} {
		raw = tc.answer
		_, err := reg.Read(t.Context(), "qemu")
		if err == nil || !strings.Contains(err.Error(), tc.want) ||
			strings.Contains(err.Error(), "hidden") {
			t.Errorf("%q: %v, want %s", tc.answer, err, tc.want)
		}
	}
}

// A proxy that does not connect is named as one, by its status.
func TestProxyAnswers(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		c, _, _ := http.NewResponseController(w).Hijack()
		_, _ = io.WriteString(c, "HTTP/1.1 407 hidden\r\n\r\n")
		_ = c.Close()
	}))
	defer proxy.Close()
	d, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		t.Fatal("no transport")
	}
	was := d.Proxy
	t.Cleanup(func() { d.Proxy = was })
	d.Proxy = func(*http.Request) (*url.URL, error) { return url.Parse(proxy.URL) }
	_, err := parseOne(t, "https://hidden/x@a.example").Read(t.Context(), "qemu")
	if err == nil || err.Error() != "drivers/qemu.json of registry 1: the proxy HTTPS_PROXY "+
		"names answered 407 Proxy Authentication Required" {
		t.Errorf("%v", err)
	}
}

// A proxy that is not an address is named by its variable: Go's error has the
// whole of it, with its password.
func TestProxyRefused(t *testing.T) {
	d, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		t.Fatal("no transport")
	}
	was := d.Proxy
	t.Cleanup(func() { d.Proxy = was })
	d.Proxy = func(*http.Request) (*url.URL, error) {
		return nil, errors.New(`invalid proxy address "ana:hidden%zz@proxy"`)
	}
	_, err := parseOne(t, "https://a.example").Read(t.Context(), "qemu")
	var fe *driver.FixableError
	if !errors.As(err, &fe) || !strings.Contains(err.Error(), "HTTPS_PROXY is not an address") ||
		strings.Contains(err.Error(), "hidden") {
		t.Errorf("%v", err)
	}
}

// A read that gets nothing, one that gets a byte now and then, and one the
// user stops all end (REG-44).
func TestBounds(t *testing.T) {
	pace := make(chan time.Duration, 1)
	reg, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		every := <-pace
		for r.Context().Err() == nil {
			_, _ = io.WriteString(w, " ")
			_ = http.NewResponseController(w).Flush()
			select {
			case <-r.Context().Done():
			case <-time.After(every):
			}
		}
	})
	e := testEntry()
	entry := Entry{Name: "qemu", Location: fmt.Sprint(e["location"])}
	path := filepath.Join(t.TempDir(), "qemu")
	fetch := func(ctx context.Context) error { return reg.Fetch(ctx, entry, path) }

	limit(t, time.Hour, 50*time.Millisecond)
	pace <- time.Hour
	if err := fetch(t.Context()); err == nil || !strings.Contains(err.Error(), "sent nothing for") {
		t.Errorf("a silent server: %v", err)
	}
	limit(t, 200*time.Millisecond, time.Minute)
	pace <- time.Millisecond
	if err := fetch(t.Context()); err == nil || !strings.Contains(err.Error(), "no whole file in") {
		t.Errorf("a slow server: %v", err)
	}
	pace <- time.Millisecond
	if _, err := reg.Read(t.Context(), "qemu"); err == nil ||
		!strings.Contains(err.Error(), "no whole file in") {
		t.Errorf("a slow registry's file: %v", err)
	}
	limit(t, time.Hour, time.Hour)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	pace <- time.Millisecond
	if err := fetch(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("an interrupted fetch: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a part of the file is left: %v", err)
	}
}

func TestFetch(t *testing.T) {
	const body = "a driver"
	sum := sha256.Sum256([]byte(body))
	digest := hex.EncodeToString(sum[:])
	reg, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/files/qemu" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, body)
	})
	dir := t.TempDir()
	write(t, filepath.Join(dir, "files", "qemu"), body)
	for _, r := range []Registry{reg, parseOne(t, dir)} {
		fetch := func(location string) (string, error) {
			path := filepath.Join(t.TempDir(), "got")
			err := r.Fetch(t.Context(), Entry{Name: "qemu", Location: location}, path)
			got, _ := os.ReadFile(path)
			if info, serr := os.Stat(path); err != nil && serr == nil {
				t.Errorf("%s: a file of %d bytes is left after %v", r, info.Size(), err)
			}
			return string(got), err
		}
		for _, location := range []string{"../files/qemu#sha256:" + digest, "../files/qemu"} {
			if got, err := fetch(location); err != nil || got != body {
				t.Errorf("%s: %s: %q, %v", r, location, got, err)
			}
		}
		other := strings.Repeat("0", 64)
		_, err := fetch("../files/qemu#sha256:" + other)
		if err == nil || !strings.Contains(err.Error(), digest) ||
			!strings.Contains(err.Error(), other) || !strings.Contains(err.Error(), "files") {
			t.Errorf("%s: another digest: %v", r, err)
		}
		if _, err := fetch("gone"); err == nil || !strings.Contains(err.Error(), "no such file") {
			t.Errorf("%s: a file that is not there: %v", r, err)
		}
	}
}

// SSL_CERT_FILE and SSL_CERT_DIR replace the machine's certificates, on every
// system, and one that gives none is an error that names it.
func TestCertificates(t *testing.T) {
	reg, _ := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, encode(t, testFile()))
	})
	file := os.Getenv(envCertFile)
	empty := filepath.Join(t.TempDir(), "empty.pem")
	write(t, empty, "nothing")
	for _, tc := range []struct{ file, dir, want string }{
		{file, "", ""},
		{"", filepath.Dir(file), ""},
		{"", t.TempDir() + string(os.PathListSeparator) + filepath.Dir(file), ""},
		{"", "", "certificate"}, // the machine's do not have it
		{empty, "", "SSL_CERT_FILE: "},
		{empty + ".gone", "", "SSL_CERT_FILE: "},
		{"", t.TempDir(), "SSL_CERT_DIR: "},
		{"", empty + ".gone", "SSL_CERT_DIR: "},
	} {
		t.Setenv(envCertFile, tc.file)
		t.Setenv(envCertDir, tc.dir)
		_, err := reg.Read(t.Context(), "qemu")
		if tc.want == "" && err != nil || tc.want != "" &&
			(err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%+v: %v", tc, err)
		}
		var fe *driver.FixableError
		if strings.HasPrefix(tc.want, "SSL_") && !errors.As(err, &fe) {
			t.Errorf("%+v: %v has no fix", tc, err)
		}
	}
}
