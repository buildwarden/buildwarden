# CLI Reference

## warden build

```
warden build [directory] [flags]
```

Run an audited build with full network recording. `directory` is the build
context, the files a build may fetch (default: the working directory). All
network traffic during the build is recorded to a cryptographically signed
ledger.

What to build is always named, never found: a Containerfile, or a script and,
for a container, the image it runs in ([what to build](#what-to-build)).

`build` and `shell` share one flag set. Every driver accepts it; each driver
rejects only the flags it genuinely cannot use.

**Flags:**
- `-o, --output <dir>` — Output directory (default: `warden-output`)
- `--capture <mode>` — Capture payloads: none, headers, bodies, all
- `--no-compress` — Disable zstd compression of the ledger and CA certificate
- `--timeout <duration>` — Maximum build duration (e.g. "10m", "1h"); all drivers
- `--dockerfile <file>` — Containerfile to build, in a container guest only
- `--script <file>` — Build script to run
- `--image <image>` — What the script runs in: an image reference for a container guest, which needs one; for a VM guest, an image its driver prepares by name, such as `ubuntu:24.04`, or a disk image file (vz: or a URL); without one a VM's driver boots its own (see [a VM's image](#a-vms-image))
- `--no-auto-prepare` — Prepare no image: stop when the one the build names is not prepared on this machine (VM drivers; default: `[vm] auto_prepare`)
- `--auto-update` — Look for newer media of the build's named or default image first, and use it (VM drivers; default: `[vm] auto_update`)
- `--guest <spec>` — Guest to build in, `[vm:|container:]<os>[/<arch>]`, such as `linux`, `vm:windows` or `container:linux`; warden picks a driver that runs it (default: this machine's own system as a VM; see [the driver and the guest](#the-driver-and-the-guest))
- `--cpus <n>` — Build VM vCPUs (VM drivers; default per driver)
- `--memory <MiB>` — Build VM memory in MiB (VM drivers; default per driver)
- `--network <name>` — Pre-provisioned network to reuse (hyperv: the durable network from `warden setup`, whose build switches are `<name>-0` and up)
- `--keep-vms` — Leave VMs, disks and the work dir in place for inspection (VM drivers)
- `--tmpdir <dir>` — Directory each build's private work dir is created in (default: the OS temp dir, which honours `TMPDIR`)
- `--build-link <cidr>` — Advanced: the VM drivers' relay-to-build link, a `/30`
  (default: `[vm] build_link`, then `100.127.255.252/30`; see
  [Configuration](configuration.md#the-build-link-vm-build_link---build-link))
- `-q, --quiet` — Do not echo the guest build console (still captured to `build-output.log`)

The container drivers refuse the VM-only flags (`--cpus`, `--memory`,
`--keep-vms`, `--build-link`, `--no-auto-prepare`, `--auto-update`). A
driver's own flags, such as hyperv's `--network`, are taken only when
that driver is selected, and `--help` lists the selected driver's under
`Flags of driver "<name>":`; with another driver each is refused as `unknown
flag --network for driver "vz"`, with the fix `see 'warden build --driver vz
--help' for the flags this driver takes` (firecracker builds take a network
slot made by `warden setup`).

Defaults for `--cpus` and `--memory` come from the `[vm]` section of
`warden.toml`, and for `--network` from `[driver.hyperv] network` (old name
`[vm] network`; see [Configuration](configuration.md#driver-settings)). Per-driver VM defaults: qemu 4 CPU / 4096 MiB, vz 4 / 8192,
hyperv 4 / 4096, firecracker 4 / 4096 (the relay VM of the copy linked into
warden: 2 / 256; the driver from its own repository takes its relay VM's from
[two keys](configuration.md#the-relay-vms-size)).

With `--driver firecracker`, `--keep-vms` stops neither VM and leaves their
network slot held. The relay VM goes on running; the build VM ends with its
script, so after a finished build only its files are left, though both pids are
printed. `warden clean --driver firecracker` stops what still runs and removes
the files.

### What to build

A build's input is one of two forms:

| Form | Flags | Guests |
|---|---|---|
| A Containerfile | `--dockerfile` | containers |
| A script, with an image | `--script`, `--image` | containers and VMs; in a VM the image may be left out |

Each can also be set with a variable (`WARDEN_DOCKERFILE`, `WARDEN_SCRIPT`,
`WARDEN_IMAGE`) or in `warden.toml`, for every build or for one guest system or
driver. The highest place that sets any of the three is the whole input: nothing
of a lower one is added to it. [The build
input](configuration.md#the-build-input) has the places, their order and the
errors.

A `Dockerfile` or a `build.sh` that merely lies in the directory is not used.
With nothing named, the build stops before it makes anything:

```
[warden] ERROR: nothing names what to build in vm:linux/amd64
  To fix: name a script with --script, WARDEN_SCRIPT, or script in [build], [build.guest.linux] or [build.driver.qemu] of warden.toml; to build a Dockerfile, use --guest container:linux --dockerfile Dockerfile
```

Every build and shell prints the input it uses on stderr, after the `driver:`
line, with where it was set and which lower places are set and not used:

```
[warden] input: Dockerfile (--dockerfile; not used: WARDEN_IMAGE, [build])
[warden] input: script build.ps1 ([build.guest.windows]; not used: [build])
[warden] input: script build.sh in alpine:3.21 (--script, --image)
```

### A VM's image

A VM driver can list images that it prepares by name. The separate qemu driver's are
`alpine:3.21`, `debian:bookworm`, `ubuntu:22.04` and `ubuntu:24.04`, for Linux
guests. The first build that names one on a machine downloads and prepares it, and later
ones use that copy:

```
[warden] input: script build.sh in ubuntu:24.04 ([build.guest.linux]; not used: [build])
[warden] image: ubuntu:24.04 is not prepared on this machine; preparing it now (--no-auto-prepare turns this off)
[warden] downloading https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-arm64.img
[warden] image cached (sha256:4f1c0e9a7b2d)
[warden] image: ubuntu:24.04, prepared: /home/ana/.cache/warden/images/ubuntu_24_04.qcow2
```

```
[warden] image: ubuntu:24.04, already prepared: /home/ana/.cache/warden/images/ubuntu_24_04.qcow2
```

The driver checks the machine before the download, and the build starts after it:
`--timeout` does not count it, and Ctrl-C during it exits 130 with nothing
made. Two builds that need the same missing image download it once; the second
waits and says so.

A value that is not exactly a listed name is a file. A file that has such a
name is written with a directory, as `./ubuntu:24.04`. A value that is neither is refused with the names
it could have been:

```
[warden] ERROR: the image "ubuntu" (--image) is not specific enough
  To fix: name ubuntu:22.04 or ubuntu:24.04
```

The copies of the drivers that ship with `warden`, and a separate driver that lists no names, take a
file only: prepare it with `warden image prepare` and name the file it
prints.

`--no-auto-prepare` and `--auto-update` do not go together, and each replaces its
key, `=false` too; [Preparing images](configuration.md#preparing-images) has the
keys and what they are for.

### The driver and the guest

With no driver named, warden runs the first driver of its preference list that
is installed here, runs the guest you ask for and finds what it needs on this
machine ([how warden picks a driver](drivers.md#how-warden-picks-a-driver)). A
line on stderr, after the `config:` line, says which driver and guest a build
or a shell uses and where each came from:

```
[warden] driver: vz for vm:darwin/arm64 (driver: first that fits; guest: this machine's own)
[warden] driver: qemu for vm:windows/amd64 (driver: --driver; guest: --guest)
```

The driver's source is `--driver`, `WARDEN_DRIVER`, `[runtime] driver` or
`first that fits`; the guest's is `--guest`, `WARDEN_GUEST`, `[runtime]
guest`, `this machine's own` or `the driver's first`. With `--verbose`, a line
for each driver passed over comes first: `passed over firecracker: firecracker
is not on PATH`.

In a guest spec, a missing kind is `vm` and a missing architecture is this
machine's. A Linux container is always asked for: `--guest container:linux`.

When no driver fits, the command exits 1 before anything is made and gives each
driver's reason. The fix names what to install on this machine for that guest,
where warden knows it. A reason that starts with `the copy linked into warden`
is about that copy alone; the driver's own `warden-driver-<name>` may run on
other hosts:

```
ERROR: no driver fits vm:darwin/arm64 (this machine's own):
  vz: not installed
  hyperv: the copy linked into warden runs on windows/amd64, not darwin/arm64
  firecracker: the copy linked into warden runs on linux/amd64, not darwin/arm64
  qemu: runs vm:linux/arm64, vm:windows/arm64, not vm:darwin/arm64
  container: runs container:linux/arm64, not vm:darwin/arm64
To fix: install what one of them lacks, ask for another guest with --guest, or name a driver with --driver; a container build is --guest container:linux
```

On an x86-64 Linux host without Firecracker the last lines are:

```
  firecracker: firecracker is not on PATH
  qemu: the copy linked into warden runs on darwin/arm64, linux/arm64, windows/arm64, not linux/amd64
  container: runs container:linux/amd64, not vm:linux/amd64
To fix: install firecracker, or warden-driver-qemu (https://github.com/buildwarden/buildwarden-driver-qemu), ask for another guest with --guest, or name a driver with --driver; a container build is --guest container:linux
```

A driver you name is the only one considered. Its guest, when you ask for
none, is the first it runs. A build or a shell of a named driver that does not
fit exits 1 with the reason.

`--guest-os` is now `--guest`: a line that gives `--guest-os` is refused, with
the new spelling in the fix.

Every build stages its working files (overlay disks, seeds, the container
driver's `/.warden` tree and relay image context) in its own fresh directory,
`warden-<driver>-XXXXXXXX`, created like `mktemp -d` under `--tmpdir` (or
`[build] tmpdir`). Nothing is written into the build context, so concurrent
builds of the same directory do not interfere. With a VM-backed container
runtime (finch, Docker Desktop, podman machine) the directory must be one the
runtime's VM shares; the macOS temp dir is shared by all three.

**Exit status:**

| Exit code | Meaning |
|-----------|---------|
| `0` | The build succeeded |
| the build's own code | The build script exited non-zero (`warden: build FAILED (exit code N)`) |
| `124` | `--timeout` expired |
| `130` | Interrupted (Ctrl-C) |
| `1` | Any other failure. A known cause (missing root or Administrator, unprepared image, absent tool, bad flag) is printed with `To fix: <what to do>`; only an unexplained failure carries the issue link |

`warden shell` exits with the shell's own exit status, `130` when
interrupted (Ctrl-C), and `1` when the shell could not be attached or for any
other failure. `--timeout` does not limit a shell.

**Example:**
```sh
# A VM of this machine's own system, with the first driver that fits
warden build --script ./my-project/build.sh -o ./audit-results ./my-project

# A Linux container, from a Dockerfile
warden build --guest container:linux --dockerfile ./my-project/Dockerfile ./my-project

# A Linux container, from a script and the image it runs in
warden build --guest container:linux --script build.sh --image alpine:3.21

# QEMU driver with a cloud image, which the first build prepares
warden build --driver qemu --script build.sh --image ubuntu:24.04 ./my-project

# The same with a disk image file of your own
warden build --driver qemu --script build.sh --image ./my-image.qcow2 ./my-project

# VZ driver with a macOS build script
warden build --driver vz --script build.sh ./my-project

# Windows build in a sized VM
warden build --driver qemu --guest windows --script ./win-project/build.ps1 --cpus 8 --memory 16384 ./win-project
```

## warden shell

```
warden shell [directory] [flags]
```

Open an interactive shell in the audited build environment. Useful for
debugging network behavior or exploring what a build fetches. Same flags as
`build` (minus `-q/--quiet`), and the same input: the shell opens in the
environment of the build that input names. The driver is picked as a build's is, and only
the container drivers have a shell today: with another one the command stops and
names the line that works.

```sh
warden shell --guest container:linux --dockerfile ./my-project/Dockerfile ./my-project
# Now inside the isolated environment — try curl, apt-get, etc.
# All traffic is recorded to the ledger.
```

## warden inspect

```
warden inspect <path> [flags]
```

Verify and display a build ledger.

**Arguments:**
- `path` — Ledger file or output directory (auto-finds `ledger.zst` or `ledger`)

**Flags:**
- `--json` — Output as JSON
- `--verbosity <n>` — Detail level: 0=compact, 1=tree, 2=full
- `--extract <dir>` — Extract captured payloads to a directory
- `--verify-disks` — Re-hash each VM disk layer the environment record names
  (reads every byte of every base image). An image that was updated since is
  reported as changed: the build ran in the earlier one

Inspect also decodes the build environment record and checks
`environment.json` against it; a mismatch fails verification. For VM builds it
lists the disk layers with their hashes and provenance (downloaded and pinned,
prepared by warden, or local).

```sh
warden inspect warden-output --json | jq '.summary'
warden inspect warden-output --json | jq '.environment'
warden inspect --verify-disks warden-output
```

## warden image

Prepare and list build-guest base images for the VM drivers.

### warden image prepare

```
warden image prepare [source] [flags]
```

Acquire, verify and ready a base image for a VM driver. One verb covers every
driver; it replaces the old `image restore`, `image fetch`, and vz-only
`image prepare`. The driver is the one you name, else the one a build would use; `--os`
defaults per driver (vz: macos, qemu and firecracker: linux, hyperv: windows). `[source]` (or
`--source`) is a local path or URL.

A build prepares the image it names by itself ([a VM's image](#a-vms-image)); run
this when a machine is set up to have builds download no image.

| Driver / OS | Source | Behavior |
|---|---|---|
| `vz` / macos | IPSW URL, a local `.ipsw` file, or a prepared image directory in `~/.cache/warden/images` (or its `disk.img`). No source: the active image | Run under `sudo`. With no source, refreshes the active image (the one builds use without `--image`) in place, with no IPSW download, and warns when a newer macOS is available; with no image prepared yet, restores the latest supported IPSW. An IPSW whose image is already prepared, and a prepared image directory, are refreshed in place; another IPSW is restored. A local `.ipsw` is read in place and kept; a downloaded IPSW is deleted from the cache once its image is prepared. The result becomes the active image. `--update` moves to the latest supported IPSW |
| `qemu` / linux | cloud image ref (`alpine:3.21`, `ubuntu:24.04`, `debian:bookworm`) or qcow2 | Downloads and verifies the cloud image |
| `firecracker` / linux | cloud image ref (default `ubuntu:24.04`), or a local qcow2 or raw image | Downloads the cloud image if needed (as qemu does), checks it with `qemu-img info` (a backing file, an external data file or another format is refused), and converts it once to the raw image builds copy, in `~/.cache/warden/firecracker/images` |
| `qemu` / windows | Windows install ISO (required the first time) | Unattended install ending in `sysprep /generalize` (skipped if already installed unless `--force`), then prepares the layer builds boot from. With no source, re-prepares |
| `hyperv` / windows | Windows Server evaluation VHDX: URL, or a local file registered in place (default: `[driver.hyperv] windows_image`, else Microsoft's current Server 2025 evaluation download) | Fetches or registers the base, then prepares the layer builds boot from. With no source it is the refresh: re-checks a downloaded base for new media and re-prepares |

**Flags:**
- `--os <os>` — Guest OS: macos, linux or windows (default per driver)
- `--source <path|url>` — Image source (same as `[source]`)
- `--sha256 <hash>` — Expected SHA256 of the image; verified (the digest of what
  was used is always recorded)
- `--force` — Re-acquire even if a valid cached copy exists
- `--name <n>` — Registry name of the image (hyperv; default windows-server-2025)
- `--edition <e>` — Windows edition / install.wim image name (qemu windows)
- `--virtio <v>` — virtio-win driver ISO path or URL (qemu windows)
- `--arch <a>` — Guest arch: arm64 or amd64 (default host arch)
- `--keep-vms` — Leave the prepare VM and its disk for inspection (hyperv)
- `--update` — Move to the newest supported OS release: restore it, or refresh
  its image in place when it is already prepared, and make it active (vz only;
  takes no source; refused on other drivers)

```sh
sudo warden image prepare --driver vz
sudo warden image prepare --driver vz --update
sudo warden image prepare --driver vz ~/Downloads/UniversalMac_27.2_26B123_Restore.ipsw
sudo warden image prepare --driver vz ~/.cache/warden/images/macos-90a1b1f94f64b00a
warden image prepare --driver qemu ubuntu:24.04
warden image prepare --driver firecracker ubuntu:24.04
warden image prepare --driver qemu --os windows --source Win11_Arm64.iso
warden image prepare --driver hyperv --source https://.../server2025.vhd
```

### warden image list

```
warden image list
```

List prepared base images for every driver. Every prepared vz image is
listed, the active one (used by builds without `--image`) first and marked
`active`, the others `older`, each with the IPSW it was restored from when
that was recorded.

```sh
warden image list
# vz      macos    /Users/me/.cache/warden/images/macos-a139c218a2010753  active  UniversalMac_27.2_26B123_Restore.ipsw
# vz      macos    /Users/me/.cache/warden/images/macos-90a1b1f94f64b00a  older   UniversalMac_27.0.1_26A100_Restore.ipsw
# qemu    linux    /Users/me/.cache/warden/images/alpine.qcow2
# firecracker linux /home/me/.cache/warden/firecracker/images/ubuntu_24_04-1a2b3c4d5e6f.raw
# hyperv  windows  base     C:\...\server2025.vhdx (pinned)
# hyperv  windows  prepared windows-server-2025-20261020T193301Z.vhdx, 2.0d old,
#                           evaluation grace ends 2026-10-30 19:33Z (8.0d left)
```

### warden image verify

```
warden image verify [--driver <driver>]
```

Re-hash, in full, every base-image file a VM driver has recorded in its layer
cache: the hashes builds write into the ledger's environment record. Fetch and
prepare record each image's hash and provenance once; builds reuse it while the
file's size and modification time are unchanged. `verify` reads every byte
instead, re-records a changed file as local (its download/prepare provenance no
longer applies), drops missing files, and exits 1 if anything drifted. Without
`--driver` it checks every VM driver's cache on this host.

```sh
warden image verify --driver hyperv
# hyperv  ok       C:\...\images\windows-server-2025.vhd
```

## warden doctor

```
warden doctor [--driver <name>] [--build-link <cidr>]
```

Read-only preflight for the selected driver: the one you name, else the one a
build would use ([the driver and the guest](#the-driver-and-the-guest)); with
no flag for the guest here, `WARDEN_GUEST` or `[runtime] guest` asks for
another one. A driver you name is checked whether or not it fits, which is how
you learn what it lacks. The report's first line says
which config file was read and how it was chosen, the same `config:` line
the other commands print on stderr
([Configuration](configuration.md#the-config-file)). It then checks a container runtime
(container), `qemu-system-*` + `qemu-img`, `/dev/kvm` where the host has it and
the relay's keys (qemu; the copy linked into warden checks its relay VM's boot
assets in place of the last two), Apple
Silicon macOS and a `warden-driver-vz` built with cgo and signed with the
virtualization entitlement, and the relay's keys (vz; the frozen copy reads
none; where there is no `warden-driver-vz`, as in
a release, the driver is not found), or the hypervisor and
management stack and the privilege tier this process holds (hyperv; the driver
from its own repository also checks the relay's keys). For
firecracker it checks `/dev/kvm`, the `firecracker` binary (v1.17.0 or later),
the boot assets (the relay VM's too for the copy linked into warden; the driver
from its own repository checks the relay's keys instead), the disk-image tools (`qemu-img`, `genisoimage`; a warning
only), the network slots owned by this user and their sysctls, firewalld, an
off-host upstream resolver, reflink support on the cache filesystem (a warning)
and VMMs left on a slot with no warden (a warning). Run as root (`sudo warden
doctor --driver firecracker`) it also checks the `warden_fc` bridge table, that
each `WARDEN-FC` jump is first in its chain, and the FORWARD policy, and counts
the slots, `/dev/kvm` access (kvm group membership) and leftover VMMs of the
user who ran sudo, skipping the reflink probe so nothing is written into that
user's cache.

With `finch`, `podman` or `docker`, a setting of the old container driver fails
doctor with the error a build would get
([Configuration](configuration.md#settings-of-the-old-container-driver)), and so
does a relay image that is not shaped like an image reference
([Configuration](configuration.md#relay-image)). Doctor is also the
runtime's health check: it prints `container runtime: <name>` and asks that
runtime for its engine's version (`docker version --format '{{.Server.Version}}'`, `podman version --format '{{.Server.Version}}'`, or `finch version` on Linux) and waits up to 10
seconds. A runtime that is not on `PATH`, or whose engine is down or does
not answer in that time, fails doctor with the fix to install or start it.

finch on macOS and Windows is checked with `finch vm status` instead, the
state of its VM, and doctor never starts the VM. A stopped VM with
`[driver.finch] start_vm` true (the default) is the one a build
would start, so doctor reports it on a line under `container runtime:
finch`, naming the setting and `finch vm start`, and is not blocked: it
prints `ok` and exits 0. With `start_vm = false` a stopped VM fails
doctor, as it would fail the build; a VM that does not exist
(`Nonexistent`), or a state finch does not give, fails it either way
([finch's VM](https://github.com/buildwarden/buildwarden-driver-container/blob/main/docs/guide.md#finchs-vm), in the driver's guide).

With upstream CA paths configured (`WARDEN_UPSTREAM_CA_CERTS`, else `[relay]
upstream_ca_certs`), every driver's doctor reads them as a build would and
prints the same lines in its report: each block or file that is skipped, with
its reason, and each path's count of certificates to send. A CA path a build
would refuse (it does not exist, cannot be read, gives no certificate, or gives
a malformed one where `[relay] malformed_ca_certs` is `"refuse"`, the default) is
`upstream CA: BLOCKED` and fails doctor
([Configuration](configuration.md#upstream-ca-paths)).

Every driver's doctor also reads the host's own CA certificates, which each
build sends to its relay, and prints how many are sent, from where, and how
many were left out (`host CA certificates: 142 to send (...); 4 left out`),
or that `system_ca_bundle = false` leaves them all out. On Windows this may
download Windows' list of roots, as the first build would. A host that has
none to read is `host CA certificates: BLOCKED` and fails doctor, and so is a
Windows without a list to check its roots against where `[relay]
system_ca_unchecked = "stop"`, or a value of that key that is neither `"warn"`
nor `"stop"`. A malformed certificate that would be sent is `BLOCKED` too,
unless `[relay] malformed_ca_certs` is `"skip"` or `"allow"`
([Configuration](configuration.md#the-hosts-ca-certificates)).

Every VM driver's doctor also prints its build link and where it came from
(`build link 100.127.255.252/30 (default)`, the config file's name such as
`warden.toml`, or `--build-link`), whether a host interface overlaps it (an address inside the
link is BLOCKED, since every build would refuse it; a host network that only
contains it is a warning), and the state of each launcher asset's
link-channel stamp: `current`, or `missing`/`stale` with the one-time rebuild
(the qemu and Firecracker direct-boot initramfs, the vz prepared image, and the
relay boot VHDX of the hyperv copy linked into warden). A missing or stale stamp
on that VHDX or the vz prepared image is BLOCKED and fails doctor, since every build
of that driver uses the asset; on the direct-boot initramfs, which only direct
boot uses, it is reported only. The hyperv driver from its own repository has no
such asset and prints no stamp. `--build-link` checks a value before you configure it;
the container drivers refuse it.

With `[vm] upstream_allow` set, every VM driver's doctor also prints the
private addresses builds may reach through the relay, and stops with the error
a build would get when an entry cannot be used. It does not check that the
driver's relay takes the setting: only the VM drivers from their own
repositories have a relay that does, and a build that sets it with a bundled
copy stops
([Configuration](configuration.md#private-addresses-a-build-may-reach-vm-upstream_allow)).

With `[relay] trailing_download_timeout_seconds` set, every driver's doctor
also prints how long the relay waits, when a build completes, for downloads
still running. It does not check that the driver's relay takes the setting:
only the drivers from their own repositories run one that does by default,
and with a relay that does not, a build that sets it stops
([Configuration](configuration.md#downloads-still-running-when-a-build-completes-relay-trailing_download_timeout_seconds)).

Every VM driver's doctor also prints the relay's upstream resolvers and their
source (`[vm] dns`, or the host source it read them from), or the refusal a
build would get, which is BLOCKED and fails doctor. The hyperv doctor adds a
`Build network` block: the NAT's name, prefix and host IP as read back from
the host (or the NAT a build would make), a NAT prefix that overlaps the build
link (BLOCKED, naming that NAT, or the default prefix when the host has none
yet), any other address on the NAT's vNIC (a warning naming the
`Remove-NetIPAddress` that removes it; two in the NAT prefix leave the host IP
ambiguous, which is BLOCKED), and for the durable strategy each slot switch, `free` or `in
use by` the VMs attached to it, or a missing-slots line naming `warden setup
--driver hyperv`.

Exits non-zero when a required capability is unmet, so it works as a CI or agent gate.
Replaces the old `warden hyperv doctor`.

## warden setup

```
warden setup [--driver <name>] [flags]
```

Idempotent host preparation. Hyper-V and Firecracker need it. With no
`--driver` it prepares for the driver a build would use, and says which on
stderr.

- `--driver hyperv` creates the durable network builds reuse: `--slots`
  Private build switches (default 4) named `<network>-0` to `<network>-<N-1>`
  (`--network`, default `warden-dev`), one per concurrent build, plus an
  Internal NAT switch, host IP and NAT rule for relay egress. Slot switches
  above `--slots` with nothing attached are removed, and the single
  `<network>` Private switch of earlier setups is retired when nothing is
  attached to it; either refuses, naming the VMs, while one is in use. Re-run
  it after upgrading from a warden whose setup made that single switch:
  durable builds refuse to start until the slots exist. Run once from an
  elevated terminal; afterwards builds run without elevation.
- `--driver firecracker` (as root, with `sudo`) creates `--slots` network slots
  owned by the user who ran sudo: per slot a bridge and three TAPs with their
  sysctls, plus the `warden_fc` bridge table and the `WARDEN-FC` iptables and
  ip6tables chains, and `net.ipv4.ip_forward=1` last. It refuses, printing the
  fix, when the filter FORWARD policy is ACCEPT, firewalld is running, or an
  nftables forward chain drops by default, and while any slot is in use (a VM
  has its TAPs open, or a build holds it), since the reload would leave that
  slot unfiltered. The slots are runtime state: run it
  after every boot (the [drivers guide](drivers.md#firecracker-driver) has a
  systemd unit). Afterwards builds need only `/dev/kvm`.

Other drivers print that no host setup is needed. Replaces the old
`warden hyperv setup`.

**Flags:**
- `--network <name>` — Durable network name, the prefix of its build switches `<name>-0` to `<name>-<N-1>` and of its NAT `<name>-nat` (default: `[driver.hyperv] network`, then `warden-dev`)
- `--nat-prefix <cidr>` — NAT CIDR for relay egress (default 192.168.240.0/20).
  Every build reads the NAT back from the host and gives its relay its own
  address in this prefix, so a non-default value takes effect on every build.
  Refused, before anything changes, when it overlaps the build link (`[vm]
  build_link`, or the default `100.127.255.252/30`); setup has no
  `--build-link` of its own, and a build refuses an overlapping NAT too.
  Durable builds use only the NAT `<network>-nat`, so setup refuses, naming it
  and how to remove it, when another NAT already owns this prefix, and when
  `<network>-nat` exists on another prefix
- `--host-ip <ip>` — Host gateway IP on the NAT switch (default 192.168.240.1),
  the relay's upstream gateway on every build. When setup makes the NAT, the
  host IP is the only IPv4 address left on its vNIC, `vEthernet
  (<network>-nat)`: an address an earlier setup left there (on the old
  prefix, after that NAT was removed) is removed, and no other interface is
  touched
- `--slots <n>` — hyperv: build switches to create, 1 to 64 (default 4), the
  number of durable builds that can run at once; firecracker: network slots
  to create, 1 to 256 (default 16). Refused for other drivers

## warden hyperv service

```
warden hyperv service install|uninstall|run
```

Manage the privileged Hyper-V helper service (a LocalSystem Windows service
that performs only host network standup on behalf of non-elevated builds, over
a named pipe ACL'd to Administrators and Hyper-V Administrators). With it
installed, `warden build --driver hyperv` runs entirely without elevation and
stands up a fresh isolated network per build. VM lifecycle always runs
in-process; only network standup is delegated.

A service installed by a warden that speaks another protocol version is
stale: `warden doctor --driver hyperv` reports it, and a non-elevated build
is refused, naming the reinstall (`uninstall`, then `install`, elevated). A
stale service is never treated as absent, so the build does not fall back
to the durable network.

A service that is installed but not running (stopped, say) is reported as
such, not as not installed, with the fix: from an elevated shell, `Start-Service
WardenHyperV` (or `sc start WardenHyperV`); one that runs but whose pipe does
not answer, `Restart-Service WardenHyperV`. Doctor's blocked remedies then name
starting it rather than installing it. When the service manager will not give
this process the service's state, a failed read is never reported as not
installed: doctor says the state could not be read and why (`installed, but
its state could not be read` when access is denied, since the service manager
found the name), and names checking it from an elevated shell with
`Get-Service WardenHyperV`, starting it if it is stopped.

- `install` — Install and start the service (run once, elevated)
- `uninstall` — Stop and remove the service (elevated)
- `run` — Run the helper (invoked by the SCM; or in a console to smoke-test)

## warden clean

```
warden clean [--driver <name>] [--cache]
```

Remove orphaned containers, networks and per-build images left by interrupted
or crashed builds. Only removes resources not associated with a currently
running warden process, and nothing a later build would reuse: prepared and
downloaded VM images, the Hyper-V relay boot disk (of the driver copy linked
into warden) and the support images stay.

It cleans up after one driver: the one you name, else the one a build would
use, which it names on stderr. Container builds are cleaned up one runtime at a
time: `warden clean --driver podman` removes what they left in Podman.

Under every driver it first cleans up after the selected driver's builds
whose warden is gone: a build holds a lock in warden's lock directory
(`buildwarden/locks` in the user cache directory) while it runs, and for each
build whose lock nobody holds clean removes its stage directory
(`warden-stage-<id>`, where warden staged the build script, under the
build's temporary directory) and then its lock and record, printing
`Cleaning up after build <id> (<driver>)`. A running build's are left alone.

Under `finch`, `podman` or `docker` it then removes the containers and networks
that builds left in that runtime, and their work directories, whichever container
driver made them, the old copy included. It removes no image: a development build
of the old copy makes a relay image of its own, `warden-relay:<id>`, which only
`warden clean --driver container` removes. A setting of the old container driver fails the command
before anything is listed or removed
([Configuration](configuration.md#settings-of-the-old-container-driver)).

Every running build of yours is left alone, a `warden shell` session included and
whatever its driver, by its lock. So is another user's, whose lock is not in your
lock directory, while its `warden-driver-finch`, `-podman`, `-docker` or
`-container` runs: clean lists every user's processes and keeps a build
whose driver still waits on its `warden-build-<id>` container. The old copy looks
for its own name only, so **`warden clean --driver container` can remove another
user's running build of `finch`, `podman` or `docker`** on a runtime you share. A build whose
`warden` and driver were both killed is removed, although its containers may
still be running. On Windows, which has no `ps`, only the lock keeps a
running build, so another user's running build there is removed.

With `--driver vz` it removes what a vz build left when it was killed: for
each build whose warden is gone, the driver's `run` process if it survives,
with both its VMs, and its `warden-vz-<id>-*` work directory with
the build's disk clones (in `[build] tmpdir` when set, else the OS temp
dir). The frozen copy of the driver also removes the build's relay process.
Each is counted in `Removed <n> resource(s).`. One that cannot be
removed is reported, the build's record is kept for the next `warden clean`,
and the command exits 1. What a `--keep-vms` build kept stays until you
remove it.

With `--driver firecracker` it needs no container runtime: it kills VMMs
recorded on a network slot that no build holds (left by a warden that was
killed, or by `--keep-vms`), and removes the work dirs and per-build rootfs
copies of builds that are no longer running and the partial raw images
(`*.raw.tmp`) of image conversions that were killed.

With `--driver hyperv` it needs no container runtime either: for each build
that is no longer running (left by a warden that was killed, or by
`--keep-vms`), it removes its `warden-build-<id>` and `warden-relay-<id>` VMs,
then its ephemeral `warden-<id>` switch, then its `warden-hyperv-<id>-*` work
dir (in `[build] tmpdir` when set, else the OS temp dir). A running build holds a lock
that keeps clean away from it. The durable switches and NAT from `warden
setup`, and prepare VMs (the next `warden image prepare` reaps those), stay.
Run it as a Hyper-V Administrator.

| Flag | Description |
|------|-------------|
| `--cache` | Also remove warden's whole cache directory, the copies of what driver registries said included. The next VM build downloads and prepares its images again. Installed drivers stay. |

## warden driver install

```
warden driver install <name>[@<version>]...
```

Installs each named driver, in turn, from the driver registries that
`WARDEN_REGISTRIES` names ([Configuration](configuration.md#driver-registries)).
There is no default registry: with none configured it is an error. The first
registry that has the name is the one the driver comes from. Without a version it
installs the newest one there is for this machine; with one, exactly that one.

```
$ warden driver install qemu
[warden] config: none (no --config, no WARDEN_CONFIG, no ./warden.toml): defaults apply
[warden] registry: https://registry.example.com/drivers
[warden] downloading qemu 1.0.0 for linux/amd64 from https://example.com/qemu/1.0.0/warden-driver-qemu-linux-amd64
[warden] installed qemu 1.0.0: /home/ana/.local/share/warden/drivers/warden-driver-qemu
[warden] builds now use it in place of the old copy of qemu compiled into warden
[warden] qemu-system-x86_64 is not on PATH, and qemu needs it: see https://example.com/qemu/installation
```

- A driver that is installed already is left as it is, whatever the registry
  has. A version given by number replaces it, and so does `warden driver
  upgrade`. One version of a driver is installed at a time.
- The file is compared with the SHA-256 digest its registry lists. A file that
  differs is deleted and is not run. **A registry may list a driver without a
  digest; it is then installed unchecked, and warden does not say so.** Nothing
  is signed.
- warden then runs the file's `describe` once and compares what the driver says of
  itself with what the registry says. When a check fails, nothing is installed
  and the driver you had stays. Installing a driver is trusting its registry: a
  driver runs on this machine with your rights.
- A released warden counts only released drivers as the newest; a pre-release is
  installed by its number. A pre-release of warden, or one built from source,
  counts pre-releases too.
- A withdrawn version is installed only by its number, and the reason is shown.
- What the driver needs and this machine lacks, such as QEMU, is named in the last
  line and stops nothing. Installing it is yours.
- When a `warden-driver-<name>` on `PATH` comes first, the install says that
  builds still use that file.

A driver is installed for one user, in
[a folder of theirs](configuration.md#driver-registries). `sudo warden driver
install` is refused; `sudo warden setup` and every other `sudo warden` find the
drivers of the user who ran `sudo`. To keep one folder for a whole machine, set
`WARDEN_DRIVER_DIR` for `sudo` and for every user; what is then not checked is
said next.

`install`, `upgrade` and `uninstall` do not replace or remove a driver that a
build of yours is using, or that `warden clean` still needs to clean up after one:
the error names the build. **The builds of other users are not checked**, and
warden does not say so when it runs. In a folder that several users share, `sudo
warden driver upgrade` can replace a driver that your build is using, and your
`uninstall` can remove one that root's build, or another user's, is using. The
same holds in your own folder for a build you ran with `sudo`, where that gives it
root's home, as on Linux.
Such a build may fail, or have no driver, or another version, to clean up with.
See first that nobody's build needs the driver. (On Windows a driver that is
running is never replaced or removed, whoever runs it.)

The three exit 1 when anything stopped them, and 130 when you interrupt them.
`--driver` is refused with this command and the four below: the driver's name is
an argument.

## warden driver uninstall

```
warden driver uninstall <name>[@<version>]
```

Removes an installed driver; with a version, only if that is the one installed.
It then says what builds use for the name: the old copy that warden ships, a file
on `PATH`, or none. It removes neither of the first two. It does not check whether
another user's build needs the driver ([above](#warden-driver-install)).

## warden driver refresh

```
warden driver refresh
```

Reads again what the registries say of each installed driver and of each driver
warden has a copy of. warden keeps a copy of each file it reads from a registry,
in its cache; `outdated` and `upgrade` work from it. A driver whose registry
fails is named, the others are read, and the command exits 1. It installs
nothing.

## warden driver outdated

```
warden driver outdated [--json]
```

Lists the installed drivers that `warden driver upgrade` would replace, and when
warden last read the registry:

```
NAME  INSTALLED    NEWEST  REGISTRY
qemu  1.0.0-dev.1  1.0.0   https://registry.example.com/drivers
as read on 2026-12-27 09:14: warden driver refresh reads the registries again
```

It covers the drivers in the install folder alone. One whose version is not a
semantic version, such as `dev`, and one that no registry has cannot be compared
and are named on standard error. With `--json` it prints one object:
`{"drivers":[{"name","installed","newest","registry","read_at"}]}`. A registry whose
address has an `@` in it is named by its place in `WARDEN_REGISTRIES`, as `registry 2`
([Configuration](configuration.md#driver-registries)).

## warden driver upgrade

```
warden driver upgrade [<name>...]
```

Installs the newest version of each named driver, or of every installed one that
has a newer one, as `outdated` lists them. The first that fails stops it, and
those before it stay upgraded. Run `warden driver refresh` first for what the
registries have now. It does not check whether another user's build needs a driver
it replaces ([above](#warden-driver-install)).

## warden driver list

```
warden driver list [--json]
```

Lists one entry per driver name: BuildWarden's own, found or not, and every other
`warden-driver-<name>` on `PATH`, installed or beside warden. The last is
`container`, the old container driver. Each entry
gives the driver's version, the file that would run and where it was found (`PATH`,
`installed`, `beside warden`, `linked`, or `path (--driver)` / `path
(WARDEN_DRIVER)` when the selection names a file), and beneath it every other copy
in lookup order: the ones it `shadows` and the ones it `skips` because they cannot
be run, with the reason. `*` marks the driver that `--driver`, `WARDEN_DRIVER` or
the config file names; one that cannot be used is said in a line under the table.
With none named it marks none, and a line under the table points to `warden driver
which`. Another line names the folder drivers are installed in.

It runs the `describe` of each file it shows, for the version. A driver that does
not answer has `-` as its version and the reason beneath it.

```
NAME            VERSION  RUNS                                                      FOUND
finch           -        -                                                         not found
podman       *  0.2.0    /home/ana/bin/warden-driver-podman                        PATH
docker          -        -                                                         not found
qemu            1.0.0    /home/ana/.local/share/warden/drivers/warden-driver-qemu  installed
                           shadows the old copy compiled into warden
vz              -        -                                                         not found
hyperv          0.9.0    (the old copy compiled into warden)                       linked
firecracker     0.9.0    (the old copy compiled into warden)                       linked
container       0.9.0    /home/ana/.local/bin/warden-driver-container              beside warden
                           the old container driver, used only when named: finch, podman and docker replace it
warden driver install puts drivers in /home/ana/.local/share/warden/drivers
```

With `--json` it prints one object:
`{"drivers":[{"name","version","error","path","found","source","selected","shadowed":[{"path","found"}],"skipped":[{"path","reason"}]}]}`,
where `found` is `path`, `PATH`, `installed`, `beside-warden` or `linked`,
`source` names the flag or variable behind a `path`, and `version` is empty when
the driver did not say one, with the reason in `error`.

## warden driver which

```
warden driver which [--guest <spec>] [--json]
```

Says which driver a build would use here, and why. It asks the drivers what
they run and need (`describe`) and starts nothing else.

```
driver: qemu for vm:linux/amd64 (driver: first that fits; guest: this machine's own)
  vz           not installed
  hyperv       the copy linked into warden runs on windows/amd64, not linux/amd64
  firecracker  firecracker is not on PATH
  qemu         fits (/home/ana/bin/warden-driver-qemu)
  finch        not considered
  podman       not considered
  docker       not considered
```

A driver after the one that fits is `not considered`: it is neither looked up
nor run. `container`, the old container driver, is there only when it is named or
in a list of yours. With a driver named, that driver is the only line. It exits 0 when a
build would have a driver; otherwise it prints what it found and the build's
error, and exits 1.

With `--json` it prints one object:
`{"guest","guest_source","driver","driver_source","candidates":[{"name","path","found","state","reason"}]}`,
where `state` is `selected`, `passed-over` or `not-considered`, `driver` is
null when none fits, and `guest_source` and `driver_source` are the words of
the selection line.

## warden &lt;driver&gt; ...

A first argument that is not a flag and not a warden command is looked up as a
driver's name: `warden <name> <args...>` runs that driver's own commands with
the arguments as typed, and `warden <name> --help` lists them. Nothing after
`<name>` is warden's. A name that finds no driver is the unknown-command
error.

## Global Flags

warden's own; a driver's flags are listed by `--help` with the driver
selected.

| Flag | Description |
|------|-------------|
| `--config <path>` | The config file to read, which is then the only one read (default: the file `WARDEN_CONFIG` names, then `./warden.toml` if it exists; see [Configuration](configuration.md#the-config-file)). It has no short form. Given with an empty value it is an error |
| `--driver <name>` | The driver to run: `vz`, `hyperv`, `firecracker`, `qemu`, `finch`, `podman` or `docker`, or the name or path of another driver binary ([Drivers](drivers.md#where-a-driver-comes-from)). Default: `WARDEN_DRIVER`, then `[runtime] driver`, then the first that fits ([how warden picks a driver](drivers.md#how-warden-picks-a-driver)) |
| `--color <mode>` | Color output (auto, always, never) |
| `-v, --verbose` | Verbose output; with upstream CA paths, also the list of the files that give a certificate and of the entries not read; and how many of the host's CA certificates are sent |
| `--version` | Print version |
| `-h, --help` | Help |
