// Command collector is the standalone host side of a build: it claims a relay
// that is already running (as a container, VM or host process, started by
// any orchestrator), serves the build's inputs to it, lands every output in an
// output directory, and exits with the build's result.
//
// It is the reusable counterpart to cmd/relay for third-party orchestrators
// that want the ledger without adopting the rest of BuildWarden; warden's own
// drivers run the same code in-process (driver.Session). Like every driver it
// only ever connects TO the relay's claim port, so it needs no listener.
//
// The relay's claim token, if it was started with one, is read from
// WARDEN_CLAIM_TOKEN (not a flag, so it does not appear in the process list).
//
// -build-link names the segment a vm-mode relay addresses its build interface
// from (relay the first host, guest the second). Without it the claim carries
// no build link, and the relay keeps the address already on that interface.
//
// -upstream-allow lists the private addresses and networks the build may reach
// through a relay that refuses the others. A relay that does not know the list
// refuses the claim, and so does one in container mode.
//
// The claim gives the relay the host's CA certificates for its upstream TLS,
// and those of -upstream-ca; -system-ca-bundle=false leaves the host's out,
// and -system-ca-unchecked=stop refuses to claim where Windows has no list to
// check the host's against. A malformed one, of either, is refused, or with
// -malformed-ca-certs left out (skip) or sent as it is (allow).
// What was sent is kept in <dir>/upstream-roots.pem.
//
//	collector --relay 127.0.0.1:8301 --dir out --context . --script build.sh
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/signal"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/hostroots"
	"github.com/buildwarden/buildwarden/relaycfg"
)

func main() {
	relay := flag.String("relay", "", "host:port of the relay's claim endpoint (required)")
	dir := flag.String("dir", "", "output directory (required)")
	ctxDir := flag.String("context", "", "build context served to the guest")
	script := flag.String("script", "", "build script served at http://artifacts/build-script")
	capture := flag.String("capture", "", "capture payloads (none, headers, bodies, all)")
	upstreamCAs := flag.String("upstream-ca", "",
		"extra upstream CA files/dirs, comma-separated; only their valid PEM "+
			"certificates are sent")
	systemCAs := flag.Bool("system-ca-bundle", true,
		"trust the host's CA certificates upstream too; =false trusts only "+
			"--upstream-ca's, and none without it")
	unchecked := flag.String("system-ca-unchecked", string(hostroots.WarnUnchecked),
		"where Windows has no list of roots or of disallowed certificates to check "+
			"the host's against: warn sends them, stop refuses to claim")
	malformed := flag.String("malformed-ca-certs", string(hostroots.RefuseMalformed),
		"a CA certificate that is malformed, the host's or --upstream-ca's: refuse to "+
			"claim, skip it, or allow it to be sent as it is")
	quiet := flag.Bool("quiet", false, "do not echo the guest build console")
	buildLink := flag.String("build-link", "",
		"segment the relay serves the build on, as a CIDR (relay the first host, "+
			"guest the second); empty sends none")
	upstreamAllow := flag.String("upstream-allow", "",
		"private IPv4 addresses and networks the build may reach through the "+
			"relay, comma-separated; empty sends none")
	flag.Parse()

	if *relay == "" || *dir == "" {
		fmt.Fprintln(os.Stderr, "collector: --relay and --dir are required")
		os.Exit(2)
	}
	var err error
	req := &driver.BuildRequest{
		OutputDir:        *dir,
		ContextDir:       *ctxDir,
		Script:           *script,
		CaptureMode:      *capture,
		Quiet:            *quiet,
		UpstreamSystemCA: *systemCAs,
		UpstreamCASource: driver.CAFromFlag,
	}
	if err = readRoots(os.Stderr, req, *upstreamCAs, *unchecked, *malformed); err != nil {
		fmt.Fprintf(os.Stderr, "collector: %v\n", err)
		var fe *driver.FixableError
		if errors.As(err, &fe) && fe.Fix != "" {
			fmt.Fprintf(os.Stderr, "  To fix: %s\n", fe.Fix)
		}
		os.Exit(1)
	}
	link, err := parseBuildLink(*buildLink)
	if err != nil {
		fmt.Fprintf(os.Stderr, "collector: -build-link: %v\n", err)
		os.Exit(2)
	}
	if req.UpstreamAllow, err = parseUpstreamAllow(*upstreamAllow, link); err != nil {
		fmt.Fprintf(os.Stderr, "collector: -upstream-allow: %v\n", err)
		os.Exit(2)
	}
	if err := run(*relay, req, link); err != nil {
		fmt.Fprintf(os.Stderr, "collector: %v\n", err)
		os.Exit(1)
	}
}

// readHostRoots reads the host's CA certificates; tests replace it.
var readHostRoots = hostroots.Read

