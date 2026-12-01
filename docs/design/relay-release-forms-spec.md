---
feature: relay-release-forms-spec
status: archived
drivers: [interface]     # the driver contract gains the compatible-shapes declaration and three
                         # common keys (seam 9). No driver's behaviour changes: none declares
                         # or reads them before its M6 item; the container driver's code changes
                         # only by the kit's renamed identifiers (Cross-driver impact)
seams: [relay-release-forms, driver-contract, ledger-format, relay-claim]
                         # seam 8, written for the first time, in the specs repository; seam 9,
                         # specs/driver-contract/v1.md and its suite; seam 4, one optional,
                         # unsigned member of the environment metadata; seam 1, CLAIM-39
                         # amended in the specs repository so that a host-mode relay started
                         # without a segment refuses a claim without build_link (return r4,
                         # b16; Specification changes)
surfaces: [config]       # three common keys of the driver contract, relay_shapes,
                         # relay_source and relay_verify, documented in the book's
                         # configuration page; no driver reads them yet (UX-01)
repos: [buildwarden/buildwarden, buildwarden/buildwarden-specs]
                         # home first: the driver contract, its suite, the kit, the environment
                         # metadata, the umbrella's amendments and this design; the second holds
                         # seam 8's specification and suite, and has no area map, so it is one
                         # exclusive area (FLOW-05)
merge_first: [buildwarden/buildwarden-specs]
                         # the driver contract cites seam 8's document, which merges on the specs
                         # program trunk first
areas: [designs, specs, conformance, driver-core, driver/container, cli, book]
                         # designs: this design and the umbrella's amendments; specs:
                         # specs/driver-contract/ and specs/metadata-environment/; conformance:
                         # conformance/driver/ (cases and the fake); driver-core:
                         # driver/relaysource/ and driver/drivercmd/; driver/container: the
                         # kit's renamed identifiers in two files; cli: the copy of the driver
                         # contract's schema that cmd/warden embeds; book: the common keys in
                         # docs/book/src/guide/configuration.md
security_boundary: none  # no code on a boundary changes behaviour: no driver resolves its relay
                         # through the new kit code before its M6 item. What M6's posture will
                         # be (sources and verification as the operator's configuration, nothing
                         # verified by default, the environment's seeded random source) is
                         # flagged (b1, b3 settled, b15; Security note)
alters_relationships: true   # seam 8 becomes a contract between relay releases and every driver;
                         # building a relay's environment moves from relay releases to drivers'
                         # recipes; the driver contract gains the relay's shapes, source and
                         # verification
design_review: required  # the umbrella test's U1 and U2 fail: the ownership of a relay's
                         # environment moves to the drivers, and b1, b5 to b8 and b15 are
                         # component design, b14 privileged work, all flagged; U6 holds
                         # (Design, The umbrella test). Return r4: b16 is component design
                         # (seam 1, and b2 reopened), flagged, so Jeff reviews the delta from
                         # 33956eb
native_validation: []    # nothing runs natively: the suites run in Linux CI, and no driver's
                         # behaviour changes (Validation plan)
tier2_gaps: []           # no implementation of seam 8 exists yet; what no case checks is listed
                         # in each specification's not-machine-checked section (Validation plan)
rules: [GLOBAL-06, GLOBAL-07, GLOBAL-08, GLOBAL-09, GLOBAL-10, GLOBAL-11, GLOBAL-12, RELAY-02,
        RELAY-03, RELAY-04, RELAY-05, RELAY-07, RELAY-08, BOOT-01, BOOT-06, BOOT-07, ORCH-01,
        UX-01, UX-04, TEST-02, TEST-03, TEST-05, FLOW-01, FLOW-02, FLOW-03, FLOW-05, FLOW-06,
        FLOW-07, FLOW-08, FLOW-09, FLOW-12, FLOW-14, FLOW-19, FLOW-20, LOOP-02, LOOP-04,
        LOOP-07, LOOP-08]
rule_changes: []         # no rule moves here: RELAY-04's restatement stays M6's, and GLOBAL-08's
                         # list of seams the adoption item's (Rule changes)
concepts: [relay-release-forms, release-manifest, native-binary, relay-shape, binary-entry,
           relay-recipe, shape-preference, relay-source, relay-verification,
           relay-launch-interface, relay-environment-requirements, reference-implementation,
           operator-configuration, trust, driver-contract, environment-metadata, seams,
           specs-repo, conformance, program]
related: [componentization.md, reference-implementation.md, driver-contract.md, seam-specs.md,
          program-north-star.md, hyperv-relay-per-build-channel.md, firecracker-driver.md,
          unified-bootstrap.md]
---

# Seam 8: the relay's release, its native binary and its shapes

## Problem

The componentization umbrella lists seam 8, the relay's release forms, among
the seams that get a specification and a conformance suite in
`buildwarden/buildwarden-specs`: "each form (host-mode binary per platform,
unikernel image, appliance image, OCI image) with a published hash, and the
devices a relay VM needs. The list is open-ended." No phase row writes it.
`driver-contract` (K1) raised the gap as its a11, and Jeff answered (a) on
2026-11-14: K1 defines four form names and four file roles as provisional Go
constants of the kit (`driver/relaysource`), and seam 8 is its own S-track
item, "to exist before M6 adopts a release". This is that item.

Its first design (read at `40f6c52`) wrote the four forms down as the seam.
Jeff sent it back in review r1 (2026-11-23) to start over from first
principles: *drivers dictate the relay environment they need to enforce the
boundary on their build environment.* The relay's release is a native binary
per platform, always; every other shape a relay can take is an optional
prebuilt convenience, specified when the relay can output it, and a driver
may instead build its own environment around the binary, an entry the
operator lists like a shape (review r3: explicit binary entries, no
implicit fallback).

The second design (read at `e5be8a8`) did that, and made the release
manifest's hash the trust root, pinned in every launcher's release, with a
required ledger record of which relay ran. Jeff sent it back in review r2
(2026-11-28): BuildWarden is a reference implementation. Trust in a ledger is
its operator's; nothing about the relay is signed into it or needed by its
reader; a rebuilt or patched relay is not second-class; the manifest is
descriptive; and where a relay comes from and how it is checked are the
operator's configuration, with nothing verified by default. That is now
GLOBAL-12, and the umbrella's subsection **BuildWarden is a reference
implementation**: "A release's published digests (seam 8) are information
about that release, never a trust root." Both reviews are quoted in full
under **Design review**. This third design is written against them.

What is missing, concretely:

- **No description of a release.** Nothing says what a relay release
  consists of: which files, for which platforms, in which roles, of what
  size and digest. K1 left the source's "manifest and hash format" to
  seam 8.
- **No written interface for the binary.** How a launcher starts the relay
  executable (its mode, its claim address, its frame socket, its claim
  token) is code in five drivers and the relay VM's init.
- **No statement of what the relay needs from its environment.** The
  firecracker and qemu relay VMs carry an entropy device so that the CRNG is
  seeded before the relay makes its keys (RELAY-03), and the M0 spike found
  that Hermit fails closed without one; nothing says that every environment
  a relay runs in must give it one, or what else it must give.
- **No way for a driver to say which shapes it can run, or for an operator
  to choose the shape, the source or the checks.** K1's `RelayForm` is a
  closed list of four names that no release publishes; the driver contract
  says nothing of the relay; and K1's `Relay.Verify` checks a file against
  "the published" hash, a check of BuildWarden's release built into the kit
  (`reference-implementation`, What is not changed, leaves it to this redo).
- **Nothing a reader may learn of the relay, and nothing it must.** K1 left
  "whether a build's record should name the relay's form and version" to
  seam 8 and M6; GLOBAL-12 now bounds the answer.

Today's drivers already build their relay's environment themselves: qemu
and firecracker boot an Alpine kernel and initramfs with the Go relay
appended per build, Hyper-V builds its boot disk on the host
(`refresh-cache.sh`), vz runs the binary as a host process, and the
container driver's development build makes an image from the binary
(`driver-contract`, The relay source). What they lack is a described release
to build from and an interface to start it on.

M6 is wave 5, but the relay's M2 and M3 produce releases now, and the relay
repository's profile is to declare seam 8 among its consumables (LOOP-08
step 5). They need the core before their first release.

## Prior art

- [`componentization`](componentization.md): seam 8's row; the subsection
  **BuildWarden is a reference implementation** (a release's published
  digests are information, never a trust root), which every Decision below
  follows; Decisions 3 (specifications with black-box suites in the specs
  repository), 11 (native binaries usable at host level on every supported
  OS and architecture, and unikernel images; more forms may follow), 12 (the
  appliance and the OCI image on the kernel network path; the unikernel and
  host mode on the relay's own stack); a3 (host mode Linux first, then
  macOS); the Cross-driver table's column "Relay form expected at M6", which
  this design amends (**Amendments to the umbrella design**). Its Defaults
  and overrides names "which relay release form each driver uses and how it
  is overridden (K1, M6)" as a default the program adds; Decisions 4 and 8
  are it.
- [`reference-implementation`](reference-implementation.md) and GLOBAL-12,
  its rule: trust in a ledger is the operator's; the system is unsigned,
  optional metadata at most; no component hard-links to BuildWarden's
  releases, manifests, digests, keys or verification; sources and
  verification are configuration; nothing is verified by default. Its a6
  leaves seam 8's row and the kit's `Relay.Verify` to this redo. The
  umbrella test's U6 checks it.
