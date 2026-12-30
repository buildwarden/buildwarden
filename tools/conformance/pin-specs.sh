#!/bin/sh
# Moves the pins of the seam specifications: each
# tools/conformance/<directory>/go.mod requires one specification of
# buildwarden/buildwarden-specs at one version and names its command in a tool
# directive. Run it through make:
#
#   make pin-specs SPECS="relay-claim@v0.2.0 collector-outputs@v0.1.1"
#   make pin-specs SPECS="relay-claim@<commit>" # for a program trunk alone
#   make pin-specs SPECS="ledger@v0.1.0"   # the ten of the ledger's format
#   make pin-specs SPECS="ledger@<commit>" # the same, for a program trunk
#   make pin-specs SPECS=latest     # every one at its newest release
#   make pin-specs SPECS=newest     # every one at its highest version,
#                                   # pre-releases included; not on main
#   make pin-specs REF=<commit>     # every one at one commit, on a branch only
#
# The ledger's format is ten directories there, each versioned by itself, with
# no command. One file pins them, tools/conformance/ledger/go.mod, a tool line
# and a requirement for each. SPECS takes each of the ten by its name too, at a
# version or a commit, and leaves those it does not name as they are, at a
# commit too. latest and newest move nothing while one of the ten has no tag.
#
# A version named in SPECS may be a pre-release, vX.Y.Z-dev.N or -rc.N, which
# a program trunk may pin, and so may a commit, for a specification that is not
# tagged yet; main pins only releases without a suffix, which check-pins.sh
# holds it to. A pin that SPECS does not name stays as it is, at a commit too.
#
# It is given SPECS or REF, never both and never neither: it has no default.
#
# A module of a suite that it moves is written from nothing (the module line,
# the go line of the pinned specification's own go.mod, the tool directive and
# the one requirement) and then tidied, because go get in place keeps the harness
# version of the old pin. At a commit, a specification's go.mod may name a
# harness version that has no tag yet; the module then gets one replace line
# pointing the harness at the same commit. It gets it whether or not that tag is
# there, so that a tag pushed later, on another commit, leaves the pin as it was
# written, and check-pins.sh, which writes it again, does not fail for it. On the
# pinned commit itself it does: Go gives the commit by its tag, and the line goes.
# A release's harness has its tag; that is asked before the module is written, not
# found out from a failed build.
#
# Every module is written and its command built in a scratch directory first,
# and only when all of them build are the files moved into place and the refs
# on docs/book/src/concepts/seams.md rewritten, so a failure changes nothing.
#
# driver/relaysource embeds a copy of relay-release-forms' manifest schema, and
# internal/drivers/registry one of driver-registry's driver file schema. Each is written
# from the version its specification is pinned at.
set -eu

repo=github.com/buildwarden/buildwarden-specs
harness=$repo/conformance
kit=github.com/buildwarden/buildwarden/tools/conformance
dirs="bootstrap-config collector-inputs collector-outputs driver-registry executor-initialize relay-claim relay-guest-api relay-release-forms"
ledger="build-ledger metadata-artifact metadata-environment metadata-environment-container metadata-http-body metadata-http-headers metadata-http-open metadata-redacted environment-oci-image environment-vm-disk-chain"
root=tools/conformance
page=docs/book/src/concepts/seams.md
# A release, or a program trunk's pre-release.
version_re='^v[0-9]+\.[0-9]+\.[0-9]+(-(dev|rc)\.[0-9]+)?$'
pseudo_re='[0-9]\{14\}-[0-9a-f]\{12\}$'
commit_re='^[0-9a-f]\{7,40\}$'

# A go.work above the checkout would give the eight modules one build list,
# and so one harness for all eight.
GOWORK=off
export GOWORK

die() {
	echo "pin-specs: $*" >&2
	exit 1
}

SPECS="${SPECS:-}"
REF="${REF:-}"
if [ -z "$SPECS" ] && [ -z "$REF" ]; then
	die 'give SPECS="<directory>@<version> ...", SPECS=latest, SPECS=newest or REF=<commit>'
