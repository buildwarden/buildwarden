package registry

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/buildwarden/buildwarden/driver"
)

// maxFile is the longest driver file a registry may serve (REG-42).
const maxFile = 4 << 20

// The bounds on a read (REG-44). Tests replace them.
var (
	fileTime    = 30 * time.Second // a registry's file, in all
	programTime = time.Hour        // a driver, in all
	programGap  = time.Minute      // a driver, without a byte
	// abandon is how long a read that was stopped may take to end. One of a
	// directory on a server that is gone may never end, and is left behind.
	abandon = time.Second
)

// FileError is a file of a registry that could not be read or is not valid,
// with its place (REG-38).
type FileError struct {
	Place string
	Err   error
}

func (e *FileError) Error() string { return e.Place + ": " + e.Err.Error() }

// Unwrap gives what is wrong.
func (e *FileError) Unwrap() error { return e.Err }

// Read reads what r says of the driver called name. It is nil, with no error,
// when r does not have the name (REG-4); any other failure is an error, and is
// never to be taken for that.
func (r Registry) Read(ctx context.Context, name string) (*File, error) {
	f, _, err := r.read(ctx, name)
	return f, err
}

// read is Read, with the bytes of the file.
func (r Registry) read(ctx context.Context, name string) (*File, []byte, error) {
	place := r.place(name)
	var data []byte
	err := bounded(ctx, fileTime, programGap, func(ctx context.Context, tick func()) error {
		body, err := open(ctx, place)
		if err != nil {
			return err
		}
		defer body.Close()
		got, err := io.ReadAll(io.LimitReader(ticking{ctx, body, tick}, maxFile+1))
		if err == nil && len(got) > maxFile {
			err = errors.New("is longer than 4 MiB")
		}
		if err == nil && ctx.Err() == nil {
			data = got
		}
		return err
	})
	if errors.Is(err, errNotThere) {
		return nil, nil, nil
	}
	var fixable *driver.FixableError // of this machine, and not of the registry
	if errors.As(err, &fixable) {
		return nil, nil, err
	}
	if err != nil {
		return nil, nil, &FileError{place.String(), err}
	}
	f, err := parseFile(name, data)
	if err != nil {
		return nil, nil, &FileError{place.String(), err}
	}
	return f, data, nil
}

// Fetch writes the driver of r's entry e to the new file path, which can then
// be run. Its digest is compared when e has one, and after any failure, a
// digest that differs included, the file is removed again: nothing that was
// not what the entry lists is left to be run.
func (r Registry) Fetch(ctx context.Context, e Entry, path string) error {
	from, err := r.locate(e)
	if err != nil {
		return err
	}
	err = bounded(ctx, programTime, programGap,
		func(ctx context.Context, tick func()) error {
			body, err := open(ctx, from)
			if err != nil {
				return err
			}
			defer body.Close()
			return save(path, ticking{ctx, body, tick}, e.Digest())
		})
	var fixable *driver.FixableError
	if err != nil && !errors.As(err, &fixable) {
		err = fmt.Errorf("%s: %w", from, err)
	}
	return err
}

// save writes body to the new file path and compares its digest with want,
// when there is one. The file is gone after any failure.
func save(path string, body io.Reader, want string) (err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	defer func() {
		if closed := f.Close(); err == nil {
			err = closed
		}
		if err != nil {
			err = errors.Join(err, removed(path))
		}
	}()
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), body); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); want != "" && got != want {
		return fmt.Errorf("its SHA-256 is %s, and the registry lists %s", got, want)
	}
	return nil
}

