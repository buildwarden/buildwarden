#!/usr/bin/env bash
# released-files.sh: builds with a round's released files, and nothing else, on
# the native machines. docs/development/testing.md, "A round's released files",
# has the command of each host, what is typed besides, and what passes.
#
#   released-files.sh <warden's version, as v0.7.0-dev.11> <directory> <step>
#
# A step that starts a host's case makes the directory, which must not be
# there. warden is alone in its bin, warden puts the drivers it downloads in
# its drivers, and each build's output is out-<name>.
#
# It is one script because an unattended session may set a WARDEN_* variable only
# through a script of the branch. Nothing here needs root or an elevated shell:
# a step prints such a command, for whoever may type it.
#
# It exits 0 when every check passed, 3 when the case could not be run here,
# which is neither a pass nor a fail (as driver-conformance does), 2 when it is
# called wrongly, and with another code when a check or a command failed. It is
# written for macOS's bash 3.2, and for Git Bash on Windows.
set -euo pipefail

# The round. Every build is held to these.
DRIVERS=1.0.0-dev.2
RELAY=1.0.0-dev.2
SERVICE=0.1.0 # the Hyper-V network service

GITHUB=https://github.com/buildwarden
REGISTRY=https://buildwarden.github.io/buildwarden-registry
# The program branch's: main's is the old one until the program lands.
INSTALL_SH=https://raw.githubusercontent.com/buildwarden/buildwarden/program/componentization/install.sh
# Docker Hub's own image, from Amazon's copy, which has no limit of pulls that
# another build on the machine could have used up.
IMAGE=public.ecr.aws/docker/library/alpine:3.20
NETWORK=warden-dev # the Windows machine's durable network
# The record of the installed service, in the loop's checkout, from whose root
# this runs (buildwarden-driver-hyperv's AGENTS.md, "The record").
RECORD=.dev/hyperv-service-installed

say() { printf '== %s\n' "$*"; }
fail() {
	echo "FAILED: $*" >&2
	exit 1
}
notrun() {
	echo "NOT RUN: $*" >&2
	exit 3
}

# run <log> <command...>: shows the command and its output, keeps the output in
# <log>.log without colours and carriage returns, and returns the command's code.
run() {
	local log=$1.log code=0
	shift
	say "$*"
	"$@" 2>&1 | LC_ALL=C tr -d '\r\033' | LC_ALL=C sed 's/\[[0-9;]*m//g' | tee "$log" || code=${PIPESTATUS[0]}
	say "exit $code"
	return "$code"
}

# has <log> <text> <what it shows>
has() {
	grep -qF -- "$2" "$1.log" || fail "$3: no \"$2\" in $PWD/$1.log"
	say "ok: $3"
}

sha() {
	if command -v sha256sum >/dev/null; then sha256sum <"$1"; else shasum -a 256 <"$1"; fi | cut -d' ' -f1
}

# Windows' default policy loads no script module, which Expand-Archive is. Bypass
# is for this one process: the machine's policy stays as it is.
psh() { powershell.exe -NoProfile -ExecutionPolicy Bypass -Command "\$ErrorActionPreference='Stop'; $1" | tr -d '\r'; }
win() { cygpath -w "$1"; }

# host <uname's systems> <machine>: this step runs there alone.
host() {
	case "$(uname -s)/$(uname -m)" in
	$1/$2) ;;
	*) notrun "$step runs on $1 $2, not $(uname -s) $(uname -m)" ;;
	esac
}

begin() {
	[ ! -e "$dir" ] || notrun "$dir is there already: name a new directory"
	mkdir -p "$dir"
	cd "$dir"
	dir=$PWD
}

again() {
	cd "$dir" 2>/dev/null || notrun "$dir is not there: run $1 first"
	dir=$PWD
}

# download <base address> <file> <the file of digests there>: the file is held to
# its digest before anything opens it.
download() {
	curl -fsSL --retry 3 -o "$2" "$1/$2"
	curl -fsSL --retry 3 -o "$3" "$1/$3"
	tr -d '\r' <"$3" | grep -qxF "$(sha "$2")  $2" || fail "$2 has SHA-256 $(sha "$2"), which $3 does not give"
	say "ok: $2 is the file $3 names, $(sha "$2")"
}

# Nothing of the caller's reaches warden, and no driver does but one it downloads.
clean_environment() {
	local v p old_ifs=$IFS
	for v in $(env | sed -n 's/^\(WARDEN_[A-Za-z0-9_]*\)=.*/\1/p'); do unset "$v"; done
	IFS=:
	for p in $PATH; do
		for v in "$p"/warden-driver-*; do
			[ ! -e "$v" ] || notrun "$v is on PATH, and warden would use it: take $p off PATH"
		done
	done
	IFS=$old_ifs
	export WARDEN_DRIVER_DIR="$dir/drivers"
	WARDEN=$dir/bin/warden
	case "$(uname -s)" in MINGW*)
		WARDEN_DRIVER_DIR=$(win "$dir/drivers")
		WARDEN=$WARDEN.exe
		;;
	esac
}

