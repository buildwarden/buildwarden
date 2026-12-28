---
feature: driver-registry
status: active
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

From the 2026-12-14 discussion, and approved by Jeff that day. It states the
ideal user experience and the formats behind it; it is not yet cut into
items, and the front matter above is a best guess until it is.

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
7. A build's **input** is configured explicitly: a Containerfile, or an image
   and a script. A Containerfile is input to container guests only.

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
`auto` and no installed driver fits, the registry.

A driver's statement comes from running `describe` when it is installed, and
from its registry entry when it is not. They are the same object, so the two
cases do not differ in what is asked of them. They differ in their turn: an
installed driver that fits comes before one that is only listed, whatever the
order of the list, so that a build an installed driver can run reads no
registry, and a new default does not replace the driver someone builds with.

A candidate **fits** when all of these hold:

1. it has a build (installed, or an entry) for the host platform;
2. the guest asked for is in its `guests`;
3. its `spec_version` shares a version with `warden`'s;
4. every `external.executables` name is on `PATH`, and every
   `external.services` name is registered.

Then:

- **A driver is named.** It is the only candidate: the installed one, else the
  registry's. If it does not fit, the
  build stops with the criterion that failed; for criterion 4, the error names
  what is missing and prints `external.instructions`. No other driver is
  tried.
- **No driver is named.** The candidates are the preference list, in order,
  and the first installed one that fits is selected. When none fits, the list
  is gone through again over the names that are not installed, with their
  registry entries, and the first that fits is selected. A registry that fails
  ends the selection there: no later name is tried in its place. `warden` prints the selection and, with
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
  in subtle ways and are checked one by one (Breaks). `warden` refuses the name,
  before any lookup, wherever a driver is named or listed.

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

The registry does not carry the service binary. Because it needs elevated
privileges to install, the user fetches and installs it as the driver's
instructions say.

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
  location, so the two cannot disagree. A file that cannot run on the machine
  that builds it has its entry made from the statement the same source gives
  for the file's platform (the kit's `Describe.Statement`, which `describe`
  itself is filled from). The kit's `driver-release` makes both. After an
  install `warden` runs `describe` and refuses a driver whose statement is
  not its entry's.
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
operator's business. BuildWarden's own is the repository
`buildwarden/buildwarden-registry`, one file per entry,

```
drivers/<name>/<version>/<os>-<arch>.json
```

so that the file system enforces uniqueness, and a check on each submission
compiles the per-name files, requires a digest, and requires the location to
resolve to a file that matches it. The compiled files are published from
that repository, and their URL is the built-in default registry; the exact
form (a branch or a pages site) is settled in the step that creates it.

**Several registries** may be configured, in order. The first that has a
name owns that name: entries for it in later registries are not read, so a
public registry cannot supply a "newer" version of a privately named driver.

**The cache.** `warden` keeps a copy of each per-name file it has read.
`install` reads the registry each time it runs; `outdated` and `upgrade` work
from the copies, and `refresh` renews them. A
build whose installed drivers fit contacts no registry, and nothing checks for
updates on its own. A build that needs a driver reads the registry, not the
copy: a download comes next, or nothing fits, and a copy would hide a newer
driver for ever.

## Install

```toml
[drivers]
prefer     = ["vz", "hyperv", "firecracker", "qemu", "finch", "podman", "docker"]
install    = "auto"        # auto | never

[drivers.guest.windows]    # optional: the list for one guest OS
prefer     = ["qemu", "hyperv"]
```

`[drivers] prefer` is the list for every guest. `[drivers.guest.<os>] prefer`
replaces it whole for builds whose guest is that OS; the two are not merged.

- **`auto`** (default): when the selected driver is not installed, `warden`
  fetches it, saying so on stderr before the download, and records the entry
  it came from in that build's `driver.json`. Only the commands that put a
  driver to work do this: `build`, `shell`, `setup` and `image prepare`. The
  driver is checked against its entry first, so none is fetched that the
  machine cannot use. Under `sudo` nothing is fetched.
- **`never`**: no registry is read. A candidate that is not installed does
  not fit; a named driver that is not installed is an error that prints the
  `warden driver install` line that would fetch it.
- **A fixed set** is `warden driver install <name>[@<version>]...`, run
  ahead of time, with `install = "never"`. Drivers placed beside `warden`
  or on `PATH` by any other means work as they do today.
