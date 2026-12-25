// Package relaycfg is the claim protocol between an orchestrator and a relay.
//
// A relay boots unconfigured and listens for a single claim. The orchestrator
// pushes the per-build Config (where the collector is, how to authenticate to
// it, capture and upstream-TLS settings, the environment record) and gets back
// the relay's identity: its ephemeral MITM CA certificate and its ledger
// signing key. After one successful claim the relay closes the listener.
//
// Pushing (rather than having the relay fetch its config at boot) keeps the
// relay ignorant of the host's topology: the orchestrator chooses every
// address, a relay can be started ahead of time and wait warm until a build
// claims it, and concurrent relays never race for a fixed config endpoint.
//
// Transport: the relay never dials the host. Before claiming, the
// orchestrator opens a tunnel on the claim port (POST /v1/tunnel, upgraded to
// a raw connection) and serves the collector over it as HTTP/2, so all of the
// relay's collector traffic rides a connection the host initiated. Any
// topology that lets the host reach the relay's claim port therefore works,
// with no host listener, firewall rule or host-reachability assumption. A
// claim may instead name a CollectorURL the relay dials directly (e.g. a
// remote collector service); TunnelURL selects the tunnel.
//
// The claim endpoint is only ever exposed host-locally (a forwarded or
// published host-only port, or a host-only switch), and the build guest is
// not started until the claim has completed and the listener has closed. An
// optional per-instance claim token, fixed when the relay is created,
// additionally stops another local process from claiming a warm relay first.
//
// # Build link
//
// Config.BuildLink (JSON "build_link": {"prefix", "relay", "guest"}) names the
// private segment between the relay and the build environment. It is optional
// on the wire and validated the same way for every mode (BuildLink.Parse); a
// claim that fails validation is refused with 400 and does not consume the
// relay. What each mode does with it:
//
//	mode       with build_link                         without
//	vm         flushes the build interface's IPv4      keeps the address already on
//	           addresses, adds relay/len, serves the   the build interface as its
//	           guest's DHCP lease on that interface,   self address and blocked
//	           and blocks upstream dials into prefix   prefix; refuses the claim if
//	                                                   the interface has none
//	host       builds its netstack, ARP, DHCP and      falls back to --subnet
//	           listeners on relay/guest/prefix, and
//	           blocks upstream dials into prefix
//	container  refuses the claim                       as before
//
// A start callback refuses a claim it cannot apply by returning an error that
// wraps ErrRefused: Serve answers 400 and stays claimable.
//
// Ordering: a relay replies to a claim only after its build segment is
// configured. Serve writes the reply only after the start callback returns,
// and each mode configures the segment inside that callback, so an
// orchestrator that boots the build environment after Claim returns finds the
// relay addressed and serving. A relay that predates build_link refuses a
// claim carrying it ("unknown field \"build_link\""), since the decoder
// rejects unknown fields.
//
// # Upstream resolvers
//
// Config.UpstreamDNS (JSON "upstream_dns") is the list of resolvers the relay
// uses for everything it resolves: the guest's DNS queries it forwards and its
// own upstream dials (the SSRF-filtered dialer, the plain transport, and a
// direct CollectorURL that names a host). It is optional on the wire and
// validated the same way for every mode (ParseUpstreamDNS): present means a
// non-empty list of IPv4 addresses (port 53 implied), none unspecified,
// multicast or broadcast, and none inside the claim's build link. A claim
// that fails validation is refused with 400 and does not consume the relay.
//
//	field      the relay's resolvers
//	present    exactly the listed servers, nothing else (source "claim")
//	absent     the usable nameserver lines of the relay's own
//	           /etc/resolv.conf, used exclusively (source "resolv.conf"):
//	           not the relay's own address, not 127.0.0.1, not inside the
//	           build link (Docker's embedded 127.0.0.11 is usable). None
//	           usable refuses the claim with 400 naming upstream_dns.
//
// That absent-field default is the relay's platform resolver, which is what a
// relay given no instruction is expected to use (the container driver and
// third-party claimants send no list). No boot-channel value, environment
// variable or public resolver stands in for the field.
//
// Order: the relay asks the list's entries in order and asks the next entry
// when one does not answer within the per-query timeout, as resolv.conf's
// nameserver lines are; it logs one line per server that timed out. That is
// the only fallback, and it never leaves the list. The relay logs the list it
// took and its source when it is claimed. A relay that predates upstream_dns
// refuses a claim carrying it ("unknown field \"upstream_dns\"").
//
// # Upstream exceptions
//
// Config.UpstreamAllow (JSON "upstream_allow") lists private, link-local and
// metadata addresses that a build may reach through a relay that otherwise
// refuses them. A claimant may send it (Claim); this repository's own relay
// does not refuse those addresses in vm mode and does not take the field, so
// Serve answers a claim that carries it as any unknown field ("unknown field
// \"upstream_allow\"").
//
// # Downloads at completion
//
// Config.TrailingDownloadTimeout (JSON "trailing_download_timeout_seconds") is
// how long a relay waits when the build completes for the exchanges still in
// progress. A claimant may send it (Claim), and leaves it out for no wait;
// this repository's own relay never waits and does not take the field, so
// Serve refuses it as unknown too.
package relaycfg

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// DefaultPort is the relay's claim port.
const DefaultPort = 8301

