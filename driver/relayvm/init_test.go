package relayvm

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The relay VM init and its Hyper-V build script are shell, checked here as
// text: nothing runs them. Their boot paths are exercised on native hosts.

func readTool(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// code drops the comment lines, so a check reads only what the shell runs.
func code(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "#") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// seedModules are the relay seed's storage, SCSI CD-ROM and ISO 9660
// modules, dependencies first, as build.sh copies and the init loads them.
var seedModules = []string{"scsi_common", "scsi_mod", "scsi_transport_fc", "hv_storvsc",
	"cdrom", "sr_mod", "isofs"}

func TestRelayInitKeyReader(t *testing.T) {
	s := code(readTool(t, "tools/relay-vm/init"))
	// One reader for both sources, and no other loop over the command line.
	if n := strings.Count(s, "\nread_keys() {"); n != 1 {
		t.Errorf("the init defines read_keys %d times, want once", n)
	}
	for _, call := range []string{"read_keys /proc/cmdline < /proc/cmdline",
		`read_keys "the relay seed" < /tmp/warden-relay.conf`} {
		if !strings.Contains(s, call) {
			t.Errorf("the init lacks %q", call)
		}
	}
	// read_keys over the command line, and the Hyper-V refusal's scan.
	if n := strings.Count(s, "/proc/cmdline"); n != 3 {
		t.Errorf("the init reads /proc/cmdline outside read_keys and the Hyper-V "+
			"refusal (%d mentions)", n)
	}
	for _, banned := range []string{"eval ", ". /", "source ", "UPSTREAM_DNS",
		"NAT_IP=1", "NAT_IP=2", "NAT_IP=9"} {
		if strings.Contains(s, banned) {
			t.Errorf("the init contains %q", banned)
		}
	}
	if !strings.Contains(s, "set -f") {
		t.Error("the init does not turn off glob expansion of the words it reads")
	}
	// Each value is checked, and warden.dns stops the init naming the claim
	// field that replaced it.
	for _, want := range []string{
		"dhcp|static) ;;",
		`is_quad "$v" || stop "warden.nat_ip=`,
		`is_quad "$v" || stop "warden.nat_gw=`,
		"[1-9]|[12][0-9]|30) ;;",
		"*[!0-9a-f]*)",
		`[ "${#v}" -eq 64 ]`,
		`[ "$v" = 1 ] ||`,
		"no relay seed (WARDENRELAY)",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("the init lacks the check %q", want)
		}
	}
	if !regexp.MustCompile(`warden\.dns=\*\)\s*\n\s*stop "[^"]*" \\\n\s*"[^"]*upstream_dns`).
		MatchString(s) {
		t.Error("warden.dns does not stop the init naming upstream_dns")
	}
	// A static upstream needs all three values, and a failed lease stops.
	if !strings.Contains(s, "warden.net=static needs warden.nat_ip, warden.nat_prefix "+
		"and warden.nat_gw") ||
		!regexp.MustCompile(`udhcpc [^\n]*\|\|\s*stop "no DHCP lease on`).MatchString(s) {
		t.Error("the init does not stop on a partial static upstream or a failed lease")
	}
}

func TestRelayInitSeedOnlyOnHyperV(t *testing.T) {
	s := code(readTool(t, "tools/relay-vm/init"))
	block := regexp.MustCompile(`(?s)\nif \[ "\$HYPERV" = 1 \]; then\n(.*?)\nfi\n`).
		FindAllStringSubmatch(s, -1)
	seed := ""
	for _, m := range block {
		if strings.Contains(m[1], "read_seed") {
			seed = m[1]
		}
	}
	if seed == "" {
		t.Fatal("no HYPERV block reads the seed")
	}
	if n := strings.Count(s, "\n    read_seed\n"); n != 1 ||
		!strings.Contains(seed, "\n    read_seed\n") {
		t.Errorf("read_seed is called %d times, or outside the HYPERV block", n)
	}
	for _, m := range seedModules {
		if !strings.Contains(seed, m) {
			t.Errorf("the HYPERV block does not load %s before reading the seed", m)
		}
	}
	for _, want := range []string{"-lt 100", "mount -t iso9660 -o ro /dev/sr0",
		"cp /run/seed/warden-relay.conf /tmp/warden-relay.conf", "umount /run/seed"} {
		if !strings.Contains(s, want) {
			t.Errorf("read_seed lacks %q", want)
		}
	}
}

