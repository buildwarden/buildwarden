package relay

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fxamacker/cbor/v2"

	"github.com/buildwarden/buildwarden/collector"
	"github.com/buildwarden/buildwarden/ledger"
	"github.com/buildwarden/buildwarden/relaycfg"
)

// Config holds parameters for starting a relay.
type Config struct {
	// CollectorURL is the base URL of the build's collector. Required: it is
	// the relay's only output path and the source of the build script and
	// context files.
	CollectorURL string
	// CollectorToken is the bearer token presented on every collector request.
	CollectorToken string
	// CollectorTransport, when set, carries collector requests (the
	// orchestrator's tunnel); nil dials CollectorURL directly.
	CollectorTransport http.RoundTripper

	CaptureMode string
	SelfIP      net.IP
	// BindSelfIP binds the listeners the relay opens itself (DNS, HTTP,
	// HTTPS and the control plane, those not injected below) at SelfIP
	// alone. vm mode sets it, so that a relay VM serves the build on its
	// build link and on no address of its upstream interface (GUEST-57);
	// false binds every address, as container mode does.
	BindSelfIP bool

	// UpstreamDNS is the relay's resolver list, fixed for its life and asked
	// in order on port 53: the guest's forwarded queries and the relay's own
	// upstream dials resolve through it and nothing else. Required.
	UpstreamDNS []netip.Addr
	// UpstreamDNSSource names where UpstreamDNS came from (SourceClaim or
	// SourceResolvConf); the relay logs it beside the list. Required.
	UpstreamDNSSource string

	// Environment, when set, is recorded as the ledger's first entry.
	Environment *relaycfg.Environment

	// SSRF controls whether the safe dialer blocks loopback/metadata IPs.
	// Required for host-mode relay; container/VM modes rely on iptables/hypervisor.
	SSRF bool

	// BuildLink, when valid, is the segment the relay serves the build on.
	// The upstream dialer refuses every address inside it, whether or not
	// SSRF is on, so the relay never dials back into the build segment (its
	// own address included) and records the result as an upstream input.
	// Container mode leaves it unset.
	BuildLink netip.Prefix

	// UpstreamCACerts are additional PEM-encoded CA certificates trusted
	// when making outbound TLS connections to upstream servers.
	UpstreamCACerts [][]byte

	// UpstreamSystemCA controls whether the system certificate pool is
	// included when UpstreamCACerts are configured. Defaults to true.
	UpstreamSystemCA *bool

	// Injected listeners. When non-nil, the relay uses these instead of
	// creating its own. This enables relay-on-host mode for VM drivers.
	DNSPacketConn net.PacketConn
	HTTPListener  net.Listener
	HTTPSListener net.Listener

	// ControlListener, when non-nil, is used for the control plane HTTP
	// server instead of binding port 8300. Used in FD mode where the control
	// plane is served through the netstack.
	ControlListener net.Listener
}

// The sources of Config.UpstreamDNS (see relaycfg's package doc).
const (
	// SourceClaim is a list the claim's upstream_dns carried.
	SourceClaim = "claim"
	// SourceResolvConf is the absent-field default: the usable nameservers
	// of the relay's own /etc/resolv.conf.
	SourceResolvConf = "resolv.conf"
)

// Relay is the core proxy that intercepts network traffic and writes a ledger.
type Relay struct {
	cfg Config

	caCert   []byte
	caKey    []byte
	caCRL    []byte // DER; the empty CRL every leaf names (caCRLURL)
	mitmCert *tls.Certificate

	ledger *Ledger
	sink   *collectorClient
	// flushOnce guards the ledger finish+flush so it runs exactly once whether
	// triggered by build completion (/exit), a listener failure (Wait), or Stop.
	flushOnce sync.Once

	captureConfig CaptureConfig
	captureSeq    atomic.Int64

	reqSigs      map[*http.Request][]byte
	reqBaseNames map[*http.Request]string
	reqSigsMu    sync.Mutex

	certCache   map[string]*tls.Certificate
	certCacheMu sync.RWMutex

	selfIP net.IP
	// upstreamDNS is cfg.UpstreamDNS as host:port, in order.
	upstreamDNS []string

	transport *http.Transport

	lastActivity       atomic.Int64
	outputBytesWritten atomic.Int64

	errs chan error
}

