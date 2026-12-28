# Configuration

BuildWarden reads one config file, chosen by whoever runs `warden`. Every
setting can come from a flag, an environment variable, that file or its
default, in that order: a flag replaces the variable, the variable replaces
the file, and the file replaces the default.

## The config file

A command that reads configuration reads exactly one file, the first of:

1. the file `--config <path>` names;
2. else the file `WARDEN_CONFIG` names (an empty `WARDEN_CONFIG` is not set);
3. else `warden.toml` in the working directory, when it exists;
4. else none, and every setting is its default.

No other file is read and nothing is merged. A source that a higher one
replaces is not looked at: with `--config` given, neither the variable's file
nor `./warden.toml` is opened.

- The default is the working directory's `warden.toml`, whatever `[directory]` is:
  `warden build /src/repo`, run from elsewhere, does not read
  `/src/repo/warden.toml`.
- A file named with `--config` or `WARDEN_CONFIG` that does not exist, is a
  directory or cannot be read is an error, and no other file is tried in its
  place. `--config ""` is an error too. A `./warden.toml` that exists but
  cannot be read is an error, not "no file".
- `./warden.toml`, which nobody named, must be a regular file once links are
  followed: a link to a device or a pipe (`/dev/zero`, a terminal) is an
  error, `not a regular file`. It is read up to 1 MiB: one that gives more
  is the error `larger than 1 MiB`, whatever size it appears to have on
  disk (a link to `/proc/self/pagemap` appears empty). A file named with
  `--config` or `WARDEN_CONFIG` is read whole, whatever kind of file it is
  and whatever its size.
- An empty file is a file: every setting is its default.
- A relative `--config` or `WARDEN_CONFIG` is relative to the working
  directory, like any path argument, so a relative `WARDEN_CONFIG` names a
  different file in each directory. A `WARDEN_CONFIG` set once for a machine
  should be absolute. A relative path inside the file (`script`, `dockerfile`,
  a CA path, `tmpdir`, `output_dir`) is relative to the working directory too.
- A file that is not valid TOML is an error for every command that reads it.

