# Build-Environment Bootstrap Model

How every driver gets a build environment from "started" to "running the build
script". This is the model the drivers share; the rules below are its
invariants, and BOOT-07 is how the model itself is allowed to change.

See [`README.md`](./README.md) for the rule format.

## The model

```
  HOST (warden + collector; the driver)        BUILD ENVIRONMENT
  =====================================        ==================================

  (1) isolate ------------------------------>  sole network path: the relay
      Hyper-V: write the relay seed (its       (exists before any guest code runs)
      NAT address, prefix, gateway and the     (relay VM reads its seed, sets its
      claim token: pre-claim values only),     upstream, starts the relay with the
      boot the relay VM, claim it with the     token; durable builds take their own
      token, the build link and the            Private switch from setup's slots)
      resolvers; only then boot the guest
                                               every VM driver: the relay's
                                               resolvers in the claim, RELAY-08

  (2) deliver the executor ----------------->  warden-io + a launcher
      per build, the driver's version          (seed disk, cloud-init ISO,
                                               copied-in file, ...)

  (3) start -------------------------------->  launcher: address from the seed,
      then hands off; no further host          command line or relay's lease (on
      steps inside the environment             Windows, the lease alone); then
                                               `warden-io initialize --gateway`
                                                 |   all of it over the relay:
                                                 |-- GET  /health
                                                 |-- GET  /ca.pem         trust
                                                 |-- GET  /bootstrap      trust policy
                                                 |-- GET  /ca.jks         Java trust
                                                 |-- the rest of the baseline, from
                                                 |     the CA by initialize itself
                                                 |-- GET  /build-script
                                                 |-- run the script
                                                 |     '-- GET cwd/<path>  (each COPY)
                                                 '-- POST heartbeat, artifacts, exit
                                                          |
  collector <==== tunnel ==== relay <=====================+
  (serves every input, lands every output)
```

Only the executor crosses into the environment outside the relay. Everything
the build consumes or produces passes through the relay, where it is recorded.
[`concepts/overview.md`](../book/src/concepts/overview.md) walks through each
step as pseudocode.

### Per-driver mapping

