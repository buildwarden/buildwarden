package relaysource

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
)

// base is where a release's files are, beside its manifest: a directory, or
// an https URL with no slash at its end.
type base struct{ dir, url string }

// source is a relay_source that was read: a manifest and the place of its
// files, or a single binary.
type source struct {
	manifest     []byte
	manifestName string // for messages
	base         base
	// single puts the binary at a path, for a single-binary source, which
	// has no manifest.
	single func(ctx context.Context, dst string) error
}

// openSource reads what relay_source names. A URL is read as the driver
// contract defines the key: its relay-release.json, or the URL itself as a
// single binary when the server has no such file. That is one source, and a
// failure is never a reason to read it as the other kind.
func openSource(ctx context.Context, q Request) (*source, error) {
	if q.Source == "" {
		return nil, driver.Fixable("name a relay release, or remove the key",
			"relay_source %s is empty", q.Where)
	}
	if isURL(q.Source) {
		return openURL(ctx, q)
	}
	return openPath(q)
}

func openPath(q Request) (*source, error) {
	info, err := os.Stat(q.Source)
	if err != nil {
		return nil, q.noSource(err)
	}
	path := q.Source
	if info.IsDir() {
		path = filepath.Join(path, manifestName)
	} else if ok, err := isJSONObject(path); err != nil {
		return nil, q.noSource(err)
	} else if !ok {
		return &source{single: func(_ context.Context, dst string) error {
			if err := copyFile(path, dst, 0o755); err != nil {
				return q.noSource(err)
			}
			return nil
		}}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, q.noSource(err)
	}
	defer f.Close()
	data, err := readManifest(f)
	if err != nil {
		return nil, q.noSource(err)
	}
	return &source{manifest: data, manifestName: path,
		base: base{dir: filepath.Dir(path)}}, nil
}

// noSource is the refusal of a path that cannot be read.
func (q Request) noSource(err error) error {
	return driver.Fixable(
		"set relay_source to a relay release's directory, its "+manifestName+
			", a relay executable, or an https URL of one",
		"cannot read the relay release %s (relay_source %s): %v",
		q.Source, q.Where, err)
}

// isJSONObject reports whether a file starts as a JSON object does, which no
// executable does.
func isJSONObject(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	head := make([]byte, 512)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return false, err
	}
	return bytes.HasPrefix(bytes.TrimLeft(head[:n], " \t\r\n"), []byte("{")), nil
}

func readManifest(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxManifest+1))
	if err == nil && len(data) > maxManifest {
		err = finalError{errors.New("its manifest is longer than 1 MiB")}
	}
	return data, err
}

func openURL(ctx context.Context, q Request) (*source, error) {
	if err := checkURL(q); err != nil {
		return nil, err
	}
	root := strings.TrimRight(q.Source, "/")
	if b, ok := strings.CutSuffix(root, "/"+manifestName); ok {
		root = b
	}
	named := root != strings.TrimRight(q.Source, "/")
	var data []byte
	err := fetch(ctx, q, root+"/"+manifestName, func(r io.Reader) (err error) {
		data, err = readManifest(r)
		return err
	})
	var status statusError
	gone := errors.As(err, &status) &&
		(status == http.StatusNotFound || status == http.StatusGone)
	switch {
	case err == nil:
		return &source{manifest: data, manifestName: root + "/" + manifestName,
			base: base{url: root}}, nil
	case !gone || named:
		return nil, q.unreachable(manifestName, err)
	}
	return &source{single: func(ctx context.Context, dst string) error {
		q.log("Downloading relay from %s", q.Source)
		if err := downloadTo(ctx, q, q.Source, dst); err != nil {
			return driver.Fixable(
				"check the URL, or set relay_source to a mirror or to a "+
					"directory that holds the release",
				"the relay source %s (relay_source %s) has no %s under it, and "+
					"cannot be downloaded as a relay binary: %v",
				q.Source, q.Where, manifestName, err)
		}
		return nil
	}}, nil
}

// checkURL refuses a URL that is not https, and one with a user name, a
// password, a query or a fragment: the source is printed in messages and may
// be recorded, so it must hold no secret. The refusal does not repeat the
// URL for the same reason.
func checkURL(q Request) error {
	refuse := func(what string) error {
		return driver.Fixable(
			"use an https URL without a user name, password, query or fragment, or "+
				"download the release and name its directory",
			"relay_source %s %s", q.Where, what)
	}
	u, err := url.Parse(q.Source)
	switch {
	case err != nil:
		return refuse("is not a URL that can be read")
	case u.User != nil:
		return refuse("is a URL with a user name or a password, which messages " +
			"and records would show")
	case strings.ContainsAny(q.Source, "?#"):
		return refuse("is a URL with a query or a fragment")
	case u.Scheme != "https":
		return refuse("is a URL with the scheme " + u.Scheme + ", not https")
	case u.Host == "":
		return refuse("is a URL that names no host")
	}
	return nil
}

// escapeName is a manifest's file name as the end of a URL's path. It is
// given a name that staysInside has passed: "." and ".." are not escaped.
func escapeName(name string) string {
	segments := strings.Split(name, "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	return strings.Join(segments, "/")
}
