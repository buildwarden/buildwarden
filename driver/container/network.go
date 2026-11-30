package container

import (
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os/exec"
	"strings"
	"time"

	"github.com/lesiw/ctrctl"

	"github.com/buildwarden/buildwarden/driver"
)

// subnet holds the addresses of a build's network: its /29, the relay's
// address in it and the build's.
type subnet struct {
	CIDR    string
	RelayIP string
	BuildIP string
}

// The runtime calls the allocation makes, as variables so that tests can put
// a fake runtime in their place.
var (
	// networkCreate creates a bridge network called name on cidr.
	networkCreate = func(cidr, name string) error {
		_, err := ctrctl.NetworkCreate(
			&ctrctl.NetworkCreateOpts{Driver: "bridge", Subnet: cidr}, name)
		return err
	}
	// networkRm removes the network called name.
	networkRm = func(name string) error {
		_, err := ctrctl.NetworkRm(nil, name)
		return err
	}
	// networkNames lists the names of every network the runtime has.
	networkNames = func() ([]string, error) {
		names, err := listNames(listNetworks...)
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(ee.Stderr)))
		}
		return names, err
	}
	// networkInspect runs network inspect of names with the format tmpl.
	networkInspect = func(tmpl string, names []string) (string, error) {
		args := append([]string{"network", "inspect", "--format", tmpl}, names...)
		return runCLI(args...)
	}
	// yieldPause waits before a build that yielded a block tries the next.
	yieldPause = time.Sleep
)

// maxYieldPause bounds the random pause after a yield, so that two builds
// that both yielded a block do not meet again on the next one in step.
const maxYieldPause = 100 * time.Millisecond

// maxReadings bounds the readings of the runtime's networks after a create,
// the first included (the design's Defaults and overrides): enough to outlast
// a removal during one, short of steady churn.
const maxReadings = 5

// cleanFix is the remedy when the address range is used up or a network
// cannot be removed: networks left by builds that are gone hold blocks.
const cleanFix = "run `warden clean` to remove leftover networks of builds that are " +
	"no longer running"

// allocateNetwork creates a bridge network called name on a free /29 of
// driver.ContainerBaseCIDR on the runtime rt and returns its addresses. A
// block yielded to another build is reported on w.
//
// The runtime refuses a subnet that overlaps an existing network, but not
// atomically: nerdctl lets concurrent creates of one subnet all succeed. The
// host lock serializes the builds of one HOME, but not those of another HOME
// or user on the same runtime, so after each create that succeeds the
// runtime's networks are read back, and a build that finds another network on
// an overlapping subnet removes its own and goes on to the next block.
//
// That needs no lock across HOMEs: if builds A and B both kept one block, A's
// listing missed B's network, so B's create returned after A's listing began,
// which was after A's create returned; B's listing, after B's create, then saw
// A's network, and B yielded. So at most one build keeps a block. Both may
// yield, which costs a block, not correctness.
func allocateNetwork(rt, name string, w io.Writer) (subnet, error) {
	unlock, err := driver.HostLock("network")
	if err != nil {
		return subnet{}, err
	}
	defer unlock()
	return scanBlocks(rt, name, w)
}

// scanBlocks is allocateNetwork under its lock: each block is tried once.
func scanBlocks(rt, name string, w io.Writer) (subnet, error) {
	for block := 0; block < 32; block++ {
		base := block * 8
		sub := subnet{
			CIDR:    fmt.Sprintf("%s.%d/29", driver.WardenBaseNet, base),
			RelayIP: fmt.Sprintf("%s.%d", driver.WardenBaseNet, base+2),
			BuildIP: fmt.Sprintf("%s.%d", driver.WardenBaseNet, base+3),
		}
		if err := networkCreate(sub.CIDR, name); err != nil {
			continue
		}
		other, err := overlapping(rt, name, sub.CIDR, w)
		if err != nil {
			err = fmt.Errorf("checking the networks after creating %s: %w", name, err)
			if rmErr := networkRm(name); rmErr != nil {
				err = fmt.Errorf("%w; removing %s: %w", err, name, rmErr)
			}
			return subnet{}, err
		}
		if other == "" {
			return sub, nil
		}
		if err := networkRm(name); err != nil {
			return subnet{}, driver.Fixable(cleanFix,
				"removing network %s, whose subnet %s %s also has: %v",
				name, sub.CIDR, other, err)
		}
		fmt.Fprintf(w, "[warden] network %s was also created by %s at the same time; "+
			"trying the next /29\n", sub.CIDR, other)
		yieldPause(rand.N(maxYieldPause))
	}
	return subnet{}, driver.Fixable(cleanFix,
		"no available /29 subnet in %s", driver.ContainerBaseCIDR)
}

