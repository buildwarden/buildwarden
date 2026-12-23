package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/hostroots"
)

// readHostRoots reads the host's CA certificates; tests replace it.
var readHostRoots = hostroots.Read

// resolveHostRoots reads the host's own CA certificates, which every claim
// carries unless system_ca_bundle is false, before anything is created. It
// prints what could not be read; with verbose, also how many are sent, from
// where, and how many were left out. system_ca_unchecked is read here, where
// it is used, and refused on every system alike, so that one file means the
// same on each.
func resolveHostRoots(cfg *Config, verbose bool, print func(string)) (*hostroots.Roots, error) {
	if !resolveSystemCA(cfg) {
		if verbose {
			print("host CA certificates: not sent (system_ca_bundle = false)")
		}
		return nil, nil
	}
	unchecked, err := resolveUnchecked(cfg)
	if err != nil {
		return nil, err
	}
	roots, err := readHostRoots(driver.CacheDir(), unchecked)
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
			"the host's CA certificates: %v", err)
	}
	for _, line := range roots.Warnings {
		print(line)
	}
	if verbose {
		print(roots.Summary())
		for _, line := range roots.Notes {
			print(line)
		}
	}
	return roots, nil
}

// resolveUnchecked is [relay] system_ca_unchecked, else "warn".
func resolveUnchecked(cfg *Config) (hostroots.Unchecked, error) {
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

// resolveUpstreamCAs reads the upstream CA paths in effect and returns the
// certificates a build's claim carries from them and where the paths were
// configured, printing through print every line
// driver.LoadUpstreamCAs reports: each skip and each path's count always,
// the per-file list with --verbose. It runs before anything is created, so a
// path that a build cannot use stops it there. With no configured path it
// reads and prints nothing.
func resolveUpstreamCAs(cfg *Config, print func(string)) (certs []byte, source string,
	err error) {
	paths, source, err := upstreamCAPaths(cfg)
	if err != nil {
		return nil, "", err
	}
	certs, err = readUpstreamCAs(cfg, paths, source, print)
	return certs, source, err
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

// readUpstreamCAs reads paths and prints the report's lines, those before an
// error included.
func readUpstreamCAs(cfg *Config, paths []string, source string,
	print func(string)) ([]byte, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	certs, report, err := driver.LoadUpstreamCAs(paths, source)
	for _, line := range report.Lines(cfg.Output.Verbose) {
		print(line)
	}
	return certs, err
}

// doctorUpstreamCAs is resolveUpstreamCAs and resolveHostRoots in doctor's
// report: the same lines on out, without the prefix, and what a build would
// refuse reported as BLOCKED, which fails doctor. The transitional error is
// returned as it is, as a build returns it.
func doctorUpstreamCAs(out io.Writer, cfg *Config) (blocked bool, err error) {
	paths, source, err := upstreamCAPaths(cfg)
	if err != nil {
		return false, err
	}
	print := func(line string) { fmt.Fprintln(out, line) }
	_, err = readUpstreamCAs(cfg, paths, source, print)
	blocked = reportBlockedCA(out, "upstream CA", err)
	_, err = resolveHostRoots(cfg, true, print)
	return reportBlockedCA(out, "host CA certificates", err) || blocked, nil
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