fi
if [ -n "$SPECS" ] && [ -n "$REF" ]; then
	die "give SPECS or REF, not both"
fi
[ -f "$page" ] || die "$page is missing; run from the repository root"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

is_dir() {
	case " $dirs " in *" $1 "*) return 0 ;; esac
	return 1
}

is_ledger() {
	case " $ledger " in *" $1 "*) return 0 ;; esac
	return 1
}

# is_pin reports whether SPECS may name a version so: a release, a pre-release
# or a commit, by its hash or as the pseudo-version a go.mod names it by, which
# is what check-pins.sh gives.
is_pin() {
	echo "$1" | grep -Eq "$version_re" || echo "$1" | grep -q -e "$commit_re" -e "$pseudo_re"
}

# plan_one adds "$1 $2", a directory and what to move it to, to the plan.
plan_one() {
	! grep -q "^$1 " "$plan" || die "$1 is named twice"
	echo "$1 $2" >>"$plan"
}

# schema_of prints the schema of directory $1 that a package embeds, by the
# place of the copy, and nothing for a directory that has none.
schema_of() {
	case "$1" in
	relay-release-forms) echo driver/relaysource/v1.manifest.schema.json ;;
	driver-registry) echo internal/drivers/registry/v1.driver.schema.json ;;
	esac
}

# require_version prints the version a go.mod file requires module $2 at, in
# either the one-line or the block form, and nothing when it does not.
require_version() {
	awk -v m="$2" '
		/^require[ \t]*\($/ { blk = 1; next }
		blk && /^\)/ { blk = 0; next }
		blk && $1 == m { print $2 }
		!blk && $1 == "require" && $2 == m { print $3 }
	' "$1"
}

# resolve prints the version a module query resolves to, then the path of
# that version's go.mod, one to a line. It runs in the scratch directory so
# that no module's build list takes part.
resolve() {
	(cd "$tmp" && go list -m -f '{{.Version}}{{"\n"}}{{.GoMod}}' "$1@$2") ||
		die "cannot resolve $1@$2"
}

# harness_tagged reports whether the harness version $1 has its tag. Only
# Go's "unknown revision" means it has none; any other failure stops.
harness_tagged() {
	if out=$(cd "$tmp" && go list -m "$harness@$1" 2>&1); then
		return 0
	fi
	case "$out" in *"unknown revision"*) return 1 ;; esac
	die "cannot ask whether $harness@$1 has its tag: $out"
}

# ref_of prints the ref the seams page links directory $1 at, for the version
# $2 its module pins: the tag <directory>/<version> for a release, and for a
# pseudo-version the twelve-digit commit it names. specs/specs_test.go
# derives it the same way.
ref_of() {
	if echo "$2" | grep -q "$pseudo_re"; then
		echo "$2" | sed 's/.*-//'
	else
		echo "$1/$2"
	fi
}

# What to move: one "<directory> <query>" line for each module.
plan="$tmp/plan"
: >"$plan"
if [ "$SPECS" = newest ]; then
	branch=$(git rev-parse --abbrev-ref HEAD)
	[ "$branch" != main ] ||
		die "SPECS=newest takes pre-releases, which main never pins"
fi
case "$SPECS" in
latest | newest)
	# Asked first, and of all ten, so that one run names every tag to push.
	untagged=""
	for d in $ledger; do
		versions=$(cd "$tmp" && go list -m -versions "$repo/$d") ||
			die "cannot ask for the versions of $repo/$d"
		[ "$versions" != "$repo/$d" ] || untagged="$untagged $d"
	done
	[ -z "$untagged" ] || die "SPECS=$SPECS moves the ledger's format too, and these of it have no tag yet:$untagged"
	;;
esac
if [ -n "$REF" ]; then
	echo "$REF" | grep -q "$commit_re" ||
		die "REF=$REF is not a commit; give its hexadecimal hash"
	for d in $dirs $ledger; do plan_one "$d" "$REF"; done
