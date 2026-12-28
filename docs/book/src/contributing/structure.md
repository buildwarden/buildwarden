# Project Structure

```
buildwarden/
├── cmd/
│   ├── relay/              # Relay binary (thin mode-based main)
│   │   ├── main.go            # CLI flags, mode detection, per-mode claim start steps
│   │   ├── mode_host.go       # Host mode: FD ingress via gvisor netstack, built at the claim
│   │   ├── vmlink.go          # vm mode: address the build interface from the claim
│   │   ├── buildif_linux.go   # ...over rtnetlink (stub elsewhere: vm mode needs Linux)
│   │   ├── dhcp.go            # The stateless DHCP answer both modes share
│   │   ├── dhcp_vm.go         # vm mode's responder; dhcp_vm_linux.go binds it to the build interface
│   │   ├── chanlistener.go    # Channel-based net.Listener (for host mode)
│   │   ├── ingress_fd.go      # gvisor netstack: Ethernet frames → TCP/UDP
│   │   └── ingress_dhcp.go    # Host mode's DHCP framing around dhcp.go
│   ├── warden-driver-container/ # The container driver's binary: drivercmd.Main(container.Driver()); frozen
│   ├── warden-driver-vz/   # The vz driver's binary: drivercmd.Main(vz.Command()); cgo and signed on darwin/arm64; frozen
│   │   ├── main.go
│   │   └── main_darwin_arm64.go # Locks the main thread for Virtualization.framework
│   ├── warden/             # Host binary (CLI + driver dispatch)
│   │   ├── main.go            # Cobra commands: build, shell
│   │   ├── config.go          # Config loading (TOML), runtime detection, validation
│   │   ├── input.go           # What a build builds: resolved from flags, environment, config
│   │   ├── guestspec.go       # Guest specs: [vm:|container:]<os>[/<arch>]
│   │   ├── driverfit.go       # Which driver fits a guest on this host (the rule)
│   │   ├── driversel.go       # Selects the driver of a command, named or picked
│   │   ├── driverauto.go      # A driver that is not installed: asking the registry, installing for a build
│   │   ├── oldcontainer.go    # The name container, refused, and the old driver's settings
│   │   ├── driverwhich.go     # warden driver which
│   │   ├── driverdir.go       # The folder drivers are installed in, the registries, the config keys refused
│   │   ├── driverinstall.go   # warden driver install / uninstall
│   │   ├── driverupgrade.go   # warden driver refresh / outdated / upgrade
│   │   ├── driverinuse.go     # Whether a build, or a cleanup, still needs an installed driver
│   │   ├── host.go            # warden doctor, setup, hyperv service
│   │   ├── image.go           # warden image prepare / list (all drivers)
│   │   ├── inspect.go         # warden inspect (subcommand registration)
│   │   ├── inspect_impl.go    # warden inspect (implementation)
│   │   ├── clean.go           # warden clean
│   │   └── output.go          # Colored terminal output
│   ├── collector/          # Standalone collector (third-party orchestrators)
│   │   └── main.go            # Claim a running relay, serve inputs, land outputs
│   ├── warden-io/          # Build-environment agent binary
│   │   ├── main.go            # Subcommands: initialize, fetch, post, trust
│   │   ├── initialize.go      # Full init: network, CA + bootstrap config, baseline, script, heartbeats
│   │   ├── baseline.go        # Always-on baseline: Java truststore, bazelrc, CA and default env
│   │   ├── jks.go             # Minimal JKS writer (matches keytool byte for byte)
│   │   ├── trust_linux.go     # Exclusive system trust, OpenSSL subject hash
│   │   ├── platform_darwin.go # macOS: keychain CA install, network config
│   │   ├── platform_linux.go  # Linux: CA install, resolv.conf
│   │   └── platform_windows.go # Windows: cert store, network config
│   ├── driver-release/     # What every driver's release does alike: the tag, a file's registry entry, licence texts
│   │   ├── main.go            # Commands, exit codes
│   │   ├── tag.go             # check-tag: the tag's form and its branch
│   │   ├── entry.go           # entry, check: an entry from describe or a given statement, held to its file
│   │   └── licenses.go        # licenses: Go's and each module's texts
│   ├── warden-pause/       # Container driver's namespace holder (blocks until signalled); frozen
│   │   └── main.go
│   └── warden-vmnet/       # macOS vmnet.framework helper (C, for future use)
│       └── main.c
├── relay/                  # Relay library (core logic)
│   ├── relay.go               # Config, Start(), MITM proxy, input/artifact handlers
│   ├── collector_client.go    # Streams outputs to / pulls inputs from the collector
│   ├── dns.go                 # DNS server (UDP, forwards upstream)
│   ├── proxy.go               # HTTP/HTTPS MITM, SSRF filter, TLS cert generation
│   ├── ledger.go              # Ledger writer (single-writer channel pattern)
│   ├── heartbeat.go           # Forwards guest heartbeats to the collector; completion
│   ├── controlplane.go        # Control plane HTTP (/health, /ca.pem, /v1/output, /v1/complete)
│   ├── capture.go             # Payload capture (streamed to the collector)
│   └── fair.go                # Fair scheduling for concurrent connections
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
├── driver/                 # The kit for drivers, and the drivers; warden's session
│   ├── driver.go              # BuildRequest, BuildResult
│   ├── host.go                # Start, Host, RelayStarted: the build dialogue's Go types
│   ├── drivercmd/             # The driver contract for a Go driver: Main, Call, Setting, Resolve
│   ├── hostroots/             # The host's CA certificates that it trusts for TLS
│   ├── registry/              # The client side of driver registries: reads a registry's files, picks an entry, fetches the driver
│   ├── relaysource/           # The relay a driver runs: Get, shapes, binary entries, Check, Release, Resolve, CheckVMSize
│   ├── session.go             # Shared Session: collector, claim, wait, output finalize
│   ├── hostlink.go            # Build-link checks every VM driver runs: host overlap, launcher stamps (a file, or embedded)
│   ├── buildlink/             # The VM build link: default, parse, checks, claim and boot-arg renders, stamps
│   ├── compress.go            # Zstd compression of ledger + CA cert (all drivers)
│   ├── envdesc.go             # DiskChain: what a build VM boots from, as an environment record
│   ├── hostutil.go            # Host-side helpers; GuestBinary and ModuleRoot, the frozen copies' lookups
│   ├── subnet.go              # Address constants, utilities
│   ├── container/             # Container driver (iptables isolation); frozen
│   │   ├── command.go            # Driver(): probe, run, reap, doctor, clean, attach
│   │   ├── runtime.go            # The runtime: finch, podman or docker, and detection
│   │   ├── container.go          # Run/Attach: holder, sidecar, create, copy, start
│   │   ├── network.go            # The per-build network: allocation and its check
│   │   ├── images.go             # Holder + sidecar images: by digest, or built for dev
│   │   ├── images/               # holder.Containerfile, netns.Containerfile
│   │   └── environment.go        # OCI manifest extraction, environment record
│   ├── qemu/                  # QEMU driver (cross-platform VM), linked; frozen
│   │   ├── driver.go             # Run: prepare, boot relay VM, boot build VM, wait
│   │   ├── vm.go                 # QEMU subprocess management (relay VM + build VM args)
│   │   ├── seedfat.go            # FAT seed image for Windows guests
│   │   ├── windows.go            # Windows guest support
│   │   ├── winacq.go             # Windows media acquisition + unattended install
│   │   └── autounattend.go       # Autounattend.xml generation
│   ├── vz/                    # VZ driver (macOS Apple Silicon); frozen
│   │   ├── command.go            # The driver's commands for the kit: describe, run, doctor, image prepare/list/verify
│   │   ├── reap.go               # The state file and reap: the run process, the relay, the work directories
│   │   ├── procs_darwin.go       # The process table reap reads (sysctl); procs_other.go refuses elsewhere
│   │   ├── driver.go             # StartBuild: host relay, boot macOS VM, wait
│   │   ├── image.go              # IPSW restore, image preparation, personalization
│   │   ├── network.go            # Socketpair networking for build VM
│   │   ├── vm.go                 # VM lifecycle helpers
│   │   ├── vz_darwin_arm64.go    # Virtualization.framework CGo bindings (darwin/arm64, cgo)
│   │   ├── vz_darwin.h           # Objective-C header
│   │   ├── vz_darwin_arm64.m     # Objective-C implementation
│   │   └── vz_stub.go            # Stub for every build without the bindings (incl. darwin/arm64 without cgo)
│   ├── hyperv/                # Hyper-V driver (Windows)
│   │   ├── driver.go             # StartBuild: boot relay VM + build VM, claim, wait
│   │   ├── setup.go              # warden setup: durable switches + NAT
│   │   ├── doctor.go             # warden doctor preflight
│   │   ├── service.go            # Privileged helper service (network standup)
│   │   ├── evalimage.go          # Windows Server eval VHD fetch + pin
│   │   └── relayvm.go            # Relay VM lifecycle
│   ├── firecracker/           # Firecracker driver (x86_64 Linux with KVM), linked; frozen
│   │   ├── driver_linux.go       # StartBuild: slot, relay VM + claim, build VM, wait, teardown
│   │   ├── deliver_linux.go      # Both delivery paths: raw rootfs + CIDATA seed, or direct boot
│   │   ├── vm.go, vm_linux.go    # Firecracker config JSON; --no-api process start, pids
│   │   ├── slots.go              # Slot naming, addresses, the setup command list
│   │   ├── slots_linux.go        # Slot locking and stale-VMM reaping
│   │   ├── setup.go, doctor.go   # warden setup / doctor --driver firecracker
│   │   ├── posture.go            # Firewall posture refusals, upstream resolver selection
│   │   ├── images.go, gpt.go     # qemu-img gate + raw conversion cache; GPT root finder
│   │   ├── wait.go               # Exit ordering: build VM exit, completion grace
│   │   ├── clean.go              # warden clean: orphaned VMMs, stale work dirs
│   │   └── driver_other.go       # Stub for non-Linux hosts
│   ├── linuxguest/            # Linux guest family (qemu, firecracker)
│   │   ├── seed.go               # Cloud-init NoCloud seed (runcmd tail per driver), from warden-io's bytes or, for the frozen copies, a lookup
│   │   ├── seediso.go            # ISO9660 seed image builder
│   │   └── images.go             # Cloud image resolution + download + caching
│   ├── relayvm/               # Relay VM lifecycle shared by qemu and firecracker
│   │   ├── assets.go             # Boot asset lookup (beside warden, then the tools output), for the frozen copies
│   │   └── initrd.go             # Append a binary to a prebuilt initramfs as a cpio
│   └── script/                # Dockerfile-to-shell-script translator (container guests)
│       └── translate.go          # COPY expanded against the context on the host
├── conformance/
│   └── driver/                # The driver contract's suite (driver-conformance), the reference
│                              #   fake (warden-driver-fake) and stubrelay
├── ledger/                 # Shared library: wire format, reader, verifier
│   └── ledger.go
├── specs/                  # Ledger format specs, versioned (RELAY-05); published in the book
│   ├── README.md             # Index: layout, $id -> file table, $id policy
│   ├── build-ledger/v1.md    # Wire format (prose only)
│   ├── driver-contract/      # The driver contract: v1.md beside v1.schema.json (GLOBAL-08)
│   ├── metadata-<name>/      # A record metadata schema: v<N>.md beside v<N>.schema.json
│   ├── environment-<type>/   # A signed environment payload: v<N>.md beside v<N>.schema.json
│   └── specs_test.go         # Tier-0: relay header, schemas and book mirror agree; seams page refs match the pins
├── tools/
│   ├── conformance/          # Pins of the seam specifications (buildwarden/buildwarden-specs)
│   │   ├── <directory>/          # One Go module per specification: go.mod pins it, a tool directive names its command
│   │   ├── targets/              # Target files: the relay in each mode and as an image, the disk collector, warden as a registry client
│   │   ├── conformance.sh        # make conformance: every pinned suite against each target
│   │   ├── pin-specs.sh          # make pin-specs: moves the pins and the seams page's refs together
│   │   └── check-pins.sh         # The conformance workflow's pin job: release tags only, no replace line
│   ├── relay-vm/              # Relay VM assets (Alpine + kernel)
│   │   ├── build-initramfs.sh    # Build the prebuilt relay initramfs
│   │   ├── init                  # ONE relay VM init script (qemu, hyperv, firecracker)
│   │   └── hyperv/               # Hyper-V UKI boot-disk build (/sbin/relay baked in)
│   │       └── build.sh
│   ├── firecracker-vm/       # Firecracker boot assets (x86_64); frozen
│   │   ├── build-kernel.sh       # Pinned 6.1 guest kernel (vmlinux) for both VMs
│   │   ├── kernel-required.config # Options that must be built in (checked by a test)
│   │   ├── build-initramfs.sh    # Direct-boot base initramfs (busybox + launcher)
│   │   ├── init                  # Direct-boot launcher (exec warden-io initialize)
│   │   └── slots.sh              # Hand-made slots for debugging (warden setup does this)
│   ├── build-vm/             # Build VM initramfs builder (direct-boot testing); frozen
│   │   ├── build-initramfs.sh
│   │   └── init                  # Build VM init script (exec warden-io initialize)
│   ├── vz-image-prep/        # Standalone VZ image preparation tools; frozen
│   │   ├── personalize.go        # 4-phase macOS image prep pipeline
│   │   ├── netfwd.go             # Transparent TCP/UDP forwarder (image prep)
│   │   └── uv-build-test.go      # End-to-end build validation
│   ├── win-image-prep/       # Windows image preparation notes/tools; frozen
│   │   └── README.md
│   ├── tier1/                # Tier-1 static checks, run by make lint (own Go module; LINT-02)
│   │   ├── cmd/tier1/            # Entry point: flags, stages, exit codes
│   │   ├── diff/                 # Base, changed paths and lines, Tier1-Allow trailers
│   │   ├── rules/                # Rule index from docs/development/, rules.yaml self-check
│   │   ├── coupling/             # Path-set checks
│   │   ├── surface/              # Cobra flags and toml keys at base and HEAD
│   │   ├── analyzers/            # go/analysis passes for the relay and the executor
│   │   ├── golangci/             # Runs golangci.yml on changed lines, maps issues to rules
│   │   ├── rules.yaml            # Every automated rule: check, owner or follow-up
│   │   └── report.schema.json    # The -json output
├── docs/
│   ├── book/               # mdBook documentation (guide, concepts, contributing)
│   ├── design/             # Design documents of open work (draft or active)
│   └── development/        # Development standards (the rulebook) and the loop's profile
├── Dockerfile.relay        # Multi-arch relay container image
├── Makefile                # build, test, lint, codesign of the vz driver
├── .goreleaser.yaml        # Release configuration
├── AGENTS.md               # Agent context: a map into docs/development and the book
└── CLAUDE.md               # Imports AGENTS.md for Claude Code
```

