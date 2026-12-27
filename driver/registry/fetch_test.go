package registry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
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