elif [ "$SPECS" = latest ]; then
	for d in $dirs $ledger; do plan_one "$d" latest; done
elif [ "$SPECS" = newest ]; then
	for d in $dirs $ledger; do
		v=$(cd "$tmp" && go list -m -versions "$repo/$d" | tr ' ' '\n' | tail -n 1)
		echo "$v" | grep -Eq "$version_re" || die "$repo/$d has no version"
		plan_one "$d" "$v"
	done
else
	for s in $SPECS; do
		d=${s%%@*}
		v=${s#*@}
		[ "$d@$v" = "$s" ] || die "$s is not <directory>@<version>"
		if [ "$d" = ledger ] || is_ledger "$d"; then
			is_pin "$v" ||
				die "$s: $v is not a release version vX.Y.Z, a pre-release vX.Y.Z-dev.N or -rc.N, or a commit"
			if [ "$d" = ledger ]; then
				for one in $ledger; do plan_one "$one" "$v"; done
			else
				plan_one "$d" "$v"
			fi
			continue
		fi
		is_dir "$d" ||
			die "$d is not a specification; they are: $dirs; and of the ledger's format, together as ledger: $ledger"
		is_pin "$v" ||
			die "$s: $v is not a release version vX.Y.Z, a pre-release vX.Y.Z-dev.N or -rc.N, or a commit"
		plan_one "$d" "$v"
	done
	# A suite's module that is left as it is must be on a release, or at a
	# commit, where check-pins.sh says what it may replace. A release with a
	# replace line is neither.
	for d in $dirs; do
		grep -q "^$d " "$plan" && continue
		mod="$root/$d/go.mod"
		[ -f "$mod" ] || die "$mod is missing; name $d in SPECS too"
		v=$(require_version "$mod" "$repo/$d")
		! echo "$v" | grep -q "$pseudo_re" || continue
		if ! echo "$v" | grep -Eq "$version_re" || grep -q '^replace' "$mod"; then
			die "$d is pinned at $v, neither a release nor a commit, or replaces a module; name it in SPECS too, or give SPECS=latest"
		fi
	done
fi

while read -r d q <&3; do
	grep -q "\`$d@[^\`]*\`" "$page" || die "$page has no \`$d@<version>\` cell"
done 3<"$plan"

# Ask and write each module of a suite in the scratch directory.
while read -r d q <&3; do
	! is_ledger "$d" || continue
	mod=$repo/$d
	out=$(resolve "$mod" "$q")
	v=$(echo "$out" | sed -n 1p)
	gomod=$(echo "$out" | sed -n 2p)
	commit="" # the one it is pinned at, if it is asked for at one
	if echo "$q" | grep -q -e "$commit_re" -e "$pseudo_re"; then
		commit=${q##*-}
	elif ! echo "$v" | grep -Eq "$version_re"; then
		die "$mod@$q is $v, not a release"
	fi
	goline=$(sed -n 's/^go[[:space:]][[:space:]]*\([^[:space:]]*\).*/\1/p' "$gomod")
	[ -n "$goline" ] || die "$mod@$v names no go version"
	hv=$(require_version "$gomod" "$harness")
	[ -n "$hv" ] || die "$mod@$v requires no harness ($harness)"

	w="$tmp/$d"
	mkdir -p "$w"
	{
		echo "module $kit/$d"
		echo
		echo "go $goline"
		echo
		echo "tool $mod/cmd/bw-conformance-$d"
		echo
		echo "require $mod $v"
	} >"$w/go.mod"
	if [ -n "$commit" ]; then
		hpin=$(resolve "$harness" "$commit" | sed -n 1p)
		# The same only when the tag is on that very commit, which needs no line.
		[ "$hpin" = "$hv" ] || (cd "$w" && go mod edit -replace="$harness@$hv=$harness@$hpin")
	elif ! harness_tagged "$hv"; then
		die "$mod@$v names harness $hv, which has no tag; a release names a released harness"
	fi
	echo "pin-specs: $d at $v (harness $hv, go $goline)"
	(cd "$w" && go mod tidy) || die "go mod tidy failed for $d"
	(cd "$w" && go tool "bw-conformance-$d" version) ||
		die "bw-conformance-$d does not build at $v"
	schema=$(schema_of "$d")
	if [ -n "$schema" ]; then
		from=$(cd "$w" && go list -m -f '{{.Dir}}' "$mod")
		cat "$from/${schema##*/}" >"$w/schema" || die "$mod@$v has no ${schema##*/}"
	fi
	echo "$(ref_of "$d" "$v") $v" >"$w/ref"
done 3<"$plan"

# The ledger's one module, when any of the ten moves: written from nothing too,
# with those that do not move at the version they are pinned at.
moves_ledger=""
for d in $ledger; do
	! grep -q "^$d " "$plan" || moves_ledger=1
done
if [ -n "$moves_ledger" ]; then
	old="$root/ledger/go.mod"
	w="$tmp/ledger"
	mkdir -p "$w"
	golines=""
	: >"$w/tools"
	: >"$w/requires"
	for d in $ledger; do
		mod=$repo/$d
		q=$(sed -n "s/^$d //p" "$plan")
		moved=$q
		if [ -z "$q" ]; then
			[ ! -f "$old" ] || q=$(require_version "$old" "$mod")
			[ -n "$q" ] || die "$old does not pin $d; name it in SPECS too, or give ledger@<version>"
		fi
		out=$(resolve "$mod" "$q")
		v=$(echo "$out" | sed -n 1p)
		gomod=$(echo "$out" | sed -n 2p)
		golines="$golines $(sed -n 's/^go[[:space:]][[:space:]]*\([^[:space:]]*\).*/\1/p' "$gomod")"
		printf '\t%s\n' "$mod" >>"$w/tools"
		printf '\t%s\n' "$mod $v" >>"$w/requires"
		[ -z "$moved" ] || {
			mkdir -p "$tmp/$d"
			echo "$(ref_of "$d" "$v") $v" >"$tmp/$d/ref"
			echo "pin-specs: $d at $v"
		}
	done
	# The ten name one Go version unless one of them was released later.
	goline=$(echo "$golines" | tr ' ' '\n' | sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1)
	[ -n "$goline" ] || die "the ledger's modules name no go version"
	{
		echo "module $kit/ledger"
		echo
		echo "go $goline"
		echo
		echo "tool ("
		cat "$w/tools"
		echo ")"
		echo
		echo "require ("
		cat "$w/requires"
		echo ")"
	} >"$w/go.mod"
	(cd "$w" && go mod tidy) || die "go mod tidy failed for the ledger's pins"
fi

# Every module builds: move them into place and rewrite the page.
cp "$page" "$tmp/page"
while read -r d q <&3; do
	w="$tmp/$d"
	read -r ref v <"$w/ref"
	sed -E \
		-e "s#(buildwarden-specs/(blob|tree)/)[^)]*/($d/[^)/]*\))#\1$ref/\3#g" \
		-e "s#\`$d@[^\`]*\`#\`$d@$v\`#g" \
		"$tmp/page" >"$tmp/page.new"
	mv "$tmp/page.new" "$tmp/page"
done 3<"$plan"
while read -r d q <&3; do
	! is_ledger "$d" || continue
	mkdir -p "$root/$d"
	cp "$tmp/$d/go.mod" "$tmp/$d/go.sum" "$root/$d/"
	[ ! -f "$tmp/$d/schema" ] || cp "$tmp/$d/schema" "$(schema_of "$d")"
done 3<"$plan"
if [ -n "$moves_ledger" ]; then
	mkdir -p "$root/ledger"
	cp "$tmp/ledger/go.mod" "$tmp/ledger/go.sum" "$root/ledger/"
fi
cp "$tmp/page" "$page"
