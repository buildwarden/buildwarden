package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/hostroots"
)

// ReadHostRoots reads the host's CA certificates; tests replace it.
var ReadHostRoots = hostroots.Read

// caCerts is the CA certificates of a build: the configured ones, with where
// their paths were configured and the ones left out, and the host's.
type caCerts struct {
	Upstream []byte
	Source   string
	LeftOut  []hostroots.LeftOut
	Host     *hostroots.Roots
}

// ResolveCAs reads both, before anything is created. Malformed certificates
// that stop the build are named in one error, whichever they are.
func ResolveCAs(cfg *Config, print func(string)) (*caCerts, error) {
	c := &caCerts{}
	paths, source, err := upstreamCAPaths(cfg)
	if err != nil {
		return nil, err
	}
	c.Source = source
	c.Upstream, c.LeftOut, err = readUpstreamCAs(cfg, paths, source, print)
	var me *hostroots.MalformedError
	if err != nil && !errors.As(err, &me) {
		return nil, err
	}
	host, hostErr := resolveHostRoots(cfg, cfg.Output.Verbose, print)
	c.Host = host
	if err := hostroots.JoinMalformed(err, hostErr); err != nil {
		return nil, malformedFix(err)
	}
	return c, nil
}

// malformedFix gives a *hostroots.MalformedError its fix; any other error, and
// nil, is returned as it is.
func malformedFix(err error) error {
	var me *hostroots.MalformedError
	if !errors.As(err, &me) {
		return err
	}
	fix := "remove or replace them, or set [relay] malformed_ca_certs = \"skip\" to build " +
		"without them"
	if me.CanAllow() {
		fix += ", or \"allow\" to send those that warden can read as they are, which " +
			"the relay can refuse"
	}
	return driver.Fixable(fix, "%s ([relay] malformed_ca_certs = \"refuse\")",
		driver.EscapeOutside(me.Error()))
}

// resolveHostRoots reads the host's own CA certificates, which every claim
// carries unless system_ca_bundle is false, before anything is created. It
// prints what could not be read; with verbose, also how many are sent, from
// where, and how many were left out. system_ca_unchecked is read here, where
// it is used, and refused on every system alike, so that one file means the
// same on each; so is malformed_ca_certs, whose *hostroots.MalformedError is
// returned as it is.
func resolveHostRoots(cfg *Config, verbose bool, print func(string)) (*hostroots.Roots, error) {
	if !ResolveSystemCA(cfg) {
		if verbose {
			print("host CA certificates: not sent (system_ca_bundle = false)")
		}
		return nil, nil
	}
	unchecked, err := ResolveUnchecked(cfg)
	if err != nil {
		return nil, err
	}
	malformed, err := ResolveMalformed(cfg)
	if err != nil {
		return nil, err
	}
	roots, err := ReadHostRoots(driver.CacheDir(), unchecked, malformed)
	var me *hostroots.MalformedError
	if errors.As(err, &me) {
		return nil, err
	}
	var ue *hostroots.UncheckedError
	if errors.As(err, &ue) {
		return nil, driver.Fixable("set [relay] system_ca_unchecked = \"warn\" to send "+
			"them without that check, or list the ones to trust in [relay] "+
			"upstream_ca_certs and set system_ca_bundle = false",
			"the host's CA certificates: %v", err)
	}
	if err != nil {
		return nil, driver.Fixable("install the system's CA certificates, or list the "+
			"ones to trust in [relay] upstream_ca_certs and set "+
			"system_ca_bundle = false",
			"the host's CA certificates: %s", driver.EscapeOutside(err.Error()))
	}
	for _, line := range roots.Warnings {
		print(driver.EscapeOutside(line))
	}
	if verbose {
		print(roots.Summary())
		for _, line := range roots.Notes {
			print(line)
		}
	}
	return roots, nil
}

// ResolveUnchecked is [relay] system_ca_unchecked, else "warn".
func ResolveUnchecked(cfg *Config) (hostroots.Unchecked, error) {
	if cfg.Relay.SystemCAUnchecked == nil {
		return hostroots.WarnUnchecked, nil
	}
	u, err := hostroots.ParseUnchecked(*cfg.Relay.SystemCAUnchecked)
	if err != nil {
		return "", driver.Fixable("set it to \"warn\" or \"stop\", or remove it for the "+
			"default, \"warn\"", "[relay] system_ca_unchecked in %s: %v",
			driver.EscapeOutside(cfg.File), err)
	}
	return u, nil
}