// TokenEnv names the environment variable carrying the claim token.
const TokenEnv = "WARDEN_CLAIM_TOKEN"

const (
	claimPath     = "/v1/claim"
	tunnelPath    = "/v1/tunnel"
	tunnelUpgrade = "warden-tunnel"
)

// TunnelURL as Config.CollectorURL tells the relay to reach its collector over
// the tunnel the orchestrator opened before claiming.
const TunnelURL = "http://collector.tunnel"

// Config is everything a relay needs for one build.
type Config struct {
	// CollectorURL is the collector's base URL as the relay reaches it, or
	// TunnelURL to use the orchestrator's tunnel. Required.
	CollectorURL string `json:"collector_url"`
	// CollectorToken is the bearer token for every collector request.
	CollectorToken string `json:"collector_token"`
	// CaptureMode is "", "none", "headers", "bodies" or "all".
	CaptureMode string `json:"capture_mode,omitempty"`
	// UpstreamCACerts are the PEM bundles trusted for upstream TLS. The
	// field is always in a claim: nil is null, which tells a relay with no
	// roots of its own to open no upstream TLS connection, and which the Go
	// relay reads as absent.
	UpstreamCACerts []string `json:"upstream_ca_certs"`
	// UpstreamSystemCA, when false, excludes the Go relay's own system
	// roots (only honored together with UpstreamCACerts).
	UpstreamSystemCA *bool `json:"upstream_system_ca,omitempty"`
	// Environment, when set, is recorded as the ledger's first entry.
	Environment *Environment `json:"environment,omitempty"`
	// BuildLink, when set, is the segment the relay serves the build on
	// (see the package doc for what each mode does with it).
	BuildLink *BuildLink `json:"build_link,omitempty"`
	// UpstreamDNS, when set, is the relay's resolver list, IPv4 addresses in
	// the order the relay asks them (see the package doc for its validation
	// and the default when it is absent).
	UpstreamDNS []string `json:"upstream_dns,omitempty"`
	// UpstreamAllow, when set, is the private addresses a build may reach
	// through the relay (CheckUpstreamAllow). Only Claim sends it, as
	// "upstream_allow"; Serve refuses a claim that carries it (claimBody).
	UpstreamAllow []string `json:"-"`
	// TrailingDownloadTimeout, when not 0, is how many seconds the relay
	// waits at the build's completion for the exchanges in progress, or -1
	// for no limit. Only Claim sends it, as
	// "trailing_download_timeout_seconds"; Serve refuses a claim that carries
	// it (claimBody).
	TrailingDownloadTimeout int64 `json:"-"`
}