func removed(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// bounded runs read, which calls tick at each byte that arrives, for at most
// total, and at most gap without a tick. A read of a directory cannot be
// canceled, so one that does not end when it is stopped is left to itself.
func bounded(ctx context.Context, total, gap time.Duration,
	read func(ctx context.Context, tick func()) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	all := time.AfterFunc(total, func() {
		cancel(fmt.Errorf("gave no whole file in %v", total))
	})
	defer all.Stop()
	quiet := time.AfterFunc(gap, func() { cancel(fmt.Errorf("sent nothing for %v", gap)) })
	defer quiet.Stop()
	done := make(chan error, 1)
	go func() { done <- read(ctx, func() { quiet.Reset(gap) }) }()
	var err error
	select {
	case err = <-done:
	case <-ctx.Done():
		select {
		case err = <-done:
		case <-time.After(abandon):
			return context.Cause(ctx)
		}
	}
	if err != nil && ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

// ticking calls tick at each byte that arrives. An end that comes after ctx was
// canceled is that cancellation, and not the end of the file: a server that
// sees its client go can still end its answer in good order.
type ticking struct {
	ctx  context.Context
	r    io.Reader
	tick func()
}

func (t ticking) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if t.ctx.Err() != nil {
		return n, context.Cause(t.ctx)
	}
	if n > 0 {
		t.tick()
	}
	return n, err
}

// open opens a file of a registry, of this machine or over https.
func open(ctx context.Context, s source) (io.ReadCloser, error) {
	if s.url != nil {
		return get(ctx, s.url)
	}
	f, err := os.Open(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errNotThere
	}
	var pe *fs.PathError // its path is in the message already
	if errors.As(err, &pe) {
		return nil, pe.Err
	}
	return f, err
}

// get is a GET of an https address (REG-3). The proxy is that of the
// environment. No error of it, or of the body it returns, holds an address: see
// withoutAddress.
func get(ctx context.Context, u *url.URL) (io.ReadCloser, error) {
	t, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("this program has replaced Go's HTTP transport")
	}
	t = t.Clone()
	t.DisableCompression = true // the file as the server has it
	t.DisableKeepAlives = true  // one request for each file, and nothing left open
	roots, err := environmentRoots()
	if err != nil {
		return nil, err
	}
	if roots != nil {
		t.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	}
	t.Proxy = hidingAddress(t.Proxy)
	t.OnProxyConnectResponse = proxyAnswer
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("is not an address that can be asked")
	}
	resp, err := (&http.Client{Transport: goodRedirects{t}, CheckRedirect: onlyHTTPS}).Do(req)
	if err != nil {
		return nil, withoutAddress(err)
	}
	if resp.StatusCode == http.StatusOK {
		return answer{resp.Body}, nil
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errNotThere
	}
	return nil, fmt.Errorf("the server answered %d %s", resp.StatusCode,
		http.StatusText(resp.StatusCode))
}

// answer is the body of an answer, whose errors hold no address either.
type answer struct{ io.ReadCloser }

func (a answer) Read(p []byte) (int, error) {
	n, err := a.ReadCloser.Read(p)
	if err != nil && err != io.EOF {
		err = withoutAddress(err)
	}
	return n, err
}

// said is an error of a request in warden's own words, which hold no address.
type said string

func (s said) Error() string { return string(s) }

// withoutAddress is err, of a request, as it may be shown. Go's own text is not:
// it can hold the registry's address, which can be one that is never shown
// (ParseList), or its host alone, the address a redirect led to, which can carry
// a signature, the proxy's, which can carry a password, or what the server sent.
// So only what kind of failure it was is told; the caller names the file.
func withoutAddress(err error) error {
	var (
		own     said
		fixable *driver.FixableError
		op      *net.OpError
	)
	if errors.As(err, &fixable) {
		return fixable
	}
	if errors.As(err, &own) {
		return own
	}
	if errors.As(err, &op) && op.Op == "proxyconnect" {
		return said("cannot reach the proxy HTTPS_PROXY names: " + failure(err))
	}
	return said(failure(err))
}

// failure is what kind of failure err is. The texts of Go it passes on are of
// fixed lists: the operating system's errors and TLS's alerts.
func failure(err error) string {
	var (
		dns    *net.DNSError
		cert   *tls.CertificateVerificationError
		op     *net.OpError
		system syscall.Errno
		timed  net.Error
	)
	switch {
	case errors.As(err, &dns) && dns.IsNotFound:
		return "no such host"
	case errors.As(err, &dns):
		return "the lookup of its host failed"
	case errors.As(err, &cert):
		return "the certificate " + distrust(cert)
	case errors.As(err, &op) && op.Op == "remote error":
		return "the server ended the connection: " + op.Err.Error()
	case errors.As(err, &system):
		return system.Error()
	case errors.Is(err, http.ErrSchemeMismatch):
		return "the server does not speak https"
	case errors.As(err, &timed) && timed.Timeout():
		return "the connection timed out"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "the connection ended before the whole answer"
	}
	return "the connection failed, or its answer is not valid"
}