# get: warden from its release, as the installation page gets it, then the
# scripts the builds run.
get() {
	local number=${version#v} os archive
	clean_environment
	mkdir bin drivers download
	cd download
	case "$(uname -s)" in
	Darwin) os=darwin_arm64 ;;
	Linux) os=linux_amd64 ;;
	*) os=windows_amd64 ;;
	esac
	if [ $os = windows_amd64 ]; then
		archive=buildwarden_${number}_$os.zip
		download "$GITHUB/buildwarden/releases/download/$version" "$archive" checksums.txt
		psh "Expand-Archive '$(win "$archive")' '$(win "$dir/bin")'"
	else
		archive=buildwarden_${number}_$os.tar.gz
		curl -fsSL "$INSTALL_SH" | INSTALL_DIR="$dir/bin" sh -s -- "$version"
		# install.sh checks no digest: what it installed is held to the archive's.
		download "$GITHUB/buildwarden/releases/download/$version" "$archive" checksums.txt
		tar -xzf "$archive" warden
		cmp warden "$dir/bin/warden" || fail "install.sh installed another warden than the archive's"
		[ "$(ls "$dir/bin")" = warden ] || fail "warden is not alone in $dir/bin: $(ls "$dir/bin")"
	fi
	cd "$dir"
	run version "$WARDEN" --version || fail "warden --version"
	has version "warden version $number" "warden is $version"

	# A Linux container or VM image, and macOS: curl where there is one, and
	# Alpine's wget.
	cat >build.sh <<'END'
#!/bin/sh
set -eu
if command -v curl >/dev/null 2>&1; then
	curl -fsS -o /tmp/page https://example.com/
else
	wget -q -O /tmp/page https://example.com/
fi
warden-io post /tmp/page page
END
	# The small Linux a VM driver boots with no image has busybox alone, whose
	# wget fetches no https address: that build fetches an http one.
	cat >direct.sh <<'END'
#!/bin/sh
set -eu
wget -q -O /tmp/page http://example.com/
warden-io post /tmp/page page
END
	cat >build.ps1 <<'END'
$ErrorActionPreference = 'Stop'
$page = Join-Path $env:TEMP page
curl.exe -fsS -o $page https://example.com/
if ($LASTEXITCODE -ne 0) { exit 1 }
curl.exe -fsS -X POST --data-binary "@$page" http://artifacts/page
exit $LASTEXITCODE
END
	# What a build that names no driver would use here. It fails when nothing
	# fits, which is no check of a case that names its driver.
	run which "$WARDEN" driver which || true
}

# offered <driver>: the registry gives this round's. When it does not, the
# driver's release or its entry is not out, and there is nothing to test.
offered() {
	run "which-$1" "$WARDEN" driver which --driver "$1" || notrun "$1 does not fit this machine, or the registry has none"
	grep -qF "would download $DRIVERS from $REGISTRY" "which-$1.log" ||
		notrun "the registry does not give $1 $DRIVERS"
}

# built <name> <driver> <address>: what every build here must show: the driver
# is this round's, the file is the registry's, the relay is this round's, and
# the ledger has the fetch.
built() {
	local out=out-$1 json=out-$1/driver.json
	grep -qF "\"name\": \"$2\"" "$json" || fail "$json does not name $2: $(cat "$json")"
	grep -qF "\"version\": \"$DRIVERS\"" "$json" || fail "$json is not $DRIVERS: $(cat "$json")"
	grep -qF "\"found\": \"installed\"" "$json" || fail "the driver was not an installed one: $(cat "$json")"
	say "ok: $json names $2 $DRIVERS"
	grep -aF "relay $RELAY started" "$out/relay.log" || fail "$out/relay.log does not name relay $RELAY"
	[ -s "$out/artifacts/page" ] || fail "$out/artifacts has no page"
	run "inspect-$1" "$WARDEN" inspect "$out" || fail "warden inspect $out"
	has "inspect-$1" "GET $3 " "the ledger has the fetch of $3"
	grep -q 'All [0-9]* signatures valid' "inspect-$1.log" || fail "not every signature of $out is valid"
}

# downloaded <log> <driver> [<driver.json>]: warden said that it downloaded this
# round's driver, and the build's driver.json, where a build did, says from where.
downloaded() {
	has "$1" "downloading $2 $DRIVERS for " "$2 $DRIVERS is downloaded"
	[ -n "${3:-}" ] || return 0
	grep -qF '"installed_from"' "$3" && grep -qF "\"registry\": \"$REGISTRY\"" "$3" ||
		fail "$3 does not say that $2 came from $REGISTRY"
	grep -qF "\"digest\": \"sha256:$(sed -n 's/^ *"sha256": "\([0-9a-f]*\)".*/\1/p' "$3")\"" "$3" ||
		fail "the file that ran is not the one the registry lists: $(cat "$3")"
	say "ok: $3 has installed_from, with the digest of the file that ran"
}

