package drivers

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/buildwarden/buildwarden/internal/config"
)

// HostCall is a call of a driver's doctor or setup, as the command line gave it.
type HostCall struct {
	Config *config.Config
	Driver *Selected
	Args   TypedFlags
	// BuildLink is --build-link.
	BuildLink string
}

// request is the request of doctor and setup for a driver binary:
// {contract, vm, config_file, args, verbose}. vm carries the build link and
// [vm] dns, so that the driver's doctor reports the link and the resolvers a
// build would use.
func (h HostCall) request(command string) (map[string]any, error) {
	cfg, sd := h.Config, h.Driver
	req := WithConfig(map[string]any{"contract": sd.Bin.Contract,
		"args":    h.Args.ArgsFor(command),
		"verbose": cfg.Output.Verbose}, config.AbsFile(cfg))
	if sd.Caps().VM() {
		link, source, err := config.ResolveBuildLink(cfg, h.BuildLink)
		if err != nil {
			return nil, err
		}
		vm := map[string]any{"build_link": link.String(), "build_link_source": source,
			"dns": vmDNSStrings(cfg)}
		if source == "default" {
			vm["build_link"] = ""
		}
		req["vm"] = vm
	}
	return req, nil
}

// Doctor runs the driver's doctor after warden's own part of the report; blocked is
// whether warden's part blocks a build. It reports whether doctor fails, which it
// does when either part blocks (UX-09), and prints ok to out only when neither
// does: a blocked doctor ends with no extra line. A driver that lists no doctor
// leaves warden's part to decide.
func (h HostCall) Doctor(out io.Writer, blocked bool) (bool, error) {
	sd := h.Driver
	if sd.Bin.Desc.Lists("doctor") {
		req, err := h.request("doctor")
		if err != nil {
			return false, err
		}
		res, err := sd.Bin.Call("doctor", req, CallOptions{})
		if err != nil {
			return false, err
		}
		var driverBlocked bool
		_ = json.Unmarshal(res["blocked"], &driverBlocked)
		blocked = blocked || driverBlocked
	}
	if !blocked {
		fmt.Fprintln(out, "ok")
	}
	return blocked, nil
}

// Setup runs the driver's setup. A driver that lists none needs no host setup, and
// one that prepares images is pointed at image prepare.
func (h HostCall) Setup() error {
	sd := h.Driver
	if !sd.Bin.Desc.Lists("setup") {
		line := fmt.Sprintf("--driver %s needs no host setup", sd.Name())
		if sd.Bin.Desc.Lists("image-prepare") {
			line += "; prepare a base image with 'warden image prepare'"
		}
		fmt.Println(line)
		return nil
	}
	req, err := h.request("setup")
	if err != nil {
		return err
	}
	_, err = sd.Bin.Call("setup", req, CallOptions{})
	return err
}

// vmDNSStrings is [vm] dns as a request's vm.dns carries it: the addresses
// in order, and an empty list when none is set.
func vmDNSStrings(cfg *config.Config) []string {
	dns := []string{}
	for _, a := range cfg.VM.DNSAddrs {
		dns = append(dns, a.String())
	}
	return dns
}
