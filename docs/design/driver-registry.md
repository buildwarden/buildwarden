---
feature: driver-registry
status: draft
drivers: [container, qemu, vz, hyperv, firecracker]
seams: [driver-contract, driver-registry]
surfaces: [cli, config, output]
security_boundary: none
alters_relationships: true
design_review: required
native_validation: []
tier2_gaps: []
rules: [GLOBAL-08, GLOBAL-09, GLOBAL-10, GLOBAL-11, GLOBAL-12, ORCH-01, UX-01, UX-03, UX-04]
rule_changes: []
concepts: [driver-registry, driver-selection, guest-spec, micro-drivers, lazy-install, spec-version]
related: [platform-compatibility.md]
---

# Driver registry, selection and install

A first draft, from the 2026-12-14 discussion. It states the ideal user
experience and the formats behind it; it is not yet cut into items, and the
front matter above is a best guess until it is. Open questions are collected
at the end, and each is marked **(open)** where it arises.

## Problem

Drivers are becoming separate binaries in their own repositories
(componentization, Decision 4). `warden` finds one the way git finds a
subcommand, and that is all it does: the user must know which driver suits
their host and guest, fetch it, and fetch what it needs. The program reserves
a "driver index" (Decision 17, K5) whose only stated exit is "report and fetch
a newer release of one driver binary".

The experience wanted is that of a runtime manager such as `mise`:

- `warden build` on a fresh machine picks the driver that fits, says which,
  and fetches it if it is missing;
- an operator can turn fetching off, or install a fixed set ahead of time;
- a registry is a plain, specified, mirrorable thing, and BuildWarden's own
  is a default, not a root of trust (GLOBAL-12).

Three things make drivers unlike runtimes:

- a driver is usable only on the host platforms it is built for, and some
  (a cloud driver) are built for all of them;
- the guest asked for, with the host, often leaves one driver;
- a driver usually needs something `warden` does not ship: `finch`,
  `qemu-system-x86_64`, a Windows service.

## Summary of the design

1. A **guest spec** names what a build runs in: `[kind:]os[/arch]`.
2. A driver's `describe` states, statically, its **host**, the **guests** it
   runs, the **spec versions** it speaks and its **external** prerequisites.
   A **registry entry** is that statement plus a `location`.
3. **Selection** is a pure function of the request, the host, the preference
   list and those statements. It never falls through on a failure.
4. One driver is one set of prerequisites: the container driver is released
   as **micro-drivers** (`finch`, `podman`, `docker`) from one codebase.
5. A **registry** is a directory or URL of static JSON files, specified as a
   seam (`driver-registry`, in `buildwarden/buildwarden-specs`).
6. **Install** fetches a file into a managed directory, lazily by default.
7. A build's **script** is configured explicitly; a Containerfile is input to
   container guests only.

## Guest specs

```
guest-spec = [ kind ":" ] os [ "/" arch ]
kind       = "vm" | "container"
```

- A missing kind is `vm`: `linux` means `vm:linux`.
- A missing arch is the host's.
- With no guest asked for, the guest is the host's own platform as a VM. On
  an Apple Silicon Mac that is `vm:darwin/arm64`, which only `vz` runs, so
  `warden build` there selects `vz` with nothing configured.

The request comes from `--guest`, else `WARDEN_GUEST`, else `[runtime] guest`,
else the default above. `--guest-os` is replaced by `--guest` (Breaks).

`os` and `arch` use Go's names (`linux`, `darwin`, `windows`; `amd64`,
`arm64`), joined by `/` everywhere a platform is written.

## What a driver states

`describe` gains the fields selection needs and loses the ones they replace.
The example is the `finch` micro-driver on an Apple Silicon Mac:

```json
{
  "name": "finch",
  "version": "0.2.0",
  "spec_version": [1],
  "host": "darwin/arm64",
  "guests": ["container:linux/arm64"],
  "relay": {"forms": ["oci"], "spec_version": [1]},
  "external": {
    "executables": ["finch"],
    "instructions": "https://buildwarden.github.io/.../drivers/finch.html"
  }
}
```