# build <name> <arguments of warden build...>: one build, in the directory.
build() {
	local name=$1
	shift
	run "build-$name" "$WARDEN" build "$@" -o "out-$name" . || fail "the build $name"
}

# A container build that names no driver: warden takes the first of finch, podman
# and docker whose runtime is here, so the case is the same on every machine.
# container_ready finds which, and is called before a step's VM builds: a runtime
# that does not run would otherwise stop the step only after all of them.
container_ready() {
	run which-c "$WARDEN" driver which --guest container:linux || notrun "no container runtime is here"
	RUNTIME=$(sed -n 's/^driver: \([a-z]*\) for container:linux.*/\1/p' which-c.log)
	grep -qF "would download $DRIVERS from $REGISTRY" which-c.log || notrun "the registry does not give $RUNTIME $DRIVERS"
	"$RUNTIME" info >/dev/null 2>&1 || notrun "$RUNTIME is installed and not running: start it"
}

container() {
	build c --guest container:linux --image "$IMAGE" --script build.sh
	downloaded build-c "$RUNTIME" out-c/driver.json
	built c "$RUNTIME" https://example.com/
}

# slots_back: setup, typed before linux-kvm-builds, made the machine's network slots
# again with the round's driver. What puts its own back is owed however that step
# ends, so this runs at its exit, and leaves the exit code as it was.
slots_back() {
	say "now, as root, whether the builds passed or not, for the machine's own slots:"
	echo "sudo systemctl restart warden-firecracker.service"
}

# left: the VMs and switches builds make, which a build removes at its end.
left() {
	psh "(@(Get-VM) + @(Get-VMSwitch)).Name | Where-Object { \$_ -match '^warden-((relay|build)-)?[a-z0-9]{8}\$' } | Sort-Object"
}

installed_service() {
	INSTALLED=$(cygpath -u "${PROGRAMFILES:?}")/BuildWarden/warden-hyperv-service.exe
	[ -f "$INSTALLED" ] || notrun "no Hyper-V service is installed: $INSTALLED is not there"
}

ping_service() {
	run ping "$INSTALLED" request ping || fail "the installed service does not answer"
	has ping '"ok":true' "the service answers"
	has ping "\"service_version\":\"$SERVICE\"" "the installed service is version $SERVICE"
}

usage() {
	echo "usage: released-files.sh <version> <directory> macos-vz|macos-qemu|macos-finch|linux-kvm|linux-kvm-builds|windows-service|windows-service-record|windows-service-undo|windows-hyperv" >&2
	exit 2
}

[ $# -eq 3 ] || usage
version=$1 dir=$2 step=$3
case $version in v[0-9]*.[0-9]*.[0-9]*) ;; *) usage ;; esac

case $step in
macos-vz)
	host Darwin arm64
	begin
	get
	offered vz
	# No driver is named: on a Mac with nothing configured it is vz.
	build vz --script build.sh
	downloaded build-vz vz out-vz/driver.json
	built vz vz https://example.com/
	;;
macos-qemu)
	host Darwin arm64
	begin
	get
	offered qemu
	build qemu --driver qemu --script direct.sh
	downloaded build-qemu qemu out-qemu/driver.json
	built qemu qemu http://example.com/
	build qemu-image --driver qemu --image alpine:3.21 --script build.sh
	built qemu-image qemu https://example.com/
	;;
macos-finch)
	host Darwin arm64
	begin
	get
	offered finch
	build finch --driver finch --image "$IMAGE" --script build.sh
	downloaded build-finch finch out-finch/driver.json
	built finch finch https://example.com/
	;;
linux-kvm)
	host Linux x86_64
	begin
	get
	offered firecracker
	# warden downloads nothing under sudo, so the driver is installed first.
	run install "$WARDEN" driver install firecracker || fail "warden driver install firecracker"
	downloaded install firecracker
	say "now, as root:"
	echo "sudo $dir/bin/warden setup --driver $dir/drivers/warden-driver-firecracker"
	say "then the step linux-kvm-builds, with the same directory"
	;;
