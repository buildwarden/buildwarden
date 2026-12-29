# Architecture

BuildWarden executes builds inside isolated environments while recording a
tamper-evident ledger of all network activity. The drivers, each a program of its
own that `warden` runs, implement the same lifecycle on different platforms:

| Driver | Flag | Platform | Isolation mechanism |
|--------|------|----------|---------------------|
| Finch, Podman, Docker | `--driver finch`, `podman` or `docker`, or `--guest container:linux` | Any host with that container runtime | iptables sidecar |
| QEMU | `--driver qemu` | macOS/arm64, Linux | Topological (separate VM) |
| VZ | `--driver vz` | macOS/arm64 only | Topological (socketpair, no vmnet) |
| Hyper-V | `--driver hyperv` | Windows | Topological (separate VM, host-only NAT) |
| Firecracker | `--driver firecracker` | x86_64 Linux with KVM | By configuration (microVM on a per-slot host bridge) |

All of them share a single runtime model: `warden` (the orchestrator) boots an
unconfigured relay, claims it with the build's configuration, then boots the
build guest.

```
relay boots unconfigured --> warden claims it (tunnel + config) --> build guest boots --> warden-io initialize --> fetch build script --> run with heartbeats --> report exit
```

The relay keeps no build state on disk and mounts nothing. It streams every
output (artifacts, captures, the ledger, build console) to, and pulls every
input (the build script, the bootstrap config, context files) from, a **collector** that `warden`
runs on the host. The relay never dials the host and `warden` never listens on
any network: the collector is served to the relay over a tunnel `warden` opens
on the relay's claim port.

