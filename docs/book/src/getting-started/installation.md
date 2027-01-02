# Installation

You need two things: `warden`, and what the driver that runs your builds needs on
the machine. The driver itself `warden` downloads on the first build that needs it,
from [BuildWarden's driver registry](#drivers-from-a-registry).

## Prerequisites

Prerequisites vary by driver:

### Container drivers (any platform)

A container build needs a container runtime. Any of the following will work:

- [Finch](https://github.com/runfinch/finch) (preferred on macOS; a build
  starts its VM when it is stopped, see
  [finch's VM](https://github.com/buildwarden/buildwarden-driver-container/blob/main/docs/guide.md#finchs-vm))
- [Podman](https://podman.io/)
- [Docker](https://docs.docker.com/get-docker/)

The driver of your runtime has its name: `finch`, `podman` or `docker`. The three
are one program under three names, developed in
[buildwarden/buildwarden-driver-container](https://github.com/buildwarden/buildwarden-driver-container).

The driver runs the runtime by its name (`finch`, `podman` or `docker`), which
it looks up on `PATH`. If yours is installed outside `PATH`, as it often is
for a CI job or a service, add its directory to `PATH`.

### QEMU driver

Requires `qemu-system-{arch}` and `qemu-img`; the driver's
[installation](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/installation.md#qemu-driver) says how to install them.
It runs on Linux and on Apple Silicon Macs: no qemu driver runs on Windows or an
Intel Mac.

### Firecracker driver

Requires an x86_64 Linux host with KVM and the `firecracker` binary; the
driver's [installation](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/installation.md) lists what else it needs.

### Hyper-V driver

Requires Windows on x86-64 with Hyper-V and its management stack enabled,
membership in Hyper-V Administrators, and the driver's network service,
`BuildWardenHyperVService`, which someone installs once from an elevated shell.
Until it is there a build stops with its instructions. The driver's guide has
[what it needs](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md#what-a-host-needs),
and [where to get the service](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/service.md#get-it).

### VZ driver

Requires macOS on Apple Silicon. The driver's
[guide](https://github.com/buildwarden/buildwarden-driver-vz/blob/main/docs/guide.md#requirements)
has the requirements.

## One-liner Install

```sh
curl -sSfL https://raw.githubusercontent.com/buildwarden/buildwarden/main/install.sh | sh -s -- v0.7.0-dev.11
```

This detects your OS and architecture, downloads the release you name, and installs
`warden` to `~/.local/bin`, or to the directory `INSTALL_DIR` names. It installs no
driver.

Until 1.0.0, name the pre-release, as here. With no version the line installs the
latest full release, v0.5.0, which this page does not describe.

## From Releases

Download the file for your machine from the page of the release,
[v0.7.0-dev.11](https://github.com/buildwarden/buildwarden/releases/tag/v0.7.0-dev.11).
GitHub's "latest release" is never a pre-release, so it does not lead there.

```sh
# macOS (Apple Silicon)
tar xzf buildwarden_*_darwin_arm64.tar.gz
mv warden /usr/local/bin/

# Linux (x86_64)
tar xzf buildwarden_*_linux_amd64.tar.gz
mv warden /usr/local/bin/
```

This is the same binary the one-liner installs. The one-liner does not run on Windows.

For Windows on x86-64, from v0.7.0-dev.11 on, a release has
`buildwarden_<version>_windows_amd64.zip`, which holds `warden.exe`. Download it with
`checksums.txt`, and compare the digest PowerShell prints with the file's line there:

```powershell
$zip = Get-Item buildwarden_*_windows_amd64.zip
(Get-FileHash $zip).Hash.ToLower()
Expand-Archive $zip -DestinationPath "$HOME\warden"
& "$HOME\warden\warden.exe" --version
```

Add that directory to your `PATH`, or call `warden.exe` by its path. There is no file
for Windows on Arm, where no driver runs.

## From Source

```sh
git clone https://github.com/buildwarden/buildwarden.git
cd buildwarden
make build
```

Requires Go 1.26+ (managed via [mise](https://mise.jdx.dev/) if present).

The build produces the following binaries in `dist/`:

| Binary | Description |
|--------|-------------|
| `dist/warden` | Host binary |
| `dist/warden-io-linux-amd64`, `dist/warden-io-linux-arm64` | Agent binary for Linux build environments |
| `dist/warden-io-darwin-arm64` | Agent binary for macOS build environments |

A driver has the agent inside it, so `warden` needs none of the agent files.

## Drivers from a Registry

A build uses an installed driver that fits it. When there is none, `warden` picks
one from BuildWarden's driver registry, says so, and downloads it once:

```
[warden] driver: qemu for vm:linux/amd64 (driver: first that fits; guest: this machine's own)
[warden] qemu is not installed: downloading it ([drivers] install = "never" turns this off)
[warden] registry: https://buildwarden.github.io/buildwarden-registry
[warden] downloading qemu 1.0.0-dev.2 for linux/amd64 from https://github.com/buildwarden/buildwarden-driver-qemu/releases/download/v1.0.0-dev.2/warden-driver-qemu-linux-amd64
[warden] installed qemu 1.0.0-dev.2: /home/ana/.local/share/warden/drivers/warden-driver-qemu
```

It checks first that the machine has what the driver needs, and afterwards that the
file is the one the registry lists. `setup` and `image prepare` do the same.
`doctor`, `clean` and every command that only looks download nothing, and neither
does any command under `sudo`.

To see the choice, or to install drivers yourself:

```sh
warden driver which          # what a build would use, or download
warden driver install qemu   # install one now
warden driver list
```

`[drivers] install = "never"` in `warden.toml`, or `WARDEN_DRIVER_INSTALL=never`,
turns the downloads off, and `WARDEN_REGISTRIES` names registries of your own in
place of BuildWarden's ([Driver registries](../guide/configuration.md#driver-registries),
[Corporate Networks](../guide/corporate-networks.md)).

## First-time VZ Setup

Its macOS build image is prepared once: the
[first-time VZ setup](https://github.com/buildwarden/buildwarden-driver-vz/blob/main/docs/guide.md#first-time-vz-setup)
in the driver's repository.

## First-time QEMU Setup

Install QEMU, then `warden driver install qemu` and `warden doctor --driver qemu`:
the driver's
[installation](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/installation.md#first-time-qemu-setup).

## First-time Firecracker Setup

Install the driver as yourself, with `warden driver install firecracker`, since
`warden` downloads nothing under `sudo`; then make its network slots with `sudo
warden setup --driver firecracker`. The driver's
[installation](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/installation.md)
has the whole of it.

## First-time Hyper-V Setup

Install the network service and prepare a Windows base image, once: the driver's
[guide](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md#what-a-host-needs).

## Upgrading: Drivers Are Downloaded

Earlier versions of `warden` carried copies of the drivers. It no longer runs them:
every driver is now a program of its own, from the driver's own repository, and
`warden` downloads the one a build needs ([above](#drivers-from-a-registry)). For
someone who configured nothing:

- The first build that needs a driver downloads it. On a machine that may not
  reach the network, install it ahead of time, or name a registry that the machine
  can reach.
- `--driver container`, and the name anywhere else, stops with an error: it is now
  three drivers ([below](#upgrading-the-container-drivers)). A
  `warden-driver-container` that an earlier install left beside `warden` is not
  used, and you can delete it, as you can a `warden-io` or `warden-relay` there: a
  release archive now holds `warden` alone, and a driver carries its own.
- On Windows the Hyper-V driver now needs its own service,
  `BuildWardenHyperVService`, installed once from an elevated shell ([Hyper-V
  driver](#hyper-v-driver)). **If you installed the old one, `WardenHyperV`, remove
  it.** Best before you upgrade, from an elevated shell: `warden hyperv service
  uninstall`. This `warden` has no such command, so afterwards, from an elevated
  shell: `sc.exe stop WardenHyperV`, then `sc.exe delete WardenHyperV`. Left in
  place it no longer starts, because the command it runs is gone.
- On Windows for Arm no driver runs a VM.
- `warden clean --driver <name>` with the new driver also cleans up what builds of
  the old copy left; for `container` that is the driver of the runtime it used.

A `warden-driver-<name>` that you put on `PATH` or beside `warden` yourself is
used as before.

## Upgrading: the Container Drivers

The driver `container` became three, `finch`, `podman` and `docker`, one for each
runtime, and `warden` no longer runs anything by that name. Wherever a driver is
named, name the runtime you have, as `--driver docker`; or name no driver and ask
for `--guest container:linux`, which uses the first of the three that is installed
and whose runtime is there, and otherwise downloads the first whose runtime is.

The old driver's settings are refused with one of the three, each with what to
write in its place:

| Old | With `finch`, `podman` or `docker` |
|---|---|
| `--runtime docker`, `WARDEN_CTR_CLI`, `[driver.container] cli`, `[runtime] cli` | `--driver docker` |
| `[driver.container] relay_image`, `[runtime] relay_image` | `[driver.docker] relay_image` |
| `[driver.container] start_finch_vm` | `[driver.finch] start_vm` |
| `[driver.container] relay_source`, `relay_shapes`, `relay_verify` | the same key in `[driver.docker]` |
| `[build.driver.container]` | `[build.driver.docker]`, or `[build]` |

`WARDEN_RELAY_IMAGE` is read as before. If your old setting was a path to a
runtime, add its directory to `PATH`; if it was a script that only set variables
for one (`DOCKER_HOST`, `CONTAINER_HOST`), set them in the environment `warden`
runs in. `nerdctl`, and a script that added `sudo` or arguments, have no
replacement.

## Upgrading: Renamed Keys

A driver's settings moved into `[driver]` and `[driver.<name>]`. An existing
`warden.toml` keeps working: five old names are read until BuildWarden 1.0,
and each one prints a warning naming its new key:

```
[warden] warning: /src/repo/warden.toml: [vm] image_min_grace is deprecated; use [driver] image_min_grace
```

Rename them when you next edit the file. `[vm] image_min_grace = "48h"` becomes:

```toml
[driver]
image_min_grace = "48h"
```

[Renamed keys](../guide/configuration.md#renamed-keys) lists them, and
the two of the old container driver that are refused. A file that sets both names
of one key is refused. A driver's keys are now case-sensitive: `[Runtime] CLI` is
refused with the spelling to write, see
[Keys are case-sensitive](../guide/configuration.md#keys-are-case-sensitive).
`[runtime] driver` is warden's own key and does not change.

## Verify Installation

```sh
warden --version
warden --help
warden driver list   # the drivers warden finds, and the file each one runs
warden driver which  # the driver a build would use here, and why
```

With nothing configured a build runs in a virtual machine of the machine's own
system. For Linux container builds add `--guest container:linux`, or put
`guest = "container:linux"` under `[runtime]` in `warden.toml`
([how warden picks a driver](../guide/drivers.md#how-warden-picks-a-driver)).

A container build uses the first of the drivers `finch`, `podman` and `docker` that is installed with its runtime, running or not; with none installed, it downloads the first whose runtime is here. Name another with `--driver`.
