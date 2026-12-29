//go:build unix

package relaysource

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/link/ethernet"
	"gvisor.dev/gvisor/pkg/tcpip/network/arp"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/buildlink"
	"github.com/buildwarden/buildwarden/driver/hostroots"
	"github.com/buildwarden/buildwarden/driver/internal/testcerts"
	"github.com/buildwarden/buildwarden/relaycfg"
)

// The published relay, which has no roots of its own, takes this host's CA
// certificates in a claim and then trusts what the host trusts: a public
// site over HTTPS. Given only an unrelated CA, or none, it refuses the same
// site, and with none HTTP still works. Public addresses, because the relay
// connects to no private one.
//
// With WARDEN_LIVE_ROOTS set, the host's certificates are those of that
// file: the ones a Windows host sends, where this relay has no binary.
func TestLiveClaimWithHostRoots(t *testing.T) {
	needLive(t)
	relay := getHostRelay(t)
	host := liveRoots(t)
	unrelated := unrelatedCA(t)
	for _, tc := range []struct {
		name  string
		req   driver.BuildRequest
		https bool // whether an HTTPS request gets an answer from the site
	}{
		{"the host's", driver.BuildRequest{UpstreamSystemCA: true, HostRoots: host}, true},
		{"an unrelated CA", driver.BuildRequest{UpstreamCACerts: unrelated}, false},
		{"none", driver.BuildRequest{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, guest := startPublished(t, relay, &tc.req, nil)
			for scheme, want := range map[string]bool{"https": tc.https, "http": true} {
				// GitHub answers HTTPS with its page, and HTTP with a
				// redirect to it; the relay's own answer to a site it does
				// not reach or trust is 502.
				status, err := guest.do(http.MethodGet, scheme+"://github.com/")
				if err != nil {
					t.Fatalf("%s: %v", scheme, err)
				}
				t.Logf("%s://github.com/ answered %d", scheme, status)
				if want != (status != http.StatusBadGateway) {
					t.Errorf("%s answered %d", scheme, status)
				}
			}
			led := s.end(t, guest)
			// The unrelated root is one no server sent the relay.
			if block, _ := pem.Decode(unrelated); bytes.Contains(led, block.Bytes) ||
				bytes.Contains(led, []byte("BuildWarden test's unrelated root")) {
				t.Error("a CA certificate of the claim is in the ledger")
			}
		})
	}
}

// The published relay refuses every kind of certificate that is malformed
// here, and takes every one that is not: hostroots.ParseRoot says before a
// build what the relay would say of its claim, no more and no less, of the
// certificates that Go does not read too.
func TestLiveRelayRefusesMalformed(t *testing.T) {
	needLive(t)
	relay := getHostRelay(t)
	for _, tc := range testcerts.All(t) {
		t.Run(tc.Name, func(t *testing.T) {
			_, malformed, _ := hostroots.ParseRoot(tc.DER)
			_, _, err := claimPublished(t, relay,
				&driver.BuildRequest{UpstreamSystemCA: true, HostRoots: &hostroots.Roots{
					// Not parsed, so that one that Go does not read is sent too.
					Sent: []hostroots.Root{{Cert: &x509.Certificate{Raw: tc.DER}}}}}, nil)
			if err != nil && !strings.Contains(err.Error(),
				"invalid claim: upstream_ca_certs[0]: ") {
				t.Fatalf("not a refusal of the certificate: %v", err)
			}
			t.Logf("here: %q; the relay: %v", malformed, err)
			if (malformed != "") != (err != nil) {
				t.Error("they do not agree")
			}
		})
	}
}

// getHostRelay is the published relay's program for this host.
func getHostRelay(t *testing.T) string {
	t.Helper()
	version, entry := hostRelay()
	return getPublished(t, version, entry, runtime.GOARCH, t.TempDir()).Files[RelayBinary].Path
}