Every driver bootstraps the build environment the same way: isolate it, deliver
the executor, start it, and let `warden-io initialize` pull everything else from
the relay. The model, its invariants and the one remaining deviation are in
[`docs/development/bootstrap.md`](https://github.com/buildwarden/buildwarden/blob/main/docs/development/bootstrap.md);
[How It Works](./overview.md) walks through each component as pseudocode.

## High-level topology

```
                    Container driver
                    ~~~~~~~~~~~~~~~~
  +-----------+     isolated Docker network (100.64.x.0/29)     +-----------------+
  |   Relay   |<-------- only allowed connection -------------->| Build Container |
  | container |                                                 |  (FROM image)   |
  +-----+-----+                                                 +-----------------+
        |                                                        in the holder's
        v  external                                              netns, isolated
                                                                 before it starts
   [ Internet ]


                    QEMU driver
                    ~~~~~~~~~~~
  +------------+     Unix socket pair     +------------+
  |  Relay VM  |<------------------------>|  Build VM  |
  |            |   sole network path      | (cloud img)|
  +-----+------+                          +------------+
        |
        v  external
   [ Internet ]


                    VZ driver
                    ~~~~~~~~~
  +------------+   socketpair (raw Ethernet)   +-------------+
  |  Relay VM  |<----------------------------->|  macOS VM   |
  |            |   sole network path           | (IPSW img)  |
  +-----+------+                               +-------------+
        |
        v  external
   [ Internet ]


                    Hyper-V driver
                    ~~~~~~~~~~~~~~
  +------------+     Private build switch     +-------------+
  |  Relay VM  |<---------------------------->|  Build VM   |
  |            |   sole network path          | (Windows)   |
  +-----+------+                              +-------------+
        |  Internal NAT switch
        v  external
   [ Internet ]
```

In every case the build environment has exactly one network path: through the
relay. The relay proxies allowed traffic to the internet and records it in the
ledger.

## Components

### Orchestrator (`cmd/warden/`, `internal/`)

Runs on the host. Responsibilities:

1. Resolve the build input that a flag, a variable or the config file names, and stage its script (a script as given, or a Containerfile translated on the host, for a container)
2. Start a collector that serves the build script, the bootstrap config and the context, and receives all outputs
3. Have the driver start the relay, unconfigured, as a container or in a VM of its own
4. Claim the relay: open the collector tunnel, push the build config, receive the relay identity (MITM CA cert + ledger public key)
5. Have the driver isolate the build environment (holder + iptables sidecar, or topological)
6. Have it deliver `warden-io` into it and start it; from then on, only watch
7. Wait for build completion (heartbeats, exit code) or failure (hung guest, dropped tunnel)
8. Finalize output (optional zstd compression)
9. Teardown

The host-side build logic (`driver.Session`) is shared by every driver;
drivers differ only in how they start the relay and the build guest, and in
the claim address they hand the session.

### Collector (`collector/` library, `cmd/collector/` binary)

The protocol between the relay and the collector is specified in two
documents, the outputs a collector stores and the inputs and signals it
serves; the specifications are the contract, and the
[seams page](./seams.md#the-seams) links them at the version this repository
implements. This section explains it.

The collector is the relay's single output path and the source of its build
inputs, so the relay needs no shared filesystem. The relay authenticates every
request with a bearer token. Its endpoints, what each takes and what each
answers, are listed in the two specifications.

The ledger is streamed throughout the build, so even a relay that dies mid-build
leaves a truncated-but-verifiable ledger. `cmd/collector` is the standalone host
side for third-party orchestrators: it claims an already-running relay, serves
inputs, lands outputs, and exits with the build result.

### Claim protocol (`relaycfg/`)

The claim is specified in its own document; the specification is the
contract, and the [seams page](./seams.md#the-seams) links it at the version
this repository implements. This section explains it.

A relay boots unconfigured and listens for a single claim on port 8301. The
orchestrator:

1. Opens a tunnel (`POST /v1/tunnel` on the claim port, upgraded to a raw
   connection) and serves the collector to the relay over it as HTTP/2.
2. Pushes the build config (`POST /v1/claim`): collector URL (the tunnel),
   collector bearer token, capture mode, the CA certificates to trust upstream (the
   host's and the configured ones, or `null`), and
   an optional environment record: a typed descriptor of what the build runs on
   (the container image manifest, or for VM drivers a `vm-disk-chain/v1`
   descriptor of the boot disks and per-build seed files; see the ledger
   spec's *Environment Record*). The relay signs it as the ledger's first
   record and lands the payload as `<output>/environment.json`. The VM
   drivers also send the build link (below).
3. Receives the relay identity: the ephemeral MITM CA certificate (written to
   `<output>/ca.cert.pem`) and the ledger's Ed25519 public key.

The claim listener closes after one claim, before the build guest boots.
Pushing the config (rather than having the relay fetch it) keeps the relay
ignorant of host topology: any setup where the host can reach the claim port
works, with no host listener or firewall rule, relays can be started warm and
claimed later, and concurrent relays never race for a fixed config endpoint. An
optional per-instance claim token (`WARDEN_CLAIM_TOKEN`) stops another local
process from claiming a warm relay first.

**The build link.** A claim may carry `build_link`, the private segment
between the relay and the build environment:

```json
"build_link": {"prefix": "100.127.255.252/30",
               "relay":  "100.127.255.253",
               "guest":  "100.127.255.254"}
```

How a relay validates `build_link`, and what each mode does with it or
without it, are the claim specification's requirements, linked from the
[seams page](./seams.md#the-seams). warden itself is stricter than a relay
requires: it sends only a `/30` link, disjoint from its own ranges.

A relay refuses a claim it cannot apply (a link another interface already
uses, a field its mode does not take) with 400 and stays claimable. A relay that predates
the field refuses a claim carrying it (`unknown field "build_link"`), which
warden turns into a fix naming the driver's rebuild.

**Ordering rule.** A relay replies to a claim only after its build segment is
configured: it has addressed the segment and serves its DHCP lease by then. Every VM driver
boots the build guest only after the claim returns.

### Relay (in its own repository)

The relay is the network gateway for the build environment, a program developed and
released in [buildwarden-relay](https://github.com/buildwarden/buildwarden-relay). Core services:

- **MITM HTTPS proxy** — intercepts TLS using an ephemeral CA
- **DNS server** — resolves `cwd` and `artifacts` to itself, forwards all else to its upstream resolvers in order: the claim's `upstream_dns` (a VM driver sends `[vm] dns` or the host's, a container driver those of its runtime)
- **Build-input serving** — serves the build script and context to the guest, pulling them from the collector
- **Artifact store** — accepts uploads via `http://artifacts/<name>`, streamed to the collector
- **Ledger writer** — records requests with chained Ed25519 signatures, streamed to the collector
- **Control plane** — health check, CA distribution, heartbeat, exit reporting
- **Fairness scheduler** — prevents single-origin starvation of concurrent requests

A relay release carries it in three shapes: a Linux VM image, which the QEMU, VZ and
Firecracker drivers boot; a Hyper-V disk; and a container image. In a VM it
addresses the build interface from the claim, serves the build VM's DHCP lease
there, and refuses private and local addresses upstream. How it is run is in the
relay's [`docs/running.md`](https://github.com/buildwarden/buildwarden-relay/blob/main/docs/running.md).

### warden-io (`cmd/warden-io/`)

The sole agent inside the build environment. Subcommands:

- `initialize` — configure DNS, wait for relay, install the CA per the bootstrap config, apply the [baseline](./baseline.md) (the relay's Java truststore, bazelrc, CA and default env), fetch the build script, run it, report exit
- `fetch` — download a file from the relay context endpoint
- `post` — upload an artifact to the relay
- `trust` — install the ephemeral CA into system trust stores

Platform-specific initialization handles network configuration differences
between Linux (containers, VMs) and macOS (VZ).

### Ledger (`ledger/`)

Binary format with chained Ed25519-SHA512 signatures. Magic `BLDL`, version
`0x01`. CBOR metadata. Record types: open, checkpoint, close, artifact. The
relay writes it; the library reads and verifies it.

### Drivers (`driver/` is the kit for writing one)

A driver is a program named `warden-driver-<name>` that speaks the
[driver contract](../specs/driver-contract/v1.md) with `warden`. It covers:

- Environment preparation (image download, VM boot)
- Starting the relay, from a relay release
- Isolating the build environment, and starting it
- Teardown

No driver is compiled into `warden` or shipped with it. BuildWarden's are developed
and released each in its own repository, and `warden` installs them from a
registry.

## Driver details

Each driver's documents, in its own repository, have its steps in order and what
isolates its builds:

| Driver | Isolation | A build, step by step |
|---|---|---|
| Finch, Podman, Docker | The build's network namespace belongs to a holder container that runs nothing. A privileged one-shot sidecar applies iptables rules to it that allow traffic only to the relay, then exits, all before the build container exists. The build container has no `CAP_NET_ADMIN` | [How it works](https://github.com/buildwarden/buildwarden-driver-container/blob/main/docs/how-it-works.md) |
| QEMU | The build VM's only NIC is one end of a socket pair whose other end is the relay VM. No host networking, no bridge | [How it works](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#how-it-works) |
| VZ | The macOS VM's only network interface is one end of a socketpair whose other end is the relay VM. No vmnet, no iptables | [How it works](https://github.com/buildwarden/buildwarden-driver-vz/blob/main/docs/how-it-works.md) |
| Hyper-V | The build VM's only adapter is on a Private switch of the build's own, with the relay VM; the relay reaches upstream through a NAT switch, where only its claim port answers | [A build](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md#a-build) |
| Firecracker | The link is a host bridge per slot whose only other port is the relay VM; the bridge has no address, and nftables and iptables rules keep slots and other local users apart. `sudo warden setup --driver firecracker` makes the slots once per boot, so builds run unprivileged | [The build link](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/driver.md#the-build-link) |

## Lifecycle (common)

```
warden build
  |-- Pick the driver: the one named, else the first that fits the guest and the host
  |-- Resolve the build input that is named, and stage its script (a Dockerfile, for a container, is translated)
  |-- Start a collector serving the build script + context
  |-- Start relay (unconfigured)
  |-- Claim the relay (open tunnel, push config, receive CA + ledger key)
  |-- Isolate the build environment
  |-- Deliver warden-io and start the environment
  |-- warden-io initialize:
  |     |-- Configure network (point DNS at relay)
  |     |-- Wait for relay health check (http://<relay>:8300/health)
  |     |-- Fetch the CA and the bootstrap config; install the CA
  |     |-- Apply the baseline (the relay's Java truststore, bazelrc, CA and default env)
  |     |-- Fetch the build script (http://artifacts/build-script)
  |     |-- Run build script with periodic heartbeats
  |     '-- Report exit code to the relay control plane
  |-- Outputs (ledger, artifacts, console) stream to the collector throughout
  '-- Teardown
```

## Communication paths

The build environment talks only to the relay. The endpoints it sees, the
relay's guest API, are specified in their own document, linked from the
[seams page](./seams.md#the-seams).

The relay's control plane binds `:8300`; `artifacts` and `cwd` are reserved
hostnames that resolve to the relay. The relay in turn serves build inputs
from, and streams outputs to, the host collector over the `/v1/*` API (a
separate plane the build environment never sees).

External HTTPS traffic is transparently proxied (MITM) and recorded in the
ledger. External HTTP traffic is proxied and recorded without interception.

## Network isolation

See [Network Isolation](./network-isolation.md) for iptables rule details
(container drivers). For the QEMU, VZ, and Hyper-V drivers, isolation is
topological: the build environment physically cannot reach anything except the
relay.
