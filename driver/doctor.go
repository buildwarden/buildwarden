package driver

import (
	"errors"
	"fmt"
	"io"
	"net/netip"

	"github.com/buildwarden/buildwarden/driver/buildlink"
	"github.com/buildwarden/buildwarden/driver/resolvers"
)

// ReportBuildLink prints a VM driver's part of doctor about its build link:
// the link and where it was set (source), whether a host interface overlaps
// it, and the state of each of stamps, the driver's launcher assets that
// carry a link-channel stamp. It reports whether a build is blocked: a host
// interface holds a link address, or an asset every build needs has a
// missing or stale stamp.
func ReportBuildLink(out io.Writer, link buildlink.Link, source string,
	stamps []LauncherStamp) (blocked bool) {
	fmt.Fprintf(out, "build link %s (%s)\n", link, source)
	if host, err := HostPrefixes(); err != nil {
		fmt.Fprintf(out, "build link: cannot list host interfaces: %v\n", err)
	} else {
		refuse, warn := link.HostOverlap(host)
		for _, p := range refuse {
			fmt.Fprintf(out,
				"build link: BLOCKED: host interface address %s is inside "+
					"the link; %s\n", p, LinkFix)
			blocked = true
		}
		for _, p := range warn {
			fmt.Fprintf(out, "build link: warning: host network %s contains the link "+
				"(only the link's four addresses are shadowed)\n", p)
		}
		if len(refuse)+len(warn) == 0 {
			fmt.Fprintln(out, "build link: no host interface overlaps it")
		}
	}
	for _, st := range stamps {
		fmt.Fprintln(out, st.Report())
		if st.Blocks() {
			blocked = true
		}
	}
	return blocked
}

// ReportResolvers prints a VM driver's part of doctor about the relay's
// upstream resolvers: the list and its source, as resolve (the driver's
// rule) chooses them from link and vmDNS ([vm] dns), or the refusal a build
// would get. It reports whether it refused.
func ReportResolvers(out io.Writer,
	resolve func(buildlink.Link, []netip.Addr) ([]netip.Addr, string, error),
	link buildlink.Link, vmDNS []netip.Addr) (blocked bool) {
	list, source, err := resolve(link, vmDNS)
	if err == nil {
		fmt.Fprintf(out, "relay resolvers: %s (from %s)\n", resolvers.Join(list), source)
		return false
	}
	from := ""
	if source != "" {
		from = " (from " + source + ")"
	}
	fmt.Fprintf(out, "relay resolvers%s: BLOCKED: %v\n", from, err)
	var fe *FixableError
	if errors.As(err, &fe) && fe.Fix != "" {
		fmt.Fprintf(out, "relay resolvers: to fix: %s\n", fe.Fix)
	}
	return true
}
