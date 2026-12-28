package linuxguest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/buildwarden/buildwarden/driver"
)

// The cloud images a build names, for a driver that lists them
// (capabilities.images). PrepareImage takes these names and others, such as
// ubuntu, whose meaning changes with this file; a build's name does not.
var imageNames = []string{"alpine:3.21", "debian:bookworm", "ubuntu:22.04", "ubuntu:24.04"}

// ImageNames are the images a build may name.
func ImageNames() []string { return slices.Clone(imageNames) }

// ImageName is the name whose prepared copy is the file path, or "".
func ImageName(path string) string {
	for _, n := range imageNames {
		if imagePath(n) == path {
			return n
		}
	}
	return ""
}

// imageURL is where an image is downloaded from; tests replace it.
var imageURL = cloudImageURL

// PreparedImage answers whether the image name can be used, and changes
// nothing: its path when it is prepared, with no request made; "" when
// PrepareNamed can prepare it now; else what stops that. A copy whose digest is
// not the recorded one counts as not prepared, which it says on log.
func PreparedImage(name string, log io.Writer) (string, error) {
	path := imagePath(name)
	if _, err := os.Stat(path); err == nil {
		if intact(path) {
			return path, nil
		}
		fmt.Fprintf(log, "[warden] the prepared copy %s is damaged: its digest is not "+
			"the one recorded\n", path)
	}
	if _, err := exec.LookPath("curl"); err != nil {
		return "", driver.Fixable("install curl",
			"downloading %s needs curl, which was not found on PATH", name)
	}
	return "", nil
}

// intact is VerifyImageIntegrity for a copy that another process may be
// replacing, whose digest and file are then for a moment not of one image: a
// mismatch counts when it is still there on a second look.
func intact(path string) bool {
	for range 2 {
		if VerifyImageIntegrity(path) {
			return true
		}
	}
	return false
}

// PrepareNamed prepares the image name and returns its path. A copy that is
// prepared is returned as it is, unless update is set: newer media is then
// looked for and taken, and not being able to look is an error. One process
// prepares an image at a time; another waits for it, and says so on log.
func PrepareNamed(name string, update bool, log io.Writer) (string, error) {
	path, url := imagePath(name), imageURL(name)
	if err := os.MkdirAll(ImageDir(), 0o755); err != nil {
		return "", err
	}
	unlock, err := lockImage(name, path, log)
	if err != nil {
		return "", err
	}
	defer unlock()
	have, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return "", err
	case !intact(path):
		fmt.Fprintf(log, "[warden] downloading %s again in place of its damaged copy\n",
			name)
	case !update:
		return path, nil
	default:
		newer, err := newerThan(url, have.ModTime())
		if err != nil {
			return "", driver.Fixable("drop --auto-update, or auto_update in [vm], "+
				"to build in the copy already prepared",
				"could not look for a newer %s at %s: %v", name, url, err)
		}
		if !newer {
			fmt.Fprintf(log, "[warden] %s is the newest\n", name)
			return path, nil
		}
		fmt.Fprintf(log, "[warden] a newer %s is there\n", name)
	}
	if err := downloadNamed(url, path, log); err != nil {
		return "", driver.Fixable("check this machine's network and run the build again, "+
			"or name a file with --image", "could not download %s from %s: %v", name,
			url, err)
	}
	return path, nil
}

// lockImage takes the lock of the image name, cached at path, waiting while
// another process has it.
func lockImage(name, path string, log io.Writer) (func(), error) {
	lock := "image-" + strings.TrimSuffix(filepath.Base(path), ".qcow2")
	unlock, free, err := driver.TryHostLock(lock)
	if err != nil || free {
		return unlock, err
	}
	fmt.Fprintf(log, "[warden] another build or image prepare is preparing %s; waiting "+
		"for it\n", name)
	return driver.HostLock(lock)
}

// downloadNamed downloads url to the image path, whose lock is held. The partial
// file has one name for each image, so that the next download replaces what an
// interrupted one left. This process writes it, from curl's standard output: a
// curl that outlives it ends at its next write, and never writes into the file
// of the download that comes after. The file's modification time is the one the
// server gives the media, which newerThan compares.
func downloadNamed(url, path string, log io.Writer) error {
	fmt.Fprintf(log, "[warden] downloading %s\n", url)
	partial, headers := path+".partial", path+".headers"
	defer func() { _ = os.Remove(headers) }()
	if err := curlTo(partial, headers, url, log); err != nil {
		_ = os.Remove(partial)
		return err
	}
	if said, err := os.ReadFile(headers); err == nil {
		// Without a time the file keeps that of its download.
		if at, err := lastModified(string(said)); err == nil {
			_ = os.Chtimes(partial, at, at)
		}
	}
	if err := keepImage(partial, path, url); err != nil {
		_ = os.Remove(partial)
		return err
	}
	return nil
}

// curlTo downloads url into the file partial, and the responses' headers into
// the file headers.
func curlTo(partial, headers, url string, log io.Writer) error {
	f, err := os.Create(partial)
	if err != nil {
		return err
	}
	cmd := exec.Command("curl", "-fSL", "--progress-bar", "-D", headers, url)
	cmd.Stdout = struct{ io.Writer }{f} // not f itself, which curl would be given
	err = runCurl(cmd, log)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// runCurl runs cmd, a curl, with its standard error on log, and returns why it
// failed in curl's own words.
func runCurl(cmd *exec.Cmd, log io.Writer) error {
	var said bytes.Buffer
	cmd.Stderr = io.MultiWriter(log, &said)
	err := cmd.Run()
	if err == nil {
		return nil
	}
	// The progress bar's lines end in a carriage return.
	lines := strings.FieldsFunc(said.String(), func(r rune) bool {
		return r == '\n' || r == '\r'
	})
	for _, l := range slices.Backward(lines) {
		if strings.HasPrefix(l, "curl: ") {
			return errors.New(l)
		}
	}
	return err
}

// newerThan reports whether the media at url was last modified after have. The
// copies that other code downloaded carry the time of their download, which is
// no earlier than that of what they hold.
func newerThan(url string, have time.Time) (bool, error) {
	cmd := exec.Command("curl", "-fsSLI", "--connect-timeout", "30", "--max-time", "120",
		url)
	var headers bytes.Buffer
	cmd.Stdout = &headers
	if err := runCurl(cmd, io.Discard); err != nil {
		return false, err
	}
	at, err := lastModified(headers.String())
	return at.After(have), err
}

// lastModified is the time that headers, a request's as curl prints them, give
// the media. Each response of a redirect has its own; the last is the media's.
func lastModified(headers string) (time.Time, error) {
	modified := ""
	for _, l := range strings.Split(headers, "\n") {
		name, value, _ := strings.Cut(l, ":")
		switch {
		case strings.HasPrefix(l, "HTTP/"):
			modified = ""
		case strings.EqualFold(name, "Last-Modified"):
			modified = strings.TrimSpace(value)
		}
	}
	if modified == "" {
		return time.Time{}, errors.New("the server does not say when it was last modified")
	}
	return http.ParseTime(modified)
}