// ResolveMalformed is [relay] malformed_ca_certs, else "refuse".
func ResolveMalformed(cfg *Config) (hostroots.Malformed, error) {
	if cfg.Relay.MalformedCACerts == nil {
		return hostroots.RefuseMalformed, nil
	}
	m, err := hostroots.ParseMalformed(*cfg.Relay.MalformedCACerts)
	if err != nil {
		return "", driver.Fixable("set it to \"refuse\", \"skip\" or \"allow\", or "+
			"remove it for the default, \"refuse\"",
			"[relay] malformed_ca_certs in %s: %v",
			driver.EscapeOutside(cfg.File), err)
	}
	return m, nil
}

// upstreamCAPaths returns the configured upstream CA paths and where they
// were configured: WARDEN_UPSTREAM_CA_CERTS's entries when the variable is
// set, split on the operating system's path-list separator, else [relay]
// upstream_ca_certs. The variable replaces the key; it does not add to it.
func upstreamCAPaths(cfg *Config) ([]string, string, error) {
	v := os.Getenv(driver.CAFromEnv)
	if v == "" {
		return cfg.Relay.UpstreamCACerts, driver.CAFromConfig, nil
	}
	// TRANSITIONAL(one-config-file)
	if err := formerCAVariableAdded(cfg); err != nil {
		return nil, "", err
	}
	return filepath.SplitList(v), driver.CAFromEnv, nil
}

// readUpstreamCAs reads the upstream CA paths in effect and returns the
// certificates a build's claim carries from them and the ones left
// out, printing through print every line driver.LoadUpstreamCAs reports, those
// before an error included: each skip and each path's count always, the
// per-file list with --verbose. With no configured path it reads and prints
// nothing, malformed_ca_certs included.
func readUpstreamCAs(cfg *Config, paths []string, source string,
	print func(string)) ([]byte, []hostroots.LeftOut, error) {
	if len(paths) == 0 {
		return nil, nil, nil
	}
	malformed, err := ResolveMalformed(cfg)
	if err != nil {
		return nil, nil, err
	}
	certs, report, err := driver.LoadUpstreamCAs(paths, source, malformed)
	for _, line := range report.Lines(cfg.Output.Verbose) {
		print(line)
	}
	return certs, report.LeftOut, err
}

// DoctorUpstreamCAs is ResolveCAs in doctor's report, the two apart: the same lines
// on out, without the prefix, and what a build would refuse reported as
// BLOCKED, which fails doctor. The transitional error is returned as it is, as
// a build returns it.
func DoctorUpstreamCAs(out io.Writer, cfg *Config) (blocked bool, err error) {
	paths, source, err := upstreamCAPaths(cfg)
	if err != nil {
		return false, err
	}
	print := func(line string) { fmt.Fprintln(out, line) }
	_, _, err = readUpstreamCAs(cfg, paths, source, print)
	blocked = reportBlockedCA(out, "upstream CA", malformedFix(err))
	_, err = resolveHostRoots(cfg, true, print)
	return reportBlockedCA(out, "host CA certificates", malformedFix(err)) || blocked, nil
}

// reportBlockedCA reports err, when there is one, as what blocks a build.
func reportBlockedCA(out io.Writer, what string, err error) bool {
	if err == nil {
		return false
	}
	fmt.Fprintf(out, "%s: BLOCKED: %v\n", what, err)
	var fe *driver.FixableError
	if errors.As(err, &fe) && fe.Fix != "" {
		fmt.Fprintf(out, "%s: to fix: %s\n", what, fe.Fix)
	}
	return true
}

// ResolveSystemCA defaults to trusting the host's CA certificates unless
// config opts out.
func ResolveSystemCA(cfg *Config) bool {
	if cfg.Relay.SystemCABundle != nil {
		return *cfg.Relay.SystemCABundle
	}
	return true
}
