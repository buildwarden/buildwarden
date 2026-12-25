package relaycfg

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
)

// exceptable are the addresses a claim's upstream_allow may list: the private
// and link-local ranges, and the one metadata address outside them. A relay
// with a build link refuses these for the build unless they are listed.
var exceptable = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("100.100.100.200/32"),
}

// CheckUpstreamAllow validates a claim's upstream_allow list, the private
// addresses a build may reach through the relay. The list must be non-empty;
// each entry is an IPv4 address or an IPv4 network in CIDR form that is its
// own network address, wholly inside one of the ranges a relay refuses for
// being private, link-local or a metadata address, and not inside link's
// prefix when link is set. An entry that contains the link is taken: the
// relay refuses the link itself all the same. link is assumed already valid
// (BuildLink.Parse); an unparsable link is an error.
func CheckUpstreamAllow(list []string, link *BuildLink) error {
	if len(list) == 0 {
		return errors.New("empty list (omit the field for no exceptions)")
	}
	var prefix netip.Prefix
	if link != nil {
		p, _, _, err := link.Parse()
		if err != nil {
			return fmt.Errorf("build_link: %w", err)
		}
		prefix = p
	}
	for _, s := range list {
		p, ok := parseAllowed(s)
		switch {
		case !ok:
			return fmt.Errorf("%q is not an IPv4 address or network", s)
		case p != p.Masked():
			return fmt.Errorf("%q is not a network address (did you mean %s?)", s,
				p.Masked())
		case !slices.ContainsFunc(exceptable, func(r netip.Prefix) bool {
			return within(p, r)
		}):
			return fmt.Errorf("%q is not a private or link-local address: a build "+
				"reaches public addresses without it, and never loopback", s)
		case prefix.IsValid() && within(p, prefix):
			return fmt.Errorf("%q is inside the build link %s", s, prefix)
		}
	}
	return nil
}

// parseAllowed reads one entry, an address as the network of itself alone.
func parseAllowed(s string) (netip.Prefix, bool) {
	if a, err := netip.ParseAddr(s); err == nil {
		return netip.PrefixFrom(a, a.BitLen()), a.Is4()
	}
	p, err := netip.ParsePrefix(s)
	return p, err == nil && p.Addr().Is4()
}

// within reports whether every address of p is in outer.
func within(p, outer netip.Prefix) bool {
	return p.Bits() >= outer.Bits() && outer.Contains(p.Addr())
}

// claimBody is cfg as Claim sends it. upstream_allow and
// trailing_download_timeout_seconds are added here and are no JSON fields of
// Config: Serve's relay does neither, so its decoder must go on refusing them
// as fields it does not know, rather than take one and leave the claimant
// believing it holds.
func claimBody(cfg Config) ([]byte, error) {
	return json.Marshal(struct {
		Config
		Allow    []string `json:"upstream_allow,omitempty"`
		Trailing int64    `json:"trailing_download_timeout_seconds,omitempty"`
	}{cfg, cfg.UpstreamAllow, cfg.TrailingDownloadTimeout})
}
