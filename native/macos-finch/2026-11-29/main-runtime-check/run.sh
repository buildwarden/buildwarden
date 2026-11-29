#!/bin/bash
# finch-version-starts-vm main 89b6de32 rerun of driver-contract-runtime-check-finch (1)-(3); run from .scratch/main-finch
W=/Users/jeff/src/buildwarden-native/dist/warden
D=$PWD
st(){ local s=$(date +%s.%N 2>/dev/null || python3 -c 'import time;print(time.time())'); out=$(finch vm status 2>&1); rc=$?; echo "[finch vm status] $out (exit $rc)"; }
t(){ local s=$(perl -MTime::HiRes=time -e 'printf "%.2f",time'); echo "\$ $*"; "$@" 2>&1; local rc=$?; local e=$(perl -MTime::HiRes=time -e 'printf "%.2f",time'); echo "[exit $rc, $(echo "$e - $s" | bc) s]"; return $rc; }
case "$1" in
1) st; t $W doctor --driver container --runtime finch; t $W doctor --driver container
   rm -rf out1; t $W build --driver container --runtime finch --output $D/out1 case && t $W inspect $D/out1 | tail -8 ;;
2) t finch vm stop; for i in 1 2 3; do st; sleep 2; done; finch vm start --help 2>&1 ;;
3a) st; rm -rf out3a; t $W build --driver container --runtime finch --output $D/out3a case && t $W inspect $D/out3a | tail -8; st ;;
3b) st; echo "other runtimes: $(which podman docker nerdctl colima 2>&1 | tr '\n' ' ')"; rm -rf out3b; t $W build --driver container --output $D/out3b case && t $W inspect $D/out3b | tail -8; st ;;
3c) tty; st; rm -rf out3c; t $W build --driver container --output $D/out3c case </dev/null && t $W inspect $D/out3c | tail -8; st ;;
4) st; rm -rf out4a out4b; t $W build --config $D/off.toml --driver container --runtime finch --output $D/out4a case; ls -d out4a 2>&1; st
   t $W build --config $D/off.toml --driver container --output $D/out4b case; ls -d out4b 2>&1; st ;;
5) st; t $W doctor --driver container --runtime finch; st; t $W doctor --driver container; st
   t $W doctor --config $D/off.toml --driver container --runtime finch; st; t $W doctor --config $D/off.toml --driver container; st ;;
esac