// TestRelayInitHyperVSeedAlone: on Hyper-V the seed and the command line never
// both supply a key.
func TestRelayInitHyperVSeedAlone(t *testing.T) {
	s := code(readTool(t, "tools/relay-vm/init"))
	// The seed alone supplies the keys (the design's Defaults and overrides):
	// the command line is read only in the other branch, and a warden.* word
	// on it stops the init, naming the key, before the seed is read.
	branches := regexp.MustCompile(
		`(?s)\nif \[ "\$HYPERV" = 1 \]; then\n(.*?)\nelse\n(.*?)\nfi\n`).
		FindStringSubmatch(s)
	if branches == nil || strings.Contains(branches[1], "\nfi\n") ||
		!strings.Contains(branches[1], "\n    read_seed\n") {
		t.Fatal("the seed-reading HYPERV block has no else branch")
	}
	if strings.Contains(branches[1], "read_keys /proc/cmdline") ||
		strings.TrimSpace(branches[2]) != "read_keys /proc/cmdline < /proc/cmdline" {
		t.Error("the command line's keys are read on Hyper-V, or not only off it")
	}
	refuse := regexp.MustCompile(`(?s)for kv in \$\(cat /proc/cmdline\); do\s*` +
		`case "\$kv" in warden\.\*\)\s*stop "\$\{kv%%=\*\} on the kernel command line`)
	if loc := refuse.FindStringIndex(branches[1]); loc == nil ||
		loc[0] > strings.Index(branches[1], "read_seed") {
		t.Error("a warden.* word on the Hyper-V command line does not stop the init, " +
			"naming the key, before the seed is read")
	}
}