| Field | Meaning |
|---|---|
| `name`, `version` | As today. `version` is semantic versioning without a `v` prefix, so that "newest" is defined |
| `spec_version` | The versions of the driver contract it speaks. Replaces `contract` |
| `host` | The one host platform this binary is built for |
| `guests` | The guest specs it runs on this host, each written in full (kind, os, arch); the first is what an explicit `--driver` with no guest asked for runs. Replaces `capabilities.guest_os`; `capabilities.vm` is "some guest is a `vm:`" |
| `relay` | The relay release forms it can launch and the versions of the relay release-forms specification (seam 8) it reads. Optional until seam 8 is written |
| `external` | Optional. What must be on the host that `warden` does not install |
| `external.executables` | Program names, each of which must be found on `PATH`. All of them: alternatives are separate drivers |
| `external.services` | Windows service names, each of which must be registered (not necessarily running) |
| `external.instructions` | A URL that says how to get them. Printed when an explicitly named driver's externals are missing |

**The term `spec_version`.** It always means the versions of the
specification that the object's own subject implements: in a driver's
statement, the driver contract; in a relay's entry, the relay release forms. A
reference to another component's specification is namespaced under that
component (`relay.spec_version`). It is always a list. The registry's own
file format is versioned by a different key, `registry_version`.

## Selection

Inputs: the guest spec asked for; the host platform; a driver named
explicitly (`--driver`, `WARDEN_DRIVER`, `[runtime] driver`), if any; the
preference list; the statements of installed drivers; and, when install is
`auto`, the cached registry.

A driver's statement comes from running `describe` when it is installed, and
from its registry entry when it is not. They are the same object, so the two
cases do not differ after this point.

A candidate **fits** when all of these hold:

1. it has a build (installed, or an entry) for the host platform;
2. the guest asked for is in its `guests`;
3. its `spec_version` shares a version with `warden`'s;
4. every `external.executables` name is on `PATH`, and every
   `external.services` name is registered.

Then:

- **A driver is named.** It is the only candidate. If it does not fit, the
  build stops with the criterion that failed; for criterion 4, the error names
  what is missing and prints `external.instructions`. No other driver is
  tried.
- **No driver is named.** The candidates are the preference list, in order,
  and the first that fits is selected. `warden` prints the selection and, with
  `--verbose`, each candidate passed over and why. If none fits, the error
  lists every candidate with its reason.
- **After selection there is no fall-through.** A selected driver whose
  `doctor` or probe fails is an error: it fit on paper and may not work as
  expected, and another driver is a different environment.

A driver that is not in the preference list is never selected by it, whatever
is installed. Installing a cloud driver does not make it a candidate.

`describe` therefore runs on candidates in preference order up to the
selected one, where today it runs on the selected driver only (DRV-38).

The built-in preference list is one list for every host, because criteria 1
and 2 do the per-host and per-kind work:

```
vz, hyperv, firecracker, qemu, finch, podman, docker
```

Native hypervisors come before `qemu`; the container runtimes keep the order
of today's detection.

`warden driver which [--guest <spec>]` prints what a build would select and
why, and runs nothing.

## Micro-drivers

A driver is one set of prerequisites. The container driver is three:
`finch`, `podman` and `docker`, each with its own `external.executables`. They
are released from `buildwarden/buildwarden-driver-container` as one binary per
host platform, and the registry has an entry per name that points at the same
file.

The contract already requires the file to be `warden-driver-<name>` and
`describe` to report that name (DRV-2, DRV-3). So the binary is multi-call: it
takes its name, and with it its runtime, from its own file name. Install
writes the downloaded file under the entry's name.

What this replaces:

- the container driver's own runtime detection ("the first of finch, podman
  and docker that answers within 3 seconds"). There is one selection
  mechanism, and it is `warden`'s;
- `--runtime`, `WARDEN_CTR_CLI` and `[driver.container] cli`;
- the name `container`, which is retired with no alias: the three may differ
  in subtle ways and are checked one by one (Breaks).

The same rule says when another driver splits: when its prerequisites differ
by variant, not otherwise.

### The Hyper-V service

The Hyper-V driver's privileged helper is its own binary, released apart from
the driver (Decision 4). It fits the same model:

