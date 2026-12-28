# Corporate Networks

Some corporate networks filter or proxy specific traffic. This page covers common workarounds.

## Go Module Proxy

If your network blocks `proxy.golang.org`, set `GOPROXY=direct` in your Dockerfile to download modules directly from source repositories:

```dockerfile
RUN GOPROXY=direct GONOSUMCHECK=* GONOSUMDB=* go mod download
```

If your organization runs an internal Go module proxy:

```dockerfile
ENV GOPROXY=https://goproxy.corp.example.com
RUN go mod download
```

## Internal Container Registries

If your base images come from an internal registry, they'll work normally — BuildWarden intercepts all HTTPS traffic regardless of hostname:

```dockerfile
FROM registry.corp.example.com/base/golang:1.26
```

The relay will MITM the TLS connection to your internal registry and record all layer pulls in the ledger.

## Internal Hosts on Private Addresses

An internal registry, module proxy or mirror usually has a private address.
A VM driver's relay refuses those:
list the host's address, or the build gets `502 upstream unreachable`:

```toml
[vm]
upstream_allow = ["10.20.0.80"]
```

List the mirror's own address and not its network, which can hold the machine
that runs the build too. The container drivers' relay refuses none, and
ignores it. The details are in
[Configuration](./configuration.md#private-addresses-a-build-may-reach-vm-upstream_allow).

## TLS Inspection

If your network inspects TLS with a CA of its own, a build trusts that CA when
the host that runs `warden` does: the relay is sent the host's CA certificates
(see [Configuration](configuration.md#the-hosts-ca-certificates)). To add one
the host does not trust, list it in `[relay] upstream_ca_certs`.

## Driver Registries

A build whose driver is not installed downloads it from BuildWarden's driver registry,
`https://buildwarden.github.io/buildwarden-registry`, whose files are on
`github.com` (which sends a download on to `githubusercontent.com`). A later build
reads no registry.
`warden` downloads the driver on the host, before the build, and so does `warden
driver install`. Both use the host's network settings and not the relay's: the
proxy of `HTTPS_PROXY` and `NO_PROXY`, and the machine's CA certificates. To trust
others, set `SSL_CERT_FILE` to a file or `SSL_CERT_DIR` to directories of
certificates in PEM form. They replace the machine's, on Linux, macOS and Windows
alike.

Three ways to keep a machine from reaching that registry:

- Install the drivers ahead of time, while it can be reached, or put a driver's file on
  `PATH`: a build that an installed driver can run reads no registry.
- Set `WARDEN_DRIVER_INSTALL=never`: a build that lacks its driver then stops with the
  line that installs it. The variable outranks the `warden.toml` of the repository
  being built.
- Name a registry of your own in `WARDEN_REGISTRIES`, which replaces BuildWarden's. Set
  and empty, there is none.

On a network that cannot reach a registry, copy it: a registry whose files name
their drivers by relative locations is a directory that can be copied whole, to a
file share or an internal web server, and `WARDEN_REGISTRIES` takes either
([Configuration](configuration.md#driver-registries)).

## HTTP Proxies

BuildWarden doesn't currently support explicit forward proxy (`http_proxy`/`https_proxy`) mode. All traffic is intercepted transparently via iptables DNAT. If your network requires an explicit proxy to reach the internet, the relay handles this — it has unrestricted outbound access and forwards traffic upstream.

## DNS Filtering and Internal Resolvers

The relay answers the build's DNS queries itself and forwards them upstream.
With the container driver it uses the resolvers of its own container, as the
runtime's network gives them. The VM drivers give their relay the host's
resolvers by default, so a build resolves names the way the machine it runs
on does, internal names included: Hyper-V reads the IPv4 DNS servers of the
default-route interface, Firecracker the host's `/etc/resolv.conf` (or
systemd-resolved's upstreams), qemu the host's `/etc/resolv.conf` and vz the
Mac's. There is
no public fallback: a network that blocks public DNS still works, and a
domain your corporate resolver blocks is blocked in the build too, the same
as building without BuildWarden.

Name the resolvers yourself when the host's are not the ones a build should
use: a VPN's split-DNS resolvers (macOS leaves its per-domain resolvers out
of `/etc/resolv.conf`), a filtering resolver only builds go through, or a
host whose only resolver is local to it. In the config file (`warden.toml`,
or for every build on the machine the file an absolute `WARDEN_CONFIG`
names):

```toml
[vm]
dns = ["10.20.0.53", "10.20.0.54"]
```

The list is used exclusively and in order: the relay asks the next server
only when one does not answer in time, and never falls back to the host's.
An entry the relay cannot reach (a loopback address for a relay VM, one
inside the build link, on Hyper-V the host itself or its NAT, and so on)
refuses the
build before any VM boots, naming it. `warden doctor --driver <d>` prints
the resolvers a build would use and where they came from. The details are in
[Configuration](./configuration.md#the-relays-resolvers-vm-dns).

## Address Collisions with the Build Link

The VM drivers join the build VM to the relay over a private `/30`, the build
link, by default `100.127.255.252/30` (RFC 6598 shared address space, which
LANs, VPCs and VPNs normally leave alone). Inside the relay that link is a
connected route, so anything upstream at one of its four addresses (a
resolver, a private mirror, a collector, a VPN or Tailscale peer) cannot be
reached from a build: the relay refuses to dial it.

Most networks never meet this. Move the link when yours does:

- `warden doctor` prints `build link: BLOCKED: host interface address ... is
  inside the link`, or a build refuses to start because the link holds a host
  interface address;
- on Firecracker, a build stops before booting because every host resolver is
  inside the link;
- a fetch from an internal host whose address is inside the link fails
  while the same fetch works outside BuildWarden.

Pick any free `/30` and check it before you commit to it:

```sh
warden doctor --driver qemu --build-link 100.126.255.252/30
```

Then set it in the config file (`warden.toml`, or the file `WARDEN_CONFIG`
names for a machine-wide setting), so every build and `warden doctor` use it:

```toml
[vm]
build_link = "100.126.255.252/30"
```

Changing the link needs no rebuild, refresh or re-prepare. A host network
that only contains the link, such as a carrier-grade NAT WAN on
`100.64.0.0/10`, is a doctor warning, not a collision: only the link's own
four addresses are shadowed. The rules a value must satisfy, and the
precedence of the flag and the config file, are in
[Configuration](./configuration.md#the-build-link-vm-build_link---build-link).

## Address Collisions with the Hyper-V NAT

The Hyper-V relay VM reaches upstream through an Internal NAT switch, by default on
`192.168.240.0/20` with the host at `192.168.240.1`. Each
build's relay takes its own free address in that prefix. If your LAN, VPN or
a mirror you fetch from uses addresses in it, set a durable network up on
another prefix, from an elevated terminal, and name it in `[driver.hyperv] network`:

```sh
warden setup --driver hyperv --network <name> --nat-prefix 192.168.250.0/24 --host-ip 192.168.250.1
```

Setup refuses a prefix that overlaps the build link. The driver's
[guide](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md)
has the rest: how to move an existing network, and what `warden doctor --driver
hyperv` shows of it.

## Certificate Trust

The relay generates an ephemeral CA per build, and `warden-io` installs it in the build environment's trust store before your build runs. Tools that use the system certificate store (apt, curl, most language package managers) trust the relay automatically, and `warden-io` also points pip, npm, Maven, Gradle, Bazel and others at it. See [Trust and the Build Baseline](../concepts/baseline.md) for the full list.