// ParseUpstreamDNS validates a claim's upstream_dns list and returns its
// addresses in order. The list must be non-empty; each entry is an IPv4
// address that is not unspecified, multicast or the broadcast address, and
// not inside link's prefix when link is set. link is assumed already valid
// (BuildLink.Parse); an unparsable link is an error.
func ParseUpstreamDNS(list []string, link *BuildLink) ([]netip.Addr, error) {
	if len(list) == 0 {
		return nil, errors.New("empty list (omit the field for the relay's default)")
	}
	var prefix netip.Prefix
	if link != nil {
		p, _, _, err := link.Parse()
		if err != nil {
			return nil, fmt.Errorf("build_link: %w", err)
		}
		prefix = p
	}
	out := make([]netip.Addr, 0, len(list))
	for i, s := range list {
		a, err := netip.ParseAddr(s)
		if err != nil {
			return nil, fmt.Errorf("entry %d %q is not an IP address", i, s)
		}
		switch {
		case !a.Is4():
			return nil, fmt.Errorf("entry %d %s is not IPv4", i, s)
		case a.IsUnspecified():
			return nil, fmt.Errorf("entry %d %s is unspecified", i, s)
		case a.IsMulticast():
			return nil, fmt.Errorf("entry %d %s is a multicast address", i, s)
		case a == netip.AddrFrom4([4]byte{255, 255, 255, 255}):
			return nil, fmt.Errorf("entry %d %s is the broadcast address", i, s)
		case prefix.IsValid() && prefix.Contains(a):
			return nil, fmt.Errorf("entry %d %s is inside the build link %s",
				i, s, prefix)
		}
		out = append(out, a)
	}
	return out, nil
}

// Environment describes the build's base environment. Payload is a typed
// environment descriptor (see the ledger spec's environment types) and is what
// the relay signs; Type, when set, must equal the type the payload names.
type Environment struct {
	Type     string `json:"type,omitempty"`
	Payload  []byte `json:"payload"`
	Metadata []byte `json:"metadata"` // CBOR
}

// Identity is what a claimed relay returns.
type Identity struct {
	// CACert is the PEM-encoded ephemeral MITM CA the guest must trust.
	CACert string `json:"ca_cert"`
	// LedgerPublicKey is the hex Ed25519 key that signs this build's ledger.
	LedgerPublicKey string `json:"ledger_public_key"`
}

// claimServer holds the state the tunnel and claim handlers share for one
// Serve call: a single claim may be consumed, optionally over one tunnel.
type claimServer struct {
	token  string
	start  func(Config, http.RoundTripper) (Identity, error)
	result chan error

	mu      sync.Mutex
	claimed bool
	tunnel  http.RoundTripper
}

func (s *claimServer) authorized(w http.ResponseWriter, req *http.Request) bool {
	if req.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return false
	}
	got := strings.TrimSpace(strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer"))
	if s.token != "" && subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	return true
}

// release returns an unconsumed claim to the pool after a refused request.
func (s *claimServer) release() {
	s.mu.Lock()
	s.claimed = false // a refused claim does not consume the relay
	s.mu.Unlock()
}

