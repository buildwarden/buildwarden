package relaysource

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/buildwarden/buildwarden/driver/internal/wholefile"
)

// attempts is how often a download is tried: the first and two more, after a
// network error or a 5xx answer, always from the same source.
const attempts = 3

// Tests replace these.
var (
	// transport honours the proxy variables and the host's own CA
	// certificates.
	transport http.RoundTripper = newTransport()
	// retryPause is the wait before the second attempt; the third waits
	// twice as long.
	retryPause = 2 * time.Second
	// stall is how long a download may give no byte before it has failed. A
	// whole download has no limit: a slow network is not an error.
	stall = time.Minute
)

func newTransport() http.RoundTripper {
	t, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return http.DefaultTransport
	}
	t = t.Clone()
	t.ResponseHeaderTimeout = stall
	return t
}

// statusError is an HTTP answer that is not 200.
type statusError int

func (e statusError) Error() string {
	return fmt.Sprintf("the server answered %d %s", int(e), http.StatusText(int(e)))
}

// errStalled is the cause of a download that gave no byte for too long.
var errStalled = errors.New("the server stopped sending")

// fetch gets url and gives its body to read, trying again as attempts says.
// read is called again from the start on each attempt.
func fetch(ctx context.Context, q Request, url string, read func(io.Reader) error) error {
	for n := 1; ; n++ {
		err := fetchOnce(ctx, url, read)
		var status statusError
		final := errors.As(err, new(finalError)) ||
			(errors.As(err, &status) && status < 500)
		if err == nil || ctx.Err() != nil || n == attempts || final {
			return err
		}
		q.log("downloading %s failed, trying again: %v", url, err)
		select {
		case <-ctx.Done():
			return err
		case <-time.After(retryPause * time.Duration(n)):
		}
	}
}

// finalError is a failure that another attempt would only repeat: a redirect
// that is refused, a manifest that is too long, or this host's own disk.
type finalError struct{ error }

func (e finalError) Unwrap() error { return e.error }

func fetchOnce(ctx context.Context, link string, read func(io.Reader) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return finalError{err}
	}
	client := &http.Client{Transport: transport, CheckRedirect: onlyHTTPS}
	resp, err := client.Do(req)
	if err != nil {
		return withoutURL(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return statusError(resp.StatusCode)
	}
	body := &stallReader{ctx: ctx, r: resp.Body,
		timer: time.AfterFunc(stall, func() { cancel(errStalled) })}
	defer body.timer.Stop()
	err = read(body)
	if err != nil && context.Cause(ctx) == errStalled {
		return errStalled
	}
	return err
}

func onlyHTTPS(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" {
		return finalError{errors.New("the server redirects to a URL that is not https")}
	}
	if len(via) >= 10 {
		return finalError{errors.New("the server redirects more than ten times")}
	}
	return nil
}

// withoutURL is an error of the HTTP client without the URL it names: after a
// redirect that one can carry a signature in its query.
func withoutURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// stallReader puts the timer back at each byte that arrives. An end that comes
// after ctx was canceled is that cancellation and not the body's end: a server
// that sees its client go can still end its answer in good order, and what had
// arrived would pass for the whole.
type stallReader struct {
	ctx   context.Context
	r     io.Reader
	timer *time.Timer
}

func (s *stallReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if n > 0 {
		s.timer.Reset(stall)
	}
	if errors.Is(err, io.EOF) && s.ctx.Err() != nil {
		err = context.Cause(s.ctx)
	}
	return n, err
}

// downloadTo downloads url to the file path, which appears whole or not at
// all.
func downloadTo(ctx context.Context, q Request, url, path string) error {
	return fetch(ctx, q, url, func(body io.Reader) error {
		var readErr error
		err := wholefile.Write(path, 0o755, func(w io.Writer) error {
			_, err := io.Copy(w, readError{body, &readErr})
			return err
		})
		if err != nil && readErr == nil {
			return finalError{err}
		}
		return err
	})
}

// readError keeps the error its reader ended with, to tell the network's
// failure from the disk's.
type readError struct {
	r   io.Reader
	err *error
}

func (r readError) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		*r.err = err
	}
	return n, err
}