- **Which version.** A named version is that version. Otherwise an installed
  driver is used as it is; nothing upgrades it implicitly. A driver being
  installed is the newest entry for the host that is not yanked and shares a
  `spec_version` with `warden`. Pre-releases count only for a `warden` that is
  itself a pre-release or built from source.
- **Install writes one file** and does nothing else: it does not elevate,
  register a service, or fetch a driver's externals. One version of a driver is
  installed at a time, and a driver's file is not replaced or removed while a
  build of the same user uses it or `warden clean` still needs it. The builds of
  other users are not checked: the guide and the commands' help say so for a
  directory that several users share.

**Where drivers come from and where they are kept is set by the environment
only**: `WARDEN_REGISTRIES`, the registries in order, and `WARDEN_DRIVER_DIR`, the
managed directory, by default the user's data directory, `warden/drivers`. A
config file that has `[drivers] registries` or `[drivers] dir` is refused with the
variable's name, because `warden.toml` may come with the repository being built,
and either key would let that repository choose a program that runs on the host.
Under `sudo` the managed directory is that of the user who ran it. The default
registry is BuildWarden's; the variable replaces it whole, also when it is set
and empty, which is no registry.

Lookup (DRV-6) has the managed directory after `PATH` and before
`warden`'s own directory: what the user arranged on `PATH` still wins, and
`warden driver list` shows a managed driver that a `PATH` one shadows. The
old copies of the drivers that this repository still builds are not looked up. A
request for `name@version` that lookup answers with another version is an
error that names the file found.

Commands:

| Command | Does |
|---|---|
| `warden driver list` | Installed drivers, where each was found, what shadows what, and their versions |
| `warden driver which [--guest <spec>]` | The selection a build would make, and why |
| `warden driver install <name>[@<version>]...` | Fetch into the managed directory |
| `warden driver uninstall <name>[@<version>]` | Remove from it, and say what the name then runs |
| `warden driver refresh` | Re-read the cached registry files |
| `warden driver outdated` | Installed drivers with a newer fitting entry in the cache |
| `warden driver upgrade [<name>...]` | Install those |

## The build input

Translating a Containerfile into a script for a VM guest was not intended
and is removed, and so is finding a build's input by looking for files. A
build's input is configured explicitly, in one of two forms:

| Form | Keys | Guests that take it |
|---|---|---|
| A Containerfile | `dockerfile` | `container:` |
| An image and a script | `image`, `script` | `container:` and `vm:` |

For a `container:` guest the image is an OCI image reference and the script
runs in it; for a `vm:` guest the image is the base disk image: a name that the
driver lists (`capabilities.images`), which is prepared when it is missing, or a
file (vz: or a URL), as `warden image prepare` prints one.

Each key may be set at five levels, and the highest level that sets any of
the three is the build's input, used exclusively: nothing of a lower level's
input is kept beside it.

| Level | Where |
|---|---|
| command line | `--dockerfile`, `--image`, `--script` |
| environment | `WARDEN_DOCKERFILE`, `WARDEN_IMAGE`, `WARDEN_SCRIPT` |
| driver | `[build.driver.<name>]` |
| guest OS | `[build.guest.<os>]` |
| project | `[build]` |

```toml
[build]
script = "build.sh"            # runs on linux and darwin guests alike

[build.guest.windows]
script = "build.ps1"

[build.driver.docker]
dockerfile = "Dockerfile"
```

- A level that sets both `dockerfile` and `script` is an error that names
  it, and so is one that sets `dockerfile` and `image` (a Containerfile's image
  is its `FROM`) or `image` alone.
- A build with no input at any level stops and names the levels.
- A Containerfile that reaches a `vm:` guest is an error with the two fixes:
  `--guest container:<os>`, or an image and a script.
- A level may set `script` alone for a `vm:` guest; the image is then the
  driver's default one, as today. For a `container:` guest it is an error: the
  container driver has no default image.
- Every build prints the input it uses, where it was set, and the lower levels
  that are set and not used.
- `warden build` and `warden shell` take the context directory, not a file.

`WARDEN_IMAGE`, which named the container driver's relay image, is the build's
image here, and `WARDEN_RELAY_IMAGE` takes its old meaning.

Default file names that a project would not have to configure are a later
discussion.