// overlapping returns the first network other than name that the runtime rt
// has on a subnet overlapping cidr, or "" when there is none. Retried
// readings are reported on w.
func overlapping(rt, name, cidr string, w io.Writer) (string, error) {
	_, own, err := net.ParseCIDR(cidr)
	if err != nil {
		return "", err
	}
	nets, err := subnets(rt, w)
	if err != nil {
		return "", err
	}
	for _, n := range nets {
		if n.name == name {
			continue
		}
		for _, s := range n.subnets {
			if overlaps(own, s) {
				return n.name, nil
			}
		}
	}
	return "", nil
}

// overlaps reports whether two IPv4 prefixes overlap: one of them contains
// the other's network address.
func overlaps(a, b *net.IPNet) bool {
	return a.Contains(b.IP) || b.Contains(a.IP)
}

// network is a network the runtime has, with its IPv4 subnets.
type network struct {
	name    string
	subnets []*net.IPNet
}

// inspectTemplate is the network inspect format that prints a network's name
// and its subnets on one line, for the runtime rt: docker and finch (nerdctl's
// docker-compatible inspect) keep subnets under IPAM.Config, podman under
// Subnets.
func inspectTemplate(rt string) (string, error) {
	switch rt {
	case "docker", "finch":
		return "{{.Name}} {{range .IPAM.Config}}{{.Subnet}} {{end}}", nil
	case "podman":
		return "{{.Name}} {{range .Subnets}}{{.Subnet}} {{end}}", nil
	}
	return "", fmt.Errorf("no network listing for container runtime %q", rt)
}

// subnets returns every network the runtime rt has, with its IPv4 subnets.
//
// A network listed and then removed before the inspect (a build yielding or
// tearing down, warden clean) fails the inspect as a whole, so a reading
// whose list or inspect fails is read again, whole, after a pause, up to
// maxReadings, each retry reported on w. A failed reading's output is never
// used, not even what a failed inspect printed: telling "not found" apart
// from other failures would rest on each runtime's error text, and a misread
// one would drop a live network from the check.
func subnets(rt string, w io.Writer) ([]network, error) {
	tmpl, err := inspectTemplate(rt)
	if err != nil {
		return nil, err
	}
	for reading := 1; ; reading++ {
		out, err := readNetworks(tmpl)
		if err == nil {
			return parseSubnets(out)
		}
		if errors.Is(err, errNoNetworks) {
			return nil, err
		}
		if reading == maxReadings {
			return nil, fmt.Errorf("reading the networks failed %d times: %w",
				maxReadings, err)
		}
		fmt.Fprintf(w, "[warden] reading the runtime's networks failed (%v); "+
			"reading them again (%d of %d)\n", err, reading+1, maxReadings)
		yieldPause(rand.N(maxYieldPause))
	}
}

var errNoNetworks = errors.New("listing networks: the runtime listed none")

// readNetworks is one reading of subnets: the listing, then one inspect of
// every listed name with the template tmpl.
func readNetworks(tmpl string) (string, error) {
	names, err := networkNames()
	if err != nil {
		return "", fmt.Errorf("listing networks: %w", err)
	}
	if len(names) == 0 {
		return "", errNoNetworks
	}
	out, err := networkInspect(tmpl, names)
	if err != nil {
		return "", fmt.Errorf("inspecting networks: %w", err)
	}
	return out, nil
}

// parseSubnets reads inspectTemplate's output: a line per network, its name
// and then its subnets. IPv6 subnets are left out, since the driver allocates
// IPv4 only; a network with none (host, none) has nothing to overlap.
func parseSubnets(out string) ([]network, error) {
	var nets []network
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		n := network{name: fields[0]}
		for _, f := range fields[1:] {
			_, s, err := net.ParseCIDR(f)
			if err != nil {
				return nil, fmt.Errorf("network inspect printed %q, "+
					"not a name and its subnets: %w", line, err)
			}
			if len(s.IP) == net.IPv4len {
				n.subnets = append(n.subnets, s)
			}
		}
		nets = append(nets, n)
	}
	return nets, nil
}
