#!/bin/sh
# The conformance workflow's pin job.
# On a pull request and on main, each tools/conformance/<directory>/go.mod
# must name its own specification at a tag, no other module of
# buildwarden/buildwarden-specs but the harness, whose line is a tag too, and
# no replace line; and make pin-specs, given the versions the eight files name,
# must change no file, which holds each go.mod and go.sum to what that tag
# names. The tag is a release's or, until BuildWarden 1.0.0, a pre-release's,
# vX.Y.Z-dev.N or -rc.N: neither is ever moved. A commit has no release behind
# it. A branch in progress may pin one, so the workflow does not run this on a
# branch push.
#
# The ledger's format has one file for its ten directories,
# tools/conformance/ledger/go.mod, held to the same, and to naming all ten. It
# requires no harness.
#
#   tools/conformance/check-pins.sh     # from the repository root
set -eu

repo=github.com/buildwarden/buildwarden-specs
harness=$repo/conformance
dirs="bootstrap-config collector-inputs collector-outputs driver-registry executor-initialize relay-claim relay-guest-api relay-release-forms"
ledger="build-ledger metadata-artifact metadata-environment metadata-environment-container metadata-http-body metadata-http-headers metadata-http-open metadata-redacted environment-oci-image environment-vm-disk-chain"
tag_re='^v[0-9]+\.[0-9]+\.[0-9]+(-(dev|rc)\.[0-9]+)?$'
fail=0
specs=""

bad() {
	echo "pin: $*" >&2
	fail=1
}

is_tag() { echo "$1" | grep -Eq "$tag_re"; }

for d in $dirs; do
	mod="tools/conformance/$d/go.mod"
	if [ ! -f "$mod" ]; then
		bad "$mod is missing"
		continue
	fi
	json=$(go mod edit -json "$mod")
	pin=""
	hv=""
	for line in $(echo "$json" | jq -r '.Require // [] | .[] | "\(.Path)@\(.Version)"'); do
		p=${line%@*}
		v=${line##*@}
		case "$p" in
		"$repo/$d") pin=$v ;;
		"$harness") hv=$v ;;
		"$repo"/*) bad "$mod requires a second module of the specs repository, $p" ;;
		esac
	done
	if [ -z "$pin" ]; then
		bad "$mod does not require $repo/$d"
	elif ! is_tag "$pin"; then
		bad "$mod pins $d at $pin, not a tag vX.Y.Z, vX.Y.Z-dev.N or vX.Y.Z-rc.N"
	fi
	if [ -z "$hv" ]; then
		bad "$mod does not require the harness, $harness"
	elif ! is_tag "$hv"; then
		bad "$mod names the harness at $hv, not a tag vX.Y.Z, vX.Y.Z-dev.N or vX.Y.Z-rc.N"
	fi
	replaces=$(echo "$json" | jq -r '.Replace // [] | .[] | .Old.Path')
	[ -z "$replaces" ] || bad "$mod carries a replace line for $replaces"
	specs="$specs $d@$pin"
done

mod=tools/conformance/ledger/go.mod
if [ ! -f "$mod" ]; then
	bad "$mod is missing"
else
	json=$(go mod edit -json "$mod")
	replaces=$(echo "$json" | jq -r '.Replace // [] | .[] | .Old.Path')
	[ -z "$replaces" ] || bad "$mod carries a replace line for $replaces"
	for d in $ledger; do
		pin=$(echo "$json" | jq -r --arg m "$repo/$d" '.Require // [] | .[] | select(.Path == $m) | .Version')
		if [ -z "$pin" ]; then
			bad "$mod does not require $repo/$d: it pins all ten of the ledger's directories"
		elif ! is_tag "$pin"; then
			bad "$mod pins $d at $pin, not a tag vX.Y.Z, vX.Y.Z-dev.N or vX.Y.Z-rc.N"
		fi
		specs="$specs $d@$pin"
	done
	for p in $(echo "$json" | jq -r '.Require // [] | .[] | .Path'); do
		case "$p" in "$repo"/*) ;; *) continue ;; esac
		case " $ledger " in *" ${p#"$repo"/} "*) ;; *) bad "$mod requires $p, which is not of the ledger's format" ;; esac
	done
fi
[ "$fail" = 0 ] || exit 1

# What the pin modules, the page and the embedded schemas hold now, compared
# with what make pin-specs writes for the same versions, whether or not it is committed.
files="docs/book/src/concepts/seams.md
	driver/relaysource/v1.manifest.schema.json internal/drivers/registry/v1.driver.schema.json"
for d in $dirs ledger; do files="$files tools/conformance/$d/go.mod tools/conformance/$d/go.sum"; done
before=$(mktemp -d)
trap 'rm -rf "$before"' EXIT
for f in $files; do
	mkdir -p "$before/$(dirname "$f")"
	cp "$f" "$before/$f"
done
make --no-print-directory pin-specs SPECS="${specs# }"
changed=0
for f in $files; do
	diff -u "$before/$f" "$f" >&2 || changed=1
done
if [ "$changed" != 0 ]; then
	echo "pin: make pin-specs SPECS=\"${specs# }\" changed what the modules name (above)" >&2
	exit 1
fi
echo "pin: the modules name what they may, as make pin-specs writes them"
