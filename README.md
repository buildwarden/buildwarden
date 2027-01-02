<p align="center">
  <img src="logo.png" alt="BuildWarden" width="200">
</p>

# BuildWarden

[![CI](https://github.com/buildwarden/buildwarden/actions/workflows/main.yml/badge.svg)](https://github.com/buildwarden/buildwarden/actions)
[![Go Report Card](https://goreportcard.com/badge/github.com/buildwarden/buildwarden)](https://goreportcard.com/report/github.com/buildwarden/buildwarden)
[![Release](https://img.shields.io/github/v/release/buildwarden/buildwarden)](https://github.com/buildwarden/buildwarden/releases/latest)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

**BuildWarden** produces a cryptographically-signed, tamper-evident ledger of every network input to a software build. It records what was downloaded, from where, and when — without requiring the build author to manually attest what went into it.

The result is a verifiable receipt that anyone can inspect after the fact: auditors, security teams, downstream consumers, or the authors themselves.

## Why

Build systems pull hundreds of dependencies from dozens of registries. Today, if you want to know exactly what went into a build, you either trust the author's word or parse unreliable build logs. BuildWarden closes that gap by recording the ground truth at the network layer — automatically, for any build system, with no changes to the build itself.

## Quick Start

### Install

```sh
curl -sSfL https://raw.githubusercontent.com/buildwarden/buildwarden/main/install.sh | sh -s -- v0.7.0-dev.11
```

Or download from [Releases](https://github.com/buildwarden/buildwarden/releases), or build from source:

```sh
make build
```

A container build requires a container runtime, [Finch](https://github.com/runfinch/finch), Podman, or Docker. The VM drivers have [their own needs](docs/book/src/getting-started/installation.md). The driver itself, `warden` downloads on the first build that needs it, from [BuildWarden's driver registry](docs/book/src/getting-started/installation.md#drivers-from-a-registry).

### Build something

```sh
warden build --guest container:linux --dockerfile Dockerfile
```

That's it. BuildWarden runs the Dockerfile's build inside a network-audited container, and writes results to `warden-output/`:

```
warden-output/
├── ledger.zst              # Signed ledger of all network I/O
├── artifacts/              # Build outputs posted to the ledger
│   └── myapp
├── inputs/
│   ├── Containerfile       # What you wrote (your Dockerfile, unchanged)
│   └── build.sh            # What actually ran (translated from it)
├── ca.cert.pem.zst         # Ephemeral CA (destroyed after build)
└── relay.log               # Relay event log
```

What to build is always named, never looked for: a Dockerfile, for a container, or a script with `--script`, for a container (with the `--image` it runs in) or a virtual machine. `[build]` in `warden.toml` names it once ([the build input](docs/book/src/guide/configuration.md#the-build-input)).

Without `--guest`, a build runs in a virtual machine of your machine's own system, with the first driver that fits it; `warden driver which` says which one, and why ([how warden picks a driver](docs/book/src/guide/drivers.md#how-warden-picks-a-driver)).

### Inspect it

```sh
warden inspect warden-output
```

```
════════════════════════════════════════════════════════════════════════════════
  LEDGER  scheme=ed25519-sha512  hashes=[blake2b_256 sha256 sha1 md5]  ✅
════════════════════════════════════════════════════════════════════════════════
✅ GET https://registry-1.docker.io/v2/library/python/manifests/3.12-slim (10373 bytes)
✅ GET http://deb.debian.org/debian/dists/bookworm/main/binary-arm64/... (8690780 bytes)
✅ GET https://files.pythonhosted.org/packages/.../requests-2.32.3.tar.gz (131218 bytes)
✅ ARTIFACT POST http://artifacts/myapp (9218691 bytes)

════════════════════════════════════════════════════════════════════════════════
  SUMMARY: 255 records, 64 requests, 59.8 MB audited, 1 artifact(s)
  SIGNATURES: ✅ All 256 signatures valid
  COMPLETENESS: ✅ All channels closed
════════════════════════════════════════════════════════════════════════════════
```

Every request is individually hashed (BLAKE2b + SHA-256 + SHA-1 + MD5) and signed into an Ed25519 chain. Tampering with any byte invalidates the chain from that point forward.

## How It Works

```
┌──────────────────────────────────────────────────────────────┐
│  Host                                                        │
│                                                              │
│  ┌──────────────┐           ┌──────────────────────────┐    │
│  │    Relay     │◄──────────│     Build Container      │    │
│  │              │           │                          │    │
│  │  • DNS       │   only    │  • Rootless DinD         │    │
│  │  • HTTP/S    │◄──conn───►│  • iptables isolated     │    │
│  │  • Ledger    │           │  • Source via relay      │    │
│  │  • Artifacts │           │                          │    │
│  └──────┬───────┘           └──────────────────────────┘    │
│         │                                                    │
│         ▼ upstream                                           │
│    ┌──────────┐                                              │
│    │ Internet │                                              │
│    └──────────┘                                              │
└──────────────────────────────────────────────────────────────┘
```

1. The build container is network-isolated — all DNS, HTTP, and HTTPS traffic is forced through the relay via iptables DNAT rules.
2. The relay intercepts TLS with a per-build ephemeral CA (injected into the container's trust store). It forwards requests upstream, verifying the real server certificates.
3. Every request/response pair is hashed and signed into the ledger in real time. The signature chain ensures records cannot be reordered, inserted, or removed without detection.
4. Source files enter the build exclusively through the relay (Dockerfile `COPY` directives are rewritten to fetch via HTTP), giving full provenance over local files too.
5. Build outputs can be posted back to the ledger as artifacts (`warden-io post <file>`), binding them to the same signature chain as their inputs.

## Package Manager Support

BuildWarden works transparently with all major package managers. CA trust is configured automatically — no changes to your Dockerfile needed:

| Ecosystem | Managers |
|-----------|----------|
| System | apt, apk, dnf |
| Python | pip, uv, poetry, conda, pipenv |
| Node.js | npm, yarn, pnpm |
| Rust | cargo |
| Go | go modules |
| Java | maven, gradle, bazel |
| Ruby | gem, bundler |
| PHP | composer |
| .NET | nuget |
| C/C++ | conan, vcpkg |
| Nix | nix-env, nix-build |
| Elixir | hex, mix |

## Commands

```sh
warden build --script build.sh    # Run a build with full network auditing
warden build --guest container:linux --dockerfile Dockerfile  # A Dockerfile, in a container
warden build -o ./my-output   # What [build] in warden.toml names; custom output directory
warden build --guest windows  # The same, in a Windows VM (or container:linux, ...)
warden build --capture all    # Save request/response payloads to disk
warden inspect <path>         # Verify and display a ledger
warden inspect --json <path>  # Machine-readable output
warden shell [directory]      # Interactive shell in audited environment (container guests)
warden clean                  # Remove what interrupted builds of the driver left
warden driver list            # Which driver binary each --driver name runs
warden driver install qemu    # Install a driver ahead of the first build
warden driver which           # Which driver a build would use here, and why
```

A driver is a program of its own, `warden-driver-<name>`, which warden
finds on `PATH`, among those it installed or beside
itself, the way git finds its subcommands;
`--driver` also takes a driver's path. One that a build needs and warden does not
find is downloaded from BuildWarden's driver registry, or from one that
`WARDEN_REGISTRIES` names; `WARDEN_DRIVER_INSTALL=never` turns that off. See
[Drivers](docs/book/src/guide/drivers.md#where-a-driver-comes-from).

## Configuration

```toml
# ./warden.toml, or the file --config or WARDEN_CONFIG names

[runtime]
guest = ""                   # what to build in, e.g. "container:linux"
                             #   (default: this machine's own system as a VM)

[driver.podman]              # and [driver.finch], [driver.docker]
relay_image = ""             # an image to run as the relay

[build]
script = "build.sh"          # what to build: a script (and image), or a dockerfile
output_dir = "warden-output" # where results are written
compress = true              # zstd compression of ledger and payloads
capture = ""                 # payload capture (none, headers, bodies, all)

[output]
color = "auto"               # auto, always, never
verbose = false
```

Environment overrides: `WARDEN_CONFIG`, `WARDEN_DOCKERFILE`, `WARDEN_SCRIPT`, `WARDEN_IMAGE`, `WARDEN_DRIVER`, `WARDEN_GUEST`, `WARDEN_DRIVER_PREFER`, `WARDEN_DRIVER_INSTALL`, `WARDEN_REGISTRIES`, `WARDEN_DRIVER_DIR`, `WARDEN_RELAY_IMAGE`, `NO_COLOR`, `WARDEN_VERBOSE`.

A driver's settings live in `[driver]` and `[driver.<name>]`, and their keys
are case-sensitive. The settings of the old container driver, such as
`[driver.container] cli`, are refused by the three that replace it; see
[Settings of the old container driver](docs/book/src/guide/configuration.md#settings-of-the-old-container-driver).

## Examples

```sh
warden build --guest container:linux --dockerfile examples/Dockerfile.simple examples
warden build --guest container:linux --dockerfile examples/Dockerfile.npm examples
warden build --guest container:linux --dockerfile examples/Dockerfile.cargo examples
```

See [`examples/`](examples/) for Dockerfiles covering Python, Node.js, Rust, Go, Java, Ruby, PHP, .NET, Nix, Elixir, and more.

## Ledger Format

The binary ledger is self-describing and compact:

- **Header**: magic bytes, Ed25519 public key, hash algorithm list, CBOR metadata
- **Records**: open/checkpoint/close/artifact — each signed with the previous signature as input (chained)
- **Payload direction**: positive = inbound (downloads), negative = outbound (uploads/artifacts)
- **Metadata**: CBOR-encoded, not covered by signatures (freely redactable for privacy)

Full specification: [Ledger Spec](https://github.com/buildwarden/buildwarden-specs/blob/main/build-ledger/v1.md), with each metadata schema documented beside its JSON Schema in [the same repository](https://github.com/buildwarden/buildwarden-specs/blob/main/build-ledger/README.md)

## Documentation

Full documentation is available at **[buildwarden.github.io/buildwarden](https://buildwarden.github.io/buildwarden/)**.

- [Ledger Specification](https://github.com/buildwarden/buildwarden-specs/blob/main/build-ledger/v1.md) — Binary format, record types, signature scheme
- [Philosophy](https://buildwarden.github.io/buildwarden/design/philosophy.html) — Design principles and threat model
- [Initial Proposal](https://buildwarden.github.io/buildwarden/design/initial-proposal.html) — Original problem statement

## Development

[CONTRIBUTING.md](CONTRIBUTING.md) covers setup, building, testing and pull
requests. [How It Works](docs/book/src/concepts/overview.md) describes each
component as pseudocode, and [`docs/development/`](docs/development/README.md)
holds the standards. The loop that develops BuildWarden lives in
[`buildwarden/buildwarden-ai-workflow`](https://github.com/buildwarden/buildwarden-ai-workflow).

## Sponsors

BuildWarden is free and open source. Sponsorship supports its development and maintenance, its build and test infrastructure, and travel to share the work with the open source community.

If your company relies on knowing what goes into its software, [become a sponsor](https://github.com/sponsors/buildwarden). Company sponsors are listed here with their logo.

## License

Apache-2.0. See [LICENSE](LICENSE).
