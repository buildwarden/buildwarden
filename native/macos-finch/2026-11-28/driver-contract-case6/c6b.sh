#!/bin/bash
# driver-contract case 6, same-HOME half: K killed, R running in the same HOME; clean keeps R. Run from the checkout root.
W=$PWD/dist/warden; D=$PWD/.scratch/c6; cd $D
ts(){ date -u +%H:%M:%S; }
for p in kproj rproj; do printf 'FROM alpine:3.21\nRUN echo start && sleep 90 && echo done\n' > $p/Dockerfile; done
printf '[runtime]\ncli = "finch"\n' > kproj/warden.toml
(cd kproj && exec $W build --driver container --tmpdir $D/tmp1 -o $D/outK2 .) > K2.log 2>&1 & KW=$!
$W build --driver container -o $D/outR2 rproj > R2.log 2>&1 & RW=$!
for i in $(seq 1 60); do n=$(grep -l '^start$' K2.log R2.log 2>/dev/null | wc -l); [ $n -eq 2 ] && break; grep -q 'build FAILED' K2.log R2.log && { echo "a build FAILED before executing"; break; }; sleep 2; done
KID=$(sed -n 's/.*Build ID: //p' K2.log); RID=$(sed -n 's/.*Build ID: //p' R2.log); echo "$(ts) executing: K=$KID R=$RID"
KD=$(pgrep -P $KW -f warden-driver-container); echo "$(ts) kill -9 K warden $KW and driver $KD"; kill -9 $KW $KD; sleep 3
rm kproj/warden.toml
echo "--- ps -A -ww -o pid,ppid,args | container wait"; ps -A -ww -o pid,ppid,args | grep 'container wait' | grep -v -E 'grep|limactl|ssh'
echo "--- before clean: finch ps; locks; tmp1"; finch ps --format '{{.Names}} {{.Status}}'; ls ~/Library/Caches/buildwarden/locks | grep build-; ls tmp1
echo "\$ warden clean --config $D/tmp2.toml --driver container"; $W clean --config $D/tmp2.toml --driver container 2>&1; echo "[exit $?]"
echo "--- after clean: finch ps -a; networks; locks; tmp1"; finch ps -a --format '{{.Names}} {{.Status}}'; finch network ls --format '{{.Name}}' | grep warden; ls ~/Library/Caches/buildwarden/locks | grep build-; ls tmp1
wait $RW; echo "R exit $?"; grep -E 'SUCCEEDED|FAILED|ERROR' R2.log; $W inspect $D/outR2 | grep -E 'SIGNATURES|COMPLETENESS'
echo "--- end: finch ps -a"; finch ps -a --format '{{.Names}}'