- [`driver-contract`](driver-contract.md) (K1): Decision 11 and a3 (the relay
  source is a kit library; "K1 adds no relay key", which this design departs
  from on Jeff's r1 note (8) and r2 note (4), b6 and b15); a11 (this item);
  the relay source's per-driver table, the evidence that drivers already
  build their relay's environment around a binary; the precedence and the common keys (DRV-C4, DRV-C8), which the
  new keys follow; its **Amendments to the umbrella design**, whose form this
  design's amendments take.
- [`seam-specs`](seam-specs.md) (S1): the specs repository's conventions
  (document sections, numbered requirements, `not-machine-checked.txt`,
  `cases/`, `bw-conformance-<directory>`, target files, the Linux sandbox,
  the `exec` launcher, the in-process attachment, per-directory tags),
  reused as they are (Decision 1).
- [`hyperv-relay-per-build-channel`](hyperv-relay-per-build-channel.md):
  RELAY-08's pre-claim values and BOOT-06's boot channel, the relay seed and
  the `warden.<key>=<value>` words. Under this design those are a VM
  environment's channel, which a recipe or a shape's document defines; the
  binary's own interface (Decision 5) is what the channel feeds.
- [`firecracker-driver`](firecracker-driver.md): the entropy device on the
  relay VM "so the CRNG seeds before the relay makes its keys" (RELAY-03),
  reused as Decision 6's first requirement.
- [`unified-bootstrap`](unified-bootstrap.md): BOOT-06 as it stands. This
  item changes no BOOT rule.
- [`program-north-star`](program-north-star.md): the umbrella test, the
  question kinds on a program item (FLOW-07, FLOW-19, FLOW-20), the
  pre-release tags `<directory>/vX.Y.Z-dev.N`.
- `prebuilt-artifacts` (approved at `7a85a33`, held): "how a relay states its
  version becomes seam 8's to say" (b10).
- `specs/build-ledger/v1.md`: **What the record proves** (the record is as
  trustworthy as the orchestrator and the host), and metadata "is never part
  of the signature input" (Metadata), which is why Decision 11's member is
  unsigned by construction.
- The VZ spike report, `spike/REPORT.md` on `buildwarden-relay` `main`: a
  virtio entropy device on every relay VM, the kernel refusing to produce
  random data without one.
- Python's source distribution and binary wheels, the analogy Jeff's r1 note
  uses: the source is always published, wheels are optional, and an
  installer that finds no wheel for its platform builds from the source.
  Decisions 2, 7 and 8 follow it, with two differences: an environment
  built around the binary is not compiled (the binary is the same, and only
  its environment is built), and the binary is an entry the operator lists,
  never an implicit fallback (review r3), as `pip`'s `--only-binary` and
  `--no-binary` make the choice explicit. Like `pip`'s `--index-url` and `--require-hashes`,
  where the files come from and whether their digests are checked are the
  installer's configuration (Decision 4).
- Standards: GLOBAL-08 (versioned seams), GLOBAL-09 to GLOBAL-11 (the keys'
  defaults, and no implicit fallback), GLOBAL-12 (above), RELAY-03 (keys made
  in memory at start, which needs entropy), RELAY-04 (three modes), RELAY-07
  (no build state on the relay's disk), RELAY-08 and BOOT-06 (pre-claim
  values only on the boot channel), TEST-05 (seams tested by the specs
  repository's suites), LOOP-02 (specification first), LOOP-07 (adoption by
  a reconciliation item).

## Decisions

1. **Seam 8 is one specification, `relay-release-forms`, in the specs
   repository, and version 1 is its core only.** Requirement prefix `FORM`;
   two roles, the *release* (what a relay's release publishes, whoever built
   it) and the *launcher* (a driver, the harness, or an integrator's tool
   that starts a relay from a release). The core is the descriptive manifest
   (Decision 3), the native binaries and their roles (Decision 2), what a
   launcher may and may not do about where a release comes from and how it
   is checked (Decision 4), the binary's launch interface (Decision 5) and
   what the relay requires of any environment it runs in (Decision 6). It
   defines no shape (Decision 7). The directory has the document `v1.md`,
   the manifest's schema `v1.manifest.schema.json`,
   `not-machine-checked.txt`, the suite in `cases/`,
   `bw-conformance-relay-release-forms` and a `CHANGELOG.md` from `v0.1.0`.
   - *Rejected: version 1 with the four forms of K1 and their devices*, the
     first design. Review r1: a shape is specified only once the relay's
     own release can output it, and none can today.
   - *Rejected: a section of `relay-claim`.* That document puts "who starts
     a relay" outside its scope, and a claimant is not a launcher.

2. **The native binary per operating system and architecture is the
   source distribution: every release carries it.** A release publishes the
   relay executable for each platform it supports, as a plain file (not an
   archive), with the role `binary`. A release conforms for the platforms
   it carries: a launcher needs only the platform it runs, and refuses,
   naming that platform and the source, a release that lacks it. A release
   meant for general use SHOULD carry `linux/amd64` and `linux/arm64`, the
   platforms of every relay environment a driver builds (a container, a
   Linux VM) and of host mode on Linux; it MAY carry others (`darwin/arm64`
   once host mode reaches macOS, umbrella a3). An operator's build for the
   one platform they run is a release like any other (GLOBAL-12; review r3,
   folded in). Each
   Linux binary is statically linked and needs no file but itself, so that
   a recipe can put it in an empty root file system. Platform names are Go's
   (`linux`, `darwin`, `windows`; `amd64`, `arm64`), as the specs
   repository's own binaries use. The manifest says, per binary, which
   modes it runs (`host`, `container`, `vm`). Roles are an open
   vocabulary: version 1 defines `binary`, a shape's document may define
   more, and a launcher ignores a file whose role it does not use. These
   are the release's interface, whoever builds it: an operator's own build
   of the relay is a release when it meets them (settled by r2 note (5),
   b4).
   - *Rejected: archives (`.tar.gz`) as the released files.* A launcher
     would unpack before it can use or hash what it runs.
   - *Rejected: a binary per mode.* The relay chooses its mode from its
     arguments; one executable per platform is what is tested.

3. **A release is described by one manifest, which is descriptive only.**
   `relay-release.json`, valid against `v1.manifest.schema.json`, published
   beside the release's files. Its members: `manifest_version` (1); `relay`
   (the implementation's name, free text) and `version` (free text, the
   producer's); `specs`, the specification releases the relay implements
   (`relay-claim/v0.1.0`, ...); `binaries`, each with `os`, `arch`, `modes`,
   the least memory it runs in, and its file (a name relative to the
   manifest, the size, the SHA-256); and `shapes`, an open list whose entries
   each name a shape (`<name>/v<N>`, Decision 7), its files by role in the
   same form, or for an image its reference, and whatever else that shape's
   document defines. Version 1's schema checks the common members of a shape
   entry and nothing of a particular shape. The sizes and digests are
   *information about the release*: what its producer says the files are.
   The specification gives them no standing beyond that: no member is a
   trust root, no producer is named or preferred, and a manifest an operator
   writes for their own rebuilt or patched relay is a manifest like any
   other (GLOBAL-12; Jeff's r2 notes (2) and (3)). A relay states its
   version here and nowhere this specification requires (b10).
   - *Rejected: a `SHA256SUMS` file alone.* It says nothing of platform,
     mode or shape.
   - *Rejected: a sidecar per file*, or an OCI artifact for every file: a
     launcher would fetch N small files, or need a registry client to start
     a host binary.
   - *Rejected: a published hash of the manifest as the release's identity*
     (`relay-release.json.sha256`, the second design). Review r2, note (3):
     the manifest is descriptive. A producer may publish such a file as
     information; the specification neither requires nor reads it.
   - *Rejected: a `producer` or `official` member.* It would let a reader
     rank one build above another, which GLOBAL-12 forbids.

4. **No trust root: where a release comes from and how it is checked are
   the operator's configuration, and a launcher checks nothing by default.**
   The specification states, as launcher requirements:
   1. A launcher takes its release from a *source* the operator configures:
      a base location holding a manifest (an `https` URL or a directory,
      the relay's own release or an internal mirror alike), a manifest
      file, or a single binary file (a release with that one binary and no
      shape). A launcher MAY have a default source; it uses it as it would
      any other, and the specification names none. A single-binary source
      states no platform, so the launcher reads the binary's executable
      header (its format, ELF, Mach-O or PE, and its machine) and takes the
      release to carry that binary for that operating system and
      architecture only; nothing is assumed from the file's name or the
      operator's list, and a header it cannot read is a `fixable` error
      naming the file and the source.
   2. A launcher MUST NOT require a particular producer's release,
      manifest, digest, key or signature, and MUST NOT build one in as a
      trust anchor. Nothing it says, records or refuses treats a source or
      a build as more or less trustworthy than another.
   3. A launcher checks nothing unless the operator configures a check.
      Version 1 names the checks a launcher offers, so that every launcher
      means the same by them: `none` (the default: the launcher uses what
      the source gives it, sizes and digests in the manifest included, as
      information); `manifest` (each file the launcher uses is checked
      against the size and SHA-256 the source's own manifest states); and
      `sha256:<hex>` (the manifest the source gives is checked against the
      digest the operator supplies, and then each file used against it, as
      `manifest`). A launcher MAY offer more checks (a signature, an allow
      list) as its own configuration.
   For a single-binary source, which has no manifest: `sha256:<hex>` is
      checked against the binary file itself; `manifest` is refused with a
      `fixable` error naming the source, since there is no manifest to check
      against; and the binary's modes and memory are whatever the operator
      runs it with (review r3, folded in).
   4. A check the operator configured that fails is an error that names
      the file, the source and the configuration that asked for the check,
      before anything is run; it is never a reason to try another source,
      shape or path.
   An environment a driver builds around a binary the source gives, with
   its recipe (a binary entry, Decision 8), is as first-class as any shape
   (Jeff's r1 note (6));
   reproducing one bit for bit is not required, for validation or otherwise
   (r1 note (5)). What makes a relay trustworthy is the system the operator
   runs it in, as **What the record proves** already says (b1).
   - *Rejected: the manifest's hash pinned in each launcher's release, the
     trust root* (the second design's Decision 4). Review r2, note (2), and
     GLOBAL-12: a BuildWarden digest built in as a trust anchor, and an
     official build ranked above a rebuilt one.
   - *Rejected: `manifest` as the default check.* GLOBAL-12's last bullet:
     not even a digest the source itself supplies is checked unless the
     operator configures it. It would also say nothing an operator's own
     mirror could not change with the files.
   - *Rejected: a required signature over the manifest.* A required key of
     a producer's is what GLOBAL-12 rules out; a launcher may offer a
     signature check as configuration (point 3).
   - *Rejected: no named checks, each launcher its own.* Then `manifest`
     would mean one thing to one driver and another to the next, under a
     key every driver shares (Decision 8).
   - *Rejected: reproducible environments built around the binary*, with a
     digest of the built environment to compare. Review r1, note (5).

5. **The binary's launch interface is its arguments and one environment
   variable, the same on every platform and fixed by the specification.**
   `relay --mode=<host|container|vm> --claim-addr=<address>:<port>`, and
   per mode: `--fd=<n>` in host mode (the inherited frame socket of the
   build link), `--build-if=<name>` in vm mode (the build link's interface).
   The claim token is in `WARDEN_CLAIM_TOKEN`. Nothing else configures it:
   these are RELAY-08's pre-claim values and the wiring it calls "how the
   relay is started"; everything else is a claim field. Every argument the
   mode needs is required: there is no detected mode and no default
   descriptor, address or subnet. The relay writes its log to standard
   error; on a missing or malformed value it says which on standard error
   and exits non-zero before it serves anything. Its own address, prefix and
   gateway in vm mode are the environment's to configure before the binary
   starts (Decision 6); how they and the token reach that environment, a
   relay seed or a kernel command line, is the recipe's or the shape's,
   under RELAY-08 and BOOT-06 (settled by r2 note (5), b2).

   *A host-mode binary has no segment of its own* (return r4, b16). In host
   mode the binary takes its claim on `--claim-addr`, an address of the
   host, and the network stack of its build link is its own, built only
   when it is claimed (CLAIM-39, CLAIM-44). So nothing about the build link
   is needed to receive a claim, and RELAY-08 gives it no pre-claim value:
   the build link is the claim's `build_link`. A host-mode binary claimed
   without a `build_link` refuses the claim with `400` and a body that
   starts `claim refused: `, and stays claimable (CLAIM-48). That is
   `relay-claim` CLAIM-39 as amended by this item: a host-mode relay started
   without a segment refuses such a claim, as a vm-mode relay whose build
   interface has no address does (CLAIM-38), and one started with a segment
   (the Go relay's `-subnet`) builds on it as before. A launcher that starts
   a binary in host mode claims it with a `build_link` (a new launcher
   requirement of seam 8). Every host-mode claimant the drivers have does
   so already: vz, the one driver that starts its relay in host mode
   (`driver/vz/driver.go:317`), claims with `req.Link().Claim()`
   (`driver.go:235`), and `BuildRequest.Link()` is never nil
   (`driver/driver.go:95`, `OrDefault`); its own comment says "It takes the
   build link from the claim, not --subnet" (`driver.go:314-315`).
   - *Rejected (r4): a required `--segment` in host mode, with no default.*
     RELAY-08 lets reach the relay before its claim only what it needs to
     receive a claim at all, and a host-mode relay needs no segment for that.
     The segment would be the build link on the boot channel, standing in
     for an absent claim field, which RELAY-08's second bullet forbids, and
     every warden build would give the same setting on both channels, since
     every host-mode claimant sends `build_link`.
   - *Rejected (r4): CLAIM-39's fixed segment listed as a known divergence,
     with a `relay-claim` follow-up before `relay-release-forms/v0.1.0-dev.1`.*
     Seam 8's first pre-release would describe a binary that cannot meet a
     requirement of the seam it implements. A known divergence records how
     the reference implementation differs from a rule, not two
     specifications that contradict each other.
   - *Rejected (r4): every host-mode relay refuses a claim without a
     `build_link`.* The Go relay's `-subnet` fallback, which `relaycfg`
     names, would become a divergence from seam 1, and no claimant gains.
   - *Rejected: the VM boot channel (`warden.*` words, the relay seed) in
     the core.* It is how one kind of environment feeds the binary, and the
     environment is the driver's (Decision 10) or a shape's (Decision 7).
   - *Rejected: argument templates in the manifest.* Every launcher would
     carry a template engine, and RELAY-08 could no longer be checked by
     reading one document.
   - *Rejected: the Go relay's detected mode and its defaults* (`--fd=3`,
     `--subnet`, a claim address on every interface). Each is a guess
     GLOBAL-11 rules out; they are the Go relay's divergences (Decision 14).

6. **What the relay requires of any environment it runs in.** Stated once,
   for every launcher, recipe and shape, and checked by none of the relay's
   own code beyond refusing to start (settled by r2 note (5), b3):
   1. *Entropy.* The environment's random source is seeded before the
      relay starts: on a VM, an entropy device, or the processor's or
      firmware's source where the hypervisor gives none (`RDSEED`, the UEFI
      RNG protocol). The relay blocks or refuses rather than make a key
      from an unseeded source (RELAY-03).
   2. *Time.* The clock is within 5 minutes of UTC when the relay starts,
      since it issues and checks certificates.
   3. *Network, by mode.* Host: the frame socket on `--fd`. Container: the
      build link's interface in the relay's network namespace and a route
      upstream. Vm: the interface `--build-if` names, configured with the
      relay's own pre-claim address, prefix and gateway, and an upstream
      interface with a route, before the binary starts. The claim address is
      reachable from the claimant (DRV-42). What else the build link must
      be is seam 7's.
   4. *Privileges.* In container and vm mode, binding ports 53, 80 and 443
      on the build-link address.
   5. *Storage.* No persistent writable storage: the relay keeps no build
      state on disk (RELAY-07), and an environment gives it none to keep;
      a memory-backed temporary directory is allowed.
   6. *Memory.* At least what the manifest states for the binary, when it
      states one (a single-binary source states none).
   7. *Output.* Its standard error kept by the launcher (a driver's
      `relay.log`).
   These are requirements of the relay's function (its keys, its
   certificates, its network), not of any producer: a relay the operator
   built meets them the same way.
   - *Rejected: devices per hypervisor in the core* (two NICs in order, a
     console, an optical drive). They are one recipe's or one shape's
     choices; the core states the need, not the device.
   - *Rejected: entropy optional where the kernel has other sources.* A
     relay that makes its CA and signing keys at start is exactly what
     RELAY-03 guards; one rule for every environment is simpler to check.

7. **Shapes are the wheels: each is its own versioned addition, specified
   once the relay's own release outputs it.** A *shape* is a prebuilt
   environment for the relay (an OCI image, a VM image for one hypervisor,
   a unikernel image), named `<name>/v<N>` as the ledger names environment
   types (`oci-image/v1`). Each is specified by its own document, in its own
   directory of the specs repository (`relay-shape-<name>/v<N>.md`), with
   its own tag, so that it is released when it is ready and changes without
   a release of the core. A shape's document says which roles its files
   have, how a launcher starts it (its boot channel, which carries only the
   pre-claim values), which `relay-claim` mode's requirements it meets, and
   how it meets each of Decision 6's requirements. It describes; it adds no
   trust root and no check of its own: Decision 4's sources and checks
   apply to a shape's files as to the binary, and an operator who builds
   the same shape themselves has that shape. A new major version of a shape
   is a new name. Version 1 of the core names none, and a launcher ignores
   a shape entry it does not run (b5).
   - *Rejected: a minor version of the core per shape.* Every shape's
     release would wait on, and be versioned with, the core's.
   - *Rejected: unversioned shape names.* A driver declares what it can
     run, and an incompatible change to a shape would make that declaration
     false without anything changing in the driver.
   - *Rejected: a shape's document defining its own verification* (a
     signed image, say, required). That is a check of the producer's, which
     GLOBAL-12 leaves to the operator's configuration.

8. **A driver resolves its relay by a preference list of shapes and binary
   entries, tried in order against the release from the source the operator
   configured, with no implicit fallback.** The driver contract (seam 9,
   `specs/driver-contract/v1.md`) gains:
   - *Binary entries*, reserved names of the core and not versioned shapes:
     `binary:<os>/<arch>`, with Go's operating system names (`linux`,
     `darwin`, `windows`) and the architecture `amd64`, `arm64` or the
     special `native`. A binary entry means that the driver builds its
     relay's environment around that specific binary, with its recipe
     (Decision 10), so a driver may use a binary of another operating system
     than its host's (a Linux binary in a VM on a Mac). `native` means the
     CPU architecture of the host whose hardware runs the relay's
     environment, which the binary must match: a VM or container on this
     host runs a `native` binary only with the host's own architecture,
     never under emulation. The driver resolves it before it tries the
     entries. A relay on the same hardware is rarely well served by another
     architecture (Jeff, review r3). A driver whose relay
     does not run on its own host (a cloud driver) does not declare
     `binary:<os>/native` among its compatible entries; it declares
     concrete architectures, so that what it can support is not tied to the
     orchestrator's or the driver's own machine, and an operator's `native`
     entry for it is refused as any entry it does not declare. Examples:
     `binary:linux/native` (a Linux VM or container on this host),
     `binary:darwin/native` (host mode on a Mac), `binary:linux/amd64`.
   - `describe.capabilities.relay_shapes`: the shapes, as `<name>/v<N>`, and
     the binary entries the driver can run or build around, its *compatible
     entries*; absent means none.
   - A common key, `relay_shapes` (an array of strings): the preference
     list, in order, under `[driver]` or `[driver.<name>]` with the
     precedence every common key has. An entry is accepted only if it is
     literally one of the driver's compatible entries; `native` and a
     concrete architecture never match each other (a driver that declares
     `binary:linux/native` refuses `binary:linux/amd64` unless it declares
     that too). The driver refuses, with a `fixable` error that names the
     file, the key and its compatible entries, an entry that is not one of
     them, and an entry given twice.
   - Resolution, with no implicit fallback (GLOBAL-10): the entries are
     tried in the order given, and the first one available in the release
     from the configured source (Decision 4) is used. A shape is available
     when the release carries it for the environment's platform; a binary
     entry when the release carries a binary for that operating system and
     (resolved) architecture, which for a single-binary source is the
     platform its executable header states (Decision 4). When none is, the build fails with a
     `fixable` error that names the list, where it was set, and the source.
     An operator who wants "this shape, else the binary" lists the binary
     entry last.
   - A configured check (Decision 4) that fails, or a recipe that fails, is
     an error that names it, never a reason to try the next entry. With no
     check configured, nothing is checked and so nothing of this kind fails.
   - Unset, the list is the driver's default, which it states in the key's
     `usage` as every common key's default is stated. At M6 each bundled
     driver's default is its binary entry, which its M6 item names
     (`["binary:linux/native"]` for the VM and container drivers; Decision
     12).
   A driver that runs a release of seam 8 honours the key; a driver that
   runs no relay that meets seam 8 (an integrator's own) lists
   no entry. New requirements follow `DRV-70` and `DRV-C12` (b6).
   - *Rejected: a key of each driver's own.* One name with one meaning for
     every driver is what a common key is, and Jeff's r1 note (8) puts the
     list in the contract.
   - *Rejected: `warden` resolves the relay.* The orchestrator reads none of
     a driver's configuration (Configuration), and only the driver knows
     what it can build.
   - *Rejected: a reserved entry `self-built`, and an implicit, named
     fallback to building from the binary when no listed shape is in the
     release* (this design before review r3). Review r3, Jeff: explicit
     binary entries, no implicit fallback. The reserved name said nothing
     of which binary, and a fallback the operator did not list is a guess
     GLOBAL-10 rules out; listing the binary entry last says the same thing
     explicitly.
   - *Rejected: a configurable fallback* (a key that says what to try when
     no entry is available). Out of scope; it may be future work.
   - *Rejected: trying the next entry when a check or a recipe fails.* A
     failed check the operator asked for is the operator's to see, not a
     preference to route around (GLOBAL-11).
   - *Rejected: `native` resolved against the orchestrator's machine.* A
     cloud driver's relay runs elsewhere; the driver knows where its relay
     runs, and names a concrete architecture when it is not its own host.

9. **The source and the check are two more common keys of the driver
   contract.** Jeff's r2 note (4): sources are configurable and pluggable.
   - `relay_source` (a string): the source of Decision 4, point 1: an
     `https` URL or a local path of a directory holding
     `relay-release.json`, of a manifest file, or of a single binary. Unset,
     the driver's default source, stated in the key's `usage`; set, used
     exclusively (GLOBAL-10). A value the driver cannot read is an error
     that names where it was set, and no other source is tried.
   - `relay_verify` (a string): the check of Decision 4, point 3: `none`,
     `manifest` or `sha256:<64 lowercase hex digits>`. Unset, `none`
     (GLOBAL-12), and the key's `usage` says so. A driver refuses another
     value with a `fixable` error, and MAY accept its own further checks,
     named in its `usage`.
   - A driver's own key that names a relay (the container driver's
     `relay_image`, a path a driver takes) stays the driver's; how each
     driver reconciles it with `relay_source` is its M6 item's, and this
     item changes none.
   - **A change of source uses nothing an earlier source gave** (Jeff,
     review r3). An environment a driver built or cached from one source (an
     initramfs, an image, a fetched binary) is reused only while
     `relay_source` and what it gives are unchanged; the driver tells them
     apart by the source's value and the digest of its manifest or single
     binary, a cache key, not a check (GLOBAL-12). After a change of source
     the driver builds from, or fetches, the new source; it never uses what
     an earlier source gave, and never falls back to it when the new source
     fails: that failure is the build's error. In particular, an
     environment built from the default release is not used once the
     operator names another source. A fallback between sources, as a
     configurable feature, is future work and out of scope (Decision 9's
     rejected source list).
   Pluggable is the kit's: the resolver takes a source through an
   interface (Decision 13), so a driver or an integrator adds a kind of
   source without a change to the contract (b15).
   - *Rejected: each driver's own source and check keys.* Every driver
     would spell "check the manifest" its own way, and an operator moving
     between drivers would have to learn each.
   - *Rejected: no keys until M6.* The keys are the contract's half of
     Decision 4, and the driver suite can check their refusals now; the
     second design added `relay_shapes` here on the same reasoning.
   - *Rejected: a list of sources tried in order.* A fallback between
     sources is a merge GLOBAL-10 rules out; an operator who wants a mirror
     names it.

10. **Recipes live with the drivers, or in the kit where they are shared;
    seam 8 does not specify them.** A *recipe* is the driver's code that
    builds a relay environment around the binary the source gives, for a
    binary entry (Decision 8), and starts it: today's `tools/relay-vm` initramfs with the relay appended,
    Hyper-V's boot disk, the container driver's image built from the binary,
    vz's host process. A recipe meets Decision 6, starts the binary on
    Decision 5's interface, and gives it its pre-claim values under
    RELAY-08 and BOOT-06. A recipe two drivers would share (a Linux VM's
    initramfs, an image from the binary) belongs in the kit. No recipe is
    written or moved in this item; each driver's M6 item writes or adopts
    its own (Jeff's r1 note (4)).

11. **The ledger may carry what the driver knows of its relay, as unsigned,
    optional metadata, and needs none of it.** The `environment` metadata
    schema (seam 4, `specs/metadata-environment/v1.md`) gains an optional
    member `relay`, every field of it optional: `version` (as the source's
    manifest states it), `path` (the entry used: a shape's name, or
    a binary entry with its architecture as given, `binary:linux/native`),
    `recipe` (for a binary entry, `<driver>/<recipe>`), `source`
    (the configured source as the operator gave it, or the key that named a
    relay), and `manifest_sha256` (the digest of the manifest the driver
    read, as information, whether or not anything was checked). A driver
    MAY put it in `claim_values.environment.metadata`, which the relay
    writes into the environment record unchanged (CLAIM-28); no claim field
    and no relay code changes. Record metadata is never part of the
    signature input (`specs/build-ledger/v1.md`, Metadata), so the member is
    unsigned by construction; the schema's document says that it is
    driver-attested, that a reader MUST NOT need it to read or verify a
    ledger, and that it says nothing of whether a relay is trustworthy. It
    has no member that names a producer or an official build. The driver
    contract requires nothing of it. This revisits the first design's a6
    and the second's Decision 10 (b7).
    - *Rejected: the member required of a driver that runs a release of
      seam 8* (the second design). Review r2, note (1): at most optional.
    - *Rejected: a claim field the relay records, or a signed payload.*
      Review r2, note (1), and GLOBAL-12: the system itself in signed
      ledger content.
    - *Rejected: nothing in seam 4.* Each driver would then put its own
      keys in the free part of the metadata, and the same fact would read
      differently per driver; one optional member costs a reader nothing.

12. **Program order: M6 builds around the binary first, and shapes are
    adopted driver by driver later.** Each driver's M6 item makes the Rust
    relay's release its default source and builds its environment around
    the binary with its own or the kit's recipe; its default preference
    list is its binary entry, which the item names (`["binary:linux/native"]`
    for the VM and container drivers), and its default check `none`. A
    shape becomes a choice once its document is released and the relay
    outputs it, and a driver adopts it in an item of its own, adding it to
    its compatible entries and, if it is the better default, to its default
    list, before its binary entry or in its place. The relay's M2 and M3 still build and
    validate the appliance, the OCI image and the unikernel against the
    suites; they are shapes only once each is specified (Jeff's r1 note
    (7); **Amendments to the umbrella design**).

13. **The kit gets the shape vocabulary, the source interface, the resolver
    and the keys' checks; reading and fetching a release and the recipes
    come with the first adoption.** In `driver/relaysource`:
    - K1's four forms become the binary plus an extensible set of shapes:
      `RelayForm` becomes `Shape`, an open string `<name>/v<N>`, beside a
      binary-entry type, `BinaryEntry` (its `OS` and `Arch`, `native`
      resolved by the driver to its relay's host architecture), parsed from
      and printed as `binary:<os>/<arch>`; `Relay.Form` becomes
      `Relay.Shape`; the four
      roles keep only `binary` as the core's, the others becoming the
      provisional roles of the container driver's and the VM drivers'
      existing relays.
    - `RelayFile.SHA256`, "the published hash the file must have", becomes
      `RelayFile.Want`, the digest a *configured* check expects, set only
      when `relay_verify` asks for one; a digest a source states is carried
      as information in the description and never fills it. `Relay.Verify`
      keeps its shape and checks only `Want`; its message no longer says
      "the published" file but names the configuration that asked for the
      check ("the relay's binary <path> (from <source>) has SHA-256 <x>, not
      the <y> that relay_verify = manifest in <file> expects"). A test holds
      that a release whose manifest states digests, with no check
      configured, is used without hashing anything.
    - A `Check` type parsed from `relay_verify` (`none`, `manifest`,
      `sha256:`), and a resolver that takes the preference list, the
      compatible entries, the check and what a source's release carries for
      a platform (an interface, `Release`), and returns the entry used, or
      the `fixable` error naming the list, where it was set and the source
      when none is available; it returns no fallback reason, since there is
      no fallback.
    In `driver/drivercmd`, `Capabilities` gains `RelayShapes`, and the
    common keys `relay_shapes`, `relay_source` and `relay_verify` are checked
    at the points DRV-C7 gives. The container driver's Go relay image is
    named by a provisional shape local to it, `go-relay-oci` (a known
    divergence, not a shape of seam 8). Reading a manifest and fetching a
    release from a source, and the shared recipes, are the first M6
    adoption's: until a release of seam 8 exists there is nothing to read
    (b9).

14. **The Go relay is a known divergence.** Its releases publish no
    manifest; its binary detects its mode and defaults `--fd`, `--subnet`
    and its claim address; its VM init takes `warden.net=dhcp` when the word
    is absent. The specification lists each under Known divergences, and
    nothing of the Go relay changes: M6 retires it (b11). Its moving default
    image tag is not a divergence: version 1 requires no pin.

15. **This repository adopts seam 8 later, by a reconciliation item.**
    Pinning it (`tools/conformance/relay-release-forms/go.mod`), adding it to
    GLOBAL-08's list of versioned seams and tier 1's `seams` (with
    `driver/relaysource/` as its code), its row in the book's seams page, and
    the manifest reader of Decision 13 are `adopt relay-release-forms at
    <version>` (LOOP-07), which FLOW-20 lets the loop file once a
    pre-release is tagged. Pinning a specification's version for the
    conformance suite is this repository's choice of the interface it
    tests, not a trust anchor of any component. The driver contract and the
    environment metadata, which live here, change in this item (b12).

16. **Seam 8's first pre-release waits for the specs repository's
    workflows to know its directory.** The `release` and `implementations`
    workflows name the six directories in their own text, on the specs
    repository's `main` as on its program trunk, and changing them is CI and
    release configuration, which is Jeff's. This item's pull request there
    does not touch `.github/`; it merges into the specs program trunk, and
    `relay-release-forms/v0.1.0-dev.1` is tagged once the workflows know the
    directory (b14).

## Questions

### Blocking

None. Every question that is component design or privileged work is
flagged below and answered in the design review this design requires
(FLOW-19, FLOW-20).

### Assumed

Each says what this design proceeds with, the options weighed and the
recommendation. The first design's a1 to a12 were withdrawn in review r1;
the second design's b2, b3 and b4 are settled by review r2 (below); b1, b5
to b13 are reworked and b15 is new, as review r2 asked. Review r3
answered them all: b6 with Jeff's own answer (explicit binary entries, no
implicit fallback), the others (a) as recommended. Return r4 (f4-review's
finding 2) adds b16, flagged, which reopens b2 for one case; the others
stand as approved at `33956eb`.

- **b1. No trust root; sources and checks are the operator's; nothing
  checked by default.** Proceeding with Decisions 3 and 4: the manifest is
  descriptive, its digests information; a launcher takes its release from a
  source the operator configures, requires no producer's release, manifest,
  digest, key or signature, checks nothing unless configured, and offers
  the named checks `none` (default), `manifest` and `sha256:<hex>`; a
  configured check that fails is an error, never a reason to try anything
  else. Options: (a)
  as stated; (b) as (a), without named checks, each launcher its own; (c)
  as (a), with `manifest` the default check; (d) the second design's pinned
  manifest hash. Recommended: (a): Jeff's r2 notes (2) to (4) and GLOBAL-12
  made precise, and the named checks give `relay_verify` one meaning for
  every driver; (c) and (d) are what GLOBAL-12's last two bullets forbid.
  **Flagged:** component design, the security posture of the component
  that signs the ledger, and a new contract. Answered (a) at design review
  r3.
- **b5. Shapes: names and where each is specified.** Proceeding with
  Decision 7: `<name>/v<N>`, each in its own directory
  (`relay-shape-<name>`) with its own tag, saying its roles, start, claim
  mode and how it meets Decision 6, and adding no trust root or check of
  its own; none in version 1. Options: (a) as stated; (b) unversioned names;
  (c) each shape a section added to the core in a minor release; (d) as
  (a), a shape's document free to require its own verification.
  Recommended: (a): a shape is released when the relay can output it (r1
  note (2)) and changes on its own; (d) is a producer's check GLOBAL-12
  leaves to the operator. **Flagged:** component design, how the seam
  grows. Answered (a) at design review r3.
- **b6. The driver contract: compatible entries and the preference list.**
  Asked with: `capabilities.relay_shapes`, the common key `relay_shapes`
  with the reserved `self-built`, refused unless a subset of the compatible
  shapes with no repeat and nothing after `self-built`; the first listed
  shape the configured source's release carries, else a named, reported
  fallback to building from the binary; a configured check that fails is an
  error; the default each driver's, `[]` at M6. Options: (a) as stated; (b)
  as (a), with the fallback only when the key is unset or lists
  `self-built`; (c) a key of each driver's own; (d) `warden` resolves the
  relay. Recommended: (a). **Flagged:** component design, a change to the
  driver contract. **Answered at design review r3, Jeff's own answer:**
  explicit binary entries and no implicit fallback (Decision 8). The list
  names, besides shapes, binary entries `binary:<os>/<arch>` (Go's
  operating system names; `amd64`, `arm64`, or `native`, the architecture
  of the machine whose CPU executes the relay binary, the guest's as the
  driver will create it, which the driver resolves; a driver whose relay
  does not run on its own host declares no `native` entry, and an
  operator's `native` entry for it is refused as any undeclared entry),
  reserved names of the core,
  not versioned shapes; a binary entry means the driver builds its relay's
  environment around that binary with its recipe, and is available when the
  release carries that binary. `capabilities.relay_shapes` lists the shapes
  and the binary entries the driver can run or build around. Entries are
  tried in order; the first available in the release from the configured
  source is used; when none is, the build fails with a `fixable` error
  naming the list, where it was set and the source (GLOBAL-10); "this shape,
  else the binary" is the binary entry listed last. A failed configured
  check or recipe is an error, never a reason to try the next entry. A
  driver refuses an entry that is not literally one of its compatible
  entries (`native` and a concrete architecture never match each other),
  and a repeat. Unset, the list is the driver's stated
  default, its binary entry at M6 (`["binary:linux/native"]` for the VM and
  container drivers). The ledger's `path` records the entry used; the kit
  gains a binary-entry type, `BinaryEntry` (Decision 13), and the resolver returns the
  entry used with no fallback reason. A configurable fallback may be future
  work. It departs from K1's a3 ("K1 adds no relay key") on Jeff's newer
  direction.
- **b7. What the ledger may say of the relay.** Proceeding with Decision
  11: an optional `relay` member of the `environment` metadata, every field
  optional (version, path, recipe, source, the manifest's digest as
  information), unsigned by construction, driver-attested, never needed by
  a reader, required of no driver, with nothing that names a producer or an
  official build. Options: (a) as stated; (b) nothing in seam 4, each
  driver free to put its own keys in the metadata; (c) as (a), without
  `manifest_sha256` and `source`. Recommended: (a): r2 note (1) allows "at
  most unsigned, optional metadata", and one member read the same for
  every driver costs a reader nothing; (c) is the smaller record if Jeff
  prefers it. **Flagged:** component design, a change to seam 4's content.
  Answered (a) at design review r3; `path` records the entry used, a shape
  or a binary entry (b6's answer).
- **b8. The umbrella's amendments.** Proceeding with the wording under
  **Amendments to the umbrella design**: seam 8's row (a descriptive
  manifest, digests as information, sources and checks the operator's), the
  Cross-driver column and its sentence, the M6 row (the release a driver's
  default source, not a pin), Defaults and overrides, the "Later" sentence
  and the RELAY-04 row. Options: (a) as proposed; (b) also amend Decision
  11 to name the native binary as the source distribution and the unikernel
  as a shape; (c) amend nothing and let this design stand beside the
  umbrella. Recommended: (a): Decision 11 still holds read as shapes, and
  (c) leaves the umbrella's seam 8 row saying "with a published hash", which
  its own subsection now reads as information only. **Flagged:** component
  design, the program's design. Answered (a) at design review r3, with the
  Defaults and overrides row worded for b6's answer.
- **b9. The kit's scope in this item.** Proceeding with Decision 13: the
  shape vocabulary, `RelayFile.Want` in place of the published hash, the
  `Check` type, the source interface, the resolver and the keys' checks
  here; reading and fetching a release and the recipes with the first
  adoption. Options: (a) as stated; (b) the manifest reader and fetching
  here as well; (c) no kit change until M6, `Relay.Verify` as it is.
  Recommended: (a): r1's note (8) names `driver/relaysource`, (b) implements
  a seam this repository has not pinned (LOOP-07), and (c) leaves the kit
  saying "the published" hash, which `reference-implementation` left to this
  redo. Strategy: the order of work inside the program. Answered (a) at
  design review r3 (b9 to b13 as a batch).
- **b10. Names and how a relay states its version.** Proceeding with:
  directory `relay-release-forms`, prefix `FORM`, manifest
  `relay-release.json`; the version in the manifest only, free text.
  Options: (a) as stated; (b) rename the directory `relay-release`, now that
  "forms" are a binary and shapes; (c) each file also states its version
  (`prebuilt-artifacts` Decision 4). Recommended: (a): the seam's name in
  the umbrella and the queue, and a kernel or image cannot carry a version
  line. Strategy. Answered (a) at design review r3.
- **b11. The Go relay as a known divergence** (Decision 14): no manifest, a
  detected mode and flag defaults, `warden.net=dhcp`; its `:latest` tag no
  longer listed. Options: (a) as stated; (b) its release publishes a
  manifest now (release configuration, Jeff's). Recommended: (a): M6
  retires it. Strategy. Answered (a) at design review r3.
- **b12. Adoption of seam 8 here by a reconciliation item** (Decision 15),
  while the driver contract and the environment metadata change in this
  item. Options: (a) as stated; (b) this item also pins seam 8 and amends
  GLOBAL-08 and tier 1's `seams`. Recommended: (a): (b) pins a
  specification before any release of it, and adds a rule change. Strategy:
  the order LOOP-07 gives. Answered (a) at design review r3.
- **b13. What the suites check.** Proceeding with: seam 8's suite checks a
  release against the specification (the manifest against its schema; each
  file present with the size and digest its own manifest states, the
  release's consistency with itself; the platforms it carries, each with its file (none required); and, for the
  binary built for the harness's host, a start in host mode on Decision 5's
  interface in the Linux sandbox with the `exec` launcher, serving its
  claim endpoint and refusing a request without its token, and refusing to
  start without a required argument). It is a conformance suite an operator
  runs against any release, their own build included, not a check a
  launcher makes. Decision 6 and the launcher requirements of Decision 4
  are listed as not machine-checked. The driver suite checks `relay_shapes`
  in `describe` and the three keys' refusals in a probe, against the fake;
  the resolution, the error when no listed entry is available, that
  nothing is checked with
  `relay_verify` unset, and the metadata are not machine-checked, since the
  suite sees no relay. Options: (a) as stated; (b) static release checks
  only; (c) a recipe case. Recommended: (a). Strategy. Answered (a) at
  design review r3.
- **b14. The specs workflows' directory list** (Decision 16). Options: (a)
  Jeff changes the specs repository's `release` and `implementations`
  workflows to read the list from the `Makefile`'s `SPECS`, so that no later
  specification needs the change; (b) this item's specs pull request changes
  them and goes to the specs repository's `main` by his merge; (c) he adds the
  directory by hand. Recommended: (a). **Flagged:** privileged work (CI
  and release configuration), Jeff's. Answered (a) at design review r3.
- **b15. The source and the check as common keys.** Proceeding with
  Decision 9: `relay_source` (an `https` URL or a local path of a release
  directory, a manifest or one binary; unset, the driver's stated default,
  used as any other source) and `relay_verify` (`none` by default,
  `manifest`, `sha256:<hex>`, and a driver's own further checks), each used
  exclusively, a value the driver cannot use an error with no other source
  tried; sources pluggable through the kit's interface; a driver's own
  relay key reconciled in its M6 item. Options: (a) as stated; (b) each
  driver's own keys, at its M6 item; (c) as (a), `relay_source` a list
  tried in order. Recommended: (a): r2 note (4) has sources configurable and
  pluggable, and one meaning per key across drivers is what made
  `relay_shapes` common; (c) is a fallback between sources GLOBAL-10 rules
  out. **Flagged:** component design, a change to the driver contract and
  the posture of M6's launchers. Answered (a) at design review r3.
- **b16. A host-mode binary claimed without a `build_link`** (return r4,
  f4-review finding 2, RELAY-08, GLOBAL-11). The finding: FORM-28 and
  FORM-29 give a host-mode binary no segment and forbid defaults, while
  `relay-claim` CLAIM-39 has a host-mode relay claimed without a
  `build_link` build its link "on a segment fixed when it was started", so
  a conforming binary has no lawful answer to that claim. Proceeding with
  (b), as Decision 5's r4 paragraph states it. Options:
  - (a) a required `--segment=<prefix>,<relay>,<guest>` in host mode, with
    no default, checked by CLAIM-29's rules, and refused under FORM-29 when
    missing or malformed; `relay-claim` unchanged;
  - (b) CLAIM-39 amended: a host-mode relay started with a segment builds
    on it as now (the Go relay's `-subnet`), and one started without a
    segment refuses a claim without a `build_link` with `400` and a body
    that starts `claim refused: `, as CLAIM-38 does for a vm-mode relay
    whose build interface has no address. A seam 8 binary is started
    without one (FORM-28), so it refuses; a new launcher requirement of
    seam 8 says a launcher that starts a binary in host mode claims it with
    a `build_link`. The `relay-claim` suite runs its fixed-segment case
    against a target that states its segment, and a new refusal case
    against one that states none;
  - (c) CLAIM-39's fixed-segment clause listed as the Go relay's
    divergence in seam 8, with a `relay-claim` follow-up filed to land
    before `relay-release-forms/v0.1.0-dev.1`;
  - (d) CLAIM-39 amended so that every host-mode relay refuses a claim
    without a `build_link`, the Go relay's `-subnet` fallback becoming its
    divergence from seam 1.

  Recommended: (b).
  - RELAY-08 allows before the claim only what the relay needs in order to
    receive a claim at all. A host-mode relay receives its claim on
    `--claim-addr`, an address of the host, and builds its build link's
    stack only when it is claimed (CLAIM-39, CLAIM-44), so a segment is not
    a pre-claim value. It is the build link, a claim field, and (a) would
    put it on the boot channel standing in for an absent claim field, which
    RELAY-08's second bullet forbids. Every warden build would also carry
    the setting on both channels.
  - No claimant relies on the fixed segment. vz, the one driver that starts
    its relay in host mode (`driver/vz/driver.go:317`), always claims with
    a `build_link` (`driver.go:235`, `req.Link().Claim()`; `Link()` is never
    nil, `driver/driver.go:95`), and says it "takes the build link from the
    claim, not --subnet" (`driver.go:314-315`). Only the `relay-claim`
    suite's `hostNoLink` case uses the fixed segment, and it assumes the Go
    relay's default (`relay-claim/cases/modes.go:336-350`,
    `conformance/relay/guest.go:61-67`).
  - `relay-claim` is at `v0.1.0`, so its document is edited in place
    (Versioning). The change only relaxes what a relay must do: the Go
    relay, which always has a segment, conforms unchanged, and no pin in
    this repository moves for it. The refusal is CLAIM-38's, so a claimant
    gets the same answer from both modes, and CLAIM-48 keeps the relay
    claimable.
  - (c) ships seam 8's first pre-release describing a binary that cannot
    meet a requirement of the seam it implements, and a known divergence
    records a difference from a rule, not a contradiction between two
    specifications. (d) makes the Go relay diverge from seam 1 and no
    claimant gains.

  **Flagged:** component design. It changes seam 1 (`relay-claim` CLAIM-39
  and its suite), which the program's design does not name for this item,
  and it reopens b2 (Decision 5), settled at review r2 (FLOW-19, FLOW-20).

### Settled, not asked

- **b2, the binary's launch interface (Decision 5); b3, what the relay
  requires of any environment (Decision 6); b4, the platforms and files of
  the binary (Decision 2):** settled by review r2, note (5) ("b2 to b4 ...
  stand as interface standards unless the redo finds they assume (1) to
  (4)"), not asked. The redo finds none of them assumes a trust root, a
  producer or a check: each is the release's or the relay's interface,
  met the same way by an operator's own build. Their wording is the second
  design's, with that sentence added. Return r4 reopens b2 only for the
  host-mode claim without a `build_link` (b16). The rest of Decision 5
  stands as settled.
- Native binary as the source distribution, shapes as later versioned
  additions, a preference list, recipes with the drivers or the kit, no
  reproducibility, an environment built around the binary first-class, M6
  building around the binary first, and the driver contract changing:
  settled by review r1's notes (1) to (8), not asked. r1's "falling back to
  self-building" (note (3)) is superseded by review r3's answer to b6:
  explicit binary entries, no implicit fallback. r1's "pinned by the release
  manifest's hash" (note (1)) and "the manifest ... stands as the root"
  (note (6)) are superseded by review r2's notes (2) and (3) and GLOBAL-12,
  not asked.
- No trust root in BuildWarden's releases, the manifest descriptive,
  nothing verified by default, sources configurable and pluggable, nothing
  signed or required about the relay in the ledger: settled by review r2's
  notes (1) to (4) and GLOBAL-12, not asked. b1, b7 and b15 ask only how
  this design states them.
- Seam 8 belongs in the specs repository with a black-box suite: settled
  by umbrella Decision 3, not asked.

## Design

### What the item builds

**In `buildwarden/buildwarden-specs`**, on `feat/relay-release-forms-spec`
from the specs program trunk, merged into it by the loop (FLOW-20) before
the home's pull request (`merge_first`). That repository has not adopted the
Loop Contract (no profile, LOOP-08), so the fast gate and the
reference-document checks do not run there (FLOW-03); its CI (`make check`)
does, and the conventions in its `README.md` are the invariants the change
keeps (LOOP-04, LOOP-08). It has no area map, so FLOW-05 treats it as one
exclusive area. `relay-conformance-timeout` also changes its harness, against
its `main`; whichever merges second takes the next harness version.

- `relay-release-forms/`: `v1.md`; `v1.manifest.schema.json` with an example
  manifest the document's examples are checked against;
  `not-machine-checked.txt`; `CHANGELOG.md` (`## v0.1.0`); the directory's
  package (`doc.go`, `spec.go`, `spec_test.go`, embedding the document as the
  other six do); `cases/`; `cmd/bw-conformance-relay-release-forms/`; `go.mod`.
- `conformance/`: the `release` role in the target format (a `[release]`
  table naming the release's source, a path or an `https` URL), a release
  model, and in-process fixture releases, one that conforms and one per
  fault the cases look for; the harness's next minor version. The target
  names no producer and the harness holds no digest of anyone's release.
  Return r4 (b16): a host-mode relay target states the segment its relay
  was started with, if any, and the harness's relay stand-in has no
  default segment.
- `relay-claim/` (return r4, b16): CLAIM-39 amended in `v1.md`, its suite's
  fixed-segment case applied only to a target that states its segment, a
  new case for the refusal, and `CHANGELOG.md`'s `## v0.2.0`.
- `Makefile`'s `SPECS`, `go.work`'s `use` list, and `README.md`'s index row
  (seam 8, `relay-release-forms`, `FORM`, not yet released), the `release`
  role, and the Implementations table (none yet).

**In `buildwarden/buildwarden`**, on this branch, after the specs merge:

- `specs/driver-contract/v1.md` and `v1.schema.json` (Decisions 8 and 9):
  the capability, the three common keys, the new requirements, the "What a
  driver needs besides this contract" row for seam 8 pointing at the new
  document, and the not-machine-checked rows;
  `cmd/warden/driver-contract-v1.schema.json`, the copy `cmd/warden` embeds
  and its test compares.
- `specs/metadata-environment/v1.md` and `v1.schema.json` (Decision 11):
  the optional `relay` member and its paragraph (unsigned, driver-attested,
  never needed by a reader); tier 1's `schema-doc` check holds the pair
  together (RELAY-05). The `$id` does not change.
- `conformance/driver/`: the three common keys in its list, cases for the
  capability and the keys' refusals, and the fake driver declaring two
  compatible entries (a shape and a binary entry) and reading the keys.
- `driver/relaysource/` and `driver/drivercmd/` (Decision 13), and
  `driver/container/container.go` and `relay_source_test.go` for the
  renamed identifiers; no behaviour of the container driver changes.
- `docs/book/src/guide/configuration.md`: the three common keys in the
  `[driver]` example and the sentence that lists the common keys, with
  `relay_verify`'s default `none` stated (UX-01). No driver reads them yet,
  which the page says.
- `docs/design/componentization.md`: the amendments below, and a dated
  entry in its **Amendments** section, once the review approves them.

No area is needed that the map lacks, and no link. `cli` is reached only by
the embedded schema copy.

### Seam 8's document, section by section

The sections are the specs repository's, in its order.

- **Scope and roles.** The release and the launcher. Outside it: what the
  relay does once claimed (`relay-claim`, `relay-guest-api`, the collector
  documents); each shape (its own document); recipes (the drivers'); the
  build link's isolation (seam 7); whether a relay is trustworthy, which is
  the operator's system's (`build-ledger`, What the record proves); a claim
  transport other than TCP (S4).
- **Transport.** A release is a set of files at one base location with
  `relay-release.json` among them; names in the manifest are relative to
  it. Nothing binds a release to GitHub, to one host or to one producer.
- **Messages and fields.** The manifest, member by member (Decision 3);
  the binaries, platforms and roles (Decision 2); the shape entry's common
  members and the naming of shapes (Decision 7); the binary entries,
  `binary:<os>/<arch>` (Go's operating system names; the architecture
  `amd64`, `arm64` or the special `native`, which the driver resolves to
  the architecture of the machine that executes its relay), as reserved
  names of the core that no shape takes, and when a release makes one available
  (Decision 8); sources and the named
  checks (Decision 4); the launch interface (Decision 5); the environment
  requirements (Decision 6).
- **Ordering.** A launcher reads the manifest from its configured source,
  runs the check the operator configured, if any, on it and on each file it
  uses, then builds or starts the environment, then starts the binary with
  its values; the release accepts the claim (`relay-claim`).
- **Errors.** A launcher refuses a manifest it cannot read or whose
  `manifest_version` it does not know, a platform the release lacks, and,
  only when the operator configured a check, a manifest or file that does
  not match it, each naming the file, the source and the configuration. The
  binary refuses a missing or malformed argument or token, and an unseeded
  random source.
- **Limits.** The manifest's size, names' lengths, digests as 64 lowercase
  hexadecimal digits.
- **Versioning.** `manifest_version` 1; while releases are `v0.x.y` the
  document may change incompatibly; a new member, role, platform or named
  check is additive; a launcher ignores a member, role or shape it does not
  use.
- **Conformance.** Which requirements a release meets, which a launcher
  meets, and what a shape's document must state.
- **Known divergences.** The Go relay's (Decision 14).

### The driver contract's change

In `specs/driver-contract/v1.md`, numbered by Plan after `DRV-70` and
`DRV-C12`:

- In `describe`'s table: `capabilities.relay_shapes`, the compatible
  entries. A requirement: each entry matches `<name>/v<N>` or is a binary
  entry `binary:<os>/<arch>` (Go's operating system names; `amd64`,
  `arm64` or `native`), and none repeats; a driver whose relay does not
  run on its own host declares no `native` entry.
- In **The common keys of version 1**: `relay_shapes` (an array of strings,
  the preference list, Decision 8), `relay_source` and `relay_verify`
  (strings, Decision 9). Adding a common key is a change the **Versions**
  section lets version 1 make while it is unstable.
- Configuration requirements: a driver refuses a `relay_shapes` entry that
  is not literally one of its compatible entries (`native` and a concrete
  architecture never match each other), and a repeat; a `relay_verify` value that is none of the named
  checks nor one its `usage` names; each with a `fixable` error naming the
  file and the key, at the points DRV-C7 gives.
- Build requirements: a driver that runs a release of seam 8 lists the
  three keys, takes its release from `relay_source` or its stated default,
  checks only what `relay_verify` asks, resolves as Decision 8 says (the
  entries in order, the first available used, `native` resolved to the
  architecture of the machine whose CPU executes its relay, the guest's as
  it will create it), tries no entry after a configured check or a
  recipe fails, and, when no entry is available, fails the build with a
  `fixable` error naming the list, where it was set and the source, with no
  implicit fallback. It MAY supply the `relay` metadata of Decision 11.
- In "What a driver needs besides this contract": seam 8's row names
  `relay-release-forms` for the binary, the release and the environment,
  and the shapes' documents for each shape.

The schema gains the capability and nothing else: the keys are common keys'
entries in `describe.keys`, which the schema already describes.

### The umbrella test, read by Design

Design judged the points before choosing the review (FLOW-20; the
independent session judges them again):

- U1 fails. Seam 8 is in the umbrella's seam table and this is the item Jeff
  filed for it (`driver-contract` a11), but the design moves building a
  relay's environment from the relay's releases (the umbrella's "appliance
  image", Track R's M2 and M3 deliverables as release forms) to the
  drivers' recipes, a component's ownership, and it changes seam 9 and seam
  4 besides, on Jeff's r1 and r2 direction.
- U2 fails: b1, b5 to b8, b15 and b16 (r4) are component design and b14
  privileged work, flagged. b9 to b13 are strategy, assumed. b16 changes
  seam 1, which the program's design does not name for this item.
- U3 holds: `rule_changes` is empty, and the areas (`designs`, `specs`,
  `conformance`, `driver-core`, `driver/container`, `cli`, `book`) reach no
  rule or machinery path of the profile (`docs/development/`,
  `tools/tier1/`, `tools/workflow/`, `.claude/`).
- U4 holds: `security_boundary: none`; no code on a boundary changes
  behaviour (Security note).
- U5 holds: the breaks are the Go API of `driver/relaysource` (`RelayForm`,
  `Relay.Form`, `RelayFile.SHA256`) and additions to the driver contract,
  both of which FLOW-20's Interfaces bullet allows; no CLI flag or config
  key is removed, and the ledger's wire format and every `$id` are
  unchanged.
- U6 holds. No BuildWarden release, manifest, digest, key or verification
  is a requirement or a built-in anchor anywhere: the manifest is
  descriptive and names no producer (Decision 3); a launcher requires no
  producer's artifact and checks nothing unless configured, `none` the
  default (Decision 4, Decision 9's `relay_verify`); the kit's check
  expects only a configured digest and its message no longer says "the
  published" file (Decision 13); a shape adds no check (Decision 7); no
  launcher pins a manifest, and M6 makes the release a default *source*,
  which GLOBAL-12 allows ("A release may be the default source; it is not a
  preferred one"), used as any other (Decisions 9 and 12); the conformance
  pin of Decision 15 is a test's choice of interface version, in no
  component. Nothing of the system is signed: the `relay` member is record
  metadata, outside the signature input, every field optional, required of
  no driver and needed by no reader (Decision 11). No wording ranks an
  official build above a rebuilt one (Decisions 2, 3, 6, 7, Security note).
- U7: `repos` match intake's; intake recorded no areas, so the session
  checks the seven above against the map.

So `design_review: required`.

## Amendments to the umbrella design

[`componentization`](componentization.md) is archived, and its decisions are
Jeff's. Reviews r1 and r2 change these sentences; each is made in this
item's pull request once the review approves it (b8), with an entry in its
**Amendments** section in the form of `driver-contract`'s: "**<date>, by
`relay-release-forms-spec`**, approved in its design review. Seam 8's row,
the M6 row, the Cross-driver table's relay column, and the sentences that
follow from them were reworded. The wording each had is in
[`relay-release-forms-spec`](relay-release-forms-spec.md), under
**Amendments to the umbrella design**." Line numbers are the umbrella's on
the program trunk at `75306b5`. The subsection **BuildWarden is a reference
implementation** is not touched: these amendments bring the rows into line
with it.

| Where | Current | Proposed |
|---|---|---|
| Seam 8 (308) | "Relay release forms \| Relay releases and drivers \| No \| New: each form (host-mode binary per platform, unikernel image, appliance image, OCI image) with a published hash, and the devices a relay VM needs. The list is open-ended." | "Relay release forms \| Relay releases and drivers \| No \| New: a descriptive release manifest (files, platforms, roles, and digests as information); the native binary per platform, always released, with its launch interface; and what the relay requires of any environment. Prebuilt shapes (an OCI image, VM images, a unikernel) are each a versioned addition once the relay's release outputs them; a driver may instead build the relay's environment around the relay binary, a binary entry the operator lists like a shape. Where a driver's relay comes from and what is checked are the operator's configuration, nothing by default. The list of shapes is open-ended." |
| M6 (352) | "Reconciliation: one "adopt relay version X" item per driver, each an item in the one queue that names that driver's repository. Then the Go relay is retired." | "Reconciliation: one "adopt relay version X" item per driver, each an item in the one queue that names that driver's repository, in which the Rust relay's release becomes the driver's default relay source (a default, not a preferred source: GLOBAL-12) and the driver builds its relay's environment from the relay binary, its binary entry. Then the Go relay is retired. Shapes are adopted driver by driver afterwards." |
| Later, not scheduled (380-381) | "more relay release forms such as cloud images (seam 8)" | "more relay shapes such as cloud images, and the drivers' adoption of each shape (seam 8)" |
| Rule table, RELAY-04 (435) | "Three-mode parity is restated for the Rust relay's release forms and its two network paths." | "Three-mode parity is restated for the Rust relay's native binary in each mode, its shapes, and its two network paths." |
| Defaults and overrides (470) | "which relay release form each driver uses and how it is overridden (K1, M6)," | "which relay shapes and binary entries each driver prefers, in order and with no implicit fallback (an environment built around a binary is an entry listed like a shape), where its relay comes from, and what is checked (nothing by default), and how each is set (seam 8's item, M6)," |
| Cross-driver table heading (482) | "Relay form expected at M6" | "Relay shape a driver may adopt after M6" |
| Below the table (490-491) | "The relay form is each driver's own decision in its M6 item; the column is what the relay's milestones are built to allow." | "At M6 every driver builds its relay's environment from the relay binary, its binary entry. Which shapes it adopts later, and in what order of preference, is each driver's own decision; the column is what the relay's milestones are built to allow." |

The Cross-driver table's cells are unchanged under the new heading. Decision
11 is not amended: its native binaries and unikernel images still hold, read
as the binary and a shape.

## Defaults and overrides

- **`relay_source` unset: the driver's default source**, stated in its
  key's `usage`. At M6 each bundled driver's is the Rust relay's release
  its M6 item names, a default, not a preferred source (GLOBAL-12); this
  item sets none, and the specification names none. Overridden by the key
  in `[driver.<name>]`, else `[driver]`, used exclusively (GLOBAL-10,
  DRV-C8); a source the driver cannot read is an error, and no other source
  is tried.
- **`relay_verify` unset: `none`.** Nothing is checked, not even the
  digests the source's own manifest states (GLOBAL-12, which settles it).
  Overridden by the key as above; `manifest` or `sha256:<hex>` turn a check
  on, and a driver's own further checks are named in its `usage`.
- **`relay_shapes` unset: the driver's default list**, stated in its key's
  `usage`. At M6 every bundled driver's is its binary entry, which its M6
  item names (`["binary:linux/native"]` for the VM and container drivers):
  the binary is in every release, so it is the one path every driver has
  (GLOBAL-09). Overridden by the key as above.
- **`native` in a binary entry: the architecture of the machine whose CPU
  executes the relay binary**, the guest's as the driver will create it,
  which the driver resolves before it tries the entries. Overridden by
  listing a concrete architecture instead (`binary:linux/amd64`) in
  `relay_shapes`, when the driver declares it: an entry is accepted only if
  it is literally one of the driver's compatible entries, and `native` and
  a concrete architecture never match each other. A driver whose relay does
  not run on its own host declares no `native` entry, and an operator's
  `native` entry for it is refused with the same `fixable` error as any
  undeclared entry, naming the entries it does declare.
- **A single-binary source: the platform its executable header states.**
  The launcher reads the header (ELF, Mach-O or PE, and the machine) and
  the release carries that binary for that platform only; nothing is
  assumed from the file's name or the operator's list. A binary entry for
  another platform is not available, so with no other entry the build
  fails as below; a header that cannot be read is a `fixable` error naming
  the file and the source. No override: an operator with a binary for
  another platform configures it as the source.
- **No implicit fallback** (GLOBAL-10). The entries are tried in the order
  given and the first available in the release from the configured source
  is used; when none is, the build fails with a `fixable` error that names
  the list, where it was set and the source (UX-04), and nothing else is
  tried. An operator who wants a shape, else the binary, lists the binary
  entry last. A driver that supplies Decision 11's metadata records the
  entry used as `path`. The reference documentation is the driver contract
  and the book's configuration page (UX-01). A configurable fallback is
  future work and out of scope.
- **Not reasons to try another entry:** a configured check that fails, a
  recipe that fails, a manifest that cannot be read, a source that cannot
  be reached: each is an error that names it and its fix (UX-04), and
  nothing else is tried.
- **`capabilities.relay_shapes` absent: no compatible entries**, so every
  entry of the key is refused, and a driver with no relay of seam 8 needs
  none. The obvious reading of a driver that declares nothing.
- **The `relay` metadata absent:** nothing is recorded of the relay, and a
  reader loses nothing it needs (Decision 11).
- **The binary's arguments have no defaults** (Decision 5); the Go relay's
  are known divergences.
- **A host-mode binary has no segment** (Decision 5, b16, r4). A claim
  without a `build_link` is refused (`relay-claim` CLAIM-39 as amended),
  and nothing stands in for it: no default segment and no pre-claim
  value. The launcher supplies the build link in the claim, as every
  host-mode claimant of the drivers does. The Go relay's `-subnet`
  fallback, which `relaycfg` names, is the Go relay's and stays lawful for
  a relay started with a segment.
- **A host-mode relay target that states no segment** (the harness, r4):
  the relay was started without one, so the `relay-claim` suite expects
  the refusal. This matches a seam 8 binary, which takes no segment. A
  target for a relay started with a segment states it; this repository's
  `tools/conformance/targets/relay-host.toml` gains the Go relay's segment,
  passed as `-subnet` in its `argv`, when its `relay-claim` pin moves to
  `v0.2.0` (Decision 15's adoption, LOOP-07). This is an assumption under
  b16's review.
- **A driver's own relay key** (the container driver's `relay_image`)
  stays the driver's, used as given; its relation to `relay_source` is the
  driver's M6 item's.
- **Fixed values:** the clock tolerance (5 minutes); nothing overrides it.
  The two Linux platforms are a SHOULD of a release meant for general use,
  not a requirement (Decision 2).
- **No reuse across sources** (Decision 9): a change of `relay_source`
  never reuses an environment built from an earlier source, and nothing
  falls back to one. No override; a configurable fallback is future work.

## Cross-driver impact

No driver's behaviour changes. The container driver's code changes only by
the kit's renamed identifiers (`RelayForm` to `Shape`, `RelayOCIImage` to
its local provisional shape, `RelayFile.SHA256` to `Want`, which it does not
set); qemu, firecracker, vz and hyperv do not use `driver/relaysource` yet
(K2). From each driver's M6 item on, it declares its compatible entries (its
binary entries, and no shape at first), honours `relay_shapes`,
`relay_source` and `relay_verify` with the defaults its binary entry
(`["binary:linux/native"]` for the VM and container drivers), its stated
source and `none`, builds its environment around the binary with its recipe (qemu and firecracker: the initramfs with the
binary; hyperv: its boot disk and seed; vz: a host process, or a VM;
container: an image from the binary), and may supply the `relay` metadata.
Shapes follow driver by driver.

## Specification changes

- **`relay-release-forms` (seam 8): new.** `relay-release-forms/v1.md` in
  `buildwarden/buildwarden-specs`, requirements `FORM-1` onward, with the
  manifest schema and suite, made in that repository's pull request from
  `feat/relay-release-forms-spec` into `program/componentization`. Its first
  release is `relay-release-forms/v0.1.0-dev.1`, once the specs workflows
  accept the directory (Decision 16). This repository pins it later
  (Decision 15). Until it lands, seam 8 is defined by `driver/relaysource`
  (the names), the five drivers' relay start code and
  `tools/relay-vm/README.md`.
- **`driver-contract` (seam 9): changed.** `specs/driver-contract/v1.md`
  and `v1.schema.json` here: `capabilities.relay_shapes`, the common keys
  `relay_shapes`, `relay_source` and `relay_verify`, and the new
  requirements `DRV-71` to `DRV-78` and `DRV-C13` to `DRV-C15` (above;
  `DRV-C15`, that each of the three keys has its type, was added by
  Implement and applies the types this section gives); the seam 8 row of
  "What a driver needs besides this contract"; the not-machine-checked
  rows. Its suite, `conformance/driver/`, gains the cases, and the
  reference fake refuses what the kit refuses (an empty `relay_verify`
  among them). `cmd/warden`'s copy of the schema follows it. The contract
  version stays 1 (Versions: version 1 may change its common keys while
  unstable).
- **`ledger-format` (seam 4): changed additively.**
  `specs/metadata-environment/v1.md` and `v1.schema.json`: the optional,
  unsigned `relay` member (Decision 11). The ledger's wire format, the
  signed environment record and every `$id` are unchanged.
- **`relay-claim` (seam 1): changed (return r4, b16).** Seam 8 refers to
  CLAIM-2 (the claim endpoint), CLAIM-5 and CLAIM-10 (the token before the
  claim) and CLAIM-28 (the environment's metadata written as given), which
  do not change. CLAIM-39 is amended in place, as `v0.x` allows
  (Versioning), and released as `relay-claim/v0.2.0`:

  > **CLAIM-39.** A host-mode relay MUST build its link (its network stack,
  > its address and the build environment's lease) on the claim's
  > `build_link`. Without one, a relay started with a segment MUST build
  > its link on that segment (for the Go relay, `-subnet`, by default
  > 10.100.0.0/30 with the relay at .1 and the build environment at .2),
  > and a relay started without one MUST refuse the claim with `400` and a
  > body that starts `claim refused: `.

  The change only relaxes what a relay must do, so every relay that met
  the old wording meets the new one, and the Go relay's implementation row
  stands. A claimant that sends no `build_link` to a host-mode relay may
  now be refused, which it can tell from the reason, as it can from
  CLAIM-38's vm-mode refusal. The suite's `hostNoLink` case applies to a
  target that states its segment and builds on that segment, not on the Go
  relay's default. A new case claims a host-mode target that states no
  segment without a `build_link`, expects the refusal, and then claims it
  with one (CLAIM-39, CLAIM-48). The harness's target format gains the
  segment, in the same unreleased version as seam 8's `release` role
  (`conformance/v0.3.0`). The Errors table's `claim refused:` row lists
  CLAIM-39 beside CLAIM-32, CLAIM-36, CLAIM-38 and CLAIM-40, since the
  amendment adds that refusal. This repository's `relay-claim` pin stays at
  `v0.1.0` until a reconciliation item moves it (LOOP-07).
- **`relay-release-forms` (seam 8), from return r4:** FORM-28 says that a
  host-mode binary has no segment and refuses a claim without a
  `build_link` (`relay-claim` CLAIM-39). A new launcher requirement,
  FORM-43, says that a launcher that starts a binary in host mode MUST
  claim it with a `build_link`; it stands after FORM-32, at the end of the
  Launch interface section, so that the binary's requirements and their
  pre-claim values read together. FORM-43 is listed in the Conformance
  section's launcher requirements and in `not-machine-checked.txt`, since
  the suite sees no launcher. The manifest examples name `relay-claim/v0.2.0`
  for a binary that runs in host mode.
- **The specs repository's harness, `conformance` (not a
  specification): `v0.3.0`.** The `release` role of the target format, the
  `release` model, `attach.Release`, the fixture releases and their binary
  (`release/fixture`, `fixturerelay`), and the host-mode target's
  `[relay.segment]` with `relay.DefaultSegment` removed (its
  `CHANGELOG.md`). On the program trunk the two suites that need it,
  `relay-release-forms` and `relay-claim`, require its pre-release
  `v0.3.0-dev.1`, which `speccheck release -program` asks of a program
  trunk; `go.work` replaces both versions with the tree.
- **`bootstrap-model`: no change.** The boot channel stays BOOT-06's; a
  recipe or a shape is the launcher that reads it. No Bootstrap comparison
  is needed (BOOT-07).

## Bootstrap comparison

Not needed: `bootstrap-model` is not among `seams`, and no BOOT rule or
driver's bootstrap changes (BOOT-07).

## Rule changes

None. RELAY-04's restatement for the Rust relay stays M6's (the umbrella's
rule table, whose wording b8 amends), RELAY-08 already covers the binary's
flags and variable as "how the relay is started", GLOBAL-12 is kept as it
stands, and adding seam 8 to GLOBAL-08's list of versioned seams is the
adoption item's (Decision 15).

## Security note

`security_boundary: none`. No code on the host-environment,
environment-relay or relay boundary changes behaviour: the specification,
the contract's additions and the kit's resolver are used by no driver before
its M6 item, and the container driver's change is a rename (its
`RelayFile.SHA256` is never set today, so `Verify` checks nothing before or
after). What the item sets is the posture M6 will have, under GLOBAL-12:
trust in a ledger is the operator's, as **What the record proves** says,
and the relay's integrity is the system's the operator runs it in. A
launcher runs what the configured source gives it and checks only what the
operator configures (Decisions 4 and 9); a configured check that fails is
never routed around (Decision 8); environments seed the relay's random
source before it makes its keys (Decision 6). An environment built around
the binary and an operator's rebuilt relay stand as any release does. The ledger carries
nothing about the relay in its signed bytes (Decision 11). Each is flagged
or settled (b1, b3 settled by r2, b6, b7, b15). For TEST-08, at M6: with
`relay_verify` unset nothing is verified; with `manifest` or `sha256:` set, a
launcher refuses a manifest or file that does not match; a binary refuses to
start without its token or a seeded random source; an entry whose configured
check fails fails the build, and no later entry is tried; and when no listed
entry is available in the release, the build fails naming the list, where it
was set and the source, rather than building around a binary the operator
did not list.

## Validation plan

- **In the specs repository:** `make check` (document checks over seven
  directories, `go vet`, `go test` with seam 8's suite against the
  in-process releases, coverage, module and tidy checks), and its CI on the
  pull request into the program trunk. The launch case runs in the Linux
  sandbox against a fixture binary built from the harness's own relay
  stand-in; no relay's release conforms yet (Decision 14). From return
  r4, `relay-claim`'s suite runs its host-mode cases against the in-process
  relay both with a stated segment (the fixed-segment case) and without
  one (the refusal of a claim without a `build_link`, CLAIM-39 as
  amended).
- **In this repository:** `make test` and `make lint`: the driver suite
  against the fake (the capability and the three keys' refusals), the kit's
  tests for the resolver (every order of shapes and binary entries,
  `native` resolved to a given architecture and never matching a concrete
  one, a single-binary source's platform taken from its header, the error naming the list,
  where it was set and the source when no entry is available, a failed
  configured check or recipe after which no later entry is tried), for
  parsing binary entries, for `Check` parsing,
  for `Relay.Verify` checking only a configured digest (a release stating
  digests, with no check configured, is used without hashing), and for the
  keys' checks; the container driver's tests unchanged in behaviour,
  `cmd/warden`'s schema copy test, and tier 1's `schema-doc` check over the
  environment metadata.
- **Tier 2:** none native. Decision 6 and the launcher requirements are
  listed, with reasons, in seam 8's `not-machine-checked.txt`; they are
  checked when a driver adopts a release (M6). Tier 2 judges the diff
  against GLOBAL-12 (its agent part).
- **Native validation:** none, blocking or tracked: no driver, host or
  platform behaviour changes.

## Implementation plan

Planned on 2026-11-30 from the design as approved at `33956eb` (review
r3, with its fold-ins at `af902b1` and `33956eb`). The branch head
`4996969` differs from `33956eb` only in the r3 entry of **Design
review**. No rule change was approved and `rule_changes` is empty, so
no task here is a rule change, and none edits `docs/development/`,
`tools/tier1/`, `tools/workflow/` or `.claude/` (FLOW-14). The design
adds no later-phase step: `native_validation` is empty.

The order is specification first (LOOP-02) and the specs repository
first (`merge_first`). Tasks 1 to 6 are in `buildwarden/buildwarden-specs`,
in the worktree of `feat/relay-release-forms-spec`. That repository has
no profile, so its gate is its own CI, `make check` (FLOW-03, LOOP-08).
Tasks 7 to 17 are here, on `feat/relay-release-forms-spec`. Each of them
leaves `make test` and `make lint` green, and `GOOS=<os> make lint` for
each platform whose build-tagged files it touches (FLOW-17). Testing
tasks name their tier (TEST-02) and follow TEST-01: pure-Go,
table-driven tests that fail on the defect they guard, with no external
dependency. Here, tier 0 is `make test` and the `driver-contract` job.
Tier 1 is the `integration` workflow, which runs on this pull request
because it reaches `driver/container/` and `cmd/`, and the `conformance`
workflow (TEST-05). No pin under `tools/conformance/` moves (Decision
15). A task that finds it must change a decision, an impact field, an
area or a rule stops and reports it for Design (FLOW-06).

**In `buildwarden/buildwarden-specs`**

1. Bring the specs feature branch up to its trunk before any change.
   `feat/relay-release-forms-spec` is at `70457f1`, an ancestor of
   `program/componentization` (`286ca6e`, which has
   `relay-conformance-timeout`'s harness `v0.2.1` from `main`). Merge
   the trunk into the branch and push it with a plain push: no force,
   and never to the trunk or `main` (FLOW-17, FLOW-20). This settles the
   design's note that whichever of the two merged second takes the next
   harness version. This item takes it: task 4's harness version comes
   after `v0.2.1`.

   Done: the branch fast-forwarded to the trunk's `286ca6e` (no merge
   commit was needed) and was pushed.
2. Write `relay-release-forms/v1.md` with every requirement numbered
   `FORM-1` onward. Use the specs repository's sections in its order, as
   **Seam 8's document, section by section** lays them out
   (LOOP-02, GLOBAL-08, TEST-05):
   - **Scope and roles**: the release and the launcher, and what is
     outside them.
   - **Transport**: no binding to GitHub, to one host or to one
     producer.
   - **Messages and fields**:
     - the manifest member by member (Decision 3): no `producer` or
       `official` member, and sizes and digests as information only;
     - the binaries, platforms and roles (Decision 2): the Linux pair a
       SHOULD of a general release, a release conforming for the
       platforms it carries, plain static files, modes per binary, and
       an open role vocabulary with `binary` the core's only role;
     - the shape entry's common members and the naming and document of
       shapes (Decision 7): no trust root or check of a shape's own, and
       none defined;
     - the binary entries `binary:<os>/<arch>` and when a release makes
       one available (Decision 8): `native` resolved by the driver,
       reserved names that no shape takes;
     - sources and the named checks `none`, `manifest` and
       `sha256:<hex>`, as launcher requirements (Decision 4): the
       single-binary source with its platform from the executable
       header, `sha256:` checked against the binary itself, `manifest`
       refused, no producer required, and a failed check never a reason
       to try anything else;
     - the launch interface (Decision 5): no defaults, and refusal on
       stderr before serving;
     - the environment requirements (Decision 6).
   - **Ordering**, **Errors**, **Limits**, **Versioning** and
     **Conformance**, as that list gives them.
   - **Known divergences**: the Go relay's (Decision 14).

   Each requirement keeps GLOBAL-12's posture: nothing ranks a producer
   or an official build. RELAY-03 is Decision 6's entropy requirement,
   and RELAY-08 and BOOT-06 bound what the launch interface takes.
   Decision 5 refers to CLAIM-2, CLAIM-5, CLAIM-10 and CLAIM-28 without
   changing `relay-claim`.

   Done at `e4fbc83`; reworked by task 18.
3. Add the directory's other documents and its package
   (TEST-05, GLOBAL-08, LOOP-02):
   - `relay-release-forms/v1.manifest.schema.json` (Decision 3), with an
     example manifest that the document's examples are checked against;
   - `not-machine-checked.txt`, which lists Decision 6's requirements and
     Decision 4's launcher requirements, each with its reason (b13);
   - `CHANGELOG.md` from `## v0.1.0`;
   - the package `doc.go`, `spec.go` and `spec_test.go`, which embed the
     document as the other six directories do, and `go.mod`;
   - `Makefile`'s `SPECS` and `go.work`'s `use` list;
   - `README.md`: the index row (seam 8, `relay-release-forms`, `FORM`,
     not yet released), the `release` role in the conventions, and no
     row in **Implementations** (the Go relay is a known divergence).

   If `speccheck docs` does not yet read a `v1.<name>.schema.json` with
   its example for a new directory, extend it under
   `conformance/internal/speccheck` with its own test. `make check-docs`
   is green over seven directories. `.github/` is not touched: b14 and
   Decision 16 leave it to Jeff (FLOW-07). Tier: the specs repository's
   CI.

   Done at `be6ea1d`; reworked by task 19.
4. Change the harness in `conformance/` (TEST-05, TEST-01, GLOBAL-12):
   - the `release` role in the target format: a `[release]` table that
     names the release's source, a path or an `https` URL, validated with
     its own refusals in `target`'s tests;
   - a release model that reads a manifest and its files;
   - in-process fixture releases: one that conforms, and one for each
     fault the cases look for (a manifest the schema refuses, a missing
     file, a wrong size, a wrong digest, a binary without its platform's
     file);
   - a fixture relay binary from the harness's own relay stand-in
     (`conformance/relay`), built to take Decision 5's arguments and
     token, for the launch cases.

   The target names no producer, and the harness holds no digest of
   anyone's release. The harness's next minor version goes at the head
   of `conformance/CHANGELOG.md` and on `go.work`'s `replace` line,
   with each specification's `go.mod` raised as `speccheck release
   -program` requires. Tests are the harness's `go test`. Tier: the
   specs repository's CI.

   Done at `702243c`; reworked by task 20.
5. Write seam 8's suite in `relay-release-forms/cases/` and
   `cmd/bw-conformance-relay-release-forms/` (TEST-05, TEST-01, b13).
   The suite has these cases:
   - the manifest is valid against its schema;
   - each file is present with the size and SHA-256 its own manifest
     states;
   - each platform the release carries has its file, and no platform is
     required;
   - for the binary built for the harness's host, a host-mode start on
     Decision 5's interface, in the Linux sandbox with the `exec`
     launcher, that serves its claim endpoint and refuses a request
     without its token;
   - refusal to start without each required argument, or with no token.

   Each case passes against the conforming fixture and fails against
   its own faulty one. The coverage check holds every `FORM-n` either
   named by a case or listed in `not-machine-checked.txt`. The suite is
   one an operator runs on any release, their own build included, and
   not a check a launcher makes. Tier: the specs repository's CI, with
   the launch cases on Linux.

   Done at `3f1d769`; unchanged by return r4 (task 21).
6. Get the specs repository green and push it (FLOW-17, FLOW-20,
   FLOW-08):
   - `make check` passes with `PROGRAM` set, as CI sets it for a pull
     request into `program/**`;
   - the branch is pushed at each green checkpoint.

   Its pull request into `program/componentization` is opened when
   Publish opens the item's pull requests (FLOW-03), and it merges
   before the home's (`merge_first`). `relay-release-forms/v0.1.0-dev.1`
   is not tagged by this item until the workflows know the directory
   (Decision 16, b14).

   Done at `3f1d769`: `PROGRAM=1 make check` green and pushed; repeated
   by task 22.

**In `buildwarden/buildwarden`**

7. Change `specs/driver-contract/v1.md` for Decisions 8 and 9, as
   **The driver contract's change** gives it, with the requirements
   numbered after `DRV-70` (from `DRV-71`) and after `DRV-C12` (from
   `DRV-C13`) (GLOBAL-08, GLOBAL-09, GLOBAL-10, GLOBAL-11, GLOBAL-12,
   UX-04, LOOP-02, TEST-05). The changes are:
   - in `describe`'s table, `capabilities.relay_shapes`, with its syntax
     and no-repeat requirement and the no-`native` rule for a driver
     whose relay is not on its host;
   - in **The common keys of version 1**, the rows `relay_shapes`,
     `relay_source` and `relay_verify`, with `relay_verify`'s default
     `none`;
   - the configuration requirements (an undeclared or repeated entry,
     `native` and a concrete architecture never matching, and a
     `relay_verify` value that is not named), each a `fixable` error
     naming the file and the key at DRV-C7's points;
   - the build requirements:
     - the release comes from `relay_source` or the stated default,
       used exclusively, and an unreadable source is an error with no
       other source tried;
     - only what `relay_verify` asks is checked;
     - resolution in order, with `native` resolved to the architecture
       of the relay's machine;
     - no next entry after a failed check or recipe;
     - when no entry is available, a `fixable` error naming the list,
       where it was set and the source, with no implicit fallback;
     - nothing reused from an earlier source after a change of source
       (Decision 9's last bullet);
     - the `relay` metadata of Decision 11 is a MAY;
   - seam 8's row in **What a driver needs besides this contract**,
     naming `relay-release-forms` in the specs repository for the
     binary, the release and the environment, and each shape's own
     document;
   - rows in **Requirements that are not machine-checked** for the build
     requirements, since the suite sees no relay.

   `v1.schema.json` gains the capability (an array of unique strings,
   each `<name>/v<N>` or `binary:<os>/<arch>`) and nothing else. It is
   copied unchanged to `cmd/warden/driver-contract-v1.schema.json` and
   `conformance/driver/v1.schema.json`, whose tests compare the copies.
   The book's `docs/book/src/specs/driver-contract/v1.md` includes the
   document and needs no edit.

   Done at `669e6fb`.
8. Add `relay_shapes`, `relay_source` and `relay_verify` to `cmd/warden`'s
   `commonKeys` in `drivercall.go`, so that `checkKeyPlace` accepts a
   driver that lists `driver.relay_shapes` and refuses
   `driver.<name>.relay_shapes` as a common key's override (Decisions
   8 and 9, DRV-38, DRV-C4). `warden` reads none of the values. This
   also needs the design's note "`cli` is reached only by the embedded
   schema copy" read as "and its list of the common keys", which is
   still in the `cli` area. Tests, tier 0: `drivercall_test.go` cases
   for the three keys accepted under `[driver]` and refused as an
   override, and the schema-copy test (TEST-01).

   Done at `c6cc65b`.
9. Add the optional `relay` member to `specs/metadata-environment/v1.md`
   and `v1.schema.json` (Decision 11, RELAY-05, GLOBAL-12, GLOBAL-08):
   - its fields are `version`, `path` (a shape's name or a binary entry
     as given), `recipe` (`<driver>/<recipe>`), `source` and
     `manifest_sha256` (64 lowercase hex), every one optional;
   - a paragraph says the member is unsigned by construction (record
     metadata is outside the signature input), driver-attested, never
     needed by a reader to read or verify a ledger, and says nothing of
     whether a relay is trustworthy;
   - no member names a producer or an official build;
   - the `$id` does not change.

   No relay code and no claim field changes (CLAIM-28). Tier 0: tier
   1's `schema-doc` check holds the pair together.

   Done at `ba89de0`.
10. Rework K1's `driver/relaysource` vocabulary (FLOW-06, Decision 13,
    GLOBAL-12):
    - `RelayForm` becomes `Shape`, an open `<name>/v<N>` string, and
      its four constants go;
    - `BinaryEntry` (`OS`, `Arch`) is parsed from and printed as
      `binary:<os>/<arch>`, with `native` resolved by the driver to its
      relay's host architecture;
    - `Relay.Form` becomes `Relay.Shape`, and `Bundled` and `Path` take
      a `Shape`;
    - the roles keep `binary` as seam 8's, and `kernel`, `initramfs`
      and `disk` are marked as the VM drivers' provisional roles;
    - `RelayFile.SHA256` becomes `Want`, set only by a configured check;
    - `Relay.Verify` checks only `Want`, with the message Decision 13
      gives (the file, its source, and the `relay_verify` setting and
      file that asked), and no "published" wording;
    - the package comment cites seam 8 and says it is not adopted here
      yet (Decision 15).

    In `driver/container/container.go` and `relay_source_test.go`,
    `relaysource.RelayOCIImage` becomes a provisional shape local to the
    driver, `go-relay-oci` (a known divergence, not a shape of seam 8).
    The container driver's behaviour does not change: it never set a
    digest (Cross-driver impact). Tests, tier 0, in
    `relaysource_test.go`, kept TEST-01:
    - `BinaryEntry` parse and print round-trips;
    - the refusals for a bad OS, architecture or form;
    - `Verify` refuses a mismatched `Want`;
    - a release whose files state digests, with no check configured, is
      used without hashing anything, with paths that would fail if read.

    Tier 1: the `integration` workflow on the pull request.

    Done at `ec8abc4`.
11. Add the kit's check, release and resolver in `driver/relaysource`
    (Decisions 4, 8, 9 and 13, GLOBAL-10, GLOBAL-11, GLOBAL-12, UX-04):
    - `Check`, parsed from `relay_verify`: `none`, `manifest`, or
      `sha256:` followed by 64 lowercase hex digits; any other value is
      refused as `fixable`;
    - `Release`, an interface for what a source's release carries for a
      platform: its shapes, its binaries by OS and architecture, the
      digests it states (information), and the digest of its manifest or
      single binary;
    - the source interface through which a driver or an integrator adds
      a kind of source;
    - a single-binary release whose platform is read from the executable
      header with `debug/elf`, `debug/macho` and `debug/pe` (format and
      machine), never from the name, and whose unreadable header is a
      `fixable` error naming the file and the source;
    - applying a `Check` to a release:
      - `none` sets no `Want`;
      - `manifest` sets each used file's `Want` from the stated digest,
        and is refused as `fixable` for a single-binary source, naming
        the source;
      - `sha256:` compares the operator's digest with the manifest's (or
        the single binary's) first, then works as `manifest`;
      - each failure names the file, the source and the configuration;
    - the resolver: it takes the preference list and where it was set,
      the compatible entries, the relay host's architecture and a
      `Release`, and returns the first available entry. When none is
      available it returns the `fixable` error naming the list, where it
      was set and the source. It has no fallback and no fallback reason.

    Reading a manifest and fetching a release are not written here
    (Decision 13). Tests, tier 0, table-driven (TEST-01):
    - every order of shapes and binary entries;
    - `native` resolved to a given architecture and never matching a
      concrete entry;
    - a single-binary source's platform from ELF, Mach-O and PE fixture
      headers, and an unreadable header;
    - the no-entry error's text;
    - a failed configured check after which no later entry is consulted
      (a `Release` fake that records calls);
    - `Check` parsing;
    - the single-binary `manifest` refusal and `sha256:` on the binary.

    Done at `ce976ef` and `f311c61`; reworked by tasks 23 and 24.
12. Change `driver/drivercmd` (Decisions 8, 9 and 13, DRV-C4, DRV-C7,
    UX-04):
    - `Capabilities` gains `RelayShapes`, reported in `describe`;
    - `describe` refuses, as it does the existing capability checks, an
      entry that matches neither `<name>/v<N>` nor a binary entry, and a
      repeat;
    - `commonKeys` gains `relay_shapes` (a string list), `relay_source`
      and `relay_verify` (strings), and `checkPlace` gives each common
      key its type instead of requiring an age;
    - the kit checks the three keys at DRV-C7's points: an entry that is
      not literally a compatible entry, or a repeat, is refused naming
      the file, the key and the compatible entries; a `relay_verify`
      value is parsed by `relaysource`'s `Check`, plus the checks the
      driver's `usage` names.

    Tests, tier 0, in `drivercmd_test.go`, kept TEST-01: `describe` with
    the capability, its refusals, each key's refusal and message, and
    `native` against a concrete entry.

    Done at `561a920`; reworked by task 23.
13. Change the driver suite in `conformance/driver/` (Decisions 8, 9 and
    13, TEST-05, LOOP-03, b13):
    - `commonKeys` in `contract.go` gains the three keys, each with its
      type, so the static checks and `unownedFile` handle them;
    - a static case checks `capabilities.relay_shapes`'s syntax and that
      no entry repeats;
    - probe cases check the three keys' refusals: an undeclared entry, a
      repeat, `binary:linux/amd64` against a declared
      `binary:linux/native`, a `relay_verify` value that is not named,
      and a `relay_source` that is not a string;
    - the fake (`conformance/driver/fake`) declares two compatible
      entries, a shape (`conformance-shape/v1`) and
      `binary:linux/native`, lists and reads the three keys, and refuses
      as the contract says.

    `TestRequirementsCovered` holds every new `DRV-n` and `DRV-C<n>`
    either named by a case or listed as not machine-checked. Tier 0:
    `make test` and the `driver-contract` job on three platforms.

    Done at `16dc0f6`; task 23 adds one refusal.
14. Update the book's configuration page and the kit's entries
    (UX-01, FLOW-15):
    - `docs/book/src/guide/configuration.md`: the three common keys in
      the `[driver]` example and in the sentence that lists the common
      keys, with `relay_verify`'s default `none` stated, `relay_shapes`'
      and `relay_source`'s defaults as each driver's own, and the fact
      that no driver reads them yet;
    - `docs/book/src/contributing/structure.md`: the `driver/relaysource/`
      lines (65 and 201), which gain the shape and binary-entry
      vocabulary, the check, the release interface and the resolver, and
      drop "its verification" as a default.

    `overview.md` owes no change. No component's flow changes, and the
    container flow's "resolve the relay image (driver/relaysource) and
    verify it" is still `Relay.Verify`, which checks nothing unless a
    check is configured. Implement confirms the line still holds after
    task 10.

    Done at `e81a433`; reworked by task 25.
15. Amend `docs/design/componentization.md` (b8, FLOW-20, GLOBAL-12). Make
    the seven rewordings of **Amendments to the umbrella design** as
    approved: seam 8's row, the M6 row, the Later sentence, the RELAY-04
    rule-table row, Defaults and overrides, the Cross-driver heading,
    and the sentence below the table. Locate each by its text, since the
    trunk's line numbers may have moved from `75306b5`. Add the dated
    **Amendments** entry in the form that section gives. The subsection
    **BuildWarden is a reference implementation** and Decision 11 are not
    touched.

    Done at `1f74f7d`.
16. Run the gates and push (FLOW-17, TEST-01, TEST-02, TEST-05):
    - `make test`, `make lint`, and `GOOS=<os> make lint` for any
      platform whose build-tagged files a task touched;
    - push `feat/relay-release-forms-spec` here at each green
      checkpoint, never `main` or the program trunk, and never with
      force;
    - tier 1 `integration` and `conformance` stay green on the pull
      request.

    Once the specs pull request has merged, Publish points task 7's
    seam 8 link at the document on the specs program trunk if it was
    written against the feature branch.

    Done at `1f74f7d`: gates green (f4-review report) and pushed; repeated
    by task 26.
17. At Publish: write the design's **Consolidation** and **Archive
    summary** and archive the design (FLOW-10, FLOW-12, FLOW-15). Once
    `relay-release-forms/v0.1.0-dev.1` is tagged after Jeff's workflow
    change (b14), the loop files `adopt relay-release-forms at
    v0.1.0-dev.1` for this repository: the pin, GLOBAL-08's list, tier
    1's `seams`, the book's seams row and the manifest reader (Decision
    15, LOOP-07, FLOW-20). That filing is not a task of this item's
    Implement.

    Not done: Publish, after tasks 18 to 26.

**Checked against the design.** Every Decision has a task. Decisions 1
to 7 and 14 are tasks 2 and 3. Decision 8 is tasks 2, 7, 11, 12 and 13,
and Decision 9 is tasks 7, 8, 11, 12 and 13. Decision 10 has no task,
since recipes are M6's. Decision 11 is task 9, Decision 12 is task 15's
M6 row, Decision 13 is tasks 10 to 12, Decision 15 is task 17, and
Decision 16 is task 6.

Every item of **What the item builds** has a task: the specs repository
in tasks 3 to 6, the driver contract and its copies in tasks 7 and 8,
the environment metadata in task 9, `conformance/driver/` in task 13,
the kit and the container driver in tasks 10 to 12, the book in task 14,
and the umbrella in task 15. Every case in the **Validation plan** is in
tasks 5, 10 to 13 and 16.

Two tasks go further than **What the item builds** lists, and each
carries out a Decision inside a declared area. Task 8 adds the three
keys to `cmd/warden`'s list of common keys, which Decisions 8 and 9
need. Task 14 updates `structure.md`'s two lines, which describe the kit
that Decision 13 changes.

**Re-planned at return r4** (f2-plan-r2, 2026-11-30, from the design as
approved at `326955c`, review r4; the branch head `c0abf63` differs from
`326955c` only in the r4 entry of **Design review**). Tasks 1 to 16 are
done, each with the commits its last line names. Tasks 18 to 26 carry out
return r4 (b16, Decision 5's r4 paragraph, **Specification changes**,
**Defaults and overrides**, the **Validation plan**'s r4 sentence) and
f4-review's finding 1 and SHOULDs 3 to 5 (report
`reports/relay-release-forms-spec/1f74f7d5676b.md`). They run before task
17, specs repository first (`merge_first`, LOOP-02), and leave every other
task as it is. Review r4 approved no rule change and `rule_changes` is
still empty, so no task is a rule change (FLOW-14). `native_validation`
is still empty, so no later-phase step is added or refined (FLOW-09).

**In `buildwarden/buildwarden-specs`** (tasks 18 to 22, on
`feat/relay-release-forms-spec` from `3f1d769`)

18. Rework task 2's `relay-release-forms/v1.md` for b16 (FLOW-06,
    RELAY-08, GLOBAL-09, GLOBAL-11, LOOP-02):
    - FORM-28 gains the sentence that a host-mode binary has no segment of
      its own and refuses a claim without a `build_link` (`relay-claim`
      CLAIM-39 as amended by task 21);
    - FORM-43 is new, the next free number: a launcher that starts a
      binary in host mode MUST claim it with a `build_link`. It is added to
      the Conformance section's launcher list;
    - every manifest example whose binary runs in host mode (in `v1.md`,
      and the schema's example if it has one) names `relay-claim/v0.2.0`;
    - task 2's sentence that Decision 5 does not change `relay-claim` is
      replaced: Decision 5 cites CLAIM-39 as amended;
    - FORM-29's wording, the Errors section and G2 stand: the Go relay's
      `-subnet` default is still FORM-29's divergence, and it meets the
      amended CLAIM-39;
    - SHOULD 4 (GLOBAL-09, Decision 3, Decision 7): FORM-14 says what a
      shape entry without `os` and `arch` means. Decision 3 leaves a
      shape entry's members beyond its name and files to the shape's own
      document, so the sentence says that the shape's document then states
      the platform, and a launcher takes the entry for no other. The
      schema's optional members stay, and its `shape` description cites
      the sentence.
19. Rework task 3 for b16 (TEST-05, b13): `not-machine-checked.txt` lists
    FORM-43 with its reason, since the suite sees no launcher, and seam 8's
    `CHANGELOG.md` line for `v0.1.0` holds. The coverage check stays green.
20. Rework task 4's harness, within the unreleased `conformance/v0.3.0`
    and its changelog entry (TEST-05, TEST-01, CLAIM-39):
    - a host-mode `[relay]` target states the segment its relay was
      started with, if any, in the form of `target.BuildLink`, with its
      refusals (malformed, or stated in another mode) in `target`'s
      tests;
    - the relay stand-in's `GuestConfig.Segment` (`conformance/relay/guest.go`)
      loses its default: `DefaultSegment` goes, nil means the relay was
      started without a segment, and a host-mode claim without a
      `build_link` is then refused with `400` and `claim refused: ` and
      leaves the relay claimable (CLAIM-39 as amended, CLAIM-48);
    - the in-process target (`conformance/inprocess`) that the suites'
      self-tests use states the segment it starts the stand-in with, and
      can start one without a segment;
    - seam 8's fixture relay binary, built from the stand-in, starts in
      host mode with no segment, as FORM-28 says.

    Tests are the harness's `go test`, table-driven and failing on the
    defect they guard (TEST-01). Tier: the specs repository's CI.
21. New task 5a, `relay-claim` (b16, Decision 5's r4 paragraph, LOOP-02,
    TEST-05, CLAIM-39, CLAIM-48):
    - amend CLAIM-39 in `relay-claim/v1.md` in place to the wording under
      **Specification changes**, word for word;
    - `cases/modes.go`: `hostNoLink` applies only when the target states
      its segment, and checks the build's lease on that segment, not on
      the Go relay's default;
    - a new case claims a host-mode target that states no segment without
      a `build_link`, expects `400` and a body that starts
      `claim refused: `, then claims it with one and is accepted
      (CLAIM-39, CLAIM-48);
    - `CHANGELOG.md` gains `## v0.2.0` with the amendment and the case;
      `go.mod` requires the harness at `v0.3.0`, as `speccheck release
      -program` requires; the README's index row keeps the released
      `v0.1.0` until the tag exists, and the Go relay's implementation row
      stands.

    Each case passes against the in-process relay set up both ways and
    fails against a stand-in that holds the other behaviour (TEST-01).
    Seam 8's suite (task 5) gains no case: the binary's refusal is checked
    by `relay-claim`'s suite run against it as a host-mode target that
    states no segment. Tier: the specs repository's CI.
22. Repeat task 6 (FLOW-17, FLOW-20, FLOW-08): `make check` passes with
    `PROGRAM` set, and the branch is pushed with a plain push, never to
    the trunk or `main`. The specs pull request also carries
    `relay-claim/v0.2.0`; like seam 8's pre-release, its tag waits for
    Publish and the specs workflows (Decision 16, b14).

**In `buildwarden/buildwarden`** (tasks 23 to 26, on
`feat/relay-release-forms-spec` from `c0abf63`; r4 changes no task's
scope here)

23. Rework tasks 11 and 12 for finding 1 (MUST, GLOBAL-10, DRV-C14,
    Decision 9, **Defaults and overrides**): `relay_verify` unset is
    `none`, and a value given and not named, the empty string included, is
    refused.
    - `relaysource.ParseCheck` refuses `""` as `fixable`, like any value
      that is not a check, and its comment no longer calls the empty value
      the default;
    - the default `none` comes only from an unset key: wherever the kit
      turns `relay_verify` into a `Check`, an unset key gives `CheckNone`
      without parsing, and `driver/drivercmd`'s check of the three keys
      (`settings.go`, at DRV-C7's points) passes a value set to `""` in a
      file to `ParseCheck` as given, so it is refused naming the file and
      the key.

    Tests, tier 0 (TEST-01, TEST-02): `TestParseCheck`'s `""` row becomes
    a refusal; `TestRelayKeys` gains `relay_verify = ""` as a refusal naming
    the file and the key; a test holds the unset key to `none`. The
    driver suite's `relayRefusals` in `conformance/driver/probes.go` gains
    `relay_verify = ""` (DRV-C14), which the fake already refuses, so the
    kit and the fake agree on it.
24. Rework task 11's single-binary platform for SHOULD 3 (GLOBAL-09,
    Decision 4, FORM-21): the executable header states the operating
    system as well as the machine, so `headerPlatform` in
    `driver/relaysource/release.go` takes an ELF file as Linux's only when
    its `EI_OSABI` is `ELFOSABI_NONE` or `ELFOSABI_LINUX`, and any other
    is a header it cannot read: the `fixable` error naming the file and
    the source. FORM-21's wording is not changed. Tests, tier 0 (TEST-01):
    in `TestSingleBinary`, an ELF header with `ELFOSABI_FREEBSD` is
    refused, and headers with `ELFOSABI_NONE` and `ELFOSABI_LINUX` read as
    `linux`.
25. Rework task 14's book example for SHOULD 5 (UX-01, GLOBAL-10):
    in `docs/book/src/guide/configuration.md`'s `[driver]` example, the
    three relay keys are commented out, with illustrative values
    (`relay_shapes`, `relay_source` an `https` URL, `relay_verify` a
    named check), so that copying the example sets none of them; the
    comments keep the defaults (`relay_verify` unset is `none`, the other
    two the driver's own) and that no driver reads them yet.
26. Repeat task 16's gates and push (FLOW-17, TEST-01, TEST-02, TEST-05):
    `make test`, `make lint`, `GOOS=<os> make lint` for any platform
    whose build-tagged files a task touched; a plain push of
    `feat/relay-release-forms-spec`, never `main` or the program trunk;
    tier 1 `integration` and `conformance` green on the pull request. No
    pin under `tools/conformance/` moves: this repository's `relay-claim`
    pin stays at `v0.1.0` (LOOP-07).

Task 17's adoption item, filed after Publish, also moves this
repository's `relay-claim` pin to `v0.2.0`. When it does,
`tools/conformance/targets/relay-host.toml` states the Go relay's segment
and passes it as `-subnet` in `argv`; without that, task 21's refusal case
fails against the Go relay (**Defaults and overrides**, LOOP-07).

**Checked against the design at `326955c`.** Return r4's changes each have
a task: Decision 5's r4 paragraph and b16 (b) are tasks 18 and 21; FORM-43
is tasks 18 and 19; the amended CLAIM-39, its suite cases and
`relay-claim/v0.2.0` are task 21; **What the item builds**'s r4 lines (the
harness's segment and stand-in, `relay-claim/`) are tasks 20 and 21;
**Defaults and overrides**' two r4 rows are tasks 18, 20 and task 17's
adoption note; the **Validation plan**'s r4 sentence is tasks 20 and 21.
Finding 1 is task 23, which Decision 9 and **Defaults and overrides**
already require. SHOULDs 3 to 5 are tasks 24, 18 and 25: each makes the
code or text say what Decisions 3, 4 and 9 say, and none changes a
decision, an impact field, an area or a rule. No task touches a seam,
area or repository the front-matter does not declare: `relay-claim` is in
`seams` and in the specs repository's one area.

## Design review

- r1, 2026-11-23: changes. Read at 40f6c52, in the attended session
  (workflow-human). Jeff sent the design back before a1 to a12 were asked:

  Start over from first principles (Jeff, 2026-11-23 review r1). Drivers
  dictate the relay environment they need to enforce the boundary on their
  build environment. (1) The native relay binary per OS/arch is the source
  distribution: always released, pinned by the release manifest's hash, the
  case of last resort. (2) Prebuilt shapes (OCI image, VM-specific images,
  unikernel) are the binary wheels: each is specified as its own versioned
  addition only once it is straightforward to output as part of the relay's
  own releases; version 1 defines the core (manifest and hash, the native
  binaries and roles, the binary's launch interface, what the relay requires
  of any environment, e.g. entropy for RELAY-03) and no shapes up front. (3)
  A driver resolves its relay by a configurable preference list of shapes,
  which configuration requires to be a subset of the shapes known compatible
  with that driver, falling back to self-building its environment from the
  native binary; self-built is also selectable explicitly; the fallback is a
  named default, never silent (GLOBAL-09 to GLOBAL-11). (4) Self-build
  recipes live with the drivers, or in the drivers' shared utilities library
  (the kit) where shareable. (5) Reproducibility of self-built environments
  is not required for validation. (6) Trust: the manifest of release
  artifacts and hashes stands as the root; a self-built environment is
  first-class (the pinned binary's hash plus the driver's recipe). (7)
  Program order: M6 first means every driver self-builds from the Rust
  relay's binary release, shapes adopted driver by driver later. (8) The
  driver contract changes by design to carry the compatible-shapes
  declaration and the preference list: specs/driver-contract/v1.md,
  conformance/driver/ and the kit's driver/relaysource (K1's four form names
  become the binary plus an extensible set of shapes). Also revisit a6
  (whether the ledger records which relay path ran) and the umbrella's seam
  8 wording in componentization.md. Effectively starting over: the questions
  a1 to a12 are replaced; budget raised on Jeff's word.

  What changed in the redo (f1-design-r2, from first principles): every
  Decision and Question is new (b1 to b14 replace a1 to a12). Version 1 is
  the core only, with no shape (Decisions 1 to 7); the driver contract gains
  the compatible shapes and the preference key with the named self-built
  fallback (Decision 8; superseded by review r3: explicit binary entries,
  no implicit fallback); recipes are the drivers' or the kit's (Decision 9);
  the ledger records the relay's path as environment metadata (Decision 10,
  revisiting a6); the umbrella's seam 8, M6 and Cross-driver wording is
  amended (b8); `repos` unchanged, `areas` widened from `designs` to seven,
  `seams` from one to three.

- r2, 2026-11-28: changes. Read at e5be8a8, in the attended session
  (workflow-human), stopped at b1.
  Jeff, 2026-11-28 review r2 (changes), on b1 and the role of BuildWarden.
  BuildWarden is a reference implementation: it shows the model, the ledger
  specification, and the promise of a complete-inputs document provided and
  signed by secured infrastructure providers, through an already-working
  system that build executors may use or replace with their own internally
  secured version suited to their architecture. It standardizes interfaces
  and components and offers reasonable optimizations; it must not deep-
  couple them. (1) The ledger records inputs and the build environment,
  which may include statically incorporated inputs such as system libraries.
  It does not record the relay in a signed way: anything about the relay is
  metadata, only as trustworthy as the system around it, which is outside
  the relay's control. Drop b7's signed or required relay record; at most
  unsigned, optional metadata. (2) An internally patched or rebuilt relay is
  not less trustworthy than an official build, and nothing may create that
  expectation for consumers: no trust root in BuildWarden's releases, no
  pinning of BuildWarden's manifest hash built into BuildWarden. (3) The
  manifest is descriptive only (files, platforms, roles, digests as
  information). (4) The reference drivers verify nothing by default: they
  run what the operator's configured source gives them (a release, an
  internal mirror, a local path, or a self-built environment); sources are
  configurable and pluggable. (5) b2 to b4 (launch interface, environment
  requirements, platforms) and b6 (the preference list with self-built)
  stand as interface standards unless the redo finds they assume (1) to (4).
  Rework b1, b5, b7 to b13 and the umbrella amendments (b8) accordingly. b14
  is not yet asked.
  - sitting: 18:55-19:10 UTC, asks: 2

  What changed in the redo (f1-design-r3, written against GLOBAL-12 and the
  umbrella's subsection **BuildWarden is a reference implementation**, on
  the program trunk at `75306b5`, merged into this branch first):
  - r2 (2), (3), b1: the trust root is gone. The manifest is descriptive,
    its digests information, and it names no producer (Decision 3; the
    `relay-release.json.sha256` requirement dropped). A launcher takes its
    release from a source the operator configures, requires no producer's
    release, manifest, digest, key or signature, and checks nothing unless
    configured; the named checks `none` (default), `manifest` and
    `sha256:<hex>` (Decision 4). b1 is re-asked on that.
  - r2 (4): new Decision 9 and b15, the common keys `relay_source` and
    `relay_verify`; sources pluggable through the kit's interface; no
    fallback between sources.
  - r2 (1), b7: the `relay` member of the environment metadata is optional
    in every field, unsigned by construction (record metadata is outside
    the signature input), never needed by a reader and required of no
    driver; no producer or official member (Decision 11).
  - r2 (5): b2, b3 and b4 are settled, not asked; the redo found none
    assumes (1) to (4). b6 is reworked only where it assumed a pin (the
    release from the configured source; a *configured* check that fails is
    an error) and re-asked.
  - b5: a shape's document adds no trust root or check (Decision 7). b8:
    seam 8's row and the M6 row lose "published hash" and "pins" (the
    release becomes a driver's default source); Defaults and overrides names
    the source and the check. b9: the kit's `RelayFile.SHA256` ("the
    published hash") becomes `Want`, set only by a configured check, and
    `Relay.Verify`'s message names the configuration (Decision 13), which
    `reference-implementation` left to this redo. b10: the version free
    text. b11: `:latest` is no longer a divergence. b12: the conformance pin
    is a test's, not a trust anchor. b13: the suite checks a release's
    consistency with its own manifest, as any operator may run it; launchers'
    checks are not machine-checked.
  - The umbrella test is read with the new U6 (holds, with its evidence) and
    U7; Decisions renumbered from 9 (the keys are 9; recipes 10, the ledger
    11, program order 12, the kit 13, the Go relay 14, adoption 15, the
    specs workflows 16).
  - b14 unchanged, still not asked.

- r3, 2026-11-30: approved at 33956eb, read at 1939dba. Jeff reviewed the
  redo in the attended session (workflow-human), after a summary of what
  changed from r2 and an independent compliance read against GLOBAL-12 and
  his r2 notes (no trust root, pin, or required or signed relay record
  found).
  - Folded in, at af902b1: no reuse and no fallback across sources
    (Decision 9: an environment built or cached from one source is never
    used after a change of source; a configurable fallback is future work);
    a release conforms for the platforms it carries, the two Linux
    platforms a SHOULD of a general release (Decision 2); a single-binary
    source's checks (`sha256:` on the binary, `manifest` refused); wording
    (a relay that meets seam 8, "nothing is verified", the M6 row's "not a
    preferred source", two stale references). Jeff kept r3's three source
    kinds as "strictly more friendly to work with".
  - Folded in, at 33956eb: b6, Jeff's own answer: explicit binary entries
    `binary:<os>/<arch>` in `relay_shapes` instead of a reserved
    `self-built` (so a driver may build around a cross-OS binary); `native`
    a special architecture that must match the host's CPU; a cloud driver
    names concrete architectures; no implicit fallback: entries tried in
    order, none available fails the build, "this shape, else the binary"
    lists the binary entry last.
  - b1, b5, b7, b8, b14, b15 (a); b9 to b13 as recommended (batch).
  - b14: Jeff changes the specs repository's `release` and
    `implementations` workflows to read `SPECS` before seam 8's first
    pre-release.
  - sitting: 19:00-20:48 UTC, asks: 13 (1 a batch covering b9 to b13)

- Return r4, 2026-11-30: back to Design from f4-review at `1f74f7d`
  (specs at `3f1d769`), report
  `reports/relay-release-forms-spec/1f74f7d5676b.md` on the workflow branch.
  - **Finding 2** (MUST, RELAY-08 and GLOBAL-11):
    - FORM-28 and FORM-29 (Decision 5, b2) give a host-mode binary no
      segment and forbid defaults.
    - `relay-claim` CLAIM-39 has a host-mode relay claimed without a
      `build_link` build on "a segment fixed when it was started".
    - So a conforming binary has no lawful answer.
  - **What changes:**
    - Decision 5 gains the r4 paragraph and three rejected alternatives;
    - b16 is new and flagged;
    - `seams` gains `relay-claim`;
    - **Specification changes** gives the amended CLAIM-39 and FORM-43;
    - **Defaults and overrides** gains two rows;
    - What the item builds and U2 are updated;
    - the Implementation plan is reconciled (above).

    Everything else stands as approved at `33956eb`. Jeff reviews the
    delta from `33956eb`: b16, and b2 reopened for that one case.
  - **Finding 1** (MUST, GLOBAL-10 and DRV-C14, an empty `relay_verify` taken
    as `none`) is Implement's and needs no design change (Implementation
    plan, Reconciled at return r4).

- r4, 2026-11-30: approved at 326955c. Jeff re-reviewed return r4's delta
  (b16) in the attended session (workflow-human); r3, approved at 33956eb,
  stands for everything else.
  - b16 (b): CLAIM-39 amended in place (relay-claim v0.2.0): a host-mode
    relay started without a segment refuses a claim without `build_link`
    (`400 claim refused:`), one started with a segment builds on it as now;
    FORM-43, a launcher claims a host-mode binary with a `build_link`.
  - Nothing was folded in.
  - sitting: 23:38-23:42 UTC, asks: 2

## Consolidation

Publish, 2026-12-01 (FLOW-10, FLOW-15), on `buildwarden` at `a696c16`,
which merged `origin/program/componentization` at `77cd2c2`, and on
`buildwarden-specs` at `a6ba0d3`, whose `origin/program/componentization`
is still `286ca6e`, the commit it forked from. This pass adds one commit in
each: the design's sections here, and FORM-43's place in the specs
repository (`4c1bd65`).

- **What landed on each program trunk since the fork.**
  - `buildwarden`: forked from `program/componentization` at `1e6a32d`;
    merged into the branch at `7ab0585` (`5b0a000`), `c217f63` (`75306b5`)
    and `a696c16` (`77cd2c2`), each without a conflict. What came in are
    the program syncs #140, #142, #147, #148, #154 and #157, bringing
    `main`'s #138 and #139, #141, #143 and #144, #146, #145, #149 to #153,
    #155 and #156. Three files are on both sides, in different hunks:
    `docs/book/src/guide/configuration.md` (#153's `start_finch_vm` and
    finch's VM check), `driver/container/container.go` (#153's detection,
    a runtime that is up before a stopped finch; this branch only renames
    the relay image's shape to `goRelayOCI`) and
    `docs/design/componentization.md` (#151, GLOBAL-12's principle, beside
    b8's amendments to seam 8's row). #151 (`reference-implementation`,
    GLOBAL-12) is the one that bears on this item's ground: the design
    already held it (b15, **Security note**), and both reviews checked
    each diff against it and found it held. #143 (`relay-conformance-timeout`)
    changed `cmd/relay` here and the harness in the specs repository
    (v0.2.1); the branch's `conformance/CHANGELOG.md` v0.3.0 stands above
    it. The rest is loop machinery (#141, #144, #145, #146, #150, #152,
    #155), CI and release (#138, #149, #156) or a test (#139), none on
    this item's paths, so nothing here moved for it.
  - `buildwarden-specs`: forked from `program/componentization` at
    `286ca6e` (the sync of `main`'s `9ccdfd7`, #8, with harness v0.2.1); no
    commit has landed there since.
  - *Not yet on either program trunk.* `buildwarden` `main` has #158
    (`native-wrapper-api-key-auth`, loop scripts) and #159
    (`container-subnet-cross-home-race`: `driver/container/container.go`,
    `network.go`, `driver/subnet.go`, `structure.md`); `git merge-tree` of
    this branch and `origin/main` (`265d0b9`) is clean, so the next program
    sync brings them without touching this item. `buildwarden-specs` `main`
    has `7fc7e53` (#10, `ci/workflows-read-specs`): the `release` and
    `implementations` workflows read `SPECS` from the Makefile. It meets
    this branch only on the Makefile's comment above `SPECS` (here "six"
    becomes "seven" specifications; there a sentence is added), which `git
    merge-tree` reports as a conflict. That is resolved by the next specs
    program sync, keeping both: "seven", and the sentence. Once it lands,
    the workflows read `relay-release-forms` from this branch's `SPECS`
    line, which Decision 16's first pre-release needs.
- **Items in flight on the same ground.** Each branch was trial-merged
  with this one (`git merge-tree`): `prebuilt-artifacts` (`49b513a`),
  `relay-collector-failure-fails-open` (`9cdd32b`) and `workdir-in-context`
  (`24376c0`) are clean, each with only its design and no file in common.
  `prebuilt-artifacts`, in Design, names `relaysource.Bundled` and seam 8;
  the kit now takes a `Shape` where it took a `RelayForm`
  (`Bundled(shape, files...)`, `Path(shape, ...)`, `Image(shape, ...)`),
  and `RelayForm` and its four constants are gone, which that design reads
  when it next consolidates. `relay-collector-failure-fails-open` works in
  `buildwarden-specs` (`relay-guest-api`, `bootstrap-config`), which has no
  area map, so the two collide there (FLOW-05); it changes neither
  `relay-claim` nor seam 8.
- **Terminology.** The specification, the driver contract, the kit, the
  book and this design use seam 8's terms alike: *release*, *source*,
  *manifest*, *shape* (`<name>/v<N>`), *binary entry* (`binary:<os>/<arch>`,
  `native`), *check* (`relay_verify`), *launcher*, *recipe*, *launch
  interface*, *pre-claim values*. No code or reference document outside the
  archived designs still names `RelayForm`, `RelayOCIImage` or "file
  roles". The umbrella's "release forms" for the relay's products
  (unikernel, appliance, OCI image, host-mode binaries) is seam 8's name and
  stays, as b8 amended it.
- **Review's findings and their fixes.** Tier 2 at `1f74f7d5676b`
  (`reports/relay-release-forms-spec/1f74f7d5676b.md`): (1) MUST,
  GLOBAL-10/DRV-C14, an empty `relay_verify` taken as `none`, fixed at
  `505362b` (`ParseCheck` refuses `""`, the unset key is the zero `Check`;
  the suite's `relayRefusals` gains it, so the kit and the reference fake
  agree, and the book says so); (2) MUST,
  RELAY-08, FORM-28/29 against CLAIM-39, back to Design as return r4 (b16
  (b), approved at `326955c`) and implemented at `fcadfdf`, `13f5838` and
  `a6ba0d3`; (3) SHOULD, an ELF file taken as Linux's, fixed at `709adfd`
  (`EI_OSABI` NONE or LINUX only); (4) SHOULD, a shape entry without
  `os`/`arch`, fixed at `fcadfdf` in FORM-14 and the schema's
  description; (5) SHOULD,
  the book's example setting the keys, fixed at `b4a7ec6`; and a line
  wrapped at `d557809`. The re-review at `d55780988d90` has no open
  finding. Its one readability note, that FORM-43 between FORM-31 and the
  paragraph on the pre-claim values reads less plainly than after FORM-32,
  is taken: FORM-43 moves to the end of **Launch interface** at `4c1bd65`,
  its text unchanged (**Specification changes**). The flake probe of
  `TestCaptureTakesAReusedSourcePort` did not reproduce, and no failing
  log exists, so nothing is filed (FLOW-09, TEST-04).
- **Implementers' departures, accepted.** Each is within the design and
  was judged so by Review (`d55780988d90`, **Implementer's departures**);
  they are recorded here as the item's:
  - the harness is `conformance/v0.3.0`, required as its pre-release
    `v0.3.0-dev.1` on the program trunk, as `speccheck release -program`
    requires (**Specification changes**);
  - `os` and `arch` are optional on a shape entry, and FORM-14 says that
    such an entry is for the platform its shape's document states, and for
    no other;
  - the kit's new API, within Decision 13: `drivercmd.ResolveRelay`,
    `RelayKeys`, `Describe.RelayChecks` and `StringList`, and
    `relaysource`'s `Relay.Entry`, `Relay.CheckedBy` and `RelayFile.Stated`
    (information `Verify` never reads); `Resolve` keeps its signature;
  - `DRV-C15`, each relay key's type, which applies this design's key
    types and has a suite case;
  - the Linux sandbox refuses a `relay.segment` that overlaps another
    range, by the same `checkRange` as `build_link`: a refusal, not a
    default;
  - the fixture binary builds its build side only when `--fd` is a socket;
    a conforming fixture refuses any other descriptor, so the FORM-29
    fault cases are unaffected;
  - `relay-claim`'s Errors table lists CLAIM-39 under `claim refused:`,
    and the `hostNoLink` case's name now says where it applies, a relay
    started with a segment (its `CHANGELOG.md`).
- **Shared abstractions.** One resolver, in the kit: no driver has its
  own, and the container driver keeps its relay resolution, renamed only.
  The kit's relay-key checks (`driver/drivercmd/settings.go`) and the
  reference fake's (`conformance/driver/fake/config.go`) are two on
  purpose: the fake is the contract's independent reference, and the
  suite holds both to the same refusals. The harness's header reading
  (`conformance/release/platform.go`) and the kit's
  (`driver/relaysource/release.go`) are in different repositories, one
  each side of the seam, and the harness imports nothing of
  `buildwarden`'s by design; they agree on `EI_OSABI` since `709adfd`.
- **Versioned seams more than one feature changed (GLOBAL-08).**
  `relay-claim` is changed here (v0.2.0) and by no other item in flight;
  `relay-collector-failure-fails-open` changes `relay-guest-api` and
  `bootstrap-config`, not this one. `driver-contract` (version 1, still
  unstable) is changed here only, since K1 merged. `ledger-format` gains
  one optional, unsigned member here only.
- **Conventions the rest must now follow.** No rule is proposed. A
  driver's M6 item resolves its relay through `drivercmd.ResolveRelay` and
  declares `capabilities.relay_shapes`, as Decision 13 says; until then no
  driver reads the three keys.
- **For the later adoption item (task 17, Decision 15).** Moving
  `buildwarden`'s `relay-claim` pin to `v0.2.0` needs
  `tools/conformance/targets/relay-host.toml` to state the Go relay's
  segment, `[relay.segment]`, and `-subnet` in its `argv`, or
  `hostNoSegment` fails against the Go relay, which keeps its default
  segment (G2). The seam 8 links that point at
  `blob/program/componentization` (`specs/driver-contract/v1.md`, seam 8's
  row and its common keys; `specs/metadata-environment/v1.md`, the `relay`
  member) already name the program trunk, not the feature branch (task
  16), and are repointed to the release tag then, as the book's seams page
  does for the other seams; the adoption item also adds seam 8 to
  GLOBAL-08's list and pins it.
- **FLOW-15 sweep.**
  - *Dead code.* `make deadcode` on `a696c16` (linux, darwin, windows)
    lists nothing under `driver/relaysource/`, `driver/drivercmd/`,
    `conformance/driver/`, `cmd/warden/` or `driver/container/`; what it
    lists predates the fork (`relay.Relay.CAFingerprint` and `Ledger`,
    `driver/vz`'s cgo-only image preparation, firecracker's,
    `driver/hyperv`'s and `cmd/relay`'s platform-only helpers, and
    `cmd/warden`'s `fakeSession.close`). The kit's new functions are
    called by the kit and its tests; no driver calls `ResolveRelay` before
    its M6 item, which is the design (Cross-driver impact). In
    `buildwarden-specs`, `make check` covers each module, and every new
    function has a caller in its package or its suite.
  - *Duplication.* None to merge (**Shared abstractions** above).
  - *The overview.* `overview.md`'s `run` says "resolve the relay and the
    environment's image (per driver)" and the container section "resolve
    the relay image (driver/relaysource) and verify it"; both still hold,
    since no driver's flow changes before M6 and `Verify` checks only a
    configured digest. Unchanged. `contributing/structure.md`'s
    `relaysource` rows were updated by Implement.
- **Rules proposed:** none. **Follow-ups filed:** none. **Regressions a
  trunk already has:** none found.
- **`dist/wf check` on `a696c16`** printed no trial-merge line: no other
  item has a branch this one's trial merge reports.
- **Gates:** `make lint` and `make test` pass in `buildwarden` on the
  consolidation commit; `PROGRAM=1 make check` passes in
  `buildwarden-specs` on `4c1bd65` (relay-claim v0.2.0: 53 requirements,
  covered; relay-release-forms v0.1.0: 43 requirements, 5 cases, 30 not
  machine-checked, covered; `speccheck release`: ok).

## Rollback notes

None: nothing was validated, found wanting and reverted.

## Archive summary

**What was built** (seam 8, an S-track program item, FLOW-20). Seam 8,
the relay's release, is specified for the first time, as
`relay-release-forms` (requirements `FORM-1` to `FORM-43`) in
`buildwarden/buildwarden-specs`, with its manifest schema
(`v1.manifest.schema.json`), its suite (`cases/`,
`bw-conformance-relay-release-forms`) and `not-machine-checked.txt`.
Version 1 is the core only: a descriptive manifest (`relay-release.json`:
files, platforms, roles, sizes and digests as information); the native
relay binary per operating system and architecture, always released, as a
plain, statically linked file with the role `binary`; the binary's launch
interface (`--mode`, `--claim-addr`, `--fd` in host mode, `--build-if` in
vm mode, `WARDEN_CLAIM_TOKEN`; every value required, no detected mode and
no default); what the relay requires of any environment (a seeded random
source among them); and the launcher's duties about sources and checks.
It defines no shape. Around it:

- In the specs repository: the harness's `release` role, release model,
  fixture releases and the host-mode target's `[relay.segment]`
  (`conformance/v0.3.0`, `v0.3.0-dev.1` on the program trunk);
  `relay-claim` CLAIM-39 amended (`v0.2.0`): a host-mode relay started
  without a segment refuses a claim without `build_link`, one started
  with a segment builds on it as before; FORM-43, a launcher claims a
  host-mode binary with a `build_link`.
- In this repository: the driver contract (seam 9) gains
  `capabilities.relay_shapes` and three common keys, `relay_shapes` (the
  preference list), `relay_source` and `relay_verify` (`none`, the
  default; `manifest`; `sha256:<hex>`), with `DRV-71` to `DRV-78` and
  `DRV-C13` to `DRV-C15`, its suite's cases and the reference fake; the
  environment metadata (seam 4) gains one optional, unsigned `relay`
  member; the kit (`driver/relaysource`, `driver/drivercmd`) turns K1's
  four forms into `Shape` (`<name>/v<N>`) beside `BinaryEntry`
  (`binary:<os>/<arch>`, `native`), `RelayFile.SHA256` into `Want` (set
  only by a configured check), and adds `Check`, the resolver
  (`drivercmd.ResolveRelay`) and the keys' checks; the container driver
  only renames its Go relay image's shape to the local provisional
  `go-relay-oci`; the book documents the keys; the umbrella's seam 8, M6
  and Cross-driver wording is amended (b8).

**Decisions taken.** One specification, core only, with release and
launcher roles (1); the native binary is the source distribution, carried
by every release (2); the manifest is descriptive, never an identity or a
trust anchor (3); no trust root: the source and the check are the
operator's configuration, nothing checked by default, and no launcher
requires or builds in any producer's digest, key or signature (4,
GLOBAL-12); a fixed launch interface whose values are RELAY-08's pre-claim
values, and a host-mode binary with no segment of its own (5, r4 b16);
environment requirements stated once (6); shapes are versioned additions,
each in its own document, once the relay's release outputs them (7); a
driver resolves its relay by an ordered preference list of its compatible
shapes and binary entries, with no implicit fallback and no retry after a
failed check or recipe (8); source and check are common keys (9); recipes
live with the drivers or the kit (10); the ledger may carry unsigned,
driver-attested relay metadata (11); M6 builds around the binary first
(12); the Go relay is a known divergence (14); this repository pins seam 8
later, by a reconciliation item (15); the first pre-release waits for the
specs workflows to read `SPECS` (16).

**Rejected.** The four forms of K1 with their devices as version 1
(review r1); a section of `relay-claim`; archives as released files; a
binary per mode; `SHA256SUMS` alone, a sidecar per file, the manifest's
hash as the release's identity, a `producer` or `official` member; the
manifest's hash pinned in each launcher, `manifest` as the default check,
a required signature; the VM boot channel or argument templates in the
core; the Go relay's detected mode and defaults; a required host-mode
`--segment`, CLAIM-39's fixed segment as a known divergence, and every
host-mode relay refusing a claim without `build_link` (r4); a reserved
`self-built` entry with an implicit fallback, a configurable fallback,
trying the next entry after a failure, and `native` resolved against the
orchestrator's machine; per-driver source and check keys, and a list of
sources; the relay metadata required, signed or a claim field.

**What a future design touching these concepts needs to know.**

- No driver reads `relay_shapes`, `relay_source` or `relay_verify`, or
  calls `drivercmd.ResolveRelay`, before its M6 item; each M6 item makes
  the Rust relay's release its default source, its binary entry
  (`["binary:linux/native"]` for the VM and container drivers) its
  default list and `none` its default check, and builds its environment
  around the binary. Shapes are adopted driver by driver afterwards, each
  once its document is released.
- `relay-release-forms/v0.1.0-dev.1` is tagged only once the specs
  repository's `release` and `implementations` workflows read `SPECS`
  (`buildwarden-specs` `main` has this at `7fc7e53`, #10; the next specs
  program sync brings it, keeping both sides of the Makefile comment).
- The adoption item (`adopt relay-release-forms at <version>`, LOOP-07)
  pins seam 8 in `tools/conformance/relay-release-forms/go.mod`, adds it
  to GLOBAL-08's list and tier 1's `seams` with `driver/relaysource/`,
  adds its row to the book's seams page, repoints the
  `blob/program/componentization` links in `specs/driver-contract/v1.md`
  and `specs/metadata-environment/v1.md` to the release tag, and brings
  the manifest reader. Moving this repository's `relay-claim` pin to
  `v0.2.0` needs `tools/conformance/targets/relay-host.toml` to state the
  Go relay's segment (`[relay.segment]`, `-subnet` in `argv`), or
  `hostNoSegment` fails against it.
- `prebuilt-artifacts` reads `relaysource.Bundled(shape, ...)`,
  `Path(shape, ...)` and `Image(shape, ...)`: `RelayForm` and its four
  constants are gone.
- The kit's and the reference fake's relay-key checks are two on purpose,
  held together by the suite; the harness's and the kit's executable
  header readers sit on each side of the seam and agree on `EI_OSABI`.