| Driver / guest | (1) Isolation | (2) Executor delivery | (3) Start trigger |
|---|---|---|---|
| qemu / Linux | By construction (DRV-80), in every configuration: one socket pair per build, the build VM's only network device, to the build's own relay VM, a relay release's `linux-vm` image claimed with its token, whose QEMU alone holds the other end ([the driver's guide, "The build link"](https://github.com/buildwarden/buildwarden-driver-qemu/blob/program/componentization/docs/driver.md#the-build-link)) | cloud-init `CIDATA` ISO per build | cloud-init `runcmd` |
| firecracker / Linux | By configuration (DRV-80): the slot `warden setup` makes, a per-slot host bridge whose only ports are the build VM's TAP and that of the build's own relay VM, a relay release's `linux-vm` image claimed with its token; its parts and their checks are in the driver's guide, [The build link](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/program/componentization/docs/driver.md#the-build-link) | cloud-init `CIDATA` ISO per build as a read-only virtio-blk drive (disk path), or `warden-io` appended per build to a launcher-only initramfs (direct boot) | cloud-init `runcmd` (disk path); the launcher's exec of `warden-io initialize` (direct boot) |
| qemu, hyperv / Windows | qemu: by construction (DRV-80), as on Linux: one socket pair per build to the build's own relay VM, the same image ([the driver's guide, "The build link"](https://github.com/buildwarden/buildwarden-driver-qemu/blob/program/componentization/docs/driver.md#the-build-link)). hyperv: by construction (DRV-80), on the service's NAT and a durable network's alike: the build VM's own Private switch to its own relay VM, with no COM port and no integration service on; the shared NAT is the relay's upstream and Hyper-V sockets the platform's ([the driver's guide, "The build link"](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/program/componentization/docs/driver.md#the-build-link)). The relay VM, a relay release's `hyperv-vm` disk, gets its pre-claim values on a per-build relay seed (`WARDENRELAY`) and is claimed with its token | `WARDEN` seed disk per build (`warden-io.exe`, `warden-run.ps1`) | `warden-run` startup task baked at prepare; the address from the relay's DHCP lease alone, then `warden-io initialize --gateway` |
| vz / macOS | By construction (DRV-80): one socket pair per build, the build VM's only network device, to the build's own relay VM, a relay release's `linux-vm` image claimed with its token, which alone holds the other end ([the driver's guide, "The build link"](https://github.com/buildwarden/buildwarden-driver-vz/blob/program/componentization/docs/guide.md#the-build-link)) | **Baked into the image at prepare** (D2) | launchd daemon baked at prepare |
| container | By configuration (DRV-80): a namespace holder, isolated by a privileged sidecar before the build container exists, and the relay's namespace bounded; each build checks its parts before the build container starts ([the driver's guide, "The build link"](https://github.com/buildwarden/buildwarden-driver-container/blob/program/componentization/docs/guide.md#the-build-link)) | Tar stream of `warden-io` (mode 0755) copied into the created, not yet started, build container | Container start; entrypoint `warden-io initialize` |

The Hyper-V driver runs Windows guests only; a Linux guest seed is not yet
implemented.

### Deviation register

Known places where a driver does not yet follow the model. Removing an entry
needs only the change that removes it. Adding one is a model change (BOOT-07).

| ID | Driver | Invariants | Deviation | Plan |
|---|---|---|---|---|
| D2 | vz | BOOT-02, BOOT-06 | `warden-io` and its launchd daemon are baked into the prepared image, so the executor version is the one from the last prepare, and a stale one lacks newer baseline steps. | Tracked |
| D4 | vz | BOOT-02, BOOT-03, BOOT-05 | The driver writes the relay's CA, by its fingerprint, issuer and serial number, into macOS's trust settings (`/private/var/protected/trustd/private/Admin.plist`) on the build's own clone of the disk, after the claim and before the guest starts. It reads the CA where the driver contract has warden put it (DRV-92). macOS 27.2.1 lets nothing in a guest without a user change them. `initialize` still fetches the CA from the relay, checks that the system trusts it, and stops when it does not (INIT-21). The file is undocumented. | Until there is a supported way: the idea `macos-supported-root-trust` |

D1 (the container driver's host-driven setup) and D3 (setup material on the
container driver only) were removed.

---

### BOOT-01 — Isolation precedes execution

**Severity:** MUST
**Check:** agent-judgment

The build environment's only network path is the relay before any code from the
build environment runs: the launcher, the executor and the build script alike.
Topological isolation satisfies this by construction. Isolation applied to an
environment that is already running does not, unless nothing in it can run until
the isolation is in place. The isolation this requires is the build-link guarantee
of the driver contract (DRV-79), and each driver states in its own documentation
whether it keeps it by construction or by configuration (DRV-81).

This is a security boundary (GLOBAL-06).

---

### BOOT-02 — The executor is the only out-of-band input

**Severity:** MUST
**Check:** agent-judgment

The host delivers exactly one thing to the build environment outside the relay:
the executor (`warden-io`) and the minimal launcher that starts it. It is
delivered per build by the driver and matches the version of the driver that
delivers it. The build script, context files, the CA and extension material
never travel this way (on vz the CA's trust setting does: D4).

---

### BOOT-03 — One start, then hands off

**Severity:** MUST
**Check:** agent-judgment

The environment starts `warden-io initialize` itself, through its platform's
boot mechanism or entrypoint. After starting the environment the host performs no
steps inside it (no `exec`, no file copy, no guest-side commands); it only
observes, through the relay and the environment's lifecycle state.

The launcher locates the executor and starts it. Network addressing applied by
the platform's own boot configuration (cloud-init `network-config`, a fixed
address on a single NIC, or a DHCP lease served by the relay) is allowed in the
launcher; trust, DNS and every other setup step belong to `initialize`.

Interactive debugging (`warden shell`) is not a build and is exempt once
`initialize` has finished setup.

---

### BOOT-04 — Build inputs come from the relay

**Severity:** MUST
**Check:** automated + agent-judgment

The CA, the build script and every context file reach the build environment by
the executor fetching them from the relay (`/ca.pem`, `/build-script`,
`http://cwd/<path>`), which pulls them from the collector. This keeps every byte
the build consumes inside the relay's record (RELAY-02).

The automated part checks that the executor's fetch paths are the only readers of
build inputs in `cmd/warden-io/`.

---

### BOOT-05 — Environment setup is the executor's domain

**Severity:** MUST
**Check:** agent-judgment

`initialize` applies a fixed baseline (trust-store and build-system
integrations, best-practice defaults) from the relay's CA, plus the trust policy
the orchestrator sends as a declarative config over the relay (`GET /bootstrap`,
package `bootstrap`). A step of it that fails stops the build before its script
and is reported through the relay. One part of the baseline, the Java trust store, is fetched
from the relay (`GET /ca.jks`), which makes it from its CA; `initialize` saves it
unchanged, makes none of its own, and fails the build when the relay does not
serve it. It is data, a public certificate in the form Java reads, and no setup
code. The orchestrator generates no setup material: no files, no
scripts, no environment variables. The build script it translates from the
user's build definition is a build input (BOOT-04), not setup. The guest runs no
setup code it did not ship with.

Signed 2026-10-28 by Bootstrap comparison; it replaced "setup material comes
from the relay too", under which host-generated files and scripts were served by
the relay.

---

### BOOT-06 — Images carry hooks, not content

**Severity:** MUST
**Check:** agent-judgment

A static or prepared image may carry a generic hook that finds and starts the
per-build executor (the Windows `warden-run` task, cloud-init itself). It carries
nothing per-build and nothing tied to a warden version, so a warden upgrade never
needs an image re-prepare to take effect.

No boot asset or image, the relay VM's included, carries a network value
the orchestrator chooses per build: an address or prefix, a gateway, a
resolver or a claim token. The relay is configured through its claim
(RELAY-08); only its pre-claim values, its own address, prefix and gateway
and the claim token, come on its boot channel, a per-build relay seed or
its kernel command line. The build environment gets its network values
from its seed, its kernel command line or the relay's DHCP lease. A boot
asset may carry the launcher that reads such a channel, but no default
that stands in for it.

---

### BOOT-07 — The model changes only by a signed comparison

**Severity:** MUST-review
**Check:** automated + agent-judgment

A change that alters the model above (the diagram, an invariant, the per-driver
mapping beyond correcting it to match the code, or the deviation register by
adding an entry) is a model change. A model change needs a design document with a
**Bootstrap comparison** section, and the human's review of that design must
explicitly accept that comparison before implementation starts. The comparison
contains:

1. The current model diagram and the proposed one, side by side or one after the
   other.
2. A table with one row per invariant (BOOT-01 to BOOT-06): current, proposed,
   and what changes for each driver.
3. What the change gains, and what it costs in security posture and in the
   record of what the build consumed.

The edit to this document is a rule change: the design of the feature that
needs the model change names it, the design review approves it by name
alongside the comparison, and the feature's own change makes it.

Changes that bring a driver into line with the model, or that leave it untouched,
are not model changes. They still name the invariants they rely on in their
design's `rules`.

The automated part flags a diff that touches the bootstrap surface without
touching this document. The bootstrap surface here is the executor's setup
(`cmd/warden-io/initialize*.go`, `baseline.go`, `trust_*.go`), the
bootstrap config (`bootstrap/`) and the executor delivery the kit gives a driver
(`driver/linuxguest/`, `driver/winguest/`). The rest of it is in other
repositories, whose changes are held to this rule by review: the relay's
guest-facing endpoints and its VM's init and image in
[buildwarden-relay](https://github.com/buildwarden/buildwarden-relay), and each
driver's isolation, delivery and start code in the driver's own. The agent part judges whether a
change counts as a model change.
