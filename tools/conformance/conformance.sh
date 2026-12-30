#!/bin/sh
# Runs the seam specifications' suites against the disk collector, warden, a
# client of driver registries, and warden-io, the executor of Linux guests,
# built from this checkout. Run it through make:
#
#   make conformance                                  # every target this host's OS can run
#   make conformance TARGETS="collector-disk warden-client"
#   make conformance SUITES="collector-inputs collector-outputs"
#   make conformance SPECS_DIR=../buildwarden-specs   # suites from a checkout, not the pins
#
# A target is a file tools/conformance/targets/<name>.toml. With TARGETS
# unset, every target whose file declares this host's OS runs, and each one
# left out is printed with its reason; a target named in TARGETS that does not
# declare it is an error. With SUITES unset, every pinned specification's
# suite runs against each target; a suite with no case for the target's role
# says so and does not fail. A client target is the exception, both ways: the
# suite of driver-registry runs against it alone, and it is given no other. The
# harnesses the other suites carry are older than the role client and refuse its
# target file. An executor target is the second, one way: it is given the two
# suites that have cases for an executor, executor-initialize's and
# bootstrap-config's, for the same reason. It needs docker, and says so without
# it.
#
# Each suite's command, bw-conformance-<directory>, is built from its own pin
# module, tools/conformance/<directory>/, with GOWORK=off, so it carries the
# harness its own release names; with SPECS_DIR it is built from that
# checkout's workspace instead. It is built without cgo, as its release is: the
# harness runs a copy of it in a container beside an executor. What the targets run is built into
# dist/conformance/: collector (collector.exe on Windows), warden-client
# (.exe there too) and warden-io. Every suite runs against every target before the run
# fails; no case is retried. One table is printed for each target.
set -eu

repo=github.com/buildwarden/buildwarden-specs
# relay-release-forms is pinned too, and is not here: its suite judges a
# relay's release, and nothing in this repository publishes one.
dirs="bootstrap-config collector-inputs collector-outputs driver-registry executor-initialize relay-claim relay-guest-api"
targets_dir=tools/conformance/targets
out=dist/conformance

# A go.work above the checkout would give the eight pin modules one build
# list, and so one harness for all eight; and it would take part in building
# the collector.
GOWORK=off
export GOWORK

die() {
	echo "conformance: $*" >&2
	exit 1
}

TARGETS="${TARGETS:-}"
SUITES="${SUITES:-}"
SPECS_DIR="${SPECS_DIR:-}"

[ -d "$targets_dir" ] || die "$targets_dir is missing; run from the repository root"
# The checkout's root, as the Go tools take a path: on Windows, Git's sh
# prints /d/... for pwd and D:/... for pwd -W.
root=$(pwd -W 2>/dev/null || pwd)
host=$(go env GOOS)
exe=$(go env GOEXE)

# key prints the value of the top-level string key $2 of target file $1, and
# os_of the operating systems its os array names, one line each.
key() {
	sed -n "s/^$2[[:space:]]*=[[:space:]]*\"\([^\"]*\)\".*/\1/p" "$1" | sed -n 1p
}
os_of() {
	sed -n 's/^os[[:space:]]*=[[:space:]]*\[\(.*\)\].*/\1/p' "$1" | tr -d ' "' | tr ',' ' '
}
# suits reports whether the suite of specification $1 is for a target of role
# $2.
suits() {
	case "$1 $2" in
	"driver-registry client") return 0 ;;
	"driver-registry "* | *" client") return 1 ;;
	"executor-initialize executor" | "bootstrap-config executor") return 0 ;;
	*" executor") return 1 ;;
	esac
	return 0
}
runs_here() {
	case " $(os_of "$1") " in *" $host "*) return 0 ;; esac
	return 1
}

# The targets: each named one must exist and declare this host's OS; with
# none named, those that declare it, and a line for each one left out.
run_targets=""
if [ -n "$TARGETS" ]; then
	for t in $TARGETS; do
		f="$targets_dir/$t.toml"
		[ -f "$f" ] || die "there is no target $t ($f); the targets are: $(cd "$targets_dir" && ls *.toml | sed 's/\.toml$//' | tr '\n' ' ')"
		runs_here "$f" || die "target $t declares os $(os_of "$f"), and this host's is $host"
		run_targets="$run_targets $t"
	done