- the `hyperv` entry lists it under `external.services`, so on a host where
  it is not registered, `hyperv` does not fit and the next candidate is
  tried, or, when `hyperv` was named, the error prints the instructions;
- registering it stays an elevated step the user runs. Install never
  elevates.

**(open)** Whether the registry also carries the service binary, as a
`companions` list on the driver's entry (files fetched beside the driver,
each a name and a `location`), so that the one elevated command has
everything it needs locally. The alternative is that the instructions say
where to download it.

## The registry

A registry is a base, which is an `https://` URL or a directory. A client
reads two kinds of file under it:

```
<base>/drivers.json           the names this registry has
<base>/drivers/<name>.json    every entry of one driver
```

```json
{
  "registry_version": 1,
  "name": "finch",
  "entries": [
    {
      "name": "finch", "version": "0.2.0", "spec_version": [1],
      "host": "darwin/arm64",
      "guests": ["container:linux/arm64"],
      "external": {"executables": ["finch"], "instructions": "https://..."},
      "location": "https://github.com/buildwarden/buildwarden-driver-container/releases/download/v0.2.0/warden-driver-container-darwin-arm64#sha256:87b9..."
    }
  ]
}
```

- **An entry is the driver's statement plus `location`.** A driver's release
  workflow makes it by running `describe` on the built binary and adding the
  location, so the two cannot disagree. After an install `warden` runs
  `describe` and refuses a driver whose statement is not its entry's.
- **`location`** is a URL, an absolute path, or a path relative to the file
  that holds the entry. A mirror with relative locations is a directory that
  can be copied whole. What it names is the driver's executable itself, not
  an archive.
- **The digest** is the location's fragment, `#sha256:<hex>`, and is
  optional. When it is present the downloaded file must match it or the
  install fails; when it is absent nothing is checked.
- **Uniqueness.** Within a name, at most one entry per `version` and `host`.
- **Entries are immutable**, except that one may gain `"yanked": "<reason>"`.
  A yanked entry is never chosen as "newest"; an install that names its
  version gets it, with the reason printed.
- **`relays/`** is reserved for the relay's registry, designed with seam 8.
  It shares these terms (`name`, `version`, `spec_version`, `location` and
  its digest, `yanked`) and adds its own: a relay entry is keyed by release
  form as well as platform, and a driver consumes it, not `warden`.

This client view is the specification. How a registry is put together is its
operator's business. BuildWarden's own is a repository of one file per entry,

```
drivers/<name>/<version>/<os>-<arch>.json
```

so that the file system enforces uniqueness, and a check on each submission
compiles the per-name files, requires a digest, and requires the location to
resolve to a file that matches it.

**Several registries** may be configured, in order. The first that has a
name owns that name: entries for it in later registries are not read, so a
public registry cannot supply a "newer" version of a privately named driver.

**The cache.** `warden` keeps a copy of each per-name file it has read. A
build reads the copy. The network is used only when a candidate is neither
installed nor in the cache, and by `warden driver refresh`. A build with its
driver installed contacts no registry, and nothing checks for updates on its
own.

## Install

```toml
[drivers]
prefer     = ["vz", "hyperv", "firecracker", "qemu", "finch", "podman", "docker"]
install    = "auto"        # auto | never
registries = ["<BuildWarden's registry>"]
dir        = ""            # default: the per-user data directory, warden/drivers
```

- **`auto`** (default): when the selected driver is not installed, `warden`
  fetches it, saying so on stderr before the download, and records the entry
  it came from in the build's `driver.json`.
- **`never`**: no registry is read. A candidate that is not installed does
  not fit; a named driver that is not installed is an error that prints the
  `warden driver install` line that would fetch it.
- **A fixed set** is `warden driver install <name>[@<version>]...`, run
  ahead of time, with `install = "never"`. Drivers placed beside `warden`
  or on `PATH` by any other means work as they do today.
- **Which version.** A named version is that version. Otherwise an installed
  driver is used as it is; nothing upgrades it implicitly. A driver being
  installed is the newest entry for the host that is not yanked, not a
  pre-release, and shares a `spec_version` with `warden`.
