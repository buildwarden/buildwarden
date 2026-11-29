#!/bin/bash
# driver-contract case 6 (macos-finch), main. Run from the checkout root.
W=$PWD/dist/warden; D=$PWD/.scratch/c6; cd $D
ts(){ date -u +%H:%M:%S; }
(cd kproj && exec $W build --driver container --tmpdir $D/tmp1 -o $D/outK .) > K.log 2>&1 & KW=$!
$W build --driver container -o $D/outR rproj > R.log 2>&1 & RW=$!
HOME=$D/home2 $W build --driver container -o $D/outH hproj > H.log 2>&1 & HW=$!
echo "$(ts) started K warden=$KW, R warden=$RW, H (HOME=$D/home2) warden=$HW"
for i in $(seq 1 90); do n=$(grep -l "^start$" K.log R.log H.log 2>/dev/null | wc -l); [ $n -eq 3 ] && break; grep -q "build FAILED" K.log R.log H.log && { echo "a build FAILED before executing"; break; }; sleep 2; done
echo "$(ts) builds executing: $(grep -l '^start$' K.log R.log H.log | tr '\n' ' ')"
KID=$(sed -n 's/.*Build ID: //p' K.log); RID=$(sed -n 's/.*Build ID: //p' R.log); HID=$(sed -n 's/.*Build ID: //p' H.log)
echo "ids: K=$KID R=$RID H=$HID"
KD=$(pgrep -P $KW -f warden-driver-container)
echo "$(ts) kill -9 K warden $KW and driver $KD"; kill -9 $KW $KD; sleep 3
echo "--- finch ps after the kill"; finch ps --format '{{.Names}} {{.Status}}'
echo "--- ps -A -ww -o pid,ppid,args (warden and finch container wait)"; ps -A -ww -o pid,ppid,args | grep -E 'warden|container wait' | grep -v grep
rm kproj/warden.toml; echo "--- K's warden.toml deleted; locks, K's stage dir"
ls ~/Library/Caches/buildwarden/locks; ls home2/Library/Caches/buildwarden/locks 2>&1; ls tmp1
echo "--- finch network ls"; finch network ls
echo "\$ warden clean --config $D/tmp2.toml --driver container  (tmp2.toml: [build] tmpdir = tmp2)"; $W clean --config $D/tmp2.toml --driver container 2>&1; echo "[exit $?]"
echo "--- after clean: finch ps -a"; finch ps -a --format '{{.Names}} {{.Status}}'
echo "--- finch network ls"; finch network ls
echo "--- locks"; ls ~/Library/Caches/buildwarden/locks; ls home2/Library/Caches/buildwarden/locks 2>&1
echo "--- tmp1"; ls tmp1
echo "--- R and H wardens alive: $(kill -0 $RW 2>/dev/null && echo R) $(kill -0 $HW 2>/dev/null && echo H)"
wait $RW; echo "R exit $?"; wait $HW; echo "H exit $?"
echo "--- R"; grep -E 'SUCCEEDED|FAILED|ERROR' R.log; echo "--- H"; grep -E 'SUCCEEDED|FAILED|ERROR' H.log
$W inspect $D/outR | grep -E 'SIGNATURES|COMPLETENESS'; HOME=$D/home2 $W inspect $D/outH | grep -E 'SIGNATURES|COMPLETENESS'
echo "--- end: finch ps -a"; finch ps -a --format '{{.Names}} {{.Status}}'; finch network ls