else
	for f in "$targets_dir"/*.toml; do
		t=$(basename "$f" .toml)
		if runs_here "$f"; then
			run_targets="$run_targets $t"
		else
			echo "conformance: leaving out $t: it declares os $(os_of "$f"), and this host's is $host"
		fi
	done
fi
[ -n "$run_targets" ] || die "no target in $targets_dir declares os $host"

run_suites=""
if [ -n "$SUITES" ]; then
	for s in $SUITES; do
		case " $dirs " in *" $s "*) ;; *) die "$s is not a specification; the seven are: $dirs" ;; esac
		run_suites="$run_suites $s"
	done
else
	run_suites=" $dirs"
fi

if [ -n "$SPECS_DIR" ]; then
	[ -f "$SPECS_DIR/go.work" ] || die "SPECS_DIR=$SPECS_DIR is not a checkout of $repo: it has no go.work"
	specs_work=$(cd "$SPECS_DIR" && { pwd -W 2>/dev/null || pwd; })/go.work
	echo "conformance: SPECS_DIR=$SPECS_DIR: the suites are built from that checkout, not from the pins in tools/conformance/"
fi

mkdir -p "$out/bin" "$out/reports"

# Each suite's command, for the suites that a target of this run is for.
for d in $run_suites; do
	needed=0
	for t in $run_targets; do
		if suits "$d" "$(key "$targets_dir/$t.toml" role)"; then needed=1; fi
	done
	[ "$needed" = 1 ] || continue
	bin="$root/$out/bin/bw-conformance-$d$exe"
	pkg=$repo/$d/cmd/bw-conformance-$d
	if [ -n "$SPECS_DIR" ]; then
		(cd "$SPECS_DIR/$d" && GOWORK="$specs_work" CGO_ENABLED=0 go build -buildvcs=false -o "$bin" ./cmd/bw-conformance-$d) ||
			die "bw-conformance-$d does not build from $SPECS_DIR"
	else
		(cd "tools/conformance/$d" && CGO_ENABLED=0 go build -buildvcs=false -o "$bin" "$pkg") ||
			die "bw-conformance-$d does not build from its pin module tools/conformance/$d"
	fi
done

# What the targets run.
need_collector=0
need_client=0
need_executor=0
for t in $run_targets; do
	f="$targets_dir/$t.toml"
	case "$(key "$f" role)" in
	collector) need_collector=1 ;;
	client) need_client=1 ;;
	executor) need_executor=1 ;;
	esac
done
if [ "$need_collector" = 1 ]; then
	go build -buildvcs=false -o "$out/collector$exe" ./cmd/collector || die "the collector does not build"
fi
if [ "$need_client" = 1 ]; then
	# As a release: a warden built from source counts pre-release drivers, which
	# a released client may not (REG-32).
	CGO_ENABLED=0 go build -buildvcs=false -ldflags "-X main.version=1.0.0" \
		-o "$out/warden-client$exe" ./cmd/warden || die "warden does not build"
fi
if [ "$need_executor" = 1 ]; then
	CGO_ENABLED=0 go build -buildvcs=false -o "$out/warden-io" ./cmd/warden-io || die "warden-io does not build"
fi

# The runs.
failed=0
for t in $run_targets; do
	f="$targets_dir/$t.toml"
	mkdir -p "$out/reports/$t"
	table="$out/reports/$t/table"
	: >"$table"
	ran=0
	for d in $run_suites; do
		suits "$d" "$(key "$f" role)" || continue
		ran=1
		report="$out/reports/$t/$d.txt"
		echo "== $t: $d"
		status=0
		"$out/bin/bw-conformance-$d$exe" run -target "$f" >"$report" 2>&1 || status=$?
		cat "$report"
		counts=$(sed -n 's/^.* \(v[^ ,]*\), conformance \([^ ,]*\), against .*: \([0-9]*\) passed, \([0-9]*\) failed, \([0-9]*\) not applicable$/\1 \2 \3 \4 \5/p' "$report" | tail -n 1)
		if [ "$status" != 0 ]; then
			failed=1
			[ -n "$counts" ] || counts="- - - - -"
			echo "$d $counts exit-$status" >>"$table"
		elif [ -z "$counts" ]; then
			failed=1
			echo "$d - - - - - no-report" >>"$table"
		else
			echo "$d $counts ok" >>"$table"
		fi
	done
	[ "$ran" = 1 ] || die "no suite of$run_suites is for the target $t"
	echo
	echo "== $t ($f)"
	{
		echo "specification version harness passed failed n/a result"
		cat "$table"
	} | awk '{ printf "%-20s %-8s %-8s %6s %6s %4s  %s\n", $1, $2, $3, $4, $5, $6, $7 }'
	echo
done
if [ "$failed" != 0 ]; then
	die "a suite failed or did not run (the tables above; each report is in $out/reports/)"
fi
echo "conformance: every suite passed against every target that ran:$run_targets"
