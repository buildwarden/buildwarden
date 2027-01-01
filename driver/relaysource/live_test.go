package relaysource

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// publishedRelay is the relay release the live tests run.
const publishedRelay = "1.0.0-dev.2"

// The relay that the live tests run on a Mac: the last one with a program for
// macOS, of 0.1.0-dev.2. Newer relays run only on Linux, in the environment a
// driver makes for them. Its release's manifest names the mode host, which the
// form of a release no longer has, so the kit refuses that manifest, and the
// program is got by itself. Its digest is the one that manifest states.
const (
	macRelayURL = "https://github.com/buildwarden/buildwarden-relay/releases/" +
		"download/v0.1.0-dev.2/relay_darwin_arm64"
	macRelaySHA256 = "f89f4d8d8a570fa70f1a85e7ff78ecb155db43080427314398aea1aac8b6f71b"
)

// needLive skips a test that uses the network unless WARDEN_LIVE_TESTS=1:
// the ci workflow's live steps and, on macOS, the host macos-any
// (docs/development/testing.md, "macOS"), and never make test.
func needLive(t *testing.T) {
	t.Helper()
	if os.Getenv("WARDEN_LIVE_TESTS") != "1" {
		t.Skip("set WARDEN_LIVE_TESTS=1 to download a published relay")
	}
}

// getPublished gets the Linux binary of publishedRelay for arch, checked
// against the release's manifest.
func getPublished(t *testing.T, arch, cache string) *Relay {
	t.Helper()
	r := getLive(t, Request{
		Source: "https://github.com/buildwarden/buildwarden-relay/releases/download/v" +
			publishedRelay,
		Arch: arch, CacheDir: cache}, linuxNative, "manifest")
	if r.Version != publishedRelay {
		t.Errorf("version %q, want %q", r.Version, publishedRelay)
	}
	return r
}

// getMacRelay gets the program at macRelayURL, checked against its digest.
func getMacRelay(t *testing.T) *Relay {
	t.Helper()
	return getLive(t, Request{Source: macRelayURL, Arch: "arm64", CacheDir: t.TempDir()},
		"binary:darwin/native", "sha256:"+macRelaySHA256)
}

// getLive is Get for q with entry and check as the configuration, which must
// give a file that is checked.
func getLive(t *testing.T, q Request, entry, check string) *Relay {
	t.Helper()
	const where = "in the test"
	c, err := ParseCheck(check, where)
	if err != nil {
		t.Fatal(err)
	}
	q.Where, q.Check, q.Dir = where, c, t.TempDir()
	q.Shapes, q.Compatible = Preference{Entries: []string{entry}, Where: where}, []string{entry}
	q.Log = func(l string) { t.Log(l) }
	start := time.Now()
	r, err := Get(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if r.Files[RelayBinary].Want == "" {
		t.Errorf("the binary was not checked: %+v", r)
	}
	t.Logf("%s in %v", entry, time.Since(start).Round(time.Millisecond))
	return r
}

// A published release is downloaded and checked against its manifest, and
// the second time used from the cache. Every host gets the same file, since
// a driver on any of them runs the Linux binary in its environment.
func TestLivePublishedRelease(t *testing.T) {
	needLive(t)
	cache := t.TempDir()
	for range 2 {
		getPublished(t, "amd64", cache)
	}
}

// The program that the live tests run on a Mac can still be downloaded, and is
// the one they name. Every host asks, so that CI, which has no Mac, shows when
// the kit no longer takes it.
func TestLiveMacRelay(t *testing.T) {
	needLive(t)
	getMacRelay(t)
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