func (s *claimServer) handleTunnel(w http.ResponseWriter, req *http.Request) {
	if !s.authorized(w, req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tunnel != nil || s.claimed {
		http.Error(w, "tunnel already open", http.StatusConflict)
		return
	}
	if rt, err := acceptTunnel(w); err == nil {
		s.tunnel = rt
	}
}

func (s *claimServer) handleClaim(w http.ResponseWriter, req *http.Request) {
	if !s.authorized(w, req) {
		return
	}
	s.mu.Lock()
	if s.claimed {
		s.mu.Unlock()
		http.Error(w, "already claimed", http.StatusConflict)
		return
	}
	s.claimed = true
	rt := s.tunnel
	s.mu.Unlock()

	var cfg Config
	dec := json.NewDecoder(io.LimitReader(req.Body, 16<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		s.release()
		http.Error(w, "invalid claim: "+err.Error(), http.StatusBadRequest)
		return
	}
	if cfg.BuildLink != nil {
		if _, _, _, err := cfg.BuildLink.Parse(); err != nil {
			s.release()
			http.Error(w, "invalid claim: build_link: "+err.Error(),
				http.StatusBadRequest)
			return
		}
	}
	if cfg.UpstreamDNS != nil {
		if _, err := ParseUpstreamDNS(cfg.UpstreamDNS, cfg.BuildLink); err != nil {
			s.release()
			http.Error(w, "invalid claim: upstream_dns: "+err.Error(),
				http.StatusBadRequest)
			return
		}
	}
	rt, ok := s.resolveTransport(w, cfg, rt)
	if !ok {
		return
	}
	id, err := s.start(cfg, rt)
	if errors.Is(err, ErrRefused) {
		s.release()
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, "relay start failed: "+err.Error(), http.StatusInternalServerError)
		s.result <- err
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(id)
	s.result <- nil
}

// resolveTransport validates cfg.CollectorURL against the open tunnel and
// returns the transport start should use (nil for a direct CollectorURL). It
// reports false, having answered the claimant and released the claim, when the
// config is invalid.
func (s *claimServer) resolveTransport(
	w http.ResponseWriter, cfg Config, rt http.RoundTripper,
) (http.RoundTripper, bool) {
	switch {
	case cfg.CollectorURL == "":
		s.release()
		http.Error(w, "invalid claim: collector_url is required", http.StatusBadRequest)
		return nil, false
	case cfg.CollectorURL == TunnelURL && rt == nil:
		s.release()
		http.Error(w, "invalid claim: collector_url selects the tunnel, but none is open",
			http.StatusBadRequest)
		return nil, false
	case cfg.CollectorURL != TunnelURL:
		return nil, true
	}
	return rt, true
}

// Serve accepts exactly one authorized claim on ln, calls start with its
// Config and the collector transport (the tunnel's HTTP/2 client when the
// claim selects TunnelURL, else nil for a direct CollectorURL), replies with
// the returned Identity, and then closes ln. Requests with a wrong token are
// refused and do not consume the claim, as are a claim that fails validation
// and one whose start returns an error wrapping ErrRefused. If start fails
// otherwise, the error is reported to the claimant and returned.
func Serve(
	ln net.Listener,
	token string,
	start func(Config, http.RoundTripper) (Identity, error),
) error {
	s := &claimServer{token: token, start: start, result: make(chan error, 1)}

	mux := http.NewServeMux()
	mux.HandleFunc(tunnelPath, s.handleTunnel)
	mux.HandleFunc(claimPath, s.handleClaim)

	// Shutdown leaves the hijacked tunnel connection open.
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	select {
	case err := <-s.result:
		// Let the reply flush before closing the listener.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		return err
	case err := <-served:
		return fmt.Errorf("relaycfg: claim listener: %w", err)
	}
}

// ErrRejected wraps a definitive refusal from the relay (bad token, already
// claimed, invalid config, failed start); Claim does not retry these.
var ErrRejected = errors.New("relaycfg: claim rejected")

// Claim pushes cfg to the relay listening at addr (host:port), retrying
// connection failures until the relay answers or ctx ends.
func Claim(ctx context.Context, addr, token string, cfg Config) (Identity, error) {
	body, err := claimBody(cfg)
	if err != nil {
		return Identity{}, err
	}
	url := "http://" + addr + claimPath
	client := &http.Client{Timeout: 60 * time.Second}
	var lastErr error
	for {
		req, err := http.NewRequestWithContext(
			ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return Identity{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err == nil {
			return parseClaimResponse(resp)
		}
		lastErr = err
		select {
		case <-time.After(250 * time.Millisecond):
			continue
		case <-ctx.Done():
		}
		return Identity{}, fmt.Errorf(
			"relaycfg: relay at %s never accepted the claim: %w (last error: %w)",
			addr, ctx.Err(), lastErr)
	}
}

// parseClaimResponse reads the relay's reply to a claim, returning the relay's
// Identity or a wrapped ErrRejected for any non-OK status.
func parseClaimResponse(resp *http.Response) (Identity, error) {
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return Identity{}, fmt.Errorf("%w: HTTP %d: %s",
			ErrRejected, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var id Identity
	if err := json.NewDecoder(resp.Body).Decode(&id); err != nil {
		return Identity{}, fmt.Errorf("relaycfg: decoding identity: %w", err)
	}
	if id.CACert == "" {
		return Identity{}, fmt.Errorf("relaycfg: relay returned no CA certificate")
	}
	return id, nil
}
