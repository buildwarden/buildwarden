#!/bin/bash
# Case 4: driver-contract case 6 on the branch (adapted from
# native/macos-finch/2026-11-28/driver-contract-case6/c6.sh): K (this HOME) is
# killed -9, R (this HOME) and H (another HOME) keep running; warden clean in
# this HOME keeps both running builds and their networks.
set -u
D=$(cd "$(dirname "$0")" && pwd); W=$D/../container-subnet-cross-home-race/dist/warden
export PATH=/Users/jeff/.local/share/mise/installs/go/1.26.5/bin:$PATH
cd "$D"; mkdir -p out kproj rproj hproj tmp1 tmp2; rm -rf out/c6*
ts(){ date -u +%H:%M:%S; }
for p in kproj rproj hproj; do printf 'FROM alpine:3.21\nRUN echo start && sleep 90 && echo done\n' > $p/Dockerfile; done
printf '[runtime]\ncli = "finch"\n' > kproj/warden.toml
printf '[build]\ntmpdir = "%s/tmp2"\n' "$D" > tmp2.toml
(cd kproj && exec "$W" build --driver container --tmpdir "$D/tmp1" -o "$D/out/c6K" .) > out/c6-K.log 2>&1 & KW=$!
"$W" build --driver container -o "$D/out/c6R" rproj > out/c6-R.log 2>&1 & RW=$!
HOME=$D/home2 "$W" build --driver container -o "$D/out/c6H" hproj > out/c6-H.log 2>&1 & HW=$!
echo "$(ts) started K=$KW R=$RW H(HOME=home2)=$HW"
for i in $(seq 1 90); do n=$(grep -l '^start$' out/c6-K.log out/c6-R.log out/c6-H.log 2>/dev/null | wc -l); [ "$n" -eq 3 ] && break; grep -q 'build FAILED' out/c6-K.log out/c6-R.log out/c6-H.log && { echo "a build FAILED before executing"; break; }; sleep 2; done
echo "$(ts) executing: $(grep -l '^start$' out/c6-K.log out/c6-R.log out/c6-H.log | tr '\n' ' ')"
echo "ids: K=$(sed -n 's/.*Build ID: //p' out/c6-K.log) R=$(sed -n 's/.*Build ID: //p' out/c6-R.log) H=$(sed -n 's/.*Build ID: //p' out/c6-H.log)"
KD=$(pgrep -P $KW -f warden-driver-container)
echo "$(ts) kill -9 K warden $KW and driver $KD"; kill -9 $KW $KD; sleep 3
rm kproj/warden.toml
echo "--- before clean: finch ps; networks"; finch ps --format '{{.Names}} {{.Status}}'; finch network ls --format '{{.Name}}' | grep warden
echo "\$ warden clean --config tmp2.toml --driver container"; "$W" clean --config "$D/tmp2.toml" --driver container 2>&1; echo "[exit $?]"
echo "--- after clean: finch ps -a; networks; tmp1"; finch ps -a --format '{{.Names}} {{.Status}}'; finch network ls --format '{{.Name}}' | grep warden; ls tmp1
echo "--- R and H alive: $(kill -0 $RW 2>/dev/null && echo R) $(kill -0 $HW 2>/dev/null && echo H)"
wait $RW; echo "R exit $?"; wait $HW; echo "H exit $?"
echo "--- R"; grep -E 'SUCCEEDED|FAILED|ERROR' out/c6-R.log; echo "--- H"; grep -E 'SUCCEEDED|FAILED|ERROR' out/c6-H.log
"$W" inspect out/c6R | grep -E 'SIGNATURES|COMPLETENESS'; HOME=$D/home2 "$W" inspect out/c6H | grep -E 'SIGNATURES|COMPLETENESS'
echo "--- end: finch ps -a"; finch ps -a --format '{{.Names}} {{.Status}}'; finch network ls --format '{{.Name}}' | grep warden
