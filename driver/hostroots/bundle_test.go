package hostroots

import (
	"crypto/x509"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The first bundle that exists is read and no other; the expired, what
// is not valid yet and what is no certificate are left out, and each certificate is
// sent once.
func TestReadBundlesPlaces(t *testing.T) {
	dir := t.TempDir()
	a, b := encodePEM(newRoot(t, "a")), encodePEM(newRoot(t, "b"))
	old := encodePEM(newCert(t, "old", "old", testNow.AddDate(0, 0, -1)))
	early := encodePEM(newRootWith(t, "early", func(c *x509.Certificate) {
		c.NotBefore = testNow.AddDate(0, 0, 1)
	}))
	first := writeFile(t, dir, "first.crt",
		slices.Concat([]byte("# a comment\n"), a, old, early, a, encodePEM([]byte("junk"))))
	second := writeFile(t, dir, "second.crt", b)
	none := func(string) string { return "" }
	r, err := readBundles(none, []string{filepath.Join(dir, "absent"), first, second}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	// What is no certificate is malformed, which is not the reading's to judge
	// (TestMalformedSetting); skipped here, it is left out as it always was.
	if err := r.settle(SkipMalformed); err != nil {
		t.Fatal(err)
	}
	wantSent(t, r, "a")
	wantLeftOut(t, r, "old", "it has expired")
	wantLeftOut(t, r, "early", "it is not valid yet")
	if len(r.LeftOut) != 3 || r.LeftOut[2].Name != "certificate 5 there" ||
		r.LeftOut[2].Cert != nil {
		t.Errorf("left out %s", leftOut(r))
	}
	if want := "host CA certificates: 1 to send (1 from " + first + "); 3 left out"; r.Summary() != want {
		t.Errorf("%q, want %q", r.Summary(), want)
	}
	if string(r.PEM()) != string(a) {
		t.Errorf("PEM is\n%s\nwant\n%s", r.PEM(), a)
	}
	if _, err := readBundles(none, []string{filepath.Join(dir, "absent")}, testNow); err == nil ||
		!strings.Contains(err.Error(), "absent") {
		t.Errorf("no bundle: %v", err)
	}
}

// With SSL_CERT_FILE or SSL_CERT_DIR set, only what they name is read, and a
// path of theirs that cannot be read is an error, not a reason to read the
// usual places.
func TestReadBundlesVariables(t *testing.T) {
	dir, certs, more := t.TempDir(), t.TempDir(), t.TempDir()
	usual := writeFile(t, dir, "usual.crt", encodePEM(newRoot(t, "usual")))
	file := writeFile(t, dir, "file.crt", encodePEM(newRoot(t, "file")))
	writeFile(t, certs, "c.pem", encodePEM(newRoot(t, "dir")))
	writeFile(t, more, "d.0", encodePEM(newRoot(t, "more")))
	if err := os.Mkdir(filepath.Join(certs, "below"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A link to nothing: said, and no reason to stop.
	gone := filepath.Join(certs, "gone.pem")
	if err := os.Symlink(filepath.Join(dir, "absent"), gone); err != nil {
		gone = "" // Windows without the right to make one
	}
	for _, tc := range []struct {
		file, dirs string
		want       []string // nil for an error
	}{
		{file, "", []string{"file"}},
		{"", certs + ":" + more, []string{"dir", "more"}},
		{file, certs, []string{"file", "dir"}},
		{filepath.Join(dir, "absent"), "", nil},
		{"", filepath.Join(dir, "absent"), nil},
	} {
		if strings.Contains(certs, ":") && tc.dirs != "" {
			continue // a Windows path, which Go's variable never holds
		}
		env := map[string]string{certFileEnv: tc.file, certDirEnv: tc.dirs}
		r, err := readBundles(func(k string) string { return env[k] }, []string{usual}, testNow)
		if tc.want == nil {
			if err == nil {
				t.Errorf("%+v: read %q", tc, sentNames(r))
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		wantSent(t, r, tc.want...)
		if gone != "" && strings.Contains(tc.dirs, certs) &&
			(len(r.LeftOut) != 1 || r.LeftOut[0].Name != gone) {
			t.Errorf("%+v: left out %s", tc, leftOut(r))
		}
	}
}
