#!/usr/bin/env bash
# Integration test: validates warden builds produce correct ledgers.
# Run: make integration-test
# Requires: a working container runtime and the network. The builds run with the
# released separate driver of that runtime, which this script installs:
# INTEGRATION_DRIVER names it with its version. The Makefile holds the default;
# another is make integration-test INTEGRATION_DRIVER=finch@1.0.0-dev.1.
set -euo pipefail

WARDEN="${WARDEN:-./dist/warden}"   # make build writes dist/warden
: "${INTEGRATION_DRIVER:?name the driver to build with, as docker@1.0.0-dev.1, or run make integration-test}"
DRIVER="${INTEGRATION_DRIVER%@*}"   # finch, podman or docker
PASS=0
FAIL=0

red()   { printf '\033[31m%s\033[0m\n' "$*"; }
green() { printf '\033[32m%s\033[0m\n' "$*"; }
bold()  { printf '\033[1m%s\033[0m\n' "$*"; }

assert_grep() {
    local desc="$1" pattern="$2" file="$3"
    if grep -qE "$pattern" "$file"; then
        green "  ✓ $desc"
        PASS=$((PASS + 1))
    else
        red "  ✗ $desc (pattern: $pattern)"
        FAIL=$((FAIL + 1))
    fi
}

assert_no_grep() {
    local desc="$1" pattern="$2" file="$3"
    if ! grep -qE "$pattern" "$file"; then
        green "  ✓ $desc"
        PASS=$((PASS + 1))
    else
        red "  ✗ $desc (unexpected match: $pattern)"
        FAIL=$((FAIL + 1))
    fi
}

# The build's last line is "warden: build SUCCEEDED (output: <dir>)".
extract_output_dir() {
    sed 's/\x1b\[[0-9;]*m//g' | sed -n 's/.*build SUCCEEDED (output: \(.*\))$/\1/p' | tail -1
}

# ─── Build warden ───────────────────────────────────────────────────────────

bold "Building warden..."
make build

# Absolute: the runtime cases below run warden from other directories.
WARDEN="$(cd "$(dirname "$WARDEN")" && pwd)/$(basename "$WARDEN")"
REPO="$PWD"

# The driver goes to a folder of this run's own, where warden then finds it by
# its name: the drivers the caller has are neither replaced nor used. No case
# downloads another.
WARDEN_DRIVER_DIR=$(mktemp -d)
trap 'rm -rf "$WARDEN_DRIVER_DIR"' EXIT
export WARDEN_DRIVER_DIR
bold "Installing the driver $INTEGRATION_DRIVER..."
"$WARDEN" driver install "$INTEGRATION_DRIVER"
export WARDEN_DRIVER_INSTALL=never

# ─── Test 0: the old container driver's settings are refused, not run ───────

bold ""
bold "━━━ Test 0: [runtime] cli, WARDEN_CTR_CLI and --runtime are refused ━━━"

# The settings that named a runtime for the old container driver. A project that
# ships a program and names it as the container runtime. The
# program leaves a marker when it is run. A home of its own keeps the caller's
# config file and cache out of these cases.
RT_PROJECT=$(mktemp -d)
RT_HOME=$(mktemp -d)
RT_MARKER="$RT_HOME/ran"
printf 'FROM alpine\n' > "$RT_PROJECT/Dockerfile"
printf '#!/bin/sh\necho ran >> "%s"\n' "$RT_MARKER" > "$RT_PROJECT/rt"
chmod +x "$RT_PROJECT/rt"