// CaptureConfig controls what payload data is saved to disk.
type CaptureConfig struct {
	Headers bool
	Bodies  bool
}

var reservedHosts = map[string]bool{
	"artifacts": true,
	"cwd":       true,
}

const (
	schemaHTTPOpen    byte = 0
	schemaHTTPHeaders byte = 1
	schemaHTTPBody    byte = 2
	schemaArtifact    byte = 3
	schemaRedacted    byte = 4
	schemaEnv         byte = 5
)

const maxOutputBytes = 256 * 1024 * 1024

// maxEnvironmentBytes bounds the environment payload (a descriptor or image
// manifest, never a disk); the collector enforces the same cap.
const maxEnvironmentBytes = collector.MaxEnvironmentBytes
const maxArtifactBytes = 2 * 1024 * 1024 * 1024

// Start initializes and starts the relay. It begins listening on DNS, HTTP,
// HTTPS, and control plane ports. Call Wait() to block until a listener fails.
func Start(cfg Config) (*Relay, error) {
	if cfg.CollectorURL == "" {
		return nil, fmt.Errorf("relay: CollectorURL is required")
	}
	if len(cfg.UpstreamDNS) == 0 {
		return nil, fmt.Errorf("relay: UpstreamDNS is required")
	}
	if cfg.UpstreamDNSSource == "" {
		return nil, fmt.Errorf("relay: UpstreamDNSSource is required")
	}

	r := &Relay{
		cfg:          cfg,
		reqSigs:      make(map[*http.Request][]byte),
		reqBaseNames: make(map[*http.Request]string),
		certCache:    make(map[string]*tls.Certificate),
		errs:         make(chan error, 4),
	}
	for _, a := range cfg.UpstreamDNS {
		r.upstreamDNS = append(r.upstreamDNS,
			netip.AddrPortFrom(a, upstreamDNSPort).String())
	}
	log.Print(upstreamLogLine(cfg.UpstreamDNS, cfg.UpstreamDNSSource))
	collectorTransport := cfg.CollectorTransport
	if collectorTransport == nil {
		// A direct CollectorURL that names a host resolves through the list
		// too; the clone keeps the default transport's proxy and timeouts.
		base, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			return nil, fmt.Errorf(
				"relay: http.DefaultTransport is not an *http.Transport")
		}
		t := base.Clone()
		t.DialContext = r.upstreamDialContext
		collectorTransport = t
	}
	r.sink = newCollectorClient(cfg.CollectorURL, cfg.CollectorToken, collectorTransport)

	headerEnv, err := environmentLabel(cfg.Environment)
	if err != nil {
		return nil, fmt.Errorf("relay: %w", err)
	}

	r.setCaptureMode(cfg.CaptureMode)
	r.buildTransport()

	ledgerWriter, err := r.sink.openLedger()
	if err != nil {
		return nil, fmt.Errorf("opening ledger stream: %w", err)
	}
	r.ledger, err = NewLedger(LedgerConfig{
		Writer:      ledgerWriter,
		Environment: headerEnv,
	})
	if err != nil {
		return nil, fmt.Errorf("initializing ledger: %w", err)
	}

	// Record build environment
	if err := r.recordEnvironment(); err != nil {
		return nil, fmt.Errorf("recording environment: %w", err)
	}

	// Detect or use provided self IP
	if cfg.SelfIP != nil {
		r.selfIP = cfg.SelfIP
	} else {
		ip, err := DetectSelfIP()
		if err != nil {
			return nil, fmt.Errorf("detecting self IP: %w", err)
		}
		r.selfIP = ip
	}

	// Generate ephemeral CA
	if err := r.generateCA(); err != nil {
		return nil, fmt.Errorf("generating CA: %w", err)
	}

	// Start listeners
	go r.runHeartbeat()
	go func() { r.errs <- r.runDNS() }()
	go func() { r.errs <- r.runHTTP() }()
	go func() { r.errs <- r.runHTTPS() }()
	go func() { r.errs <- r.runControlPlane() }()

	log.Print(r.listeningLine())

	if err := r.sink.postReady(); err != nil {
		log.Printf("relay: PostReady failed: %v", err)
	}

	return r, nil
}

