// Package linuxguest is the Linux guest family's code shared by the VM drivers
// that boot cloud images (qemu, firecracker): the cloud-init NoCloud seed that
// delivers and starts warden-io, the ISO writer it is packed with, and
// cloud-image resolution and download.
package linuxguest

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/buildlink"
)

// The seed's last runcmd line, which ends the VM once warden-io has finished:
// qemu exits on a poweroff, Firecracker only on a guest reset.
const (
	PowerOff = "poweroff -f"
	Reboot   = "reboot -f"
)

// Seed is SeedFrom with the warden-io for linux/goarch that
// driver.GuestBinary finds or builds.
//
// It serves the frozen copies of the drivers in this repository and goes with
// them. It is not for a driver in its own repository, which embeds warden-io
// and calls SeedFrom.
func Seed(workDir, goarch, last string, link buildlink.Link) (string, error) {
	path, err := driver.GuestBinary("warden-io", "linux", goarch)
	if err != nil {
		return "", err
	}
	wardenIO, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("reading warden-io for the seed: %w", err)
	}
	return SeedFrom(workDir, wardenIO, last, link)
}

// SeedFrom generates a NoCloud seed directory, <workDir>/cidata, holding
// meta-data, network-config, user-data and wardenIO, the warden-io program for
// the guest. The caller packs it into a CIDATA volume. last is the final
// runcmd line (PowerOff or Reboot). The guest's address, gateway, resolver
// and initialize's --gateway come from link, the build's link to the relay.
//
// The build script is NOT embedded in cloud-init. Instead, warden-io
// initialize fetches it from the relay's context endpoint at runtime.
func SeedFrom(workDir string, wardenIO []byte, last string, link buildlink.Link) (string,
	error) {
	seedDir := filepath.Join(workDir, "cidata")
	if err := os.MkdirAll(seedDir, 0755); err != nil {
		return "", err
	}
	agent := filepath.Join(seedDir, "warden-io")
	if err := os.WriteFile(agent, wardenIO, 0755); err != nil {
		return "", fmt.Errorf("writing warden-io to seed: %w", err)
	}
	// WriteFile's mode is under the umask, which would drop execute bits.
	if err := os.Chmod(agent, 0755); err != nil {
		return "", fmt.Errorf("writing warden-io to seed: %w", err)
	}

	metaData := "instance-id: warden-build\nlocal-hostname: build\n"
	if err := os.WriteFile(
		filepath.Join(seedDir, "meta-data"),
		[]byte(metaData), 0644); err != nil {
		return "", err
	}

	// network-config (v2 format, match first ethernet device)
	if err := os.WriteFile(
		filepath.Join(seedDir, "network-config"),
		[]byte(networkConfig(link)), 0644); err != nil {
		return "", err
	}

	if err := os.WriteFile(
		filepath.Join(seedDir, "user-data"),
		[]byte(userData(last, link)), 0644); err != nil {
		return "", err
	}
	return seedDir, nil
}

// networkConfig is the v2 network-config: the first ethernet device holds the
// link's guest address, with the relay as gateway and resolver.
func networkConfig(link buildlink.Link) string {
	return `version: 2
ethernets:
  eth0:
    match:
      name: "e*"
    addresses:
      - ` + link.GuestCIDR() + `
    gateway4: ` + link.Relay.String() + `
    nameservers:
      addresses:
        - ` + link.Relay.String() + `
`
}

// userData is the cloud-config that copies warden-io off the seed and runs
// initialize, then ends the VM with last.
func userData(last string, link buildlink.Link) string {
	return `#cloud-config
runcmd:
  - mkdir -p /opt/warden /mnt/cidata
  - mount LABEL=CIDATA /mnt/cidata || mount /dev/sr0 /mnt/cidata || true
  - cp /mnt/cidata/warden-io /opt/warden/warden-io && chmod +x /opt/warden/warden-io
  - /opt/warden/warden-io initialize --gateway=` + link.Relay.String() + `
  - ` + last + `
`
}
