#!/bin/bash
# container-subnet-cross-home-race f6-validate-macos-finch, cases 1-3.
# Usage: trials.sh <case> <home-of-build-1> <home-of-build-2> [<home-of-build-3>]
# Each build runs with the HOME given ("-" is the session's own HOME); 4 trials,
# finch's warden-* networks sampled every second while the builds run.
set -u
D=$(cd "$(dirname "$0")" && pwd)
W=$D/../container-subnet-cross-home-race/dist/warden
# mise's go shim does not resolve under another HOME: the real go goes first.
export PATH=/Users/jeff/.local/share/mise/installs/go/1.26.5/bin:$PATH
T='{{.Name}} {{range .IPAM.Config}}{{.Subnet}} {{end}}'
c=$1; shift
mkdir -p "$D/out"
for t in 1 2 3 4; do
  pids=(); i=0
  for h in "$@"; do
    i=$((i+1)); l=$D/out/$c-t$t-b$i.log; rm -rf "$D/out/$c-t$t-b$i"
    if [ "$h" = - ]; then
      "$W" build --driver container -v -o "$D/out/$c-t$t-b$i" "$D/p" > "$l" 2>&1 &
    else
      HOME=$D/$h "$W" build --driver container -v -o "$D/out/$c-t$t-b$i" "$D/p" > "$l" 2>&1 &
    fi
    pids+=($!)
  done
  s=$D/out/$c-t$t-networks.log; : > "$s"
  while kill -0 "${pids[@]}" 2>/dev/null; do
    names=$(finch network ls --format '{{.Name}}' 2>/dev/null | grep '^warden-')
    [ -n "$names" ] && { echo "--- $(date -u +%T)"; finch network inspect --format "$T" $names 2>&1; } >> "$s"
    sleep 1
  done
  i=0
  for p in "${pids[@]}"; do
    i=$((i+1)); wait "$p"; rc=$?; l=$D/out/$c-t$t-b$i.log
    echo "$c trial $t build $i (HOME ${@:$i:1}): exit $rc, $(grep -oE 'build (SUCCEEDED|FAILED)' "$l"), id $(sed -n 's/.*Build ID: //p' "$l"), yields $(grep -c 'trying the next /29' "$l") $(grep -m1 -oE 'ERROR: .*' "$l" | cut -c1-140)"
  done
  echo "$c trial $t subnets seen: $(grep -v '^---' "$s" | sort -u | tr '\n' ';')"
done