func TestRelayInitWritesNoNetworkValue(t *testing.T) {
	s := readTool(t, "tools/relay-vm/init")
	// The udhcpc lease script writes the lease's resolvers, which the relay's
	// absent-field default reads; nothing else writes resolv.conf.
	lease := regexp.MustCompile(`(?s)<< 'DHCP'\n.*?\nDHCP\n`)
	if !lease.MatchString(s) {
		t.Fatal("no udhcpc lease script heredoc")
	}
	if strings.Contains(lease.ReplaceAllString(s, ""), "resolv.conf") {
		t.Error("the init writes resolv.conf outside the udhcpc lease script")
	}
	if m := regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`).
		FindAllString(s, -1); len(m) > 0 {
		t.Errorf("the init carries IPv4 literals %v", m)
	}
	// Console lines name keys, never the token.
	for i, l := range strings.Split(code(s), "\n") {
		if regexp.MustCompile(`\b(say|stop|echo)\b`).MatchString(l) &&
			strings.Contains(l, "CLAIM_TOKEN") {
			t.Errorf("line %d prints the token: %s", i+1, l)
		}
	}
	tok := regexp.MustCompile(`(?s)warden\.claim_token=\*\)(.*?);;`).FindStringSubmatch(s)
	if tok == nil {
		t.Fatal("no claim_token case")
	}
	if regexp.MustCompile(`stop "[^"]*\$v`).MatchString(tok[1]) {
		t.Error("the claim_token check prints the value it refuses")
	}
}

func TestRelayBuildShipsSeedModules(t *testing.T) {
	s := code(readTool(t, "tools/relay-vm/hyperv/build.sh"))
	for _, m := range []string{"drivers/scsi/scsi_common", "drivers/scsi/scsi_mod",
		"drivers/scsi/scsi_transport_fc", "drivers/scsi/hv_storvsc",
		"drivers/cdrom/cdrom", "drivers/scsi/sr_mod", "fs/isofs/isofs"} {
		if !strings.Contains(s, m+".ko.gz") {
			t.Errorf("build.sh does not copy %s.ko.gz", m)
		}
	}
	// Dependencies first, in the order the init loads them.
	last := -1
	for _, m := range seedModules {
		i := strings.Index(s, "/"+m+".ko.gz")
		if i < last {
			t.Errorf("build.sh lists %s before a module it depends on", m)
		}
		last = i
	}
}

// TestRelayInitUpstreamInput: on the upstream interface the init accepts
// established traffic and new TCP 8301 (the claim), and drops every other
// inbound flow, in that order and before the relay starts, so another
// build's relay on a shared upstream network reaches none of the relay's
// services (GUEST-57).
func TestRelayInitUpstreamInput(t *testing.T) {
	s := code(readTool(t, "tools/relay-vm/init"))
	rules := []string{
		`iptables -A INPUT -i "$NAT_IF" -m state --state ESTABLISHED,RELATED -j ACCEPT`,
		`iptables -A INPUT -i "$NAT_IF" -p tcp --dport 8301 -m state --state NEW -j ACCEPT`,
		`iptables -A INPUT -i "$NAT_IF" -j DROP`,
	}
	last := -1
	for _, r := range rules {
		i := strings.Index(s, r)
		if i < 0 {
			t.Fatalf("the init does not run %s", r)
		}
		if i < last {
			t.Errorf("the init runs %s before the rule above it", r)
		}
		last = i
	}
	if start := strings.Index(s, "/sbin/relay -mode vm"); start < last {
		t.Error("the relay starts before the upstream INPUT rules are set")
	}
	if n := strings.Count(s, `INPUT -i "$NAT_IF"`); n != len(rules) {
		t.Errorf("the init has %d INPUT rules on the upstream interface, want exactly %d", n, len(rules))
	}
}

// TestRelayInitAnnouncesUpstream: once the upstream address is set, static or
// by DHCP, the init announces it with a gratuitous ARP that nothing waits on,
// before the rules and the relay, so a host whose first lookup of the address
// failed resolves it then and not after its own backoff.
func TestRelayInitAnnouncesUpstream(t *testing.T) {
	s := code(readTool(t, "tools/relay-vm/init"))
	fn := regexp.MustCompile(`(?s)\nannounce_upstream\(\) \{\n(.*?)\n\}\n`).FindStringSubmatch(s)
	if fn == nil {
		t.Fatal("the init defines no announce_upstream")
	}
	arping := regexp.MustCompile(`(?m)^\s*arping -U -c 3 -I "\$NAT_IF" "\$addr" [^\n]*&$`).
		FindStringIndex(fn[1])
	if arping == nil {
		t.Fatal("announce_upstream does not run arping -U -c 3 on the upstream " +
			"interface for its address in the background")
	}
	// One console line says what was sent, after the arping is started.
	if i := strings.Index(fn[1], `say "announcing $addr on $NAT_IF `); i < arping[1] {
		t.Error("announce_upstream does not say it is announcing the address " +
			"after starting the arping")
	}
	// An interface with no address gets a console line and no arping.
	guard := regexp.MustCompile(`(?s)if \[ -z "\$addr" \]; then\s*say "[^"\n]+"\s*return\s*fi`).
		FindStringIndex(fn[1])
	if guard == nil || guard[1] > arping[0] {
		t.Error("announce_upstream does not say and return before the arping " +
			"when the upstream interface has no address")
	}
	if !strings.Contains(fn[1], `ip -4 addr show dev "$NAT_IF"`) {
		t.Error("announce_upstream does not read the address set on the upstream interface")
	}
	if regexp.MustCompile(`\bwait\b`).MatchString(s) {
		t.Error("the init waits on a background job")
	}
	if n := strings.Count(s, "\n    announce_upstream\n"); n != 1 {
		t.Fatalf("the init calls announce_upstream %d times, want once", n)
	}
	call := strings.Index(s, "\n    announce_upstream\n")
	for _, before := range []string{"\n        static_upstream\n", "udhcpc -i \"$NAT_IF\""} {
		if i := strings.Index(s, before); i < 0 || i > call {
			t.Errorf("the upstream address is not set (%q) before it is announced",
				strings.TrimSpace(before))
		}
	}
	for _, after := range []string{"iptables -P FORWARD DROP", "/sbin/relay -mode vm"} {
		if i := strings.Index(s, after); i < call {
			t.Errorf("%q comes before the announcement", after)
		}
	}
}