Every command that reads configuration says which file it read, without
`--verbose`. `build`, `shell`, `clean`, `setup` and `image prepare` print it
first on stderr; `warden doctor` prints it as the first line of its report.
The path is absolute, and a control character in it (a newline, an escape
sequence from a directory's name) is printed escaped (`\n`, `\x1b`), here and
in every message that names the file:

```
[warden] config: /etc/warden/ci.toml (--config)
[warden] config: /home/ci/warden.toml (WARDEN_CONFIG)
[warden] config: /src/repo/warden.toml (found in the working directory)
[warden] config: none (no --config, no WARDEN_CONFIG, no ./warden.toml): defaults apply
```

`warden inspect`, `image list`, `image verify`, `hyperv service`,
`--version` and help read no configuration: they accept `--config` and open
nothing.

A message or a fix that says "in warden.toml" means the config file in use,
whatever its name; the `config:` line gives its path.

### Building a repository you do not control

With no file named, `cd repo && warden build` reads the repository's
`warden.toml`, and that file decides what is built and how it is measured: the
script or the Containerfile and the image, the
driver, a container runtime's among them, the guest and the list warden picks a
driver from, the relay image, the relay's extra
trust roots, the private addresses the build may reach through a relay VM, how
long the relay waits for downloads when the build completes (`-1` can hold it
open), whether payloads are captured, where the output and work directories
go, an image for a VM build to download from the driver's own list, whether it
looks for a newer one on each build, and, with `--driver hyperv`, a base image that later builds of every
project boot. The `config:` line says the file was
read; it does not stop it. On a machine that builds repositories it does not
control:

- name the file: `--config /etc/warden/ci.toml`, or an absolute
  `WARDEN_CONFIG` in the machine's environment. An empty file gives the
  defaults. `WARDEN_DRIVER`, `WARDEN_GUEST`, `WARDEN_RELAY_IMAGE` and `WARDEN_UPSTREAM_CA_CERTS` pin those settings
  whatever file is read;
- name what to build as well: in the file you name, or with `--dockerfile`, or
  `--script` and `--image`, either of which replaces the repository's
  `[build]` input whole. A repository's file can name any script or
  Containerfile that you can read, inside the repository or not, and the build
  receives it;
- pass `--no-auto-prepare` to have no build download an image: a repository's file
  can name any image of the driver's list, or turn `auto_update` on. That costs
  the download and its disk space, from the addresses the driver holds and those
  that their servers redirect to, as a distribution may to a mirror of its own.
  Every one is `https`: a redirect to anything else stops the build;
- under `sudo`, pass `--config`: `sudo` resets the environment by default, so
  a `WARDEN_CONFIG` you set is dropped and the repository's `./warden.toml`
  is read. `sudo --preserve-env=WARDEN_CONFIG`, or a sudoers `env_keep`,
  keeps the variable;
- keep `warden` outside the repository it builds. A `warden` whose executable
  is inside a source tree that declares the `github.com/buildwarden/buildwarden`
  module builds its relay and executor from that tree with a VM driver or
  with `relay_image = "dev"`, and a repository can declare that module;
- a repository's file can name any host directory as an upstream CA path and
  turn on `verbose`. The build's log then names that directory's entries and
  what was skipped there (see [Upstream CA paths](#upstream-ca-paths)). Where
  others can read the log, name the file, or pin the paths with
  `WARDEN_UPSTREAM_CA_CERTS`.
- the repository's `warden.toml` is the one file warden reads that nobody
  named, so it is read with two limits: it must be a regular file once links
  are followed, and it is read up to 1 MiB. A repository whose `warden.toml`
  is, or links to, a device, a pipe or a file that gives more than 1 MiB
  stops with `not a regular file` or `larger than 1 MiB` rather than hang
  the build. A file you name has neither limit, so name a file you control.

<!-- TRANSITIONAL(one-config-file): this subsection is removed with
     cmd/warden/config_former.go, in the change that prepares 1.0. -->
### Moving from `~/.config/warden/config.toml`

Earlier releases also read `~/.config/warden/config.toml`
(`%USERPROFILE%\.config\warden\config.toml` on Windows) and merged it under
`./warden.toml`. It is no longer read. While it exists, `build`, `shell`,
`clean`, `doctor`, `setup` and `image prepare` stop with an error that names
it, before any setting of the config file is applied, rather than drop its
settings without a word:

```
[warden] ERROR: /home/you/.config/warden/config.toml is no longer read: warden reads one config file, ./warden.toml or the one --config or WARDEN_CONFIG names
  To fix: move its settings into the warden.toml you build with, or into the environment (WARDEN_DRIVER, WARDEN_RELAY_IMAGE, WARDEN_UPSTREAM_CA_CERTS), and delete it; or name it as the config file with --config or WARDEN_CONFIG (it is then the only one read: ./warden.toml is not)
```

The file is not opened. Naming it with `--config` or `WARDEN_CONFIG` keeps
your settings as they were, and it is then the only file read. Under `sudo`
the variable is dropped (see above), so the error comes back there; the fix
then adds: pass `--config`, or run `sudo --preserve-env=WARDEN_CONFIG`.

`WARDEN_UPSTREAM_CA_CERTS` used to add its paths to `[relay]
upstream_ca_certs`; it now replaces them. While both are set, `build`,
`shell` and `doctor` stop with an error that says so: put every path in one
of the two.

## Full Reference

```toml
[runtime]
driver = ""                # Build driver: vz, hyperv, firecracker, qemu, finch,
                           #   podman, docker, or the name of another driver binary
                           #   (default: the first that fits; see Driver Selection)
guest = ""                 # Guest to build in: [vm:|container:]<os>[/<arch>],
                           #   such as "linux" or "container:linux"
                           #   (default: this machine's own system as a VM)

[drivers]                  # Which driver warden picks when none is named
                           # the default:
prefer = ["vz", "hyperv", "firecracker", "qemu", "finch", "podman", "docker"]

[drivers.guest.windows]    # ... and for guests of one system: linux, windows, ...
prefer = ["hyperv", "qemu"]  # replaces the list above for them (default: unset)

# Where drivers are installed from, and to, is not set here but in the
# environment (see Driver registries).

[build]
# What to build (see The build input): dockerfile, or script and image. Each is
# unset here; the values are examples. No build has an input by default.
# script = "build.sh"      # The script a build runs
# image = "alpine:3.21"    # What the script runs in: an image reference for a
                           #   container, which needs one; for a VM an image its
                           #   driver prepares by name, or a disk image file
                           #   (unset: the driver's own)
# dockerfile = "Dockerfile" # Or a Containerfile, for container guests only
context = ""               # Override context directory
output_dir = "warden-output"  # Where build results are written
compress = true            # Compress ledger and payloads with zstd
capture = ""               # Payload capture mode:
                           #   "" or "none" = no capture
                           #   "headers" = save request/response headers
                           #   "bodies" = save request/response bodies
                           #   "all" = save both
tmpdir = ""                # Where each build's private work dir is created
                           #   ("" = the OS temp dir; --tmpdir wins)
teardown_timeout = "60s"   # How long a driver binary is given to tear a build
                           #   down when asked to stop, and then its reap;
                           #   a Go duration from "1s" to "1h". A value that
                           #   does not parse or is out of range is refused as
                           #   the file loads. No flag, no variable

# The input of builds in guests of one system, or with one driver: the same three
# keys, used in place of [build]'s and never mixed with them.
# [build.guest.windows]
# script = "build.ps1"
# [build.driver.podman]
# dockerfile = "Dockerfile"

[relay]
upstream_ca_certs = []     # Files or directories of PEM certificates the relay
                           #   also trusts upstream (see Upstream CA paths)
system_ca_bundle = true    # Trust the CA certificates of this host upstream
                           #   (see The host's CA certificates). false: only the
                           #   listed ones, and with none listed HTTP only
system_ca_unchecked = "warn" # Windows without one of its lists to check its roots
                           #   against: "warn" sends them and says so on every
                           #   build, "stop" refuses the build (see The host's CA
                           #   certificates). No flag, no variable
malformed_ca_certs = "refuse" # A malformed CA certificate, the host's or a listed one:
                           #   "refuse" stops the build, "skip" leaves it out and
                           #   says so, "allow" sends it as it is (see Malformed CA
                           #   certificates). No flag, no variable
trailing_download_timeout_seconds = 0 # When a build completes, how long the relay waits for
                           #   downloads still running before it ends the ledger:
                           #   0 = not at all (they are cut off), a number of seconds,
                           #   or -1 = until every one has ended (bounded only by
                           #   --timeout; see Downloads still running when a build
                           #   completes). No flag, no variable

[vm]                       # Defaults for the VM-driver flags; a flag always wins
cpus = 0                   # Build VM vCPUs (0 = per-driver default; vz, qemu,
                           #   hyperv and firecracker)
memory_mb = 0              # Build VM memory in MiB (0 = per-driver default)
build_link = "100.127.255.252/30" # advanced: the relay-to-build link, a /30 (every VM
                           #   driver; see Advanced options; --build-link wins)
dns = ["10.20.0.53"]       # the relay's upstream DNS servers, in order, used exclusively
                           #   (every VM driver; unset: the host's; see Advanced options)
upstream_allow = ["10.20.0.80", "192.168.7.0/24"]
                           # private addresses builds may reach through the relay (every
                           #   VM driver; unset: none; see Advanced options)
auto_prepare = true        # Prepare a build's named or default image when it is not
                           #   on this machine (see Preparing images;
                           #   --no-auto-prepare wins). No variable
auto_update = false        # Look for newer media of that image on every build
                           #   (see Preparing images; --auto-update wins). No variable

[output]
color = "auto"             # Color mode: auto, always, never
verbose = false            # Verbose output (shows container runtime commands)

# The drivers' own keys, read by the selected driver only (see Driver settings)
[driver]                   # Common keys, for every driver that honours them
image_refresh_after = "7d" # qemu, hyperv: re-prepare the base in the background at this age
image_min_grace = "1d"     # qemu, hyperv: refuse builds with less evaluation grace left
# The relay's keys: the drivers from their own repositories read them, and no
# bundled driver does (see The relay's release). Each is unset here; the values
# are examples.
# relay_shapes = ["binary:linux/native"]
                           # the relay's shapes and binary entries, in order, each
                           #   one the driver can run (unset: the driver's default)
# relay_source = "https://mirror.example/relay/v0.4.0/"
                           # where the relay's release comes from: an https URL or a
                           #   path (unset: the driver's default)
# relay_verify = "manifest" # what is checked of it: none, manifest, or sha256:<hex>
                           #   (unset: none)
# The size of the VM a driver runs its relay in (see The relay VM's size): the
# VM drivers from their own repositories read these two; no bundled driver
# does, nor do the container drivers.
# relay_memory_mb = 1024   # its memory in MiB (unset: what the relay's release states)
# relay_cpus = 2           # its CPUs (unset: 4, or half this host's, rounded up,
                           #   whichever is lower)

[driver.finch]             # podman and docker have a table each, with relay_image
relay_image = ""           # An image to run as the relay ("" = the driver's pinned
                           #   release; see Relay Image)
start_vm = true            # On macOS and Windows a build starts finch's stopped VM
                           #   (finch vm start) and says so; false = never, the build
                           #   fails at its first call to finch

[driver.hyperv]
network = ""               # durable network name (switches <name>-0.., NAT <name>-nat)
windows_image = ""         # base image URL or local path (default: Microsoft's
                           # current Server 2025 evaluation download)
windows_image_update = "auto" # "auto" picks up new media at refresh; "reuse" keeps it
image_refresh_after = "7d" # overrides [driver] image_refresh_after for hyperv only
```

## The build input

What a build builds is named, never found. It is a Containerfile
(`dockerfile`), or a script (`script`) with the image it runs in (`image`). A
Containerfile builds in a container guest only. A script runs in either kind of
guest: a container needs an image with it, an image reference such as
`alpine:3.21`; a VM driver boots its own when there is none, or the image you
name: one the driver prepares, such as `ubuntu:24.04`, or a disk image file (vz: or
a URL).

The three can be set at five levels, from the highest:

| Level | Where |
|---|---|
| command line | `--dockerfile`, `--script`, `--image` |
| environment | `WARDEN_DOCKERFILE`, `WARDEN_SCRIPT`, `WARDEN_IMAGE` |
| driver | `[build.driver.<name>]`, for the driver that runs the build |
| guest system | `[build.guest.<os>]`: `linux`, `windows`, `darwin`, ... |
| every build | `[build]` |

The highest level that sets any of the three is the input, used exclusively.
Nothing of a lower level is added to it, and a lower level is not checked: with
`--script` given, an `image` in the file is not used. An empty variable or key is
not set; an empty flag is an error.

```toml
[build]
script = "build.sh"            # macOS guests

[build.guest.linux]
script = "build.sh"
image = "ubuntu:24.04"         # prepared on the machine's first build

[build.guest.windows]
script = "build.ps1"

[build.driver.podman]          # warden build --guest container:linux, with Podman
dockerfile = "Dockerfile"
```

A relative path is taken from the directory `warden` runs in, wherever it is
set, and not from `warden build`'s `[directory]`. `[build.driver.<name>]` takes
the driver's name also when `--driver` gives its path.

Each build says which input it uses, where it was set, and which lower levels
are set and not used:

```
[warden] input: script build.ps1 ([build.guest.windows]; not used: [build])
```

These stop a build before its output directory is made, each naming the flag,
the variable or the table that is wrong:

- no level sets anything;
- one level sets both `dockerfile` and `script`, or both `dockerfile` and
  `image` (a Containerfile's image is its `FROM`), or `image` alone;
- a Containerfile, and the guest is a VM;
- in a container, a script with no image or with `scratch`, a Containerfile that
  names none or `FROM scratch`, or an image that is not shaped like a reference (it starts with
  `-`, or holds a space or a character that does not print);
- a file that does not exist or is a directory;
- in a VM, an image that is neither a name the driver prepares nor a file.

### Preparing images

A VM driver can list images that it prepares by name: the separate qemu driver's are
`alpine:3.21`, `debian:bookworm`, `ubuntu:22.04` and `ubuntu:24.04`. A
`warden.toml` that names one needs no path that differs from machine to
machine. A build uses the copy prepared on its machine, however old, or
prepares it first ([a VM's image](cli.md#a-vms-image) shows both).

```toml
[vm]
auto_prepare = true            # false, or --no-auto-prepare: a build prepares nothing
auto_update = false            # true, or --auto-update: look for newer media first
```

Whoever provides the machines that builds run on usually writes this file, and
names in it the driver and the image of each guest system. To have no build
download an image, run `warden image prepare` for each one when a machine is
set up, and set `auto_prepare = false`: a build whose image is not prepared
then stops with the command that prepares it.

With `auto_update` on, each build asks the image's server whether it has newer
media, and downloads it when it does. A build that cannot ask stops: it does not
use the older copy in silence. An update replaces the prepared file, so `warden
inspect --verify-disks` then reports the disk of an earlier build as changed. A
build that was starting while its image was replaced stops, and says to run it again.

A flag replaces its key, given as `=false` too. Both settings at one level, two flags
or two keys, are an error; between the levels the command line's stands. `--auto-update` for a
build whose image is a file, or which has none, is an error, and the key is then
not used. Neither applies to a container guest: the container runtime pulls its images,
and both flags are refused.

A prepared copy whose digest is no longer the recorded one is not used. It is
downloaded again, which `auto_prepare = false` turns off as any preparing.

### Moving to a named input

Earlier releases looked for the input. What changed:

| Before | Now |
|---|---|
| A `Dockerfile`, `Containerfile`, `build.sh` or `build.ps1` found in the directory | An error, `nothing names what to build`: name it with a flag, a variable or `[build]` |
| `warden build <file>` | An error: give the directory, and name the file with `--dockerfile` or `--script` |
| A Containerfile in a VM guest, its `FROM` a name such as `ubuntu:24.04` or a path of the host | An error: build it with `--guest container:linux`, or name a script with `--script` and the image with `--image`: a name the driver prepares, or the file `warden image prepare` prints |
| `WARDEN_IMAGE` as a container driver's relay image | `WARDEN_RELAY_IMAGE`; `WARDEN_IMAGE` is now the build's image |

If `WARDEN_IMAGE` is still set to a relay image somewhere, a build shows it:

- with the input in `warden.toml`, the build stops: `WARDEN_IMAGE names an
  image, and WARDEN_SCRIPT names no script to run in it`, and the fix names
  `WARDEN_RELAY_IMAGE`;
- with the input on the command line, the build runs, the `input:` line says
  `not used: WARDEN_IMAGE`, and the driver's own line shows the relay it runs;
- with `WARDEN_SCRIPT` set as well, the script runs in that image, and the
  `input:` line names it.

`warden doctor` reads no build input and does not notice it.

## Driver settings

warden reads its own keys: `[runtime] driver` and `guest`, `[drivers]`, `[build]`, `[relay]`, `[vm]
cpus`, `memory_mb`, `build_link` and `dns`, and `[output]`. Every other key is
a driver's, and only the selected driver reads it, in its own process for a
driver binary, from the config file warden read (warden passes the file's
path on). A driver's key that the run does not use is not read, so one file
can hold the settings of several drivers.

- `[driver]` holds the **common keys**, which the driver contract names for
  every driver: `image_refresh_after` and `image_min_grace` (each an age:
  a Go duration such as `"36h"`, or days such as `"7d"`), and the relay's
  `relay_shapes`, `relay_source` and `relay_verify` (The relay's release,
  below), and `relay_memory_mb` and `relay_cpus` (The relay VM's size, below).
  A driver reads the ones it honours (qemu and hyperv honour the two ages; the
  container drivers honour the relay's first three, and
  the VM drivers from theirs all five; no bundled driver honours any of the
  relay's) and ignores the rest.
- `[driver.<name>]` holds the keys of the driver `<name>` and its overrides
  of the common keys. It is read before `[driver]`: with `[driver]
  image_refresh_after = "3d"` and `[driver.hyperv] image_refresh_after =
  "30d"`, hyperv uses 30 days and qemu 3.

For one setting the order is: the driver's flag, then its environment
variable (`WARDEN_RELAY_IMAGE`; for the old container driver also
`WARDEN_CTR_CLI`), then `[driver.<name>]`, then
`[driver]` for a common key, then the driver's default. A value found at
one place that the driver cannot use is an error naming that place; the
next place is not tried.

### The relay's release

Three common keys say which relay a driver starts. The container drivers, `finch`,
`podman` and `docker` from
[buildwarden/buildwarden-driver-container](https://github.com/buildwarden/buildwarden-driver-container),
read them; [their guide](https://github.com/buildwarden/buildwarden-driver-container/blob/main/docs/guide.md#the-relay)
has their default source, their one entry, and their `relay_image`, which is not
set together with any of the three. So do the VM drivers from their own
repositories, each of whose guides has its default source and its one entry:

- qemu, from [buildwarden/buildwarden-driver-qemu](https://github.com/buildwarden/buildwarden-driver-qemu):
  `linux-vm/v1` ([The relay](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#the-relay));
- vz, from [buildwarden/buildwarden-driver-vz](https://github.com/buildwarden/buildwarden-driver-vz):
  `linux-vm/v1` ([The relay](https://github.com/buildwarden/buildwarden-driver-vz/blob/main/docs/guide.md#the-relay));
- hyperv, from [buildwarden/buildwarden-driver-hyperv](https://github.com/buildwarden/buildwarden-driver-hyperv):
  `hyperv-vm/v1`, a disk, which is all that Hyper-V boots
  ([The relay](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md#the-relay));
- firecracker, from [buildwarden/buildwarden-driver-firecracker](https://github.com/buildwarden/buildwarden-driver-firecracker):
  `linux-vm/v1` ([The relay](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/driver.md#the-relay)).

The bundled copies of the five never read them. The old container driver keeps its
own `relay_image` ([Relay Image](#relay-image)), and the VM drivers' keep the
relay of this repository: a boot disk for hyperv, an initramfs for qemu and
firecracker, a host process for vz.

- `relay_shapes` is the order in which the driver tries the relay's
  *shapes*, prebuilt environments for it such as an image, and its *binary
  entries*, `binary:<os>/<arch>`, the relay's native binary that the driver
  builds an environment around. `native` stands for the architecture of the
  machine that runs the relay: `binary:linux/native` is a Linux relay on
  this host's architecture. Each entry must be one the driver lists as
  compatible in its `describe`, and `native` never matches a named
  architecture such as `amd64`. The first entry the release has is used;
  when none is there the build fails, naming the list, where it was set and
  the source, and nothing else is tried. To prefer a shape and else the
  binary, list the binary entry last. Unset, it is the driver's default,
  which its key's help states.
- `relay_source` is where the relay's release comes from: an `https` URL or
  a local path of a release's directory, of its `relay-release.json`, or of
  one relay binary. It is used exclusively; a source that cannot be read is
  an error, and nothing an earlier source gave is used in its place. Unset,
  it is the driver's default source, which its key's help states. Your own
  build of the relay, or a mirror, is a source like any other.
- `relay_verify` is what is checked of the release: `none`, the default,
  checks nothing, not even the digests the release's own manifest states;
  `manifest` checks each file the driver uses against the size and digest
  the source's manifest states; `sha256:<hex>`, with 64 lowercase hex
  digits, checks the manifest (or the one binary) against the digest you
  give, and then each file as `manifest` does. Unset, it is `none`; a
  value that names no check, the empty string included, is an error
  naming the file and the key. A check that fails is an error, and no
  other entry or source is tried. A driver may offer more
  checks, named in its key's help.

What these keys mean is the driver contract's, and what a release is the
seam specification `relay-release-forms`'s.

How a driver that reads these keys takes a release:

- An `https` URL is a release's base, whose `relay-release.json` is asked
  for, or that file's own URL. Where the server answers that there is none
  (404 or 410), the URL itself is taken as one relay binary; any other
  failure is an error. `http` is refused, and so is a URL with a user name, a
  password, a query or a fragment, which would show in messages.
- A path is a directory that holds `relay-release.json`, that file, or one
  relay binary, whose platform is read from its header.
- The manifest is read on every build. One in which an object has a member
  twice, or two that differ only in letter case, is refused. The files the build uses are copied
  into its own directory and checked there, as `relay_verify` asks, so a file
  that changes later is not what runs.
- A download goes through the proxy that `HTTPS_PROXY` and `NO_PROXY` name,
  follows redirects only to `https`, and is tried three times on a network
  error or a 5xx answer. One line says that it happens: `[warden]
  Downloading relay 0.4.0 from https://mirror.example/relay/v0.4.0/`.
- Files downloaded from a release with a manifest are kept in `relay/` of
  warden's cache directory, under the source and its manifest, and used again
  while neither changes. One binary at a URL is downloaded for each build,
  and nothing local is kept. `warden clean --cache` empties the cache.

### The relay VM's size

A driver that runs its relay in a virtual machine of its own takes that
machine's size from two common keys, each a whole number, in `[driver]` for
every such driver or in `[driver.<name>]` for one:

| Key | Unset | Least |
|---|---|---|
| `relay_memory_mb`, its memory in MiB | What the relay's release states it needs, for the shape or binary the driver runs | The same figure |
| `relay_cpus`, its CPUs | 4, or half the CPUs this host has, rounded up, whichever is lower | 1 |

```toml
[driver]                   # builds that download a lot at once
relay_memory_mb = 1024
relay_cpus = 4

[driver.qemu]
relay_cpus = 2             # qemu's relay VM gets 2 CPUs, and 1024 MiB
```

**The VM drivers from their own repositories read them**, each up to limits of
its own (The relay:
[qemu](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#the-relay),
[vz](https://github.com/buildwarden/buildwarden-driver-vz/blob/main/docs/guide.md#the-relay),
[hyperv](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md#the-relay),
[firecracker](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/driver.md#the-relay)):

- qemu and firecracker take up to 32 CPUs and this host's memory;
- vz takes up to what Virtualization.framework allows a VM on the Mac;
- hyperv takes up to this host's logical processors and memory, and refuses an
  odd number of MiB, which Hyper-V does not take.

The bundled drivers ignore both keys: they keep the fixed sizes they have, and
vz's copy has no relay VM. The container drivers never read them: their relay runs
in a container. For the drivers that do:

- The two are separate: setting one leaves the other at its default.
- A value below the least is an error that names the file and the key, and is
  never raised. So is a value, or a default, above what this host or its
  hypervisor can give: it is never lowered, and the error says what to change.
- `0` is such an error and not "the default": remove the key for that.
  `[vm] cpus = 0` and `memory_mb = 0` do mean the default; those two size the
  *build* VM, and these the relay's.
- The CPUs this host has are the logical processors its system reports to the
  driver: on Linux those its CPU affinity allows (`taskset`, a cpuset; a
  container's CPU quota is not counted), on macOS all cores, performance and
  efficiency alike, on Windows those of its affinity mask. With 1 or 2 the
  default is 1, with 3 or 4 it is 2, with 5 or 6 it is 3, and from 7 it is 4.
  Where the system does not say, the host counts as having 1.
- A release that states no memory, such as a single relay binary of your own,
  gives no default: set `relay_memory_mb`, or the build is refused.
- `warden doctor` checks what it can without a download. The memory the
  release states is known, and checked, only in a build, before any VM starts.

There is no flag and no variable for either.

### Renamed keys

Seven keys moved into these tables. Each old name is still read, as the
key itself, until BuildWarden 1.0, and only by the driver it belongs to; a
file that sets one prints one warning line that names the new key. A file
that sets both names of one key is refused, with both named.

| Old name | New name | Driver |
|---|---|---|
| `[runtime] cli` | `[driver.container] cli` | container |
| `[runtime] relay_image` | `[driver.container] relay_image` | container |
| `[vm] image_refresh_after` | `[driver] image_refresh_after` | qemu, hyperv |
| `[vm] image_min_grace` | `[driver] image_min_grace` | qemu, hyperv |
| `[vm] network` | `[driver.hyperv] network` | hyperv |
| `[vm] windows_image` | `[driver.hyperv] windows_image` | hyperv |
| `[vm] windows_image_update` | `[driver.hyperv] windows_image_update` | hyperv |

An old name stands where its new name stands: `[vm] image_refresh_after` is
read below `[driver.hyperv]`, like `[driver] image_refresh_after`.

### Settings of the old container driver

The driver `container` is the old copy of what is now three drivers, `finch`,
`podman` and `docker`. It keeps its settings: `[driver.container] cli`,
`relay_image` and `start_finch_vm`, `--runtime` and `WARDEN_CTR_CLI`, with the
[runtime](#the-container-runtime) detected when none names it. The three read none
of them, and `build`, `shell`, `doctor` and `clean` with one of the three stop while
any is set, even beside the new key, rather than pass it over:

```
[warden] ERROR: podman does not read the settings of the old container driver:
  WARDEN_CTR_CLI: unset it, and name the runtime as the driver, as --driver docker
  [driver.container] relay_image in /src/app/warden.toml: write it as [driver.podman] relay_image
  To fix: change each as its line says, or run the old copy with --driver container
```

A `[build.driver.container]` is refused too, where the build's input would
otherwise come from a lower level. [Upgrading: the container
drivers](../getting-started/installation.md#upgrading-the-container-drivers) has
what to write for each. A file that has to serve the old copy and the three needs a
second file, given with `--config`.

### Keys are case-sensitive

A driver's keys are read exactly as written above. A driver's key in another
letter case, in its table or in its own table's name, is refused by the
driver that owns it, naming the file, the spelling and the key to write,
before its value is looked at:

```
[warden] ERROR: /src/repo/warden.toml: [Runtime] CLI: keys are case-sensitive, and the container driver reads [driver.container] cli (old name [runtime] cli)
  To fix: write it as [driver.container] cli
```

Two spellings of one key in one table are refused the same way. A key that
is no driver's key in any letter case is ignored, as is another driver's
key while that driver is not selected. warden's own keys are still read in
any letter case.

## The host's CA certificates

The relay makes the build's HTTPS connections, and trusts for them the CA
certificates of the host that runs `warden`: what this machine trusts, a
company proxy's CA included, the build's upstream connections trust. They are
read on each build, before anything is created, and sent to the relay when it
is claimed, with those of [Upstream CA paths](#upstream-ca-paths).
Those that have expired or are not valid yet are left out. So are, on every
system, those that the relay would take for more than they are:

- one whose extended key usages leave out TLS server authentication, such as a
  code-signing certificate;
- one that may not sign other certificates, such as a development server's own
  certificate: its basic constraints say that it is not a CA or are not there,
  or its key usage leaves out signing certificates. A self-issued certificate
  of X.509 version 1, a version that has no extensions to say so in, is sent;
- one with a critical extension that `warden` does not fully read, such as
  name constraints on the name of a directory.

To trust one of these all the same, list it in `upstream_ca_certs`. A root's
other name constraints are sent with it and hold in the relay; a limit it sets
on the length of a chain does not, and neither do Microsoft's application
policies, which Windows reads as it does extended key usages.

A well-formed certificate that `warden` cannot read is left out too, since none of
this can be told of it, and `upstream_ca_certs` does not send it either. `warden`
reads certificates with Go's parser, which does not support every kind that the
relay takes: a key on a curve it lacks (secp256k1, the Brainpool curves), for
example, or a negative serial number, which the public root `EC-ACC` has. That root
is in older lists, such as Ubuntu's `ca-certificates` up to 20211016, the first of
22.04.

None that is left out for one of these reasons stops a build. One that would be
sent and is malformed does, unless it is configured not to
([Malformed CA certificates](#malformed-ca-certificates)). Each build saves what
was sent, and what was left out and why, as
[`upstream-roots.pem`](output.md#upstream-rootspem) in its output.

- **Linux**: the first of the bundles that Go programs look for, such as
  `/etc/ssl/certs/ca-certificates.crt`. Where `SSL_CERT_FILE` or
  `SSL_CERT_DIR` is set, what they name is read instead, and a path there
  that cannot be read is an error.
- **macOS**: the system's roots, and the certificates of the user and the
  administrator that their trust settings in the keychain allow for TLS. A
  root set to "never trust", for everything or for TLS, is left out, and so
  is one of your own that is trusted only for TLS clients, or only for one
  host or one program, which a relay cannot be told. Trust settings that
  macOS's `security` command fails to read stop the build. For some damaged
  settings macOS answers that there are none, and they then count as none.
- **Windows**: the installed roots (the user's `ROOT` store, which includes
  the machine's) and the rest of the list Windows trusts. Windows installs
  many of its roots only when a program first needs one, so `certutil`
  downloads the whole list. Its certificates are kept in `windows-roots/` of
  warden's cache directory until Microsoft changes the list. What Windows
  says of each root is read again on every build, and a root that it
  disallows, distrusts or limits for TLS is not sent. That includes one it
  trusts only for certificates issued before some date, and one whose limits
  `warden` cannot read. A root limited for other uses only, such as code
  signing or email, is sent. Where the list cannot be downloaded, a warning
  says that only the installed roots are sent; where `DisableRootAutoUpdate`
  turns Windows' own updating off, only those are sent and `--verbose` and
  `doctor` say so. A Windows that never fetched its list of roots or its list
  of disallowed certificates (`EncodedCtl` and `DisallowedCertEncodedCtl` in
  the registry) has nothing to hold its roots to, and `system_ca_unchecked`
  decides what happens (below).

A root that the system withdraws is gone from the next build: on Linux and
macOS once a system update removes it from the bundle or the keychain, on
Windows once Windows has updated its lists. Only roots are filtered. An
intermediate certificate that the host blocks while its root stays trusted is
not blocked in the relay, and conditions that Apple's or a browser's own
verifier adds are not seen.

`system_ca_unchecked` is for a Windows that lacks one of those two lists, as
one that has always been offline or had its root updating turned off can:

- `"warn"`, the default, sends the roots without that check, and a warning on
  every build names the list that is not there;
- `"stop"` refuses the build before anything is created, `warden shell` too,
  and `warden doctor` reports it as `host CA certificates: BLOCKED`. To build
  there all the same, set it to `"warn"`, or list the certificates to trust in
  `upstream_ca_certs` and set `system_ca_bundle = false`.

Any other value, the empty string included, is an error that names the file
and the key, on every system, though only Windows has such lists. A list that is
there and cannot be read stops the build whatever the setting. With
`system_ca_bundle = false` the setting has nothing to decide and is not read.

`system_ca_bundle = false` leaves the host's certificates out. The relay then
trusts only those of `upstream_ca_certs`. With none listed either, the
build asks for HTTP only: the relay has no root to trust an HTTPS server
with. The relay that the bundled drivers run today cannot do that and keeps the roots
of its own image; while it is in use, each such build prints a warning that
says so. With the host's certificates, or some listed, that relay trusts its
own roots beside them, unless `system_ca_bundle = false` is set and some are
listed.

A host on which no CA certificate to send can be read stops the build, with an
error that names the first few that were left out, if any: install the system's CA certificates (the `ca-certificates` package on most Linux
distributions), or list the ones to trust and set `system_ca_bundle = false`.

`warden doctor`, and a build with `--verbose`, print how many are sent, from
where, and how many were left out:

```
[warden] host CA certificates: 142 to send (142 from /etc/ssl/certs/ca-certificates.crt); 4 left out
```

## Malformed CA certificates

A relay refuses a build's whole list of CA certificates for one that it cannot
take. So `warden` looks at each before anything is created, the host's that
would be sent and those of `upstream_ca_certs` alike, and
`[relay] malformed_ca_certs` decides what happens with one that is malformed:

- `"refuse"`, the default, stops the build, and `warden shell` too. The error
  names every such certificate, where it was read and what is wrong with it.
  `warden doctor` reports it as `BLOCKED`;
- `"skip"` leaves it out. A line on every build says so, and
  [`upstream-roots.pem`](output.md#upstream-rootspem) has the reason;
- `"allow"` sends it as it is, and the relay can then refuse the build. One
  that Go's parser does not read either is left out as with `"skip"`, since
  `warden` cannot tell what it is.

Any other value, the empty string included, is an error that names the file and
the key. With no certificate to send, the setting is not read.

Malformed is what the relay cannot take, by the certificate's bytes and not by
what `warden` can read:

- what is no certificate or not a whole one: a part that is missing, cut short or
  of another type;
- one of X.509 version 1 that has extensions, or its version written out, and
  any version but 1 and 3;
- one with an `issuerUniqueID` or a `subjectUniqueID`;
- one that names two different signature algorithms, or has one of the extensions
  named below, `keyUsage` or `nameConstraints` twice;
- one with bytes left over: after its end, its signature, its extensions or the
  value of one, or a signature that is not a whole number of bytes. The value of
  `basicConstraints`, `extKeyUsage`, `subjectAltName`, `nameConstraints`,
  `cRLDistributionPoints` and the list of SCTs has to be one value of its type
  and nothing after it;
- one of 65,535 bytes or more.

A certificate that is well formed and that `warden` cannot read is not malformed:
it is left out whatever the setting is, with its reason in `upstream-roots.pem`,
and by itself stops no build. One of `upstream_ca_certs` also has its line. Where
its path gives no other certificate, as when it has a file of its own, there is
nothing to send from that path, and that is [an error](#upstream-ca-paths).

A malformed certificate of the host's that is not sent for another reason, such as
one that has expired or that the system does not trust, stops no build. Where Go's
parser does not read it, or it is of version 1 and has extensions, `warden` still
reads its dates and its basic constraints, and leaves it out as expired, not valid
yet or no CA. What else it says of itself is not read, such as key usages that leave
out signing certificates: such a one stops the build, and so does one so damaged
that its dates and basic constraints cannot be reached.

The setting does not cover a certificate whose PEM text is damaged, such as one with
no END line or a body that is not base64: there is no certificate in it to look at.
It is never sent and stops no build by itself. Under `upstream_ca_certs` it is
[skipped with its line](#upstream-ca-paths); in the host's a warning on every build
says how many such blocks a file has.

## Upstream CA paths

`[relay] upstream_ca_certs`, or `WARDEN_UPSTREAM_CA_CERTS`, which replaces
it, lists extra roots the relay trusts for its upstream TLS connections,
beside the host's (which `system_ca_bundle = false` drops). They
are read once, by `build`, `shell` and `doctor`, before anything is created;
`clean`, `setup` and `image prepare` do not read them.

Each path is a file or a directory; a relative one is relative to the working
directory.

- **A file named directly** is read whatever kind of file it is, a pipe
  included (`WARDEN_UPSTREAM_CA_CERTS=<(cat a.pem b.pem)` works). A path that
  never ends, or a pipe nobody writes to, makes `warden` wait.
- **A directory** means its files whose names end in `.pem`, `.crt` or
  `.cer`, in any letter case, one level deep and in name order; links are
  followed. A subdirectory, a link to one and an entry with another ending
  are not read, and an entry that is not a regular file (a pipe, a socket, a
  device) is not opened.

Every well-formed PEM certificate that `warden` can read is sent to the relay,
and nothing else: no private key, no other block, no text between blocks. What
is not sent is skipped, with a line that says why, and the build goes on with
the certificates the path does give:

- a private key (a block whose type ends in `PRIVATE KEY`), which gets a
  `warning:` line because a key does not belong in a file of trust roots;
- another kind of block (a `CERTIFICATE REQUEST`, an `X509 CRL`), or a
  `CERTIFICATE` block with PEM headers;
- a damaged block (its BEGIN line is not complete, it has no END line, its
  END line is for another type, or its body is not base64);
- a well-formed certificate that `warden` cannot read
  ([The host's CA certificates](#the-hosts-ca-certificates) says which), with the
  reason;
- a malformed certificate, with the reason, where `malformed_ca_certs` says to
  leave it out: by default it stops the build
  ([Malformed CA certificates](#malformed-ca-certificates));
- in a directory, a DER-encoded file (convert it with `openssl x509 -inform
  der -in <file> -out <file>.pem`), a file with no PEM block, one whose
  blocks hold no certificate to send, one that cannot be read, and a link to
  a file that does not exist.

The lines go to stderr with `build` and `shell` (after the `config:` line;
`--quiet` does not remove them) and into the report with `doctor`. Every skip
and one line per path are printed on every run; `--verbose` adds one line per
file of a directory that gives a certificate and one per entry that was not
read:

```
[warden] warning: upstream CA /etc/warden/site.pem: block 2 is an RSA PRIVATE KEY and is not sent to the relay; a private key does not belong in a file of trust roots
[warden] upstream CA /etc/warden/site.pem ([relay] upstream_ca_certs): 1 certificate to send; 1 block skipped
[warden] upstream CA /etc/warden/roots/corp.cer: skipped: DER-encoded, and only PEM is read (to convert: openssl x509 -inform der -in <file> -out <file>.pem)
[warden] upstream CA /etc/warden/roots (WARDEN_UPSTREAM_CA_CERTS): 3 certificates to send from 2 files; 1 file skipped; 4 other entries not read
```

A path that does not exist, cannot be read or gives no certificate to send is
an error, before anything is created; `doctor` reports it as `BLOCKED` and
exits 1. That includes a file whose only certificate is one that `warden` cannot
read or, with `malformed_ca_certs = "skip"`, a malformed one. An empty entry (a doubled or trailing separator, `""` in the list)
is an error too, never read as the working directory.

The lines describe the host: for each path whether it exists, the counts, the
name of each file skipped and why, and with `--verbose` the name of every
entry of a named directory. A repository's `warden.toml` can name any host
directory and turn `verbose` on; see [Building a repository you do not
control](#building-a-repository-you-do-not-control). Names and other strings
that do not come from `warden` are printed with control characters escaped.

## Environment Variables

A variable replaces the config file's key, and a flag replaces the variable:
flag, variable, file, default.

| Variable | Overrides | Description |
|----------|-----------|-------------|
| `WARDEN_DRIVER` | `runtime.driver` | The driver to run, by name or path (see [Driver Selection](#driver-selection)) |
| `WARDEN_GUEST` | `runtime.guest` | The guest to build in, as `--guest` takes it |
| `WARDEN_DRIVER_PREFER` | `drivers.prefer` and `drivers.guest.<os>.prefer` | The preference list for every guest: names separated by commas |
| `WARDEN_REGISTRIES` | nothing: no config file sets it | The driver registries `warden driver install` reads, in order, separated by commas: each an `https` address or an absolute directory. No default (see [Driver registries](#driver-registries)) |
| `WARDEN_DRIVER_DIR` | nothing: no config file sets it | The folder drivers are installed in and looked up in: an absolute directory (see [Driver registries](#driver-registries)) |
| `WARDEN_DOCKERFILE`, `WARDEN_SCRIPT`, `WARDEN_IMAGE` | the whole input of `[build]`, `[build.guest.<os>]` and `[build.driver.<name>]` | What to build: a Containerfile, or a script and its image (see [The build input](#the-build-input)) |
| `WARDEN_RELAY_IMAGE` | `driver.<name>.relay_image` | Relay image override (`finch`, `podman`, `docker`, and the old copy, `container`) |
| `WARDEN_CTR_CLI` | `driver.container.cli` | The old container driver's runtime; `finch`, `podman` and `docker` refuse it (see [Settings of the old container driver](#settings-of-the-old-container-driver)) |
| `WARDEN_CONFIG` | the config file | The config file to read when `--config` is not given (see [The config file](#the-config-file)); set it absolute |
| `WARDEN_UPSTREAM_CA_CERTS` | `relay.upstream_ca_certs` | Replaces `relay.upstream_ca_certs`; paths separated by `:` (`;` on Windows) |
| `NO_COLOR` | `output.color` | Disable colored output (any value) |
| `WARDEN_VERBOSE` | `output.verbose` | Enable verbose mode (any value) |

## CLI Flags

A driver's flags are the selected driver's: they are accepted only when it
is selected, and `--help` lists them in a section of their own (`Flags of
driver "hyperv":`). A flag that neither warden nor the selected driver
takes is refused as an unknown flag for that driver.

| Flag | Scope | Description |
|------|-------|-------------|
| `--config` | Global | The config file to read, the only one that is (see [The config file](#the-config-file)) |
| `--driver` | Global | Driver to run: vz, hyperv, firecracker, qemu, finch, podman, docker, or the name or path of a driver binary (default: the first that fits; see [Driver Selection](#driver-selection)) |
| `--runtime` | the old container driver: build/shell/doctor/clean | Its runtime; with `finch`, `podman` or `docker`, name the runtime as the driver (see [Settings of the old container driver](#settings-of-the-old-container-driver)) |
| `--color` | Global | Color mode |
| `-v, --verbose` | Global | Verbose output |
| `-o, --output` | build/shell | Output directory |
| `--capture` | build/shell | Payload capture mode |
| `--no-compress` | build/shell | Disable compression |
| `--timeout` | build/shell | Maximum build duration (all drivers) |
| `--dockerfile` | build/shell | Containerfile to build, in a container guest (see [The build input](#the-build-input)) |
| `--script` | build/shell | Build script |
| `--image` | build/shell | What the script runs in: an image reference for a container; for a VM, an image its driver prepares by name, or a disk image file |
| `--no-auto-prepare` | build/shell | Prepare no image (VM drivers; see [Preparing images](#preparing-images)) |
| `--auto-update` | build/shell | Look for newer media of the build's named or default image first (VM drivers; see [Preparing images](#preparing-images)) |
| `--guest` | build/shell/driver which | Guest to build in: `[vm:\|container:]<os>[/<arch>]` (default: this machine's own system as a VM, or a named driver's first guest) |
| `--cpus` | build/shell | Build VM vCPUs (VM drivers) |
| `--memory` | build/shell | Build VM memory in MiB (VM drivers) |
| `--network` | hyperv driver: build/shell/doctor/setup | Durable switch to reuse |
| `--keep-vms` | build/shell | Leave VMs and work dir for inspection (VM drivers) |
| `--tmpdir` | build/shell | Directory for each build's private work dir (default: OS temp dir) |
| `--build-link` | build/shell/doctor | Advanced: the VM drivers' relay-to-build link, a /30 (see Advanced options) |
| `-q, --quiet` | build | Do not echo the guest build console |

## Advanced options

### The build link (`[vm] build_link`, `--build-link`)

Every VM driver joins the build VM to the relay over one private link, a
`/30`: the relay is its first host and the build VM its second. The default
is `100.127.255.252/30` (relay `100.127.255.253`, build VM
`100.127.255.254`), the last `/30` of RFC 6598 shared address space, which no
common LAN, VPC or resolver plan uses. The container driver has its own
per-build network and ignores a valid setting. A malformed `[vm] build_link`
is refused when the config file loads, by every command and with every
driver (container included), as any config error is.

Inside the relay the link is a connected route, so an upstream address inside
it (a resolver, a private mirror, a collector) is sent to the build VM
instead of upstream. Move the link only when your network uses the default
anyway:

```toml
[vm]
build_link = "100.126.255.252/30"
```

or, for one command, `--build-link 100.126.255.252/30` on `build`, `shell`
or `doctor`. Precedence: the flag, then the config file, then the default.
`warden doctor` prints the link and where it came from.

The value must be an IPv4 network address with prefix exactly `/30`
(`100.126.0.1/30` is refused with "did you mean 100.126.0.0/30"), outside
`0.0.0.0/8`, loopback, link-local, multicast and class E, and disjoint from
the ranges BuildWarden uses itself: the container driver's `100.64.87.0/24`,
Firecracker's upstream `100.64.88.0/22` and qemu's user-mode `10.0.2.0/24`. A
key is checked when the file loads and the flag when it is read, before any
work. Hyper-V's NAT is not a fixed range: it is read back from the host, so
the hyperv driver checks the link against the host's NAT at build start,
before the seed ISO or any per-build network, and in doctor, naming it (or the default `192.168.240.0/20` when the host has no NAT
yet, which is where a build would make one). Every VM build
also refuses a link that holds an address of one of the host's interfaces;
a host network that merely contains the link (a `/10` CGNAT WAN, say) is
only a doctor warning.

The link reaches the relay in its claim and the build VM in its seed, its
kernel command line or the relay's DHCP lease, per build: changing it needs
no rebuild, refresh or re-prepare. The one-time upgrade to this scheme is in
[Drivers](drivers.md#upgrading-to-the-configurable-build-link).

### The relay's resolvers (`[vm] dns`)

The relay answers the build's DNS and resolves its own upstream connections
through one list of upstream DNS servers, fixed when the build starts and
sent to the relay in its claim. Every VM driver sends one:

- **Unset (the default): the host's resolvers.** Each driver reads the
  host's DNS servers and keeps those its relay can reach: hyperv the IPv4
  servers of the default route's interface, firecracker `/etc/resolv.conf`
  (or systemd-resolved's upstreams), qemu the host's `/etc/resolv.conf`, vz
  the Mac's `/etc/resolv.conf`. A loopback or link-local server, one inside
  the build link and, per driver, one on the host itself or inside its NAT
  are left out; when none is left the build is refused, naming each server
  and why, with the fix (an off-host DNS server on the host, or `[vm] dns`).
  No public resolver stands in. (The frozen copy of the vz driver, whose relay
  is a process on the Mac, keeps loopback and link-local servers.)
- **Set: used exclusively.** The listed servers, in order, are the relay's
  only resolvers: the host's are not read, added or tried when the listed
  ones fail.

  ```toml
  [vm]
  dns = ["10.20.0.53", "10.20.0.54"]
  ```

  The relay asks the first server and the next when one does not answer in
  time, as `resolv.conf`'s `nameserver` lines are asked; that is the one
  fallback, and it stays inside your list.

The key has no flag or environment variable: the config file's value is the
one used. Each entry must be an IPv4 address, not
unspecified, multicast or broadcast, and the list must not be empty
(`dns = []` is refused: remove the key to use the host's resolvers); this is
checked when the file loads, by every command. At build start and in
`warden doctor`, the driver refuses an entry its relay cannot reach (a
loopback server for the VM drivers whose relay is a VM, one inside the build
link, and so on), naming it, rather than drop it. The container driver
ignores `[vm]` and its relay uses its container's resolvers. `warden doctor`
prints the resolvers and where they came from.

### Private addresses a build may reach (`[vm] upstream_allow`)

A relay VM from a relay release refuses a build's connections to private and
local addresses: the machine it runs on, its LAN, and a cloud's metadata
service. This key lists the exceptions, such as an internal registry or mirror:

```toml
[vm]
upstream_allow = ["10.20.0.80", "192.168.7.0/24"]
```

**The relay of every VM driver from its own repository takes this key** (The
build link: [qemu](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#the-build-link),
[vz](https://github.com/buildwarden/buildwarden-driver-vz/blob/main/docs/guide.md#the-build-link),
[hyperv](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md#the-build-link),
[firecracker](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/driver.md#the-build-link)).
It is the one in
[buildwarden/buildwarden-relay](https://github.com/buildwarden/buildwarden-relay).
The bundled copies run an older one: the relay VMs of the qemu, hyperv and
firecracker copies linked into warden refuse none of these addresses, and the
host relay of vz's copy refuses them with no exceptions. With any of the four, a
build that sets the key stops:

```
[warden] ERROR: this driver's relay does not take [vm] upstream_allow (<the relay's reply>)
  To fix: remove [vm] upstream_allow from warden.toml for builds with this driver
```

- **What is refused** without an entry: loopback, `0.0.0.0`, the private
  ranges (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, and IPv6's
  `fc00::/7`), link-local addresses, and the metadata addresses
  `169.254.169.254` and `100.100.100.200`. A name is refused when any address
  it resolves to is. The build gets `502 upstream unreachable`, and the
  relay's log says why.
- **An entry** is an IPv4 address or network inside `10.0.0.0/8`,
  `172.16.0.0/12`, `192.168.0.0/16` or `169.254.0.0/16`, or
  `100.100.100.200`. It opens every port. A public address needs no entry, and
  is refused as one; so are loopback and a name.
- **List the mirror's own address, not its network.** The network can hold
  the machine that runs the build too: qemu's `10.0.2.2`, a Mac at
  `192.168.64.1`, or Hyper-V's host at `192.168.240.1`, whose every service
  the build could then reach. With firecracker an entry opens nothing on that
  machine: the network slot's rules drop what a relay sends to it.
- **The build link stays refused**, also inside a network you list. An entry
  inside it stops `build`, `shell` and `doctor`.
- **The relay's own connections need no entry**: it reaches the resolvers of
  `[vm] dns` wherever they are.

The key has no flag or environment variable. An empty list, like none, is no
exceptions. `build`, `shell` and `doctor` check the entries with a VM driver,
before anything is created:

```
[warden] ERROR: [vm] upstream_allow in warden.toml: "10.20.0.80/24" is not a network address (did you mean 10.20.0.0/24?)
  To fix: list private IPv4 addresses or networks, e.g. upstream_allow = ["10.20.0.80"], or remove it
```

Each build with exceptions says so, and `warden doctor` prints the same line:

```
[warden] Builds may reach 10.20.0.80, 192.168.7.0/24 through the relay ([vm] upstream_allow in warden.toml)
```

The container driver ignores the key: its relay refuses none of these
addresses itself.

### Downloads still running when a build completes (`[relay] trailing_download_timeout_seconds`)

A build can end with downloads still running: a background process it left
behind, or a prefetch nobody waited for. By default the relay cuts them off,
because the ledger ends with the build. This key has the relay wait for them
first:

```toml
[relay]
trailing_download_timeout_seconds = 30
```

`0`, the default, is no wait. A positive number is the most seconds the relay
waits. `-1` waits until every one has ended, however long that takes.

**The relay that takes this key** is the one in
[buildwarden/buildwarden-relay](https://github.com/buildwarden/buildwarden-relay),
from the release that has this setting, `v1.0.0-dev.1`, and not the relay
warden's bundled drivers run. The drivers from their own repositories
([container](https://github.com/buildwarden/buildwarden-driver-container/blob/main/docs/guide.md#the-relay),
[qemu](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#the-relay),
[vz](https://github.com/buildwarden/buildwarden-driver-vz/blob/main/docs/guide.md#the-relay),
[hyperv](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md#the-relay),
[firecracker](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/driver.md#the-relay))
run that release by default. With a relay that does not take the key, such as
an older release in `relay_source`, a build that sets it stops before its build
environment starts:

```
[warden] ERROR: this driver's relay does not take [relay] trailing_download_timeout_seconds (<the relay's reply>)
  To fix: remove [relay] trailing_download_timeout_seconds from warden.toml, or set it to 0, for builds with this driver
```

- **A download that ends within the wait** is recorded whole, and the build
  gets all of it. The wait ends as soon as none is left, not at the limit.
- **One still running at its end** is cut off: its connection closes before
  the end of the response, and the ledger holds its start and no close for it.
- **Artifact uploads in progress**, and the build's own inputs, are waited for
  the same way.
- **A new request** after the completion is refused: nothing new is recorded.
- **The wait counts toward `--timeout`.** A build that `--timeout` ends during
  the wait exits 124.
- **With `-1` and no `--timeout`, a download that never ends holds the build
  open for ever**, whether an upstream or a process of the build's own keeps
  it running.

The key has no flag or environment variable, and applies to every driver.
Every command that reads the file refuses a value that is not one of these:

```
[warden] ERROR: [relay] trailing_download_timeout_seconds in /src/repo/warden.toml: "30s" is not a whole number of seconds
  To fix: set it to 0 (no wait, the default), a number of seconds such as 30, or -1 to wait until every download has ended
[warden] ERROR: [relay] trailing_download_timeout_seconds in /src/repo/warden.toml: -5 is not 0, -1 or a positive number of seconds
  To fix: set it to 0 (no wait, the default), a number of seconds such as 30, or -1 to wait until every download has ended
```

Each build with a wait says so, and `warden doctor` prints the same line:

```
[warden] At completion the relay waits up to 30s for downloads in progress ([relay] trailing_download_timeout_seconds in warden.toml)
[warden] At completion the relay waits for every download in progress to end, bounded only by --timeout ([relay] trailing_download_timeout_seconds in warden.toml)
```

## The container runtime

A container driver's runtime is its name, `finch`, `podman` or `docker`, and nothing
else sets it. The commands that check it, its errors, and finch's VM with `start_vm`,
are in the drivers' guide:
[The container runtime](https://github.com/buildwarden/buildwarden-driver-container/blob/main/docs/guide.md#the-container-runtime).

The old copy, `--driver container`, takes its runtime from `--runtime`, else
`WARDEN_CTR_CLI`, else `[driver.container] cli`. Unset, it is the first of finch,
podman and docker that answers; on macOS and Windows a finch whose VM is stopped is
used, and its VM started, only when none does.

## Driver Selection

When `driver` is empty (the default), warden uses the first driver of its preference list that fits the guest and this machine ([how warden picks a driver](drivers.md#how-warden-picks-a-driver)). Name one with `--driver`, `WARDEN_DRIVER` or `driver`; the first two may also give the path of a driver binary, which `driver` in a config file may not ([Drivers](drivers.md#where-a-driver-comes-from)).

The guest is `--guest`, else `WARDEN_GUEST`, else `[runtime] guest`. With none, it is this machine's own system as a virtual machine, or the first guest of the driver you named.

The preference list is the built-in one, `vz`, `hyperv`, `firecracker`, `qemu`, `finch`, `podman`, `docker`, unless you give your own. Each of these replaces the one before it whole:

1. `[drivers] prefer`;
2. `[drivers.guest.<os>] prefer`, for guests of that system;
3. `WARDEN_DRIVER_PREFER`, such as `WARDEN_DRIVER_PREFER=qemu,podman`.

A list holds driver names. An empty list, a path, a name no driver can have or a name given twice is an error that says where the list is, and so is a `[drivers.guest.<os>]` whose name is not a system in lower case, such as `Windows` or `linux/arm64`; a name of a driver that is not installed is passed over. A list is read only when no driver is named.

BuildWarden's drivers:

- `finch`, `podman`, `docker` — Unprivileged container of that runtime, with iptables isolation; the only ones that run container guests. No release has them ([Installation](../getting-started/installation.md#container-drivers-any-platform)); `container`, the old copy of all three, is used only when named, or in a list of yours
- `qemu` — Two-VM topology, cross-platform, requires `qemu-system-*`; the copy linked into warden runs on arm64 hosts only, so on x86-64 Linux it needs the driver's own `warden-driver-qemu`; no qemu driver runs on x86-64 Windows or an Intel Mac
- `vz` — macOS/arm64 only, uses Virtualization.framework; needs the driver
  `warden-driver-vz`, which `make build` builds and signs from source on an
  Apple Silicon Mac (a release has no vz driver, so `--driver vz` is not
  found there)
- `hyperv` — Windows, two-VM topology on Hyper-V with a host-only NAT switch
- `firecracker` — x86_64 Linux with KVM, two Firecracker microVMs on a network
  slot made by `sudo warden setup --driver firecracker`; no config keys of its own

### Driver registries

A driver registry is a set of files, served from an `https` address or kept in a
directory, that says which released drivers there are and where each one's file
is. Its format is
[specified](../concepts/seams.md), so anyone can run one. `warden driver
install`, `refresh`, `outdated` and `upgrade` ([CLI](cli.md#warden-driver-install))
read the registries that `WARDEN_REGISTRIES` names; no build reads one.

```sh
export WARDEN_REGISTRIES=https://registry.example.com/drivers
export WARDEN_REGISTRIES=/srv/warden-registry,https://registry.example.com/drivers
```

- There is no default: with the variable unset those commands stop and say so.
- With several, the first that has a driver's name is the only one asked for it.
  A registry that fails stops the command; the next one is not tried in its
  place.
- An address has to be `https`, and a directory absolute. The file
  behind an address may not redirect to one that is not `https`. Downloads go
  through the proxy `HTTPS_PROXY` names and trust the machine's CA certificates, or, in their place, those of
  `SSL_CERT_FILE` and `SSL_CERT_DIR`
  ([Corporate networks](corporate-networks.md#driver-registries)).
- A user and a password in an address, as in `https://ana:password@registry.example.com`,
  are used and never shown. Write `/ ? # @ ,` and `%` in them as `%2F %3F %23 %40 %2C`
  and `%25`.
- An address with an `@` elsewhere, as in `https://cdn.example.com/registry@1.2.0`,
  is used, and is never shown, since what comes before that `@` can be a password with
  a `/` in it. Every line, error and `--json` output names such a registry by its place
  in the list instead, as `registry 2`, and a file of it as
  `drivers/qemu.json of registry 2`. A directory with an `@` in its path has to be
  there. When the variable has an `@` in it, an error names a registry it refuses by
  its place too.
- A registry's file has 30 seconds to arrive and is at most 4 MiB. A driver's file
  may pause for a minute and take an hour. Nothing is retried.

Drivers are installed in one folder, one file for each driver:

| System | Folder, unless `WARDEN_DRIVER_DIR` names another |
|---|---|
| Linux | `$XDG_DATA_HOME/warden/drivers`, else `~/.local/share/warden/drivers` |
| macOS | `~/Library/Application Support/warden/drivers` |
| Windows | `%LOCALAPPDATA%\warden\drivers` |

Every command that looks up a driver looks there, after `PATH`
([Drivers](drivers.md#where-a-driver-comes-from)). Under `sudo` it is the folder
of the user who ran `sudo`, so that `sudo warden setup` runs the driver that
user's builds run. That means root then runs a program that user can replace. If
that is not acceptable on a machine, install no driver there: put its file, owned
by root, beside a `warden` owned by root.

`WARDEN_DRIVER_DIR` can name one folder for several users. warden does not
replace or remove a driver that your own build needs, but it does not check the
builds of other users, in either direction
([`warden driver install`](cli.md#warden-driver-install)).

No config file can say where drivers come from or where they are kept. A
`[drivers] registries` or `dir` key stops every command that picks a driver by the
file, with an error that names the variable to use, because a repository's
`warden.toml` could otherwise make warden run a program of the repository's
choice. For the same reason neither variable takes a relative path.

## Relay Image

This section is the old container driver's, `--driver container`. The drivers
`finch`, `podman` and `docker` run a pinned release of the new relay, build none
from source and refuse `"dev"`; what their `relay_image` names is in [their
guide](https://github.com/buildwarden/buildwarden-driver-container/blob/main/docs/guide.md#naming-an-image).

For release builds (`warden --version` shows a version tag), the relay is pulled as a pre-built container image. For development builds (`version = "dev"`), it's compiled from source.

Override with `[driver.container] relay_image` (or its old name `[runtime]
relay_image`), or `WARDEN_RELAY_IMAGE`, which replaces it (the old copy's
own errors still call the variable `WARDEN_IMAGE`, its earlier name):
- `"dev"` — force build from source (requires Go toolchain, and a `warden`
  run from its source tree: `dist/warden` after `make build`)
- `"ghcr.io/buildwarden/relay:v0.1.0"` — pin a specific version
- `""` — automatic (pull for releases, build for dev)

Any other value must be shaped like an image reference: one that starts with
`-` or holds a space or a control character (any character that does not
print, a right-to-left override or a zero-width space among them) would reach
the container runtime's command line as an option. It is refused, with the container
driver, by `build`, `shell` and `doctor` before anything is created:

```
[warden] ERROR: [driver.container] relay_image in /src/repo/warden.toml is "--volume=/:/host": not an image reference
  To fix: set it to an image reference such as ghcr.io/buildwarden/relay:v0.2.0 or to "dev", or remove it
```

Nothing more of a reference is checked: the runtime's own error says what is
wrong with a well-shaped one.