## Package Boundaries

- **`cmd/warden/`** — Host-side binary. CLI, driver dispatch, config, inspect, image management, doctor/setup. Finds the driver `--driver` names, or picks the first that fits the guest and the host (a `warden-driver-<name>` binary; one that is not installed it downloads from a driver registry) and runs every build through one build sequence.
- **`cmd/warden-io/`** — Build-environment agent, and the only thing the host puts in the build environment. Bootstraps itself from the relay (CA and trust policy, the baseline, the build script), runs the build, fetches context files, posts artifacts. Cross-compiled for linux (containers, QEMU VMs), darwin (VZ macOS VMs), and windows (QEMU and Hyper-V VMs).
- **`cmd/warden-pause/`** — The container driver's namespace holder: owns the build's network namespace while it is isolated, and does nothing else. Frozen: no change, fixes and security fixes included, until a later step removes it; the driver is developed in [buildwarden/buildwarden-driver-container](https://github.com/buildwarden/buildwarden-driver-container).
- **`cmd/driver-release/`** — What the release of every driver does the same way, for the release workflow in the driver's own repository, which runs it at its kit pin as `go tool driver-release`: refuse a tag that releases nothing (`check-tag`), write a file's registry entry and hold an entry to its file (`entry`, `check`), and collect licence texts (`licenses`). No part of `warden` or of a driver.
- **`cmd/relay/`** — Relay binary. Thin mode-based main that selects container/vm/host mode and calls into the `relay/` library. Cross-compiled for linux (container/VM relay) or built natively (host-mode relay for VZ).
- **`cmd/collector/`** — Standalone collector for third-party orchestrators: claims an already-running relay, serves inputs, lands outputs, exits with the build result.
- **`relay/`** — Relay library. All core logic: DNS, HTTP/HTTPS MITM proxy, ledger writer, control plane, heartbeat, fairness scheduling, capture. Keeps no build state on disk; streams every output to, and pulls every input from, the collector. Used by `cmd/relay/` in all modes.
- **`collector/`** — The host side of the relay's single output path and the source of its build inputs (artifacts, captures, ledger, build output, build script, bootstrap config, context).
- **`bootstrap/`** — The bootstrap config: the declarative trust policy the executor fetches from the relay (BOOT-05). Policy only; no paths, contents or commands. Run in-process by every driver (`driver.Session`) and standalone by `cmd/collector`.
- **`relaycfg/`** — The claim protocol: a relay boots unconfigured, the orchestrator pushes the per-build config over a host-initiated tunnel and receives the relay's identity (MITM CA cert + ledger key).
- **`cmd/warden-driver-container/`** — The container driver as a binary that speaks the driver contract, which `make build` writes to `dist/old/` for this repository's tests; warden does not look it up. Frozen: no change, fixes and security fixes included, until a later step removes it; the driver is developed in [buildwarden/buildwarden-driver-container](https://github.com/buildwarden/buildwarden-driver-container).
- **`cmd/warden-driver-vz/`** — The vz driver as a binary that speaks the driver contract. It is the one program built with cgo and signed with the virtualization entitlement, by `make build` on darwin/arm64 only; elsewhere it compiles with stub bindings, for tests and lint. `cmd/warden` imports nothing under `driver/vz`. Frozen: no change, fixes and security fixes included, until a later step removes it; the driver is developed in [buildwarden/buildwarden-driver-vz](https://github.com/buildwarden/buildwarden-driver-vz).
- **`driver/`** — The kit for writing a driver, warden's session (`Session`: collector, claim, wait, output finalize), and the drivers. A driver is a binary that speaks the driver contract (`specs/driver-contract/`), which warden's one build sequence runs. The packages here with a driver's name are old copies, which warden does not run.
- **`driver/drivercmd/`** — The driver contract for a driver written in Go: command dispatch, `describe` from the `Setting` declarations, a driver's registry statement for any host platform (`Describe.Statement`), reading the driver's configuration (`Resolve`), the result file and the run dialogue.
- **`driver/hostroots/`** — The CA certificates of this host that it trusts for TLS without a condition: a Linux bundle, a Mac's keychains through `/usr/bin/security`, or Windows' store and full list, held to Windows' own lists; and `ParseRoot`, the check for a malformed certificate, by its bytes as the relay reads them, which holds the configured ones too. `warden` and `cmd/collector` read them; `driver.Session` sends them and saves `upstream-roots.pem`. The rules for each system are in files that build everywhere, so their tests run everywhere; only `read_<os>.go` asks the system.
- **`driver/registry/`** — The client side of a driver registry, as `driver-registry` in the specs repository gives it: a registry's base, its files and their schema (a copy that `make pin-specs` writes), an entry, the order of versions, the fetch of a driver with its digest, and warden's copies of the files. The one definition of an entry, a version and a digest here. `cmd/warden` and `cmd/driver-release` use it; no driver does.
- **`driver/relaysource/`** — The relay a driver runs, in seam 8's vocabulary: shapes (`<name>/v<N>`) and binary entries (`binary:<os>/<arch>`); `Get`, which takes a release from a source (a directory, a manifest, one binary, or an `https` URL), resolves an entry, copies its files into the build's directory and checks them; the files beside the binary or in the source tree (`Bundled`, for the frozen copies), or a path or an image the user named; the `Check` that `relay_verify` configures, which `Relay.Verify` applies and nothing else; the `Release` interface of what a source carries, a single binary read by its header, the resolver that tries `relay_shapes` in order with no fallback; and `CheckVMSize`, the one check of the relay VM's memory and CPUs (`relay_memory_mb`, `relay_cpus`), with their defaults and floors, that every VM driver calls.
- **`driver/internal/wholefile/`** — Writes a file whole or not at all, for the packages under `driver/` that keep a cache.
- **The kit boundary.** A driver (`driver/container`, `driver/qemu`, `driver/vz`, `driver/hyperv`, `driver/firecracker`) may import, of this module, exactly `driver`, `driver/buildlink`, `driver/drivercmd`, `driver/linuxguest`, `driver/relaysource`, `driver/relayvm`, `driver/resolvers`, `driver/winguest`, `ledger` and `relaycfg`, and its own package. That is what a driver takes with it when it leaves this repository. No check enforces the list yet: the tier-1 check comes with the split into modules.
- **`conformance/driver/`** — The driver contract's conformance suite: its static tier runs under `make test`, its lifecycle tier with `make driver-conformance`, once per guest OS the driver lists (the qualification tier) or, with `--smoke`, five cases for the first; the reference fake and `stubrelay`.
- **`specs/driver-contract/`** — The driver contract's specification and its machine schema.
- **`driver/container/`** — Container driver. Namespace holder isolated by the iptables sidecar before the build container exists; build container created with `warden-io initialize` as its entrypoint; relay as container. Frozen: no change, fixes and security fixes included, until a later step removes it; the driver is developed in [buildwarden/buildwarden-driver-container](https://github.com/buildwarden/buildwarden-driver-container).
- **`driver/qemu/`** — QEMU driver, an old copy compiled into warden and not run. Two-VM topology with cloud images, cross-platform; Linux and Windows guests. With its direct-boot initramfs builder in `tools/build-vm/` and its Windows notes in `tools/win-image-prep/`, frozen: no change, fixes and security fixes included, until a later step (K3b) removes it; the driver is developed in [buildwarden/buildwarden-driver-qemu](https://github.com/buildwarden/buildwarden-driver-qemu).
- **`driver/vz/`** — VZ driver. Host relay with gvisor netstack, macOS build VM. Frozen: no change, fixes and security fixes included, until a later step removes it; the driver is developed in [buildwarden/buildwarden-driver-vz](https://github.com/buildwarden/buildwarden-driver-vz).
- **`driver/hyperv/`** — Hyper-V driver, an old copy compiled into warden and not run. Two-VM topology with a host-only NAT switch; Windows guests (a Linux guest seed is not yet implemented). Includes host setup, doctor, and the privileged helper service.
- **`driver/firecracker/`** — Firecracker driver, an old copy compiled into warden and not run, and its boot assets in `tools/firecracker-vm/`. Frozen: no change, fixes and security fixes included, until a later step (K3b) removes it; the driver is developed in [buildwarden/buildwarden-driver-firecracker](https://github.com/buildwarden/buildwarden-driver-firecracker).
- **`ledger/`** — Shared wire format library. Binary ledger types, reader, verifier. Used by `warden inspect` and the relay's test suite.
- **`specs/`** — The ledger format's documents, not code: one wire-format spec per ledger major version and each schema's document beside its machine schema (RELAY-05). `docs/book/src/specs/` mirrors it with one-line includes. Its only Go file is a test.
- **`specs/specs_test.go`** — Besides the ledger documents, holds the seams page to the pins: a tier-0 test fails when a row of `docs/book/src/concepts/seams.md` links a specification at a ref other than the version its module in `tools/conformance/` pins.
- **`tools/conformance/`** — Not part of any binary. Eight Go modules, one per seam specification kept in [buildwarden/buildwarden-specs](https://github.com/buildwarden/buildwarden-specs), each pinning one version of that specification and naming its conformance command; the root module requires none of them. The pins are moved with `make pin-specs` and never with `go get`, and `make conformance` builds each pinned command from its own module and runs it against each target file in `tools/conformance/targets/`, which the `conformance` workflow does on every change to the relay, the disk collector or a pin. See [Component seams](../concepts/seams.md).

## Key Patterns

### Runtime model

Every driver follows one sequence: start a collector, boot the relay unconfigured,
claim it, isolate the build environment, deliver and start `warden-io`, and stream
everything back through the relay. The step-by-step pseudocode is in
[How It Works](../concepts/overview.md), and the bootstrap rules every driver
follows are in
[`docs/development/bootstrap.md`](https://github.com/buildwarden/buildwarden/blob/main/docs/development/bootstrap.md).

### Single-writer ledger

All ledger writes go through one goroutine (`Ledger.loop()`), so records are
strictly ordered without locks. The rule is RELAY-01 in
[`docs/development/relay.md`](https://github.com/buildwarden/buildwarden/blob/main/docs/development/relay.md).

### Relay modes

The relay binary detects its mode at startup:
- **Container mode**: binds :53, :80, :443, :8300 directly (isolation via iptables)
- **VM mode**: the relay runs in its own Alpine VM, addresses its build interface from the claim and serves the build VM's DHCP lease there, and binds :53, :80, :443, :8300 at its build-link address alone, so its upstream interface serves none of them (GUEST-57)
- **Host mode**: receives connections via gvisor netstack on an inherited FD (no port binding on host); SSRF filtering active

### Trust and the baseline

`warden-io initialize` installs the relay CA and a fixed baseline itself, from the
relay; support for a new tool goes in `cmd/warden-io/baseline.go` so it reaches
every driver. See [Trust and the Build Baseline](../concepts/baseline.md).

### Dynamic subnet allocation

The container driver allocates /29 subnets from 100.64.87.0/24 (CGNAT range), in `driver/container`: after each create it checks the runtime's networks and yields a /29 another network also has, since the runtime's own overlap check is not atomic across builds of different HOMEs. VM drivers use one build link per build segment, `[vm] build_link` (default 100.127.255.252/30), defined once in `driver/buildlink` and delivered per build: the claim for the relay, the seed, kernel command line or the relay's DHCP lease for the guest.

### Transparent MITM

The relay generates per-host TLS certificates on the fly, signed by an ephemeral CA. The CA is installed into the build environment's trust store by warden-io during initialization.
