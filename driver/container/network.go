package container

import (
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"time"

	"github.com/lesiw/ctrctl"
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
		return runCLI(append([]string{"network", "inspect", "--format", tmpl}, names...)...)
	}
	// yieldPause waits before a build that yielded a block tries the next.
	yieldPause = time.Sleep
)

// overlapping returns the first network other than name that the runtime rt
// has on a subnet overlapping cidr, or "" when there is none.
func overlapping(rt, name, cidr string) (string, error) {
	_, own, err := net.ParseCIDR(cidr)
	if err != nil {
		return "", err
	}
	nets, err := subnets(rt)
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
func subnets(rt string) ([]network, error) {
	tmpl, err := inspectTemplate(rt)
	if err != nil {
		return nil, err
	}
	names, err := networkNames()
	if err != nil {
		return nil, fmt.Errorf("listing networks: %w", err)
	}
	if len(names) == 0 {
		return nil, errors.New("listing networks: the runtime listed none")
	}
	out, err := networkInspect(tmpl, names)
	if err != nil {
		return nil, fmt.Errorf("inspecting networks: %w", err)
	}
	return parseSubnets(out)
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
				return nil, fmt.Errorf("network inspect printed %q, not a name and "+
					"its subnets: %w", line, err)
			}
			if len(s.IP) == net.IPv4len {
				n.subnets = append(n.subnets, s)
			}
		}
		nets = append(nets, n)
	}
	return nets, nil
}