// distrust is why a certificate was not taken.
func distrust(err error) string {
	var (
		host      x509.HostnameError
		authority x509.UnknownAuthorityError
		invalid   x509.CertificateInvalidError
	)
	switch {
	case errors.As(err, &host):
		return "is for another host"
	case errors.As(err, &authority):
		return "is signed by an unknown authority"
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return "has expired or is not yet valid"
	}
	return "is not valid"
}

// proxyAnswer refuses what is no connection to the server, by the proxy's
// status: the text beside it is the proxy's own.
func proxyAnswer(_ context.Context, _ *url.URL, _ *http.Request, resp *http.Response) error {
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	return said(fmt.Sprintf("the proxy HTTPS_PROXY names answered %d %s", resp.StatusCode,
		http.StatusText(resp.StatusCode)))
}

// goodRedirects refuses a redirect to what is not an address before
// http.Client reads it, whose error is not told from another.
type goodRedirects struct{ http.RoundTripper }

func (g goodRedirects) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := g.RoundTripper.RoundTrip(req)
	if err != nil || resp.StatusCode/100 != 3 {
		return resp, err
	}
	if _, err := resp.Location(); err != nil && !errors.Is(err, http.ErrNoLocation) {
		resp.Body.Close()
		return nil, said("the server redirects to what is not an address")
	}
	return resp, nil
}

// hidingAddress is proxy, with an error that does not repeat the proxy's
// address.
func hidingAddress(proxy func(*http.Request) (*url.URL, error),
) func(*http.Request) (*url.URL, error) {
	if proxy == nil {
		return nil
	}
	return func(req *http.Request) (*url.URL, error) {
		u, err := proxy(req)
		if err != nil {
			err = driver.Fixable("set HTTPS_PROXY to the proxy's address, such as "+
				"http://proxy.example.com:3128",
				"HTTPS_PROXY is not an address (not shown)")
		}
		return u, err
	}
}

const maxRedirects = 10

func onlyHTTPS(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" {
		return said("the server redirects to an address that is not https")
	}
	if len(via) > maxRedirects {
		return said(fmt.Sprintf("the server redirects more than %d times", maxRedirects))
	}
	return nil
}

// The variables that name CA certificates to use in place of the machine's.
const (
	envCertFile = "SSL_CERT_FILE"
	envCertDir  = "SSL_CERT_DIR"
)

// environmentRoots are the CA certificates of SSL_CERT_FILE and SSL_CERT_DIR,
// which replace the machine's, and nil when neither is set. Go reads the two
// itself on Linux, and on macOS and Windows from 1.27 on; here they mean the
// same on every system, and a file that holds none is an error and not a
// connection nobody trusts.
func environmentRoots() (*x509.CertPool, error) {
	file, dirs := os.Getenv(envCertFile), os.Getenv(envCertDir)
	if file == "" && dirs == "" {
		return nil, nil
	}
	pool := x509.NewCertPool()
	if file != "" {
		pem, err := os.ReadFile(file)
		if err != nil {
			return nil, badCerts(envCertFile, err.Error())
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, badCerts(envCertFile, file+" holds no certificate in PEM form")
		}
	}
	if dirs == "" {
		return pool, nil
	}
	found := false
	for _, dir := range filepath.SplitList(dirs) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, badCerts(envCertDir, err.Error())
		}
		for _, e := range entries {
			// Such a directory holds other files too, and links to
			// certificates that are gone.
			if pem, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil {
				found = pool.AppendCertsFromPEM(pem) || found
			}
		}
	}
	if !found {
		return nil, badCerts(envCertDir, dirs+" holds no certificate in PEM form")
	}
	return pool, nil
}

func badCerts(variable, reason string) error {
	return driver.Fixable("set "+variable+" to your CA certificates in PEM form, or unset "+
		"it to use the machine's", "%s: %s", variable, driver.EscapeOutside(reason))
}
