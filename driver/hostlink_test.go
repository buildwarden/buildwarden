package driver

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver/buildlink"
)

func TestHostPrefixes(t *testing.T) {
	got, err := HostPrefixes()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range got {
		if !p.IsValid() {
			t.Errorf("invalid prefix %v", p)
		}
	}
}

func TestCheckHostOverlap(t *testing.T) {
	link := buildlink.Default()
	host := []netip.Prefix{netip.MustParsePrefix("192.168.1.2/24"),
		netip.MustParsePrefix("100.64.1.1/10")}
	if err := CheckHostOverlap(link, host); err != nil {
		t.Fatalf("a containing network refused: %v", err)
	}
	host = append(host, netip.MustParsePrefix("100.127.255.254/30"))
	var fe *FixableError
	err := CheckHostOverlap(link, host)
	if !errors.As(err, &fe) || !strings.Contains(fe.Msg, "100.127.255.254/30") ||
		!strings.Contains(fe.Fix, "build_link") || !strings.Contains(fe.Fix,
		"--build-link") {
		t.Fatalf("err = %#v", err)
	}
}

// TestCheckLauncherStamp: a stamp file is refused while missing, with the
// asset and its rebuild command named, and accepted once current.
func TestCheckLauncherStamp(t *testing.T) {
	stamp := filepath.Join(t.TempDir(), "link-channel")
	st := LauncherStamp{What: "the initramfs", Path: stamp, Rebuild: "rebuild.sh"}
	var fe *FixableError
	if err := st.Check(); !errors.As(err, &fe) ||
		fe.Fix != "rebuild.sh" || !strings.Contains(fe.Msg, "the initramfs") {
		t.Fatalf("missing stamp: %#v", err)
	}
	if err := os.WriteFile(stamp, []byte("WARDEN_LINK_CHANNEL=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.Check(); err != nil {
		t.Fatalf("current stamp: %v", err)
	}
}

func TestLauncherStampBlocks(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.link-channel")
	stale := filepath.Join(dir, "stale.link-channel")
	current := filepath.Join(dir, "current.link-channel")
	for p, body := range map[string]string{stale: "WARDEN_LINK_CHANNEL=0\n",
		current: "WARDEN_LINK_CHANNEL=1\n"} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name     string
		st       LauncherStamp
		blocks   bool
		blockTag bool
	}{
		{"required missing", LauncherStamp{Path: missing, Required: true}, true, true},
		{"required stale", LauncherStamp{Path: stale, Required: true}, true, true},
		{"required current", LauncherStamp{Path: current, Required: true}, false, false},
		{"required not found", LauncherStamp{Required: true}, false, false},
		{"direct-boot missing", LauncherStamp{Path: missing}, false, false},
		{"direct-boot stale", LauncherStamp{Path: stale}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.st.What, tc.st.Rebuild = "the asset", "rebuild.sh"
			if got := tc.st.Blocks(); got != tc.blocks {
				t.Errorf("Blocks() = %v, want %v", got, tc.blocks)
			}
			report := tc.st.Report()
			if got := strings.HasPrefix(report, "BLOCKED: "); got != tc.blockTag {
				t.Errorf("Report() = %q, BLOCKED prefix %v, want %v",
					report, got, tc.blockTag)
			}
		})
	}
}

// TestLauncherStampWant: a stamp with Want compares against it, not
// buildlink.Channel, in Check, Blocks and Report alike.
func TestLauncherStampWant(t *testing.T) {
	dir := t.TempDir()
	st := LauncherStamp{What: "the disk", Rebuild: "refresh.sh", Required: true, Want: 2,
		Path: filepath.Join(dir, "disk.link-channel")}
	for _, tc := range []struct {
		body  string // "" leaves no stamp
		state string
	}{{"", "missing"}, {"WARDEN_LINK_CHANNEL=1\n", "stale"},
		{"WARDEN_LINK_CHANNEL=2\n", "current"}} {
		if tc.body != "" {
			if err := os.WriteFile(st.Path, []byte(tc.body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		err := st.Check()
		var fe *FixableError
		if (tc.state == "current") != (err == nil) ||
			(err != nil && (!errors.As(err, &fe) || fe.Fix != "refresh.sh")) {
			t.Errorf("%s: Check = %v", tc.state, err)
		}
		if st.Blocks() != (tc.state != "current") ||
			!strings.Contains(st.Report(), tc.state) {
			t.Errorf("%s: Blocks = %v, Report = %q", tc.state, st.Blocks(),
				st.Report())
		}
	}
}

// TestLauncherStampEmbedded: a stamp the driver embeds is judged by its
// content, as a file is, and named without a path. Path, which a mistaken
// caller could set too, is not looked at.
func TestLauncherStampEmbedded(t *testing.T) {
	for _, tc := range []struct {
		name, body, state, cause string
		want                     int
	}{
		{"current", "WARDEN_LINK_CHANNEL=1\n", "current", "", 0},
		{"stale", "WARDEN_LINK_CHANNEL=0\n", "stale",
			"the embedded stamp holds link channel 0; this warden needs 1", 0},
		{"malformed", "WARDEN_LINK_CHANNEL=one\n", "stale",
			`the embedded stamp: malformed WARDEN_LINK_CHANNEL "one"`, 0},
		{"empty", "", "stale", "the embedded stamp: no WARDEN_LINK_CHANNEL line", 0},
		{"its own channel", "WARDEN_LINK_CHANNEL=2\n", "current", "", 2},
		{"not its own channel", "WARDEN_LINK_CHANNEL=1\n", "stale",
			"the embedded stamp holds link channel 1; this warden needs 2", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := LauncherStamp{What: "the asset", Rebuild: "make build", Embedded: true,
				Content: []byte(tc.body), Want: tc.want, Required: true,
				Path: filepath.Join(t.TempDir(), "none")}
			err := st.Check()
			var fe *FixableError
			if (tc.cause == "") != (err == nil) || err != nil &&
				(!errors.As(err, &fe) || fe.Fix != "make build" ||
					!strings.Contains(fe.Msg, "the asset ") ||
					!strings.Contains(fe.Msg, "("+tc.cause+")")) {
				t.Errorf("Check = %v", err)
			}
			if st.Blocks() != (err != nil) ||
				!strings.Contains(st.Report(), "link-channel stamp "+tc.state) {
				t.Errorf("Blocks = %v, Report = %q", st.Blocks(), st.Report())
			}
			st.Required = false
			if st.Blocks() {
				t.Error("a stamp only some builds need blocks")
			}
		})
	}
}
