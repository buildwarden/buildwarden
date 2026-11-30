# Scratch recipes for container-subnet-cross-home-race f6-validate-macos-finch (finch).
SHELL := /bin/bash
T := {{.Name}} {{range .IPAM.Config}}{{.Subnet}} {{end}}

# (1) two builds, one with another HOME; (2) three builds over two HOMEs; (3) one HOME, three builds.
case1:
	mkdir -p home2 out; bash trials.sh case1 - home2 2>&1 | tee out/case1.txt
case2:
	mkdir -p home2 out; bash trials.sh case2 - home2 home2 2>&1 | tee out/case2.txt
case3:
	mkdir -p out; bash trials.sh case3 - - - 2>&1 | tee out/case3.txt

# (4) driver-contract case 6 across HOMEs.
case4:
	mkdir -p home2 out; bash c6.sh 2>&1 | tee out/case4.txt

# (5) finch network inspect with the design's template; (7) a9: a missing name.
case57:
	finch network create --subnet 100.64.250.0/29 warden-csxhr-sample > /dev/null
	finch network inspect --format '$(T)' bridge warden-csxhr-sample > out/case5-inspect.txt 2>&1; echo "exit $$?" >> out/case5-inspect.txt
	finch network inspect --format '$(T)' bridge warden-csxhr-sample warden-gone > out/case7-stdout.txt 2> out/case7-stderr.txt; echo "exit $$?" > out/case7-exit.txt
	finch network rm warden-csxhr-sample > /dev/null
	@for f in case5-inspect case7-stdout case7-stderr case7-exit; do echo "== $$f"; cat out/$$f.txt; done

# (6) the driver's tests on macOS.
case6:
	cd ../container-subnet-cross-home-race && go test -count=1 ./driver/container/... 2>&1 | tee ../csxhr-finch/out/case6.txt

E := ../../.dev/workflow/native/macos-finch/2026-11-30/container-subnet-cross-home-race
evidence:
	mkdir -p $(E)
	cp Makefile trials.sh c6.sh p/Dockerfile out/*.txt out/*-networks.log $(E)/
	du -sh $(E)

leftover:
	finch network ls; finch ps -a --format '{{.Names}} {{.Status}}'; finch vm status