func liveRoots(t *testing.T) *hostroots.Roots {
	t.Helper()
	file := os.Getenv("WARDEN_LIVE_ROOTS")
	if file == "" {
		r, err := hostroots.Read(t.TempDir(), hostroots.WarnUnchecked,
			hostroots.RefuseMalformed)
		if err != nil {
			t.Fatal(err)
		}
		t.Log(r.Summary())
		return r
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	r := &hostroots.Roots{}
	for {
		var block *pem.Block
		if block, data = pem.Decode(data); block == nil {
			break
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		r.Sent = append(r.Sent, hostroots.Root{Cert: cert, From: file})
	}
	t.Log(r.Summary())
	return r
}

func unrelatedCA(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), IsCA: true, BasicConstraintsValid: true,
		Subject:   pkix.Name{CommonName: "BuildWarden test's unrelated root"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

type liveSession struct {
	session *driver.Session
	out     string
	id      relaycfg.Identity
}

// end reports the build's exit and waits for the relay to complete, and
// returns the ledger that is then with the collector.
func (s *liveSession) end(t *testing.T, guest *liveGuest) []byte {
	t.Helper()
	if status, err := guest.do(http.MethodPost, "http://artifacts/exit?code=0"); err != nil ||
		status != http.StatusOK {
		t.Fatalf("exit: %d, %v", status, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.session.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	led, err := os.ReadFile(filepath.Join(s.out, "ledger"))
	if err != nil || len(led) == 0 {
		t.Fatalf("no ledger: %v", err)
	}
	return led
}

// startPublished is claimPublished for a claim that the relay takes.
func startPublished(t *testing.T, binary string, req *driver.BuildRequest,
	env *relaycfg.Environment) (*liveSession, *liveGuest) {
	t.Helper()
	s, guest, err := claimPublished(t, binary, req, env)
	if err != nil {
		t.Fatalf("the claim: %v", err)
	}
	return s, guest
}

// claimPublished runs the relay on this host, claims it as a driver does, and
// returns the session and a guest that reaches the relay, or the claim's error.
func claimPublished(t *testing.T, binary string, req *driver.BuildRequest,
	env *relaycfg.Environment) (*liveSession, *liveGuest, error) {
	t.Helper()
	side := onLoopback()
	if runtime.GOOS == "darwin" {
		side = onFrames(t)
	}
	port, err := driver.FreeLoopbackPort()
	if err != nil {
		t.Fatal(err)
	}
	token, err := driver.RandomToken()
	if err != nil {
		t.Fatal(err)
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	var log bytes.Buffer
	cmd := exec.Command(binary, append(side.args, "--claim-addr="+addr)...)
	cmd.Env = []string{"WARDEN_CLAIM_TOKEN=" + token}
	if side.relayEnd != nil {
		cmd.ExtraFiles = []*os.File{side.relayEnd}
		defer side.relayEnd.Close()
	}
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if t.Failed() {
			t.Logf("the relay's log:\n%s", &log)
		}
	})
	out := t.TempDir()
	s, err := driver.StartSession(driver.SessionConfig{OutputDir: out,
		ContextDir: req.ContextDir, BuildScript: req.Script,
		Warn: func(l string) { t.Error(l) }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	req.DNS = []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("8.8.8.8")}
	start := time.Now()
	id, err := s.ClaimRelay(context.Background(), addr, token, req, env, side.link, "")
	if err != nil {
		return nil, nil, err
	}
	t.Logf("claimed in %v", time.Since(start).Round(time.Millisecond))
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(id.CACert)) {
		t.Fatal("the relay gave no CA certificate")
	}
	return &liveSession{session: s, out: out, id: id}, &liveGuest{dial: side.dial, roots: roots}, nil
}

// buildSide is the relay's side that faces the build: how the relay is started
// on it, and how the build reaches the relay.
type buildSide struct {
	args     []string
	relayEnd *os.File            // the relay's file descriptor 3, or nil
	link     *relaycfg.BuildLink // the claim's, nil where the relay has its address
	dial     func(ctx context.Context, port uint16) (net.Conn, error)
}

// onLoopback is container mode with the loopback interface as the build's: the
// relay serves the build on ports 53, 80 and 443 of 127.0.0.1. To listen on them
// it needs root, or `sysctl net.ipv4.ip_unprivileged_port_start=0`, as a
// container has it.
func onLoopback() buildSide {
	return buildSide{args: []string{"--mode=container", "--build-if=lo"},
		dial: func(ctx context.Context, port uint16) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp",
				net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port))))
		}}
}