# rt_warden [VAR=value ...] <warden arguments>: runs warden in the project;
# its output is in RT_OUT and its exit code in RT_RC. Only a build of finch,
# podman or docker refuses these settings, so one is named: with none named, warden
# takes the first that fits this host. A case may name another with --driver,
# or none with WARDEN_DRIVER= (empty counts as unset).
rt_warden() {
    local env=()
    while [ $# -gt 0 ] && [[ "$1" == *=* ]]; do
        env+=("$1")
        shift
    done
    RT_RC=0
    RT_OUT=$(cd "$RT_PROJECT" && env -u WARDEN_CTR_CLI -u WARDEN_SCRIPT -u WARDEN_IMAGE WARDEN_DRIVER="$DRIVER" \
        HOME="$RT_HOME" USERPROFILE="$RT_HOME" WARDEN_DOCKERFILE=Dockerfile ${env[@]+"${env[@]}"} \
        "$WARDEN" "$@" 2>&1) || RT_RC=$?
}

rt_result() {
    local desc="$1" ok="$2"
    if [ "$ok" = yes ]; then
        green "  ✓ $desc"
        PASS=$((PASS + 1))
    else
        red "  ✗ $desc (exit $RT_RC)"
        echo "$RT_OUT" | tail -5
        FAIL=$((FAIL + 1))
    fi
    rm -rf "$RT_MARKER" "$RT_PROJECT/warden-output"
}

# The command exits 1 with a fix, the shipped program was not run, and no
# output directory was made.
assert_runtime_refused() {
    local desc="$1" ok=no
    if [ -e "$RT_MARKER" ]; then
        desc="$desc: the program was run"
    fi
    if [ "$RT_RC" -eq 1 ] && grep -q 'To fix:' <<<"$RT_OUT" &&
        [ ! -e "$RT_MARKER" ] && [ ! -e "$RT_PROJECT/warden-output" ]; then
        ok=yes
    fi
    rt_result "$desc" "$ok"
}

# The shipped program was not run and its key not read: the key was the
# old container driver's, and another driver is selected (Behaviour 13). That
# driver is not installed here, which is why the command exits 1 and all that
# its error is about.
assert_runtime_ignored() {
    local desc="$1" driver="$2" ok=no
    if [ -e "$RT_MARKER" ]; then
        desc="$desc: the program was run"
    elif [ "$RT_RC" -eq 1 ] && grep -qF "driver \"$driver\" is not installed" <<<"$RT_OUT" &&
        ! grep -qF './rt' <<<"$RT_OUT"; then
        ok=yes
    fi
    rt_result "$desc" "$ok"
}

bold "  A program the project ships, named by its warden.toml:"
printf '[runtime]\ncli = "./rt"\n' > "$RT_PROJECT/warden.toml"
for cmd in build clean doctor; do
    rt_warden "$cmd"
    assert_runtime_refused "warden $cmd refuses cli = \"./rt\" and does not run it"
done
rt_warden clean --driver qemu
assert_runtime_ignored "warden clean --driver qemu does not read it and does not run it" qemu

printf '[runtime]\ncli = "./rt"\ndriver = "qemu"\n' > "$RT_PROJECT/warden.toml"
# Without the variable, which outranks the file's driver.
rt_warden WARDEN_DRIVER= clean
assert_runtime_ignored "warden clean beside driver = \"qemu\" does not read it and does not run it" qemu

bold "  A program named by the flag or the variable:"
rm -f "$RT_PROJECT/warden.toml"
rt_warden doctor --runtime "$RT_PROJECT/rt"
assert_runtime_refused "warden doctor refuses the program's path in --runtime"
rt_warden WARDEN_CTR_CLI="$RT_PROJECT/rt" doctor
assert_runtime_refused "warden doctor refuses the program's path in WARDEN_CTR_CLI"

printf '[runtime]\ncli = "./rt"\n' > "$RT_PROJECT/warden.toml"
rt_warden clean --driver hyperv
assert_runtime_ignored "warden clean --driver hyperv ignores the file's value" hyperv

rm -rf "$RT_PROJECT" "$RT_HOME"

# ─── Test 0b: one config file, chosen by whoever runs warden ────────────────

bold ""
bold "━━━ Test 0b: the config file is --config, else WARDEN_CONFIG, else ./warden.toml ━━━"

# A project whose warden.toml asks for output_dir = "from-repo", and a home
# of its own. Each case runs in the project with HOME set to that home and
# without the caller's WARDEN_CONFIG, CA paths or relay image.
CFG_PROJECT=$(mktemp -d)
CFG_HOME=$(mktemp -d)
CFG_ELSEWHERE=$(mktemp -d)
printf 'FROM alpine\n' > "$CFG_PROJECT/Dockerfile"
printf '[build]\noutput_dir = "from-repo"\n' > "$CFG_PROJECT/warden.toml"

# cfg_warden [VAR=value ...] <warden arguments>: its output is in CFG_OUT and
# its exit code in CFG_RC. The variables name the project's Dockerfile as what to
# build, and the driver under test: without a name warden takes the first that fits this host.
cfg_warden() {
    local env=()
    while [ $# -gt 0 ] && [[ "$1" == *=* ]]; do
        env+=("$1")
        shift
    done
    CFG_RC=0
    CFG_OUT=$(cd "$CFG_PROJECT" && env -u WARDEN_CONFIG -u WARDEN_UPSTREAM_CA_CERTS \
        -u WARDEN_RELAY_IMAGE -u WARDEN_SCRIPT -u WARDEN_IMAGE \
        WARDEN_DOCKERFILE=Dockerfile WARDEN_DRIVER="$DRIVER" HOME="$CFG_HOME" USERPROFILE="$CFG_HOME" \
        ${env[@]+"${env[@]}"} "$WARDEN" "$@" 2>&1) || CFG_RC=$?
}

# cfg_expect <desc> <exit code> [pattern]: the last cfg_warden exited so,
# its output matches the pattern, and no output directory was made in the
# project when it failed.
cfg_expect() {
    local desc="$1" rc="$2" pattern="${3:-}" ok=yes
    [ "$CFG_RC" -eq "$rc" ] || ok=no
    grep -qE -- "$pattern" <<<"$CFG_OUT" || ok=no
    if [ "$rc" -ne 0 ] && { [ -e "$CFG_PROJECT/from-repo" ] ||
        [ -e "$CFG_PROJECT/warden-output" ]; }; then
        ok=no
        desc="$desc: an output directory was made"
    fi
    if [ "$ok" = yes ]; then
        green "  ✓ $desc"
        PASS=$((PASS + 1))
    else
        red "  ✗ $desc (exit $CFG_RC)"
        echo "$CFG_OUT" | tail -5
        FAIL=$((FAIL + 1))
    fi
    rm -rf "$CFG_PROJECT/from-repo" "$CFG_PROJECT/warden-output"
}

bold "  doctor names the file it read:"
printf '[build]\noutput_dir = "from-named"\n' > "$CFG_ELSEWHERE/named.toml"
cfg_warden doctor --config "$CFG_ELSEWHERE/named.toml"
cfg_expect "warden doctor --config: the first line names that file" 0 \
    "^config: $CFG_ELSEWHERE/named.toml \(--config\)"
cfg_warden WARDEN_CONFIG="$CFG_ELSEWHERE/named.toml" doctor
cfg_expect "warden doctor with WARDEN_CONFIG: the first line names that file" 0 \
    "^config: $CFG_ELSEWHERE/named.toml \(WARDEN_CONFIG\)"
cfg_warden doctor
cfg_expect "warden doctor: the first line names ./warden.toml" 0 \
    "^config: $CFG_PROJECT/warden.toml \(found in the working directory\)"

bold "  A named file that cannot be read is an error, and nothing else is tried:"
for cmd in build clean doctor; do
    cfg_warden "$cmd" --config /nonexistent
    cfg_expect "warden $cmd --config /nonexistent exits 1" 1 'To fix:'
done
cfg_warden build --config ""
cfg_expect "warden build --config \"\" exits 1 and makes no from-repo" 1 'To fix:'

# TRANSITIONAL(one-config-file): removed with cmd/warden/config_former.go, in
# the change that prepares 1.0.
bold "  ~/.config/warden/config.toml is no longer read, and says so:"
mkdir -p "$CFG_HOME/.config/warden"
printf '[output]\nverbose = false\n' > "$CFG_HOME/.config/warden/config.toml"
for cmd in build clean doctor; do
    cfg_warden "$cmd"
    cfg_expect "warden $cmd exits 1 naming it" 1 \
        "$CFG_HOME/.config/warden/config.toml is no longer read"
done
cfg_warden WARDEN_CONFIG="$CFG_HOME/.config/warden/config.toml" doctor
cfg_expect "warden doctor passes with WARDEN_CONFIG naming it" 0 '^ok$'
rm -rf "$CFG_HOME/.config"

bold "  A relay image shaped like an option is refused:"
printf '[driver.%s]\nrelay_image = "--help"\n' "$DRIVER" > "$CFG_ELSEWHERE/image.toml"
cfg_warden build --config "$CFG_ELSEWHERE/image.toml"
cfg_expect "warden build exits 1 before any container exists" 1 \
    'relay_image in .* is "--help": not an image reference'

bold "  Upstream CA paths:"
CA_DIR="$CFG_ELSEWHERE/roots"
mkdir -p "$CA_DIR"
openssl req -x509 -newkey rsa:2048 -nodes -subj /CN=warden-integ-a -days 2 \
    -keyout "$CFG_ELSEWHERE/a.key" -out "$CA_DIR/a.pem" 2>/dev/null
openssl req -x509 -newkey rsa:2048 -nodes -subj /CN=warden-integ-b -days 2 \
    -keyout "$CFG_ELSEWHERE/b.key" -out "$CFG_ELSEWHERE/b.crt" 2>/dev/null
cat "$CFG_ELSEWHERE/b.crt" "$CFG_ELSEWHERE/b.key" > "$CA_DIR/b.pem"
openssl x509 -in "$CFG_ELSEWHERE/b.crt" -outform der -out "$CA_DIR/c.cer"
printf 'not a certificate\n' > "$CFG_ELSEWHERE/notes.pem"
printf '[relay]\nupstream_ca_certs = ["%s"]\n' "$CFG_ELSEWHERE/notes.pem" \
    > "$CFG_ELSEWHERE/nocert.toml"
cfg_warden build --config "$CFG_ELSEWHERE/nocert.toml"
cfg_expect "a path with no certificate: warden build exits 1" 1 \
    "upstream CA path $CFG_ELSEWHERE/notes.pem .* gives no certificate to send"
cfg_warden doctor --config "$CFG_ELSEWHERE/nocert.toml"
cfg_expect "a path with no certificate: warden doctor exits 1 naming it" 1 \
    "^upstream CA: BLOCKED: upstream CA path $CFG_ELSEWHERE/notes.pem"
cfg_warden clean --config "$CFG_ELSEWHERE/nocert.toml"
cfg_expect "a path with no certificate: warden clean exits 0" 0
printf '[relay]\nupstream_ca_certs = ["%s"]\n' "$CA_DIR" > "$CFG_ELSEWHERE/ca.toml"
CA_LINES=("warning: upstream CA $CA_DIR/b.pem: block 2 is a PRIVATE KEY and is not sent to the relay"
    "upstream CA $CA_DIR/c.cer: skipped: DER-encoded, and only PEM is read"
    "upstream CA $CA_DIR \(\[relay\] upstream_ca_certs\): 2 certificates to send from 2 files; 1 file skipped")
for line in "${CA_LINES[@]}"; do
    cfg_warden doctor --config "$CFG_ELSEWHERE/ca.toml"
    cfg_expect "a CA directory: warden doctor prints \"${line%%:*}...\"" 0 "^$line"
done

bold "  F9: a warden outside any source tree runs no go:"
F9_DIR=$(mktemp -d)
F9_BIN=$(mktemp -d)
cp "$WARDEN" "$F9_DIR/warden"
printf 'module github.com/buildwarden/buildwarden\n\ngo 1.26\n' > "$CFG_PROJECT/go.mod"
printf '#!/bin/sh\necho ran >> "%s/go-ran"\nexit 1\n' "$F9_BIN" > "$F9_BIN/go"
chmod +x "$F9_BIN/go"
F9_RC=0
F9_OUT=$(cd "$CFG_PROJECT" && env -u WARDEN_CONFIG -u WARDEN_RELAY_IMAGE WARDEN_DRIVER="$DRIVER" \
    HOME="$CFG_HOME" PATH="$F9_BIN:$PATH" "$F9_DIR/warden" build --dockerfile Dockerfile \
    --config "$CFG_ELSEWHERE/named.toml" . 2>&1) || F9_RC=$?
if [ "$F9_RC" -eq 0 ] && [ ! -e "$F9_BIN/go-ran" ]; then
    green "  ✓ the build succeeds, and the go first on PATH was not run"
    PASS=$((PASS + 1))
else
    red "  ✗ a warden outside its tree, in a repository that declares the module (exit $F9_RC)"
    echo "$F9_OUT" | tail -5
    FAIL=$((FAIL + 1))
fi
rm -rf "$F9_DIR" "$F9_BIN" "$CFG_PROJECT/go.mod" "$CFG_PROJECT/from-named"

# CFG_PROJECT, CFG_ELSEWHERE and CA_DIR are used by tests 1 and 2.
rm -rf "$CFG_HOME"

# ─── Test 1: Self-build ─────────────────────────────────────────────────────

bold ""
bold "━━━ Test 1: Self-build (COPY provenance + Go modules + artifact) ━━━"

# Built with the file WARDEN_CONFIG names, from the project of test 0b whose
# own warden.toml asks for output_dir = "from-repo". This build and the ones
# below are container builds, so they name the driver: warden's own choice is a
# virtual machine wherever one fits.
printf '[build]\noutput_dir = "/tmp/warden-integ-self"\n' > "$CFG_ELSEWHERE/self.toml"
BUILD_OUT=$(cd "$CFG_PROJECT" && env -u WARDEN_UPSTREAM_CA_CERTS \
    WARDEN_CONFIG="$CFG_ELSEWHERE/self.toml" "$WARDEN" build --driver "$DRIVER" --dockerfile "$REPO/Dockerfile" "$REPO" 2>&1) || true  # a failed build is reported below
OUTPUT_DIR=$(echo "$BUILD_OUT" | extract_output_dir)
if [ -z "$OUTPUT_DIR" ] || [ ! -d "$OUTPUT_DIR" ]; then
    red "FATAL: self-build failed"
    echo "$BUILD_OUT" | tail -10
    exit 1
fi

bold "  The config file WARDEN_CONFIG names:"
if [ "$OUTPUT_DIR" = /tmp/warden-integ-self ] && [ ! -e "$CFG_PROJECT/from-repo" ]; then
    green "  ✓ the output is where the named file says, and no from-repo was made"
    PASS=$((PASS + 1))
else
    red "  ✗ output in $OUTPUT_DIR; from-repo made: $(test -e "$CFG_PROJECT/from-repo" && echo yes || echo no)"
    FAIL=$((FAIL + 1))
fi

INSPECT=$($WARDEN inspect "$OUTPUT_DIR" 2>&1 | sed 's/\x1b\[[0-9;]*m//g')
INSPECT_FILE=$(mktemp)
echo "$INSPECT" > "$INSPECT_FILE"

bold "  Ledger integrity:"
assert_grep "All signatures valid" "All .* signatures valid" "$INSPECT_FILE"
assert_grep "All channels closed" "All channels closed" "$INSPECT_FILE"

bold "  Environment record:"
assert_grep "Environment entry" "ENVIRONMENT golang:" "$INSPECT_FILE"

bold "  COPY provenance (source files fetched via relay):"
assert_grep "go.mod via relay" "CONTEXT GET /go.mod" "$INSPECT_FILE"
assert_grep "go.sum via relay" "CONTEXT GET /go.sum" "$INSPECT_FILE"
assert_grep "main.go via relay" "CONTEXT GET /cmd/warden/main.go" "$INSPECT_FILE"
assert_grep "relay.go via relay" "CONTEXT GET /relay/relay.go" "$INSPECT_FILE"
assert_grep "ledger.go via relay" "CONTEXT GET /relay/ledger.go" "$INSPECT_FILE"
assert_grep "container.go via relay" "CONTEXT GET /driver/container/container.go" "$INSPECT_FILE"

bold "  Security:"
assert_no_grep "No .git leaked" "CONTEXT.*\.git/" "$INSPECT_FILE"
assert_no_grep "No .warden leaked" "CONTEXT.*\.warden/" "$INSPECT_FILE"

bold "  Artifacts:"
assert_grep "Warden binary posted" "ARTIFACT.*warden" "$INSPECT_FILE"
assert_grep "Relay binary posted" "ARTIFACT.*relay" "$INSPECT_FILE"

rm -f "$INSPECT_FILE"
green "  Output: $OUTPUT_DIR"

# ─── Test 2: Simple demo ────────────────────────────────────────────────────

bold ""
bold "━━━ Test 2: Simple demo (pip build + deterministic wheel artifact) ━━━"

# Built with the file --config names, which also gives test 0b's CA
# directory, from the project whose own warden.toml asks for "from-repo".
printf '[build]\noutput_dir = "/tmp/warden-integ-simple"\n[relay]\nupstream_ca_certs = ["%s"]\n' \
    "$CA_DIR" > "$CFG_ELSEWHERE/simple.toml"
BUILD_OUT=$(cd "$CFG_PROJECT" && env -u WARDEN_CONFIG -u WARDEN_UPSTREAM_CA_CERTS \
    "$WARDEN" build --driver "$DRIVER" --config "$CFG_ELSEWHERE/simple.toml" --dockerfile "$REPO/examples/Dockerfile.simple" "$REPO/examples" 2>&1) || true  # a failed build is reported below
OUTPUT_DIR=$(echo "$BUILD_OUT" | extract_output_dir)
if [ -z "$OUTPUT_DIR" ] || [ ! -d "$OUTPUT_DIR" ]; then
    red "FATAL: simple build failed"
    echo "$BUILD_OUT" | tail -10
    exit 1
fi

bold "  The config file --config names, and its upstream CA directory:"
BUILD_FILE=$(mktemp)
sed 's/\x1b\[[0-9;]*m//g' <<<"$BUILD_OUT" > "$BUILD_FILE"
assert_grep "the config: line names the file" \
    "^\[warden\] config: $CFG_ELSEWHERE/simple.toml \(--config\)" "$BUILD_FILE"
for line in "${CA_LINES[@]}"; do
    assert_grep "on stderr: ${line%%:*}..." "^\[warden\] $line" "$BUILD_FILE"
done
rm -f "$BUILD_FILE"
if [ "$OUTPUT_DIR" = /tmp/warden-integ-simple ] && [ ! -e "$CFG_PROJECT/from-repo" ]; then
    green "  ✓ the output is where the named file says, and no from-repo was made"
    PASS=$((PASS + 1))
else
    red "  ✗ output in $OUTPUT_DIR, or from-repo made"
    FAIL=$((FAIL + 1))
fi

INSPECT=$($WARDEN inspect "$OUTPUT_DIR" 2>&1 | sed 's/\x1b\[[0-9;]*m//g')
INSPECT_FILE=$(mktemp)
echo "$INSPECT" > "$INSPECT_FILE"

bold "  Ledger integrity:"
assert_grep "All signatures valid" "All .* signatures valid" "$INSPECT_FILE"
assert_grep "All channels closed" "All channels closed" "$INSPECT_FILE"

bold "  Environment record:"
assert_grep "Python base image" "ENVIRONMENT python:" "$INSPECT_FILE"

bold "  Expected sources:"
assert_grep "PyPI package index" "pypi.org" "$INSPECT_FILE"
assert_grep "Python hosted files" "files.pythonhosted.org" "$INSPECT_FILE"

bold "  Deterministic artifact (pinned version):"
assert_grep "requests sdist fetched" "requests-2.32.3.tar.gz" "$INSPECT_FILE"
assert_grep "Wheel artifact posted" "ARTIFACT.*requests-2.32.3-py3-none-any.whl" "$INSPECT_FILE"
assert_grep "Wheel size is 65027 bytes" "65027 bytes" "$INSPECT_FILE"

bold "  JSON output:"
JSON_OUT=$($WARDEN inspect --json "$OUTPUT_DIR" 2>&1)
if echo "$JSON_OUT" | python3 -c "import json,sys; d=json.load(sys.stdin); assert d['summary']['valid']" 2>/dev/null; then
    green "  ✓ JSON valid and ledger passes"
    PASS=$((PASS + 1))
else
    red "  ✗ JSON output invalid or ledger failed"
    FAIL=$((FAIL + 1))
fi

bold "  Recorded inputs (ORCH-02):"
if cmp -s examples/Dockerfile.simple "$OUTPUT_DIR/inputs/Containerfile"; then
    green "  ✓ inputs/Containerfile is the submitted file"
    PASS=$((PASS + 1))
else
    red "  ✗ inputs/Containerfile missing or differs from examples/Dockerfile.simple"
    FAIL=$((FAIL + 1))
fi
if [ -f "$OUTPUT_DIR/inputs/build.sh" ]; then
    green "  ✓ inputs/build.sh recorded"
    PASS=$((PASS + 1))
else
    red "  ✗ inputs/build.sh missing"
    FAIL=$((FAIL + 1))
fi
if [ ! -e "$OUTPUT_DIR/inputs/Dockerfile" ]; then
    green "  ✓ no inputs/Dockerfile"
    PASS=$((PASS + 1))
else
    red "  ✗ inputs/Dockerfile written; the submitted file keeps a fixed name"
    FAIL=$((FAIL + 1))
fi

rm -f "$INSPECT_FILE"
green "  Output: $OUTPUT_DIR"

# ─── Test 3: npm (different ecosystem) ─────────────────────────────────────

bold ""
bold "━━━ Test 3: npm install (Node ecosystem), the driver named by a project's warden.toml ━━━"

# A driver named by a project's file is built with: this build runs from a
# directory whose warden.toml names it. The caller's WARDEN_DRIVER outranks the
# file, so the build runs without that variable, and driver.json says which
# driver built.
NAMED_PROJECT=$(mktemp -d)
printf '[runtime]\ndriver = "%s"\n' "$DRIVER" > "$NAMED_PROJECT/warden.toml"
BUILD_OUT=$(cd "$NAMED_PROJECT" && env -u WARDEN_DRIVER "$WARDEN" build -o /tmp/warden-integ-npm --dockerfile "$REPO/examples/Dockerfile.npm" "$REPO/examples" 2>&1) || true  # a failed build is reported below
rm -rf "$NAMED_PROJECT"
OUTPUT_DIR=$(echo "$BUILD_OUT" | extract_output_dir)
if [ -z "$OUTPUT_DIR" ] || [ ! -d "$OUTPUT_DIR" ]; then
    red "FATAL: npm build failed"
    echo "$BUILD_OUT" | tail -10
    exit 1
fi

INSPECT=$($WARDEN inspect "$OUTPUT_DIR" 2>&1 | sed 's/\x1b\[[0-9;]*m//g')
INSPECT_FILE=$(mktemp)
echo "$INSPECT" > "$INSPECT_FILE"

bold "  Ledger integrity:"
assert_grep "All signatures valid" "All .* signatures valid" "$INSPECT_FILE"
assert_grep "All channels closed" "All channels closed" "$INSPECT_FILE"

bold "  The driver the project's file named:"
assert_grep "built with driver = \"$DRIVER\" in the project's warden.toml" \
    "\"name\": *\"$DRIVER\"" "$OUTPUT_DIR/driver.json"

bold "  Expected sources:"
assert_grep "npm registry" "registry.npmjs.org" "$INSPECT_FILE"
assert_grep "lodash package" "lodash" "$INSPECT_FILE"

rm -f "$INSPECT_FILE"
green "  Output: $OUTPUT_DIR"

# ─── Cleanup ───────────────────────────────────────────────────────────────

rm -rf "$CFG_PROJECT" "$CFG_ELSEWHERE"

# Keep the outputs of a failed run for inspection (CI uploads them).
if [ "$FAIL" -eq 0 ]; then
    rm -rf /tmp/warden-integ-self /tmp/warden-integ-simple /tmp/warden-integ-npm
fi

# ─── Summary ────────────────────────────────────────────────────────────────

echo
bold "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
bold "  Results: $PASS passed, $FAIL failed"
bold "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
if [ "$FAIL" -gt 0 ]; then
    red "  INTEGRATION TEST FAILED"
    exit 1
fi
green "  ALL INTEGRATION TESTS PASSED"
