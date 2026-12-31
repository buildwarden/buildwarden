# Contributing to BuildWarden

Thank you for your interest in contributing! This guide covers setup, building,
testing, and how a change gets merged. The standards a change is held to live in
[`docs/development/`](https://github.com/buildwarden/buildwarden/tree/main/docs/development),
and the maintainers' development loop, which designs, builds and reviews most
changes, lives in
[`buildwarden/buildwarden-ai-workflow`](https://github.com/buildwarden/buildwarden-ai-workflow).

## Setup

**All platforms:**

- Go at the version in `go.mod` (we manage it with [mise](https://mise.jdx.dev/);
  run `mise exec -- go ...` if your `GOROOT` is misconfigured)
- golangci-lint v2
- A container runtime for `make integration-test`: docker, or finch or podman
  with `INTEGRATION_DRIVER` (below)

BuildWarden's drivers and the relay are separate programs, each developed in
its own repository, with its own setup, tests and releases:

| Component | Repository |
|---|---|
| The `finch`, `podman` and `docker` drivers | [buildwarden/buildwarden-driver-container](https://github.com/buildwarden/buildwarden-driver-container) |
| The `qemu` driver | [buildwarden/buildwarden-driver-qemu](https://github.com/buildwarden/buildwarden-driver-qemu) |
| The `vz` driver (Apple Silicon Macs) | [buildwarden/buildwarden-driver-vz](https://github.com/buildwarden/buildwarden-driver-vz) |
| The `hyperv` driver (Windows) | [buildwarden/buildwarden-driver-hyperv](https://github.com/buildwarden/buildwarden-driver-hyperv) |
| The `firecracker` driver (Linux with KVM) | [buildwarden/buildwarden-driver-firecracker](https://github.com/buildwarden/buildwarden-driver-firecracker) |
| The relay | [buildwarden/buildwarden-relay](https://github.com/buildwarden/buildwarden-relay) |

A change to one goes there. This repository has `warden`, the agent `warden-io`,
the collector, and the kit in `driver/`, which the drivers import.

## Building and testing

```sh
make build               # Compile all binaries to dist/
make test                # Unit tests: run on every platform, no external dependencies
make release-build       # Compile what a release compiles: each target, without cgo
make lint                # golangci-lint, then the tier-1 checks on your diff
make fmt                 # gofmt -s -w, then wrap long non-test lines (golines)
make tidy                # go mod tidy
make cover               # Tests with a coverage report
make deadcode            # Code unreachable on Linux, macOS and Windows
make integration-test    # Real builds plus ledger checks; needs a container runtime
make driver-conformance  # The driver suite's both tiers against DRIVER, the path of
                         #   a driver, which has no default; the lifecycle tier runs
                         #   real builds; DRIVER_CONFORMANCE_FLAGS for the host;
                         #   with none it is the qualification tier, every case for
                         #   every guest OS the driver lists; --smoke runs the smoke
                         #   tier, five cases for the first listed guest; --guest <os>
                         #   names the guests; a guest the host cannot run is "not run"
                         #   (exit 3 from the built command, a failure through make);
                         #   a case still running after the slowest case's
                         #   worst path (3 h) fails as hung and ends the tier;
                         #   --case-deadline <duration> changes it
make clean               # Remove built binaries
```

`make build` compiles `warden` for this machine, and `warden-io` for linux/amd64,
linux/arm64 and darwin/arm64, all without cgo. `warden` runs the drivers it finds
or downloads, and each driver carries its own `warden-io`, so the ones in `dist/`
only show that the agent compiles. Platform-specific code has build-tagged
stubs, so `make test` passes everywhere. The test tiers and what each one
needs are in
[`testing.md`](https://github.com/buildwarden/buildwarden/blob/main/docs/development/testing.md).

### Tier-1 checks

`make lint` ends by building `dist/tier1` from `tools/tier1/` and running it
over the diff from the base (below) to `HEAD` (committed changes only). These are
the deterministic checks on a change (LINT-02,
[`tier1.md`](https://github.com/buildwarden/buildwarden/blob/main/docs/development/tier1.md)): the coupling
checks (the bootstrap surface, the ledger schemas and their spec, the seams
and their contracts, the CLI and config surface and its guide pages),
`go/analysis` passes for the executor, and a golangci-lint
config limited to the lines you changed.

- **The base** is the merge base of `TIER1_BASE` (default `origin/main`) and
  `HEAD`. On a branch for another trunk, name it: `make lint
  TIER1_BASE=origin/<trunk>`, or set `WF_TRUNK=<trunk>`, which the
  development loop sets for the gates it runs and which makes the default
  `origin/<trunk>`. That is the diff CI checks, from the pull request's
  base. If it cannot be resolved, tier 1 exits 2 and prints the fix,
  usually `git fetch origin main`. It never falls back to checking the whole
  repository. Use `make tier1 TIER1_BASE=v0.5.0` to check everything since a
  release.
- **Other platforms.** The analyzers load packages for the host `GOOS`. If
  you changed build-tagged files for another platform, also run
  `GOOS=<os> make lint`.
- **Suppressing a finding.** Add a trailer to any commit in the change:
  `Tier1-Allow: <RULE-ID> <path-glob>: <reason>`, for example
  `Tier1-Allow: UX-01 cmd/warden/*: guide pages follow in #123`. The reason is
  required. Every applied suppression is printed in its own section, so the
  review and the sign-off see it (LINT-05). `*` matches within one path
  element, `**` across elements, and a glob ending in `/` matches a whole
  directory. The trailer must reach the trunk, because tier 1 reads it from
  the commits in the range it judges: a merge commit keeps it, a squash merge
  keeps it only if the line is in the squash message, and a lost one fails
  `main`'s `ci` on every push until a commit carrying it again lands.
- **Exit codes.** 0 means clean, or only SHOULD findings and hints. 1 means an
  unsuppressed MUST or MUST-review finding. 2 means a usage or environment
  error, such as an unresolvable base or a missing golangci-lint. Hints never
  fail; they are signals for the review, such as a package whose code
  changed with no test change (GLOBAL-04).
- **Output.** `dist/tier1 -json` prints the report in the form
  `tools/tier1/report.schema.json` declares, keyed by rule and `file:line`.
- **Whole-tree audit.** `dist/tier1 -all` also runs the checks of invariants
  that hold over the whole tree, today the `specs/` layout (GLOBAL-08), even
  when the diff does not touch them.
- **The rule index.** `dist/tier1 rules [-json]` prints every rule parsed from
  `docs/development/`. `tools/tier1/rules.yaml` maps each `automated`-tagged
  rule to a tier-1 check, an outside owner or `follow-up`, and tier 1 fails a
  change to the standards that leaves a rule unmapped.

Local builds report `version = "dev"`. After a change to the orchestrator, a quick
end-to-end check is:

```sh
dist/warden build --driver docker --dockerfile Dockerfile    # self-build: COPY provenance, Go modules, artifacts
dist/warden build --driver docker --dockerfile examples/Dockerfile.simple examples # pip and Debian packages
dist/warden inspect warden-output            # check the ledger
dist/warden clean                            # if a build crashed or was interrupted
```

To run a driver with a change to the kit or to `warden-io`, build it in its own
repository with a [`go.work`](https://go.dev/ref/mod#workspaces) that uses both
checkouts, and name the file: `--driver <path of warden-driver-<name>>`.

### Seam specifications and conformance

The specifications of the component seams (the claim, the collector, the
relay's guest API, the ledger format, the executor's `initialize` and the
bootstrap config), and of a driver registry, live in
[buildwarden/buildwarden-specs](https://github.com/buildwarden/buildwarden-specs).
This repository pins one version of each in a Go module of its own,
`tools/conformance/<directory>/go.mod`, which the root module does not require.
The ledger format is ten directories there, with a version each and no suite;
one module, `tools/conformance/ledger/go.mod`, pins the ten.
[Component seams](docs/book/src/concepts/seams.md) shows each pin and links each
specification at it.

```sh
make conformance                                   # Every pinned suite against every target this OS can run
make conformance TARGETS="collector-disk"          # Exactly those targets
make conformance TARGETS=warden-io                 # The build environment's agent, in Docker containers, on Linux
make conformance SUITES="collector-outputs"        # Exactly those specifications' suites
make conformance SPECS_DIR=../buildwarden-specs    # Suites from a specs checkout, not the pins
make pin-specs SPECS="relay-claim@v0.2.0"          # Move named pins to those releases
make pin-specs SPECS="relay-claim@<commit>"        # The same to a commit, for a program trunk only
make pin-specs SPECS="ledger@v0.1.0"               # Move the ledger's ten pins to that release of each
make pin-specs SPECS="ledger@<commit>"             # The same to one commit, for a program trunk only
make pin-specs SPECS=latest                        # Move every pin to its newest release
make pin-specs SPECS=newest                        # Move every pin to its highest version, pre-releases included
make pin-specs REF=<commit>                        # Pin every one at one commit, on a branch only
```

- **`make conformance`** runs the seam specifications' suites against
  the disk collector, `warden` and `warden-io` built from this checkout. It builds each pinned
  specification's command, `bw-conformance-<directory>`, from its own module
  with `GOWORK=off`, so each runs with the harness its own release names, and
  builds what the targets run into `dist/conformance/`: `collector`,
  `warden-client` (a `warden` stamped as version 1.0.0) and `warden-io`. A target is a file in
  `tools/conformance/targets/` (`collector-disk`, `warden-client`, `warden-io`) that declares the operating systems it runs on. With `TARGETS` unset it runs
  every target that declares this host's, and prints a line for each one it
  leaves out; a target named in `TARGETS` that cannot run here is an error.
  The relay runs its suites in its own repository. It prints one table per
  target, a row for each specification with its version, its harness's and
  its counts, and keeps each report in `dist/conformance/reports/`. A failed
  case is not retried. `SPECS_DIR` runs the suites from a local checkout of
  the specifications instead, and says so. The `conformance` workflow runs it
  on pull requests and on pushes to branches other than `main` that change a
  path on its list, weekly and on demand: `warden-io` on
  Linux, the others on Linux and Windows. `warden-client` runs
  with the suite of `driver-registry` alone, and that suite with no other target.
  `warden-io` runs with those of `executor-initialize` and `bootstrap-config`, in
  containers of several Linux systems: it needs Docker, and the first run on a
  host prepares their images from the systems' package mirrors. On macOS a maintainer runs it
  ([`testing.md`](https://github.com/buildwarden/buildwarden/blob/main/docs/development/testing.md)).
- **`make pin-specs`** is the only way a pin moves. It takes `SPECS` or `REF`,
  never both and never neither. It writes each module it moves from nothing,
  builds every command in a scratch directory first, and only then moves the
  files into place and rewrites the refs on the seams page, so a failure changes
  nothing. Never move a pin with `go get`: it keeps the old pin's harness
  version. A pin is a release or, until BuildWarden 1.0.0, a pre-release,
  `vX.Y.Z-dev.N` or `-rc.N`. The workflow's `pin` job, which also runs weekly on
  `main`, fails a pull request to `main` whose pins name a commit or carry a
  `replace` line. A pull request to a program trunk (`program/componentization`)
  may also pin a commit of a specification that is not tagged yet, named in
  `SPECS`; the module then takes the harness from the same commit, by a
  `replace` line, as that may have no tag either. Tagging the harness or the
  specification on a later commit leaves such a pin good on the trunk. A tag of
  the harness on the pinned commit itself does not: Go then gives that commit by
  its tag, `make pin-specs` writes no `replace` line, and the `pin` job fails
  until the pin is written again. Name the tag in `SPECS` before the trunk goes
  to `main`. `SPECS=newest` pins each specification at its highest version,
  pre-releases included. `SPECS` also takes each of the ledger's ten directories
  by its name, and `ledger` for all ten; those at a commit are all at one. A
  move of other specifications leaves a pin at a commit where it is.
  `SPECS=latest` and `SPECS=newest` change nothing while one of the ten has no
  tag, and name it.

## Pull requests

1. Fork the repo and branch from `main`.
2. For a change that makes design decisions, open an issue or a draft PR that
   states the problem and the design first, so it can be agreed before the
   code. Dependency bumps, typo fixes and CI-only changes need none.
3. Run `make lint && make test` before pushing. Keep commits focused: one logical
   change per commit.
4. Open a PR against `main`. On a PR that changes code, CI runs lint, and builds
   and runs every test on Linux and Windows. CI has no macOS job: a change that can
   reach macOS is tested on a maintainer's Mac before it merges. A PR that changes only `docs/` (outside
   `docs/development/`) or top-level Markdown files runs tier 1 and, when it
   touches `docs/book/`, an mdBook build. The `ci-ok` check sums up the run. A
   maintainer signs off before merging.

## Cutting a release

1. Make sure `make test` passes on `main`. The release workflow runs tier 1
   against the previous `v*` tag without a suffix before it publishes; every
   push to `main` or a program trunk runs the same tier 1 (CI's `tier1` job),
   so a green head has already passed it. Run
   `make tier1 TIER1_BASE=<previous tag>` first to see what it will report.
   Run `make release-build` too: it compiles each
   program a release builds, for each release target, without cgo, as
   GoReleaser does (CI's `release` job runs it on every PR that changes code).
   A release ships no driver: `warden` downloads them from the driver registry.
   A released `warden` takes no driver that is a pre-release.
2. Tag the commit and push the tag: `git tag v0.x.y && git push origin v0.x.y`.
3. GoReleaser, run by GitHub Actions, builds and publishes the binaries.

A release without a suffix is cut from `main` by a maintainer, as above.
Until BuildWarden 1.0.0 a maintainer may also tag pre-releases, `vX.Y.Z-dev.N` or
`-rc.N`, when a consumer's pin needs one, on `main` or, while the componentization
program runs, on its program trunk. X.Y.Z is the next minor after the latest
release without a suffix (`v0.1.0` when there is none). Each publishes as a GitHub
pre-release that never becomes Latest, and is never moved or deleted.

## Security

Report security issues as described in
[`SECURITY.md`](https://github.com/buildwarden/buildwarden/blob/main/SECURITY.md).
Do **not** open a public GitHub issue for them.

## License

See the [LICENSE](https://github.com/buildwarden/buildwarden/blob/main/LICENSE) file for details.