- **Install writes one file** and does nothing else: it does not elevate,
  register a service, or fetch a driver's externals.

Lookup (DRV-6) gains the managed directory, after `PATH` and before
`warden`'s own directory: what the user arranged on `PATH` still wins, and
`warden driver list` shows a managed driver that a `PATH` one shadows. A
request for `name@version` that lookup answers with another version is an
error that names the file found.

Commands:

| Command | Does |
|---|---|
| `warden driver list` | Installed drivers, where each was found, what shadows what (exists; gains versions and the managed directory) |
| `warden driver which [--guest <spec>]` | The selection a build would make, and why |
| `warden driver install <name>[@<version>]...` | Fetch into the managed directory |
| `warden driver uninstall <name>[@<version>]` | Remove from it |
| `warden driver refresh` | Re-read the cached registry files |
| `warden driver outdated` | Installed drivers with a newer fitting entry in the cache |
| `warden driver upgrade [<name>...]` | Install those |

## The build script

Translating a Containerfile into a script for a VM guest was not intended
and is removed. A Containerfile is the input of a `container:` guest; a
script is the input of a `vm:` guest.

A `vm:` build's script is required and explicitly configured. The highest of
these that is set is the script, used exclusively:

| Level | Where |
|---|---|
| command line | `--script <path>` |
| environment | `WARDEN_SCRIPT` |
| driver | `[build.driver.<name>] script` |
| guest OS | `[build.guest.<os>] script` |
| project | `[build] script` |

```toml
[build]
script = "build.sh"            # runs on linux and darwin guests alike

[build.guest.windows]
script = "build.ps1"

[build.driver.firecracker]
script = "build-minimal.sh"
```

With none set, a `vm:` build stops and names the five places. Default file
names that a project would not have to configure are a later discussion.

The per-guest and per-driver tables sit under `[build]`, not `[driver.<name>]`,
because a `[driver.<name>]` table holds the keys that driver declares
(DRV-C4), and the script is the orchestrator's.

**(open)** Whether a `container:` build's Containerfile becomes explicit in
the same way, or keeps today's discovery.

## Drivers

Every driver is reached (ORCH-01):

| Driver | Change |
|---|---|
| all | `describe` states `spec_version`, `host`, `guests`, `external`; drops `contract`, `capabilities.guest_os`, `capabilities.vm`, `capabilities.containerfile` |
| container | Becomes `finch`, `podman`, `docker`: one multi-call binary; its runtime detection and `cli` setting are removed |
| qemu | `external.executables`: the `qemu-system-*` and `qemu-img` it runs. No longer accepts a Containerfile, and with it the `FROM`-to-cloud-image resolution; its image comes from `--image` or `image prepare` |
| firecracker | `external.executables`: `firecracker` |
| vz | `guests`: `vm:darwin/arm64`. No externals |
| hyperv | `external.services`: its helper service |

The kit (`driver/drivercmd`) fills `host` from the build and derives the name
from the file name for a multi-call driver, so a driver built on it states
only `guests` and `external`.

## Defaults and overrides

| Default | Why it is the obvious one | Overridden by |
|---|---|---|
| Guest: the host's platform, as a VM | A build with nothing said builds for the machine it is on, in the stronger isolation | `--guest`, `WARDEN_GUEST`, `[runtime] guest` |
| Kind `vm`, arch the host's, in a partial spec | The same reasoning, per part | Writing the part |
| Driver: the first of the preference list that fits | It replaces the fixed default `container` | `--driver`, `WARDEN_DRIVER`, `[runtime] driver` |
| Preference list: the built-in one | Native hypervisor first; container order as today | `[drivers] prefer`, `WARDEN_DRIVER_PREFER`, replacing it whole |
| `install = "auto"` | A fresh machine works without a setup step | `[drivers] install`, `WARDEN_DRIVER_INSTALL` |
| Registries: BuildWarden's | A default source, not a preferred one (GLOBAL-12) | `[drivers] registries`, `WARDEN_REGISTRIES`, replacing it whole |
| Version: installed, else newest fitting | Nothing changes under a user unasked | `name@version` |