// onFrames is host mode, which only the relays up to macRelay have: the relay
// takes the build link's Ethernet frames from a socket, and the build has a
// network stack of its own on the other end.
func onFrames(t *testing.T) buildSide {
	t.Helper()
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, fd := range fds {
		_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_SNDBUF, 1<<20)
		_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUF, 4<<20)
	}
	unix.CloseOnExec(fds[0])
	if err := unix.SetNonblock(fds[0], true); err != nil {
		t.Fatal(err)
	}
	link := buildlink.Default()
	return buildSide{args: []string{"--mode=host", "--fd=3"},
		relayEnd: os.NewFile(uintptr(fds[1]), "relay-end"), link: link.Claim(),
		dial: newLiveStack(t, os.NewFile(uintptr(fds[0]), "guest-end"), link)}
}

// liveGuest is the build: it reaches the relay, and trusts its CA alone.
type liveGuest struct {
	dial  func(ctx context.Context, port uint16) (net.Conn, error)
	roots *x509.CertPool
}

// do is fetch for its status alone.
func (g *liveGuest) do(method, url string) (int, error) {
	status, _, err := g.fetch(method, url, nil)
	return status, err
}

// fetch makes a request as a build does, every name being the relay, and
// returns the status and the body.
func (g *liveGuest) fetch(method, url string, send []byte) (int, []byte, error) {
	client := &http.Client{Timeout: time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			TLSClientConfig:   &tls.Config{RootCAs: g.roots},
			DisableKeepAlives: true,
			// The body is what the relay sent, as its ledger records it.
			DisableCompression: true,
			DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
				_, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				n, err := strconv.ParseUint(port, 10, 16)
				if err != nil {
					return nil, err
				}
				return g.dial(ctx, uint16(n))
			},
		}}
	req, err := http.NewRequest(method, url, bytes.NewReader(send))
	if err != nil {
		return 0, nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp.StatusCode, body, err
}

// newLiveStack puts a network stack at the guest's address of the build link on
// the guest's end of the socket pair, one Ethernet frame to a datagram. It
// returns how to connect to the relay's address from it.
func newLiveStack(t *testing.T, link *os.File, on buildlink.Link) func(context.Context,
	uint16) (net.Conn, error) {
	t.Helper()
	ep := channel.New(1024, 1500, tcpip.LinkAddress([]byte{0x02, 0, 0, 0, 0, 0x02}))
	s := stack.New(stack.Options{
		NetworkProtocols: []stack.NetworkProtocolFactory{ipv4.NewProtocol,
			arp.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol},
	})
	if e := s.CreateNIC(1, ethernet.New(ep)); e != nil {
		t.Fatal(e)
	}
	pa := tcpip.ProtocolAddress{Protocol: ipv4.ProtocolNumber,
		AddressWithPrefix: tcpip.AddressWithPrefix{
			Address: tcpip.AddrFrom4(on.Guest.As4()), PrefixLen: on.Net.Bits()}}
	if e := s.AddProtocolAddress(1, pa, stack.AddressProperties{}); e != nil {
		t.Fatal(e)
	}
	relay := tcpip.AddrFrom4(on.Relay.As4())
	s.SetRouteTable([]tcpip.Route{
		{Destination: pa.AddressWithPrefix.Subnet(), NIC: 1},
		{Destination: header.IPv4EmptySubnet, Gateway: relay, NIC: 1},
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{}, 2)
	go func() {
		defer func() { done <- struct{}{} }()
		buf := make([]byte, 1<<16)
		for {
			n, err := link.Read(buf)
			if err != nil {
				return
			}
			pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{
				Payload: buffer.MakeWithData(bytes.Clone(buf[:n]))})
			ep.InjectInbound(0, pkt)
			pkt.DecRef()
		}
	}()
	go func() {
		defer func() { done <- struct{}{} }()
		for {
			pkt := ep.ReadContext(ctx)
			if pkt == nil {
				return
			}
			v := pkt.ToView()
			frame := bytes.Clone(v.AsSlice())
			v.Release()
			pkt.DecRef()
			// A full socket on macOS is an error and not a wait; TCP sends
			// the frame again.
			if _, err := link.Write(frame); err != nil && !errors.Is(err, unix.ENOBUFS) {
				return
			}
		}
	}()
	t.Cleanup(func() {
		cancel()
		_ = link.Close()
		<-done
		<-done
		s.Close()
	})
	return func(ctx context.Context, port uint16) (net.Conn, error) {
		return gonet.DialContextTCP(ctx, s, tcpip.FullAddress{NIC: 1, Addr: relay, Port: port},
			ipv4.ProtocolNumber)
	}
}