// readRoots reads the CA certificates of the claim, as warden does: those of
// --upstream-ca, and the host's unless --system-ca-bundle is false.
// unchecked is --system-ca-unchecked and malformed --malformed-ca-certs, each
// refused whatever else is given.
func readRoots(w io.Writer, req *driver.BuildRequest, list, unchecked,
	malformed string) error {
	u, err := hostroots.ParseUnchecked(unchecked)
	if err != nil {
		return driver.Fixable("give --system-ca-unchecked warn or stop, or leave it out "+
			"for warn", "--system-ca-unchecked: %v", err)
	}
	m, err := hostroots.ParseMalformed(malformed)
	if err != nil {
		return driver.Fixable("give --malformed-ca-certs refuse, skip or allow, or leave "+
			"it out for refuse", "--malformed-ca-certs: %v", err)
	}
	err = readUpstreamCAs(w, req, list, m)
	var me *hostroots.MalformedError
	if err != nil && !errors.As(err, &me) {
		return err
	}
	if req.UpstreamSystemCA {
		err = hostroots.JoinMalformed(err, readHost(w, req, u, m))
	}
	if errors.As(err, &me) {
		fix := "remove or replace them, or give --malformed-ca-certs=skip to go on " +
			"without them"
		if me.CanAllow() {
			fix += ", or =allow to send those that warden can read as they are, " +
				"which the relay can refuse"
		}
		return driver.Fixable(fix, "%s (--malformed-ca-certs=refuse)",
			driver.EscapeOutside(me.Error()))
	}
	return err
}

// readHost reads the host's CA certificates into req. A
// *hostroots.MalformedError is returned as it is.
func readHost(w io.Writer, req *driver.BuildRequest, u hostroots.Unchecked,
	m hostroots.Malformed) (err error) {
	req.HostRoots, err = readHostRoots(driver.CacheDir(), u, m)
	var me *hostroots.MalformedError
	if errors.As(err, &me) {
		return err
	}
	var ue *hostroots.UncheckedError
	if errors.As(err, &ue) {
		return driver.Fixable("give --system-ca-unchecked=warn to send them without that "+
			"check, or --system-ca-bundle=false and name the ones to trust with "+
			"--upstream-ca", "the host's CA certificates: %v", err)
	}
	if err != nil {
		return driver.Fixable("install the system's CA certificates, or give "+
			"--system-ca-bundle=false and name the ones to trust with --upstream-ca",
			"the host's CA certificates: %s", driver.EscapeOutside(err.Error()))
	}
	for _, line := range req.HostRoots.Warnings {
		fmt.Fprintf(w, "collector: %s\n", driver.EscapeOutside(line))
	}
	return nil
}

// readUpstreamCAs reads --upstream-ca's comma-separated paths into req by
// warden's rule (driver.LoadUpstreamCAs) and prints each skip and each path's line on
// w; there is no --verbose, so no per-file list. Nothing is read when the
// list is empty.
func readUpstreamCAs(w io.Writer, req *driver.BuildRequest, list string,
	m hostroots.Malformed) error {
	if list == "" {
		return nil
	}
	certs, report, err := driver.LoadUpstreamCAs(strings.Split(list, ","),
		driver.CAFromFlag, m)
	for _, line := range report.Lines(false) {
		fmt.Fprintf(w, "collector: %s\n", line)
	}
	req.UpstreamCACerts, req.UpstreamCALeftOut = certs, report.LeftOut
	return err
}

// parseBuildLink turns -build-link's CIDR into the claim's build link, the
// relay its first host and the guest its second, validated as the relay
// validates it. Empty is no link.
func parseBuildLink(cidr string) (*relaycfg.BuildLink, error) {
	if cidr == "" {
		return nil, nil
	}
	p, err := netip.ParsePrefix(cidr)
	if err != nil {
		return nil, err
	}
	relay := p.Masked().Addr().Next()
	link := &relaycfg.BuildLink{
		Prefix: p.Masked().String(), Relay: relay.String(), Guest: relay.Next().String(),
	}
	if p.Masked() != p {
		return nil, fmt.Errorf("%s is not a network address (did you mean %s?)", p,
			p.Masked())
	}
	if _, _, _, err := link.Parse(); err != nil {
		return nil, err
	}
	return link, nil
}

// parseUpstreamAllow splits -upstream-allow's list and checks it as the relay
// checks it. Empty is no list.
func parseUpstreamAllow(list string, link *relaycfg.BuildLink) ([]string, error) {
	if list == "" {
		return nil, nil
	}
	allow := strings.Split(list, ",")
	if err := relaycfg.CheckUpstreamAllow(allow, link); err != nil {
		return nil, err
	}
	return allow, nil
}

func run(relayAddr string, req *driver.BuildRequest, link *relaycfg.BuildLink) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	sess, err := driver.StartSession(driver.SessionConfig{
		OutputDir:   req.OutputDir,
		ContextDir:  req.ContextDir,
		BuildScript: req.Script,
		OutputTee:   driver.ConsoleTee(req),
		Warn: func(line string) {
			fmt.Fprintf(os.Stderr, "collector: %s\n", line)
		},
	})
	if err != nil {
		return err
	}
	defer sess.Close()

	id, err := sess.ClaimRelay(ctx, relayAddr, os.Getenv(relaycfg.TokenEnv), req, nil,
		link, "upgrade the relay, or run collector without -build-link")
	var refused *driver.UpstreamAllowError
	if errors.As(err, &refused) {
		return fmt.Errorf("the relay does not take -upstream-allow (%w); upgrade the "+
			"relay, or run collector without it", refused.Reply)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "collector: relay claimed (ledger key %s); waiting for the build\n",
		id.LedgerPublicKey)
	if err := sess.Wait(ctx); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "collector: build complete -> %s\n", req.OutputDir)
	return nil
}
