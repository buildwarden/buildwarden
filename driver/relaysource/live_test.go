package relaysource

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The published relay releases the live tests run. macRelay is the last one
// with a program for macOS: newer relays run only on Linux, in the environment a
// driver makes for them, so the tests that run a relay on a Mac stay on it.
const (
	publishedRelay = "1.0.0-dev.1"
	macRelay       = "0.1.0-dev.2"
)

// hostRelay is the release and the entry whose program runs on this host.
func hostRelay() (version, entry string) {
	if runtime.GOOS == "darwin" {
		return macRelay, "binary:darwin/native"
	}
	return publishedRelay, linuxNative
}

// needLive skips a test that uses the network unless WARDEN_LIVE_TESTS=1:
// the ci workflow's live steps and, on macOS, the host macos-any
// (docs/development/testing.md, "macOS"), and never make test.
func needLive(t *testing.T) {
	t.Helper()
	if os.Getenv("WARDEN_LIVE_TESTS") != "1" {
		t.Skip("set WARDEN_LIVE_TESTS=1 to download a published relay")
	}
}

// getPublished gets the binary for entry of the published relay version,
// checked against its manifest.
func getPublished(t *testing.T, version, entry, arch, cache string) *Relay {
	t.Helper()
	c, err := ParseCheck("manifest", "in the test")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	r, err := Get(context.Background(), Request{Where: "in the test",
		Source: "https://github.com/buildwarden/buildwarden-relay/releases/download/v" +
			version,
		Shapes:     Preference{Entries: []string{entry}, Where: "in the test"},
		Compatible: []string{entry}, Arch: arch, Check: c, Dir: t.TempDir(), CacheDir: cache,
		Log: func(l string) { t.Log(l) }})
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != version || r.Files[RelayBinary].Want == "" {
		t.Errorf("%+v", r)
	}
	t.Logf("%s %s in %v", r.Version, entry, time.Since(start).Round(time.Millisecond))
	return r
}

// A published release is downloaded and checked against its manifest, and
// the second time used from the cache. Every host gets the same file, since
// a driver on any of them runs the Linux binary in its environment.
func TestLivePublishedRelease(t *testing.T) {
	needLive(t)
	cache := t.TempDir()
	for range 2 {
		getPublished(t, publishedRelay, linuxNative, "amd64", cache)
	}
	if runtime.GOOS == "darwin" {
		version, entry := hostRelay()
		getPublished(t, version, entry, runtime.GOARCH, cache)
	}
}

// pinnedSpec downloads the specification of directory dir at the version that
// the module tools/conformance/<pins>/ pins, and returns where it is.
func pinnedSpec(t *testing.T, pins, dir string) string {
	t.Helper()
	module := "github.com/buildwarden/buildwarden-specs/" + dir
	run := func(args ...string) string {
		cmd := exec.Command("go", args...)
		cmd.Dir = filepath.Join("..", "..", "tools", "conformance", pins)
		cmd.Env = append(os.Environ(), "GOWORK=off")
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	run("mod", "download", module)
	return run("list", "-m", "-f", "{{.Dir}}", module)
}

// The embedded schema is the one of the release of relay-release-forms that
// tools/conformance pins. The module is not one this repository's own needs,
// so this downloads it; check-pins.sh holds the same.
func TestLiveManifestSchemaIsThePinnedOne(t *testing.T) {
	needLive(t)
	pinned, err := os.ReadFile(filepath.Join(pinnedSpec(t, "relay-release-forms",
		"relay-release-forms"), "v1.manifest.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Git may have checked this repository's copy out with other line ends.
	if !bytes.Equal(pinned, bytes.ReplaceAll(manifestSchema, []byte("\r\n"), []byte("\n"))) {
		t.Error("v1.manifest.schema.json is not the pinned release's: run make pin-specs")
	}
}
