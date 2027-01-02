package config

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/buildlink"
	"github.com/buildwarden/buildwarden/relaycfg"
)

// upstreamAllowFix is the fix for an entry of [vm] upstream_allow that cannot
// be used.
const upstreamAllowFix = "list private IPv4 addresses or networks, e.g. " +
	`upstream_allow = ["10.20.0.80"], or remove it`

// ResolveUpstreamAllow returns [vm] upstream_allow for a VM driver's claim,
// checked against the build link in effect, and prints the line that says what
// builds may reach. With none set it returns and prints nothing.
func ResolveUpstreamAllow(cfg *Config, link buildlink.Link,
	print func(string)) ([]string, error) {
	allow := cfg.VM.UpstreamAllow
	if len(allow) == 0 {
		return nil, nil
	}
	source := cfg.VM.UpstreamAllowSource
	if err := relaycfg.CheckUpstreamAllow(allow, link.Claim()); err != nil {
		return nil, driver.Fixable(upstreamAllowFix, "[vm] upstream_allow in %s: %v",
			source, err)
	}
	print(fmt.Sprintf("Builds may reach %s through the relay ([vm] upstream_allow in %s)",
		strings.Join(allow, ", "), source))
	return allow, nil
}

// DoctorUpstreamAllow is ResolveUpstreamAllow in doctor's report: the same
// line on out, without the prefix, or the error a build would stop with.
func DoctorUpstreamAllow(out io.Writer, cfg *Config, buildLink string) error {
	link, _, err := ResolveBuildLink(cfg, buildLink)
	if err != nil {
		return err
	}
	_, err = ResolveUpstreamAllow(cfg, link, func(line string) {
		fmt.Fprintln(out, line)
	})
	return err
}

// UpstreamAllowRefused words the claim error of a relay that does not know
// upstream_allow, the relay every driver has until it adopts the one that
// refuses private addresses; any other error is returned as it is.
func UpstreamAllowRefused(err error, source string) error {
	var refused *driver.UpstreamAllowError
	if !errors.As(err, &refused) {
		return err
	}
	return driver.Fixable(
		fmt.Sprintf("remove [vm] upstream_allow from %s for builds with this driver",
			source),
		"this driver's relay does not take [vm] upstream_allow (%v)", refused.Reply)
}