linux-kvm-builds)
	host Linux x86_64
	trap slots_back EXIT
	again linux-kvm
	clean_environment
	[ -x drivers/warden-driver-firecracker ] || notrun "$dir has no firecracker driver: run linux-kvm first"
	container_ready
	build fc --driver firecracker --script direct.sh
	built fc firecracker http://example.com/
	# This driver takes an image by its file, which image prepare prints.
	run prepare "$WARDEN" image prepare --driver firecracker ubuntu:24.04 || fail "image prepare"
	build fc-image --driver firecracker --image "$(sed -n 's/^Base image ready: //p' prepare.log)" --script build.sh
	built fc-image firecracker https://example.com/
	offered qemu
	build qemu --driver qemu --script direct.sh
	downloaded build-qemu qemu out-qemu/driver.json
	built qemu qemu http://example.com/
	build qemu-image --driver qemu --image alpine:3.21 --script build.sh
	built qemu-image qemu https://example.com/
	container
	;;
windows-service)
	host 'MINGW*' x86_64
	installed_service
	[ -f "$RECORD" ] || notrun "$PWD has no $RECORD: run this from the root of the loop's checkout"
	record=$PWD/$RECORD
	# A build that starts or ends between uninstall and install fails.
	running=$(psh "Get-Process | Where-Object Name -match '^warden(-driver-.*)?\$' | ForEach-Object Id")
	[ -z "$running" ] ||
		notrun "a warden is running on this machine: let it end"
	begin
	zip=warden-hyperv-service_${SERVICE}_windows_amd64.zip
	download "$GITHUB/buildwarden-driver-hyperv/releases/download/service/v$SERVICE" "$zip" "$zip.sha256"
	psh "Expand-Archive '$(win "$zip")' '$(win "$dir")'"
	if cmp -s warden-hyperv-service.exe "$INSTALLED"; then
		# A copy of it would be no way back to the one before.
		say "the released service is installed already: go on with windows-service-record"
		exit 0
	fi
	# uninstall deletes the installed file: this copy is the way back.
	mkdir before
	cp "$INSTALLED" "$record" before/
	cmp "$INSTALLED" before/warden-hyperv-service.exe || fail "the copy of the installed service is not whole"
	say "the service of before, and its record: $dir/before"
	say "now Jeff, in an elevated PowerShell, with no build running:"
	echo "& '$(win "$dir/warden-hyperv-service.exe")' uninstall"
	echo "& '$(win "$dir/warden-hyperv-service.exe")' install"
	say "then windows-service-record, with the same directory"
	;;
windows-service-record)
	host 'MINGW*' x86_64
	installed_service
	[ -f "$RECORD" ] || notrun "$PWD has no $RECORD: run this from the root of the loop's checkout"
	record=$PWD/$RECORD
	again windows-service
	cmp warden-hyperv-service.exe "$INSTALLED" || notrun "the installed service is not the released one: uninstall and install it first"
	ping_service
	commit=$(git ls-remote "$GITHUB/buildwarden-driver-hyperv" "refs/tags/service/v$SERVICE^{}" | cut -f1)
	[ -n "$commit" ] || fail "no tag service/v$SERVICE"
	echo "$commit $(sha "$INSTALLED")" >"$record"
	say "$RECORD: $(cat "$record")"
	;;
windows-service-undo)
	# After Jeff ran the two elevated commands with before's file.
	host 'MINGW*' x86_64
	installed_service
	[ -f "$RECORD" ] || notrun "$PWD has no $RECORD: run this from the root of the loop's checkout"
	record=$PWD/$RECORD
	again windows-service
	[ -d before ] || notrun "$dir has no service of before"
	cmp before/warden-hyperv-service.exe "$INSTALLED" || notrun "the installed service is not the one of before: in an elevated PowerShell, run & '$(win "$dir/before/warden-hyperv-service.exe")' uninstall, and the same with install"
	cp "before/${RECORD##*/}" "$record"
	say "$RECORD: $(cat "$record")"
	;;
windows-hyperv)
	host 'MINGW*' x86_64
	installed_service
	"$INSTALLED" request ping | grep -qF "\"service_version\":\"$SERVICE\"" ||
		notrun "the installed Hyper-V service is not version $SERVICE: windows-service comes first"
	begin
	ping_service
	get
	has which "driver: hyperv for vm:windows/amd64" "a build that names no driver uses hyperv"
	offered hyperv
	container_ready
	before=$(left)
	# No driver is named: on Windows with nothing configured it is hyperv.
	build hv --network "$NETWORK" --script build.ps1
	downloaded build-hv hyperv out-hv/driver.json
	built hv hyperv https://example.com/
	after=$(left)
	[ "$after" = "$before" ] || fail "the build left a VM or a switch: $after (before it: $before)"
	say "ok: the build left no VM and no switch"
	run doctor "$WARDEN" doctor --driver hyperv --network "$NETWORK" || fail "warden doctor"
	has doctor "BuildWardenHyperVService answering, protocol 3, version $SERVICE" "doctor gives the service's version"
	[ "$(tail -n 1 doctor.log)" = ok ] || fail "doctor does not end with ok"
	container
	;;
*) usage ;;
esac
say "$step: every check passed"
