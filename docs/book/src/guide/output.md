# Output Directory

Every `warden build` produces a self-contained output directory with everything needed to verify the build. The layout is identical for every driver.

## Structure

```
warden-output/
├── ledger.zst              # Cryptographic ledger (compressed by default)
├── ca.cert.pem.zst         # Ephemeral CA cert (compressed by default)
├── environment.json        # Signed environment descriptor (what the build ran on)
├── driver.json             # Which driver ran the build, and where it was found
├── upstream-roots.pem      # The CA certificates the relay was told to trust
├── build-output.log        # Captured build console output
├── artifacts/              # Build outputs posted to the ledger
│   └── myapp-1.0.0.whl
├── captures/               # Captured payloads (only with --capture)
│   └── <name> -> ../payloads/<hash>
└── payloads/               # Content-addressed payload storage
    └── <hash>
```

A build from a Dockerfile also gets `inputs/`, holding the Dockerfile you
submitted, kept as `Containerfile`, and the `build.sh` it was translated to
(ORCH-02):

```
warden-output/
└── inputs/
    ├── Containerfile       # Your Dockerfile, unchanged
    └── build.sh            # The translated build script: what ran
```

The container driver always builds from a Dockerfile, so its output always has
`inputs/`; the qemu, hyperv and firecracker drivers write it for a Linux guest
built from a Dockerfile. A `--script` or a `build.sh` / `build.ps1` from the context runs as
given, so it is not copied. The container driver also writes `console.log`.
Every driver also writes `relay.log`, except the copies of the qemu, hyperv and
firecracker drivers linked into warden.

## File Details

### driver.json

Written before the driver starts. It names the driver, its version and
contract version, the file that ran and its SHA-256 digest, where it was found
(`path` when `--driver` or `WARDEN_DRIVER` named the file, `PATH`, `installed`
in the folder of `warden driver install`, `beside-warden`, or `linked`, for an old
copy compiled into warden, whose path and digest are warden's own), and the copies the lookup passed over:

```json
{"name": "container", "version": "0.9.0", "contract": 1,
 "path": "/home/ana/bin/warden-driver-container", "sha256": "9f2c...",
 "found": "PATH",
 "shadowed": [{"path": "/home/ana/.local/bin/warden-driver-container",
               "found": "beside-warden"}]}
```

An old copy that warden ships was replaced exactly when `found` is `PATH`,
`installed` or `path` and `shadowed` holds a `beside-warden` or `linked` entry. The file is not signed
and is not part of the ledger.

### upstream-roots.pem

The CA certificates the relay was told to trust for this build's HTTPS
connections, exactly as they were sent: the host's own and those of
`upstream_ca_certs` (see
[Configuration](configuration.md#the-hosts-ca-certificates)). `warden` writes
it just before it claims the relay, for every driver. Comment lines above each
certificate give its subject, SHA-256 fingerprint, expiry and where it was
read:

```
# Subject: CN=ISRG Root X1,O=Internet Security Research Group,C=US
# SHA-256: 96BCEC06264976F37460779ACF28C5A7CFE8A3C0AAE11A8FFCEE05C0BDDF08C6
# Expires: 2035-06-04T11:04:38Z
# From: /etc/ssl/certs/ca-certificates.crt
-----BEGIN CERTIFICATE-----
```

After them, as comments alone, come the host's certificates that were not
sent, each with the reason, and those of `upstream_ca_certs` that
`malformed_ca_certs` left out or that `warden` cannot read.
A build that sent none says so, and one that warned that some could not be read
or checked repeats the warning at the top. The relay of the bundled drivers can
trust CA certificates of its own image as well, which are not in the file. The
file is not signed and is not part of the ledger.

### ledger.zst

The binary ledger containing chained Ed25519 signatures over every network request and source file transfer. Compressed with zstd by default (use `--no-compress` for raw).

Inspect with:
```sh
warden inspect warden-output
```

### inputs/Containerfile

Your original Dockerfile, unchanged. It is kept under the fixed name
`Containerfile` whatever it was called (`Dockerfile`, `Containerfile`,
`Dockerfile.simple`, ...). Preserved for comparison with what actually ran.

### inputs/build.sh

The build script translated from your Dockerfile: what the build environment
actually ran. Each `COPY` became one `warden-io fetch` per file, resolved
against the build context on the host. The relay also recorded these exact
bytes in the ledger when the guest fetched them.

### console.log

The build container's own console: `warden-io`'s setup steps followed by the
build's output as the container printed it. It is the place to look when a
build fails before the relay is reachable. Written by the container driver only.

### environment.json

The payload of the ledger's environment record: a descriptor of what the build
ran on, whose hash the relay signed as the ledger's first record. For the
container driver it is the base image's manifest (`oci-image/v1`); for the VM
drivers it is a `vm-disk-chain/v1` descriptor listing the boot disks (hash,
size, path, and provenance) and the per-build seed files. `warden inspect`
checks it against the ledger, and `warden inspect --verify-disks` re-hashes the
disks it names. Absent when the build recorded no environment.

### ca.cert.pem

The ephemeral CA certificate generated for this build's TLS interception. The
private key existed only in the relay's memory and was destroyed on teardown;
the orchestrator receives only the public certificate when it claims the relay,
and writes it here.

### build-output.log

The build's console output, streamed from the guest to the collector as the
build runs. Written for every driver (suppressed from the terminal, but not
from this file, by `-q/--quiet`). When the build environment exits before
the build completes, `warden`'s error points here for the last thing the
build printed.

### relay.log

The relay's log. Every driver writes it, except the copies of the qemu, hyperv
and firecracker drivers linked into warden. On all but container it is echoed to
the terminal only with `-v`.

With a VM driver from its own repository it is the console of the relay's VM: the
lines of its boot, then the relay's own, with the build's claim token replaced by
`<claim token>` (The relay:
[qemu](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#the-relay),
[vz](https://github.com/buildwarden/buildwarden-driver-vz/blob/main/docs/guide.md#the-relay),
[hyperv](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md#the-relay),
[firecracker](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/driver.md#the-relay)).
On vz it lacks the kernel's first lines on most boots. With the bundled vz copy
it is the log of the relay's host process.

The log contains:
- What the relay was given at the claim, such as its DNS resolvers
- Each connection it makes upstream, and why one failed or was refused
- DNS resolvers that did not answer
- The build's completion and its exit code

The older relay of the bundled drivers logs only the connections that failed, not
the build's completion, and also each artifact it stored.

### artifacts/

Named build outputs. Each artifact was:
1. POSTed to `http://artifacts/<name>` from within the build
2. Hashed (blake2b_256, sha256, sha1, md5)
3. Signed into the ledger
4. Streamed to the collector and saved to disk

## Compression

By default, the ledger and CA certificate are compressed with zstd. This
applies to every driver (previously the container driver only).

Disable with:
```sh
warden build --no-compress .
```

Or in config:
```toml
[build]
compress = false
```

## Custom Location

```sh
warden build -o /path/to/my-output .
```

Or in config:
```toml
[build]
output_dir = "/path/to/my-output"
```
