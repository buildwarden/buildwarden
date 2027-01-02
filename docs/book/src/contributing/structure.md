# Project Structure

This repository holds `warden`, the agent `warden-io`, the collector, the kit for
writing a driver, and the libraries they share. The drivers and the relay are
programs of their own repositories:

| Program | Repository |
|---|---|
| The relay | [buildwarden-relay](https://github.com/buildwarden/buildwarden-relay) |
| The drivers `docker`, `podman` and `finch` | [buildwarden-driver-container](https://github.com/buildwarden/buildwarden-driver-container) |
| The driver `qemu` | [buildwarden-driver-qemu](https://github.com/buildwarden/buildwarden-driver-qemu) |
| The driver `vz` | [buildwarden-driver-vz](https://github.com/buildwarden/buildwarden-driver-vz) |
| The driver `hyperv` | [buildwarden-driver-hyperv](https://github.com/buildwarden/buildwarden-driver-hyperv) |
| The driver `firecracker` | [buildwarden-driver-firecracker](https://github.com/buildwarden/buildwarden-driver-firecracker) |

`warden` has no driver compiled in, and none is shipped beside it: it runs a
driver as a separate program, installed from a
[driver registry](../guide/cli.md).

```
buildwarden/
├── cmd/
│   ├── warden/             # The host's program: commands, flags and what they print
│   │   ├── main.go            # The root command, build and shell
│   │   ├── driver.go          # warden driver install / uninstall / refresh / outdated / upgrade
│   │   ├── driverlist.go, driverwhich.go # warden driver list / which
│   │   ├── driverflags.go     # Each driver's settings as flags and in the help
│   │   ├── host.go            # warden doctor and setup
│   │   ├── image.go, image_verify.go # warden image prepare / list / verify
│   │   ├── inspect.go         # warden inspect
│   │   └── clean.go           # warden clean
│   ├── collector/          # Standalone collector (third-party orchestrators)
│   │   └── main.go            # Claim a running relay, serve inputs, land outputs
│   ├── warden-io/          # Build-environment agent binary
│   │   ├── main.go            # Subcommands: initialize, fetch, post, trust
│   │   ├── initialize.go      # Full init: network, CA + bootstrap config, baseline, script, heartbeats
│   │   ├── baseline.go        # Always-on baseline: the relay's Java truststore, bazelrc, CA and default env
│   │   ├── trust_linux.go     # Exclusive and appended system trust, OpenSSL subject hash
│   │   ├── command.go         # Running a system's own tool, on macOS and Windows
│   │   ├── platform_darwin.go # macOS: trust check, keychain and cert.pem, network config
│   │   ├── platform_linux.go  # Linux: CA install, resolv.conf
│   │   └── platform_windows.go # Windows: cert store, network config
│   └── driver-release/     # What every driver's release does alike: the tag, a file's registry entry, licence texts
│       ├── main.go            # Commands, exit codes
│       ├── tag.go             # check-tag: the tag's form and its branch
│       ├── entry.go           # entry, check: an entry from describe or a given statement, held to its file
│       └── licenses.go        # licenses: Go's and each module's texts
├── internal/               # warden's own packages; no driver imports one
│   ├── config/                # What the configuration says
│   │   ├── config.go             # The file, its places, and the values resolved from it
│   │   ├── drivers.go            # The drivers warden knows by name, as data: which it prefers, and old key names
│   │   ├── former.go             # Keys at their former places, refused with the new one
│   │   ├── guest.go              # Guest specs: [vm:|container:]<os>[/<arch>]
│   │   ├── trailing.go           # The wait for downloads at a build's end
│   │   └── upstreamallow.go, upstreamca.go # The network a build may reach, the CA certificates it trusts
│   ├── drivers/               # Finding, choosing, installing and calling a driver
│   │   ├── lookup.go             # A driver's name to its program
│   │   ├── fit.go, select.go     # Which driver fits a guest on this host; the choice
│   │   ├── auto.go               # A driver that is not installed: asking the registry, installing for a build
│   │   ├── dir.go                # The folder drivers are installed in
│   │   ├── install.go, upgrade.go, inuse.go # Installing, upgrading, and what still needs a driver
│   │   ├── call.go, describe.go, peer.go # The driver contract: a call, describe, a build's run
│   │   ├── record.go, clean.go   # What a build leaves to clean up, and doing it
│   │   ├── host.go, image.go     # doctor and setup, image commands, asked of drivers
│   │   ├── ext.go                # A driver's own commands
│   │   ├── oldcontainer.go       # The retired name container and its settings, refused with the new ones
│   │   └── registry/             # The client side of driver registries
│   ├── build/                 # One build
│   │   ├── input.go              # What it builds: from flags, environment and configuration
│   │   ├── request.go            # The request the driver gets
│   │   ├── sequence.go           # The steps every driver's build takes
│   │   └── image.go, stage.go    # What the driver boots, and the staged input
│   ├── inspect/               # warden inspect: reading and printing a ledger
│   ├── console/               # The terminal: messages, colour, exit status
│   ├── wholefile/             # Writes a file whole or not at all
│   └── ledgertest/, wardentest/ # For tests: a small signed ledger; warden with the reference fake driver
├── bootstrap/              # The bootstrap config the executor fetches (trust policy)
│   └── bootstrap.go
├── collector/              # Collector library (relay's single output path + input source)
│   ├── collector.go           # HTTP handler: artifacts, captures, ledger, output, inputs
│   ├── signals.go             # ready / heartbeat / complete / status signalling
│   └── paths.go               # Shared artifact/context path safety rules
├── relaycfg/               # Claim protocol between orchestrator and relay
│   ├── relaycfg.go            # Serve/Claim: push config, return relay identity
│   ├── buildlink.go           # The claim's build_link and its validation
│   ├── upstreamallow.go       # The claim's upstream_allow and its validation
│   └── tunnel.go              # Host-initiated tunnel carrying the collector (HTTP/2)
├── driver/                 # The kit for writing a driver, and warden's session
│   ├── driver.go              # BuildRequest, BuildResult
│   ├── host.go                # Start, Host, RelayStarted: the build dialogue's Go types
│   ├── session.go             # Session: collector, claim, wait, output finalize
│   ├── hostlink.go            # Build-link checks every VM driver runs: host overlap, launcher stamps
│   ├── compress.go            # Zstd compression of ledger + CA cert
│   ├── envdesc.go             # DiskChain: what a build VM boots from, as an environment record
│   ├── subnet.go              # Address constants, utilities
│   ├── drivercmd/             # The driver contract for a Go driver: Main, Call, Setting, Resolve
│   ├── hostroots/             # The host's CA certificates that it trusts for TLS
│   ├── relaysource/           # The relay a driver runs: Get, shapes, binary entries, Check, Release, Resolve, CheckVMSize
│   ├── buildlink/             # The VM build link: default, parse, checks, claim and boot-arg renders, stamps
│   ├── resolvers/             # The host's DNS resolvers, for a relay VM's claim
│   ├── linuxguest/            # Linux guests: cloud-init seed, ISO9660 builder, cloud image download and cache
│   ├── winguest/              # Windows guests: seed disk, image preparation
│   ├── relayvm/               # Append a binary to a prebuilt initramfs as a cpio
│   └── script/                # Dockerfile-to-shell-script translator (container guests)
├── conformance/
│   └── driver/                # The driver contract's suite (driver-conformance), the reference
│                              #   fake (warden-driver-fake) and stubrelay
├── ledger/                 # Shared library: wire format, reader, verifier
│   └── ledger.go
├── specs/                  # The driver contract's specification; published in the book
│   ├── README.md             # Index, and where the other specifications are
│   ├── driver-contract/      # The driver contract: v1.md beside v1.schema.json (GLOBAL-08)
│   └── specs_test.go         # Tier-0: the contract, its schema and its book page agree; seams page refs match the pins
├── tools/
│   ├── conformance/          # Pins of the seam specifications (buildwarden/buildwarden-specs)
│   │   ├── <directory>/          # One Go module per specification: go.mod pins it, a tool directive names its command
│   │   ├── ledger/               # One Go module for the ledger format's ten directories: no command
│   │   ├── targets/              # Target files: the disk collector, warden as a registry client, warden-io
│   │   ├── conformance.sh        # make conformance: every pinned suite against each target
│   │   ├── pin-specs.sh          # make pin-specs: moves the pins and the seams page's refs together
│   │   └── check-pins.sh         # The conformance workflow's pin job: which versions and commits a pin may be at, and what it may replace
│   ├── native/               # Scripts the native machines run
│   │   └── released-files.sh     # A round's released files, built with on each host (testing.md)
│   └── tier1/                # Tier-1 static checks, run by make lint (own Go module; LINT-02)
│       ├── cmd/tier1/            # Entry point: flags, stages, exit codes
│       ├── diff/                 # Base, changed paths and lines, Tier1-Allow trailers
│       ├── rules/                # Rule index from docs/development/, rules.yaml self-check
│       ├── coupling/             # Path-set checks
│       ├── surface/              # Cobra flags and toml keys at base and HEAD
│       ├── analyzers/            # go/analysis passes for the executor
│       ├── golangci/             # Runs golangci.yml on changed lines, maps issues to rules
│       ├── rules.yaml            # Every automated rule: check, owner or follow-up
│       └── report.schema.json    # The -json output
├── docs/
│   ├── book/               # mdBook documentation (guide, concepts, contributing)
│   ├── design/             # Design documents of open work (draft or active)
│   └── development/        # Development standards (the rulebook) and the loop's profile
├── Dockerfile              # The environment BuildWarden builds itself in
├── Makefile                # build, test, lint
├── .goreleaser.yaml        # Release configuration
├── AGENTS.md               # Agent context: a map into docs/development and the book
└── CLAUDE.md               # Imports AGENTS.md for Claude Code
```

## Package Boundaries

- **`cmd/warden/`** — The host's program: its commands, their flags and what they print. What a command does is in `internal/`.
- **`internal/config/`** — What the configuration says: the file and its places, the values resolved from flags, environment and file, guest specs, and `drivers.go`, the one file that holds drivers by name, all of it data. Imports none of the packages below.
- **`internal/drivers/`** — Finds the driver `--driver` names, or picks the first that fits the guest and the host (a `warden-driver-<name>` program; one that is not installed it downloads from a driver registry), installs and upgrades drivers, and speaks the driver contract to one. May import `internal/config`.
- **`internal/drivers/registry/`** — The client side of a driver registry, as `driver-registry` in the specs repository gives it: a registry's base, its files and their schema (a copy that `make pin-specs` writes), an entry, the order of versions, the fetch of a driver with its digest, and warden's copies of the files. The one definition of an entry, a version and a digest here. `internal/drivers` and `cmd/driver-release` use it; no driver does.
- **`internal/build/`** — One build: what it builds, the request the driver gets, and the one sequence every driver's build goes through. May import both.
- **`internal/inspect/`** — `warden inspect`: reads a ledger and prints it. Imports none of the three.
- **`internal/console/`**, **`internal/wholefile/`** — Messages to the terminal and `warden`'s exit status; a file written whole or not at all, which `driver/` uses as well.
- **`internal/wardentest/`**, **`internal/ledgertest/`** — For tests only: `warden` set up with the reference fake driver, and small signed ledgers written without a relay.
- **`cmd/warden-io/`** — Build-environment agent, and the only thing the host puts in the build environment. Bootstraps itself from the relay (CA and trust policy, the baseline, the build script), runs the build, fetches context files, posts artifacts. Cross-compiled for linux (containers, QEMU VMs), darwin (VZ macOS VMs), and windows (QEMU and Hyper-V VMs).
- **`cmd/driver-release/`** — What the release of every driver does the same way, for the release workflow in the driver's own repository, which runs it at its kit pin as `go tool driver-release`: refuse a tag that releases nothing (`check-tag`), write a file's registry entry and hold an entry to its file (`entry`, `check`), and collect licence texts (`licenses`). No part of `warden` or of a driver.
- **`cmd/collector/`** — Standalone collector for third-party orchestrators: claims an already-running relay, serves inputs, lands outputs, exits with the build result.
- **`collector/`** — The host side of the relay's single output path and the source of its build inputs (artifacts, captures, ledger, build output, build script, bootstrap config, context).
- **`bootstrap/`** — The bootstrap config: the declarative trust policy the executor fetches from the relay (BOOT-05). Policy only; no paths, contents or commands. Run in-process by every driver (`driver.Session`) and standalone by `cmd/collector`.
- **`relaycfg/`** — The claim protocol: a relay boots unconfigured, the orchestrator pushes the per-build config over a host-initiated tunnel and receives the relay's identity (MITM CA cert + ledger key).
- **`driver/`** — The kit for writing a driver, and warden's session (`Session`: collector, claim, wait, output finalize). A driver is a program that speaks the driver contract (`specs/driver-contract/`), which warden's one build sequence runs. No driver is here: each is in its own repository, which pins this module at a version. An exported name that a driver uses is changed with that in mind.
- **`driver/drivercmd/`** — The driver contract for a driver written in Go: command dispatch, `describe` from the `Setting` declarations, a driver's registry statement for any host platform (`Describe.Statement`), reading the driver's configuration (`Resolve`), the result file and the run dialogue.
- **`driver/hostroots/`** — The CA certificates of this host that it trusts for TLS without a condition: a Linux bundle, a Mac's keychains through `/usr/bin/security`, or Windows' store and full list, held to Windows' own lists; and `ParseRoot`, the check for a malformed certificate, by its bytes as the relay reads them, which holds the configured ones too. `warden` and `cmd/collector` read them; `driver.Session` sends them and saves `upstream-roots.pem`. The rules for each system are in files that build everywhere, so their tests run everywhere; only `read_<os>.go` asks the system.
- **`driver/relaysource/`** — The relay a driver runs, in seam 8's vocabulary: shapes (`<name>/v<N>`) and binary entries (`binary:<os>/<arch>`); `Get`, which takes a release from a source (a directory, a manifest, one binary, or an `https` URL), resolves an entry, copies its files into the build's directory and checks them; a path or an image the user named; the `Check` that `relay_verify` configures, which `Relay.Verify` applies and nothing else; the `Release` interface of what a source carries, a single binary read by its header, the resolver that tries `relay_shapes` in order with no fallback; and `CheckVMSize`, the one check of the relay VM's memory and CPUs (`relay_memory_mb`, `relay_cpus`), with their defaults and floors, that every VM driver calls.
- **The kit boundary.** A driver may import, of this module, exactly `driver`, `driver/buildlink`, `driver/drivercmd`, `driver/linuxguest`, `driver/relaysource`, `driver/relayvm`, `driver/resolvers`, `driver/winguest`, `ledger` and `relaycfg`. No check enforces the list yet: the tier-1 check comes with the split into modules.
- **`conformance/driver/`** — The driver contract's conformance suite: its static tier runs under `make test`, its lifecycle tier with `make driver-conformance`, once per guest OS the driver lists (the qualification tier) or, with `--smoke`, five cases for the first; the reference fake and `stubrelay`.
- **`specs/driver-contract/`** — The driver contract's specification and its machine schema.
- **`ledger/`** — Shared wire format library. Binary ledger types, reader, verifier. Used by `warden inspect`, the drivers and the tests. The relay writes the format and shares no code with it.
- **`specs/`** — Documents, not code: the driver contract's, above, and an index that says where every other specification is. `docs/book/src/specs/` mirrors it with one-line includes. Its only Go files are tests.
- **`specs/specs_test.go`** — Besides the driver contract, holds the seams page to the pins: a tier-0 test fails when a row of `docs/book/src/concepts/seams.md` links a specification at a ref other than the version its module in `tools/conformance/` pins.
- **`tools/conformance/`** — Not part of any binary. Eight Go modules, one per specification with a conformance command kept in [buildwarden/buildwarden-specs](https://github.com/buildwarden/buildwarden-specs), each pinning one version of that specification and naming its conformance command, and a ninth, `ledger/`, that pins the ledger format's ten directories, which have none; the root module requires none of them. The pins are moved with `make pin-specs` and never with `go get`, and `make conformance` builds each pinned command from its own module and runs it against each target file in `tools/conformance/targets/`, which the `conformance` workflow does on every change to the disk collector, `warden`, `warden-io` or a pin. See [Component seams](../concepts/seams.md).

## Key Patterns

### Runtime model

Every driver follows one sequence: start a collector, boot the relay unconfigured,
claim it, isolate the build environment, deliver and start `warden-io`, and stream
everything back through the relay. The step-by-step pseudocode is in
[How It Works](../concepts/overview.md), and the bootstrap rules every driver
follows are in
[`docs/development/bootstrap.md`](https://github.com/buildwarden/buildwarden/blob/main/docs/development/bootstrap.md).

### Single-writer ledger

All ledger writes go through one writer in the relay, so records are strictly
ordered. The rule is RELAY-01 in the relay's
[`docs/rules.md`](https://github.com/buildwarden/buildwarden-relay/blob/program/componentization/docs/rules.md).

### Trust and the baseline

`warden-io initialize` installs the relay CA and a fixed baseline itself, from the
relay; support for a new tool goes in `cmd/warden-io/baseline.go` so it reaches
every driver. See [Trust and the Build Baseline](../concepts/baseline.md).

### The build link

VM drivers use one build link per build segment, `[vm] build_link` (default 100.127.255.252/30), defined once in `driver/buildlink` and delivered per build: the claim for the relay, the seed, kernel command line or the relay's DHCP lease for the guest.

### Transparent MITM

The relay generates per-host TLS certificates on the fly, signed by an ephemeral CA. The CA is installed into the build environment's trust store by warden-io during initialization.