Named selections and fallbacks (GLOBAL-10, GLOBAL-11):

- **The preference list is a selection, not a fallback.** It is evaluated
  once, before anything runs, on static statements and on whether named
  programs and services exist. It is shown on every build. Nothing in it is
  triggered by a failure.
- **Registries are not merged.** The first that has a name owns it.
- **No fallback after selection**, as stated under Selection.

Verification on by default (GLOBAL-12): **one, for approval with this
design.** A digest in a `location` is enforced whenever it is present.
GLOBAL-12's default is that not even a digest the configured source supplies
is checked unless a design the human approved says otherwise; this design
says otherwise, for this digest. It is the operator's to omit: an entry
without a fragment is installed unchecked and is not second-class, and only
BuildWarden's own registry requires one of its submissions. No key,
signature or allow list is involved.

Configuration levels: `warden` reads one config file, and this design adds
none. A machine-wide or per-user preference is the environment variable, or
a config file named by `WARDEN_CONFIG`. **(open)**

## Rules

Relied on: GLOBAL-08 (the registry is a seam), GLOBAL-09 to GLOBAL-12 as
above, ORCH-01, UX-01, UX-03, UX-04.

The driver contract changes (it is unstable before 1.0):

| Requirement | Change |
|---|---|
| DRV-1 | `container` leaves, and `driver`'s new subcommands add nothing: names are unchanged otherwise |
| DRV-5 | From "there is no auto-detection" to: selection is the preference list as specified; a driver once selected is never replaced by another |
| DRV-6 | The managed directory, between `PATH` and the orchestrator's directory |
| DRV-11 | With no `--driver`, the scan also finds `--guest`, and the selection is the preference list's |
| DRV-36, DRV-37 | The new `describe` fields; `contract` becomes `spec_version` |
| DRV-38 | `describe` runs on candidates in order, up to the selected one |
| Reserved flags | `guest-os` becomes `guest` |

New: the specification `driver-registry` version 1 in
`buildwarden/buildwarden-specs`, with a schema for the per-name file and a
conformance check a registry operator can run on a directory.

## Tier-2 gaps

To be stated per item. Known now: lazy install and selection on each native
host (macOS, Windows with Hyper-V, Linux with KVM), and each of the three
container micro-drivers on each host it is released for.

## Breaks

| Removed or renamed | The error names |
|---|---|
| `--driver container`, `[runtime] driver = "container"` | `finch`, `podman`, `docker`, or leaving the driver unset with `--guest container:linux` |
| `--runtime`, `WARDEN_CTR_CLI`, `[driver.container] cli` | `--driver <runtime>` |
| `--guest-os <os>` | `--guest <spec>` |
| A Containerfile with a `vm:` guest | `--guest container:linux`, or a script and where to configure it |
| A `vm:` build with no script configured | The five places a script is set |
| `contract` in `describe` | n/a (drivers; the kit carries it) |
| The default build, formerly a Linux container | Not an error: the selection line on every build says what was chosen |

## Suggested order

Each step is useful alone, and none before the last needs a network:

1. Guest specs, the new `describe` fields and selection, over installed
   drivers only.
2. The explicit build script, and the Containerfile limited to container
   guests.
3. The container driver as micro-drivers.
4. The `driver-registry` specification and its conformance check.
5. The managed directory and `warden driver install`, against a directory
   registry.
6. BuildWarden's registry, the drivers' release workflows that submit to it,
   and `install = "auto"`.
7. The relay's registry, with seam 8.

## Open questions

1. **Companions.** Does a driver's entry carry extra files (the Hyper-V
   service binary) for install to fetch beside it?
2. **Containerfile.** Explicit like the script, or discovered as today?
3. **Config levels.** Is the environment enough for a machine-wide or
   per-user preference list, given `warden` reads one config file?
4. **The default on Linux and Windows hosts.** A bare `warden build` there
   now wants a VM driver, its externals, a base image and a script, where
   today it wants a container runtime and a Dockerfile. Is that the intended
   first-run experience, or should the default kind stay `container` where a
   host has no native guest of its own?
5. **Where BuildWarden's registry lives**: its repository and the URL built
   in as the default.
