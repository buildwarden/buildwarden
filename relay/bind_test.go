package relay

import (
	"net"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/buildwarden/buildwarden/collector"
)

// freePorts sets the relay's guest ports to free ones for the test, each
// free for TCP and, for DNS, UDP too on every address, and restores them
// after.
func freePorts(t *testing.T) {
	t.Helper()
	old := []int{dnsPort, httpPort, httpsPort, controlPort}
	t.Cleanup(func() { dnsPort, httpPort, httpsPort, controlPort = old[0], old[1], old[2], old[3] })
	ps := make([]int, 0, 4)
	for len(ps) < 4 {
		ln, err := net.Listen("tcp", ":0")
		if err != nil {
			t.Fatal(err)
		}
		a, ok := ln.Addr().(*net.TCPAddr)
		_ = ln.Close()
		if !ok {
			t.Fatalf("a TCP listener's address is a %T", ln.Addr())
		}
		p := a.Port
		pc, err := net.ListenPacket("udp", ":"+strconv.Itoa(p))
		if err != nil {
			continue
		}
		_ = pc.Close()
		ps = append(ps, p)
	}
	dnsPort, httpPort, httpsPort, controlPort = ps[0], ps[1], ps[2], ps[3]
}

// ownListeners makes the relay open its own listeners rather than take the
// test's injected ones, at SelfIP 127.0.0.1, with BindSelfIP as given.
func ownListeners(bindSelf bool) func(*Config) {
	return func(c *Config) {
		for _, l := range []net.Listener{c.HTTPListener, c.HTTPSListener, c.ControlListener} {
			_ = l.Close()
		}
		_ = c.DNSPacketConn.Close()
		c.HTTPListener, c.HTTPSListener, c.ControlListener, c.DNSPacketConn = nil, nil, nil, nil
		c.SelfIP = net.ParseIP("127.0.0.1")
		c.BindSelfIP = bindSelf
	}
}

// serves says whether host answers on each guest port: a TCP connection
// accepted on 53, 80, 443 and 8300, and a DNS reply over UDP on 53. It waits
// up to wait for the first TCP port, since the relay binds after Start.
func serves(t *testing.T, host string, wait time.Duration) map[string]bool {
	t.Helper()
	got := map[string]bool{}
	deadline := time.Now().Add(wait)
	for _, p := range []int{dnsPort, httpPort, httpsPort, controlPort} {
		addr := net.JoinHostPort(host, strconv.Itoa(p))
		for {
			c, err := net.DialTimeout("tcp", addr, time.Second)
			if err == nil {
				_ = c.Close()
				got["tcp/"+strconv.Itoa(p)] = true
				break
			}
			if time.Now().After(deadline) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	q := new(dns.Msg)
	q.SetQuestion("artifacts.", dns.TypeA)
	cl := &dns.Client{Net: "udp", Timeout: time.Second}
	if _, _, err := cl.Exchange(q, net.JoinHostPort(host, strconv.Itoa(dnsPort))); err == nil {
		got["udp/"+strconv.Itoa(dnsPort)] = true
	}
	return got
}

// TestBindSelfIP: with BindSelfIP (vm mode) the relay serves DNS, HTTP,
// HTTPS and the control plane at SelfIP and at no other local address, so a
// relay VM answers none of them on its upstream interface (GUEST-57);
// without it (container mode) it serves them on every address.
func TestBindSelfIP(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("127.0.0.2 is a local address on Linux only without configuration")
	}
	for _, bindSelf := range []bool{true, false} {
		t.Run("BindSelfIP="+strconv.FormatBool(bindSelf), func(t *testing.T) {
			freePorts(t)
			startTestRelay(t, collector.Config{}, "", ownListeners(bindSelf))
			own := serves(t, "127.0.0.1", 5*time.Second)
			if len(own) != 5 {
				t.Fatalf("at SelfIP the relay serves %v, want all five of DNS over UDP and TCP, HTTP, HTTPS and the control plane", own)
			}
			other := serves(t, "127.0.0.2", 0)
			if bindSelf && len(other) != 0 {
				t.Fatalf("with BindSelfIP the relay serves %v at 127.0.0.2, an address other than SelfIP", other)
			}
			if !bindSelf && len(other) != 5 {
				t.Fatalf("without BindSelfIP the relay serves %v at 127.0.0.2, want every port on every address", other)
			}
		})
	}
}
