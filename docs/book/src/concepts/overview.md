# How It Works

This page describes each core component as pseudocode: what it does, in what
order, and what it talks to. It is kept in step with the code: a change to a component's flow updates its
pseudocode here in the same change, so you can read how a build runs without reading
the source. [Architecture](./architecture.md) has the topology diagrams and the
endpoint tables.

## The shape of a build

```
  HOST                                              BUILD ENVIRONMENT
  warden (orchestrator)                             (container or VM)
    |-- collector  <==== tunnel ====  relay  <====  warden-io initialize
    |   serves inputs,                 the only       fetches every input,
    |   lands outputs                  network path   runs the build script
    '-- driver: isolate, deliver warden-io, start (then only watches)
```

Three rules hold for every driver (the full model is
[`docs/development/bootstrap.md`](https://github.com/buildwarden/buildwarden/blob/main/docs/development/bootstrap.md)):

1. The build environment is isolated before any of its code runs.
2. The host delivers exactly one thing into it: the `warden-io` executable.
3. After starting it, the host does nothing inside it. Everything else (the CA,
   the build script, your files) comes through the relay, which records it.

## warden build (orchestrator, `cmd/warden` and `internal/`)

```
warden build [directory]:
    load warden's own configuration from the one config file (--config,
        found by a scan of the raw arguments, else WARDEN_CONFIG, else
        ./warden.toml if it exists, else none; a named file that cannot
        be read is an error, and so is a ./warden.toml that is not a
        regular file or that gives more than 1 MiB)
                                            # the driver may be named in it
    a bad [drivers] install, or the driver named container: an error
                                            # it is finch, podman, docker now
    find(name) := a path as given, else warden-driver-<name> on PATH in
              PATH's order, else in the folder of warden driver install,
              else beside warden
    listed(name) := the first configured registry's file that has the name
              (WARDEN_REGISTRIES, else BuildWarden's), read now: its newest
              entry for this host that warden can install, or the version
              asked for. Not read, and none is there, when [drivers] install
              or WARDEN_DRIVER_INSTALL is never, or under sudo. A registry
              that fails is an error: nothing is tried in its place
    guest := --guest (found by the same scan), WARDEN_GUEST or [runtime]
              guest, as [vm:|container:]<os>[/<arch>], else none
    named := --driver (found by the same scan), WARDEN_DRIVER or
              [runtime] driver (in the config file a name, never a path),
              a name also as <name>@<version>, else none
    if named:
        driver := find(named), else listed(named); neither is an error, and
            so is a found one of another version than asked for
        d := driver.describe, or the entry  # what it is; the flags it takes
        guest := guest, else the first of d.guests
        refuse unless d fits guest          # a build and a shell only
    else:
        guest := guest, else vm:<this host's platform>
        for each name of the preference list, in order:
                                            # WARDEN_DRIVER_PREFER, else
                                            # [drivers.guest.<os>] prefer,
                                            # else [drivers] prefer, else vz,
                                            # hyperv, firecracker, qemu,
                                            # finch, podman, docker
            driver := find(name); d := driver.describe
            stop with an error if describe fails
            take the first that fits guest; none after it is looked up
        none fits: go through the list again, over the names not found:
            driver := listed(name); d := the entry
            take the first that fits guest; none after it is read
        none fits: an error with every candidate's reason, and what to
            install here where that is known
    fits := installed, or listed, for this platform, the guest is one of
            d.guests, a contract version in common, and all of d.external
            there (programs on PATH, Windows services registered)
    print the driver, the guest and where each came from
                                            # no later failure changes them
    finch, podman or docker with a setting of the old container driver:
        an error that names each and what to write for it
    the driver is only listed: install it   # build, shell, setup and image
                                            # prepare; as warden driver install
        lock the folder; one is there now, another warden's: use that
        download beside its place; the digest must be the entry's, and what
            describe says the entry's; else delete it, and an error
        move it into place; unlock; find(name) again
    parse the command line: warden's flags, and the driver's declared
        flags, whose values are passed on unread; a flag neither declares
        is refused, and so is a line whose parsed --driver, --config or
        --guest is not the scanned one
    refuse a [directory] that is a file; the context := it, else the
        working directory
    input := the highest of these that sets dockerfile, script or image,
        alone: the flags; WARDEN_DOCKERFILE, WARDEN_SCRIPT and
        WARDEN_IMAGE; [build.driver.<driver>]; [build.guest.<os>];
        [build]. None is an error: no file is looked for
        refuse a dockerfile with a script or an image, an image alone, a
            dockerfile in a vm: guest, a file that is missing
        image := the input's, or its Containerfile's FROM; a container:
            guest needs one, not scratch, shaped like an image reference
        print the input, where it was set, and the lower levels not used
    req := resolve warden's flags and config (output dir, capture, ...)
    req.UpstreamCACerts := the valid PEM certificates under each
           upstream CA path (WARDEN_UPSTREAM_CA_CERTS, else [relay]
           upstream_ca_certs), read once, before any driver work; each
           skip and each path's count logged; a path that is missing,
           unreadable or gives none is an error. A malformed certificate,
           here or below, is what malformed_ca_certs says: an error that
           names each ("refuse", the default), left out with a line
           ("skip"), or sent as it is ("allow"). A well-formed one that
           Go's parser cannot read is left out with its reason
    req.HostRoots := unless system_ca_bundle is false, the host's CA
           certificates that it trusts for TLS (driver/hostroots), read
           before anything is created; none is an error. Where Windows
           has no list to check them against, system_ca_unchecked: a
           warning ("warn", the default) or an error ("stop")
    VM drivers (a vm: guest): req.BuildLink := --build-link, else
                [vm] build_link (checked as the file loads), else
                100.127.255.252/30, disjoint from BuildWarden's own ranges;
                req.DNS := [vm] dns (checked as the file loads), else none
                req.UpstreamAllow := [vm] upstream_allow (checked here,
                against the build link too), printed when there is one,
                else none
    req.TrailingDownloadTimeout := [relay] trailing_download_timeout_seconds
                (checked as the file loads), printed when it is not 0
    VM drivers: the image (Images by name, in the contract)
        listed := the images d lists for the guest's system
        name := the input's image when listed has it exactly, else d's
            default for a build that names none
        no name: a value that is no path and no file is an error with the
            names it could be; else the image is that file, or none
        a name: ready := probe `driver image-prepare` for the build: the
            prepared file, or none; none with preparing off is an error
    probe `driver run`, with the image, or told that it is still to come
                                            # the driver reads and checks its
                                            # own flags and keys, then the
                                            # guest asked for against the ones
                                            # it lists (DRV-84), then makes
                                            # its preflight
    a name that is not ready, or --auto-update: `driver image-prepare` for
        the build, which downloads it; Ctrl-C ends it and the build
    the image := the prepared file; a default is not named to the driver
    lock build-<driver>-<id>; write the build record beside the lock
    write <output>/driver.json
    script := the input's script, as it is, or
              translate(its Containerfile, context)     # see Translator
    if script was translated: keep both under <output>/inputs/   # ORCH-02
    # --timeout counts from here
    start `driver run`; send start{id, claim token, script, the image (in
        image for a vm: guest, in base_image for a container: one),
        state file, the config file's path, the driver's flags, ...}
    <- relay-started{claim address, environment, build link, resolvers}
    session := StartSession(output dir, context, script, the guest's OS)
    session.ClaimRelay(claim address, claim token, the driver's values)
    -> claimed
    <- environment-started
    session.Wait()      # completion, a failure, SIGINT or SIGTERM, or the
                        # driver's `exited` (a relay exit at once, a build
                        # exit after 10 s). The end of the connection to the
                        # relay gives the driver 10 s to say why, with
                        # `failed` or `exited`: a driver that cannot go on
                        # stops its relay before its last message
    -> stop; <- stopped                     # the driver tears down
    a driver that died or would not stop within [build] teardown_timeout:
        kill it, `driver reap <id>` with the record's values
    remove the stage directory, the record and the lock
    finalize output (optional zstd); print the result; exit with the build
        script's exit code
```

Each driver's `run` follows the same skeleton, in a process of its own:
each driver is a binary, `warden-driver-<name>`. Only the marked steps differ per driver.

```
run (one process per build):
    <- start
    read its own configuration: its flags from start, the two existing
        variables, its keys from the config file start names (its own
        table, then [driver] for a common key), with warden's
        precedence                                             # the kit
    write the state file, if reap will need more than the ID   # per driver
    resolve the relay and the environment's image              # per driver
    VM drivers: refuse a build link a host interface holds, and a launcher
                asset whose link-channel stamp is missing or old
    relay := start the relay, unconfigured, with the claim token # per driver
    -> relay-started; wait for claimed, which also says that the
        relay's certificate is <output>/ca.cert.pem
    isolate the build environment                          # per driver
    deliver warden-io into it                              # per driver
    start it                                               # per driver
    -> environment-started; wait for stop or the end of input
    write relay.log and console.log; teardown, even with stdout and
        stderr closed
    -> stopped
```

The other commands run the driver once each and exit: `doctor`, `setup`,
`image prepare`, `image list` and `image verify`,
`clean`, which probes the driver's `clean`, then runs `reap` for every
dead build from its record and the driver's `clean` with the live builds'
IDs as `keep_ids`, `shell`, which runs a build in mode shell and then the
driver's `attach`, and `warden <name> ...`, a driver's own commands. Each
takes the driver a build would, except that a named driver need not fit a
guest there, and finds it by the same lookup: a path as given, else `PATH`,
else the folder of `warden driver install`, else beside warden (`warden driver
list` shows it, and `warden driver which` the choice). `setup` and `image prepare`
install one that is not there, as a build does; `doctor` stops and says what a
build would install, and `clean` with none installed that fits has nothing to
call. `warden <name>` names its driver itself, and `image list` and `image
verify` ask every installed one.

## Session and collector (`driver/session.go`, `collector/`)

The host side of one build, the same for every driver.

```
StartSession(cfg):
    collector := new collector(
        output dir,
        build script      -> GET /v1/build-script
        bootstrap config  -> GET /v1/bootstrap   ({"version":1,"trust":{"mode":...}})
        build context     -> GET /v1/context/<path>
    )

ClaimRelay(addr, token, link, oldRelayFix):
    write <output>/upstream-roots.pem: the CA certificates sent below, each
        under a comment, and the host's and the configured that are not
        sent, with the reason
    tunnel := POST addr/v1/tunnel           # host dials the relay, never the reverse
    serve collector over tunnel (HTTP/2)
    identity := POST addr/v1/claim {collector URL = the tunnel, token, capture mode,
                                    upstream_ca_certs = the host's and the
                                      configured CA certificates, or null,
                                    environment record,
                                    build_link {prefix, relay, guest} when given,
                                    upstream_dns = req.DNS when given,
                                    upstream_allow = req.UpstreamAllow when given,
                                    trailing_download_timeout_seconds =
                                      req.TrailingDownloadTimeout when not 0}
        a relay that refuses upstream_allow as unknown (it does not refuse
        private addresses): a fix that removes the setting, and no second
        claim without it
        a relay that refuses trailing_download_timeout_seconds as unknown (it
        waits for no download at the completion): the same, for its setting
        a relay that refuses any other field as unknown (it predates build_link or
        upstream_dns): a fix naming oldRelayFix
    # the relay answers only once its build segment is configured
    wait for the relay's POST /v1/ready
    write identity.CACert to <output>/ca.cert.pem, in place of an earlier
        build's: a driver that needs it reads it there after `claimed`

collector, for the life of the build:
    PUT  /v1/ledger, /v1/artifacts/*, /v1/captures/*, /v1/environment  -> land on disk
    POST /v1/output       -> append to build-output.log (and tee to your terminal)
    POST /v1/heartbeat    -> note the guest is alive
    POST /v1/complete     -> record the exit code; Wait returns

Wait():
    return when /v1/complete arrives (exit code 0 => success)
    fail if the guest stops heartbeating, or the tunnel drops
```

## Translator (`driver/script`)

A Containerfile, which only a container guest takes, becomes a shell script on
the host, because translating needs the build context.

```
translate(containerfile, context):
    for each instruction:
        FROM x       -> the image it runs in (one stage only)
        RUN cmd      -> cmd
        ENV k=v      -> export k="v"            ($VAR expands, as in Docker)
        ARG k=v      -> : ${k:=v}; export k
        WORKDIR d    -> mkdir -p d; cd d
        COPY src dst -> expand src against the context ON THE HOST
                        (files, directories, globs; .git skipped), then for each
                        file: warden-io fetch <context path> -o <destination>
        USER, SHELL, ADD, a second FROM -> error before anything boots
        EXPOSE, CMD, ENTRYPOINT, LABEL, ... -> ignored
```

Each `warden-io fetch` in the script pulls one file through the relay, which
records its bytes.

## Container drivers

The flow of the container drivers, `finch`, `podman` and `docker`, as pseudocode, is in their own repository:
[How it works](https://github.com/buildwarden/buildwarden-driver-container/blob/main/docs/how-it-works.md), in buildwarden/buildwarden-driver-container, where the
drivers are developed.

<!-- The vz driver's docs/how-it-works.md links this section by its former title. -->
<a id="vm-drivers-driverqemu-driverhyperv-drivervz-driverfirecracker"></a>

## VM drivers

The VM drivers are developed in their own repositories, whose documents have
their `run` and `reap`: [vz](https://github.com/buildwarden/buildwarden-driver-vz/blob/main/docs/how-it-works.md),
[hyperv](https://github.com/buildwarden/buildwarden-driver-hyperv/blob/main/docs/driver.md#a-build),
[firecracker](https://github.com/buildwarden/buildwarden-driver-firecracker/blob/main/docs/driver.md) and
[qemu](https://github.com/buildwarden/buildwarden-driver-qemu/blob/main/docs/driver.md#how-it-works).
These are the steps they share, most of them the kit's (`driver/`).

```
before anything boots:
    refuse a build link that holds a host interface address
    check the link-channel stamp of a launcher that is not made for this build,
    such as a prepared image's; missing or old -> a fix naming its rebuild

the relay's resolvers (driver/resolvers), before any VM:
    [vm] dns set -> Check: every entry passes the driver's rule, in order,
                    used exclusively; the first that fails refuses the build
    unset        -> Select(the host's list, the driver's rule): the ones that
                    pass, in order; none -> a fix naming each excluded server,
                    an off-host DNS server and [vm] dns
    the claim carries that list as upstream_dns
        driver       host source                     excluded
        hyperv       the IPv4 DNS servers of the     loopback, link-local, host
                     lowest-metric default route's   addresses, the NAT prefix,
                     interface                       the build link
        firecracker  /etc/resolv.conf, or resolved's loopback, link-local, host
                     upstreams behind its stub       addresses, the build link
        qemu         /etc/resolv.conf (macOS or      loopback, link-local,
                     Linux)                          10.0.2.0/24, the build link
        vz           the Mac's /etc/resolv.conf      loopback, link-local, the
                                                     build link

the relay (driver/relaysource): the entry of its shape in relay_source, copied
    into the build's work directory and checked as relay_verify says
    size := the relay VM's memory and CPUs, from the keys and the release
    boot it with its claim token; warden claims it with the build link and the
    resolvers

isolate:   the build VM's only network interface leads to the relay
           (QEMU socket pair, Hyper-V private switch, VZ socketpair,
            Firecracker: a TAP on the slot's host bridge, whose only other
            port is the relay and which drops every frame bound for the host)

deliver:   Linux guest   -> cloud-init CIDATA disk carrying warden-io
                            (Firecracker: a read-only drive beside a per-build
                             raw rootfs copy, or, with no image, warden-io
                             appended to a launcher-only initramfs)
           Windows guest -> WARDEN seed disk carrying warden-io.exe and warden-run.ps1
           macOS (VZ)    -> warden-io baked into the prepared image (a known deviation)

address:   the guest takes the build link per build, nothing baked:
           Linux seeded guests (cloud-init network-config)
                      -> rendered from the link
           Windows    -> the relay's DHCP lease alone: warden-run.ps1 runs
                      initialize --gateway=<relay> with no --ip; no lease ->
                      the relay wait fails naming the NIC's address and origin
           direct boot (qemu, firecracker) -> udhcpc takes the relay's lease;
                      it must agree with warden.link_ip / warden.link_gw on the
                      kernel command line (else stop); no lease -> the keys;
                      neither -> stop
           macOS (VZ) -> warden-boot takes the relay's DHCP lease

start:     boot the VM. Its launcher runs warden-io initialize:
           Linux   -> cloud-init runcmd (Firecracker: ending in reboot -f), or
                      the direct-boot launcher's exec of initialize
           Windows -> the warden-run startup task in the prepared image
           macOS   -> a launchd daemon; before the boot, with the relay
                      claimed, the driver writes the relay's CA into macOS's
                      trust settings on the build's copy of the disk

watch:     wait for the session's completion
           firecracker: the build VM's process exiting allows a 10 s grace for
                        the completion; the relay VM's exiting fails at once
```

## warden-io initialize (`cmd/warden-io`)

The only program the host puts in the build environment. It sets the
environment up from the relay, then runs your build.

```
initialize --gateway=<relay> [--ip=<static>] [--workdir=<dir>] [--hold]:
    stop at an unknown argument, a flag without its value, no gateway or one
        that is no IPv4 address, --ip on Linux and macOS, or on Windows an
        --ip that is none
    point DNS (and with --ip, on Windows, the address and route) at the relay;
        stop if a file or a setting does not take it, reported as below
    wait for GET http://<relay>:8300/health, 60 s at most

    a step from the network's to the script's that fails stops the build. Once
        the relay has answered (a failed network step waits for that too), its
        line goes to POST http://<relay>:8300/v1/output, then
        POST http://<relay>:8300/v1/complete?code=1 (not with --hold); exit 1.
        A relay that never answers is told nothing: the line is on the
        guest's console alone

    ca  := GET http://artifacts/ca.pem
    cfg := GET http://artifacts/bootstrap     # 404 or empty => empty config
    reject cfg if it has an unknown version, field or value, a name in another
        case or twice, or anything after it

    install the CA as a system root, and check that it is one:
        exclusive (what warden sends to Linux guests) -> the warden CA becomes
            the ONLY root in every bundle the system has. The distribution's
            roots stay out: by a hook of update-ca-certificates, which drops
            every other root, or by p11-kit's configuration for
            update-ca-trust, which still takes those that the build or its
            image adds. macOS and Windows -> stop
        append (the others) -> add it to the existing roots. On macOS the
            driver has made the CA trusted before the guest started: check
            that the system trusts it, or stop; change no trust setting; then
            add it to the System keychain and /etc/ssl/cert.pem

    baseline, always (from the CA alone, in the forms the relay serves it):
        /etc/warden/certs.jks            Java truststore, saved as served:
                                         GET http://artifacts/ca.jks
                                         (not 200, or cut short -> stop)
        /etc/bazel.bazelrc               points Bazel's JVM at it
        MAVEN_OPTS, GRADLE_OPTS          point Maven and Gradle at it
        SSL_CERT_FILE, REQUESTS_CA_BUNDLE, NODE_EXTRA_CA_CERTS, PIP_CERT,
        CURL_CA_BUNDLE, CARGO_HTTP_CAINFO, NIX_SSL_CERT_FILE, HEX_CACERTS_PATH
                                         the system CA bundle
        UV_NATIVE_TLS=1, SOURCE_DATE_EPOCH=0

    mkdir and cd into the workdir
    if --hold: write the environment to /etc/warden/shell.env and wait forever

    script := GET http://artifacts/build-script
    run script, with warden-io on PATH:
        stdout/stderr -> your console, and POST :8300/v1/output in chunks
        every 2s      -> GET http://artifacts/heartbeat
    POST http://artifacts/exit?code=<script's exit code>
    exit with that code
```

Your script's own `ENV` lines override any baseline variable. The other
subcommands are what the script calls: `warden-io fetch <path> -o <dest>` (a
context file from `http://cwd/<path>`) and `warden-io post <file>` (an artifact
to `http://artifacts/<name>`).

## Relay

The relay is a program of its own repository,
[buildwarden-relay](https://github.com/buildwarden/buildwarden-relay), whose
[`docs/running.md`](https://github.com/buildwarden/buildwarden-relay/blob/main/docs/running.md)
says how it is launched and what it answers. This is its part in a build.

```
relay --mode=container|vm:
    accept ONE claim on :8301:
        open the tunnel; take the config; invalid -> 400, still claimable
        configure the build segment:
            vm:        build_link -> refuse (400, still claimable) if another
                                     interface holds an address or route in it;
                                     give the build interface the relay's
                                     address; serve DHCP on that interface: one
                                     fixed lease (guest, mask, relay as router
                                     and DNS, infinite)
            container: its container's one address; build_link -> 400
        serve DNS (:53), HTTP (:80), HTTPS (:443) and the control plane (:8300)
            on the relay's build address only, none on an upstream interface
            (GUEST-57)
        the resolvers are the claim's upstream_dns, fixed for the build
        generate the per-build MITM CA and the ledger key; return both; sign the
        environment record as the first ledger record; POST /v1/ready to the
        collector
    stop listening for claims

    for each guest request:
        DNS: artifacts, cwd -> the relay itself; anything else -> the resolvers,
             asked in order (the next when one does not answer), recorded
        http://artifacts/
            /ca.pem, /bootstrap, /build-script -> serve (pulled from the collector;
                                                  bootstrap and script recorded)
            /ca.jks, /ca.p12 -> the CA as Java and PKCS #12 trust stores (not recorded)
            /ca.crl    -> the CA's empty CRL, which every leaf names (not recorded)
            /heartbeat -> forward to the collector
            /exit      -> wait for downloads still running as the claim's
                          trailing_download_timeout_seconds says (without it,
                          not at all); flush the ledger; POST /v1/complete
            POST /<name> -> stream the artifact to the collector, recorded
        http://cwd/<path> -> the context file from the collector, recorded
        anything else -> proxy upstream (HTTPS through the MITM CA), recorded;
                         captures streamed to the collector. In vm mode an
                         address in the build link is refused, and so is a
                         private or local one that the claim's upstream_allow
                         does not list

    the ledger is streamed to the collector as it is written, so even a relay
    that dies mid-build leaves a verifiable (truncated) ledger
```

The VM drivers boot the relay's own VM image, whose init takes only the values a
claim cannot bring: its upstream address and its claim token
([The appliance](https://github.com/buildwarden/buildwarden-relay/blob/main/docs/running.md#the-appliance)).
