# Build Drivers

BuildWarden supports seven build drivers, three of them for containers, each providing the same hermetic build
guarantee with different isolation technologies. The driver determines what
runs your build code and how network isolation is enforced.

## Driver Selection

With no driver named, warden picks one: the first of its preference list that
can run the guest you ask for on this machine
([below](#how-warden-picks-a-driver)). Name one with the `--driver` flag,
`WARDEN_DRIVER`, or a config file entry, and it is the only one considered. A
driver that is not installed is downloaded, from [BuildWarden's
registry](#where-a-driver-comes-from) unless you named another.

**Guest:**
```sh
warden build --script build.sh                            # a VM of this machine's own system
warden build --guest windows --script build.ps1           # a Windows VM
warden build --guest container:linux --dockerfile Dockerfile  # a Linux container
```

What to build is named too, on the command line as here, or once in
`warden.toml` ([the build input](configuration.md#the-build-input)).

**Flag:**
```sh
warden build --driver qemu --script build.sh
warden build --driver vz --script build.sh
warden build --driver podman --dockerfile Dockerfile
```

**Config file** (`warden.toml`):
```toml
[runtime]
driver = "qemu"
```

Each of the three also takes one version of a driver, in full: `--driver
qemu@1.0.0`. warden then uses that version or stops; when another one is installed
it says so and changes nothing.

### How warden picks a driver

The guest comes first: `--guest`, else `WARDEN_GUEST`, else `[runtime] guest`,
else a virtual machine of this machine's own system. It is written
`[vm:|container:]<os>[/<arch>]`; with no kind it is a `vm`, and with no
architecture it is this machine's.

warden then goes through its preference list in order and uses the first
*installed* driver that fits. Only when none does it go through the list again, over the
drivers that are not installed, and takes the first that fits by what the registry
says of it, which it then downloads. So a build that an installed driver can run
reads no registry, and the driver you build with does not change because a new one
stands earlier in the list.

The built-in list is the same on every host: `vz`, `hyperv`,
`firecracker`, `qemu`, `finch`, `podman`, `docker`. A driver fits when, checked in this order:

1. it is installed, or listed in the registry, and its file is built for this
   platform;
2. it runs the guest;
3. it speaks a version of the driver contract that warden speaks;
4. every program it needs is on `PATH` and every Windows service it needs is
   registered. warden looks a service up and never starts it.

What a driver needs is what its `describe` states, and its registry entry repeats
it: nothing is downloaded that this machine cannot use.

The choice is made once, before anything is created. A failure after it, such
as a missing KVM, stops the build: warden never moves on to another driver. A
driver on the list that is there but broken (its `describe` fails, or it is
reached through a relative `PATH` entry) also stops the command rather than be
passed over. When none fits, the error gives each one's reason and says what to
install.

`warden driver which` shows the choice and the reasons without building
([warden driver which](cli.md#warden-driver-which)). Your own list replaces the
built-in one ([Configuration](configuration.md#driver-selection)).

`doctor`, `setup`, `image prepare` and `clean` use the driver a build would.
Named, they take a driver that does not fit too: `warden doctor --driver qemu`
is what says what qemu lacks. `setup` and `image prepare` download a driver that is
not installed, as `build` and `shell` do. `doctor` checks an installed one only: with
none, it says what a build would download and how to install it. `clean` with no
driver installed has no builds to clean up after, and says so.

A container is less isolated than a virtual machine, so warden uses the
container driver only when you ask for a container guest or name the driver.

For a container guest it uses the first of `finch`, `podman` and `docker` whose
driver and program are both installed, and with no driver installed it downloads
the first whose program is. It looks at what is installed, not at what
runs: with Podman installed but stopped and Docker running it picks `podman`, and
the build stops and says how to start Podman or name another.

**Coming from a release where the container driver was the default:** a build
with nothing configured now runs in a VM of the machine's own system. The old
behaviour is `--guest container:linux`, or in `warden.toml`:

```toml
[runtime]
guest = "container:linux"
```

`warden clean --driver podman` removes what container builds left in Podman.

### Where a driver comes from

A driver is a program, `warden-driver-<name>` (`warden-driver-<name>.exe` on
Windows), that is developed, tested and released in the driver's own repository.
warden runs it through the driver contract (`specs/driver-contract/v1.md`). Driver
registries list these programs. BuildWarden's registry,
`https://buildwarden.github.io/buildwarden-registry`, is the default;
`WARDEN_REGISTRIES` names others in its place
([Driver registries](configuration.md#driver-registries)).

A build, `shell`, `setup` and `image prepare` download a driver that they need and
do not find. They say so before they do, check the file against its registry entry,
and keep it: the next build uses it and reads no registry. Nothing upgrades it
unasked ([warden driver upgrade](cli.md#warden-driver-upgrade)). `[drivers] install =
"never"`, or `WARDEN_DRIVER_INSTALL=never`, turns this off, and under `sudo` warden
downloads nothing: install the driver as yourself first. `warden driver install
<name>` installs one at any time ([CLI](cli.md#warden-driver-install)).

This repository still has the source of old copies of the drivers. warden does not
run them ([Upgrading](../getting-started/installation.md#upgrading-drivers-are-downloaded)).

A name is looked up once per command, and the first match wins:

1. `PATH`, in order;
2. the folder warden installs drivers in
   ([which one](configuration.md#driver-registries));
3. the directory warden itself is installed in (symbolic links resolved).

So a file you put on `PATH` by hand runs in place of an installed driver, for every
command. A file of that
name that is a directory or cannot be executed is passed over; one reached
through a relative `PATH` entry (or an empty one, the current directory) is an
error that names the entry, and is not run. A batch file (`.bat`, `.cmd`) is
never taken for a driver.

`--driver` and `WARDEN_DRIVER` also take the path of a driver's file
(anything with a `/`, or on Windows a `\`): the file is used as given. A
config file may select a driver by name only; `[runtime] driver` holding a
path is refused, whichever file it is in.

`container` is no driver's name any more: warden refuses it wherever a driver is
named, and says to name `finch`, `podman` or `docker`.

`warden driver list` shows, for each name, the file that would run and where
it was found, and every other copy beneath it: the ones it shadows and the
ones it skips. Each build records the same in its output's `driver.json`
([Output](output.md#driverjson)). A driver binary is given
`[build] teardown_timeout` (60 s unless set) to tear a build down after it is
asked to stop; after that, or on a second Ctrl-C, warden kills it and runs its
`reap` for the build, bounded by the same wait.

To write a driver, implement the commands of the driver contract
(`specs/driver-contract/v1.md`) in a program named `warden-driver-<name>`,
and check it from a source tree with `make driver-conformance
DRIVER=<path>`, which runs the contract's suite against it, real builds
included ([CONTRIBUTING.md](https://github.com/buildwarden/buildwarden/blob/main/CONTRIBUTING.md)
lists its options). The program's `describe` states what the driver is for:

| Field | States |
|---|---|
| `spec_version` | The versions of the driver contract it speaks, `[1]` today |
| `host` | The platform its file is built for, as `linux/amd64`; a driver for several is built once for each |
| `guests` | The guests it runs there, each in full, as `vm:linux/amd64` or `container:linux/arm64`; warden picks the driver only for one of them, and the first is what a build of the driver, named, runs when you ask for none. A `vm:` guest makes it a VM driver, which takes warden's VM flags |
| `external` | Optional: the programs (`executables`) and Windows services (`services`) it needs on the host, all of them, and an `https` page (`instructions`) that says how to get them. warden picks the driver only where all of them are there, and shows the page when a driver you named lacks one |

A driver written in Go on the kit (`driver/drivercmd`) gives `Guests` and,
when it needs any, `External`; the kit fills in the other two. A driver whose
`describe` lacks one of the first three, as one built before they were added
does, is refused with an error that names its file and the field: update the
driver, or warden, so that they match.

Such a driver embeds the files its guests need, `warden-io` and any kernel or
initramfs of its own, when it is built, and hands them to the kit from there.
One built without them refuses the build and names the fix, and looks nowhere
else.

A run of the suite is by default its qualification tier: every case,
once for each guest OS among the driver's `guests`, with one
verdict line per guest (`pass`, `fail`, `not run` where the driver refused
the guest on this host, or `not selected`). A driver lists only the guests
it runs: it refuses any other `guest_os`, and reports the one it was asked
for. `DRIVER_CONFORMANCE_FLAGS=--smoke` runs the smoke tier instead, five
cases for the first listed guest, and `--guest <os>` names the guests to
run. Put the program on `PATH` and `--driver <name>` runs it;
`[driver.<name>]` in `warden.toml` holds its settings.

---

## Offering builds as a service

warden's configuration is written by whoever provides the machines builds run on.
If that is you, for an organization or as a service, then write the `warden.toml`
yourself and name it with `--config` or `WARDEN_CONFIG`, so that the one in a
repository is not read ([Configuration](configuration.md#building-a-repository-you-do-not-control)).
Choosing the drivers, installing them ahead of time from a registry of yours,
preparing images ([Preparing images](configuration.md#preparing-images)) and
setting limits are yours too. You can write a driver for your
own machines and keep it in a registry of your own; no part of warden has to know
it.

warden is not meant as one interface that passes a build through to different
CI/CD services. A project says what to build; where and how it is isolated is the
provider's to decide.

---

## Container Drivers

`--driver finch`, `--driver podman` or `--driver docker`, or a container guest:
`--guest container:linux`. Each runs builds in an unprivileged OCI container on an
isolated network of the container runtime it is named for, with the
relay as a sidecar container. The three are one program, which takes its name, and
so its runtime, from its file's name: `warden-driver-finch`, `warden-driver-podman`
or `warden-driver-docker`. They are developed in their own repository,
[buildwarden/buildwarden-driver-container](https://github.com/buildwarden/buildwarden-driver-container),
and
[their guide](https://github.com/buildwarden/buildwarden-driver-container/blob/main/docs/guide.md)
is there: their requirements, finch's VM,
concurrent builds on one runtime, and examples.
What they need is in
[Installation](../getting-started/installation.md#container-drivers-any-platform).

---

## QEMU Driver

`--driver qemu`

The QEMU driver runs builds inside a full virtual machine using QEMU's
system emulation, in the same two-VM topology as the other VM drivers: a
relay VM (the Linux VM of a [relay release](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#the-relay)) and a build VM whose sole network path passes through
it. It is developed in
[buildwarden/buildwarden-driver-qemu](https://github.com/buildwarden/buildwarden-driver-qemu) as the binary
`warden-driver-qemu`. The driver's [guide](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md)
and its [installation](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/installation.md) cover it.

### Requirements

QEMU's system emulator and `qemu-img` on an arm64 Mac, or on an x86-64 or
arm64 Linux host: the driver's
[Requirements](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#requirements).

### Installation

Installing QEMU on macOS and Linux: the driver's
[Installation](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#installation).

### Setup

The driver's guest files, which its `make build` embeds, and the relay's DNS
resolvers: the driver's [Setup](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#setup). The relay is a release
the driver downloads, chosen and sized by five keys: [The relay](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#the-relay).

### Cloud Images

The images a build can name, as `--image ubuntu:24.04`, which its first build
prepares ([a VM's image](cli.md#a-vms-image)), the names `warden image prepare` takes, and
where they are cached: the driver's [Cloud Images](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#cloud-images).

### Examples

Builds of a script, with no image and in a prepared one: the driver's
[Examples](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#examples).

### Windows guests

Preparing a Windows image and its background refresh: the driver's
[Windows guests](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#windows-guests).

---

## VZ Driver

`--driver vz` (macOS Apple Silicon only). The vz driver, `warden-driver-vz`,
runs builds in a macOS virtual machine on Apple's Virtualization.framework,
with the relay in a VM of its own, the Linux VM of a
[relay release](https://github.com/buildwarden/buildwarden-driver-vz/blob/main/docs/guide.md#the-relay) the
driver downloads, chosen and sized by five keys. It is developed in its own repository,
[buildwarden/buildwarden-driver-vz](https://github.com/buildwarden/buildwarden-driver-vz),
and
[its guide](https://github.com/buildwarden/buildwarden-driver-vz/blob/main/docs/guide.md)
is there: its requirements, building and signing it, first-time setup of the
macOS image, examples and its network architecture.

---

## Hyper-V Driver

`--driver hyperv` (Windows only)

The Hyper-V driver runs builds inside a Hyper-V virtual machine. Like QEMU it
uses a two-VM topology: an Alpine relay VM provides the network bridge, and a
Windows build VM connects only through it (Linux build guests are not yet
supported on Hyper-V; use a container guest). The relay VM reaches
upstream through an Internal NAT switch; the build VM sits on a Private build
switch with no other path.

It is developed in
[buildwarden/buildwarden-driver-hyperv](https://github.com/buildwarden/buildwarden-driver-hyperv)
as the binary `warden-driver-hyperv.exe`; its
[guide](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md)
has its setup, settings and messages. Its relay VM boots a relay
release the driver downloads, chosen and sized by five keys
([The relay](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md#the-relay)).

### Requirements

Windows with Hyper-V and its management stack enabled, membership in Hyper-V
Administrators, a prepared Windows base image, and the driver's network service,
`BuildWardenHyperVService`: the driver's [What a host
needs](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md#what-a-host-needs).
The driver's download does not hold the service, which someone installs once from an
elevated shell ([Get
it](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/service.md#get-it)).
Until then the driver does not fit, and a build of it, named, stops with these
instructions.

### Examples

```sh
warden image prepare --driver hyperv      # once
warden build --driver hyperv --guest windows --script ./win-project/build.ps1 ./win-project
```

`--keep-vms` leaves the build's VMs in place. `warden clean --driver hyperv` removes
them, and what a killed warden left behind, for every build that is no longer
running.

---

## Firecracker Driver

`--driver firecracker` (x86_64 Linux with KVM)

The Firecracker driver runs each build in a Firecracker microVM, for Linux
hosts running many builds at once, with the relay in a second one, the Linux VM
of a [relay release](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/driver.md#the-relay) the driver
downloads, chosen and sized by five keys. It is developed in
[buildwarden/buildwarden-driver-firecracker](https://github.com/buildwarden/buildwarden-driver-firecracker) as the binary
`warden-driver-firecracker`. The driver's
[guide](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/driver.md) covers its requirements, boot
assets, relay, setup (with a systemd unit that re-creates the slots at boot),
upstream DNS, images and examples, and its
[installation](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/installation.md) builds it.

### Upstream DNS

How the relay finds its upstream resolvers, and the fixes when it finds
none: the driver's [Upstream DNS](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/driver.md#upstream-dns).

### Images

Disk-image and direct-boot builds, and preparing an image: the driver's
[Images](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/driver.md#images).

---

## Upgrading to the configurable build link

The VM drivers' relay-to-build link moved from a fixed RFC 1918 `/30` to the
configurable `[vm] build_link` (default `100.127.255.252/30`; see
[Configuration](configuration.md#the-build-link-vm-build_link---build-link)).
A macOS image for vz that was prepared before the change holds the old address and
is refreshed once, in place and with no IPSW restore, with `sudo warden image
prepare --driver vz`; a build refuses it until then, naming the command, and `warden
doctor` reports its state. The driver's
[guide](https://github.com/buildwarden/buildwarden-driver-vz/blob/main/docs/guide.md)
has the details. The other drivers need nothing.

---

## Common Patterns

Regardless of which driver you use, the build environment works the same way
from the perspective of your build script.

### warden-io Commands

Inside every build environment, `warden-io` is available for interacting with
the relay:

Fetch a context file into the build environment:
```sh
warden-io fetch myfile.tar.gz -o /tmp/myfile.tar.gz
```

Post a build artifact (recorded in the ledger):
```sh
warden-io post ./dist/package.whl
```

Post with a custom name:
```sh
warden-io post ./output/binary my-tool-v1.0
```

Establish TLS trust (install relay CA):
```sh
warden-io trust
```

### Inspecting Build Output

The ledger output is identical across all drivers:
```sh
warden inspect warden-output/
```

This verifies the Ed25519 signature chain and displays all recorded network
activity, context fetches, and artifact posts — regardless of whether the
build ran in a container, a QEMU or Firecracker VM, or a macOS VZ VM.

### Choosing a Driver

| | Container | QEMU | VZ | Hyper-V | Firecracker |
|---|---|---|---|---|---|
| **Platforms** | macOS, Linux, Windows | macOS (Apple Silicon), Linux | macOS (Apple Silicon) | Windows | Linux x86_64 with KVM |
| **Isolation** | Network namespace + iptables | Topological (separate VM) | Topological (separate VM) | Topological (separate VM) | Topological (microVM, per-slot bridge) |
| **Performance** | Native speed | Near-native (HVF/KVM) | Near-native (Hypervisor.framework) | Near-native (Hyper-V) | Near-native (KVM), fast boot |
| **Build OS** | Linux (container image) | Linux or Windows | macOS | Windows or Linux | Linux |
| **Setup effort** | Minimal | Moderate (build VM assets) | Moderate (image prepare) | Moderate (host setup + image prepare) | Moderate (boot assets + root setup each boot) |
| **Best for** | Linux builds, CI/CD | Linux/Windows builds needing stronger isolation | macOS-native builds (Xcode, Swift) | Windows-native builds | Many concurrent Linux builds on one host |
