# Build Drivers

BuildWarden supports seven build drivers, three of them for containers, each providing the same hermetic build
guarantee with different isolation technologies. The driver determines what
runs your build code and how network isolation is enforced.

## Driver Selection

With no driver named, warden picks one: the first of its preference list that
can run the guest you ask for on this machine
([below](#how-warden-picks-a-driver)). Name one with the `--driver` flag,
`WARDEN_DRIVER`, or a config file entry, and it is the only one considered: a
named driver that is not found is an error that says where warden looked.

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

### How warden picks a driver

The guest comes first: `--guest`, else `WARDEN_GUEST`, else `[runtime] guest`,
else a virtual machine of this machine's own system. It is written
`[vm:|container:]<os>[/<arch>]`; with no kind it is a `vm`, and with no
architecture it is this machine's.

warden then goes through its preference list in order and uses the first
driver that fits. The built-in list is the same on every host: `vz`, `hyperv`,
`firecracker`, `qemu`, `finch`, `podman`, `docker`. A driver fits when, checked in this order:

1. it is installed, and its file is built for this platform;
2. it runs the guest;
3. it speaks a version of the driver contract that warden speaks;
4. every program it needs is on `PATH` and every Windows service it needs is
   registered. warden looks a service up and never starts it.

What a driver needs is what its `describe` states. The copies linked into
warden state none, so warden holds it for them:

| Linked copy | Hosts | Must be there |
|---|---|---|
| `hyperv` | `windows/amd64` | the service `vmms`, which Hyper-V itself registers |
| `firecracker` | `linux/amd64` | `firecracker` |
| `qemu` | `darwin/arm64`, `linux/arm64`, `windows/arm64` | `qemu-img` and `qemu-system-aarch64` |

The linked `qemu` copy boots only QEMU's Arm machine, so on an x86-64 host it is
passed over. On x86-64 Linux, install the
[QEMU driver](#qemu-driver)'s own `warden-driver-qemu`, which takes the copy's
place in the list. That file refuses a Windows host and does not support Intel
Macs, so it is no help there: use `--guest container:linux` for Linux builds.
On arm64 Windows warden still picks the linked copy, but no qemu driver is
supported on a Windows host.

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
is what says what qemu lacks.

A container is less isolated than a virtual machine, so warden uses the
container driver only when you ask for a container guest or name the driver.

For a container guest it uses the first of `finch`, `podman` and `docker` whose
driver and program are both installed. It looks at what is installed, not at what
runs: with Podman installed but stopped and Docker running it picks `podman`, and
the build stops and says how to start Podman or name another.

**Coming from a release where the container driver was the default:** a build
with nothing configured now runs in a VM of the machine's own system. The old
behaviour is `--guest container:linux`, or in `warden.toml`:

```toml
[runtime]
guest = "container:linux"
```

A release has no vz driver ([VZ Driver](#vz-driver)), so on a Mac with only a
release installed a build with nothing configured stops with the error above.
`warden clean --driver podman` removes what container builds left in Podman.

### Where a driver comes from

Two kinds of driver go by the same names today:

- **A driver** is a program, `warden-driver-<name>`, that is developed, tested and
  released in the driver's own repository. Driver registries list these, and
  `warden driver install <name>` installs them
  ([CLI](cli.md#warden-driver-install)).
- **An old copy** is what warden still ships from before the drivers had
  repositories of their own. `qemu`, `hyperv` and `firecracker` are compiled into
  `warden`; `container` and `vz` are files beside it. They are frozen and get no
  fixes. No registry lists them, and no `warden driver` command installs, upgrades
  or removes one. `container` is the old copy of what is now three drivers, `finch`,
  `podman` and `docker`, so nothing runs in its place: it is used only when you name
  it, or put it in a preference list.

An installed driver runs in place of the old copy of its name. `warden driver list`
says which of the two each name runs.

A driver's file is named `warden-driver-<name>` (`warden-driver-<name>.exe`
on Windows), and warden runs it through the driver contract
(`specs/driver-contract/v1.md`). In
this release `container` and `vz` are binaries, `warden-driver-container` and
`warden-driver-vz`, found beside warden, and `qemu`, `hyperv` and
`firecracker` are linked. A release installs `warden-driver-container`;
`warden-driver-vz` is built and signed in its own repository,
[buildwarden/buildwarden-driver-vz](https://github.com/buildwarden/buildwarden-driver-vz),
by `make build` on an Apple Silicon Mac, and no release has it
([VZ Driver](#vz-driver)). This repository's `make build` still builds and
signs a frozen copy of it; a `warden-driver-vz` from the driver's
repository, beside `warden` or earlier on `PATH`, replaces that copy. The
`firecracker` and `qemu` linked into warden are frozen: each is developed in
its own repository,
[buildwarden/buildwarden-driver-firecracker](https://github.com/buildwarden/buildwarden-driver-firecracker) and
[buildwarden/buildwarden-driver-qemu](https://github.com/buildwarden/buildwarden-driver-qemu),
as the binary `warden-driver-firecracker` or `warden-driver-qemu`, which, put
beside warden or on `PATH`, runs in its place
([Firecracker Driver](#firecracker-driver), [QEMU Driver](#qemu-driver)). The
`hyperv` driver has its own repository too,
[buildwarden/buildwarden-driver-hyperv](https://github.com/buildwarden/buildwarden-driver-hyperv),
whose `warden-driver-hyperv.exe` runs in place of the linked one the same way
([Hyper-V Driver](#hyper-v-driver)). A
name is looked up once per command, and the first match wins:

1. `PATH`, in order;
2. the folder `warden driver install` puts drivers in
   ([which one](configuration.md#driver-registries));
3. the directory warden itself is installed in (symbolic links resolved),
   where the old copies of `container` and `vz` are;
4. an old copy compiled into warden.

So a file you put on `PATH` by hand runs in place of an installed driver, and
either runs in place of an old copy, for every command. A file of that
name that is a directory or cannot be executed is passed over; one reached
through a relative `PATH` entry (or an empty one, the current directory) is an
error that names the entry, and is not run. A batch file (`.bat`, `.cmd`) is
never taken for a driver.

`--driver` and `WARDEN_DRIVER` also take the path of a driver's file
(anything with a `/`, or on Windows a `\`): the file is used as given. A
config file may select a driver by name only; `[runtime] driver` holding a
path is refused, whichever file it is in.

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
[Installation](../getting-started/installation.md#container-drivers-any-platform)
says how to get them.

`--driver container` is the old copy, which warden still ships. It keeps [its own
settings](configuration.md#settings-of-the-old-container-driver), which the three
refuse.

---

## QEMU Driver

`--driver qemu`

The QEMU driver runs builds inside a full virtual machine using QEMU's
system emulation, in the same two-VM topology as the other VM drivers: a
relay VM (the Linux VM of a [relay release](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#the-relay)) and a build VM whose sole network path passes through
it. It is developed in
[buildwarden/buildwarden-driver-qemu](https://github.com/buildwarden/buildwarden-driver-qemu) as the binary
`warden-driver-qemu`, which warden runs in place of the copy linked into it;
that copy is frozen, and runs on arm64 hosts only. The driver's [guide](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md)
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
macOS image, examples and its network architecture. The frozen copy in this
repository runs the relay as a host process and reads none of the keys.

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
as the binary `warden-driver-hyperv.exe`, which warden runs in place of the copy
linked into it; its [guide](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md)
has that driver's setup, settings and messages. Its relay VM boots a relay
release the driver downloads, chosen and sized by five keys
([The relay](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md#the-relay)),
so it needs neither a relay boot disk nor WSL. The rest of this section is the
linked copy.

### Requirements

- Windows with Hyper-V and its management stack enabled
- Membership in Hyper-V Administrators (or an elevated terminal)

### Setup

Create the durable network builds reuse (one time, from an elevated terminal):

```sh
warden setup --driver hyperv              # 4 build switches: 4 builds at once
warden setup --driver hyperv --slots 8
```

It makes one Private build switch per concurrent build (`--slots`, default 4),
the Internal NAT switch and its NAT rule. A durable build takes the lowest
switch with nothing attached; with all in use it is refused, naming the VMs on
each, `warden clean --driver hyperv` (for VMs a `--keep-vms` build or a
killed warden left) and `--slots`. Upgrading from a warden whose setup made one build switch
needs this one elevated run again: it makes the slots and retires the old
switch.

Prepare a Windows Server base image. By default warden downloads Microsoft's
current Windows Server 2025 evaluation VHDX (about 11 GB) from the Evaluation
Center link; `--source` or `[driver.hyperv] windows_image` names another URL, or a file
you already have (registered in place, not copied):

```sh
warden image prepare --driver hyperv
warden image prepare --driver hyperv --source D:\images\server2025.vhdx
```

Nothing is pinned in advance: the download comes over HTTPS (the default link
must resolve to a Microsoft host), and the resolved URL, ETag and the sha256
computed while downloading are recorded in the image manifest and in every
build's ledger. `--sha256` adds an expected-digest check. When Microsoft
publishes new media behind the link, the next refresh downloads it beside the
current base and prepares from it; `[driver.hyperv] windows_image_update = "reuse"`
keeps the current base instead. A base you supplied as a local file is never
replaced automatically.

Prepare boots the image once with no network adapter. OOBE runs, a tuning
script turns off background work builds never need (Windows Update,
telemetry, maintenance tasks, automatic activation, Defender), registers the
`warden-run` startup task, and powers off. The result is a read-only
differencing layer over Microsoft's image, which is never modified. Every
build boots a throwaway child of that layer and runs as SYSTEM, with no OOBE.
Prepare takes about three minutes; the ledger records the chain (the
evaluation image, then the prepared layer with the hashes of its inputs).

The evaluation edition is never activated (prepare has no network), so a
prepared base has the 10-day initial grace period, counted in wall time from
the prepare. Builds keep it fresh: once the base is 7 days old, the next build
starts a background re-prepare (`warden image prepare --driver hyperv` with no
source does the same by hand), and a build refuses to start with less than a
day of grace left. A re-prepare that cannot start is reported on the build's
output with its error and that command to run by hand, and the build goes on
on the current base. Both ages are set in `[driver]` (`image_refresh_after`,
`image_min_grace`), or in `[driver.hyperv]` for this driver alone; their old
names in `[vm]` are read until 1.0. Only one prepare runs at a time; superseded layers are
deleted by a later prepare once no VM uses them.

Optionally install the privileged helper service so builds run without
elevation and stand up a fresh isolated network per build:

```sh
warden hyperv service install     # run once, elevated
```

A service installed by an older warden speaks an older protocol: doctor
reports it as stale, and a non-elevated build is refused until it is
reinstalled (elevated: `warden hyperv service uninstall`, then `warden
hyperv service install`). One that is installed but stopped is reported as
stopped, with `Start-Service WardenHyperV` (elevated) as the fix. When warden
cannot read the service's state (access denied, say, in an SSH or scheduled
session), doctor says so rather than "not installed", and names `Get-Service
WardenHyperV` (elevated) to check it.

### How It Works

- The relay VM boots from a UKI boot disk with `/sbin/relay` baked in. From a
  source tree, `tools/relay-vm/hyperv/refresh-cache.sh` (Git Bash, needs WSL)
  builds it into the cache below, and rebuilds it only when the relay source
  has changed since; `--check` reports whether it is current
- Each build's relay gets its own address on the NAT, the lowest free one in
  the NAT prefix read back from the host (`--nat-prefix`, `--host-ip`), so
  builds run concurrently. Its address, prefix, gateway and a fresh claim
  token reach it on a small per-build seed ISO (`WARDENRELAY`); nothing per
  build is baked into the boot disk. The claim needs that token, and the build
  VM cannot reach the claim port
- The relay's DNS resolvers go in the claim: `[vm] dns` when set, else the
  IPv4 DNS servers of the host's default route interface, leaving out
  loopback, link-local, the host's own addresses, the NAT prefix and the build
  link. With none left the build is refused, naming the interface, with the
  fixes (an off-host DNS server, or `[vm] dns`)
- The Windows build VM joins its relay's switch and takes its address from
  the relay's DHCP lease; a guest that got none logs, in `warden-run.log` and
  on COM1, its address and origin (`WellKnown, no DHCP lease from the relay`)
- Network isolation is topological, enforced by the switch layout

### Examples

```sh
warden build --driver hyperv --guest windows --script ./win-project/build.ps1 ./win-project
```

`--image <disk>` overrides the prepared base with a disk that already carries
the `warden-run` startup task; a stock, unprepared image would wait at OOBE.

`--keep-vms` leaves the build and relay VMs, the build's ephemeral switch and
its work dir in place. `warden clean --driver hyperv` removes them, and what a
killed warden left behind, for every build that is no longer running.

### Where the image cache lives

Prepared images and the relay boot disk are cached in
`%LOCALAPPDATA%\warden\hyperv`, or in `WARDEN_HYPERV_CACHE_DIR` when set.
Hyper-V's own service opens these files, so they must be where it can see
them. When warden runs from a terminal started by a packaged (MSIX) app, such
as some desktop apps' built-in terminals, Windows can silently redirect new
files under `%LOCALAPPDATA%` into that app's private folder
(`%LOCALAPPDATA%\Packages\<app>\...`), which Hyper-V cannot see.
`warden doctor --driver hyperv` shows the cache as `REDIRECTED`, and
`warden image prepare` stops before any download with the fix: set
`WARDEN_HYPERV_CACHE_DIR` to a folder outside `AppData`, or run warden from an
ordinary terminal. The OS temp directory, where each build's work files go by
default, is not redirected.

---

## Firecracker Driver

`--driver firecracker` (x86_64 Linux with KVM)

The Firecracker driver runs each build in a Firecracker microVM, for Linux
hosts running many builds at once, with the relay in a second one, the Linux VM
of a [relay release](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/driver.md#the-relay) the driver
downloads, chosen and sized by five keys. It is developed in
[buildwarden/buildwarden-driver-firecracker](https://github.com/buildwarden/buildwarden-driver-firecracker) as the binary
`warden-driver-firecracker`, which warden runs in place of the copy linked
into it; that copy is frozen, boots a relay VM built from this repository and
reads none of the keys. The driver's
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
The link now reaches every component per build, so a launcher built before
the change, which bakes `10.0.0.x`, is replaced once. Each such asset carries
a link-channel stamp; a build refuses an asset without a current one, naming
the command, and `warden doctor` reports each stamp's state. After this one
step, changing `[vm] build_link` needs nothing on any driver.

| Driver | Replace once | With |
|---|---|---|
| qemu (direct boot only) | the direct-boot initramfs | `tools/build-vm/build-initramfs.sh` |
| firecracker | the direct-boot launcher initramfs | `tools/firecracker-vm/build-initramfs.sh` |
| hyperv (the copy linked into warden) | the relay boot VHDX (it bakes the relay binary) | `tools/relay-vm/hyperv/refresh-cache.sh` |
| vz | the prepared macOS image's `warden-boot` | `sudo warden image prepare --driver vz` (refreshes the active image in place, no IPSW restore) |

The relay initramfs of the qemu and Firecracker copies linked into warden need
nothing: the relay addresses
its build interface from the claim and replaces an old init's address. Disk
image builds on qemu and Firecracker take the link from their per-build seed,
and Windows guests from the relay's DHCP lease, and need nothing either.

The relay boot VHDX of the Hyper-V copy linked into warden is stamped once more
by the per-build relay seed: a disk stamped before it (channel 1) is refused by a build and BLOCKED in
doctor, naming `tools/relay-vm/hyperv/refresh-cache.sh`, the same one
rebuild; and an older warden refuses the new disk the same way.

On vz, `warden image prepare` refreshes only images in the cache
(`~/.cache/warden/images`), and with no source only the active image. A build
with `--image` naming another cache image whose `warden-boot` predates the
change is refused with the fix `sudo warden image prepare --driver vz <dir>`
(which refreshes that image and makes it active) or to omit `--image` and
build from the active image. A build with `--image` naming a disk outside the
cache is refused with the fix to omit `--image` and build from the cache's
prepared image.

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
| **Platforms** | macOS, Linux, Windows | macOS (Apple Silicon), Linux (x86-64 with the driver's own binary) | macOS (Apple Silicon) | Windows | Linux x86_64 with KVM |
| **Isolation** | Network namespace + iptables | Topological (separate VM) | Topological (separate VM) | Topological (separate VM) | Topological (microVM, per-slot bridge) |
| **Performance** | Native speed | Near-native (HVF/KVM) | Near-native (Hypervisor.framework) | Near-native (Hyper-V) | Near-native (KVM), fast boot |
| **Build OS** | Linux (container image) | Linux or Windows | macOS | Windows or Linux | Linux |
| **Setup effort** | Minimal | Moderate (build VM assets) | Moderate (image prepare) | Moderate (host setup + image prepare) | Moderate (boot assets + root setup each boot) |
| **Best for** | Linux builds, CI/CD | Linux/Windows builds needing stronger isolation | macOS-native builds (Xcode, Swift) | Windows-native builds | Many concurrent Linux builds on one host |