// The ports the relay serves the build on; variables so a test can bind
// them unprivileged.
var (
	dnsPort     = 53
	httpPort    = 80
	httpsPort   = 443
	controlPort = 8300
)

// listenAddr is the address the relay binds its own listener for port at:
// SelfIP with BindSelfIP, and every address without.
func (r *Relay) listenAddr(port int) string {
	host := ""
	if r.cfg.BindSelfIP {
		host = r.selfIP.String()
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// listeningLine is the start line that names where the relay listens: at its
// own address with BindSelfIP (vm mode), on every address without.
func (r *Relay) listeningLine() string {
	if r.cfg.BindSelfIP {
		return fmt.Sprintf("relay: listening on %s: %d/udp %d/tcp %d/tcp %d/tcp %d/tcp",
			r.selfIP, dnsPort, dnsPort, httpPort, httpsPort, controlPort)
	}
	return fmt.Sprintf("relay: listening on :%d/udp :%d/tcp :%d/tcp :%d/tcp",
		dnsPort, httpPort, httpsPort, controlPort)
}

// Wait blocks until any listener fails.
func (r *Relay) Wait() error {
	err := <-r.errs
	r.finishAndFlush()
	return err
}

// Stop shuts down the relay.
func (r *Relay) Stop() {
	r.finishAndFlush()
}

// finishAndFlush finalizes the ledger and PUTs it to the collector exactly
// once, whichever path triggers it (build completion, a listener failure via
// Wait, or Stop). The completion path calls it before signalling, since the
// orchestrator tears the relay down as soon as it sees completion.
func (r *Relay) finishAndFlush() {
	r.flushOnce.Do(func() {
		r.ledger.Finish()
		if err := r.sink.flushLedger(); err != nil {
			log.Printf("relay: flushing ledger: %v", err)
		}
	})
}

// LedgerPublicKeyHex returns the hex Ed25519 key that signs this ledger.
func (r *Relay) LedgerPublicKeyHex() string {
	return hex.EncodeToString(r.ledger.PublicKey())
}

// CACert returns the PEM-encoded ephemeral CA certificate.
func (r *Relay) CACert() []byte {
	return r.caCert
}

// CAFingerprint returns the SHA-256 fingerprint of the ephemeral CA cert.
func (r *Relay) CAFingerprint() string {
	if r.mitmCert == nil || r.mitmCert.Leaf == nil {
		return ""
	}
	h := sha256.Sum256(r.mitmCert.Leaf.Raw)
	return hex.EncodeToString(h[:])
}

// Ledger returns the underlying ledger writer.
func (r *Relay) Ledger() *Ledger {
	return r.ledger
}

// TouchActivity records that the relay is actively processing traffic.
func (r *Relay) TouchActivity() {
	r.lastActivity.Store(time.Now().Unix())
}

func (r *Relay) setCaptureMode(mode string) {
	switch mode {
	case "headers":
		r.captureConfig = CaptureConfig{Headers: true}
	case "bodies":
		r.captureConfig = CaptureConfig{Bodies: true}
	case "all":
		r.captureConfig = CaptureConfig{Headers: true, Bodies: true}
	}
}

func (r *Relay) generateCA() error {
	caKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return fmt.Errorf("generating CA key: %w", err)
	}

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			CommonName:   "BuildWarden Ephemeral CA",
			Organization: []string{"BuildWarden"},
		},
		NotBefore:             time.Now().Add(-1 * time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}

	certDER, err := x509.CreateCertificate(
		rand.Reader, template, template, &caKey.PublicKey, caKey,
	)
	if err != nil {
		return fmt.Errorf("creating CA certificate: %w", err)
	}

	r.caCert = pem.EncodeToMemory(
		&pem.Block{Type: "CERTIFICATE", Bytes: certDER},
	)
	r.caKey = pem.EncodeToMemory(
		&pem.Block{
			Type:  "RSA PRIVATE KEY",
			Bytes: x509.MarshalPKCS1PrivateKey(caKey),
		},
	)

	tlsCert, err := tls.X509KeyPair(r.caCert, r.caKey)
	if err != nil {
		return fmt.Errorf("parsing CA keypair: %w", err)
	}
	tlsCert.Leaf, _ = x509.ParseCertificate(tlsCert.Certificate[0])
	r.mitmCert = &tlsCert

	// Every leaf names this CRL, so a guest that checks revocation (Windows
	// Schannel) gets an answer. It revokes nothing and lasts as long as the CA.
	r.caCRL, err = x509.CreateRevocationList(rand.Reader, &x509.RevocationList{
		Number:     big.NewInt(1),
		ThisUpdate: template.NotBefore,
		NextUpdate: template.NotAfter,
	}, tlsCert.Leaf, caKey)
	if err != nil {
		return fmt.Errorf("creating CA CRL: %w", err)
	}
	return nil
}

