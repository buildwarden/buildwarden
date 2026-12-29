package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// atRelay makes every name this program asks for answer as a relay does in a
// build environment, with serve.
func atRelay(t *testing.T, serve http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(serve)
	was := http.DefaultTransport
	http.DefaultTransport = &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
		}}
	t.Cleanup(func() {
		http.DefaultTransport = was
		srv.Close()
	})
	return srv
}

// The truststore is saved byte for byte as the relay serves it, whatever the
// bytes are: this program does not read them.
func TestTruststoreIsSavedAsServed(t *testing.T) {
	served := []byte("\xfe\xed\xfe\xed\x00\r\n\xff any bytes at all \x00")
	atRelay(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Host != "artifacts" || r.URL.Path != "/ca.jks" {
			t.Errorf("asked for %s http://%s%s", r.Method, r.Host, r.URL.Path)
		}
		_, _ = w.Write(served)
	})
	path := filepath.Join(t.TempDir(), "warden", "certs.jks")
	if err := saveTruststore(path); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, served) {
		t.Errorf("saved %q, %v; want %q", got, err, served)
	}
}

// Without the relay's truststore there is none, and the error says what is
// wrong: a relay that does not serve it, a body cut short, no answer.
func TestNoTruststore(t *testing.T) {
	for name, tc := range map[string]struct {
		serve http.HandlerFunc // nil: the relay is gone
		want  string           // how the error begins
	}{
		"not served": {serve: http.NotFound,
			want: "GET http://artifacts/ca.jks: the relay answered 404, and it must serve its " +
				"CA in this form (relay-guest-api GUEST-59)"},
		"another answer": {serve: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, want: "GET http://artifacts/ca.jks: the relay answered 204, and it must"},
		"cut short": {serve: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write([]byte("\xfe\xed\xfe\xed"))
		}, want: "GET http://artifacts/ca.jks: unexpected EOF"},
		"no answer": {want: "GET http://artifacts/ca.jks: dial "},
	} {
		t.Run(name, func(t *testing.T) {
			if srv := atRelay(t, tc.serve); tc.serve == nil {
				srv.Close()
			}
			path := filepath.Join(t.TempDir(), "certs.jks")
			err := saveTruststore(path)
			if err == nil || !strings.HasPrefix(err.Error(), tc.want) {
				t.Errorf("error %q, want it to begin %q", err, tc.want)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("a truststore was written (%v)", err)
			}
		})
	}
}
