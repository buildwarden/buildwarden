package driver

import (
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver/buildlink"
)

func TestReportResolvers(t *testing.T) {
	ok := func(buildlink.Link, []netip.Addr) ([]netip.Addr, string, error) {
		return []netip.Addr{netip.MustParseAddr("10.20.0.53"),
			netip.MustParseAddr("10.20.0.54")}, "[vm] dns", nil
	}
	refused := func(buildlink.Link, []netip.Addr) ([]netip.Addr, string, error) {
		return nil, "/etc/resolv.conf", Fixable("set [vm] dns",
			"the host has only resolvers it cannot reach")
	}
	var out strings.Builder
	if ReportResolvers(&out, ok, buildlink.Link{}, nil) ||
		out.String() != "relay resolvers: 10.20.0.53, 10.20.0.54 (from [vm] dns)\n" {
		t.Errorf("usable list: %q", out.String())
	}
	out.Reset()
	if !ReportResolvers(&out, refused, buildlink.Link{}, nil) ||
		out.String() != "relay resolvers (from /etc/resolv.conf): BLOCKED: the "+
			"host has only resolvers it cannot reach\n"+
			"relay resolvers: to fix: set [vm] dns\n" {
		t.Errorf("refusal: %q", out.String())
	}
}

// The build link's report names the link and its source first, says whether
// a host interface overlaps it, and blocks on a stamp every build needs.
func TestReportBuildLink(t *testing.T) {
	link, err := buildlink.Parse("198.51.100.40/30")
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if ReportBuildLink(&out, link, "--build-link", nil) {
		t.Errorf("blocked with no stamp and a documentation range:\n%s", out.String())
	}
	if !strings.HasPrefix(out.String(), "build link 198.51.100.40/30 (--build-link)\n") {
		t.Errorf("first line: %q", out.String())
	}
	out.Reset()
	missing := LauncherStamp{What: "an image", Rebuild: "prepare it", Required: true,
		Path: filepath.Join(t.TempDir(), "link-channel")}
	if !ReportBuildLink(&out, link, "default", []LauncherStamp{missing}) ||
		!strings.Contains(out.String(), missing.Report()+"\n") {
		t.Errorf("a required stamp that is missing does not block:\n%s", out.String())
	}
}
