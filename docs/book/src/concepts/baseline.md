# Trust and the Build Baseline

Every HTTPS connection from the build goes through the relay, which intercepts
it with a certificate authority (CA) generated for that build. Tools in the
build have to trust that CA. `warden-io initialize` sets this up itself, inside
the build environment, before your build script runs. The only input it needs
from the host is the CA, which it fetches from the relay. See
[How It Works](./overview.md) for where this sits in a build.

## System trust

`initialize` installs the CA as a system root, in one of two modes. The
orchestrator chooses the mode and sends it in the build's bootstrap config
(`GET http://artifacts/bootstrap`), which the relay records in the ledger:

| Mode | Guests | Effect |
|------|--------|--------|
| `exclusive` | Linux (every driver) | The warden CA takes the place of the system's roots, in `/etc/ssl/certs` and in every other system bundle the image has (`/etc/ssl/cert.pem`, `/etc/pki/...`). The distribution's roots do not come back when the build installs, upgrades or reinstalls `ca-certificates`, or runs the system's update tool. |
| `append` | Windows, macOS | The warden CA is added to the existing roots (the Windows `Root` store, the macOS System keychain and bundle). On macOS the driver gives the CA its trust before the guest starts ([below](#macos-guests)). |

Exclusive trust lasts because it goes through each system's own certificate
tools. What it means for a certificate authority of your own depends on the
system:

- **Red Hat style systems: the warden CA, and what you add.** One p11-kit
  configuration file, `/etc/pkcs11/modules/p11-kit-trust.module`, has
  `update-ca-trust` read the warden CA and `/etc/pki/ca-trust/source`, and not
  the distribution's roots. A build can add an authority as usual, with
  `trust anchor --store corp.crt`, or with a file in
  `/etc/pki/ca-trust/source/anchors` and `update-ca-trust`. The folder's content
  counts, whoever put it there: an authority that the base image already has in it
  is not in the bundles when your script starts, and is back in them once the
  script runs either command.
- **Debian and Alpine: the warden CA alone.** A hook restores it each time
  `update-ca-certificates` runs, so an authority that the build or its image adds
  in `/usr/local/share/ca-certificates` is dropped from the system's bundle. Give
  it to the program that needs it.

An authority of your own serves connections inside the build, as to a test
server. It is no way around the relay, which is still the only endpoint that the
build can reach.

`initialize` does not run `update-ca-trust` itself, so until a build does, the
Java and EDK2 stores under `/etc/pki/ca-trust/extracted` are the image's own.
Exclusive trust does not hold for a program that carries its own roots (Node,
Python's `certifi`, a JDK's `cacerts`), which the variables below are for, or
against a build that, as root, undoes this configuration.

A bundle that is a link into a store the build cannot write, such as a read-only
mount, is replaced by a file with the warden CA; every other link stays.

A script finds the system's bundle by the variables below, not by a fixed path.
On Enterprise Linux 9 and 10 they name `/etc/pki/tls/certs/ca-bundle.crt`, and
there is no `/etc/ssl/certs/ca-certificates.crt`, which earlier versions of
`warden-io` left there.

A guest that has no way to do what a mode says stops the build. So does any step
of the installation that fails: a store that does not take the CA, a bundle that
cannot be written, or one that does not hold the CA afterwards. The line in the
build's output names it, `warden-io: setup: CA install: ...`, and the build exits
with code 1. A Linux image without `ca-certificates` is no such case: the bundle
is made.

Exclusive trust loses nothing. Every TLS connection the build makes is
intercepted by the relay, so no public root could ever validate a real
connection. It also makes it obvious when a tool ignores the system store: that
tool fails loudly instead of quietly trusting something else.

### macOS guests

macOS keeps its own list of the certificate authorities that an administrator
trusts, and Go programs, Swift, `nscurl` and everything built on Apple's
networking ask it. macOS 27.2.1 does not let a guest without a user change that
list, root or not. So the vz driver writes the list's file into the build's own
copy of the disk, before the guest starts:
`/private/var/protected/trustd/private/Admin.plist`, with the warden CA in it.
`initialize` then checks that macOS trusts the CA (`security verify-cert`), changes
no trust itself, and stops the build when it does not:

```
warden-io: setup: CA install: macOS does not trust the relay's certificate, which this guest's driver makes trusted before the guest starts: security verify-cert: ...
```

What to know about it:

- **The file is Apple's and undocumented.** An update of macOS may move it or
  change its form. The build then stops, with the line above or with the driver's
  own error that it could not write the file. An image whose `warden-io` is older
  than this check goes on instead, and the programs that ask macOS refuse every
  HTTPS server. A supported way is being looked for.
- **The environment record does not cover the file.** `environment.json` names the
  disk that was prepared, by its digest, and is signed before the CA exists. The CA
  that the file names is the build's own, `ca.cert.pem` in the output.
- **Apple's own requests are in the ledger.** With the CA trusted, macOS's
  background services reach Apple through the relay too. Their channels stand beside
  the build's, and some may still be open when it ends: `warden inspect` then
  reports them as unclosed.

The vz driver's [guide](https://github.com/buildwarden/buildwarden-driver-vz/blob/main/docs/guide.md)
has the rest.

## The baseline

`initialize` applies the baseline to every build, on every driver. It is not
configurable. Each part is a small file or an environment variable, harmless
when the tool it serves is absent.

| What | Where | For |
|------|-------|-----|
| Java truststore (JKS) with the warden CA | `/etc/warden/certs.jks` (`%ProgramData%\warden\certs.jks` on Windows) | JVM tools |
| `MAVEN_OPTS`, `GRADLE_OPTS` | `-Djavax.net.ssl.trustStore=<that file>` | Maven, Gradle |
| Bazel system rc | `/etc/bazel.bazelrc` | Bazel's host JVM |
| `SSL_CERT_FILE`, `CURL_CA_BUNDLE` | the system CA bundle | OpenSSL consumers, Ruby, Erlang, PHP composer, libcurl |
| `REQUESTS_CA_BUNDLE`, `PIP_CERT` | the system CA bundle | pip, poetry, conda, conan |
| `NODE_EXTRA_CA_CERTS` | the system CA bundle | npm, yarn, pnpm, bun |
| `CARGO_HTTP_CAINFO` | the system CA bundle | cargo |
| `NIX_SSL_CERT_FILE`, `HEX_CACERTS_PATH` | the system CA bundle | nix, hex |
| `UV_NATIVE_TLS=1` | | uv |
| `SOURCE_DATE_EPOCH=0` | | reproducible timestamps |

The baseline variables are set on the build script's process, so an `ENV` line
in your Containerfile (or an `export` in your script) overrides them. If you set
`MAVEN_OPTS` yourself, include the truststore flags or Maven will not trust the
relay.

The JKS file is the relay's: `warden-io` downloads it from
`http://artifacts/ca.jks` and saves it unchanged, so no `keytool` is needed in the
image. A relay that does not serve it stops the build before your script runs,
with an error that says so: `warden-io` makes no truststore of its own.

## Package manager compatibility

| Manager | Trusts the relay through |
|---------|--------------------------|
| apt, apk, dnf, go modules, nuget/.NET | system trust |
| gem/bundler, composer | `SSL_CERT_FILE`, `CURL_CA_BUNDLE` |
| npm, yarn, pnpm | `NODE_EXTRA_CA_CERTS` |
| pip, poetry, conda, conan | `PIP_CERT`, `REQUESTS_CA_BUNDLE` |
| uv | `UV_NATIVE_TLS` |
| cargo | system trust, `CARGO_HTTP_CAINFO` |
| nix, hex/mix | `NIX_SSL_CERT_FILE`, `HEX_CACERTS_PATH` |
| maven, gradle | `MAVEN_OPTS`/`GRADLE_OPTS` and the JKS |
| bazel | `/etc/bazel.bazelrc` and the JKS |

## Adding support for another tool

Support for a tool is added to the baseline in `warden-io`
(`cmd/warden-io/baseline.go`), so it ships with the executor and reaches every
driver. Anything specific to one build belongs in that build's Containerfile or
script.
There is no plugin mechanism for setup scripts: the build environment runs no
setup code that `warden-io` did not ship with (BOOT-05 in
`docs/development/bootstrap.md`).