// DetectSelfIP returns the first non-loopback IPv4 address of the host's
// interfaces, the relay's own address when its launcher names none.
func DetectSelfIP() (net.IP, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, fmt.Errorf("cannot enumerate interfaces: %w", err)
	}
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok {
			continue
		}
		ip := ipNet.IP.To4()
		if ip != nil && !ip.IsLoopback() {
			return ip, nil
		}
	}
	return nil, fmt.Errorf("no non-loopback IPv4 address found")
}

// ResolvConfServers returns every nameserver in resolvConf the relay can use
// upstream, in file order: all but the relay's own address, 127.0.0.1, and
// anything inside the build link, which the relay's connected route would
// send to the build environment. Docker's embedded 127.0.0.11 is kept. An
// empty result means the file names no usable server; there is no default.
func ResolvConfServers(resolvConf string, self net.IP, link netip.Prefix) []netip.Addr {
	selfAddr, _ := netip.AddrFromSlice(self)
	selfAddr = selfAddr.Unmap()
	loopback := netip.AddrFrom4([4]byte{127, 0, 0, 1})
	var out []netip.Addr
	for _, line := range strings.Split(resolvConf, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		a, err := netip.ParseAddr(fields[1])
		if err != nil {
			continue
		}
		a = a.Unmap()
		if a == loopback || (selfAddr.IsValid() && a == selfAddr) ||
			(link.IsValid() && link.Contains(a)) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// upstreamLogLine is the line the relay logs for its resolver list. It names
// only addresses and their source, never claim secrets.
func upstreamLogLine(list []netip.Addr, source string) string {
	strs := make([]string, len(list))
	for i, a := range list {
		strs[i] = a.String()
	}
	return fmt.Sprintf("relay: upstream resolvers: %s (%s)",
		strings.Join(strs, ", "), source)
}

// environmentLabel returns the header's unsigned environment label: the type
// the payload names in its own (signed) bytes, so the label can only echo the
// record. A claim declaring a different type is refused. Nil when the build
// has no environment record.
func environmentLabel(env *relaycfg.Environment) (map[string]any, error) {
	if env == nil {
		return nil, nil
	}
	if len(env.Payload) == 0 {
		return nil, fmt.Errorf("environment payload is empty")
	}
	if len(env.Payload) > maxEnvironmentBytes {
		return nil, fmt.Errorf("environment payload is %d bytes (limit %d)",
			len(env.Payload), maxEnvironmentBytes)
	}
	t, err := ledger.EnvironmentType(env.Payload)
	if err != nil {
		return nil, err
	}
	if env.Type != "" && env.Type != t {
		return nil, fmt.Errorf(
			"environment declared as %q but its payload names %q", env.Type, t)
	}
	return map[string]any{"type": t}, nil
}

// recordEnvironment writes the environment record (open + close carrying the
// payload's hash) and lands the exact hashed bytes with the collector, so the
// record can be verified from the output directory.
func (r *Relay) recordEnvironment() error {
	env := r.cfg.Environment
	if env == nil {
		return nil
	}
	var meta map[string]any
	if err := cbor.Unmarshal(env.Metadata, &meta); err != nil {
		return fmt.Errorf("invalid environment metadata CBOR: %w", err)
	}
	if err := r.sink.putEnvironment(env.Payload); err != nil {
		return fmt.Errorf("landing environment payload: %w", err)
	}

	openMeta, _ := cbor.Marshal(map[string]any{
		"type": "environment",
	})
	openSig := r.ledger.Open(schemaEnv, openMeta)

	hashBlock := r.ledger.ComputeHashBlock(env.Payload)
	r.ledger.Close(openSig, -int64(len(env.Payload)), hashBlock, schemaEnv, env.Metadata)

	log.Printf("relay: environment recorded (%d bytes)", len(env.Payload))
	return nil
}

// handleArtifacts serves the relay's guest API on the reserved host
// "artifacts": heartbeat, exit, the CA, the build script, the bootstrap
// config, and artifact uploads.
func (r *Relay) handleArtifacts(req *http.Request) (*http.Request, *http.Response) {
	switch req.URL.Path {
	case "/heartbeat":
		r.TouchActivity()
		return req, newTextResponse(req, http.StatusOK, "ok\n")
	case "/exit":
		code := 0
		if q := req.URL.Query().Get("code"); q != "" {
			_, _ = fmt.Sscanf(q, "%d", &code)
		}
		r.complete(code)
		return req, newTextResponse(req, http.StatusOK, "ok\n")
	case "/ca.pem":
		return r.handleCACertGet(req)
	case caCRLPath:
		return r.handleCACRLGet(req)
	case "/build-script":
		return r.handleBuildScript(req)
	case "/bootstrap":
		return r.handleBootstrap(req)
	default:
		if req.Method == "POST" {
			return r.handleArtifactPost(req)
		}
		return req, newTextResponse(req, http.StatusNotFound, "not found\n")
	}
}

func (r *Relay) onRequest(req *http.Request) (*http.Request, *http.Response) {
	host := strings.Split(req.Host, ":")[0]

	if host == "artifacts" {
		return r.handleArtifacts(req)
	}

	if host == "cwd" && req.Method == "GET" {
		return r.handleContextGet(req)
	}

	r.TouchActivity()

	seq := r.captureSeq.Add(1)
	baseName := captureBaseName(seq, req.Method, host, req.URL.Path)

	openMeta, _ := cbor.Marshal(map[string]any{
		"method":   req.Method,
		"url":      req.URL.String(),
		"protocol": req.Proto,
	})
	openSig := r.ledger.Open(schemaHTTPOpen, openMeta)

	reqHeaders, err := httputil.DumpRequest(req, false)
	if err != nil {
		log.Printf("error dumping request headers: %v", err)
		reqHeaders = []byte{}
	}
	hb := r.ledger.ComputeHashBlock(reqHeaders)
	headersMeta := buildHeadersMeta(req.Header)
	r.ledger.Checkpoint(
		openSig, -int64(len(reqHeaders)), hb, schemaHTTPHeaders, headersMeta,
	)

	if r.captureConfig.Headers {
		r.savePayloadBytes(reqHeaders, baseName, "request-headers")
	}

	if req.Body != nil && req.ContentLength != 0 {
		if r.captureConfig.Bodies {
			req.Body = r.newCapturingReadCloser(req.Body, baseName, "request-body")
		}
		hasher := NewStreamingHasher(r.ledger.hashes)
		req.Body = &hashingReadCloser{
			source: req.Body,
			hasher: hasher,
			onClose: func(hashBlock []byte, size int64) {
				bodyMeta, _ := cbor.Marshal(map[string]any{})
				r.ledger.Checkpoint(
					openSig, -size, hashBlock, schemaHTTPBody, bodyMeta,
				)
			},
		}
	}

	r.reqSigsMu.Lock()
	r.reqSigs[req] = openSig
	r.reqBaseNames[req] = baseName
	r.reqSigsMu.Unlock()
	return req, nil
}

func (r *Relay) onResponse(res *http.Response, req *http.Request) *http.Response {
	if res == nil {
		return res
	}

	r.reqSigsMu.Lock()
	openSig, ok := r.reqSigs[req]
	baseName := r.reqBaseNames[req]
	if ok {
		delete(r.reqSigs, req)
		delete(r.reqBaseNames, req)
	}
	r.reqSigsMu.Unlock()
	if !ok {
		log.Printf("ledger: no open signature for response to %s", req.URL)
		return res
	}

	respHeaders, err := httputil.DumpResponse(res, false)
	if err != nil {
		log.Printf("error dumping response headers: %v", err)
		respHeaders = []byte{}
	}
	hb := r.ledger.ComputeHashBlock(respHeaders)
	headersMeta := buildHeadersMeta(res.Header)
	r.ledger.Checkpoint(
		openSig, int64(len(respHeaders)), hb, schemaHTTPHeaders, headersMeta,
	)

	if r.captureConfig.Headers {
		r.savePayloadBytes(respHeaders, baseName, "response-headers")
	}

	if res.StatusCode == http.StatusNotModified ||
		res.StatusCode == http.StatusNoContent ||
		(res.StatusCode >= 100 && res.StatusCode < 200) {
		bodyMeta, _ := cbor.Marshal(map[string]any{"status": res.StatusCode})
		r.ledger.Close(openSig, 0, nil, schemaHTTPBody, bodyMeta)
		return res
	}

	res.Body = newFairReader(res.Body, res.ContentLength)

	if r.captureConfig.Bodies {
		res.Body = r.newCapturingReadCloser(res.Body, baseName, "")
	}

	res.Body = r.newLedgerBody(res.Body, openSig, res.StatusCode)

	return res
}

func (r *Relay) handleArtifactPost(req *http.Request) (*http.Request, *http.Response) {
	artifactName := strings.TrimPrefix(req.URL.Path, "/")
	if artifactName == "" {
		artifactName = "unnamed"
	}
	if !collector.IsSafeArtifactPath(artifactName) {
		return req, newTextResponse(req, http.StatusBadRequest, "invalid artifact name\n")
	}

	openMeta, _ := cbor.Marshal(map[string]any{
		"method":   "POST",
		"url":      req.URL.String(),
		"protocol": req.Proto,
	})
	openSig := r.ledger.Open(schemaHTTPOpen, openMeta)

	reqHeaders, err := httputil.DumpRequest(req, false)
	if err != nil {
		reqHeaders = []byte{}
	}
	hb := r.ledger.ComputeHashBlock(reqHeaders)
	headersMeta := buildHeadersMeta(req.Header)
	r.ledger.Checkpoint(
		openSig, -int64(len(reqHeaders)), hb, schemaHTTPHeaders, headersMeta,
	)

	// Stream the body to the collector, hashing the identical byte stream for
	// the ledger record (constant memory).
	hasher := NewStreamingHasher(r.ledger.hashes)
	limited := &limitedReader{r: req.Body, remaining: maxArtifactBytes + 1}
	hashBlock, size, err := r.sink.putArtifact(artifactName, limited, hasher)
	req.Body.Close()
	if err != nil {
		if limited.exceeded {
			return req, newTextResponse(req, http.StatusRequestEntityTooLarge,
				"artifact size limit exceeded\n")
		}
		log.Printf("artifact: error storing %s: %v", artifactName, err)
		return req, newTextResponse(req, http.StatusInternalServerError, "storage error")
	}

	artMeta, _ := cbor.Marshal(map[string]any{
		"name":    artifactName,
		"context": map[string]any{},
	})
	r.ledger.Artifact(openSig, -size, hashBlock, schemaArtifact, artMeta)

	primaryHash := hashHex(hashBlock)
	log.Printf("artifact: stored %s (%d bytes, hash:%s)", artifactName, size, primaryHash[:12])

	return req, newTextResponse(req, http.StatusOK,
		fmt.Sprintf("artifact stored: %s (%d bytes)\n", artifactName, size))
}

func (r *Relay) handleCACertGet(req *http.Request) (*http.Request, *http.Response) {
	resp := &http.Response{
		StatusCode:    http.StatusOK,
		Status:        "200 OK",
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        http.Header{"Content-Type": {"application/x-pem-file"}},
		Body:          io.NopCloser(strings.NewReader(string(r.caCert))),
		ContentLength: int64(len(r.caCert)),
	}
	return req, resp
}

// handleCACRLGet serves the CA's empty CRL. Like the CA itself it is relay
// trust material, not a build input, so it is not recorded in the ledger.
func (r *Relay) handleCACRLGet(req *http.Request) (*http.Request, *http.Response) {
	return req, newBytesResponse(req, r.caCRL, "application/pkix-crl")
}

// handleBuildScript serves the canonical build script the guest fetches from
// http://artifacts/build-script, pulled from the collector. The exact bytes
// served are recorded in the ledger, so the build instructions are part of
// the witnessed record.
func (r *Relay) handleBuildScript(req *http.Request) (*http.Request, *http.Response) {
	data, _, status, err := r.sink.fetch("/v1/build-script")
	if err != nil || status != http.StatusOK {
		return req, newTextResponse(req, http.StatusNotFound, "build script unavailable\n")
	}
	r.recordServed(req, data)
	return req, newBytesResponse(req, data, "application/octet-stream")
}

// handleBootstrap serves the build's bootstrap config (package bootstrap) at
// http://artifacts/bootstrap, pulled from the collector and recorded like the
// build script. A collector without one gives 404, which the executor reads as
// the empty config.
func (r *Relay) handleBootstrap(req *http.Request) (*http.Request, *http.Response) {
	data, _, status, err := r.sink.fetch("/v1/bootstrap")
	if err != nil || status != http.StatusOK {
		return req, newTextResponse(req, http.StatusNotFound, "no bootstrap config\n")
	}
	r.recordServed(req, data)
	return req, newBytesResponse(req, data, "application/json")
}

// handleContextGet serves the build context at http://cwd/<path>: a file's
// bytes (recorded in the ledger), or a newline listing for a directory, the
// root, or a trailing-slash path.
func (r *Relay) handleContextGet(req *http.Request) (*http.Request, *http.Response) {
	filePath := strings.TrimPrefix(req.URL.Path, "/")
	trimmed := strings.TrimSuffix(filePath, "/")
	if trimmed != "" && !collector.IsSafeContextPath(trimmed) {
		return req, newTextResponse(req, http.StatusForbidden, "forbidden\n")
	}

	data, kind, status, err := r.sink.fetch("/v1/context/" + escapePath(filePath))
	if err != nil || status != http.StatusOK {
		return req, newTextResponse(req, http.StatusNotFound,
			fmt.Sprintf("not found: %s\n", filePath))
	}
	if kind == "list" {
		return req, newBytesResponse(req, data, "text/plain")
	}
	r.recordServed(req, data)
	return req, newBytesResponse(req, data, "application/octet-stream")
}

// recordServed records a relay-served input (the build script, the bootstrap
// config or a context file) in the ledger as an inbound GET response body. The
// close carries http-body v1 metadata, {"status": 200}, like any other
// response body; the served path is already the OPEN record's url.
func (r *Relay) recordServed(req *http.Request, data []byte) {
	openMeta, _ := cbor.Marshal(map[string]any{
		"method":   "GET",
		"url":      req.URL.String(),
		"protocol": req.Proto,
	})
	openSig := r.ledger.Open(schemaHTTPOpen, openMeta)
	hashBlock := r.ledger.ComputeHashBlock(data)
	closeMeta, _ := cbor.Marshal(map[string]any{"status": http.StatusOK})
	r.ledger.Close(openSig, int64(len(data)), hashBlock, schemaHTTPBody, closeMeta)
}

func newBytesResponse(req *http.Request, data []byte, contentType string) *http.Response {
	return &http.Response{
		StatusCode:    http.StatusOK,
		Status:        "200 OK",
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        http.Header{"Content-Type": {contentType}},
		Body:          io.NopCloser(bytes.NewReader(data)),
		ContentLength: int64(len(data)),
		Request:       req,
	}
}

// --- helpers ---

type ledgerBody struct {
	source  io.ReadCloser
	openSig []byte
	status  int
	hasher  *StreamingHasher
	ledger  *Ledger
	done    bool
}

func (r *Relay) newLedgerBody(source io.ReadCloser, openSig []byte, status int) *ledgerBody {
	return &ledgerBody{
		source:  source,
		openSig: openSig,
		status:  status,
		hasher:  NewStreamingHasher(r.ledger.hashes),
		ledger:  r.ledger,
	}
}

func (lb *ledgerBody) Read(p []byte) (int, error) {
	n, err := lb.source.Read(p)
	if n > 0 {
		lb.hasher.Write(p[:n]) //nolint:errcheck
	}
	if err == io.EOF && !lb.done {
		lb.done = true
		lb.finish()
	}
	return n, err
}

func (lb *ledgerBody) Close() error {
	if !lb.done {
		lb.done = true
		buf := make([]byte, 32*1024)
		for {
			n, err := lb.source.Read(buf)
			if n > 0 {
				lb.hasher.Write(buf[:n]) //nolint:errcheck
			}
			if err != nil {
				break
			}
		}
		lb.finish()
	}
	return lb.source.Close()
}

func (lb *ledgerBody) finish() {
	hashBlock, size := lb.hasher.Finish()
	bodyMeta, _ := cbor.Marshal(map[string]any{"status": lb.status})
	lb.ledger.Close(lb.openSig, size, hashBlock, schemaHTTPBody, bodyMeta)
}

type hashingReadCloser struct {
	source  io.ReadCloser
	hasher  *StreamingHasher
	onClose func(hashBlock []byte, size int64)
	done    bool
}

func (h *hashingReadCloser) Read(p []byte) (int, error) {
	n, err := h.source.Read(p)
	if n > 0 {
		h.hasher.Write(p[:n]) //nolint:errcheck
	}
	if err == io.EOF && !h.done {
		h.done = true
		hashBlock, size := h.hasher.Finish()
		h.onClose(hashBlock, size)
	}
	return n, err
}

func (h *hashingReadCloser) Close() error {
	if !h.done {
		h.done = true
		buf := make([]byte, 32*1024)
		for {
			n, err := h.source.Read(buf)
			if n > 0 {
				h.hasher.Write(buf[:n]) //nolint:errcheck
			}
			if err != nil {
				break
			}
		}
		hashBlock, size := h.hasher.Finish()
		h.onClose(hashBlock, size)
	}
	return h.source.Close()
}

func newTextResponse(req *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode:    status,
		Status:        fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        http.Header{"Content-Type": {"text/plain"}},
		Body:          io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       req,
	}
}

func captureBaseName(seq int64, method, host, path string) string {
	slug := strings.ReplaceAll(host, ":", "-")
	p := strings.TrimPrefix(path, "/")
	p = strings.ReplaceAll(p, "/", "-")
	if len(p) > 80 {
		p = p[:80]
	}
	if p != "" {
		slug += "-" + p
	}
	return fmt.Sprintf("%03d-%s-%s", seq, method, slug)
}

func buildHeadersMeta(h http.Header) []byte {
	var headers [][]string
	for name, values := range h {
		if isStandardHeader(name) {
			continue
		}
		for _, v := range values {
			if isAuthHeader(name) {
				v = "<redacted>"
			}
			headers = append(headers, []string{name, v})
		}
	}
	if headers == nil {
		headers = [][]string{}
	}
	meta, _ := cbor.Marshal(map[string]any{"headers": headers})
	return meta
}

var standardHeaders = map[string]bool{
	"Content-Length":    true,
	"Content-Type":      true,
	"Transfer-Encoding": true,
	"Connection":        true,
	"Host":              true,
	"Accept":            true,
	"Accept-Encoding":   true,
	"Accept-Language":   true,
	"Cache-Control":     true,
	"Date":              true,
	"Server":            true,
	"User-Agent":        true,
	"Vary":              true,
	"Etag":              true,
	"Last-Modified":     true,
	"If-Modified-Since": true,
	"If-None-Match":     true,
	"Content-Encoding":  true,
	"Location":          true,
}

func isStandardHeader(name string) bool {
	return standardHeaders[http.CanonicalHeaderKey(name)]
}

var authHeaders = map[string]bool{
	"Authorization":       true,
	"Cookie":              true,
	"Set-Cookie":          true,
	"Proxy-Authorization": true,
}

func isAuthHeader(name string) bool {
	return authHeaders[http.CanonicalHeaderKey(name)]
}
