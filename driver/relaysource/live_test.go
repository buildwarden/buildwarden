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

// publishedRelease is a published release of a relay, and the version
// relay-release-forms is pinned at in tools/conformance.
const publishedRelease = "https://github.com/buildwarden/buildwarden-relay/releases/download/" +
	"v0.1.0-dev.2"

// needLive skips a test that uses the network unless WARDEN_LIVE_TESTS=1:
// the ci workflow's live steps and, on macOS, the host macos-any
// (docs/development/testing.md, "macOS"), and never make test.
func needLive(t *testing.T) {
	t.Helper()
	if os.Getenv("WARDEN_LIVE_TESTS") != "1" {
		t.Skip("set WARDEN_LIVE_TESTS=1 to download a published relay")
	}
}

// getPublished gets the published relay's binary for entry, checked against
// its manifest.
func getPublished(t *testing.T, entry, arch, cache string) *Relay {
	t.Helper()
	c, err := ParseCheck("manifest", "in the test")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	r, err := Get(context.Background(), Request{Source: publishedRelease, Where: "in the test",
		Shapes:     Preference{Entries: []string{entry}, Where: "in the test"},
		Compatible: []string{entry}, Arch: arch, Check: c, Dir: t.TempDir(), CacheDir: cache,
		Log: func(l string) { t.Log(l) }})
	if err != nil {
		t.Fatal(err)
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
		r := getPublished(t, linuxNative, "amd64", cache)
		if r.Version != "0.1.0-dev.2" || r.Files[RelayBinary].Want == "" {
			t.Errorf("%+v", r)
		}
	}
	if runtime.GOOS == "darwin" {
		getPublished(t, "binary:darwin/native", runtime.GOARCH, cache)
	}
}

// The embedded schema is the one of the release of relay-release-forms that
// tools/conformance pins. The module is not one this repository's own needs,
// so this downloads it; check-pins.sh holds the same.
func TestLiveManifestSchemaIsThePinnedOne(t *testing.T) {
	needLive(t)
	const module = "github.com/buildwarden/buildwarden-specs/relay-release-forms"
	run := func(args ...string) string {
		cmd := exec.Command("go", args...)
		cmd.Dir = filepath.Join("..", "..", "tools", "conformance", "relay-release-forms")
		cmd.Env = append(os.Environ(), "GOWORK=off")
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	run("mod", "download", module)
	pinned, err := os.ReadFile(filepath.Join(run("list", "-m", "-f", "{{.Dir}}", module),
		"v1.manifest.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Git may have checked this repository's copy out with other line ends.
	if !bytes.Equal(pinned, bytes.ReplaceAll(manifestSchema, []byte("\r\n"), []byte("\n"))) {
		t.Error("v1.manifest.schema.json is not the pinned release's: run make pin-specs")
	}
}
