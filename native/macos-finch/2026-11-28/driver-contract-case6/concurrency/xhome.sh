#!/bin/bash
# Two concurrent builds, one with another HOME, N trials. Run from the checkout root.
W=$PWD/dist/warden; D=$PWD/.scratch/c6/conc
for t in 1 2 3 4; do
  $W build --driver container -v -o $D/x-$t-a $D/p > $D/x$t-a.log 2>&1 & a=$!
  HOME=$PWD/.scratch/c6/home2 $W build --driver container -v -o $D/x-$t-b $D/p > $D/x$t-b.log 2>&1 & b=$!
  wait $a; ra=$?; wait $b; rb=$?
  for s in a b; do l=$D/x$t-$s.log
    echo "trial $t $s: $(grep -oE 'build (SUCCEEDED|FAILED)' $l) | $(grep -m3 -oiE '(subnet|network|cidr)[^,]{0,60}(10|172|192|100)\.[0-9.]+(/[0-9]+)?' $l | tr '\n' ' ') | $(grep -m1 -oE 'ERROR: .*' $l | cut -c1-110)"
  done
done
