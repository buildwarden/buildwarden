package main

import (
	"encoding/json"
	"fmt"
	"io"
)

// hostRequest is the request of doctor and setup for a driver binary:
// {contract, vm, config_file, args, verbose}. vm carries the build link and
// [vm] dns, so that the driver's doctor reports the link and the resolvers a
// build would use.
func hostRequest(cfg *Config, sd *selectedDriver, command string) (map[string]any,
	error) {
	req := withConfig(map[string]any{"contract": sd.bin.contract,
		"args":    driverFlags.argsFor(command),
		"verbose": cfg.Output.Verbose}, absConfigFile(cfg))
	if sd.caps().vm() {
		link, source, err := resolveBuildLink(cfg)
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

// doctorBinary runs a driver binary's doctor after warden's own part of the
// report; blocked is whether warden's part blocks a build. It reports
// whether doctor fails, which it does when either part blocks (UX-09), and
// prints ok to out only when neither does: a blocked doctor ends with no
// extra line. A driver that lists no doctor leaves warden's part to decide.
func doctorBinary(out io.Writer, cfg *Config, sd *selectedDriver, blocked bool) (bool,
	error) {
	if sd.bin.desc.lists("doctor") {
		req, err := hostRequest(cfg, sd, "doctor")
		if err != nil {
			return false, err
		}
		res, err := sd.bin.call("doctor", req, callOpts{})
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

// setupBinary runs a driver binary's setup. A driver that lists none needs
// no host setup, and one that prepares images is pointed at image prepare.
func setupBinary(cfg *Config, sd *selectedDriver) error {
	if !sd.bin.desc.lists("setup") {
		line := fmt.Sprintf("--driver %s needs no host setup", sd.name())
		if sd.bin.desc.lists("image-prepare") {
			line += "; prepare a base image with 'warden image prepare'"
		}
		fmt.Println(line)
		return nil
	}
	req, err := hostRequest(cfg, sd, "setup")
	if err != nil {
		return err
	}
	_, err = sd.bin.call("setup", req, callOpts{})
	return err
}

// vmDNSStrings is [vm] dns as a request's vm.dns carries it: the addresses
// in order, and an empty list when none is set.
func vmDNSStrings(cfg *Config) []string {
	dns := []string{}
	for _, a := range cfg.VM.DNSAddrs {
		dns = append(dns, a.String())
	}
	return dns
}