The per-guest and per-driver tables sit under `[build]`, not `[driver.<name>]`,
because a `[driver.<name>]` table holds the keys that driver declares
(DRV-C4), and the build's input is the orchestrator's. "Project" here means
the top level of the one config file `warden` reads: the levels are sections
of that file, and no second file is added.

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
| Preference list: the built-in one | Native hypervisor first; container order as today | `[drivers] prefer`, then `[drivers.guest.<os>] prefer`, then `WARDEN_DRIVER_PREFER`, each replacing it whole |
| Build input: none | Nothing is discovered; a build with no input stops | The five levels of The build input |
| `install = "auto"` | A fresh machine works without a setup step | `[drivers] install`, `WARDEN_DRIVER_INSTALL` |
| Registries: BuildWarden's | A default source, not a preferred one (GLOBAL-12) | `WARDEN_REGISTRIES`, replacing it whole; no config key |
| Managed directory: the user's data directory | Needs no privileges, and survives a cleared cache | `WARDEN_DRIVER_DIR`; no config key |
| Version: installed, else newest fitting | Nothing changes under a user unasked | `name@version` |

Named selections and fallbacks (GLOBAL-10, GLOBAL-11):

- **The preference list is a selection, not a fallback.** It is evaluated
  once, before anything runs, on static statements and on whether named
  programs and services exist. It is shown on every build. Nothing in it is
  triggered by a failure.
- **Registries are not merged.** The first that has a name owns it.
- **No fallback after selection**, as stated under Selection.

Verification on by default (GLOBAL-12): **one, approved with this design
on 2026-12-14.** A digest in a `location` is enforced whenever it is present.
GLOBAL-12's default is that not even a digest the configured source supplies
is checked unless a design the human approved says otherwise; this design
says otherwise, for this digest. It is the operator's to omit: an entry
without a fragment is installed unchecked and is not second-class, and only
BuildWarden's own registry requires one of its submissions. No key,
signature or allow list is involved.

Configuration levels: `warden` reads one config file, and this design adds
none. Its levels are sections of that file: the top level, a guest OS's
section, a driver's section.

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
| `container` as a driver's name: `--driver`, `WARDEN_DRIVER`, `[runtime] driver`, a preference list | `finch`, `podman`, `docker`, or leaving the driver unset with `--guest container:linux` |
| `qemu`, `hyperv` and `firecracker` compiled into `warden`, and `vz` beside it | Not an error: the first build downloads the driver, and says so |
| `--runtime`, `WARDEN_CTR_CLI`, `[driver.container] cli`, with `finch`, `podman` or `docker` | `--driver <runtime>` |
| `[driver.container] relay_image` and the relay's keys, with one of the three | The key in `[driver.<name>]` |
| `[driver.container] start_finch_vm`, with one of the three | `[driver.finch] start_vm` |
| `[build.driver.container]`, with one of the three, where the input would come from it or a lower level | `[build.driver.<name>]`, or `[build]` |
| A container build with none of the three installed | Not an error: the first whose runtime is there is downloaded |
| `--guest-os <os>` | `--guest <spec>` |
| A Containerfile with a `vm:` guest | `--guest container:linux`, or a script and where to configure it |
| A build whose input was discovered (`Dockerfile`, `Containerfile`, `build.sh` or `build.ps1` in the directory) | The levels at which an input is set |
| `warden build <file>` | The directory, and `--dockerfile` or `--script` for the file |
| `WARDEN_IMAGE` as the relay's image | `WARDEN_RELAY_IMAGE`, when `WARDEN_IMAGE` is set with no script; else the build's `input:` line shows `WARDEN_IMAGE` used or not used |
| `contract` in `describe` | n/a (drivers; the kit carries it) |
| The default build, formerly a Linux container | Not an error: the selection line on every build says what was chosen |

## Suggested order

Each step is useful alone, and none before the last needs a network:

1. Guest specs, the new `describe` fields and selection, over installed
   drivers only.
2. The explicit build input, and the Containerfile limited to container
   guests.
3. The container driver as micro-drivers.
4. The `driver-registry` specification and its conformance check.
5. The managed directory and `warden driver install`, against a directory
   registry.
6. BuildWarden's registry, the drivers' release workflows that submit to it,
   and `install = "auto"`.
7. The relay's registry, with seam 8.

## Open questions

None from the discussion so far. Settled on 2026-12-14: the default guest is
the host's platform as a VM on every host; the preference list and the build
input have levels inside the one config file; a Containerfile is explicit and
is one of two input forms; the registry carries no companion files; and
BuildWarden's registry is `buildwarden/buildwarden-registry`.
