# Installation

## Prerequisites

Prerequisites vary by driver:

### Container drivers (any platform)

A container build needs a container runtime, and the driver of that name. Any of
the following will work:

- [Finch](https://github.com/runfinch/finch) (preferred on macOS; a build
  starts its VM when it is stopped, see
  [finch's VM](https://github.com/buildwarden/buildwarden-driver-container/blob/main/docs/guide.md#finchs-vm))
- [Podman](https://podman.io/)
- [Docker](https://docs.docker.com/get-docker/)

The drivers, `warden-driver-finch`, `warden-driver-podman` and
`warden-driver-docker`, are one program under three names, developed in
[buildwarden/buildwarden-driver-container](https://github.com/buildwarden/buildwarden-driver-container),
and no BuildWarden release has them. Get the one for your runtime either way:

- from a driver registry that has it, with `warden driver install podman`
  ([Drivers from a registry](#drivers-from-a-registry));
- from a clone of that repository: `make build` writes the three to its `dist/`.
  Put the one you want on `PATH`, under its own name, which is how it knows its
  runtime.

The driver runs the runtime by its name (`finch`, `podman` or `docker`), which
it looks up on `PATH`. If yours is installed outside `PATH`, as it often is
for a CI job or a service, add its directory to `PATH`.

A release still has the old copy of the container driver, from before it became
three. It is used only when named, as `--driver container`, and chooses its runtime
itself.

### QEMU driver

Requires `qemu-system-{arch}` and `qemu-img`; the driver's
[installation](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/installation.md#qemu-driver) says how to install them.
On x86-64 Linux it also requires the driver's own binary, `warden-driver-qemu`
([first-time QEMU setup](#first-time-qemu-setup)): the copy linked into warden
runs on arm64 hosts only. No qemu driver runs on x86-64 Windows or an Intel Mac.

### Firecracker driver

Requires an x86_64 Linux host with KVM and the `firecracker` binary; the
driver's [installation](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/installation.md) lists what else it needs.

### Hyper-V driver

Requires Windows with Hyper-V and its management stack enabled, and
membership in Hyper-V Administrators (or an elevated terminal). The copy of the
driver linked into warden also needs a relay boot disk, which is built from a
source tree with Git Bash and WSL; the driver from its own repository downloads
its relay ([what it needs](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md#what-a-host-needs)).

### VZ driver

Requires macOS on Apple Silicon. The vz driver, `warden-driver-vz`, is built
and signed in its own repository,
[buildwarden/buildwarden-driver-vz](https://github.com/buildwarden/buildwarden-driver-vz):
a release ships none, and `--driver vz` is not found without it. Its
[guide](https://github.com/buildwarden/buildwarden-driver-vz/blob/main/docs/guide.md#requirements)
has the requirements, the Xcode Command Line Tools among them.

## One-liner Install

```sh
curl -sSfL https://raw.githubusercontent.com/buildwarden/buildwarden/main/install.sh | sh
```

This detects your OS and architecture, downloads the latest release, and installs `warden`, the old copy of the container driver, `warden-driver-container`, and `warden-io` to `/usr/local/bin/`. Container builds (`warden build --guest container:linux`) also need the driver of your container runtime ([Container drivers](#container-drivers-any-platform)); until you have it, `--driver container` builds with the old copy. The release ships no vz driver: the vz driver is a program of its own, `warden-driver-vz`, and `--driver vz` is not found without it. For vz, build from source on the Mac and follow the [first-time VZ setup](#first-time-vz-setup).

## From Releases

Download the appropriate binary from [GitHub Releases](https://github.com/buildwarden/buildwarden/releases/latest):

```sh
# macOS (Apple Silicon)
tar xzf buildwarden_*_darwin_arm64.tar.gz
mv warden warden-driver-container warden-io /usr/local/bin/

# Linux (x86_64)
tar xzf buildwarden_*_linux_amd64.tar.gz
mv warden warden-driver-container warden-io /usr/local/bin/
```

Keep `warden-driver-container` in the same directory as `warden`: warden
looks for its drivers on `PATH`, then in the folder `warden driver install` puts
them in, then beside itself ([Drivers](../guide/drivers.md#where-a-driver-comes-from)).

These are the same binaries the one-liner installs, so the macOS archive has
no vz driver either: the vz driver is a program of its own,
`warden-driver-vz`, which only a build from source on an Apple Silicon Mac
produces, and `--driver vz` is not found without it.

## From Source

```sh
git clone https://github.com/buildwarden/buildwarden.git
cd buildwarden
make build
```

Requires Go 1.26+ (managed via [mise](https://mise.jdx.dev/) if present). On
an Apple Silicon Mac it also needs the Xcode Command Line Tools: `make build`
compiles the vz driver, `warden-driver-vz`, with cgo and signs it with the
virtualization entitlement, which a release does not. `warden` itself is
built without cgo on every host and is not signed.

The build produces the following binaries in `dist/`:

| Binary | Description |
|--------|-------------|
| `dist/warden` | Host binary |
| `dist/warden-driver-container` | The old copy of the container driver, which warden runs from beside itself when it is named (`warden-driver-container.exe` on Windows) |
| `dist/warden-driver-vz` | The frozen copy of the vz driver, which warden runs from beside itself; built on an Apple Silicon Mac only, with cgo, and codesigned with the virtualization entitlement. The driver is developed in [buildwarden/buildwarden-driver-vz](https://github.com/buildwarden/buildwarden-driver-vz), whose `warden-driver-vz`, beside `warden` or earlier on `PATH`, replaces it |
| `dist/warden-relay-linux-arm64` | Relay binary for VM/container use |
| `dist/warden-io-linux-arm64` | Agent binary for Linux build environments |
| `dist/warden-io-darwin-arm64` | Agent binary for macOS VZ builds |

## Drivers from a Registry

What a release and a source build have are old copies of the drivers, which are now
developed in their own repositories ([Drivers](../guide/drivers.md#where-a-driver-comes-from)).
Once you have a driver registry to name, `warden` installs a driver itself:

```sh
export WARDEN_REGISTRIES=https://registry.example.com/drivers
warden driver install qemu
warden driver list
```

BuildWarden has no public registry yet, so none is configured. Until then a
registry is one you keep or are given, and a driver can still be built in its
repository, as the sections below say, and put on `PATH`.

## First-time VZ Setup

The vz driver is built, and its macOS build image prepared, as its own
repository says: the
[first-time VZ setup](https://github.com/buildwarden/buildwarden-driver-vz/blob/main/docs/guide.md#first-time-vz-setup)
in [buildwarden/buildwarden-driver-vz](https://github.com/buildwarden/buildwarden-driver-vz),
whose `make build` builds `warden` beside the driver.

## First-time QEMU Setup

The QEMU driver is built, with a `warden` beside it, in
[buildwarden/buildwarden-driver-qemu](https://github.com/buildwarden/buildwarden-driver-qemu): its
[installation](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/installation.md#first-time-qemu-setup) builds the driver, one file
with its guest files inside (`make build`), and runs doctor. The copy linked into
warden is frozen.

## First-time Firecracker Setup

The Firecracker driver is built, with a `warden` beside it, in
[buildwarden/buildwarden-driver-firecracker](https://github.com/buildwarden/buildwarden-driver-firecracker): its
[installation](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/installation.md) builds the driver and its boot assets
(`make build`, `make assets`), sets up the network slots and runs doctor.
The copy linked into warden is frozen.

## First-time Hyper-V Setup

These steps are for the copy of the driver linked into warden. The driver from
[buildwarden/buildwarden-driver-hyperv](https://github.com/buildwarden/buildwarden-driver-hyperv)
needs no relay boot disk and no build switches; its
[guide](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md#what-a-host-needs) has its setup.

From a source tree, in Git Bash, then an elevated terminal for `setup`:

```sh
tools/relay-vm/hyperv/refresh-cache.sh   # relay boot disk (needs WSL)
warden setup --driver hyperv             # elevated, once: NAT and 4 build switches
warden image prepare --driver hyperv     # Windows Server base image (about 11 GB)
warden doctor --driver hyperv
```

`warden setup --driver hyperv` makes the durable network that builds run on
without elevation: an Internal NAT switch with its host IP and NAT rule, and
one Private build switch per build that can run at once, `warden-dev-0` to
`warden-dev-3` by default. Pass `--slots N` (1 to 64) for more or fewer
concurrent builds; re-running setup with a smaller number removes the
switches above it that nothing is attached to. When the default NAT prefix, `192.168.240.0/20`, is
already used on your network, pick another with `--nat-prefix` and
`--host-ip`; every build then gives its relay an address in that prefix (see
[Corporate Networks](../guide/corporate-networks.md#address-collisions-with-the-hyper-v-nat)).

Each build's relay resolves names through the IPv4 DNS servers of the host's
default-route interface, or only through `[vm] dns` when you set it. A host
whose only resolver is on the host itself is refused before any VM boots,
naming the interface and both fixes.

`warden doctor --driver hyperv` ends with a `Build network` block: the NAT it
read back (`warden-dev-nat (192.168.240.0/20, host 192.168.240.1)`), the
relay's resolvers and where they came from (`10.9.0.53 (from interface
Ethernet)`), and each build switch `free` or `in use by` the VMs on it. A
`BLOCKED` line there names its fix. An address other than the host IP on the
NAT's vNIC, `vEthernet (warden-dev-nat)`, is a warning naming the
`Remove-NetIPAddress` that clears it; setup leaves only the host IP there when
it makes the NAT.

## Upgrading an Existing VM Driver Install

The VM drivers' relay-to-build link is now configurable (`[vm] build_link`),
and the launchers that read it changed. If you set up a VM driver before this
change, replace its launcher asset once: the relay boot VHDX of the Hyper-V copy
linked into warden (`tools/relay-vm/hyperv/refresh-cache.sh`), the vz prepared
image (`sudo warden image prepare --driver vz`, in place), or the qemu and
Firecracker direct-boot initramfs (their `build-initramfs.sh`). Until you do,
a build refuses to start and names the command, and `warden doctor` reports
the asset's link-channel stamp as `missing` or `stale`. The full table is in
[Upgrading to the configurable build link](../guide/drivers.md#upgrading-to-the-configurable-build-link).

In that copy of the Hyper-V driver, the per-build relay channel changed the relay
boot disk and the durable network once more. On a host set up before it, run two
commands once: `tools/relay-vm/hyperv/refresh-cache.sh`, since a build refuses a relay boot
disk from before the change and names that command; and, elevated,
`warden setup --driver hyperv`, which makes the per-build switches and retires
the single `warden-dev` build switch of earlier setups. Until you do, durable
(non-elevated) builds refuse to start and name `warden setup`; elevated and
service builds make their own switch and need only the relay disk. The relay
initramfs of the qemu and Firecracker copies linked into warden need no
rebuild.

<!-- TRANSITIONAL(runtime-former-values): this section is removed with the
     "A path, or another runtime" subsection of guide/configuration.md, in
     the change that prepares 1.0. -->
## Upgrading: the Container Runtime Setting

The setting is the old container driver's, `--driver container`. The drivers
`finch`, `podman` and `docker` have none, and refuse it
([Upgrading: the container drivers](#upgrading-the-container-drivers)).

Earlier releases ran whatever program `--runtime`, `WARDEN_CTR_CLI` or
`[runtime] cli` named. The setting now takes `finch`, `podman` or `docker`
and nothing else, wherever it is set. If yours names one of the three or is
unset, nothing changes. Any other value is refused by the first command that
uses the container runtime (`build`, `shell`, `doctor` and `clean` with
`--driver container`), before anything
is run, and the error says where the value is set and what to change.

Two kinds of value have a replacement:

- A path to a supported runtime (`/opt/homebrew/bin/docker`), or its name in
  another form (`Docker`, `docker.exe`): write the name, `docker`, and add
  the runtime's directory to `PATH` if it is not there.
- A wrapper script that only set variables for a supported runtime
  (`DOCKER_HOST`, `DOCKER_CONTEXT`, `CONTAINER_HOST`): name the runtime and
  set those variables in the environment `warden` runs in.

`nerdctl`, and a wrapper that added `sudo` or arguments, have none.

## Upgrading: the Container Drivers

The container driver became three, `finch`, `podman` and `docker`, one for each
runtime. A build that asks for `--guest container:linux` and names no driver uses
the first of the three that is installed with its runtime, and stops, saying what
to install, when none is: [get the one for your
runtime](#container-drivers-any-platform). `--driver container` still runs the old
copy, with its settings as they were, and `warden` no longer picks it by itself.

With one of the three, the old copy's settings are refused, each with what to write
in its place:

| Old | With `finch`, `podman` or `docker` |
|---|---|
| `--runtime docker`, `WARDEN_CTR_CLI`, `[driver.container] cli`, `[runtime] cli` | `--driver docker` |
| `[driver.container] relay_image`, `[runtime] relay_image` | `[driver.docker] relay_image` |
| `[driver.container] start_finch_vm` | `[driver.finch] start_vm` |
| `[driver.container] relay_source`, `relay_shapes`, `relay_verify` | the same key in `[driver.docker]` |
| `[build.driver.container]` | `[build.driver.docker]`, or `[build]` |

`WARDEN_RELAY_IMAGE` is read as before.

## Upgrading: Driver Binaries and Renamed Keys

The old container driver is a binary of its own, `warden-driver-container`,
which warden runs from beside itself. The one-liner and the release archives
install it; if you copy `warden` by hand, copy `warden-driver-container` into
the same directory. The vz driver is one too, `warden-driver-vz`: `make build`
on an Apple Silicon Mac writes it beside `dist/warden` and signs it, and
`warden` no longer needs cgo or the virtualization entitlement itself; if you
copy a source-built `warden` elsewhere, copy `warden-driver-vz` with it. `warden driver list` shows which file each driver name
runs and where it was found, and a build records the same in its output's
[`driver.json`](../guide/output.md#driverjson).

A driver's settings moved into `[driver]` and `[driver.<name>]`. An existing
`warden.toml` keeps working: the old names are read until BuildWarden 1.0,
and each one prints a warning naming its new key:

```
[warden] warning: /src/repo/warden.toml: [runtime] cli is deprecated; use [driver.container] cli
```

Rename them when you next edit the file. `[runtime] cli = "podman"` becomes:

```toml
[driver.container]
cli = "podman"
```

[Renamed keys](../guide/configuration.md#renamed-keys) lists all seven. A file
that sets both names of one key is refused. A driver's keys are now
case-sensitive: `[Runtime] CLI` is refused with the spelling to write, see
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

A container build uses the first of the drivers `finch`, `podman` and `docker` that is installed with its runtime, running or not. Name another with `--driver`.
